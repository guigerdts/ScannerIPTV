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

	"scanneriptv/internal/contract"
)

// T6.2: endpoint/validation/export se conectan al canal existente y el
// recorrido completo de procedencia queda verificable sin secretos.
func TestProvenanceTailCompletesGraph(t *testing.T) {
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
		Settings: testRunSettings(), Seeds: []string{"iptv"}, StateDir: dir, RunID: "run-tail", Now: fixedNow,
		Providers: []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
			{URL: srv.URL + "/list.m3u", Provider: "github", QueryID: "q1:tail"},
		}}},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	})
	if err != nil || len(rep.Channels) == 0 {
		t.Fatalf("Run: %v canales=%d", err, len(rep.Channels))
	}
	raw := "http://127.0.0.1:1/a.ts?token=SECRETO"
	fp := contract.Fingerprint(raw)
	byFP := map[string]string{fp: rep.Channels[0].ChannelID}
	err = RecordTailOutcomes(filepath.Join(dir, "run-tail"), "run-tail", TailOutcomes{
		Verdicts: []contract.Verdict{{Channel: contract.Channel{Seq: 1, URL: raw},
			State: contract.StateFunctional, Level: contract.LevelAdvance}},
		ChannelID: byFP, Exported: map[string]bool{fp: true},
	}, func() time.Time { return fixedNow() })
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "run-tail", "provenance.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "SECRETO") {
		t.Fatalf("cola del grafo filtró secreto: %s", data[:400])
	}
	ids := map[string]string{}
	kinds := map[string]bool{}
	roots := 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var env struct {
			Record *ProvenanceRecord `json:"record"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil || env.Record == nil {
			continue
		}
		rec := env.Record
		ids[rec.ID] = string(rec.SubjectKind)
		kinds[string(rec.SubjectKind)] = true
		if rec.ParentID == nil || *rec.ParentID == "" {
			if rec.SubjectKind != SubjectProvider {
				t.Fatalf("padre nulo injustificado: %s (%s)", rec.ID, rec.SubjectKind)
			}
			roots++
		} else if _, ok := ids[*rec.ParentID]; !ok {
			// El padre puede aparecer más adelante; se valida en el segundo recorrido.
		}
	}
	for _, kind := range []string{string(SubjectEndpoint), string(SubjectValidation), string(SubjectExport)} {
		if !kinds[kind] {
			t.Fatalf("falta nodo %s: %#v", kind, kinds)
		}
	}
	if roots != 1 {
		t.Fatalf("raíces = %d, quiero 1", roots)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var env struct {
			Record *ProvenanceRecord `json:"record"`
		}
		if json.Unmarshal([]byte(line), &env) == nil && env.Record != nil &&
			env.Record.ParentID != nil && *env.Record.ParentID != "" {
			if _, ok := ids[*env.Record.ParentID]; !ok {
				t.Fatalf("nodo huérfano: %s -> %s", env.Record.ID, *env.Record.ParentID)
			}
		}
	}
}
