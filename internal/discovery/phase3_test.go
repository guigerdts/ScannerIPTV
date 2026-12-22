package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"scanneriptv/internal/transport"
)

// N-02 (P-N02/P-CFG-01): la allowlist configurada cambia la decisión real del
// crawler; el mapa fijo ya no decide por sí solo.
func TestCrawlerEnforcesConfiguredContentTypes(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts\n"))
	})
	mux.HandleFunc("/json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"channels":[]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{
		UserAgent:           UserAgent("test"),
		AllowedContentTypes: []string{"application/json"},
	})
	blocked := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/html"})
	if blocked.Reason != "content_type_not_allowed" || blocked.Document != nil {
		t.Fatalf("text/html debía ser rechazado: %#v", blocked)
	}
	allowed := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/json"})
	if allowed.Document == nil {
		t.Fatalf("application/json debía aceptarse: %#v", allowed)
	}
	// KnownContentType sigue siendo la fuente de verdad de la validación de config.
	if !KnownContentType("application/json") || KnownContentType("application/x-rar") {
		t.Fatal("KnownContentType cambió su contrato")
	}
}

// N-03 (P-N03): crawler y proveedores comparten un único User-Agent contractual.
func TestSingleUserAgentAcrossCrawlerAndProviders(t *testing.T) {
	if got := UserAgent("v0.4.0"); got != "iptvscan/v0.4.0" {
		t.Fatalf("UserAgent = %q", got)
	}
	if got := UserAgent(""); got != "iptvscan" {
		t.Fatalf("UserAgent sin versión = %q", got)
	}
	var mu sync.Mutex
	var agents []string
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/index.html", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		agents = append(agents, r.UserAgent())
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<a href="/one.m3u">uno</a><a href="/two.m3u">dos</a>`))
	})
	mux.HandleFunc("/one.m3u", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		agents = append(agents, r.UserAgent())
		mu.Unlock()
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts\n"))
	})
	mux.HandleFunc("/two.m3u", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		agents = append(agents, r.UserAgent())
		mu.Unlock()
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,B\nhttp://127.0.0.1:1/b.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ua := UserAgent("v0.4.0")
	f := loopbackFetcher(2*time.Second, 2, nil)
	fetcherBuilder := func(s transport.Settings) *transport.Fetcher { return f }
	_ = fetcherBuilder // el proveedor y el crawler reciben el mismo fetcher de prueba
	provider := NewWebIndex(WebIndexOptions{
		ID: "webindex", Indexes: []string{srv.URL + "/index.html"}, UserAgent: ua,
		Fetcher: f, MaxBytes: 1 << 20,
		AllowedContentTypes: []string{"text/html", "audio/x-mpegurl"},
	})
	st := testRunSettings()
	st.MaxDocuments = 2
	st.MaxChannels = 1
	st.AllowedContentTypes = []string{"text/html", "audio/x-mpegurl"}
	_, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{provider}, Seeds: []string{"iptv"},
		StateDir: t.TempDir(), RunID: "run-ua", Now: fixedNow, UserAgent: ua,
		Crawler: testCrawler(f, CrawlerOptions{UserAgent: ua, AllowedContentTypes: st.AllowedContentTypes}),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(agents) < 2 {
		t.Fatalf("pocas peticiones observadas: %v", agents)
	}
	for _, got := range agents {
		if got != ua {
			t.Fatalf("User-Agent inconsistente: %q, quiero %q (%v)", got, ua, agents)
		}
	}
}
