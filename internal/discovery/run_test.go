package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/contract"
)

// stubRepoProvider entrega candidatos ya fijados, sin red.
type stubRepoProvider struct {
	id     ProviderID
	status ProviderStatus
	cands  []Candidate
	err    error
	calls  int
}

func (s *stubRepoProvider) ID() ProviderID              { return s.id }
func (s *stubRepoProvider) Capabilities() CapabilitySet { return CapRepository }
func (s *stubRepoProvider) Status() ProviderStatus      { return s.status }
func (s *stubRepoProvider) Close() error                { return nil }

func (s *stubRepoProvider) SearchRepositories(_ context.Context, _ Query, _ Page) (ResultPage, error) {
	s.calls++
	if s.err != nil {
		return ResultPage{}, s.err
	}
	return ResultPage{Candidates: s.cands}, nil
}

func testRunSettings() RunSettings {
	return RunSettings{
		MaxCandidates:           10,
		MaxDepth:                2,
		MaxDocuments:            10,
		MaxDocumentsPerProvider: 10,
		MaxDocumentsPerDomain:   10,
		MaxHosts:                10,
		Concurrency:             2,
		PerHost:                 2,
		RequestTimeout:          time.Second,
		ProviderTimeout:         2 * time.Second,
		RunTimeout:              5 * time.Second,
		MaxDocumentBytes:        DefaultMaxDocumentBytes,
		MaxWireBytes:            DefaultMaxWireBytes,
		MaxParserNodes:          DefaultMaxParserNodes,
		MaxReferences:           DefaultMaxReferences,
		RetryMaxAttempts:        1,
		Backoff:                 RetryBackoff{Base: 5 * time.Millisecond, Factor: 2, Jitter: 0, Cap: 20 * time.Millisecond},
		RobotsCacheTTL:          time.Hour,
		AllowedSchemes:          []string{"http", "https"},
		AllowedContentTypes:     []string{"", "text/plain", "application/vnd.apple.mpegurl"},
	}
}

func TestRunCrawlsSeedsAndPersistsRedactedState(t *testing.T) {
	const token = "SECRET-T0KEN"
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal Uno\nhttp://127.0.0.1:1/stream/1.ts?token=" + token + "\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	crawl := testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{})
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/list.m3u?token=" + token, Title: "lista", Provider: "github", QueryID: "q1:test"},
	}}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings:  testRunSettings(),
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   crawl,
		StateDir:  dir,
		RunID:     "run-test",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if p.calls != 1 {
		t.Fatalf("consultas: %d", p.calls)
	}
	if len(rep.Candidates) != 1 || len(rep.Documents) != 1 || len(rep.Sources) != 1 {
		t.Fatalf("informe: candidatos=%d documentos=%d fuentes=%d",
			len(rep.Candidates), len(rep.Documents), len(rep.Sources))
	}
	if rep.Documents[0].State != string(ExtractExtracted) {
		t.Fatalf("extracción: %#v", rep.Documents[0])
	}
	if rep.Sources[0].Channels != 1 {
		t.Fatalf("canales de la fuente: %#v", rep.Sources[0])
	}
	if rep.Totals.Sources != 1 || rep.Totals.Queries != 1 {
		t.Fatalf("totales: %#v", rep.Totals)
	}

	runDir := filepath.Join(dir, "run-test")
	for _, name := range []string{"frontier.jsonl", "provenance.jsonl", "run.json", "report.json"} {
		info, err := os.Stat(filepath.Join(runDir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s: permisos %o", name, info.Mode().Perm())
		}
	}
	if info, err := os.Stat(runDir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("directorio de corrida: %v %v", info, err)
	}
	for _, name := range []string{"frontier.jsonl", "provenance.jsonl", "report.json"} {
		data, err := os.ReadFile(filepath.Join(runDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), token) {
			t.Errorf("%s filtra el token: %s", name, data)
		}
	}
}

func TestRunAllProvidersFailed(t *testing.T) {
	p := &stubRepoProvider{id: "github", status: StatusEnabled,
		err: NewError("connect", "provider", "network.test", false, "caído", nil)}
	rep, err := Run(context.Background(), RunOptions{
		Settings:  testRunSettings(),
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		StateDir:  t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "proveedores") {
		t.Fatalf("error: %v", err)
	}
	if len(rep.Providers) != 1 || rep.Providers[0].Error == "" {
		t.Fatalf("el informe debe conservar el fallo: %#v", rep.Providers)
	}
}

func TestRunDryRunDoesNotQuery(t *testing.T) {
	p := &stubRepoProvider{id: "github", status: StatusEnabled}
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	rep, err := Run(context.Background(), RunOptions{
		Settings:  testRunSettings(),
		Providers: []Provider{p},
		Seeds:     []string{"iptv m3u"},
		StateDir:  state,
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if p.calls != 0 {
		t.Fatalf("dry-run consultó al proveedor")
	}
	if len(rep.Queries) != 1 {
		t.Fatalf("consultas previstas: %#v", rep.Queries)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("dry-run creó el directorio de estado")
	}
}

func TestRunHonorsDocumentBudget(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/a.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts\n"))
	})
	mux.HandleFunc("/b.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,B\nhttp://127.0.0.1:1/b.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxDocuments = 1
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/a.m3u", Provider: "github", QueryID: "q1:test"},
		{URL: srv.URL + "/b.m3u", Provider: "github", QueryID: "q1:test"},
	}}
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  t.TempDir(),
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Documents) != 1 {
		t.Fatalf("el presupuesto debe cortar en un documento: %d", len(rep.Documents))
	}
}

// T-BFS-01: una referencia extraída de un documento HTML se rastrea de verdad y sus
// canales llegan al integrador. Sin esto, la frontier solo anunciaba trabajo.
func TestRunFollowsReferencesBreadthFirst(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/page.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><a href="/list.m3u">lista</a></body></html>`))
	})
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal BFS\nhttp://127.0.0.1:1/stream/bfs.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxDepth = 2
	st.AllowedContentTypes = []string{"", "text/html", "text/plain", "audio/x-mpegurl"}

	var got []contract.Channel
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/page.html", Provider: "github", QueryID: "q1:bfs"},
	}}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-bfs",
		Now:       fixedNow,
		OnSource: func(_ DiscoveredSource, chans []contract.Channel) {
			got = append(got, chans...)
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Documents) != 2 {
		t.Fatalf("documentos = %d, se esperaban 2 (HTML + M3U): %#v", len(rep.Documents), rep.Documents)
	}
	if len(rep.Sources) != 1 || rep.Sources[0].Channels != 1 {
		t.Fatalf("fuentes = %#v", rep.Sources)
	}
	if rep.Totals.Channels != 1 {
		t.Fatalf("canales totales = %d", rep.Totals.Channels)
	}
	if len(got) != 1 || got[0].Source.Kind != contract.SourceDiscovered {
		t.Fatalf("canales entregados: %#v", got)
	}
}

// T-RES-01: reanudar no vuelve a descargar una tarea ya terminal ni reescribe el
// run.json; reconsulta proveedores porque D6 prohíbe persistir URLs completas.
func TestRunResumeSkipsTerminalTasks(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	var hits int
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal\nhttp://127.0.0.1:1/a.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/list.m3u", Provider: "github", QueryID: "q1:res"},
	}}
	first, err := Run(context.Background(), RunOptions{
		Settings:  testRunSettings(),
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-resume",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(first.Documents) != 1 || hits != 1 {
		t.Fatalf("primera corrida: documentos=%d hits=%d", len(first.Documents), hits)
	}

	second, err := Run(context.Background(), RunOptions{
		Settings:  testRunSettings(),
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-resume",
		Resume:    true,
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run resume: %v", err)
	}
	if hits != 1 {
		t.Fatalf("la reanudación volvió a descargar: hits=%d", hits)
	}
	if len(second.Documents) != 0 {
		t.Fatalf("la reanudación reprocesó tareas terminales: %#v", second.Documents)
	}
}

// T-RES-02: reanudar con una configuración relevante distinta es un error explícito.
func TestRunResumeRejectsConfigDrift(t *testing.T) {
	dir := t.TempDir()
	p := &stubRepoProvider{id: "github", status: StatusEnabled}
	if _, err := Run(context.Background(), RunOptions{
		Settings: testRunSettings(), Providers: []Provider{p}, Seeds: []string{"iptv"},
		StateDir: dir, RunID: "run-drift", Now: fixedNow,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	st := testRunSettings()
	st.MaxDepth = 1
	if _, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{p}, Seeds: []string{"iptv"},
		StateDir: dir, RunID: "run-drift", Resume: true, Now: fixedNow,
	}); err == nil {
		t.Fatal("se esperaba error por cambio de configuración relevante")
	}
}
