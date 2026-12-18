package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

func testFetcher(allowLoopback bool) *Fetcher {
	return New(Settings{
		AllowLoopback: allowLoopback,
		DNS:           2 * time.Second,
		Connect:       2 * time.Second,
		TLS:           2 * time.Second,
		Read:          2 * time.Second,
		MaxRedirects:  3,
	})
}

func mustGet(t *testing.T, f *Fetcher, url string) (*contract.FetchResponse, error) {
	t.Helper()
	return f.Get(context.Background(), contract.FetchRequest{URL: url})
}

func TestGetReturnsBodyAndFinalURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("UA vacío: Go pone uno por defecto si no se fija")
		}
		_, _ = io.WriteString(w, "#EXTM3U\n")
	}))
	defer srv.Close()

	resp, err := mustGet(t, testFetcher(true), srv.URL)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leer cuerpo: %v", err)
	}
	if string(body) != "#EXTM3U\n" {
		t.Errorf("cuerpo: %q", body)
	}
	if resp.FinalURL == "" {
		t.Error("FinalURL vacío")
	}
}

func TestGetLoopbackBlockedByDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	_, err := mustGet(t, testFetcher(false), srv.URL)
	if err == nil {
		t.Fatal("loopback debía bloquearse")
	}
	ce := apperr.AsError(err)
	if ce == nil || ce.Class != contract.ClassUnsupported {
		t.Fatalf("clase esperada unsupported, got %#v", ce)
	}
	if !strings.Contains(ce.Code, "ssrf") {
		t.Errorf("código: %s", ce.Code)
	}
}

func TestGetStatusClassification(t *testing.T) {
	cases := []struct {
		status    int
		class     contract.ErrorClass
		retryable bool
	}{
		{400, contract.ClassHTTPStatus, false},
		{401, contract.ClassAuth, false},
		{403, contract.ClassAuth, false},
		{404, contract.ClassHTTPStatus, false},
		{410, contract.ClassHTTPStatus, false},
		{500, contract.ClassHTTPStatus, true},
		{503, contract.ClassHTTPStatus, true},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, strings.Repeat("x", 4096))
			}))
			defer srv.Close()
			_, err := mustGet(t, testFetcher(true), srv.URL)
			if err == nil {
				t.Fatalf("status %d debía fallar", tc.status)
			}
			ce := apperr.AsError(err)
			if ce == nil {
				t.Fatalf("sin error tipado: %v", err)
			}
			if ce.Class != tc.class {
				t.Errorf("clase: got %s want %s", ce.Class, tc.class)
			}
			if ce.Retryable != tc.retryable {
				t.Errorf("retryable: got %v want %v", ce.Retryable, tc.retryable)
			}
		})
	}
}

func TestGetRespectsRetryAfter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	_, err := mustGet(t, testFetcher(true), srv.URL)
	if err == nil {
		t.Fatal("429 debía fallar")
	}
	after, ok := apperr.AsRetryAfter(err)
	if !ok {
		t.Fatalf("sin Retry-After: %v", err)
	}
	if after != 2*time.Second {
		t.Errorf("Retry-After: %v", after)
	}
	ce := apperr.AsError(err)
	if ce == nil || !ce.Retryable {
		t.Errorf("429 debe ser reintentable: %#v", ce)
	}
}

func TestRedirectLimit(t *testing.T) {
	var hops atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hops.Add(1)
		if n > 10 {
			t.Error("demasiadas peticiones")
			return
		}
		http.Redirect(w, r, "/next", http.StatusFound)
	}))
	defer srv.Close()

	_, err := mustGet(t, testFetcher(true), srv.URL)
	if err == nil {
		t.Fatal("debía cortar por límite de redirecciones")
	}
	ce := apperr.AsError(err)
	if ce == nil || !strings.Contains(ce.Error(), "redirecciones") && ce.Class == "" {
		t.Logf("error: %v", err)
	}
}

func TestRedirectPreservesFinalURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/final" {
			_, _ = io.WriteString(w, "ok")
			return
		}
		http.Redirect(w, r, "/final", http.StatusMovedPermanently)
	}))
	defer srv.Close()

	resp, err := mustGet(t, testFetcher(true), srv.URL+"/start")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	if !strings.HasSuffix(resp.FinalURL, "/final") {
		t.Errorf("FinalURL: %s", resp.FinalURL)
	}
}

func TestReadLimited(t *testing.T) {
	if _, err := ReadLimited(strings.NewReader("12345"), 4); err == nil {
		t.Fatal("debía exceder el límite")
	} else if ce := apperr.AsError(err); ce == nil || ce.Class != contract.ClassLimit {
		t.Fatalf("clase: %#v", ce)
	}
	buf, err := ReadLimited(strings.NewReader("1234"), 4)
	if err != nil {
		t.Fatalf("lectura exacta: %v", err)
	}
	if string(buf) != "1234" {
		t.Errorf("buf: %q", buf)
	}
}

func TestRetryPolicyRetriesTransientThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	f := testFetcher(true)
	policy := NewRetryPolicy(3, time.Millisecond, 5*time.Millisecond, 2*time.Second, 1)
	resp, attempts, err := policy.Do(context.Background(), func(ctx context.Context) (*contract.FetchResponse, error) {
		return f.Get(ctx, contract.FetchRequest{URL: srv.URL})
	})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	if attempts != 2 {
		t.Errorf("intentos: %d", attempts)
	}
}

func TestRetryPolicyDoesNotRetryAuth(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	f := testFetcher(true)
	policy := NewRetryPolicy(3, time.Millisecond, 5*time.Millisecond, 2*time.Second, 1)
	_, attempts, err := policy.Do(context.Background(), func(ctx context.Context) (*contract.FetchResponse, error) {
		return f.Get(ctx, contract.FetchRequest{URL: srv.URL})
	})
	if err == nil {
		t.Fatal("403 debía fallar")
	}
	if attempts != 1 || calls.Load() != 1 {
		t.Errorf("403 no debe reintentarse: attempts=%d calls=%d", attempts, calls.Load())
	}
}

func TestRetryPolicyStopsWhenTotalTimeoutExceededByRetryAfter(t *testing.T) {
	f := func(context.Context) (*contract.FetchResponse, error) {
		return nil, apperr.WithRetryAfter(
			apperr.New(contract.ClassHTTPStatus, "fetch", "http.429", true, "tasa"),
			10*time.Second,
		)
	}
	policy := NewRetryPolicy(3, time.Millisecond, time.Millisecond, 100*time.Millisecond, 1)
	_, attempts, err := policy.Do(context.Background(), f)
	if err == nil {
		t.Fatal("debía fallar")
	}
	if attempts != 1 {
		t.Errorf("Retry-After mayor al presupuesto no debe esperar: attempts=%d", attempts)
	}
}

// TestClassifyGuardErrorDNS fija la taxonomía: una resolución DNS fallida debe ser
// un fallo de red (network_error), nunca incompatible. Un destino interno bloqueado
// sigue siendo incompatible (ssrf.blocked).
func TestClassifyGuardErrorDNS(t *testing.T) {
	dns := &net.DNSError{Err: "no such host", Name: "no-existe.invalid", IsNotFound: true}
	ce := classifyGuardError(dns)
	if ce.Class != contract.ClassDNS {
		t.Fatalf("DNS fallido debe ser %q, fue %q", contract.ClassDNS, ce.Class)
	}
	if ce.Code != "dns.not_found" {
		t.Errorf("código esperado dns.not_found, fue %q", ce.Code)
	}

	blocked := classifyGuardError(errors.New("destino private bloqueado: 10.0.0.1"))
	if blocked.Class != contract.ClassUnsupported || blocked.Code != "ssrf.blocked" {
		t.Fatalf("bloqueo SSRF debe ser unsupported/ssrf.blocked, fue %q/%q", blocked.Class, blocked.Code)
	}
}

func TestDialChecksPortAndTLS(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	f := testFetcher(true)
	addr := "http://" + ln.Addr().String()
	if err := f.Dial(context.Background(), addr); err != nil {
		t.Fatalf("Dial: %v", err)
	}
	if err := testFetcher(false).Dial(context.Background(), addr); err == nil {
		t.Fatal("Dial debía bloquear loopback")
	}
}

func TestGetNoProxyFromEnvironment(t *testing.T) {
	// El transporte fija Proxy: nil; un proxy ambiental no debe interceptar.
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "directo")
	}))
	defer srv.Close()
	resp, err := mustGet(t, testFetcher(true), srv.URL)
	if err != nil {
		t.Fatalf("proxy ambiental no debe usarse: %v", err)
	}
	defer resp.Body.Close()
}

func TestGetRedactsURLInErrorDetail(t *testing.T) {
	// Un host inexistente produce error clasificado; el detalle nunca debe traer query.
	f := testFetcher(true)
	_, err := f.Get(context.Background(), contract.FetchRequest{
		URL: "http://127.0.0.1:1/secret/path?token=abc123&user=pepe",
	})
	if err == nil {
		t.Fatal("debía fallar")
	}
	ce := apperr.AsError(err)
	if ce == nil {
		t.Fatalf("sin error tipado: %v", err)
	}
	if strings.Contains(ce.Error(), "abc123") || strings.Contains(ce.Error(), "pepe") {
		t.Errorf("error filtra secretos: %s", ce.Error())
	}
	if errors.Is(err, context.Canceled) {
		t.Errorf("no es cancelación")
	}
}

func redirectFetcher(max int) *Fetcher {
	return New(Settings{
		AllowLoopback: true,
		DNS:           2 * time.Second,
		Connect:       2 * time.Second,
		TLS:           2 * time.Second,
		Read:          2 * time.Second,
		MaxRedirects:  max,
	})
}

// redirectChain sirve /n con n saltos hasta /0, que responde "ok".
func redirectChain(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n int
		if _, err := fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/"), "%d", &n); err != nil || n <= 0 {
			_, _ = io.WriteString(w, "ok")
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/%d", n-1), http.StatusFound)
	}))
	return srv
}

// Regresión: max_redirects=0 significa "no seguir ninguna" (rango 0–20, doc 03 §1).
func TestMaxRedirectsZeroRejectsRedirect(t *testing.T) {
	srv := redirectChain(t)
	defer srv.Close()
	_, err := mustGet(t, redirectFetcher(0), srv.URL+"/1")
	if err == nil {
		t.Fatal("max_redirects=0 no debe seguir una redirección")
	}
}

// Regresión: el límite es exacto, no un off-by-one.
func TestMaxRedirectsExactBoundary(t *testing.T) {
	srv := redirectChain(t)
	defer srv.Close()
	if _, err := mustGet(t, redirectFetcher(2), srv.URL+"/2"); err != nil {
		t.Fatalf("dos redirecciones con límite 2 debían permitirse: %v", err)
	}
	if _, err := mustGet(t, redirectFetcher(2), srv.URL+"/3"); err == nil {
		t.Fatal("tres redirecciones con límite 2 debían rechazarse")
	}
}

// Regresión MEDIO (slow-loris): el cuerpo no puede retener la corrida. Si el
// servidor deja de entregar bytes, la lectura termina en un timeout reintentable.
func TestBodyIdleTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = io.WriteString(w, "primeros bytes")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	f := New(Settings{
		AllowLoopback: true,
		DNS:           2 * time.Second,
		Connect:       2 * time.Second,
		TLS:           2 * time.Second,
		Read:          150 * time.Millisecond,
		MaxRedirects:  3,
	})
	resp, err := mustGet(t, f, srv.URL)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()

	_, err = io.ReadAll(resp.Body)
	ce := apperr.AsError(err)
	if ce == nil {
		t.Fatalf("se esperaba un error tipado, llegó %v", err)
	}
	if ce.Class != contract.ClassTimeout || !ce.Retryable {
		t.Fatalf("clase=%s retryable=%v, se esperaba timeout reintentable", ce.Class, ce.Retryable)
	}
}

// Un cuerpo que fluye no debe disparar el vigilante.
// El flujo dura más que el silencio permitido para que el caso siga siendo
// significativo (sin reprogramar en cada lectura, el vigilante dispararía a
// mitad del flujo), pero el margen frente a pausas del planificador es amplio:
// en este entorno un time.Sleep(40ms) aislado puede tardar más de 400ms y con
// un silencio de 200ms el servidor de prueba disparaba falsos positivos.
func TestBodyIdleTimeoutDoesNotFireOnActiveStream(t *testing.T) {
	const (
		silence = 2 * time.Second
		chunks  = 60
		gap     = 40 * time.Millisecond
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		for i := 0; i < chunks; i++ {
			if _, err := io.WriteString(w, "dato"); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(gap)
		}
	}))
	defer srv.Close()

	f := New(Settings{
		AllowLoopback: true,
		DNS:           2 * time.Second,
		Connect:       2 * time.Second,
		TLS:           2 * time.Second,
		Read:          silence,
		MaxRedirects:  3,
	})
	resp, err := mustGet(t, f, srv.URL)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("lectura de un flujo activo no debe fallar: %v", err)
	}
	if len(got) != chunks*len("dato") {
		t.Fatalf("bytes: %d, se esperaban %d", len(got), chunks*len("dato"))
	}
}

// DEF-03 (S3/CA-10): FirstByte mide desde el inicio del intento hasta el primer byte
// del cuerpo 2xx, incluye redirecciones internas del intento y no altera los bytes.
func TestGetFirstByteObservedWithDelayAndRedirect(t *testing.T) {
	const delay = 40 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/body", http.StatusFound)
		case "/body":
			time.Sleep(delay)
			_, _ = io.WriteString(w, "datos")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	f := testFetcher(true)
	resp, err := f.Get(context.Background(), contract.FetchRequest{URL: srv.URL + "/start"})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("leer cuerpo: %v", err)
	}
	if string(body) != "datos" {
		t.Fatalf("el observador alteró el cuerpo: %q", body)
	}
	if resp.FirstByte < delay/2 {
		t.Fatalf("FirstByte=%v, debía incluir el retardo del recurso final (%v)", resp.FirstByte, delay)
	}
	if resp.FirstByte > 2*time.Second {
		t.Fatalf("FirstByte irrazonable: %v", resp.FirstByte)
	}

	dresp, err := f.GetDetailed(context.Background(), contract.FetchRequest{URL: srv.URL + "/body"})
	if err != nil {
		t.Fatalf("GetDetailed: %v", err)
	}
	_, _ = io.Copy(io.Discard, dresp.Body)
	_ = dresp.Body.Close()
	if dresp.FirstByte < delay/2 {
		t.Fatalf("GetDetailed.FirstByte=%v, debía incluir el retardo", dresp.FirstByte)
	}
}

// Un cuerpo vacío no tiene primer byte observado: FirstByte queda en 0.
func TestGetFirstByteZeroOnEmptyBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	f := testFetcher(true)
	resp, err := f.Get(context.Background(), contract.FetchRequest{URL: srv.URL})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if len(body) != 0 {
		t.Fatalf("cuerpo inesperado: %q", body)
	}
	if resp.FirstByte != 0 {
		t.Fatalf("FirstByte=%v, un cuerpo vacío no observa primer byte", resp.FirstByte)
	}
}

// Una respuesta no-2xx no envuelve el cuerpo: GetDetailed deja FirstByte en 0.
func TestGetDetailedFirstByteZeroOnNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond)
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "no")
	}))
	defer srv.Close()

	f := testFetcher(true)
	resp, err := f.GetDetailed(context.Background(), contract.FetchRequest{URL: srv.URL})
	if err != nil {
		t.Fatalf("GetDetailed: %v", err)
	}
	defer resp.Body.Close()
	if resp.Status != http.StatusNotFound {
		t.Fatalf("status=%d", resp.Status)
	}
	if resp.FirstByte != 0 {
		t.Fatalf("FirstByte=%v, una respuesta no-2xx no mide TTFB", resp.FirstByte)
	}
}

// DEF-03 (S3/CA-10, N4): FirstByte mide solo el intento exitoso. La prueba usa
// compuertas controladas: el intento fallido se retiene 300 ms y el exitoso
// 80 ms antes de entregar el primer byte. No depende de un límite absoluto de
// velocidad de la máquina, sino de la diferencia entre ambas compuertas.
func TestRetryFirstByteMeasuresOnlySuccessfulAttempt(t *testing.T) {
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	secondStarted := make(chan struct{})
	releaseSecond := make(chan struct{})
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(firstStarted)
			<-releaseFirst
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		close(secondStarted)
		<-releaseSecond
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	f := testFetcher(true)
	policy := NewRetryPolicy(3, time.Millisecond, time.Millisecond, 5*time.Second, 1)
	type outcome struct {
		resp     *contract.FetchResponse
		attempts int
		err      error
	}
	done := make(chan outcome, 1)
	start := time.Now()
	go func() {
		resp, attempts, err := policy.Do(context.Background(), func(ctx context.Context) (*contract.FetchResponse, error) {
			return f.Get(ctx, contract.FetchRequest{URL: srv.URL})
		})
		done <- outcome{resp: resp, attempts: attempts, err: err}
	}()

	const failedHeld = 300 * time.Millisecond
	const successHeld = 80 * time.Millisecond
	<-firstStarted
	time.Sleep(failedHeld)
	close(releaseFirst)
	<-secondStarted
	time.Sleep(successHeld)
	close(releaseSecond)

	res := <-done
	total := time.Since(start)
	if res.err != nil {
		t.Fatalf("Do: %v", res.err)
	}
	if res.resp == nil {
		t.Fatal("sin respuesta")
	}
	_, _ = io.Copy(io.Discard, res.resp.Body)
	_ = res.resp.Body.Close()
	if res.attempts != 2 {
		t.Fatalf("intentos=%d, se esperaba 2", res.attempts)
	}
	if total <= failedHeld {
		t.Fatalf("el intento fallido debió consumir tiempo: total=%v", total)
	}
	// El primer byte del intento exitoso incluye su compuerta controlada; si
	// incluyera el fallo o el backoff sería del orden de `total`, no de `successHeld`.
	if res.resp.FirstByte < successHeld {
		t.Fatalf("FirstByte=%v no incluyó la compuerta del intento exitoso (%v)", res.resp.FirstByte, successHeld)
	}
	if res.resp.FirstByte >= total-failedHeld/2 {
		t.Fatalf("FirstByte=%v incluyó el intento fallido o el backoff (total=%v)", res.resp.FirstByte, total)
	}
}
