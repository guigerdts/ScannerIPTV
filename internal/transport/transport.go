// Package transport implementa la capa HTTP aprobada: una sola petición por llamada,
// guarda SSRF en el dial (y por tanto en cada redirección), límites de bytes y
// clasificación de errores. El reintento vive en la capa de validación.
//
// Si FetchRequest.MaxBytes > 0, Get y GetDetailed envuelven el cuerpo con
// limitBody: leer hasta MaxBytes bytes funciona (incluido EOF exacto en ese
// límite) y el siguiente byte devuelve el error tipado limit.bytes (Class limit,
// no reintentable). El límite se aplica tras la descompresión y antes de
// firstByteBody/idleBody, que quedan por encima.
package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/product"
	"scanneriptv/internal/urlutil"
)

// Settings configura el transporte.
type Settings struct {
	AllowLoopback bool
	DNS           time.Duration
	Connect       time.Duration
	TLS           time.Duration
	Read          time.Duration
	MaxRedirects  int
	KeepAlive     bool
	UserAgent     string
	// DialObserver, si no es nil, recibe la IP validada que se usará en el dial. Es
	// solo observación (pruebas de pin-DNS); no altera la conexión.
	DialObserver func(net.IP)
}

// defaultUserAgent se usa solo si la entrada no exige uno propio. Es el nombre
// del producto sin versión: los llamadores que conocen la versión efectiva deben
// pasar product.UserAgent(Version()) explícitamente.
func defaultUserAgent() string { return product.UserAgent("") }

// Fetcher implementa contract.Fetcher con una sola petición por llamada.
type Fetcher struct {
	settings Settings
	guard    *urlutil.Guard
	client   *http.Client
}

// New construye el transporte. La guarda SSRF se aplica en el dial, de modo que una
// redirección hacia una IP interna también queda bloqueada.
func New(s Settings) *Fetcher {
	if s.MaxRedirects < 0 {
		s.MaxRedirects = 0
	}
	if s.UserAgent == "" {
		s.UserAgent = defaultUserAgent()
	}
	guard := urlutil.NewGuard(s.AllowLoopback, s.DNS)

	dialer := &net.Dialer{Timeout: s.Connect, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Proxy:                 nil, // sin proxies ambientales: el destino se decide aquí
		DialContext:           guardedDial(dialer, guard, s.Connect, s.DialObserver),
		TLSHandshakeTimeout:   s.TLS,
		ResponseHeaderTimeout: s.Read,
		DisableKeepAlives:     !s.KeepAlive,
		MaxIdleConnsPerHost:   2,
		ForceAttemptHTTP2:     true,
	}
	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// via contiene las peticiones previas: la primera redirección llega con
			// len(via)==1. Se permiten exactamente MaxRedirects saltos, y 0 significa
			// "no seguir ninguna" (doc 03 §1, rango 0–20).
			if len(via) > s.MaxRedirects {
				return apperr.New(contract.ClassConnect, "fetch", "redirect.too_many", false,
					fmt.Sprintf("más de %d redirecciones", s.MaxRedirects))
			}
			// Política de origen: las cabeceras de la entrada pertenecen solo a su
			// origen. Go recopia las cabeceras de la petición INICIAL en cada salto
			// (y conserva Authorization/Cookie aunque cambie el puerto), así que se
			// compara cada destino con via[0], no con el salto inmediato anterior: en
			// una cadena A→B→C, si C no es el origen de A, no recibe credenciales,
			// aunque B y C compartan origen.
			if len(via) > 0 {
				if init := via[0].URL; init != nil &&
					!urlutil.SameOrigin(init.String(), req.URL.String()) {
					sanitizeAcrossOrigin(req.Header)
				}
			}
			return nil
		},
	}
	return &Fetcher{settings: s, guard: guard, client: client}
}

// crossOriginSafeHeaders son las únicas cabeceras que sobreviven a un cambio de
// origen. Todo lo demás —Authorization, Proxy-Authorization, Cookie, Referer y
// cualquier cabecera personalizada de #EXTHTTP— se elimina: nunca se confía en las
// cabeceras que acompañan a una redirección.
var crossOriginSafeHeaders = map[string]bool{
	"User-Agent":      true,
	"Accept":          true,
	"Accept-Language": true,
}

// sanitizeAcrossOrigin elimina del salto toda cabecera fuera de la allowlist mínima.
func sanitizeAcrossOrigin(h http.Header) {
	for name := range h {
		if !crossOriginSafeHeaders[http.CanonicalHeaderKey(name)] {
			delete(h, name)
		}
	}
}

// guardedDial resuelve y valida cada destino antes de conectar, incluidos los saltos
// de redirección. Fija la IP validada para evitar rebinding entre comprobación y uso.
func guardedDial(d *net.Dialer, g *urlutil.Guard, timeout time.Duration, observe func(net.IP)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		dctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		ips, err := g.Check(dctx, "http://"+net.JoinHostPort(host, port))
		if err != nil {
			return nil, classifyGuardError(err)
		}
		if len(ips) == 0 {
			return nil, apperr.New(contract.ClassDNS, "dial", "dns.empty", false, "sin direcciones")
		}
		if observe != nil {
			observe(ips[0])
		}
		return d.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
}

// classifyGuardError traduce un error de la guarda SSRF a la taxonomía congelada:
// un fallo de resolución DNS es un fallo de red (network_error), mientras que un
// destino interno bloqueado sigue siendo incompatible (no se puede contactar).
func classifyGuardError(err error) *contract.Error {
	var ce *contract.Error
	if errors.As(err, &ce) {
		return ce
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return apperr.FromNet("dial", dnsErr)
	}
	if errors.Is(err, context.Canceled) {
		return apperr.Wrap(contract.ClassCancelled, "dial", "ctx.cancelled", false, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return apperr.Wrap(contract.ClassTimeout, "dial", "dns.timeout", true, err)
	}
	return apperr.Wrap(contract.ClassUnsupported, "dial", "ssrf.blocked", false, err)
}

// newHTTPRequest aplica la guarda de esquema y las cabeceras aprobadas.
func (f *Fetcher) newHTTPRequest(ctx context.Context, req contract.FetchRequest) (*http.Request, *contract.Error) {
	if err := urlutil.CheckScheme(req.URL); err != nil {
		return nil, apperr.Wrap(contract.ClassUnsupported, "fetch", "scheme.rejected", false, err)
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return nil, apperr.New(contract.ClassFormat, "fetch", "url.invalid", false, contract.Redact(req.URL))
	}
	ua := req.Headers.UserAgent
	if ua == "" {
		ua = f.settings.UserAgent
	}
	// Un UA vacío explícito no debe caer en el default de Go; se fija siempre.
	hreq.Header.Set("User-Agent", ua)
	if req.Headers.Referer != "" {
		hreq.Header.Set("Referer", req.Headers.Referer)
	}
	for _, kv := range req.Headers.Extra {
		if kv[0] == "" {
			continue
		}
		hreq.Header.Set(kv[0], kv[1])
	}
	hreq.Header.Set("Accept", "*/*")
	return hreq, nil
}

// Get realiza una única petición. Los errores de red se clasifican en la taxonomía
// aprobada; un status >= 400 no devuelve cuerpo utilizable.
func (f *Fetcher) Get(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	started := time.Now()
	hreq, ce := f.newHTTPRequest(ctx, req)
	if ce != nil {
		return nil, ce
	}

	resp, err := f.client.Do(hreq)
	if err != nil {
		ce := apperr.FromNet("fetch", err)
		var ce2 *contract.Error
		if errors.As(err, &ce2) {
			return nil, ce2
		}
		if ce == nil {
			ce = apperr.New(contract.ClassInternal, "fetch", "internal", false, "error de transporte")
		}
		// Nunca propagar el mensaje crudo de net/http: puede contener la URL con tokens.
		ce.Detail = contract.Redact(req.URL)
		return nil, ce
	}

	final := req.URL
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}

	if resp.StatusCode >= 400 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		_ = resp.Body.Close()
		ce := apperr.FromStatus("fetch", resp.StatusCode)
		if resp.StatusCode == 429 || resp.StatusCode == 503 {
			if after, ok := parseRetryAfter(resp.Header.Get("Retry-After")); ok {
				return nil, apperr.WithRetryAfter(ce, after)
			}
		}
		return nil, ce
	}

	out := &contract.FetchResponse{
		Status:   resp.StatusCode,
		Header:   resp.Header,
		FinalURL: final,
	}
	out.Body = newFirstByteBody(newIdleBody(limitBody(resp.Body, req.MaxBytes), f.settings.Read), started, out)
	return out, nil
}

// GetDetailed realiza una única petición y entrega también las respuestas no-2xx con
// su status y cabeceras, sin cuerpo útil. Es una ampliación aditiva de la capa: existe
// para que un proveedor respete X-RateLimit/Retry-After sin reinterpretar el error del
// transporte. Get conserva su comportamiento y su clasificación.
func (f *Fetcher) GetDetailed(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	started := time.Now()
	hreq, ce := f.newHTTPRequest(ctx, req)
	if ce != nil {
		return nil, ce
	}
	resp, err := f.client.Do(hreq)
	if err != nil {
		ce := apperr.FromNet("fetch", err)
		var ce2 *contract.Error
		if errors.As(err, &ce2) {
			return nil, ce2
		}
		if ce == nil {
			ce = apperr.New(contract.ClassInternal, "fetch", "internal", false, "error de transporte")
		}
		ce.Detail = contract.Redact(req.URL)
		return nil, ce
	}
	final := req.URL
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	if resp.StatusCode >= 400 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		_ = resp.Body.Close()
		return &contract.FetchResponse{
			Status:   resp.StatusCode,
			Header:   resp.Header,
			Body:     http.NoBody,
			FinalURL: final,
		}, nil
	}
	out := &contract.FetchResponse{
		Status:   resp.StatusCode,
		Header:   resp.Header,
		FinalURL: final,
	}
	out.Body = newFirstByteBody(newIdleBody(limitBody(resp.Body, req.MaxBytes), f.settings.Read), started, out)
	return out, nil
}

// firstByteBody observa el primer byte entregado por el cuerpo de una respuesta
// 2xx y fija FetchResponse.FirstByte sin alterar bytes ni errores. Una respuesta
// sin primer byte (cuerpo vacío, no 2xx o ruta local) deja el valor en 0.
type firstByteBody struct {
	rc    io.ReadCloser
	start time.Time
	resp  *contract.FetchResponse
	once  sync.Once
}

func newFirstByteBody(rc io.ReadCloser, start time.Time, resp *contract.FetchResponse) io.ReadCloser {
	return &firstByteBody{rc: rc, start: start, resp: resp}
}

func (b *firstByteBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 {
		b.once.Do(func() {
			b.resp.FirstByte = time.Since(b.start)
		})
	}
	return n, err
}

func (b *firstByteBody) Close() error { return b.rc.Close() }

// errBodyIdle es la causa tipada de un cuerpo que dejó de entregar bytes.
func errBodyIdle(idle time.Duration) *contract.Error {
	return apperr.New(contract.ClassTimeout, "read", "net.read_timeout", true,
		fmt.Sprintf("sin bytes durante %s", idle))
}

// idleBody acota el silencio del cuerpo: si el servidor no entrega bytes durante
// `idle`, se cierra la conexión y la lectura devuelve un timeout reintentable.
// Sin esto, un servidor que gotea (o se detiene) retiene la corrida sin límite,
// porque ResponseHeaderTimeout solo cubre las cabeceras (doc 03 §4).
type idleBody struct {
	rc   io.ReadCloser
	idle time.Duration
	t    *time.Timer

	mu       sync.Mutex
	timedOut bool
	closed   bool
}

func newIdleBody(rc io.ReadCloser, idle time.Duration) io.ReadCloser {
	if idle <= 0 {
		return rc
	}
	b := &idleBody{rc: rc, idle: idle}
	b.t = time.AfterFunc(idle, b.expire)
	return b
}

// expire cierra el cuerpo para desbloquear una lectura en curso.
func (b *idleBody) expire() {
	b.mu.Lock()
	if b.closed || b.timedOut {
		b.mu.Unlock()
		return
	}
	b.timedOut = true
	b.mu.Unlock()
	_ = b.rc.Close()
}

// arm reprograma el vigilante tras cada lectura con bytes.
func (b *idleBody) arm() {
	b.mu.Lock()
	fired := b.timedOut || b.closed
	b.mu.Unlock()
	if !fired {
		b.t.Reset(b.idle)
	}
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	b.mu.Lock()
	expired := b.timedOut
	b.mu.Unlock()
	if expired {
		return n, errBodyIdle(b.idle)
	}
	if err == nil && n > 0 {
		b.arm()
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	if b.t != nil {
		b.t.Stop()
	}
	return b.rc.Close()
}

// parseRetryAfter admite segundos y fecha HTTP.
func parseRetryAfter(v string) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		d := time.Until(t)
		if d < 0 {
			d = 0
		}
		return d, true
	}
	return 0, false
}

// Dial comprueba L0: DNS, TCP y, si corresponde, handshake TLS. No envía HTTP.
func (f *Fetcher) Dial(ctx context.Context, raw string) error {
	if err := urlutil.CheckScheme(raw); err != nil {
		return apperr.Wrap(contract.ClassUnsupported, "dial", "scheme.rejected", false, err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return apperr.New(contract.ClassFormat, "dial", "url.invalid", false, contract.Redact(raw))
	}
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	ips, err := f.guard.Check(ctx, raw)
	if err != nil {
		return classifyGuardError(err)
	}
	d := &net.Dialer{Timeout: f.settings.Connect}
	addr := net.JoinHostPort(ips[0].String(), port)
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return apperr.FromNet("dial", err)
	}
	defer conn.Close()
	if !strings.EqualFold(u.Scheme, "https") {
		return nil
	}
	tlsConn := tls.Client(conn, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return apperr.FromNet("dial", err)
	}
	return nil
}

// ReadLimited lee el cuerpo con tope y devuelve un error tipado si lo excede.
func ReadLimited(r io.Reader, max int64) ([]byte, error) {
	if max <= 0 {
		max = 8 << 20
	}
	buf, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, apperr.FromNet("read", err)
	}
	if int64(len(buf)) > max {
		return nil, apperr.New(contract.ClassLimit, "read", "limit.bytes", false,
			fmt.Sprintf("respuesta mayor que %d bytes", max))
	}
	return buf, nil
}

// RetryPolicy ejecuta una operación con reintentos acotados por tiempo total.
//
// El contexto de la corrida se cancela al volver de Do: op debe consumir y cerrar
// el cuerpo de la respuesta antes de devolverla. Un cuerpo leído después queda
// cancelado y no es un fallo del servidor.
type RetryPolicy struct {
	MaxAttempts  int
	Base         time.Duration
	Cap          time.Duration
	TotalTimeout time.Duration
	Rand         *rand.Rand

	// mu protege Rand: la política se comparte entre workers concurrentes.
	mu *sync.Mutex
}

// NewRetryPolicy construye la política con la semilla configurada.
func NewRetryPolicy(maxAttempts int, base, cap, total time.Duration, seed int64) RetryPolicy {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	if base <= 0 {
		base = 500 * time.Millisecond
	}
	if cap < base {
		cap = base
	}
	return RetryPolicy{
		MaxAttempts:  maxAttempts,
		Base:         base,
		Cap:          cap,
		TotalTimeout: total,
		Rand:         rand.New(rand.NewSource(seed)),
		mu:           &sync.Mutex{},
	}
}

// Do ejecuta op hasta MaxAttempts. Solo reintenta causas reintentables (doc 03 §3).
// Devuelve la respuesta, el número de intentos usados y el último error.
func (p RetryPolicy) Do(ctx context.Context, op func(context.Context) (*contract.FetchResponse, error)) (*contract.FetchResponse, int, error) {
	runCtx := ctx
	if p.TotalTimeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, p.TotalTimeout)
		defer cancel()
	}
	attempts := 0
	var last error
	for attempts < p.MaxAttempts {
		attempts++
		resp, err := op(runCtx)
		if err == nil {
			return resp, attempts, nil
		}
		last = err
		ce := apperr.AsError(err)
		if ce == nil || !ce.Retryable {
			return nil, attempts, err
		}
		if attempts >= p.MaxAttempts {
			break
		}
		wait := p.backoff(attempts)
		if after, ok := apperr.AsRetryAfter(err); ok {
			if p.TotalTimeout > 0 && after > p.TotalTimeout {
				return nil, attempts, err
			}
			wait = after
		}
		if err := sleepCtx(runCtx, wait); err != nil {
			return nil, attempts, apperr.Wrap(contract.ClassCancelled, "retry", "ctx.cancelled", false, err)
		}
	}
	return nil, attempts, last
}

func (p RetryPolicy) backoff(attempt int) time.Duration {
	d := p.Base << (attempt - 1)
	if d <= 0 || d > p.Cap {
		d = p.Cap
	}
	if d <= 0 {
		return 0
	}
	if p.Rand == nil {
		return d / 2
	}
	// Jitter completo: rand(0, min(cap, base*2^(n-1))).
	if p.mu != nil {
		p.mu.Lock()
		defer p.mu.Unlock()
	}
	return time.Duration(p.Rand.Int63n(int64(d) + 1))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
