package discovery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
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

// Regresión GGA: una cancelación antes del rename atómico no publica report.json;
// el punto de commit es el rename y una corrida cancelada no deja informe a medias.
func TestRunCancellationBeforePublishLeavesNoReport(t *testing.T) {
	hit := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, r *http.Request) {
		select {
		case hit <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	crawl := testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{})
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/list.m3u", Title: "lista", Provider: "github", QueryID: "q1:test"},
	}}
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-hit
		cancel()
	}()

	_, err := Run(ctx, RunOptions{
		Settings:  testRunSettings(),
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   crawl,
		StateDir:  dir,
		RunID:     "run-cancel",
		Now:       fixedNow,
	})
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, quiero context.Canceled", err)
	}
	runDir := filepath.Join(dir, "run-cancel")
	if _, statErr := os.Stat(filepath.Join(runDir, "report.json")); !os.IsNotExist(statErr) {
		t.Fatalf("una corrida cancelada no debe publicar report.json (stat: %v)", statErr)
	}
}

// Regresión GGA: el presupuesto de reintentos viene de la configuración; con un
// único intento no hay re-arme y con N intentos se permiten N-1 reintentos.
func TestRetriesExhaustedHonorsConfiguredBudget(t *testing.T) {
	cases := []struct {
		attempts, max int
		want          bool
	}{
		{0, 1, true},
		{0, 2, false},
		{1, 2, true},
		{1, 3, false},
		{2, 3, true},
		{0, 0, true}, // presupuesto inválido cae a un intento
		{-1, 2, false},
	}
	for _, tc := range cases {
		if got := retriesExhausted(tc.attempts, tc.max); got != tc.want {
			t.Errorf("retriesExhausted(%d, %d) = %v, quiero %v", tc.attempts, tc.max, got, tc.want)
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
	var hits atomic.Int64
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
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
	if n := hits.Load(); len(first.Documents) != 1 || n != 1 {
		t.Fatalf("primera corrida: documentos=%d hits=%d", len(first.Documents), n)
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
	if n := hits.Load(); n != 1 {
		t.Fatalf("la reanudación volvió a descargar: hits=%d", n)
	}
	if len(second.Documents) != 0 {
		t.Fatalf("la reanudación reprocesó tareas terminales: %#v", second.Documents)
	}
}

// stubTreeProvider añade la capacidad de listar el árbol de un repositorio. Es la
// única forma de que `discover` llegue a un M3U real desde un resultado de búsqueda.
type stubTreeProvider struct {
	*stubRepoProvider
	prefix  string // prefijo reconocido como repositorio; vacío = github.com
	files   []Candidate
	listed  int
	listErr error
}

func (s *stubTreeProvider) RepositoryRef(rawURL string) (RepositoryRef, bool) {
	prefix := s.prefix
	if prefix == "" {
		prefix = "https://github.com/"
	}
	if !strings.HasPrefix(rawURL, prefix) {
		return RepositoryRef{}, false
	}
	return RepositoryRef{Host: "github.com", Path: "acme/tv"}, true
}

func (s *stubTreeProvider) ListRepository(_ context.Context, _ RepositoryRef, _ TreeLimits) ([]Candidate, error) {
	s.listed++
	if s.listErr != nil {
		return nil, s.listErr
	}
	return append([]Candidate(nil), s.files...), nil
}

// T-TREE-05: un candidato que es la raíz de un repositorio se expande a sus listas
// raw y la página HTML del repositorio no consume presupuesto de documentos.
func TestRunExpandsRepositoryTree(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/lists/ad.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Andorra TV\nhttp://127.0.0.1:1/ad.m3u8\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	base := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: "https://github.com/acme/tv", Title: "acme/tv", Provider: "github", QueryID: "q1:tree"},
	}}
	p := &stubTreeProvider{stubRepoProvider: base, files: []Candidate{
		{URL: srv.URL + "/lists/ad.m3u", Title: "acme/tv:lists/ad.m3u", KindHint: contract.KindPlaylistM3U},
	}}
	st := testRunSettings()
	st.MaxRepositories = 4
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  t.TempDir(),
		RunID:     "run-tree",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if p.listed != 1 {
		t.Fatalf("expansiones = %d", p.listed)
	}
	if len(rep.Documents) != 1 || rep.Documents[0].State != string(ExtractExtracted) {
		t.Fatalf("documentos = %#v", rep.Documents)
	}
	if rep.Totals.Repositories != 1 || rep.Totals.Channels != 1 || rep.Totals.ChannelsExtracted != 1 {
		t.Fatalf("totales = %#v", rep.Totals)
	}
	var expanded bool
	for _, c := range rep.Candidates {
		if c.Tree > 0 {
			expanded = true
		}
	}
	if !expanded {
		t.Fatalf("el candidato del repositorio debe registrar la expansión: %#v", rep.Candidates)
	}
}

// T-TREE-06: si el árbol falla, el candidato no se pierde: se rastrea su página.
func TestRunFallsBackWhenTreeFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/repo", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><a href="/list.m3u">lista</a></body></html>`))
	})
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal\nhttp://127.0.0.1:1/a.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	base := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/repo", Provider: "github", QueryID: "q1:tree"},
	}}
	p := &stubTreeProvider{stubRepoProvider: base, prefix: srv.URL,
		listErr: NewError(contract.ClassHTTPStatus, "provider", "http.404", false, "sin árbol", nil)}
	st := testRunSettings()
	st.MaxRepositories = 4
	st.AllowedContentTypes = []string{"", "text/html", "text/plain", "audio/x-mpegurl"}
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
	if p.listed != 1 {
		t.Fatalf("la expansión debía intentarse antes del fallback: %d", p.listed)
	}
	if len(rep.Documents) != 2 || rep.Totals.Channels != 1 {
		t.Fatalf("fallback: documentos=%#v totales=%#v", rep.Documents, rep.Totals)
	}
}

// T-CAP-01: el número de canales entregados al validador es acotado y la diferencia
// entre extraídos y entregados queda visible en el informe.
func TestRunCapsDiscoveredChannels(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n" +
			"#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts\n" +
			"#EXTINF:-1,B\nhttp://127.0.0.1:1/b.ts\n" +
			"#EXTINF:-1,C\nhttp://127.0.0.1:1/c.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxChannels = 2
	var got []contract.Channel
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/list.m3u", Provider: "github", QueryID: "q1:cap"},
	}}
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  t.TempDir(),
		Now:       fixedNow,
		OnSource: func(_ DiscoveredSource, chans []contract.Channel) {
			got = append(got, chans...)
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("canales entregados = %d", len(got))
	}
	if len(rep.Documents) != 1 || rep.Documents[0].Channels != 3 {
		t.Fatalf("extraídos = %#v", rep.Documents)
	}
	if rep.Totals.Channels != 2 || rep.Totals.ChannelsExtracted != 3 {
		t.Fatalf("totales = %#v", rep.Totals)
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

// T-RUN-30: un candidato con credenciales embebidas no se usa ni se descarta en
// silencio: se cuenta y queda en la procedencia como `rejected` con motivo
// `auth_required`, con la URL redactada.
func TestRunNamesRejectedUserinfoCandidate(t *testing.T) {
	const raw = "http://user:secret@127.0.0.1:1/list.m3u"
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: raw, Title: "credenciales", Provider: "github", QueryID: "q1:test"},
	}}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings:  testRunSettings(),
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(time.Second, 1, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-reject",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Rejected != 1 || rep.Totals.Rejected != 1 {
		t.Fatalf("descartes: informe=%d totales=%d", rep.Rejected, rep.Totals.Rejected)
	}
	if len(rep.Candidates) != 0 || len(rep.Documents) != 0 {
		t.Fatalf("no debía admitirse: candidatos=%d documentos=%d", len(rep.Candidates), len(rep.Documents))
	}
	data, err := os.ReadFile(filepath.Join(dir, "run-reject", "provenance.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `"verdict":"rejected"`) || !strings.Contains(text, `"reason":"auth_required"`) {
		t.Fatalf("procedencia sin descarte nombrado: %s", text)
	}
	if strings.Contains(text, "user:secret") || strings.Contains(text, "secret") {
		t.Fatalf("la procedencia filtra credenciales: %s", text)
	}
}

// T-RUN-31: el tope por proveedor salta solo los documentos de ese proveedor; no
// detiene el run ni descarta los de los demás. Antes, agotar un tope local marcaba
// presupuesto global y vaciaba la cola restante.
func TestRunPerProviderCapDoesNotHaltOtherProviders(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	// Contenido distinto por ruta: el crawler descarta cuerpos idénticos como ciclo.
	for i, name := range []string{"/a.m3u", "/b.m3u", "/c.m3u"} {
		name, channel := name, "Canal-"+strconv.Itoa(i)
		mux.HandleFunc(name, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1," + channel + "\nhttp://127.0.0.1:1/live" + channel + ".ts\n"))
		})
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()

	a := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/a.m3u", Provider: "github", QueryID: "q1:test"},
		{URL: srv.URL + "/b.m3u", Provider: "github", QueryID: "q1:test"},
	}}
	b := &stubRepoProvider{id: "gitlab", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/c.m3u", Provider: "gitlab", QueryID: "q1:test"},
	}}
	st := testRunSettings()
	st.MaxDocumentsPerProvider = 1
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{a, b},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(time.Second, 3, nil), CrawlerOptions{}),
		StateDir:  t.TempDir(),
		RunID:     "run-perprov",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// El tope de github deja pasar uno; el de gitlab no se ve afectado.
	if len(rep.Documents) != 2 {
		t.Fatalf("documentos = %d, se esperaban 2 (uno por proveedor): %#v", len(rep.Documents), rep.Documents)
	}
	var gitlabDocs int
	for _, d := range rep.Documents {
		if strings.Contains(d.URL, "c.m3u") {
			gitlabDocs++
		}
	}
	if gitlabDocs != 1 {
		t.Fatalf("documento de gitlab ausente: %#v", rep.Documents)
	}
}

// T-CONTENT-03: la expansión de un repositorio selecciona candidatos sin depender
// solo de la extensión y la detección por contenido evita falsos positivos: una
// lista sin extensión o con extensión incorrecta/MIME incorrecto se extrae, y HLS,
// JSON no W3U, W3U, HTML y binarios no producen canales.
func TestRunRepositoryContentSelectionDiscardsFalsePositives(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/lista", func(w http.ResponseWriter, _ *http.Request) {
		// MIME incorrecto y sin extensión: el contenido decide.
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal sin extension\nhttp://127.0.0.1:1/a.ts\n"))
	})
	mux.HandleFunc("/catalogo.txt", func(w http.ResponseWriter, _ *http.Request) {
		// Extensión incorrecta: el contenido decide.
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal extension incorrecta\nhttp://127.0.0.1:1/b.ts\n"))
	})
	mux.HandleFunc("/live.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXTINF:2.0,\nseg.ts\n#EXT-X-ENDLIST\n"))
	})
	mux.HandleFunc("/datos.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hello":"world"}`))
	})
	mux.HandleFunc("/w3u.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"w3u":1,"channels":[{"name":"x","url":"http://127.0.0.1:1/c.ts"}]}`))
	})
	mux.HandleFunc("/index.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>sin referencias</body></html>`))
	})
	mux.HandleFunc("/binario", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte{0x00, 0x01, 0xff, 0xfe, 0x00, 0x02, 0x7f, 0x80})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	base := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: "https://github.com/acme/tv", Title: "acme/tv", Provider: "github", QueryID: "q1:tree"},
	}}
	p := &stubTreeProvider{stubRepoProvider: base, files: []Candidate{
		{URL: srv.URL + "/lista", Title: "acme/tv:lista", KindHint: contract.KindUnknown},
		{URL: srv.URL + "/catalogo.txt", Title: "acme/tv:catalogo.txt", KindHint: contract.KindUnknown},
		{URL: srv.URL + "/live.m3u8", Title: "acme/tv:live.m3u8", KindHint: contract.KindPlaylistM3U},
		{URL: srv.URL + "/datos.json", Title: "acme/tv:datos.json", KindHint: contract.KindUnknown},
		{URL: srv.URL + "/w3u.json", Title: "acme/tv:w3u.json", KindHint: contract.KindUnknown},
		{URL: srv.URL + "/index.html", Title: "acme/tv:index.html", KindHint: contract.KindUnknown},
		{URL: srv.URL + "/binario", Title: "acme/tv:binario", KindHint: contract.KindUnknown},
	}}
	st := testRunSettings()
	st.MaxRepositories = 4
	st.MaxCandidates = 20
	st.MaxDocuments = 20
	st.AllowedContentTypes = []string{"", "text/plain", "text/html", "application/json",
		"application/vnd.apple.mpegurl", "audio/x-mpegurl", "application/octet-stream"}

	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  t.TempDir(),
		RunID:     "run-content",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Totals.Channels != 2 || rep.Totals.ChannelsExtracted != 2 {
		t.Fatalf("canales = %#v", rep.Totals)
	}
	docs := map[string]DocumentReport{}
	for _, d := range rep.Documents {
		docs[strings.TrimPrefix(d.URL, srv.URL)] = d
	}
	if d := docs["/lista"]; d.Kind != contract.KindPlaylistM3U.String() || d.Channels != 1 {
		t.Errorf("lista sin extensión/MIME incorrecto: %#v", d)
	}
	if d := docs["/catalogo.txt"]; d.Kind != contract.KindPlaylistM3U.String() || d.Channels != 1 {
		t.Errorf("extensión incorrecta: %#v", d)
	}
	for _, path := range []string{"/live.m3u8", "/datos.json", "/w3u.json", "/index.html", "/binario"} {
		d, ok := docs[path]
		if !ok {
			t.Errorf("documento %s no procesado: %#v", path, docs)
			continue
		}
		if d.Channels != 0 {
			t.Errorf("%s produjo canales falsos positivos: %#v", path, d)
		}
	}
	if d := docs["/w3u.json"]; d.State != string(ExtractUnsupportedFormat) || d.Code != "unsupported_format" {
		t.Errorf("W3U debe quedar como formato no soportado: %#v", d)
	}
	// Regresión GGA: el reporte por fuente conserva el documento declarado, para que
	// el rechazo nombre el formato con precisión en lugar de un «no soportado» genérico.
	if d := docs["/w3u.json"]; d.Document != "w3u" {
		t.Errorf("W3U debe nombrar el documento en el reporte: %#v", d)
	}
	if d := docs["/datos.json"]; d.Document != "" {
		t.Errorf("un catálogo JSON genérico no debe nombrarse w3u: %#v", d)
	}
}

// TestRunProvenanceWithoutRightsIsTraceable verifica que la fuente descubierta
// conserva procedencia útil (tipo, proveedor, consulta) sin transportar derechos:
// la exportación la decide D5/L5 y la responsabilidad legal es del usuario.
func TestRunProvenanceWithoutRightsIsTraceable(t *testing.T) {
	const token = "SECRET-RIGHTS"
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal\nhttp://127.0.0.1:1/s.ts?token=" + token + "\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	sourceURL := srv.URL + "/list.m3u?token=" + token

	dir := t.TempDir()
	crawl := testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{})
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: sourceURL, Title: "lista", Provider: "github", QueryID: "q1:test"},
	}}
	rep, err := Run(context.Background(), RunOptions{
		Settings:  testRunSettings(),
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   crawl,
		StateDir:  dir,
		RunID:     "run-provenance",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Sources) != 1 {
		t.Fatalf("fuentes: %#v", rep.Sources)
	}
	if rep.Sources[0].Kind == "" || rep.Sources[0].URL == "" {
		t.Fatalf("procedencia incompleta: %#v", rep.Sources[0])
	}
	prov, err := os.ReadFile(filepath.Join(dir, "run-provenance", "provenance.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(prov)
	if !strings.Contains(text, "source_kind") || !strings.Contains(text, "source_provider") {
		t.Fatalf("procedencia sin trazabilidad propia: %s", text)
	}
	if strings.Contains(text, "rights_state") {
		t.Fatalf("la procedencia no debe transportar derechos: %s", text)
	}
	if strings.Contains(text, token) {
		t.Fatalf("procedencia filtra el token: %s", text)
	}
	reportJSON, err := os.ReadFile(filepath.Join(dir, "run-provenance", "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(reportJSON), token) {
		t.Fatalf("report.json filtra el token: %s", reportJSON)
	}
}
