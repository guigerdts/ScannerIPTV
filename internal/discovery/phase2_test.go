package discovery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/contract"
)

// T2.3: no se genera la consulta duplicada "m3u m3u".
func TestGeneratedQueriesNoDuplicateFormat(t *testing.T) {
	got := generatedQueries([]string{"iptv", "m3u", "lista iptv"}, 12)
	seen := map[string]bool{}
	for _, q := range got {
		if seen[strings.ToLower(q)] {
			t.Fatalf("consulta duplicada %q en %#v", q, got)
		}
		seen[strings.ToLower(q)] = true
	}
	for _, q := range got {
		if strings.EqualFold(q, "m3u m3u") {
			t.Fatalf("consulta duplicada 'm3u m3u' generada: %#v", got)
		}
	}
}

// T2.3: precisión explicable sobre un corpus etiquetado. La relevancia no es L5.
func TestClassifyCandidatePrecision(t *testing.T) {
	cases := []struct {
		url   string
		title string
		want  string
	}{
		{"https://example.test/lista.m3u8", "IPTV", RelevanceAccepted},
		{"https://example.test/playlist.m3u", "canales", RelevanceAccepted},
		{"https://example.test/documento.pdf", "manual", RelevanceRejected},
		{"https://example.test/pagina.html", "inicio", RelevanceUncertain},
	}
	for _, tc := range cases {
		r := ClassifyCandidate(Candidate{URL: tc.url, Title: tc.title})
		if r.State != tc.want {
			t.Errorf("%s: estado=%s quiero=%s razones=%v", tc.url, r.State, tc.want, r.Reasons)
		}
		if len(r.Reasons) == 0 {
			t.Errorf("%s sin razones: %#v", tc.url, r)
		}
	}
}

type pagedProvider struct {
	id     ProviderID
	pages  map[int]ResultPage
	errs   map[int]error
	called []int
}

func (p *pagedProvider) ID() ProviderID              { return p.id }
func (p *pagedProvider) Capabilities() CapabilitySet { return CapSearch }
func (p *pagedProvider) Status() ProviderStatus      { return StatusEnabled }
func (p *pagedProvider) Close() error                { return nil }
func (p *pagedProvider) Search(_ context.Context, q Query, page Page) (ResultPage, error) {
	n := page.Number
	if n <= 0 {
		n = 1
	}
	p.called = append(p.called, n)
	if err, ok := p.errs[n]; ok {
		return ResultPage{}, err
	}
	if res, ok := p.pages[n]; ok {
		return res, nil
	}
	return ResultPage{StopReason: "exhausted"}, nil
}

// T2.2: se consumen todas las páginas reales, con evento por página y motivo.
func TestRunPaginatesAllPages(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	url1 := srv.URL + "/one.m3u"
	url2 := srv.URL + "/two.m3u"
	p := &pagedProvider{id: "paged", pages: map[int]ResultPage{
		1: {Candidates: []Candidate{{URL: url1, Title: "uno"}}, Next: &Page{Number: 2}},
		2: {Candidates: []Candidate{{URL: url2, Title: "dos"}}, StopReason: "exhausted"},
	}}
	st := testRunSettings()
	st.MaxPages = 3
	st.AllowedContentTypes = []string{"", "application/vnd.apple.mpegurl", "audio/x-mpegurl"}
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{p}, Seeds: []string{"iptv"},
		StateDir: dir, RunID: "run-pages", Now: fixedNow,
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(p.called) != 2 || p.called[0] != 1 || p.called[1] != 2 {
		t.Fatalf("páginas consultadas = %v, quiero [1 2]", p.called)
	}
	if len(rep.Queries) != 1 || rep.Queries[0].Pages != 2 || rep.Queries[0].StopReason != "exhausted" {
		t.Fatalf("consulta = %#v", rep.Queries)
	}
	if len(rep.Candidates) != 2 {
		t.Fatalf("candidatos = %d, quiero 2", len(rep.Candidates))
	}
	data := string(mustReadFile(t, filepath.Join(dir, "run-pages", "discovery-events.jsonl")))
	if got := strings.Count(data, `"type":"provider_page"`); got != 2 {
		t.Fatalf("eventos de página = %d, quiero 2: %s", got, data)
	}
	if !strings.Contains(data, `"next_token_hash":"`) {
		t.Fatalf("sin hash de cursor en el evento: %s", data)
	}
}

// T2.2: un cursor repetido se detecta y se detiene con motivo; no hay ciclo.
func TestRunPaginationCursorRepeat(t *testing.T) {
	p := &pagedProvider{id: "loop", pages: map[int]ResultPage{
		1: {Next: &Page{Number: 1, Cursor: "mismo"}},
		2: {Next: &Page{Number: 2, Cursor: "mismo"}},
	}}
	rep, err := Run(context.Background(), RunOptions{
		Settings:  func() RunSettings { s := testRunSettings(); s.MaxPages = 5; return s }(),
		Providers: []Provider{p}, Seeds: []string{"iptv"}, StateDir: t.TempDir(),
		RunID: "run-cursor", Now: fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Queries) != 1 || rep.Queries[0].StopReason != "cursor_repeat" {
		t.Fatalf("motivo = %#v", rep.Queries)
	}
	if len(p.called) > 3 {
		t.Fatalf("ciclo no detectado: páginas=%v", p.called)
	}
}

// T2.1: un proveedor nuevo se registra y se usa sin tocar run.go.
func TestProviderRegistryBuildsNewProvider(t *testing.T) {
	r := NewProviderRegistry()
	if err := r.Register("custom", func(id ProviderID, _ ProviderOptions) (Provider, error) {
		return &pagedProvider{id: id, pages: map[int]ResultPage{1: {StopReason: "exhausted"}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register("custom", nil); err == nil {
		t.Fatal("registro duplicado aceptado")
	}
	got, err := r.Build([]ProviderID{"custom"}, ProviderOptions{})
	if err != nil || len(got) != 1 || got[0].ID() != "custom" {
		t.Fatalf("build: %#v %v", got, err)
	}
	if _, err := r.Build([]ProviderID{"missing"}, ProviderOptions{}); err == nil {
		t.Fatal("proveedor no registrado aceptado")
	}
}

// T2.1/T2.2: proveedor web con índices declarados, robots y paginación real.
func TestWebIndexPaginatesAndRespectsRobots(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("User-agent: *\nDisallow: /privado/\n"))
	})
	mux.HandleFunc("/page1.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<a href="/a.m3u">uno</a>`))
	})
	mux.HandleFunc("/page2.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<a href="/b.m3u">dos</a>`))
	})
	mux.HandleFunc("/privado/index.html", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<a href="/secreto.m3u">x</a>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	w := NewWebIndex(WebIndexOptions{
		ID: "webindex", Indexes: []string{srv.URL + "/page1.html", srv.URL + "/page2.html"},
		UserAgent: "iptvscan-test", MaxBytes: 1 << 20,
		Fetcher: loopbackFetcher(2*time.Second, 2, nil),
	})
	q := Query{Text: "iptv", ID: "q1:web", MaxResults: 10}
	first, err := w.Search(context.Background(), q, Page{Number: 1})
	if err != nil || first.Next == nil || first.Next.Number != 2 || len(first.Candidates) != 1 {
		t.Fatalf("primera página: %#v %v", first, err)
	}
	if len(first.SourceEvidence) != 1 || first.SourceEvidence[0].Fingerprint == "" {
		t.Fatalf("sin procedencia de página: %#v", first.SourceEvidence)
	}
	second, err := w.Search(context.Background(), q, *first.Next)
	if err != nil || second.Next != nil || len(second.Candidates) != 1 {
		t.Fatalf("segunda página: %#v %v", second, err)
	}
	// El proveedor webindex declara capacidades reales y el privado se rechaza
	// con motivo tipado, sin evadir controles.
	blocked := NewWebIndex(WebIndexOptions{ID: "webindex", Indexes: []string{srv.URL + "/privado/index.html"}, UserAgent: "iptvscan-test", Fetcher: loopbackFetcher(2*time.Second, 2, nil)})
	_, err = blocked.Search(context.Background(), q, Page{Number: 1})
	if err == nil || !strings.Contains(err.Error(), "robots") {
		t.Fatalf("robots no aplicado: %v", err)
	}
}

// T2.2: la reanudación continúa en la página guardada y no repite la anterior.
func TestRunPaginationResumeContinues(t *testing.T) {
	dir := t.TempDir()
	p := &pagedProvider{id: "resume", pages: map[int]ResultPage{
		1: {Next: &Page{Number: 2}},
		2: {StopReason: "exhausted"},
	}}
	st := testRunSettings()
	st.MaxPages = 1
	opts := RunOptions{
		Settings: st, Providers: []Provider{p}, Seeds: []string{"iptv"},
		StateDir: dir, RunID: "run-page-resume", Now: fixedNow,
	}
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("primera corrida: %v", err)
	}
	data := string(mustReadFile(t, filepath.Join(dir, "run-page-resume", "pagination.json")))
	if !strings.Contains(data, `"next_page": 2`) {
		t.Fatalf("paginación no persistida: %s", data)
	}
	st.MaxPages = 3
	opts.Settings = st
	opts.Resume = true
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("reanudación: %v", err)
	}
	if len(p.called) < 2 || p.called[len(p.called)-1] != 2 {
		t.Fatalf("la reanudación no continuó en la página 2: %v", p.called)
	}
	for i := 0; i < len(p.called)-1; i++ {
		if p.called[i] == 2 {
			t.Fatalf("página 2 repetida: %v", p.called)
		}
	}
}

// T2.2: cuota agotada se distingue de agotamiento y de error.
func TestRunPaginationQuotaExhausted(t *testing.T) {
	p := &pagedProvider{id: "quota", pages: map[int]ResultPage{
		1: {Quota: QuotaState{Exhausted: true}, Next: &Page{Number: 2}},
	}}
	rep, err := Run(context.Background(), RunOptions{
		Settings:  func() RunSettings { s := testRunSettings(); s.MaxPages = 5; return s }(),
		Providers: []Provider{p}, Seeds: []string{"iptv"}, StateDir: t.TempDir(),
		RunID: "run-quota", Now: fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Queries) != 1 || rep.Queries[0].StopReason != "quota_exhausted" {
		t.Fatalf("motivo = %#v", rep.Queries)
	}
	if len(p.called) != 1 {
		t.Fatalf("se consultó tras agotar cuota: %v", p.called)
	}
}

// T2.2: un error parcial conserva los candidatos de las páginas ya obtenidas.
func TestRunPaginationPartialErrorKeepsEarlierCandidates(t *testing.T) {
	p := &pagedProvider{id: "partial", pages: map[int]ResultPage{
		1: {Candidates: []Candidate{{URL: "https://example.test/ok.m3u"}}, Next: &Page{Number: 2}},
	}, errs: map[int]error{2: NewError(contract.ClassTimeout, "provider", "timeout", true, "fallo parcial", nil)}}
	rep, err := Run(context.Background(), RunOptions{
		Settings:  func() RunSettings { s := testRunSettings(); s.MaxPages = 5; return s }(),
		Providers: []Provider{p}, Seeds: []string{"iptv"}, StateDir: t.TempDir(),
		RunID: "run-partial", Now: fixedNow,
	})
	if err != nil && !errors.Is(err, ErrAllProvidersFailed) {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Candidates) != 1 {
		t.Fatalf("candidato de la primera página perdido: %#v", rep.Candidates)
	}
	if rep.Queries[0].StopReason != "provider_error" || rep.Queries[0].Error == "" {
		t.Fatalf("error parcial no visible: %#v", rep.Queries[0])
	}
}

// Seguridad: un índice sin esquema http(s) se rechaza con motivo tipado.
func TestWebIndexRejectsInvalidIndex(t *testing.T) {
	w := NewWebIndex(WebIndexOptions{ID: "webindex", Indexes: []string{"ftp://example.test/x"}, UserAgent: "test"})
	_, err := w.Search(context.Background(), Query{Text: "iptv"}, Page{Number: 1})
	if err == nil {
		t.Fatal("índice inválido aceptado")
	}
}

// T2.1: los tipos de contenido configurados son observables en la decisión de fetch.
func TestWebIndexHonoursAllowedContentTypes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<a href="/a.m3u">uno</a>`))
	}))
	defer srv.Close()
	w := NewWebIndex(WebIndexOptions{
		ID: "webindex", Indexes: []string{srv.URL + "/index.html"}, UserAgent: "test",
		AllowedContentTypes: []string{"application/json"},
		Fetcher:             loopbackFetcher(2*time.Second, 2, nil),
	})
	_, err := w.Search(context.Background(), Query{Text: "iptv"}, Page{Number: 1})
	if err == nil || !strings.Contains(err.Error(), "content_type.not_allowed") {
		t.Fatalf("tipo no permitido aceptado: %v", err)
	}
}

// T2.1: la API pública de HN entrega páginas reales con candidatos y evidencia.
func TestHackerNewsPaginatesFromAPIContract(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		page := r.URL.Query().Get("page")
		if page == "0" {
			_, _ = w.Write([]byte(`{"hits":[{"title":"A","url":"https://a.test/lista.m3u8","objectID":"1"}],"nbHits":2,"nbPages":2,"page":0}`))
		} else {
			_, _ = w.Write([]byte(`{"hits":[{"title":"B","url":"https://b.test/playlist.m3u","objectID":"2"}],"nbHits":2,"nbPages":2,"page":1}`))
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	h := NewHackerNews(HackerNewsOptions{BaseURL: srv.URL, Fetcher: loopbackFetcher(2*time.Second, 2, nil), UserAgent: "iptvscan-test"})
	q := Query{Text: "iptv m3u", PageSize: 10, Budget: QueryBudget{MaxPages: 3}}
	first, err := h.Search(context.Background(), q, Page{Number: 1})
	if err != nil || len(first.Candidates) != 1 || first.Next == nil || first.Next.Number != 2 {
		t.Fatalf("primera página: %#v %v", first, err)
	}
	if len(first.SourceEvidence) != 1 || !strings.Contains(first.SourceEvidence[0].Reference, "***") {
		t.Fatalf("procedencia sin redacción: %#v", first.SourceEvidence)
	}
	second, err := h.Search(context.Background(), q, *first.Next)
	if err != nil || len(second.Candidates) != 1 || second.Next != nil || second.StopReason != "exhausted" {
		t.Fatalf("segunda página: %#v %v", second, err)
	}
}

// T2.1: una cuota agotada se distingue de un fin real de resultados.
func TestHackerNewsQuotaIsTyped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	h := NewHackerNews(HackerNewsOptions{BaseURL: srv.URL, Fetcher: loopbackFetcher(2*time.Second, 1, nil), UserAgent: "iptvscan-test"})
	_, err := h.Search(context.Background(), Query{Text: "iptv"}, Page{Number: 1})
	if err == nil || !strings.Contains(err.Error(), "quota.exhausted") {
		t.Fatalf("cuota no tipada: %v", err)
	}
}
