package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/contract"
)

// Regresión del hallazgo ALTO: los canales de un índice M3U deben producir
// SourceReport y nodos SubjectSource coherentes con totals, sin duplicar fuentes
// ni canales aunque el mismo índice reaparezca en varias consultas.
func TestIndexChannelsSourceTotalsAndProvenance(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/index.m3u") {
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			fmt.Fprintf(w, "#EXTM3U\n"+
				"#EXTINF:-1 tvg-id=\"id1\" group-title=\"A\",Canal Uno\n%s/uno.m3u8\n"+
				"#EXTINF:-1 tvg-id=\"id2\" group-title=\"B\",Canal Dos\n%s/dos.m3u8\n"+
				"#EXTINF:-1 tvg-id=\"id3\",Canal Repetido\n%s/uno.m3u8\n"+
				"#EXTINF:-1 tvg-id=\"id4\",Canal Cuatro\n%s/cuatro.m3u8\n",
				srv.URL, srv.URL, srv.URL, srv.URL)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	// Ruta y query sensibles para comprobar D6 en fuentes y procedencia.
	indexURL := srv.URL + "/indices/privado/token-secreto/index.m3u?api_key=abcdef"

	w := NewWebIndex(WebIndexOptions{
		ID: "iptvindex", Indexes: []string{indexURL}, UserAgent: UserAgent("test"),
		Fetcher: loopbackFetcher(2*time.Second, 1, nil), MaxBytes: 1 << 20,
		AllowedContentTypes: []string{"audio/x-mpegurl", ""},
	})
	dir := t.TempDir()
	var delivered []contract.Channel
	calls := 0
	st := testRunSettings()
	st.MaxChannels = 2
	st.MaxDocuments = 1
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{w}, Seeds: []string{"iptv", "live"},
		StateDir: dir, RunID: "run-index-sources", Now: fixedNow, UserAgent: UserAgent("test"),
		OnSource: func(_ DiscoveredSource, chans []contract.Channel) {
			calls++
			delivered = append(delivered, chans...)
		},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 1, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(delivered) != 2 || countEmitted(rep.Channels) != 2 {
		t.Fatalf("canales entregados=%d emitted=%d, quiero 2/2", len(delivered), countEmitted(rep.Channels))
	}
	if len(rep.Sources) != 1 {
		t.Fatalf("fuentes=%d, quiero 1: %#v", len(rep.Sources), rep.Sources)
	}
	if rep.Sources[0].URL != contract.Redact(indexURL) {
		t.Fatalf("fuente URL=%q, quiero %q", rep.Sources[0].URL, contract.Redact(indexURL))
	}
	if rep.Sources[0].Kind != "playlist_m3u" || rep.Sources[0].Channels != 2 {
		t.Fatalf("fuente=%#v, quiero playlist_m3u/2 canales", rep.Sources[0])
	}
	if rep.Totals.Sources != 1 || rep.Totals.Channels != 2 || countChannels(rep.Sources) != 2 {
		t.Fatalf("totals=%#v, quiero sources=1 channels=2", rep.Totals)
	}
	// Dos consultas sobre el mismo índice cacheado: la extracción se incorpora
	// una sola vez. El índice tiene 4 entradas con 3 huellas únicas (uno se
	// repite), 2 canales emitidos, 1 limitado y 1 duplicado descartado.
	if rep.Totals.ChannelsExtracted != 4 || rep.Totals.ChannelsExtractedUnique != 3 ||
		rep.Totals.ChannelsDuplicate != 1 || rep.Totals.ChannelsLimited != 1 ||
		rep.Totals.Channels != 2 || calls != 1 {
		t.Fatalf("totales=%#v llamadas OnSource=%d, quiero extraídos=4 únicos=3 duplicados=1 limitados=1 canales=2 y 1 llamada",
			rep.Totals, calls)
	}
	if rep.Metrics.QueriesEffective != 1 || rep.Metrics.QueriesCached != 1 {
		t.Fatalf("consultas efectivas/cacheadas=%d/%d, quiero 1/1",
			rep.Metrics.QueriesEffective, rep.Metrics.QueriesCached)
	}
	states := map[string]int{}
	for _, c := range rep.Channels {
		states[c.State]++
	}
	if len(rep.Channels) != 4 || states[ChannelStateEmitted] != 2 ||
		states[ChannelStateLimited] != 1 || states[ChannelStateDiscarded] != 1 {
		t.Fatalf("objetos=%d estados=%#v, quiero 4 con emitted=2 limited=1 discarded=1",
			len(rep.Channels), states)
	}
	// El grafo de procedencia contiene el nodo SubjectSource del índice y
	// conecta índice → canal con la arista m3u.entry, sin URL completa (D6).
	prov := string(mustReadFile(t, filepath.Join(dir, "run-index-sources", "provenance.jsonl")))
	sourceNodes, channelEdges := 0, 0
	var sourceNodeID string
	for _, line := range strings.Split(strings.TrimSpace(prov), "\n") {
		var entry struct {
			Type   string            `json:"type"`
			Record *ProvenanceRecord `json:"record"`
			Edge   *ReferenceEdge    `json:"edge"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(line, "token-secreto") || strings.Contains(line, "abcdef") {
			t.Fatalf("secreto del índice filtrado en procedencia: %s", line)
		}
		if entry.Record != nil && entry.Record.SubjectKind == SubjectSource {
			sourceNodes++
			sourceNodeID = entry.Record.ID
			if entry.Record.RawFP != contract.Fingerprint(indexURL) || entry.Record.Verdict != VerdictKept ||
				entry.Record.Evidence["origin"] != "index_m3u" ||
				entry.Record.Evidence["source_kind"] != "playlist_m3u" {
				t.Fatalf("nodo SubjectSource incompleto: %#v", entry.Record)
			}
			if strings.Contains(entry.Record.URLRaw, "token-secreto") || strings.Contains(entry.Record.URLRaw, "abcdef") {
				t.Fatalf("url_raw sin redactar: %q", entry.Record.URLRaw)
			}
		}
		if entry.Edge != nil && entry.Edge.ParentID == sourceNodeID && entry.Edge.ExtractionRule == "m3u.entry" {
			channelEdges++
		}
	}
	if sourceNodes != 1 || channelEdges < 2 {
		t.Fatalf("nodos source=%d aristas m3u.entry desde source=%d, quiero 1 y >=2", sourceNodes, channelEdges)
	}
	// El informe serializado coincide con los totales y las fuentes.
	data := mustReadFile(t, filepath.Join(dir, "run-index-sources", "report.json"))
	var doc struct {
		Sources []SourceReport `json:"sources"`
		Totals  TotalsReport   `json:"totals"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Sources) != doc.Totals.Sources || countChannels(doc.Sources) != doc.Totals.Channels ||
		doc.Totals.Sources != 1 || doc.Totals.Channels != 2 {
		t.Fatalf("report.json inconsistente: sources=%#v totals=%#v", doc.Sources, doc.Totals)
	}
	if strings.Contains(string(data), "token-secreto") || strings.Contains(string(data), "abcdef") {
		t.Fatal("secreto del índice filtrado en report.json")
	}
}

// Regresión del hallazgo Spec: --resume debe conservar fuentes y contadores de
// extracción de índices M3U para que report.json y CLI sigan siendo coherentes.
func TestIndexSourceTotalsSurviveResume(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		fmt.Fprintf(w, "#EXTM3U\n"+
			"#EXTINF:-1,A\n%s/uno.m3u8\n"+
			"#EXTINF:-1,B\n%s/dos.m3u8\n"+
			"#EXTINF:-1,C\n%s/tres.m3u8\n"+
			"#EXTINF:-1,D\n%s/cuatro.m3u8\n",
			srv.URL, srv.URL, srv.URL, srv.URL)
	}))
	defer srv.Close()

	dir := t.TempDir()
	st := testRunSettings()
	st.MaxChannels = 2
	st.MaxDocuments = 1
	w := NewWebIndex(WebIndexOptions{
		ID: "iptvindex", Indexes: []string{srv.URL + "/index.m3u"}, UserAgent: UserAgent("test"),
		Fetcher: loopbackFetcher(2*time.Second, 1, nil), MaxBytes: 1 << 20,
		AllowedContentTypes: []string{"audio/x-mpegurl", ""},
	})
	opts := RunOptions{
		Settings: st, Providers: []Provider{w}, Seeds: []string{"iptv"},
		StateDir: dir, RunID: "run-resume-index", Now: fixedNow, UserAgent: UserAgent("test"),
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 1, nil), CrawlerOptions{}),
	}
	first, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if first.Totals.Sources != 1 || first.Totals.Channels != 2 ||
		first.Totals.ChannelsExtracted != 4 || first.Totals.ChannelsExtractedUnique != 4 ||
		first.Totals.ChannelsLimited != 2 {
		t.Fatalf("primera corrida totals=%#v", first.Totals)
	}
	opts.Resume = true
	second, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Sources) != 1 || second.Sources[0].Channels != 2 {
		t.Fatalf("fuentes tras resume=%#v, quiero 1 fuente con 2 canales", second.Sources)
	}
	if second.Totals.Sources != 1 || second.Totals.Channels != 2 ||
		second.Totals.ChannelsExtracted != 4 || second.Totals.ChannelsExtractedUnique != 4 ||
		second.Totals.ChannelsLimited != 2 {
		t.Fatalf("totales tras resume=%#v, quiero sources=1 channels=2 extraídos=4 únicos=4 limitados=2", second.Totals)
	}
	if len(second.Channels) != 4 || countEmitted(second.Channels) != 2 {
		t.Fatalf("objetos de canal tras resume=%d emitted=%d, quiero 4/2",
			len(second.Channels), countEmitted(second.Channels))
	}
}

// El latido derivado de stall_timeout siempre es menor que el timeout efectivo,
// incluso para valores pequeños, y mantiene el valor predeterminado de 30s.
func TestHeartbeatForSmallStallTimeouts(t *testing.T) {
	cases := []struct {
		stall time.Duration
		want  time.Duration
	}{
		{0, 200 * time.Millisecond}, // default 30s → tope 200ms
		{30 * time.Second, 200 * time.Millisecond},
		{3 * time.Second, 200 * time.Millisecond},
		{200 * time.Millisecond, 50 * time.Millisecond},
		{40 * time.Millisecond, 10 * time.Millisecond},
		{20 * time.Millisecond, 5 * time.Millisecond},
		{time.Millisecond, time.Millisecond / 4},
	}
	for _, tc := range cases {
		got := heartbeatFor(tc.stall)
		if got != tc.want {
			t.Errorf("heartbeatFor(%s)=%s, quiero %s", tc.stall, got, tc.want)
		}
		effective := tc.stall
		if effective <= 0 {
			effective = 30 * time.Second
		}
		if got >= effective {
			t.Errorf("heartbeatFor(%s)=%s no es menor que el watchdog", tc.stall, got)
		}
	}
}

// NewCrawler impone latido < watchdog incluso con StallTimeout pequeño o un
// Heartbeat explícitamente demasiado grande.
func TestNewCrawlerClampsHeartbeatBelowStallTimeout(t *testing.T) {
	for _, stall := range []time.Duration{20 * time.Millisecond, 100 * time.Millisecond, time.Second, 30 * time.Second} {
		c := NewCrawler(CrawlerOptions{
			Fetcher:      loopbackFetcher(2*time.Second, 1, nil),
			StallTimeout: stall, Heartbeat: 10 * time.Second,
		})
		if c.opt.Heartbeat >= stall {
			t.Errorf("StallTimeout=%s: heartbeat=%s no es menor", stall, c.opt.Heartbeat)
		}
	}
}

// Con un stall_timeout pequeño pero válido (500ms, margen 4× sobre el latido de
// 125ms) y una operación legítimamente lenta (1,5s), el crawler no debe ser
// declarado job.stalled ni bajo contención del scheduler.
func TestSmallStallTimeoutDoesNotCauseFalseStall(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/index.html" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<a href="%s/slow.m3u">lista</a>`, srv.URL)
			return
		}
		// Operación legítima 3× el stall_timeout y 12× el heartbeat (125ms):
		// margen suficiente frente a la contención del scheduler en la suite completa.
		time.Sleep(1500 * time.Millisecond)
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts\n"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	st := testRunSettings()
	st.StallTimeout = 500 * time.Millisecond // heartbeat derivado = 125ms
	st.RequestTimeout = 2 * time.Second
	st.ProviderTimeout = 10 * time.Second
	st.RunTimeout = 20 * time.Second
	st.Concurrency = 2
	st.PerHost = 2
	st.AllowedContentTypes = []string{"text/html", "audio/x-mpegurl", ""}
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{NewWebIndex(WebIndexOptions{
			ID: "iptvindex", Indexes: []string{srv.URL + "/index.html"}, UserAgent: UserAgent("test"),
			Fetcher: loopbackFetcher(3*time.Second, 1, nil), MaxBytes: 1 << 20,
			AllowedContentTypes: []string{"text/html", "audio/x-mpegurl", ""},
		})},
		Seeds: []string{"iptv"}, StateDir: dir, RunID: "run-small-stall",
		Now: fixedNow, UserAgent: UserAgent("test"),
		Crawler: testCrawler(loopbackFetcher(3*time.Second, 1, nil), CrawlerOptions{
			AllowedContentTypes: st.AllowedContentTypes, Heartbeat: heartbeatFor(st.StallTimeout),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Documents) != 1 {
		t.Fatalf("documentos=%d, quiero 1 (sin job.stalled): %#v providers=%#v",
			len(rep.Documents), rep.Documents, rep.Providers)
	}
}
