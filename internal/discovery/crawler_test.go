package discovery

import (
	"bytes"
	"compress/gzip"
	"context"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// --- helpers ---------------------------------------------------------------

func loopbackFetcher(read time.Duration, redirects int, obs func(net.IP)) *transport.Fetcher {
	if read <= 0 {
		read = 2 * time.Second
	}
	return transport.New(transport.Settings{
		AllowLoopback: true,
		DNS:           2 * time.Second,
		Connect:       2 * time.Second,
		TLS:           2 * time.Second,
		Read:          read,
		MaxRedirects:  redirects,
		DialObserver:  obs,
		UserAgent:     "iptvscan-test",
	})
}

func testCrawler(f *transport.Fetcher, opt CrawlerOptions) *Crawler {
	opt.Fetcher = f
	if opt.UserAgent == "" {
		opt.UserAgent = "iptvscan-test"
	}
	if opt.RetryBase == 0 {
		opt.RetryBase = 5 * time.Millisecond
	}
	if opt.RetryAttempts == 0 {
		opt.RetryAttempts = 2
	}
	return NewCrawler(opt)
}

// robots404 deja pasar robots.txt como ausente (sin restricciones).
func robots404(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/robots.txt" {
		http.NotFound(w, r)
		return true
	}
	return false
}

// --- T-CRW-01…03: canonicalización ----------------------------------------

func TestCanonicalKeyPreservesQueryBytes(t *testing.T) {
	raw := "HTTP://Example.COM:80/list.m3u?b=2&a=%2F&z=%20#frag"
	key, err := CanonicalKey(raw)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	want := "http://example.com/list.m3u?b=2&a=%2F&z=%20"
	if key != want {
		t.Fatalf("clave = %q, quiero %q", key, want)
	}
	if !strings.Contains(raw, "#frag") {
		t.Fatal("la URL raw no debe modificarse")
	}
}

func TestCanonicalKeyHostCaseInsensitive(t *testing.T) {
	a, _ := CanonicalKey("http://EXAMPLE.COM/a")
	b, _ := CanonicalKey("http://example.com/a")
	if a != b {
		t.Fatalf("claves distintas: %q / %q", a, b)
	}
	// El punto final del host no crea una segunda clave.
	c, _ := CanonicalKey("http://example.com./a")
	if c != a {
		t.Fatalf("punto final no normalizado: %q", c)
	}
}

func TestCanonicalKeyIDNPunycode(t *testing.T) {
	key, err := CanonicalKey("http://münchen.example/x")
	if err != nil {
		t.Fatal(err)
	}
	if key != "http://xn--mnchen-3ya.example/x" {
		t.Fatalf("punycode = %q", key)
	}
}

func TestCanonicalKeyRejectsOtherSchemes(t *testing.T) {
	if _, err := CanonicalKey("ftp://example.com/x"); err == nil || err.Class != contract.ClassUnsupported {
		t.Fatalf("esquema no rechazado: %v", err)
	}
	if _, err := CanonicalKey("http://user:pass@example.com/x"); err == nil || err.Code != "url.userinfo" {
		t.Fatalf("userinfo no rechazado: %v", err)
	}
	// El puerto default se omite y el no-default se conserva.
	a, _ := CanonicalKey("http://example.com:80/x")
	b, _ := CanonicalKey("http://example.com/x")
	if a != b {
		t.Fatalf("puerto default no omitido: %q / %q", a, b)
	}
	c, _ := CanonicalKey("http://example.com:8080/x")
	if c != "http://example.com:8080/x" {
		t.Fatalf("puerto no-default perdido: %q", c)
	}
}

// --- T-CRW-04: robots.txt incondicional ------------------------------------

func TestRobotsDisallowed(t *testing.T) {
	var docHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			_, _ = w.Write([]byte("User-agent: *\nDisallow: /secret\n"))
		case "/secret/list.m3u":
			docHits++
			_, _ = w.Write([]byte("#EXTM3U\n"))
		}
	}))
	defer srv.Close()

	c := testCrawler(loopbackFetcher(0, 0, nil), CrawlerOptions{})
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/secret/list.m3u"})
	if res.Reason != "robots_disallowed" || res.State != CrawlSkipped {
		t.Fatalf("resultado = %+v", res)
	}
	if docHits != 0 {
		t.Fatalf("se descargó una ruta prohibida (%d)", docHits)
	}
}

func TestRobotsLongestMatchAllowWins(t *testing.T) {
	r := ParseRobots([]byte("User-agent: *\nDisallow: /a\nAllow: /a/public\n"))
	if !r.Allowed("/a/public/x", "ua") {
		t.Fatal("Allow más específico no ganó")
	}
	if r.Allowed("/a/private", "ua") {
		t.Fatal("Disallow no aplicado")
	}
	// Un 5xx de robots.txt se interpreta como todo prohibido.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()
	c := testCrawler(loopbackFetcher(0, 0, nil), CrawlerOptions{})
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/x"})
	if res.Reason != "robots_disallowed" {
		t.Fatalf("robots 5xx no bloqueó: %+v", res)
	}
}

// --- T-CRW-05: redirección a IP privada bloqueada --------------------------

func TestRedirectToPrivateBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer srv.Close()

	c := testCrawler(loopbackFetcher(0, 5, nil), CrawlerOptions{})
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/x"})
	if res.State != CrawlPermanentFailure || res.Reason != "unreachable" {
		t.Fatalf("resultado = %+v", res)
	}
}

// --- T-CRW-06: cabeceras en cambio de origen -------------------------------

func TestCrossOriginHeadersStripped(t *testing.T) {
	var mu sync.Mutex
	var seen http.Header
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = r.Header.Clone()
		mu.Unlock()
		_, _ = w.Write([]byte("#EXTM3U\n"))
	}))
	defer srvB.Close()
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srvB.URL+"/list.m3u", http.StatusFound)
	}))
	defer srvA.Close()

	f := loopbackFetcher(0, 3, nil)
	_, err := f.Get(context.Background(), contract.FetchRequest{
		URL: srvA.URL,
		Headers: contract.HTTPHeaders{
			UserAgent: "ua-test",
			Referer:   "https://a.example/",
			Extra: [][2]string{
				{"Authorization", "Bearer secreto"},
				{"Proxy-Authorization", "Basic x"},
				{"Cookie", "sid=1"},
				{"X-Custom", "valor"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, h := range []string{"Authorization", "Proxy-Authorization", "Cookie", "X-Custom"} {
		if v := seen.Get(h); v != "" {
			t.Fatalf("%s viajó a otro origen: %q", h, v)
		}
	}
	if seen.Get("User-Agent") != "ua-test" || seen.Get("Accept") != "*/*" {
		t.Fatalf("allowlist perdida: %v", seen)
	}
}

// T-CRW-06 (crawler): un salto a otro origen no transporta credenciales.
func TestCrawlerCrossOriginHop(t *testing.T) {
	var mu sync.Mutex
	var seen http.Header
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = r.Header.Clone()
		mu.Unlock()
		_, _ = w.Write([]byte("#EXTM3U\n"))
	}))
	defer srvB.Close()
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		http.Redirect(w, r, srvB.URL+"/list.m3u", http.StatusFound)
	}))
	defer srvA.Close()

	c := testCrawler(loopbackFetcher(0, 3, nil), CrawlerOptions{})
	res := c.Fetch(context.Background(), Candidate{URL: srvA.URL + "/list.m3u"})
	if res.State != CrawlFetched || res.Document == nil {
		t.Fatalf("resultado = %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if seen.Get("Authorization") != "" || seen.Get("Cookie") != "" {
		t.Fatalf("credentiales en salto: %v", seen)
	}
	if seen.Get("User-Agent") != "iptvscan-test" {
		t.Fatalf("UA ausente: %v", seen)
	}
}

// --- T-CRW-07: documento de 12 MiB ---------------------------------------

func TestDocumentTooLargeTruncated(t *testing.T) {
	payload := bytes.Repeat([]byte("#EXTINF:-1,Canal\n"), (12<<20)/16+1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	c := testCrawler(loopbackFetcher(0, 0, nil), CrawlerOptions{MaxDocumentBytes: 10 << 20})
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/big.m3u"})
	if res.State != CrawlFetched || res.Document == nil {
		t.Fatalf("resultado = %+v", res)
	}
	if !res.Document.Truncated || res.Reason != "size_exceeded" {
		t.Fatalf("truncamiento = %v razón = %q", res.Document.Truncated, res.Reason)
	}
	if int64(len(res.Document.Body)) > 10<<20 {
		t.Fatalf("cuerpo = %d bytes", len(res.Document.Body))
	}
}

// --- T-CRW-08: Content-Type no permitido ----------------------------------

func TestContentTypeNotAllowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
	}))
	defer srv.Close()

	c := testCrawler(loopbackFetcher(0, 0, nil), CrawlerOptions{})
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/logo.png"})
	if res.Reason != "content_type_not_allowed" || res.Class != contract.ClassUnsupported {
		t.Fatalf("resultado = %+v", res)
	}
	if res.Document != nil {
		t.Fatal("documento entregado pese al tipo")
	}
}

// --- T-CRW-09/10: ciclos ---------------------------------------------------

func TestCycleURL(t *testing.T) {
	var docHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		docHits++
		_, _ = w.Write([]byte("#EXTM3U\n"))
	}))
	defer srv.Close()

	c := testCrawler(loopbackFetcher(0, 0, nil), CrawlerOptions{})
	raw := srv.URL + "/list.m3u#uno"
	if res := c.Fetch(context.Background(), Candidate{URL: raw}); res.State != CrawlFetched {
		t.Fatalf("primera = %+v", res)
	}
	// Misma URL canónica (el fragmento no cuenta): no se descarga ni se reprocesa.
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/list.m3u#dos"})
	if res.Reason != "cycle_url" || res.State != CrawlSkipped {
		t.Fatalf("segunda = %+v", res)
	}
	if docHits != 1 {
		t.Fatalf("descargas = %d", docHits)
	}
}

func TestCycleContent(t *testing.T) {
	body := "#EXTM3U\n#EXTINF:-1,Canal\nhttp://example.com/c\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c := testCrawler(loopbackFetcher(0, 0, nil), CrawlerOptions{})
	if res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/a.m3u"}); res.State != CrawlFetched {
		t.Fatalf("primera = %+v", res)
	}
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/b.m3u"})
	if res.Reason != "cycle_content" || res.State != CrawlSkipped {
		t.Fatalf("segunda = %+v", res)
	}
}

// --- T-CRW-11: más de 5 redirecciones -------------------------------------

func TestTooManyRedirects(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		var n int
		if v, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/")); err == nil {
			n = v
		}
		http.Redirect(w, r, srv.URL+"/"+strconv.Itoa(n+1), http.StatusFound)
	}))
	defer srv.Close()

	c := testCrawler(loopbackFetcher(0, 5, nil), CrawlerOptions{})
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/1"})
	if res.State != CrawlPermanentFailure || res.Reason != "unreachable" {
		t.Fatalf("resultado = %+v", res)
	}
	if res.Class != contract.ClassConnect {
		t.Fatalf("clase = %q", res.Class)
	}
}

// --- T-CRW-12: servidor lento -> timeout y reintento ----------------------

func TestSlowServerTimeoutRetries(t *testing.T) {
	// El servidor lento sigue escribiendo cuando Fetch ya agotó los reintentos y
	// volvió: el contador compartido necesita sincronización (TSAN lo detectó).
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		hits.Add(1)
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte("#EXTM3U\n"))
	}))
	defer srv.Close()

	f := loopbackFetcher(100*time.Millisecond, 0, nil)
	c := testCrawler(f, CrawlerOptions{RetryAttempts: 2, RetryBase: 5 * time.Millisecond})
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/slow.m3u"})
	if res.State != CrawlPermanentFailure {
		t.Fatalf("resultado = %+v", res)
	}
	if res.Class != contract.ClassTimeout {
		t.Fatalf("clase = %q (quiero timeout)", res.Class)
	}
	if got := hits.Load(); got < 2 {
		t.Fatalf("no se reintentó: %d intentos", got)
	}
}

// --- T-CRW-13: contexto cancelado ----------------------------------------

func TestCancelledContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		robots404(w, r)
	}))
	defer srv.Close()

	c := testCrawler(loopbackFetcher(0, 0, nil), CrawlerOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := c.Fetch(ctx, Candidate{URL: srv.URL + "/x"})
	if res.Reason != "cancelled" || res.Class != contract.ClassCancelled {
		t.Fatalf("resultado = %+v", res)
	}
	if res.State != CrawlPending {
		t.Fatalf("estado = %q (la tarea sigue pendiente)", res.State)
	}
}

// --- T-CRW-14: bomba de descompresión ------------------------------------

func TestGzipBombCapped(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	chunk := bytes.Repeat([]byte("A"), 1<<20)
	for i := 0; i < 40; i++ {
		_, _ = zw.Write(chunk)
	}
	_ = zw.Close()
	compressed := buf.Bytes()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		// El servidor miente sobre el encoding: solo se detecta por contenido.
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(compressed)
	}))
	defer srv.Close()

	c := testCrawler(loopbackFetcher(0, 0, nil), CrawlerOptions{MaxDocumentBytes: 1 << 10})
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/bomb.m3u"})
	if res.State != CrawlFetched || res.Document == nil {
		t.Fatalf("resultado = %+v", res)
	}
	if len(res.Document.Body) > 1<<10 {
		t.Fatalf("descomprimido = %d bytes (techo 1 KiB)", len(res.Document.Body))
	}
	if !res.Truncated || res.Reason != "size_exceeded" {
		t.Fatalf("truncamiento = %v razón = %q", res.Truncated, res.Reason)
	}
}

// --- T-CRW-15: pin DNS observado ------------------------------------------

func TestPinDNSObserved(t *testing.T) {
	var mu sync.Mutex
	var dialed []net.IP
	var remote string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		mu.Lock()
		remote = r.RemoteAddr
		mu.Unlock()
		_, _ = w.Write([]byte("#EXTM3U\n"))
	}))
	defer srv.Close()

	f := loopbackFetcher(0, 0, func(ip net.IP) {
		mu.Lock()
		dialed = append(dialed, ip)
		mu.Unlock()
	})
	c := testCrawler(f, CrawlerOptions{})
	if res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/x.m3u"}); res.State != CrawlFetched {
		t.Fatalf("resultado = %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(dialed) == 0 {
		t.Fatal("no se observó ninguna IP de dial")
	}
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		t.Fatal(err)
	}
	// La IP validada y fijada es exactamente la que atendió la conexión.
	if dialed[0].String() != host {
		t.Fatalf("IP validada %s != IP conectada %s", dialed[0], host)
	}
	for _, ip := range dialed {
		if urlutilClassify(ip) != "loopback" {
			t.Fatalf("IP no validada: %s", ip)
		}
	}
}

// --- T-CRW-16: pin por salto ----------------------------------------------

func TestPinPerRedirectHop(t *testing.T) {
	var mu sync.Mutex
	var dialed []net.IP
	var targetA, targetB string
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		targetB = r.RemoteAddr
		mu.Unlock()
		_, _ = w.Write([]byte("#EXTM3U\n"))
	}))
	defer srvB.Close()
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if robots404(w, r) {
			return
		}
		mu.Lock()
		targetA = r.RemoteAddr
		mu.Unlock()
		http.Redirect(w, r, srvB.URL+"/list.m3u", http.StatusFound)
	}))
	defer srvA.Close()

	f := loopbackFetcher(0, 3, func(ip net.IP) {
		mu.Lock()
		dialed = append(dialed, ip)
		mu.Unlock()
	})
	c := testCrawler(f, CrawlerOptions{})
	if res := c.Fetch(context.Background(), Candidate{URL: srvA.URL + "/x.m3u"}); res.State != CrawlFetched {
		t.Fatalf("resultado = %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	// Cada salto re-resuelve y fija su IP: hay al menos dos diales observados.
	if len(dialed) < 2 {
		t.Fatalf("diales = %d (esperaba uno por salto)", len(dialed))
	}
	if targetA == "" || targetB == "" {
		t.Fatalf("salto no observado: A=%q B=%q", targetA, targetB)
	}
	ipA, _, _ := net.SplitHostPort(targetA)
	ipB, _, _ := net.SplitHostPort(targetB)
	found := map[string]bool{}
	for _, ip := range dialed {
		found[ip.String()] = true
	}
	if !found[ipA] || !found[ipB] {
		t.Fatalf("IP observadas %v no cubren %s y %s", dialed, ipA, ipB)
	}
}

// urlutilClassify replica la clasificación pública del guard para la aserción.
func urlutilClassify(ip net.IP) string {
	switch {
	case ip.IsLoopback():
		return "loopback"
	case ip.IsPrivate():
		return "private"
	}
	return "public"
}

// T-CRAWL-31: el backoff del crawler usa factor y jitter de la configuración
// (`discovery.retry_backoff`), no constantes; sin jitter es determinista.
func TestCrawlerBackoffUsesConfiguredPolicy(t *testing.T) {
	c := NewCrawler(CrawlerOptions{
		RetryAttempts: 3,
		RetryBase:     10 * time.Millisecond,
		RetryFactor:   3,
		RetryJitter:   0,
		RetryCap:      100 * time.Millisecond,
		RetrySeed:     1,
	})
	want := []time.Duration{10 * time.Millisecond, 30 * time.Millisecond, 90 * time.Millisecond, 100 * time.Millisecond}
	for i, w := range want {
		if got := c.backoff(i + 1); got != w {
			t.Fatalf("intento %d: backoff = %v, se esperaba %v", i+1, got, w)
		}
	}
	j := NewCrawler(CrawlerOptions{
		RetryAttempts: 3,
		RetryBase:     100 * time.Millisecond,
		RetryFactor:   2,
		RetryJitter:   0.5,
		RetryCap:      time.Second,
		RetrySeed:     5,
	})
	for attempt := 1; attempt <= 2; attempt++ {
		base := time.Duration(float64(100*time.Millisecond) * math.Pow(2, float64(attempt-1)))
		got := j.backoff(attempt)
		if got < base-base/2 || got > base+base/2 {
			t.Fatalf("intento %d con jitter: %v fuera de [%v,%v]", attempt, got, base-base/2, base+base/2)
		}
	}
}
