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

// Defecto B: un índice M3U conserva objetos Channel completos (nombre,
// atributos, directivas y procedencia), no los degrada a candidatos genéricos
// ni los descarta al reconocer HLS master/media.
func TestIndexPreservesFullChannelObjects(t *testing.T) {
	const (
		master = "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=100000\nmedia.m3u8\n"
		media  = "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\nseg.ts\n#EXT-X-ENDLIST\n"
	)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		switch r.URL.Path {
		case "/index.m3u":
			fmt.Fprintf(w, "#EXTM3U\n"+
				"#EXTINF:-1 tvg-id=\"id1\" tvg-name=\"Nombre Uno\" tvg-logo=\"https://img.test/1.png\" group-title=\"Grupo A\",Canal Uno\n%s/master.m3u8\n"+
				"#EXTINF:-1 tvg-id=\"id2\" tvg-name=\"Nombre Dos\" tvg-logo=\"https://img.test/2.png\" group-title=\"Grupo B\",Canal Dos\n%s/media.m3u8\n"+
				"#EXTINF:-1 tvg-id=\"id3\" group-title=\"Grupo A\",Canal Repetido\n%s/master.m3u8\n"+
				"#EXTINF:-1 tvg-id=\"id4\",Canal Inaccesible\nhttp://127.0.0.1:1/unreachable.m3u8\n",
				srv.URL, srv.URL, srv.URL)
		case "/master.m3u8":
			_, _ = w.Write([]byte(master))
		case "/media.m3u8":
			_, _ = w.Write([]byte(media))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	w := NewWebIndex(WebIndexOptions{
		ID: "iptvindex", Indexes: []string{srv.URL + "/index.m3u"}, UserAgent: UserAgent("test"),
		Fetcher: loopbackFetcher(2*time.Second, 1, nil), MaxBytes: 1 << 20,
		AllowedContentTypes: []string{"audio/x-mpegurl", ""},
	})
	q := Query{Text: "iptv", ID: "q1:index", MaxResults: 20}
	page, err := w.Search(context.Background(), q, Page{Number: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Channels) != 4 {
		t.Fatalf("canales del índice = %d, quiero 4", len(page.Channels))
	}
	for _, c := range page.Channels {
		if c.URL == "" || c.Name == "" {
			t.Fatalf("canal degradado: %#v", c)
		}
	}
	c1 := page.Channels[0]
	if v, _ := c1.Attr("tvg-id"); v != "id1" {
		t.Fatalf("tvg-id perdido: %q", v)
	}
	if v, _ := c1.Attr("tvg-name"); v != "Nombre Uno" {
		t.Fatalf("tvg-name perdido: %q", v)
	}
	if v, _ := c1.Attr("tvg-logo"); v != "https://img.test/1.png" {
		t.Fatalf("tvg-logo perdido: %q", v)
	}
	if v, _ := c1.Attr("group-title"); v != "Grupo A" {
		t.Fatalf("group-title perdido: %q", v)
	}
	if c1.RawEXTINF == "" || c1.Source.Digest == "" {
		t.Fatalf("EXTINF o procedencia perdidos: %#v", c1)
	}
	// Los endpoints HLS no se degradan a candidatos para ser crawleados como documentos.
	if len(page.Candidates) != 0 {
		t.Fatalf("canales convertidos a candidatos genéricos: %d", len(page.Candidates))
	}

	// Ejecución completa: OnSource recibe los canales con metadatos, el reporte
	// conserva estado/motivo y la procedencia conecta índice→canal.
	dir := t.TempDir()
	var delivered []contract.Channel
	st := testRunSettings()
	st.MaxChannels = 2
	st.MaxDocuments = 1
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Providers: []Provider{w}, Seeds: []string{"iptv"},
		StateDir: dir, RunID: "run-index-channels", Now: fixedNow, UserAgent: UserAgent("test"),
		OnSource: func(_ DiscoveredSource, chans []contract.Channel) {
			delivered = append(delivered, chans...)
		},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 1, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(delivered) != 2 {
		t.Fatalf("canales entregados a validación = %d, quiero 2: %#v", len(delivered), delivered)
	}
	if delivered[0].Name != "Canal Uno" {
		t.Fatalf("nombre perdido en validación: %#v", delivered[0])
	}
	if v, _ := delivered[0].Attr("tvg-id"); v != "id1" {
		t.Fatalf("metadato perdido en validación: %q", v)
	}
	if len(rep.Channels) != 4 {
		t.Fatalf("objetos de canal = %d, quiero 4", len(rep.Channels))
	}
	states := map[string]int{}
	for _, c := range rep.Channels {
		states[c.State]++
		if c.Name == "" || c.Fingerprint == "" || c.ExtractionID == "" {
			t.Fatalf("objeto incompleto: %#v", c)
		}
	}
	if states[ChannelStateEmitted] != 2 || states[ChannelStateLimited] != 1 || states[ChannelStateDiscarded] != 1 {
		t.Fatalf("estados = %#v", states)
	}
	prov := string(mustReadFile(t, filepath.Join(dir, "run-index-channels", "provenance.jsonl")))
	if !strings.Contains(prov, `"origin":"index_m3u"`) || !strings.Contains(prov, `"extraction_rule":"m3u.entry"`) {
		t.Fatalf("procedencia índice→canal ausente: %s", prov[:400])
	}
	var hasSecret bool
	for _, line := range strings.Split(strings.TrimSpace(prov), "\n") {
		var env map[string]any
		_ = json.Unmarshal([]byte(line), &env)
		if strings.Contains(line, "token=abc") {
			hasSecret = true
		}
	}
	if hasSecret {
		t.Fatal("secreto en procedencia")
	}
}
