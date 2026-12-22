package discovery

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"

	"scanneriptv/internal/contract"
	"strings"
	"testing"
	"time"
)

// T4.1 / P-DEF15: H3 (referencias) se conserva aunque no haya H4 (canales).
func TestExtractionKeepsReferencesWithoutChannels(t *testing.T) {
	body := []byte(`<html><body><a href="/otro.html">uno</a><a href="/mas.html">dos</a></body></html>`)
	res := Extract(ExtractionInput{
		Body: body, ContentType: "text/html", BaseURL: "https://example.test/index.html",
		MaxReferences: 10,
	})
	if !res.HasReferences || res.HasChannels {
		t.Fatalf("H3/H4 = %v/%v, quiero true/false: %#v", res.HasReferences, res.HasChannels, res)
	}
	if res.ExtractionReason != "references_without_channels" {
		t.Fatalf("motivo = %q", res.ExtractionReason)
	}
	if len(res.References) == 0 || len(res.Channels) != 0 {
		t.Fatalf("referencias=%d canales=%d", len(res.References), len(res.Channels))
	}
	// La precedencia de estados y classify no cambia: sigue siendo un estado válido.
	if !res.State.Valid() || !res.State.Terminal() {
		t.Fatalf("estado inválido: %s", res.State)
	}
}

// T4.2 / P-DEF17: diagnóstico con fase, código, posición y muestra redactada.
func TestExtractionDiagnosticHasPhasePositionAndRedactedSample(t *testing.T) {
	body := []byte("#EXTINF:-1,A\nhttp://u:secret@example.test/x.m3u8?token=abc\n")
	res := Extract(ExtractionInput{Body: body, ContentType: "audio/x-mpegurl", BaseURL: "https://example.test/l.m3u8"})
	if res.Diagnostic.Code == "" || res.Diagnostic.Phase == "" {
		t.Fatalf("diagnóstico incompleto: %#v", res.Diagnostic)
	}
	if res.Diagnostic.Position < 0 || res.Diagnostic.Position > len(body) {
		t.Fatalf("posición fuera de rango: %d", res.Diagnostic.Position)
	}
	if strings.Contains(res.Diagnostic.Sample, "secret") || strings.Contains(res.Diagnostic.Sample, "token=abc") {
		t.Fatalf("muestra sin redactar: %q", res.Diagnostic.Sample)
	}
}

// T4.3 / P-DEF16/P-REAS-01: el corte de 500 referencias es visible en reporte.
func TestReferenceLimitIsVisibleInReport(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/index.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		var b strings.Builder
		b.WriteString("<html><body>")
		for i := 0; i < 600; i++ {
			fmt.Fprintf(&b, `<a href="/r%d.html">r</a>`, i)
		}
		b.WriteString("</body></html>")
		_, _ = w.Write([]byte(b.String()))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings() // MaxReferences = DefaultMaxReferences (500)
	st.MaxDepth = 0         // el documento tiene 500 referencias; no se rastrean
	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Seeds: []string{"iptv"}, StateDir: dir, RunID: "run-ref-limit", Now: fixedNow,
		Providers: []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
			{URL: srv.URL + "/index.html", Provider: "github", QueryID: "q1:reflimit"},
		}}},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Documents) != 1 || rep.Documents[0].References != DefaultMaxReferences {
		t.Fatalf("documento = %#v", rep.Documents)
	}
	dropped := rep.Documents[0].ReferencesDropped
	if dropped != 100 {
		t.Fatalf("referencias omitidas = %d, quiero 100 de 600 con límite 500", dropped)
	}
	if dropped == 0 || rep.Reasons[ReasonReferenceLimit] != dropped {
		t.Fatalf("reference_limit=%d dropped=%d", rep.Reasons[ReasonReferenceLimit], dropped)
	}
	data := string(mustReadFile(t, filepath.Join(dir, "run-ref-limit", "discovery-events.jsonl")))
	if !strings.Contains(data, `"type":"reference_limit"`) {
		t.Fatalf("sin evento de límite en el journal: %s", data[:300])
	}
}

// T4.2 / P-EXT-01: la detección es por contenido/estructura/headers, no por
// extensión. El mismo cuerpo con distinta extensión declarada da el mismo tipo.
func TestFormatDetectionUsesContentNotExtension(t *testing.T) {
	cases := []struct {
		name string
		body string
		want contract.Kind
	}{
		{"m3u", "#EXTM3U\n#EXTINF:-1,A\nhttp://example.test/a.ts\n", contract.KindPlaylistM3U},
		{"hls_master", "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=100\nmedia.m3u8\n", contract.KindHLSMaster},
		{"hls_media", "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\nseg.ts\n#EXT-X-ENDLIST\n", contract.KindHLSMedia},
		{"dash", `<?xml version="1.0"?><MPD xmlns="urn:mpeg:dash:schema:mpd:2011" profiles="urn:mpeg:dash:profile:isoff-live:2011"><Period></Period></MPD>`, contract.KindDASHManifest},
		{"xmltv", `<?xml version="1.0"?><tv><channel id="c1"></channel></tv>`, contract.KindXMLTV},
		{"json_catalog", `{"stream_id":"1","name":"canal"}`, contract.KindXtreamCatalog},
	}
	for _, tc := range cases {
		for _, suffix := range []string{"x.bin", "x.m3u8", "sin_extension"} {
			got := Extract(ExtractionInput{
				Body: []byte(tc.body), ContentType: "application/octet-stream",
				BaseURL: "https://example.test/" + suffix,
			})
			if got.Kind != tc.want {
				t.Errorf("%s con %s: kind=%s, quiero %s (doc=%s)", tc.name, suffix, got.Kind, tc.want, got.Document)
			}
		}
	}
	// MPEG-TS se decide por bytes de sincronización, no por extensión.
	ts := make([]byte, 4*188)
	for i := range ts {
		ts[i] = 0x47
	}
	if got := Extract(ExtractionInput{Body: ts, BaseURL: "https://example.test/x.txt"}); got.Kind != contract.KindMPEGTS {
		t.Fatalf("TS detectado como %s", got.Kind)
	}
}

// DEF-17: W3U sigue siendo formato no soportado con motivo explícito, sin
// afirmar soporte y sin diagnosticarlo como canal muerto.
func TestW3UStaysExplicitlyUnsupported(t *testing.T) {
	res := Extract(ExtractionInput{Body: []byte(`{"w3u":[{"name":"x"}]}`), BaseURL: "https://example.test/x"})
	if res.State != ExtractUnsupportedFormat || res.Document != "w3u" || res.Code != "unsupported_format" {
		t.Fatalf("W3U mal clasificado: %#v", res)
	}
}
