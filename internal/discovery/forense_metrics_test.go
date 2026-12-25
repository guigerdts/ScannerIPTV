package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/m3u"
)

// channelPageProvider es un proveedor de índice mínimo para aislar la
// contabilidad de canales sin depender de HTTP ni de extracción.
type channelPageProvider struct {
	id       ProviderID
	channels []contract.Channel
	indexURL string
	calls    int
}

func (p *channelPageProvider) ID() ProviderID              { return p.id }
func (p *channelPageProvider) Capabilities() CapabilitySet { return CapPublicIndex }
func (p *channelPageProvider) Status() ProviderStatus      { return StatusEnabled }
func (p *channelPageProvider) Close() error                { return nil }

func (p *channelPageProvider) Search(_ context.Context, q Query, page Page) (ResultPage, error) {
	p.calls++
	if page.Number > 1 {
		return ResultPage{StopReason: "exhausted"}, nil
	}
	return ResultPage{
		Channels: p.channels,
		SourceEvidence: []SourceEvidence{{
			Provider: p.id, QueryID: q.ID, Reference: contract.Redact(p.indexURL),
			Fingerprint: contract.Fingerprint(p.indexURL), ObservedAt: "2026-12-25T00:00:00Z",
		}},
		indexSourceURL: p.indexURL, indexSourceKind: "playlist_m3u",
		StopReason: "exhausted",
	}, nil
}

// F-03: un índice local de dos canales consultado dos veces reutiliza la
// extracción cacheada y cuenta dos canales extraídos únicos, no cuatro.
func TestF03CachedIndexQueriesCountExtractionOnce(t *testing.T) {
	var srv *httptest.Server
	var indexHits int32
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&indexHits, 1)
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		fmt.Fprintf(w, "#EXTM3U\n"+
			"#EXTINF:-1 tvg-id=\"a\",A\n%s/a.m3u8\n"+
			"#EXTINF:-1 tvg-id=\"b\",B\n%s/b.m3u8\n", srv.URL, srv.URL)
	}))
	defer srv.Close()

	dir := t.TempDir()
	w := NewWebIndex(WebIndexOptions{
		ID: "iptvindex", Indexes: []string{srv.URL + "/index.m3u"}, UserAgent: UserAgent("test"),
		Fetcher: loopbackFetcher(2*time.Second, 1, nil), MaxBytes: 1 << 20,
		AllowedContentTypes: []string{"audio/x-mpegurl", ""},
	})
	var deliveries int
	var delivered int
	st := testRunSettings()
	st.MaxDocuments = 1
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{w}, Seeds: []string{"iptv", "live"},
		StateDir: dir, RunID: "run-f03-cached", Now: fixedNow, UserAgent: UserAgent("test"),
		OnSource: func(_ DiscoveredSource, chans []contract.Channel) {
			deliveries++
			delivered += len(chans)
		},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 1, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := atomic.LoadInt32(&indexHits); got != 1 {
		t.Fatalf("descargas físicas = %d, quiero 1", got)
	}
	if deliveries != 1 || delivered != 2 {
		t.Fatalf("entregas OnSource=%d canales=%d, quiero 1/2", deliveries, delivered)
	}
	if len(rep.Channels) != 2 {
		t.Fatalf("objetos de canal = %d, quiero 2 (sin duplicar por consulta cacheada): %#v", len(rep.Channels), rep.Channels)
	}
	if rep.Totals.ChannelsExtracted != 2 || rep.Totals.Channels != 2 {
		t.Fatalf("totales = %#v, quiero extraídos=2 canales=2", rep.Totals)
	}
	m := rep.Metrics
	if m.QueriesExecuted != 2 || m.QueriesEffective != 1 || m.QueriesCached != 1 {
		t.Fatalf("consultas = %#v, quiero ejecutadas=2 efectivas=1 sintéticas=1", m)
	}
	if m.ExtractedChannels != 2 || m.ExtractedUniqueChannels != 2 || m.DuplicateChannels != 0 ||
		m.LimitedChannels != 0 || m.EmittedChannels != 2 || m.UniqueChannels != 2 {
		t.Fatalf("métricas de canales = %#v, quiero extraídos=2 únicos=2 duplicados=0 limitados=0 emitidos=2 unique=2", m)
	}
	if len(rep.Providers) != 1 {
		t.Fatalf("proveedores = %#v", rep.Providers)
	}
	p := rep.Providers[0]
	if p.Queries != 2 || p.EffectiveQueries != 1 || p.CachedQueries != 1 ||
		p.Channels != 2 || p.UniqueChannels != 2 {
		t.Fatalf("proveedor = %#v, quiero queries=2 efectivas=1 sintéticas=1 canales=2 únicos=2", p)
	}
	// Los eventos de canal coinciden con los objetos del informe y el JSON final
	// conserva la misma semántica.
	data := mustReadFile(t, filepath.Join(dir, "run-f03-cached", "report.json"))
	var decoded struct {
		Providers []ProviderReport `json:"providers"`
		Metrics   MetricsReport    `json:"metrics"`
		Totals    TotalsReport     `json:"totals"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Providers[0].Channels != 2 || decoded.Providers[0].UniqueChannels != 2 ||
		decoded.Providers[0].EffectiveQueries != 1 || decoded.Providers[0].CachedQueries != 1 ||
		decoded.Metrics.ExtractedChannels != 2 || decoded.Metrics.ExtractedUniqueChannels != 2 ||
		decoded.Metrics.DuplicateChannels != 0 || decoded.Metrics.EmittedChannels != 2 ||
		decoded.Totals.ChannelsExtracted != 2 || decoded.Totals.ChannelsExtractedUnique != 2 {
		t.Fatalf("report.json inconsistente: providers=%#v metrics=%#v totals=%#v", decoded.Providers, decoded.Metrics, decoded.Totals)
	}
	events := mustReadFile(t, filepath.Join(dir, "run-f03-cached", "discovery-events.jsonl"))
	channelEvents := 0
	for _, line := range strings.Split(strings.TrimSpace(string(events)), "\n") {
		if strings.Contains(line, `"type":"channel"`) {
			channelEvents++
		}
	}
	if channelEvents != len(rep.Channels) {
		t.Fatalf("eventos de canal=%d, objetos=%d; deben coincidir", channelEvents, len(rep.Channels))
	}
}

// F-03: un índice con 100 canales y MaxChannels=50 distingue extraídos únicos
// (100), limitados (50) y emitidos (50).
func TestF03IndexMaxChannelsSeparatesExtractedEmittedLimited(t *testing.T) {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=\"c%d\",Canal %d\nhttp://stream.test/c%d.ts\n", i, i, i)
	}
	indexURL := "http://index.test/list.m3u"
	p := &channelPageProvider{id: "iptvindex", indexURL: indexURL, channels: parseTestM3U(t, b.String(), indexURL)}
	dir := t.TempDir()
	st := testRunSettings()
	st.MaxChannels = 50
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{p}, Seeds: []string{"iptv"},
		StateDir: dir, RunID: "run-f03-limit", Now: fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Totals.ChannelsExtracted != 100 || rep.Totals.ChannelsExtractedUnique != 100 ||
		rep.Totals.ChannelsDuplicate != 0 || rep.Totals.ChannelsLimited != 50 || rep.Totals.Channels != 50 {
		t.Fatalf("totales = %#v, quiero extraídos=100 únicos=100 duplicados=0 limitados=50 entregados=50", rep.Totals)
	}
	m := rep.Metrics
	if m.ExtractedChannels != 100 || m.ExtractedUniqueChannels != 100 || m.DuplicateChannels != 0 ||
		m.LimitedChannels != 50 || m.EmittedChannels != 50 || m.UniqueChannels != 100 {
		t.Fatalf("métricas = %#v, quiero extraídos=100 únicos=100 limitados=50 emitidos=50 unique=100", m)
	}
	if len(rep.Channels) != 100 || countEmitted(rep.Channels) != 50 {
		t.Fatalf("objetos=%d emitidos=%d, quiero 100/50", len(rep.Channels), countEmitted(rep.Channels))
	}
	states := map[string]int{}
	for _, c := range rep.Channels {
		states[c.State]++
	}
	if states[ChannelStateEmitted] != 50 || states[ChannelStateLimited] != 50 {
		t.Fatalf("estados=%#v, quiero emitted=50 limited=50", states)
	}
	if len(rep.Sources) != 1 || rep.Sources[0].Channels != 50 {
		t.Fatalf("fuentes=%#v, quiero 1 fuente con 50 canales", rep.Sources)
	}
	if len(rep.Providers) != 1 || rep.Providers[0].Channels != 100 || rep.Providers[0].UniqueChannels != 100 {
		t.Fatalf("métricas de proveedor=%#v, quiero canales=100 únicos=100", rep.Providers)
	}
}

// F-03: un índice con duplicados separa extraídos en bruto, únicos y duplicados.
func TestF03IndexWithDuplicatesSeparatesCounts(t *testing.T) {
	indexURL := "http://index.test/dup.m3u"
	list := "#EXTM3U\n" +
		"#EXTINF:-1,A\nhttp://stream.test/a.ts\n" +
		"#EXTINF:-1,A repetido\nhttp://stream.test/a.ts\n" +
		"#EXTINF:-1,B\nhttp://stream.test/b.ts\n"
	p := &channelPageProvider{id: "iptvindex", indexURL: indexURL, channels: parseTestM3U(t, list, indexURL)}
	rep, err := Run(context.Background(), RunOptions{
		Settings: testRunSettings(), Providers: []Provider{p}, Seeds: []string{"iptv"},
		StateDir: t.TempDir(), RunID: "run-f03-dup", Now: fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Totals.ChannelsExtracted != 3 || rep.Totals.ChannelsExtractedUnique != 2 ||
		rep.Totals.ChannelsDuplicate != 1 || rep.Totals.Channels != 2 {
		t.Fatalf("totales=%#v, quiero extraídos=3 únicos=2 duplicados=1 entregados=2", rep.Totals)
	}
	m := rep.Metrics
	if m.ExtractedChannels != 3 || m.ExtractedUniqueChannels != 2 || m.DuplicateChannels != 1 ||
		m.EmittedChannels != 2 || m.LimitedChannels != 0 || m.UniqueChannels != 2 {
		t.Fatalf("métricas=%#v", m)
	}
	states := map[string]int{}
	for _, c := range rep.Channels {
		states[c.State]++
	}
	if states[ChannelStateEmitted] != 2 || states[ChannelStateDiscarded] != 1 {
		t.Fatalf("estados=%#v, quiero emitted=2 discarded=1", states)
	}
	if len(rep.Providers) != 1 || rep.Providers[0].Channels != 3 || rep.Providers[0].UniqueChannels != 2 {
		t.Fatalf("proveedor=%#v, quiero canales=3 únicos=2", rep.Providers)
	}
}

// F-09: dos proveedores que exponen los mismos canales no inflan el conteo
// global de únicos y dejan explícito el duplicado.
func TestF09MultipleProvidersSameChannels(t *testing.T) {
	chans := parseTestM3U(t, "#EXTM3U\n#EXTINF:-1,A\nhttp://stream.test/a.ts\n#EXTINF:-1,B\nhttp://stream.test/b.ts\n", "http://index.test/x.m3u")
	p1 := &channelPageProvider{id: "alpha", indexURL: "http://index.test/alpha.m3u", channels: chans}
	p2 := &channelPageProvider{id: "beta", indexURL: "http://index.test/beta.m3u", channels: chans}
	rep, err := Run(context.Background(), RunOptions{
		Settings: testRunSettings(), Providers: []Provider{p2, p1}, Seeds: []string{"iptv"},
		StateDir: t.TempDir(), RunID: "run-f09-providers", Now: fixedNow,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Totals.ChannelsExtracted != 4 || rep.Totals.ChannelsExtractedUnique != 2 ||
		rep.Totals.ChannelsDuplicate != 2 || rep.Totals.Channels != 2 || rep.Totals.Sources != 1 {
		t.Fatalf("totales=%#v, quiero extraídos=4 únicos=2 duplicados=2 entregados=2 fuentes=1", rep.Totals)
	}
	m := rep.Metrics
	if m.ExtractedChannels != 4 || m.ExtractedUniqueChannels != 2 || m.DuplicateChannels != 2 ||
		m.EmittedChannels != 2 || m.UniqueChannels != 2 || m.QueriesExecuted != 2 {
		t.Fatalf("métricas=%#v", m)
	}
	if len(rep.Providers) != 2 {
		t.Fatalf("proveedores=%#v", rep.Providers)
	}
	for _, pr := range rep.Providers {
		if pr.Channels != 2 || pr.UniqueChannels != 2 || pr.Queries != 1 || pr.EffectiveQueries != 1 || pr.CachedQueries != 0 {
			t.Fatalf("proveedor %s=%#v, quiero canales=2 únicos=2 consultas=1 efectivas=1 sintéticas=0", pr.ID, pr)
		}
	}
	if len(rep.Channels) != 4 || countEmitted(rep.Channels) != 2 {
		t.Fatalf("objetos=%d emitidos=%d, quiero 4/2", len(rep.Channels), countEmitted(rep.Channels))
	}
}

// parseTestM3U usa el parser real y falla la prueba si la lista no es válida.
func parseTestM3U(t *testing.T, body, base string) []contract.Channel {
	t.Helper()
	pl, err := m3u.Parse(strings.NewReader(body), contract.ParseOptions{})
	if err != nil {
		t.Fatalf("parsear M3U de prueba: %v\n%s", err, body)
	}
	out := make([]contract.Channel, 0, len(pl.Channels))
	for i, ch := range pl.Channels {
		ch.Seq = i + 1
		if strings.HasPrefix(ch.URL, "/") {
			ch.URL = strings.TrimSuffix(base, "/") + ch.URL
		}
		out = append(out, ch)
	}
	return out
}
