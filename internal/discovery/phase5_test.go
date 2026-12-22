package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// T5.1 / P-DEF25: ningún canal extraído desaparece por el tope de entrega;
// los acotados y repetidos conservan estado y motivo.
func TestChannelObjectsNeverDisappear(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/a.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts?token=SECRETO\n" +
			"#EXTINF:-1,A-repetido\nhttp://127.0.0.1:1/a.ts?token=SECRETO\n" +
			"#EXTINF:-1,B\nhttp://127.0.0.1:1/b.ts\n#EXTINF:-1,C\nhttp://127.0.0.1:1/c.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st := testRunSettings()
	st.MaxChannels = 1
	st.AllowedContentTypes = []string{"", "application/vnd.apple.mpegurl", "audio/x-mpegurl"}
	rep, err := Run(context.Background(), RunOptions{
		Settings: st, Seeds: []string{"iptv"}, StateDir: t.TempDir(), RunID: "run-ch-coverage", Now: fixedNow,
		Providers: []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
			{URL: srv.URL + "/a.m3u", Provider: "github", QueryID: "q1:coverage"},
		}}},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// 4 entradas extraídas: 1 emitido, 1 repetido descartado, 2 acotados.
	if len(rep.Channels) != 4 {
		t.Fatalf("objetos de canal = %d, quiero 4", len(rep.Channels))
	}
	counts := map[string]int{}
	for _, c := range rep.Channels {
		counts[c.State]++
		if c.State != ChannelStateEmitted && c.Reason == "" {
			t.Fatalf("canal no entregado sin motivo: %#v", c)
		}
		if strings.Contains(c.RawURL, "SECRETO") {
			t.Fatalf("URL sin redactar: %q", c.RawURL)
		}
	}
	if counts[ChannelStateEmitted] != 1 || counts[ChannelStateLimited] != 2 || counts[ChannelStateDiscarded] != 1 {
		t.Fatalf("estados = %#v", counts)
	}
	if rep.Reasons["channel_limit"] != 2 || rep.Reasons["channel_duplicate"] != 1 {
		t.Fatalf("motivos = %#v", rep.Reasons)
	}
}

// T5.2 / P-PROV-01: el grafo usa AddEdge en producción y los nodos son
// alcanzables; solo la raíz puede tener parent_id nulo. D6 se conserva.
func TestProvenanceGraphUsesEdgesInProduction(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts?token=SECRETO\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	rep, err := Run(context.Background(), RunOptions{
		Settings: testRunSettings(), Seeds: []string{"iptv"}, StateDir: dir, RunID: "run-prov-graph", Now: fixedNow,
		Providers: []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
			{URL: srv.URL + "/list.m3u", Provider: "github", QueryID: "q1:prov"},
		}}},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Channels) == 0 {
		t.Fatal("sin canales para verificar linaje")
	}
	data, err := os.ReadFile(filepath.Join(dir, "run-prov-graph", "provenance.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "SECRETO") || strings.Contains(text, "token=SECRETO") {
		t.Fatalf("procedencia filtra secretos: %s", text[:400])
	}
	ids := map[string]SubjectKind{}
	roots := 0
	edges := 0
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		var env struct {
			Type   string            `json:"type"`
			Record *ProvenanceRecord `json:"record"`
			Edge   *ReferenceEdge    `json:"edge"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			t.Fatalf("línea de procedencia: %v", err)
		}
		if env.Record != nil {
			ids[env.Record.ID] = env.Record.SubjectKind
			if env.Record.ParentID == nil || *env.Record.ParentID == "" {
				if env.Record.SubjectKind != SubjectProvider {
					t.Fatalf("padre nulo injustificado en %s (%s)", env.Record.ID, env.Record.SubjectKind)
				}
				roots++
			}
		}
		if env.Edge != nil {
			edges++
			if _, ok := ids[env.Edge.ParentID]; !ok {
				// El padre puede aparecer después en el archivo; se valida en el
				// segundo recorrido más abajo.
				continue
			}
		}
	}
	if edges == 0 {
		t.Fatal("AddEdge no se usó en producción: cero aristas")
	}
	if roots == 0 {
		t.Fatal("sin nodo raíz provider")
	}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		var env struct {
			Edge *ReferenceEdge `json:"edge"`
		}
		if json.Unmarshal([]byte(line), &env) == nil && env.Edge != nil {
			if _, ok := ids[env.Edge.ParentID]; !ok {
				t.Fatalf("arista huérfana: %#v", env.Edge)
			}
		}
	}
	for _, kind := range []SubjectKind{SubjectProvider, SubjectQuery, SubjectCandidate,
		SubjectDocument, SubjectExtraction, SubjectChannel} {
		found := false
		for _, got := range ids {
			if got == kind {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("falta nodo %s en el grafo", kind)
		}
	}
}

// DEF-26: leer un grafo existente conserva todos sus registros y aristas.
func TestProvenanceReplayPreservesHistoricNodes(t *testing.T) {
	dir := t.TempDir()
	runID := "run-historic"
	store, err := OpenProvenance(ProvenanceOptions{Dir: dir, RunID: runID, Now: func() time.Time { return fixedNow() }})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := NewRecord(RecordInput{ID: "hist-1", SubjectKind: SubjectCandidate,
		SubjectID: "abc", RunID: runID, Now: fixedNow(), Verdict: VerdictFollowed})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Record(rec); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := OpenProvenance(ProvenanceOptions{Dir: dir, RunID: runID, Now: func() time.Time { return fixedNow() }})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if len(again.Records()) == 0 {
		t.Fatal("los nodos históricos se perdieron al reabrir")
	}
}
