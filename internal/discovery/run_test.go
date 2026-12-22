package discovery

import (
	"context"
	"encoding/json"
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

// readProvenanceText devuelve el journal de procedencia de una corrida.
func readProvenanceText(t *testing.T, dir, runID string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, runID, "provenance.jsonl"))
	if err != nil {
		t.Fatalf("procedencia: %v", err)
	}
	return string(data)
}

// readReportFromDisk relee report.json y comprueba que el informe publicado
// conserva los contadores de truncamiento.
func readReportFromDisk(t *testing.T, dir, runID string) RunReport {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, runID, "report.json"))
	if err != nil {
		t.Fatalf("report.json: %v", err)
	}
	var rep RunReport
	if err := json.Unmarshal(data, &rep); err != nil {
		t.Fatalf("report.json ilegible: %v", err)
	}
	return rep
}

// DEF-04: al agotar MaxDepth, las referencias restantes no desaparecen: se
// registran como descartes `depth_exceeded` en procedencia y en el informe.
func TestRunMaxDepthRecordsOmittedReferences(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/root.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><a href="/level1.html">uno</a></body></html>`))
	})
	mux.HandleFunc("/level1.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><a href="/level2a.html">a</a><a href="/level2b.html">b</a></body></html>`))
	})
	var deeperHits atomic.Int64
	deep := func(w http.ResponseWriter, _ *http.Request) {
		deeperHits.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body>profundidad</body></html>`))
	}
	mux.HandleFunc("/level2a.html", deep)
	mux.HandleFunc("/level2b.html", deep)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxDepth = 1
	st.AllowedContentTypes = []string{"", "text/html", "text/plain", "audio/x-mpegurl"}
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/root.html", Provider: "github", QueryID: "q1:depth"},
	}}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-depth",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if deeperHits.Load() != 0 {
		t.Fatalf("MaxDepth=1 no debe seguir referencias de profundidad 2: hits=%d", deeperHits.Load())
	}
	if len(rep.Documents) != 2 {
		t.Fatalf("documentos = %d, se esperaban 2 dentro de la profundidad: %#v", len(rep.Documents), rep.Documents)
	}
	if rep.DepthExceeded != 2 || rep.Truncated != 2 || rep.BudgetExhausted != 0 {
		t.Fatalf("conteos de truncamiento = depth:%d budget:%d total:%d", rep.DepthExceeded, rep.BudgetExhausted, rep.Truncated)
	}
	if rep.Totals.DepthExceeded != 2 || rep.Totals.Truncated != 2 {
		t.Fatalf("totales de truncamiento = %#v", rep.Totals)
	}
	omittedDoc := false
	for _, d := range rep.Documents {
		if d.ReferencesOmitted > 0 {
			omittedDoc = true
			if d.References != 2 || d.ReferencesOmitted != 2 {
				t.Fatalf("referencias del documento = %d, omitidas = %d", d.References, d.ReferencesOmitted)
			}
		}
	}
	if !omittedDoc {
		t.Fatalf("ningún documento informa referencias omitidas: %#v", rep.Documents)
	}
	prov := readProvenanceText(t, dir, "run-depth")
	if got := strings.Count(prov, `"reason":"depth_exceeded"`); got != 2 {
		t.Fatalf("procedencia con depth_exceeded = %d, quiero 2: %s", got, prov)
	}
	if got := strings.Count(prov, `"verdict":"discarded"`); got != 2 {
		t.Fatalf("procedencia con verdict discarded = %d, quiero 2: %s", got, prov)
	}
	disk := readReportFromDisk(t, dir, "run-depth")
	if disk.DepthExceeded != 2 || disk.Totals.DepthExceeded != 2 || disk.Truncated != 2 {
		t.Fatalf("report.json no refleja los conteos: %#v", disk)
	}
}

// DEF-04: con MaxCandidates pequeño, los candidatos restantes se registran como
// `budget_exhausted` sin procesarlos ni contarlos como rechazos por contenido.
func TestRunMaxCandidatesRecordsRemainingCandidates(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	var hits atomic.Int64
	for _, name := range []string{"a.m3u", "b.m3u", "c.m3u"} {
		name := name
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal\nhttp://127.0.0.1:1/" + name + ".ts\n"))
		})
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxCandidates = 1
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/a.m3u", Provider: "github", QueryID: "q1:cap"},
		{URL: srv.URL + "/b.m3u", Provider: "github", QueryID: "q1:cap"},
		{URL: srv.URL + "/c.m3u", Provider: "github", QueryID: "q1:cap"},
	}}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-caps",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if hits.Load() != 1 || len(rep.Candidates) != 1 || len(rep.Documents) != 1 {
		t.Fatalf("límite inefectivo: hits=%d candidatos=%d documentos=%d", hits.Load(), len(rep.Candidates), len(rep.Documents))
	}
	if rep.BudgetExhausted != 2 || rep.Truncated != 2 || rep.Rejected != 0 || rep.Totals.BudgetExhausted != 2 {
		t.Fatalf("truncados = budget:%d total:%d rejected:%d totals:%#v", rep.BudgetExhausted, rep.Truncated, rep.Rejected, rep.Totals)
	}
	prov := readProvenanceText(t, dir, "run-caps")
	if got := strings.Count(prov, `"reason":"budget_exhausted"`); got != 2 {
		t.Fatalf("procedencia con budget_exhausted = %d, quiero 2: %s", got, prov)
	}
	disk := readReportFromDisk(t, dir, "run-caps")
	if disk.BudgetExhausted != 2 || disk.Totals.BudgetExhausted != 2 {
		t.Fatalf("report.json sin truncamiento de candidatos: %#v", disk)
	}
}

// DEF-04: la expansión de un repositorio informa las listas que quedan fuera por el
// tope global de candidatos (`budget_exhausted` y `tree_truncated`).
func TestRunRepositoryExpansionTruncationReported(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	var hits atomic.Int64
	for _, name := range []string{"a.m3u", "b.m3u", "c.m3u"} {
		name := name
		mux.HandleFunc("/lists/"+name, func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal\nhttp://127.0.0.1:1/" + name + ".ts\n"))
		})
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()

	base := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: "https://github.com/acme/tv", Title: "acme/tv", Provider: "github", QueryID: "q1:tree"},
	}}
	p := &stubTreeProvider{stubRepoProvider: base, files: []Candidate{
		{URL: srv.URL + "/lists/a.m3u", Title: "acme/tv:lists/a.m3u", KindHint: contract.KindPlaylistM3U},
		{URL: srv.URL + "/lists/b.m3u", Title: "acme/tv:lists/b.m3u", KindHint: contract.KindPlaylistM3U},
		{URL: srv.URL + "/lists/c.m3u", Title: "acme/tv:lists/c.m3u", KindHint: contract.KindPlaylistM3U},
	}}
	st := testRunSettings()
	st.MaxRepositories = 4
	st.MaxCandidates = 2
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-tree-trunc",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if hits.Load() != 1 || len(rep.Candidates) != 2 || len(rep.Documents) != 1 {
		t.Fatalf("truncamiento de árbol inefectivo: hits=%d candidatos=%d documentos=%d", hits.Load(), len(rep.Candidates), len(rep.Documents))
	}
	if rep.BudgetExhausted != 2 || rep.Truncated != 2 || rep.Totals.Repositories != 1 {
		t.Fatalf("conteos = budget:%d total:%d repos:%d", rep.BudgetExhausted, rep.Truncated, rep.Totals.Repositories)
	}
	found := false
	for _, c := range rep.Candidates {
		if c.Tree > 0 {
			found = true
			if c.Tree != 3 || c.TreeTruncated != 2 {
				t.Fatalf("candidato-repositorio sin truncamiento visible: %#v", c)
			}
		}
	}
	if !found {
		t.Fatalf("no se encontró el candidato-repositorio expandido: %#v", rep.Candidates)
	}
	prov := readProvenanceText(t, dir, "run-tree-trunc")
	if got := strings.Count(prov, `"reason":"budget_exhausted"`); got != 2 {
		t.Fatalf("procedencia con budget_exhausted = %d, quiero 2: %s", got, prov)
	}
}

// DEF-04: los descartes por límite también aplican redacción D6: sin credenciales,
// tokens, query values ni fragmentos en procedencia ni en el informe.
func TestRunDepthTruncationRedactsSensitiveReferences(t *testing.T) {
	const (
		secretUser = "secretpw"
		secretTok  = "SECRETTOKEN"
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/root.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><a href="/level1.html">uno</a></body></html>`))
	})
	mux.HandleFunc("/level1.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><a href="http://user:` + secretUser + `@127.0.0.1:1/private/list.m3u?token=` + secretTok + `#frag">sensible</a></body></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxDepth = 1
	st.AllowedContentTypes = []string{"", "text/html", "text/plain", "audio/x-mpegurl"}
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/root.html", Provider: "github", QueryID: "q1:redact"},
	}}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-redact",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.DepthExceeded != 1 || rep.Truncated != 1 {
		t.Fatalf("se esperaba una referencia omitida: %#v", rep)
	}
	reportJSON := string(mustReadFile(t, filepath.Join(dir, "run-redact", "report.json")))
	for name, text := range map[string]string{
		"provenance.jsonl": readProvenanceText(t, dir, "run-redact"),
		"report.json":      reportJSON,
	} {
		if strings.Contains(text, secretUser) || strings.Contains(text, secretTok) || strings.Contains(text, "user:") || strings.Contains(text, "frag") {
			t.Fatalf("%s filtra datos sensibles: %s", name, text)
		}
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("leer %s: %v", path, err)
	}
	return data
}

// DEF-04: reanudar conserva los descartes por profundidad ya registrados y no
// vuelve a descargar tareas terminales.
func TestRunMaxDepthResumeKeepsTruncationState(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	var level1Hits, deeperHits atomic.Int64
	mux.HandleFunc("/root.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><a href="/level1.html">uno</a></body></html>`))
	})
	mux.HandleFunc("/level1.html", func(w http.ResponseWriter, _ *http.Request) {
		level1Hits.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><a href="/level2.html">dos</a></body></html>`))
	})
	mux.HandleFunc("/level2.html", func(w http.ResponseWriter, _ *http.Request) {
		deeperHits.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body>profundo</body></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxDepth = 1
	st.AllowedContentTypes = []string{"", "text/html", "text/plain", "audio/x-mpegurl"}
	dir := t.TempDir()
	opts := RunOptions{
		Settings: st,
		Seeds:    []string{"iptv"},
		StateDir: dir,
		RunID:    "run-depth-resume",
		Now:      fixedNow,
	}
	opts.Providers = []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/root.html", Provider: "github", QueryID: "q1:resume"},
	}}}
	opts.Crawler = testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{})
	first, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if first.DepthExceeded != 1 || level1Hits.Load() != 1 || deeperHits.Load() != 0 {
		t.Fatalf("primera corrida: truncados=%d hits1=%d hits2=%d", first.DepthExceeded, level1Hits.Load(), deeperHits.Load())
	}
	provBefore := readProvenanceText(t, dir, "run-depth-resume")
	if got := strings.Count(provBefore, `"reason":"depth_exceeded"`); got != 1 {
		t.Fatalf("procedencia inicial con depth_exceeded = %d: %s", got, provBefore)
	}

	opts.Providers = []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/root.html", Provider: "github", QueryID: "q1:resume"},
	}}}
	opts.Crawler = testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{})
	opts.Resume = true
	second, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run resume: %v", err)
	}
	if len(second.Documents) != 0 || second.Rejected != 0 || second.Truncated != 0 {
		t.Fatalf("la reanudación reprocesó trabajo: documentos=%d rejected=%d truncados=%d", len(second.Documents), second.Rejected, second.Truncated)
	}
	if level1Hits.Load() != 1 || deeperHits.Load() != 0 {
		t.Fatalf("la reanudación volvió a descargar: hits1=%d hits2=%d", level1Hits.Load(), deeperHits.Load())
	}
	provAfter := readProvenanceText(t, dir, "run-depth-resume")
	if got := strings.Count(provAfter, `"reason":"depth_exceeded"`); got != 1 {
		t.Fatalf("procedencia tras reanudar con depth_exceeded = %d: %s", got, provAfter)
	}
}

// DEF-04: el detalle individual de truncamientos está acotado; el excedente se
// conserva en un resumen con el conteo total y el motivo, sin crecimiento ilimitado.
func TestRunTruncationDetailIsBoundedWithSummary(t *testing.T) {
	const total = maxDetailedLimitDiscards + 2
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/root.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		var b strings.Builder
		b.WriteString("<html><body>")
		for i := 0; i < total; i++ {
			b.WriteString(`<a href="/ref/`)
			b.WriteString(strconv.Itoa(i))
			b.WriteString(`.html">r</a>`)
		}
		b.WriteString("</body></html>")
		_, _ = w.Write([]byte(b.String()))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxDepth = 0
	st.AllowedContentTypes = []string{"", "text/html", "text/plain", "audio/x-mpegurl"}
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/root.html", Provider: "github", QueryID: "q1:bounded"},
	}}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-bounded",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.DepthExceeded != total || rep.Truncated != total {
		t.Fatalf("conteo total = depth:%d trunc:%d, quiero %d", rep.DepthExceeded, rep.Truncated, total)
	}
	if len(rep.Documents) != 1 || rep.Documents[0].ReferencesOmitted != total {
		t.Fatalf("documento = %#v", rep.Documents)
	}
	prov := readProvenanceText(t, dir, "run-bounded")
	if got := strings.Count(prov, `"reason":"depth_exceeded"`); got != maxDetailedLimitDiscards+1 {
		t.Fatalf("registros detallados+resumen = %d, quiero %d", got, maxDetailedLimitDiscards+1)
	}
	if !strings.Contains(prov, `"omitted_total":"`+strconv.Itoa(total)+`"`) ||
		!strings.Contains(prov, `"omitted_unwritten":"2"`) {
		t.Fatalf("resumen de truncamiento ausente: %s", prov)
	}
}

// T1.1 / P-RES-01: cada canal extraído produce un objeto individual, también los
// acotados por MaxChannels; las URL se guardan redactadas (D6).
func TestRunChannelResultsCoverExtractedAndLimited(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n" +
			"#EXTINF:-1,A\nhttp://user:pass@127.0.0.1:1/a.ts?token=secret\n" +
			"#EXTINF:-1,B\nhttp://127.0.0.1:1/b.ts\n" +
			"#EXTINF:-1,C\nhttp://127.0.0.1:1/c.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxChannels = 2
	var got []contract.Channel
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/list.m3u", Provider: "github", QueryID: "q1:results"},
	}}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{p},
		Seeds:     []string{"iptv"},
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir:  dir,
		RunID:     "run-channel-results",
		Now:       fixedNow,
		OnSource: func(_ DiscoveredSource, chans []contract.Channel) {
			got = append(got, chans...)
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("canales entregados = %d, quiero 2", len(got))
	}
	if rep.ResultModelName() != ResultModelV2 {
		t.Fatalf("modelo de resultado = %q, quiero %q", rep.ResultModelName(), ResultModelV2)
	}
	if len(rep.Channels) != 3 {
		t.Fatalf("objetos de canal = %d, quiero 3", len(rep.Channels))
	}
	emitted, limited := 0, 0
	seen := map[string]bool{}
	for _, c := range rep.Channels {
		if c.ChannelID == "" {
			t.Fatal("channel_id vacío")
		}
		if seen[c.ChannelID] {
			t.Fatalf("channel_id duplicado %q", c.ChannelID)
		}
		seen[c.ChannelID] = true
		if strings.Contains(c.RawURL, "secret") || strings.Contains(c.RawURL, "pass@") {
			t.Fatalf("URL no redactada: %q", c.RawURL)
		}
		switch c.State {
		case ChannelStateEmitted:
			emitted++
		case ChannelStateLimited:
			limited++
			if c.Reason == "" {
				t.Fatalf("canal acotado sin motivo: %#v", c)
			}
		default:
			t.Fatalf("estado de canal inesperado %q", c.State)
		}
	}
	if emitted != 2 || limited != 1 {
		t.Fatalf("estados: emitidos=%d acotados=%d, quiero 2/1", emitted, limited)
	}
	// Los objetos individuales también persisten en report.json, no solo en memoria.
	data := mustReadFile(t, filepath.Join(dir, "run-channel-results", "report.json"))
	var disk RunReport
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatalf("releer report.json: %v", err)
	}
	if len(disk.Channels) != 3 || disk.ResultModelName() != ResultModelV2 {
		t.Fatalf("report.json en disco: modelos=%q canales=%d", disk.ResultModelName(), len(disk.Channels))
	}
}

// T1.2 / P-BUD-01, P-REAS-01: presupuesto por fases y razones tipadas visibles;
// budget_exhausted nunca se fusiona con rejected.
func TestRunBudgetPhasesAndTypedReasons(t *testing.T) {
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
	p := &stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/list.m3u", Provider: "github", QueryID: "q1:budget"},
	}}
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{p}, Seeds: []string{"iptv"},
		Crawler:  testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
		StateDir: t.TempDir(), RunID: "run-budget-phases", Now: fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	phases := map[string]BudgetPhaseReport{}
	for _, b := range rep.BudgetPhases {
		if b.Phase == "" || b.Limit <= 0 {
			t.Fatalf("fase de presupuesto inválida: %#v", b)
		}
		phases[b.Phase] = b
	}
	for _, name := range []string{"candidates", "documents", "depth", "references", "channels"} {
		if _, ok := phases[name]; !ok {
			t.Fatalf("falta fase de presupuesto %q: %#v", name, rep.BudgetPhases)
		}
	}
	if phases["channels"].Limit != 2 || phases["channels"].Used != 2 {
		t.Fatalf("presupuesto de canales = %#v", phases["channels"])
	}
	if phases["channels"].Reason != ReasonChannelLimit {
		t.Fatalf("motivo del tope de canales = %q", phases["channels"].Reason)
	}
	if rep.Reasons[ReasonChannelLimit] != 1 {
		t.Fatalf("reasons[channel_limit] = %d, quiero 1: %#v", rep.Reasons[ReasonChannelLimit], rep.Reasons)
	}
	for _, key := range []string{ReasonReferenceLimit, string(ReasonBudgetExhausted), string(ReasonDepthExceeded), "rejected"} {
		if _, ok := rep.Reasons[key]; !ok {
			t.Fatalf("falta razón tipada %q en %#v", key, rep.Reasons)
		}
	}
	if rep.Reasons["rejected"] != rep.Rejected || rep.Reasons[string(ReasonBudgetExhausted)] != rep.BudgetExhausted {
		t.Fatalf("razones no cuadran con los totales: %#v", rep.Reasons)
	}
}

// T1.1 / P-RES-02: un reporte anterior sin los campos nuevos se lee como
// legacy_unknown y no se reescribe; el actual conserva su modelo al serializar.
func TestLegacyReportReadbackIsUnknownModel(t *testing.T) {
	legacy := `{"version":1,"run_id":"old","providers":[],"queries":[],"candidates":[],"documents":[],"sources":[],"budget":{"max_documents":250,"max_depth":2,"concurrency":1},"totals":{"providers":0,"queries":0,"candidates":0,"documents":0,"sources":0,"channels":0,"channels_extracted":0}}`
	var rep RunReport
	if err := json.Unmarshal([]byte(legacy), &rep); err != nil {
		t.Fatalf("leer informe antiguo: %v", err)
	}
	if rep.ResultModelName() != ResultModelLegacy {
		t.Fatalf("modelo=%q, quiero %q", rep.ResultModelName(), ResultModelLegacy)
	}
	if rep.Channels != nil || rep.BudgetPhases != nil || rep.Summary != nil || rep.Reasons != nil {
		t.Fatal("el informe antiguo no debe ganar campos nuevos")
	}
	data, err := MarshalReport(RunReport{
		Version: reportVersion, ResultModel: ResultModelV2, RunID: "new",
		Channels: []ChannelReport{}, BudgetPhases: []BudgetPhaseReport{}, Reasons: map[string]int{},
	})
	if err != nil {
		t.Fatalf("MarshalReport: %v", err)
	}
	var back RunReport
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("releer informe nuevo: %v", err)
	}
	if back.ResultModelName() != ResultModelV2 {
		t.Fatalf("modelo actual=%q, quiero %q", back.ResultModelName(), ResultModelV2)
	}
}

// T1.3: el resumen de validación reutiliza contract.Verdict y separa la
// observación de la escritura.
func TestBuildValidationSummaryFromVerdicts(t *testing.T) {
	verdicts := []contract.Verdict{
		{State: contract.StateFunctional, Level: contract.LevelAdvance},
		{State: contract.StateFunctionalWithWarnings, Level: contract.LevelAdvance},
		{State: contract.StateUnavailable, Level: contract.LevelHTTP},
		{State: contract.StateIndeterminate, Level: contract.LevelProbe},
	}
	observed := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	written := observed.Add(250 * time.Millisecond)
	s := BuildValidationSummary(verdicts, observed, written)
	if s.Total != 4 || s.Functional != 1 || s.WithWarnings != 1 || s.NonFunctional != 1 || s.Indeterminate != 1 {
		t.Fatalf("conteos = %#v", s)
	}
	if s.LevelCounts[contract.LevelAdvance.String()] != 2 {
		t.Fatalf("niveles = %#v", s.LevelCounts)
	}
	if s.DurationMs != 250 {
		t.Fatalf("duración = %d ms, quiero 250", s.DurationMs)
	}
	if !s.ObservedAt.Equal(observed) || !s.WrittenAt.Equal(written) {
		t.Fatalf("timestamps = observed %v written %v", s.ObservedAt, s.WrittenAt)
	}
	if len(s.Observations) != 4 {
		t.Fatalf("observaciones = %d, quiero 4", len(s.Observations))
	}
	for _, o := range s.Observations {
		if o.ObsID == "" || o.Verdict == "" || o.Level == "" {
			t.Fatalf("observación incompleta: %#v", o)
		}
	}
}

// T1.1 (cierre): la identidad de los canales sobrevive a --resume; los canales
// anteriores no se regeneran, los nuevos obtienen ID propio y los repetidos no
// se duplican ni se reenvían al validador.
func TestRunChannelIdentitySurvivesResume(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/a.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A1\nhttp://127.0.0.1:1/a1.ts\n#EXTINF:-1,A2\nhttp://127.0.0.1:1/a2.ts\n"))
	})
	mux.HandleFunc("/b.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,B1\nhttp://127.0.0.1:1/b1.ts\n#EXTINF:-1,B1-repetido\nhttp://127.0.0.1:1/b1.ts\n#EXTINF:-1,B2\nhttp://127.0.0.1:1/b2.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxChannels = 5
	st.AllowedContentTypes = []string{"", "application/vnd.apple.mpegurl", "audio/x-mpegurl"}
	dir := t.TempDir()
	var deliveredFirst, deliveredSecond int
	opts := RunOptions{
		Settings: st, Seeds: []string{"iptv"}, StateDir: dir, RunID: "run-ch-ident", Now: fixedNow,
		OnSource: func(_ DiscoveredSource, chans []contract.Channel) { deliveredFirst += len(chans) },
		Providers: []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
			{URL: srv.URL + "/a.m3u", Provider: "github", QueryID: "q1:ident"},
		}}},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	}
	first, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("primera Run: %v", err)
	}
	if len(first.Channels) != 2 || deliveredFirst != 2 {
		t.Fatalf("primera corrida: canales=%d entregados=%d", len(first.Channels), deliveredFirst)
	}
	before := map[string]ChannelReport{}
	for _, c := range first.Channels {
		before[c.ChannelID] = c
		if c.State != ChannelStateEmitted {
			t.Fatalf("canal inicial no emitido: %#v", c)
		}
	}

	opts.Resume = true
	// Una consulta nueva tras la reanudación: la anterior ya estaba cerrada en
	// pagination.json y no debe repetirse (DEF paginación), pero esta sí se consulta.
	opts.Seeds = []string{"iptv nuevos"}
	opts.OnSource = func(_ DiscoveredSource, chans []contract.Channel) { deliveredSecond += len(chans) }
	opts.Providers = []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
		{URL: srv.URL + "/b.m3u", Provider: "github", QueryID: "q1:ident2"},
	}}}
	opts.Crawler = testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{})
	second, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run resume: %v", err)
	}
	if len(second.Channels) != 5 {
		t.Fatalf("canales tras reanudar = %d, quiero 5 (2 previos + 2 nuevos + 1 repetido descartado): %#v", len(second.Channels), second.Channels)
	}
	if deliveredSecond != 2 {
		t.Fatalf("entregados al validador tras reanudar = %d, quiero 2", deliveredSecond)
	}
	seen := map[string]bool{}
	for _, c := range second.Channels {
		if seen[c.ChannelID] {
			t.Fatalf("ChannelID duplicado %q", c.ChannelID)
		}
		seen[c.ChannelID] = true
		if old, ok := before[c.ChannelID]; ok {
			if old.ExtractionID != c.ExtractionID || old.DocumentID != c.DocumentID || old.RawURL != c.RawURL {
				t.Fatalf("canal previo alterado: %#v contra %#v", c, old)
			}
		}
		if c.State != ChannelStateEmitted && c.State != ChannelStateDiscarded {
			t.Fatalf("estado no persistido: %#v", c)
		}
		if strings.Contains(c.RawURL, "b1.ts?") {
			t.Fatalf("URL no redactada: %q", c.RawURL)
		}
	}
	if second.Reasons["channel_duplicate"] != 1 {
		t.Fatalf("canales repetidos contabilizados = %d, quiero 1: %#v", second.Reasons["channel_duplicate"], second.Reasons)
	}
	if second.Reasons["channel_collision"] != 0 {
		t.Fatalf("colisiones = %d, quiero 0", second.Reasons["channel_collision"])
	}
	data := mustReadFile(t, filepath.Join(dir, "run-ch-ident", "report.json"))
	var disk RunReport
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatalf("releer informe: %v", err)
	}
	if len(disk.Channels) != 5 {
		t.Fatalf("report.json en disco tiene %d canales, quiero 5", len(disk.Channels))
	}
}

// T1.2 (cierre): motivos por fase agotada, reasons.truncated, evidencia que
// apunta a registros persistidos y concurrencia observada, no configurada.
func TestRunBudgetEvidenceAndObservedConcurrency(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	for _, name := range []string{"one", "two"} {
		mux.HandleFunc("/"+name+".m3u", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,X\nhttp://127.0.0.1:1/x.ts\n"))
		})
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxCandidates = 1 // el segundo candidato se descarta por presupuesto
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Seeds: []string{"iptv"}, StateDir: dir, RunID: "run-budget-evidence", Now: fixedNow,
		Providers: []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
			{URL: srv.URL + "/one.m3u", Provider: "github", QueryID: "q1:evidence"},
			{URL: srv.URL + "/two.m3u", Provider: "github", QueryID: "q1:evidence"},
		}}},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.BudgetExhausted == 0 || rep.Truncated == 0 {
		t.Fatalf("sin agotamiento observable: budget=%d trunc=%d", rep.BudgetExhausted, rep.Truncated)
	}
	if rep.Reasons["truncated"] != rep.Truncated {
		t.Fatalf("reasons.truncated=%d, total=%d", rep.Reasons["truncated"], rep.Truncated)
	}
	if rep.Reasons[string(ReasonBudgetExhausted)] != rep.BudgetExhausted {
		t.Fatalf("reasons.budget_exhausted no cuadra: %#v", rep.Reasons)
	}
	phases := map[string]BudgetPhaseReport{}
	for _, b := range rep.BudgetPhases {
		phases[b.Phase] = b
	}
	for _, name := range []string{"candidates", "documents"} {
		if phases[name].Reason != string(ReasonBudgetExhausted) {
			t.Fatalf("fase %q sin motivo de agotamiento: %#v", name, phases[name])
		}
		if !strings.HasPrefix(phases[name].Evidence, "frontier:") {
			t.Fatalf("evidencia no verificable en fase %q: %q", name, phases[name].Evidence)
		}
	}
	// La referencia de evidencia debe existir en frontier.jsonl.
	frontierData := string(mustReadFile(t, filepath.Join(dir, "run-budget-evidence", "frontier.jsonl")))
	ref := phases["candidates"].Evidence
	seq := ref[strings.LastIndex(ref, ":")+1:]
	if !strings.Contains(frontierData, `"seq":`+seq) {
		t.Fatalf("referencia %q no resoluble en frontier.jsonl", ref)
	}
	if phases["channels"].Evidence != "" && !strings.Contains(rep.Channels[len(rep.Channels)-1].ChannelID, strings.TrimPrefix(phases["channels"].Evidence, "report:channel:")) {
		t.Fatalf("evidencia de canales no resoluble: %q", phases["channels"].Evidence)
	}
	if phases["concurrency"].Limit != st.Concurrency || phases["concurrency"].Used != 1 {
		t.Fatalf("concurrencia máxima: %#v (config=%d)", phases["concurrency"], st.Concurrency)
	}
	if phases["concurrency"].Reason != "observed_max" || phases["concurrency_avg"].Reason != "observed_average" {
		t.Fatalf("concurrencia sin semántica explícita: %#v / %#v", phases["concurrency"], phases["concurrency_avg"])
	}
	if phases["concurrency_avg"].Used != 1 {
		t.Fatalf("concurrencia promedio = %d, quiero 1", phases["concurrency_avg"].Used)
	}
}

// DEF-19/DEF-20: el journal de descubrimiento permite reconstruir la ejecución
// real con eventos tipados, secuencia única y redacción D6.
func TestRunDiscoveryEventsReconstructExecution(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n" +
			"#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts?token=SECRETO\n" +
			"#EXTINF:-1,B\nhttp://127.0.0.1:1/b.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.AllowedContentTypes = []string{"", "application/vnd.apple.mpegurl", "audio/x-mpegurl"}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Seeds: []string{"iptv"}, StateDir: dir, RunID: "run-events", Now: fixedNow,
		Providers: []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
			{URL: srv.URL + "/list.m3u", Provider: "github", QueryID: "q1:events"},
		}}},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	data := string(mustReadFile(t, filepath.Join(dir, "run-events", "discovery-events.jsonl")))
	if strings.Contains(data, "SECRETO") || strings.Contains(data, "token=SECRETO") {
		t.Fatalf("eventos filtran datos sensibles: %s", data)
	}
	types := map[string]int{}
	var prev uint64
	for _, line := range strings.Split(strings.TrimSpace(data), "\n") {
		var ev DiscoveryEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("evento ilegible: %v", err)
		}
		if ev.Seq != prev+1 {
			t.Fatalf("secuencia no monótona: %d tras %d", ev.Seq, prev)
		}
		prev = ev.Seq
		types[ev.Type]++
	}
	for _, typ := range []string{"run_started", "provider_query", "candidate", "document", "extraction", "channel", "run_finished"} {
		if types[typ] == 0 {
			t.Fatalf("falta evento %q: %#v", typ, types)
		}
	}
	if types["channel"] != len(rep.Channels) {
		t.Fatalf("eventos de canal = %d, objetos = %d", types["channel"], len(rep.Channels))
	}
	var finished DiscoveryEvent
	for _, line := range strings.Split(strings.TrimSpace(data), "\n") {
		var ev DiscoveryEvent
		_ = json.Unmarshal([]byte(line), &ev)
		if ev.Type == "run_finished" {
			finished = ev
		}
	}
	if finished.Data["channels"].(float64) != float64(rep.Totals.Channels) ||
		finished.Data["documents"].(float64) != float64(rep.Totals.Documents) {
		t.Fatalf("run_finished no cuadra con el informe: %#v", finished.Data)
	}
}
