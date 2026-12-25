package discovery

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"io"
	"math"
	"math/rand"
	"mime"
	"sort"
	"strings"
	"sync"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// Los cuatro límites de 03 §5.1 son independientes: bytes de red, bytes comprimidos
// (ambos maxWireBytes), bytes descomprimidos (maxDocumentBytes) y nodos del parser
// (el parser los aplica en el extractor).

const (
	DefaultMaxWireBytes  = 10 << 20
	DefaultRobotsTTL     = time.Hour
	DefaultRetryAttempts = 3
	DefaultRetryBase     = time.Second
	DefaultRetryCap      = 30 * time.Second
	DefaultRetryFactor   = 2
	DefaultRetryJitter   = 0.2
	// robotsMaxBytes es el piso de RFC 9309 §2.5 (al menos 500 KiB deben parsearse).
	// Es un límite de protocolo, no una perilla de configuración.
	robotsMaxBytes = 512 << 10
)

// CrawlerOptions configura el crawler. Los defaults no son mediciones: son las
// propuestas ratificadas de 03 §3.
type CrawlerOptions struct {
	Fetcher *transport.Fetcher
	// Heartbeat es el intervalo entre latidos durante una operación de fetch
	// larga (robots, reintentos, backoff, lectura). Debe ser menor que el
	// StallTimeout del watchdog (Defecto A); si se declara StallTimeout,
	// NewCrawler acota Heartbeat a heartbeatFor(StallTimeout).
	Heartbeat    time.Duration
	StallTimeout time.Duration
	UserAgent    string
	// AllowedContentTypes es la allowlist efectiva de la corrida (N-02). Vacía
	// significa la lista cerrada documentada; un subconjunto restringe el fetch.
	AllowedContentTypes []string
	MaxWireBytes        int64
	MaxDocumentBytes    int64
	RobotsTTL           time.Duration
	RetryAttempts       int
	RetryBase           time.Duration
	RetryFactor         float64
	RetryJitter         float64
	RetryCap            time.Duration
	RetrySeed           int64
	Clock               func() time.Time
}

// Crawler convierte candidatos en documentos acotados. Mantiene las memorias de
// ciclos de URL y de contenido del run y la caché de robots.txt por origen.
type Crawler struct {
	opt      CrawlerOptions
	mu       sync.Mutex
	seenURL  map[string]struct{}
	seenBody map[string]struct{}
	robots   map[string]*robotsEntry
	rng      *rand.Rand
}

type robotsEntry struct {
	policy    *Robots
	fetchedAt time.Time
	allowAll  bool
	denyAll   bool
}

// Document es el resultado acotado de una descarga. El cuerpo nunca excede
// MaxDocumentBytes; Truncated marca que el original era mayor.
type Document struct {
	URL         string
	Canonical   string
	FinalURL    string
	ContentType string
	Body        []byte
	SHA256      string
	Truncated   bool
	WireBytes   int64
}

// CrawlResult es el resultado de aplicar G a un candidato. No asigna estados de
// canal ni de procesamiento: solo el estado operativo G y el motivo.
type CrawlResult struct {
	URL       string
	Canonical string
	Document  *Document
	Reason    string
	State     CrawlState
	Truncated bool
	Class     contract.ErrorClass
}

// NewCrawler construye el crawler con los límites indicados.
func NewCrawler(opt CrawlerOptions) *Crawler {
	if opt.MaxWireBytes <= 0 {
		opt.MaxWireBytes = DefaultMaxWireBytes
	}
	if opt.MaxDocumentBytes <= 0 {
		opt.MaxDocumentBytes = DefaultMaxDocumentBytes
	}
	if opt.RobotsTTL <= 0 {
		opt.RobotsTTL = DefaultRobotsTTL
	}
	if opt.RetryAttempts <= 0 {
		opt.RetryAttempts = DefaultRetryAttempts
	}
	if opt.RetryBase <= 0 {
		opt.RetryBase = DefaultRetryBase
	}
	if opt.RetryCap < opt.RetryBase {
		opt.RetryCap = DefaultRetryCap
	}
	if opt.RetryFactor <= 0 {
		opt.RetryFactor = DefaultRetryFactor
	}
	if opt.RetryJitter < 0 {
		opt.RetryJitter = DefaultRetryJitter
	}
	if opt.StallTimeout > 0 {
		// El componente impone el invariante documentado: latido < watchdog.
		if maxBeat := heartbeatFor(opt.StallTimeout); opt.Heartbeat <= 0 || opt.Heartbeat > maxBeat {
			opt.Heartbeat = maxBeat
		}
	} else if opt.Heartbeat <= 0 {
		// Construcción directa sin watchdog declarado: asume el default de 30s.
		opt.Heartbeat = HeartbeatCap
	}
	if opt.Clock == nil {
		opt.Clock = time.Now
	}
	if opt.UserAgent == "" {
		opt.UserAgent = UserAgent("")
	}
	if len(opt.AllowedContentTypes) == 0 {
		opt.AllowedContentTypes = defaultAllowedContentTypes()
	}
	if opt.Fetcher == nil {
		// Solo para construcción directa (pruebas). La producción siempre inyecta el
		// Fetcher configurado desde run.go; estos defaults son las propuestas
		// ratificadas de 03 §3 y nunca se usan con configuración del usuario.
		opt.Fetcher = transport.New(transport.Settings{
			DNS:          3 * time.Second,
			Connect:      5 * time.Second,
			TLS:          5 * time.Second,
			Read:         10 * time.Second,
			MaxRedirects: 5,
			UserAgent:    opt.UserAgent,
		})
	}
	return &Crawler{
		opt:      opt,
		seenURL:  map[string]struct{}{},
		seenBody: map[string]struct{}{},
		robots:   map[string]*robotsEntry{},
		rng:      rand.New(rand.NewSource(opt.RetrySeed)),
	}
}

// Fetch aplica la máquina G a un candidato y devuelve el documento acotado o el
// motivo del rechazo. Es determinista para la misma entrada y el mismo seed.
// Los latidos periódicos informan de actividad legítima (robots, reintentos,
// backoff y lectura) para que el watchdog no confunda una operación larga con
// un estancamiento real (Defecto A).
func (c *Crawler) Fetch(ctx context.Context, cand Candidate, progress ...func()) CrawlResult {
	beat := func() {
		for _, fn := range progress {
			if fn != nil {
				fn()
			}
		}
	}
	beat()
	if len(progress) > 0 {
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			t := time.NewTicker(c.opt.Heartbeat)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					beat()
				case <-stop:
					return
				}
			}
		}()
		// Sincronización completa: ningún latido puede ocurrir después de
		// terminar Fetch, evitando interferir con el watchdog al completar.
		defer func() { close(stop); <-done }()
	}
	res := CrawlResult{URL: cand.URL}

	canonical, ce := CanonicalKey(cand.URL)
	if ce != nil {
		res.Reason = reasonForCanonical(ce.Code)
		res.Class = ce.Class
		res.State = CrawlSkipped
		return res
	}
	res.Canonical = canonical

	if err := ctx.Err(); err != nil {
		res.Reason = "cancelled"
		res.Class = contract.ClassCancelled
		res.State = CrawlPending
		return res
	}

	if !c.claimURL(canonical) {
		res.Reason = "cycle_url"
		res.State = CrawlSkipped
		return res
	}

	origin, path := splitCanonical(canonical)
	if !c.robotsAllowed(ctx, origin, path) {
		res.Reason = "robots_disallowed"
		res.State = CrawlSkipped
		return res
	}

	// El crawler informa un desenlace; la máquina G se aplica y valida al registrar
	// los eventos en la frontier del run (run.fetch), que es la autoridad de estado.
	// No se mantiene un estado paralelo aquí: sería una segunda fuente de verdad.

	req := contract.FetchRequest{
		URL:      cand.URL,
		Headers:  contract.HTTPHeaders{UserAgent: c.opt.UserAgent},
		MaxBytes: c.opt.MaxWireBytes + 1,
	}
	var resp *contract.FetchResponse
	for attempt := 1; ; attempt++ {
		r, err := c.opt.Fetcher.Get(ctx, req)
		if err == nil {
			resp = r
			break
		}
		ce := apperr.AsError(err)
		if ce != nil && ce.Class == contract.ClassCancelled {
			res.Reason = "cancelled"
			res.Class = contract.ClassCancelled
			res.State = CrawlPending
			return res
		}
		retryable := ce != nil && ce.Retryable
		if !retryable || attempt >= c.opt.RetryAttempts || ctx.Err() != nil {
			res.Reason = "unreachable"
			res.State = CrawlPermanentFailure
			if ce != nil {
				res.Class = ce.Class
				if ce.Code == "ssrf.blocked" {
					// Un salto bloqueado por la guarda no es «unsupported» del
					// documento: el destino no es alcanzable por política de red.
					res.Class = contract.ClassConnect
				}
			} else {
				res.Class = contract.ClassInternal
			}
			return res
		}
		if !c.sleep(ctx, c.backoff(attempt)) {
			res.Reason = "cancelled"
			res.Class = contract.ClassCancelled
			res.State = CrawlPending
			return res
		}
	}
	defer resp.Body.Close()

	ctype := normalizeMediaType(resp.Header.Get("Content-Type"))
	if !c.contentTypeAllowed(ctype) {
		res.Reason = "content_type_not_allowed"
		res.Class = contract.ClassUnsupported
		res.State = CrawlPermanentFailure
		return res
	}

	wire, wireTruncated, err := readCapped(resp.Body, c.opt.MaxWireBytes)
	if err != nil {
		ce := apperr.FromNet("read", err)
		res.Reason = "unreachable"
		res.Class = ce.Class
		res.State = CrawlPermanentFailure
		return res
	}

	body, truncated, derr := decodeBody(wire, c.opt.MaxDocumentBytes)
	if derr != nil {
		res.Reason = "unreachable"
		res.Class = contract.ClassConnect
		res.State = CrawlPermanentFailure
		return res
	}
	truncated = truncated || wireTruncated

	reason := ""
	if truncated {
		reason = "size_exceeded"
	}
	hash := contract.Fingerprint(string(body))
	if !truncated {
		if !c.claimBody(hash) {
			res.Reason = "cycle_content"
			res.State = CrawlSkipped
			res.Truncated = true
			return res
		}
	}

	res.Document = &Document{
		URL:         cand.URL,
		Canonical:   canonical,
		FinalURL:    resp.FinalURL,
		ContentType: ctype,
		Body:        body,
		SHA256:      hash,
		Truncated:   truncated,
		WireBytes:   int64(len(wire)),
	}
	res.Truncated = truncated
	res.Reason = reason
	res.State = CrawlFetched
	return res
}

// claimURL registra una URL canónica; devuelve false si ya se había visto (ciclo).
func (c *Crawler) claimURL(canonical string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.seenURL[canonical]; ok {
		return false
	}
	c.seenURL[canonical] = struct{}{}
	return true
}

// claimBody registra la huella de un cuerpo completo; false si ya existía.
func (c *Crawler) claimBody(hash string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.seenBody[hash]; ok {
		return false
	}
	c.seenBody[hash] = struct{}{}
	return true
}

// robotsAllowed consulta y cachea robots.txt por origen. 4xx se interpreta como
// «sin restricciones»; 5xx o fallo de red como «todo prohibido» (RFC 9309 §2.3.1).
func (c *Crawler) robotsAllowed(ctx context.Context, origin, path string) bool {
	entry := c.robotsFor(ctx, origin)
	switch {
	case entry.denyAll:
		return false
	case entry.allowAll:
		return true
	}
	return entry.policy.Allowed(path, c.opt.UserAgent)
}

func (c *Crawler) robotsFor(ctx context.Context, origin string) *robotsEntry {
	c.mu.Lock()
	if e, ok := c.robots[origin]; ok && c.opt.Clock().Sub(e.fetchedAt) < c.opt.RobotsTTL {
		c.mu.Unlock()
		return e
	}
	c.mu.Unlock()

	entry := &robotsEntry{fetchedAt: c.opt.Clock()}
	req := contract.FetchRequest{
		URL:      origin + "/robots.txt",
		Headers:  contract.HTTPHeaders{UserAgent: c.opt.UserAgent},
		MaxBytes: robotsMaxBytes,
	}
	resp, err := c.opt.Fetcher.Get(ctx, req)
	if err != nil {
		ce := apperr.AsError(err)
		// RFC 9309 §2.3.1: un 4xx significa «sin restricciones»; un 5xx o un fallo
		// de red significa «todo prohibido». El código tipado lleva el status.
		if ce != nil && strings.HasPrefix(ce.Code, "http.4") {
			entry.allowAll = true
		} else {
			entry.denyAll = true
		}
	} else {
		body, _, rerr := readCapped(resp.Body, robotsMaxBytes)
		_ = resp.Body.Close()
		if rerr != nil {
			entry.denyAll = true
		} else {
			entry.policy = ParseRobots(body)
		}
	}

	c.mu.Lock()
	c.robots[origin] = entry
	c.mu.Unlock()
	return entry
}

func (c *Crawler) backoff(attempt int) time.Duration {
	// `Base·Factorⁿ` con jitter `±Jitter·d` y tope `Cap` (02 §4.1). Factor y jitter
	// salen de `discovery.retry_backoff`; no hay constantes escondidas aquí.
	d := float64(c.opt.RetryBase) * math.Pow(c.opt.RetryFactor, float64(attempt-1))
	if d <= 0 || d > float64(c.opt.RetryCap) {
		d = float64(c.opt.RetryCap)
	}
	if d <= 0 {
		return 0
	}
	if c.opt.RetryJitter > 0 {
		c.mu.Lock()
		delta := (c.rng.Float64()*2 - 1) * c.opt.RetryJitter * d
		c.mu.Unlock()
		d += delta
	}
	return time.Duration(d)
}

// sleep espera el backoff respetando la cancelación. false si el contexto terminó.
func (c *Crawler) sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// readCapped lee hasta max+1 bytes y marca truncamiento si excede. Nunca lee el
// resto del cuerpo: un documento de 12 MiB no se descarga entero.
func readCapped(r io.Reader, max int64) ([]byte, bool, error) {
	buf, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(buf)) > max {
		return buf[:max], true, nil
	}
	return buf, false, nil
}

// decodeBody detecta la compresión por contenido (nunca por Content-Encoding) y
// acota los bytes descomprimidos al techo del documento.
func decodeBody(wire []byte, max int64) ([]byte, bool, error) {
	if len(wire) >= 2 && wire[0] == 0x1f && wire[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(wire))
		if err != nil {
			return nil, false, err
		}
		defer zr.Close()
		return decodeLimited(zr, max)
	}
	if len(wire) >= 2 && wire[0] == 0x78 && (int(wire[0])<<8|int(wire[1]))%31 == 0 {
		zr, err := zlib.NewReader(bytes.NewReader(wire))
		if err != nil {
			return nil, false, err
		}
		defer zr.Close()
		return decodeLimited(zr, max)
	}
	if int64(len(wire)) > max {
		return wire[:max], true, nil
	}
	return wire, false, nil
}

func decodeLimited(r io.Reader, max int64) ([]byte, bool, error) {
	buf, truncated, err := readCapped(r, max)
	if err != nil {
		// Un techo alcanzado no produce error: readCapped devuelve truncated=true con
		// nil. Un error aquí es un corte real del flujo.
		return nil, false, err
	}
	return buf, truncated, nil
}

// normalizeMediaType extrae el tipo de medio en minúsculas, sin parámetros.
func normalizeMediaType(v string) string {
	if v == "" {
		return ""
	}
	mt, _, err := mime.ParseMediaType(v)
	if err != nil {
		if i := strings.IndexByte(v, ';'); i >= 0 {
			v = v[:i]
		}
		return strings.ToLower(strings.TrimSpace(v))
	}
	return strings.ToLower(mt)
}

// allowedContentTypes es la lista cerrada de 03 §5. Una respuesta sin Content-Type
// se admite: el tipo es una pista y el formato se decide por contenido.
var allowedContentTypes = map[string]bool{
	"":                              true,
	"text/plain":                    true,
	"text/html":                     true,
	"application/xhtml+xml":         true,
	"application/xml":               true,
	"text/xml":                      true,
	"application/vnd.apple.mpegurl": true,
	"application/x-mpegurl":         true,
	"audio/x-mpegurl":               true,
	"audio/mpegurl":                 true,
	"application/dash+xml":          true,
	"video/mp2t":                    true,
	"application/octet-stream":      true,
	"application/json":              true,
}

func allowedContentType(ct string) bool { return allowedContentTypes[ct] }

// defaultAllowedContentTypes es la lista cerrada documentada, explicitada como
// default. Ninguna decisión de fetch usa el mapa directamente: siempre pasa por
// la allowlist configurada del crawler (N-02).
func defaultAllowedContentTypes() []string {
	out := make([]string, 0, len(allowedContentTypes))
	for ct := range allowedContentTypes {
		out = append(out, ct)
	}
	sort.Strings(out)
	return out
}

// contentTypeAllowed aplica la allowlist configurada. Un subconjunto restrictivo
// cambia el comportamiento observable del crawler; el tipo se normaliza antes.
func (c *Crawler) contentTypeAllowed(ct string) bool {
	for _, allowed := range c.opt.AllowedContentTypes {
		if strings.EqualFold(strings.TrimSpace(allowed), ct) {
			return true
		}
	}
	return false
}

// KnownContentType informa si el tipo (sin parámetros, en minúsculas) pertenece a la
// lista cerrada de 03 §5. Es la única fuente de verdad que usa la validación de
// configuración para aceptar subconjuntos restrictivos de discovery.allowed_content_types.
func KnownContentType(ct string) bool { return allowedContentType(ct) }

// splitCanonical separa el origen de la ruta+query de una clave canónica.
func splitCanonical(canonical string) (origin, path string) {
	i := strings.Index(canonical, "://")
	if i < 0 {
		return canonical, "/"
	}
	rest := canonical[i+3:]
	origin = canonical[:i+3]
	if j := strings.IndexAny(rest, "/?"); j >= 0 {
		origin += rest[:j]
		path = rest[j:]
	} else {
		origin += rest
		path = "/"
	}
	if strings.HasPrefix(path, "?") {
		path = "/" + path
	}
	return origin, path
}

func reasonForCanonical(code string) string {
	switch code {
	case "scheme.not_allowed":
		return "scheme_not_allowed"
	case "url.idn_invalid", "url.userinfo":
		return "unreachable"
	default:
		return "scheme_not_allowed"
	}
}
