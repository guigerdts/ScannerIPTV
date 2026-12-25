package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Launched provider stub with configurable requirements and results.
type requirementProvider struct {
	id     ProviderID
	status ProviderStatus
	caps   CapabilitySet
	reqs   []Requirement
	calls  int
	res    func(call int) (ResultPage, error)
}

func (p *requirementProvider) ID() ProviderID              { return p.id }
func (p *requirementProvider) Capabilities() CapabilitySet { return p.caps }
func (p *requirementProvider) Status() ProviderStatus      { return p.status }
func (p *requirementProvider) Close() error                { return nil }
func (p *requirementProvider) Requirements() []Requirement { return p.reqs }
func (p *requirementProvider) Search(_ context.Context, _ Query, page Page) (ResultPage, error) {
	p.calls++
	if p.res != nil {
		return p.res(p.calls)
	}
	return ResultPage{StopReason: "exhausted"}, nil
}

// El registro enumera todos los adaptadores y aísla un fallo de inicialización:
// el fallo queda visible en el inventario y no impide construir al resto.
func TestRegistryEnumeratesAndIsolatesInitFailure(t *testing.T) {
	r := NewProviderRegistry()
	if err := r.Register("alpha", func(id ProviderID, _ ProviderOptions) (Provider, error) {
		return &pagedProvider{id: id, pages: map[int]ResultPage{1: {StopReason: "exhausted"}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register("broken", func(id ProviderID, _ ProviderOptions) (Provider, error) {
		return nil, errors.New("configuración de prueba inválida")
	}); err != nil {
		t.Fatal(err)
	}
	if !r.Has("alpha") || r.Has("missing") {
		t.Fatal("Has no refleja el registro")
	}
	got := r.BuildAll(ProviderOptions{})
	if len(got) != 2 {
		t.Fatalf("BuildAll = %d proveedores, quiero 2", len(got))
	}
	if got[0].ID() != "alpha" || got[1].ID() != "broken" {
		t.Fatalf("orden = %s,%s", got[0].ID(), got[1].ID())
	}
	if ProviderAvailability(got[0]) != AvailabilityReady {
		t.Fatalf("alpha disponibilidad = %s", ProviderAvailability(got[0]))
	}
	if ProviderAvailability(got[1]) != AvailabilityTemporarilyUnavailable {
		t.Fatalf("broken disponibilidad = %s", ProviderAvailability(got[1]))
	}
	ie, ok := got[1].(InitErrorReporter)
	if !ok || ie.InitError() == "" {
		t.Fatalf("fallo de inicialización no visible: %#v", got[1])
	}
	if _, err := r.Build([]ProviderID{"missing"}, ProviderOptions{}); err == nil {
		t.Fatal("ID no registrado aceptado")
	}
}

// La taxonomía de disponibilidad deriva requisitos exactos: webindex/websearch
// exigen configuración, iptvindex está listo y credenciales faltantes se
// clasifican aparte. Un requisito insatisfecho nunca se presenta operativo.
func TestAvailabilityAndRequirementsTaxonomy(t *testing.T) {
	webEmpty := NewWebIndex(WebIndexOptions{ID: "webindex"})
	if got := ProviderAvailability(webEmpty); got != AvailabilityConfigurationRequired {
		t.Fatalf("webindex sin índices = %s, quiero configuration_required", got)
	}
	reqs := ProviderRequirements(webEmpty)
	if len(reqs) != 1 || reqs[0].Key != "discovery.web_indexes" || reqs[0].Satisfied || reqs[0].Description == "" {
		t.Fatalf("requisito webindex = %#v", reqs)
	}
	webReady := NewWebIndex(WebIndexOptions{ID: "webindex", Indexes: []string{"https://example.test/index.html"}})
	if got := ProviderAvailability(webReady); got != AvailabilityReadyWithConfiguration {
		t.Fatalf("webindex configurado = %s, quiero ready_with_configuration", got)
	}
	searchEmpty := NewWebIndex(WebIndexOptions{ID: "websearch"})
	if got := ProviderAvailability(searchEmpty); got != AvailabilityConfigurationRequired {
		t.Fatalf("websearch sin endpoint = %s", got)
	}
	if reqs := ProviderRequirements(searchEmpty); len(reqs) != 1 || reqs[0].Key != "discovery.web_search_url" {
		t.Fatalf("requisito websearch = %#v", reqs)
	}
	searchReady := NewWebIndex(WebIndexOptions{ID: "websearch", SearchTemplate: "https://example.test/s?q={q}"})
	if got := ProviderAvailability(searchReady); got != AvailabilityReadyWithConfiguration {
		t.Fatalf("websearch configurado = %s", got)
	}
	indexReady := NewWebIndex(WebIndexOptions{ID: "iptvindex", Indexes: []string{PublicIPTVIndexURL}})
	if got := ProviderAvailability(indexReady); got != AvailabilityReady {
		t.Fatalf("iptvindex = %s, quiero ready", got)
	}
	if reqs := ProviderRequirements(indexReady); len(reqs) != 0 {
		t.Fatalf("iptvindex no depende de configuración, requisitos = %#v", reqs)
	}

	creds := &requirementProvider{
		id: "private", status: StatusUnavailable, caps: CapSearch,
		reqs: []Requirement{{Kind: RequirementKindCredentials, Key: "auth.token", Description: "token autorizado", Satisfied: false}},
	}
	if got := ProviderAvailability(creds); got != AvailabilityCredentialsRequired {
		t.Fatalf("credenciales faltantes = %s", got)
	}
	if got := ProviderAvailability(&requirementProvider{id: "off", status: StatusDisabled, caps: CapSearch}); got != AvailabilityUnsupported {
		t.Fatalf("disabled = %s, quiero unsupported", got)
	}
}

// El informe incluye todo adaptador registrado (operativo o no), un fallo no
// frena a los demás y la cuota agotada corta solo a su proveedor.
func TestRunInventoryIsolationAndQuotaContinuity(t *testing.T) {
	quota := &requirementProvider{
		id: "quota", status: StatusEnabled, caps: CapSearch,
		res: func(call int) (ResultPage, error) {
			return ResultPage{Quota: QuotaState{Exhausted: true}, StopReason: "quota_exhausted"}, nil
		},
	}
	ready := &requirementProvider{
		id: "ready", status: StatusEnabled, caps: CapSearch,
		res: func(call int) (ResultPage, error) {
			return ResultPage{StopReason: "exhausted"}, nil
		},
	}
	needsConfig := &requirementProvider{
		id: "needs", status: StatusUnavailable, caps: CapDirectory,
		reqs: []Requirement{{Kind: RequirementKindConfiguration, Key: "discovery.web_indexes", Description: "índices requeridos", Satisfied: false}},
	}
	rep, err := Run(context.Background(), RunOptions{
		Settings:  testRunSettings(),
		Providers: []Provider{quota, ready, needsConfig},
		Seeds:     []string{"iptv", "m3u"},
		StateDir:  t.TempDir(),
		RunID:     "run-inventory",
		Now:       fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	byID := map[ProviderID]ProviderReport{}
	for _, p := range rep.Providers {
		byID[p.ID] = p
	}
	if len(byID) != 3 {
		t.Fatalf("inventario = %#v, quiero 3 adaptadores", rep.Providers)
	}
	if p := byID["needs"]; p.Availability != AvailabilityConfigurationRequired || p.Executed || p.Queries != 0 || len(p.Requirements) != 1 || p.Requirements[0].Satisfied {
		t.Fatalf("adaptador no operativo mal reportado: %#v", p)
	}
	if p := byID["quota"]; !p.Executed || p.Queries != 1 {
		t.Fatalf("cuota agotada debe cortar solo a su proveedor tras 1 consulta: %#v", p)
	}
	if p := byID["ready"]; !p.Executed || p.Queries != 2 {
		t.Fatalf("el resto debe seguir sus 2 consultas: %#v", p)
	}
	if quota.calls != 1 || ready.calls != 2 || needsConfig.calls != 0 {
		t.Fatalf("llamadas quota=%d ready=%d needs=%d", quota.calls, ready.calls, needsConfig.calls)
	}
	if rep.Metrics.QueriesExecuted != 3 {
		t.Fatalf("metrics queries = %d, quiero 3", rep.Metrics.QueriesExecuted)
	}
}

// IPTVIndex con consultas generadas descarga y procesa el índice una vez; las
// ocho magnitudes separan consultas, descargas, documentos, fuentes y canales.
func TestIPTVIndexGeneratedQueriesReuseDownloadAndMetrics(t *testing.T) {
	var indexHits int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/index.m3u") {
			atomic.AddInt32(&indexHits, 1)
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			fmt.Fprintf(w, "#EXTM3U\n"+
				"#EXTINF:-1 tvg-id=\"a\",A\n%s/a.m3u8\n"+
				"#EXTINF:-1 tvg-id=\"b\",B\n%s/b.m3u8\n"+
				"#EXTINF:-1 tvg-id=\"c\",C\n%s/c.m3u8\n", srv.URL, srv.URL, srv.URL)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	indexURL := srv.URL + "/index.m3u?token=privado"
	w := NewWebIndex(WebIndexOptions{
		ID: "iptvindex", Indexes: []string{indexURL}, UserAgent: UserAgent("test"),
		Fetcher: loopbackFetcher(2*time.Second, 1, nil), MaxBytes: 1 << 20,
		AllowedContentTypes: []string{"audio/x-mpegurl", ""},
	})
	dir := t.TempDir()
	st := testRunSettings()
	st.MaxDocuments = 1
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{w}, Seeds: nil,
		StateDir: dir, RunID: "run-index-dedup", Now: fixedNow,
		UserAgent: UserAgent("test"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := atomic.LoadInt32(&indexHits); got != 1 {
		t.Fatalf("descargas físicas del índice = %d, quiero 1", got)
	}
	if len(rep.Providers) != 1 || rep.Providers[0].Downloads != 1 || rep.Providers[0].DocsParsed != 1 {
		t.Fatalf("métricas por proveedor = %#v", rep.Providers)
	}
	queries := len(rep.Queries)
	if queries < 2 {
		t.Fatalf("se esperaban consultas generadas, got %d", queries)
	}
	m := rep.Metrics
	if m.QueriesExecuted != queries || m.QueriesEffective != 1 || m.QueriesCached != queries-1 ||
		m.PhysicalDownloads != 1 || m.DocumentsHandled != 1 ||
		m.UniqueSources != 1 || m.UniqueChannels != 3 {
		t.Fatalf("métricas = %#v (queries=%d), quiero consultas=%d efectivas=1 cacheadas=%d downloads=1 docs=1 sources=1 unique=3",
			m, queries, queries, queries-1)
	}
	// F-03: la extracción cacheada se cuenta una sola vez (3 únicos extraídos),
	// no una vez por cada consulta semilla.
	if m.ExtractedChannels != 3 || m.ExtractedUniqueChannels != 3 || m.DuplicateChannels != 0 ||
		m.LimitedChannels != 0 || m.EmittedChannels != 3 {
		t.Fatalf("canales del índice = %#v, quiero extraídos=3 únicos=3 duplicados=0 limitados=0 emitidos=3", m)
	}
	p := rep.Providers[0]
	if p.Queries != queries || p.EffectiveQueries != 1 || p.CachedQueries != queries-1 ||
		p.Channels != 3 || p.UniqueChannels != 3 {
		t.Fatalf("métricas del proveedor = %#v, quiero queries=%d efectivas=1 cacheadas=%d canales=3 únicos=3",
			p, queries, queries-1)
	}
	data, err := os.ReadFile(filepath.Join(dir, "run-index-dedup", "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "privado") {
		t.Fatal("token del índice filtrado en el informe")
	}
	var decoded struct {
		Metrics MetricsReport `json:"metrics"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Metrics.PhysicalDownloads != 1 || decoded.Metrics.DocumentsHandled != 1 {
		t.Fatalf("métricas persistidas = %#v", decoded.Metrics)
	}
}

// Los resultados de mecanismos distintos alimentan el mismo crawler y las
// referencias recursivas de un documento se siguen hasta la lista final.
func TestCrawlerFedByDistinctMechanismsRecursiveReferences(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/a.html":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><body><a href="/b.html">siguiente</a></body></html>`)
		case "/b.html":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><body><a href="/recursiva.m3u">lista</a></body></html>`)
		case "/recursiva.m3u":
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1 tvg-id=\"r1\",Recursivo\n%s/r1.m3u8\n", srv.URL)
		case "/otra.m3u":
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1 tvg-id=\"o1\",Otra\n%s/o1.m3u8\n", srv.URL)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	first := &directoryStub{id: "directorio-a",
		cands: []Candidate{{URL: srv.URL + "/a.html", Title: "pagina"}}}
	second := &publicIndexStub{id: "indice-b",
		cands: []Candidate{{URL: srv.URL + "/otra.m3u", Title: "lista"}}}
	st := testRunSettings()
	st.AllowedContentTypes = append(st.AllowedContentTypes, "text/html")
	rep, err := Run(context.Background(), RunOptions{
		Settings:  st,
		Providers: []Provider{first, second},
		Seeds:     []string{"iptv"},
		StateDir:  t.TempDir(),
		RunID:     "run-multi-source",
		Now:       fixedNow,
		Crawler:   testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Documents) != 4 {
		t.Fatalf("documentos = %d, quiero 4 (a.html, b.html, recursiva.m3u, otra.m3u): %#v", len(rep.Documents), rep.Documents)
	}
	if len(rep.Sources) != 2 || rep.Totals.Channels != 2 {
		t.Fatalf("fuentes=%d canales=%d, quiero 2 y 2", len(rep.Sources), rep.Totals.Channels)
	}
	providers := map[ProviderID]CandidateReport{}
	for _, c := range rep.Candidates {
		if _, ok := providers[c.Provider]; !ok {
			providers[c.Provider] = c
		}
	}
	if _, ok := providers["directorio-a"]; !ok {
		t.Fatalf("sin candidato del primer mecanismo: %#v", rep.Candidates)
	}
	if _, ok := providers["indice-b"]; !ok {
		t.Fatalf("sin candidato del segundo mecanismo: %#v", rep.Candidates)
	}
	if rep.Metrics.UniqueChannels != 2 || rep.Metrics.UniqueSources != 2 {
		t.Fatalf("métricas = %#v", rep.Metrics)
	}
	if rep.Providers[0].Capabilities == "" || rep.Providers[1].Capabilities == "" {
		t.Fatalf("inventario sin capacidades: %#v", rep.Providers)
	}
}

type directoryStub struct {
	id    ProviderID
	cands []Candidate
}

func (d *directoryStub) ID() ProviderID              { return d.id }
func (d *directoryStub) Capabilities() CapabilitySet { return CapDirectory }
func (d *directoryStub) Status() ProviderStatus      { return StatusEnabled }
func (d *directoryStub) Close() error                { return nil }
func (d *directoryStub) SearchDirectory(_ context.Context, _ Query, _ Page) (ResultPage, error) {
	return ResultPage{Candidates: append([]Candidate(nil), d.cands...)}, nil
}

type publicIndexStub struct {
	id    ProviderID
	cands []Candidate
}

func (p *publicIndexStub) ID() ProviderID              { return p.id }
func (p *publicIndexStub) Capabilities() CapabilitySet { return CapPublicIndex }
func (p *publicIndexStub) Status() ProviderStatus      { return StatusEnabled }
func (p *publicIndexStub) Close() error                { return nil }
func (p *publicIndexStub) SearchPublicIndex(_ context.Context, _ Query, _ Page) (ResultPage, error) {
	return ResultPage{Candidates: append([]Candidate(nil), p.cands...)}, nil
}
