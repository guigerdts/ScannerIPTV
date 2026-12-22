package discovery

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// T7.1 / P-DEF28: la reanudación conserva el informe anterior, los contadores
// y las identidades de canal sin colisiones.
func TestResumePreservesReportsCountersAndIdentities(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	st := testRunSettings()
	opts := RunOptions{Settings: st, Seeds: []string{"iptv"}, StateDir: dir, RunID: "run-tx-resume", Now: fixedNow,
		Providers: []Provider{&stubRepoProvider{id: "github", status: StatusEnabled, cands: []Candidate{
			{URL: srv.URL + "/list.m3u", Provider: "github", QueryID: "q1:tx"},
		}}},
		Crawler: testCrawler(loopbackFetcher(2*time.Second, 2, nil), CrawlerOptions{}),
	}
	first, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Channels) == 0 {
		t.Fatal("sin canales")
	}
	runDir := filepath.Join(dir, "run-tx-resume")
	counters := mustReadFile(t, filepath.Join(runDir, "run-counters.json"))
	if !strings.Contains(string(counters), `"seen_docs": 1`) {
		t.Fatalf("contadores no persistidos: %s", counters)
	}
	opts.Resume = true
	second, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(runDir, "report-prev-1.json")); err != nil {
		t.Fatalf("informe anterior sobrescrito: %v", err)
	}
	if len(second.Channels) != len(first.Channels) {
		t.Fatalf("canales tras reanudar = %d, quiero %d", len(second.Channels), len(first.Channels))
	}
	seen := map[string]bool{}
	for _, c := range second.Channels {
		if seen[c.ChannelID] {
			t.Fatalf("identificador colisionado: %s", c.ChannelID)
		}
		seen[c.ChannelID] = true
	}
	events := string(mustReadFile(t, filepath.Join(runDir, "discovery-events.jsonl")))
	if !strings.Contains(events, `"type":"run_started"`) || !strings.Contains(events, `"type":"run_finished"`) {
		t.Fatalf("journal de reanudación incompleto: %s", events[:300])
	}
}

// T7.2 / P-N01: el paralelismo es observable y per_host se respeta.
func TestEffectiveConcurrencyRespectsPerHost(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	run := func(concurrency, perHost int) RunReport {
		p := &pagedProvider{id: "conc", pages: map[int]ResultPage{}}
		cands := make([]Candidate, 0, 6)
		for i := 0; i < 6; i++ {
			cands = append(cands, Candidate{URL: fmt.Sprintf("%s/list%d.m3u", srv.URL, i), Title: fmt.Sprintf("c%d", i)})
		}
		p.pages[1] = ResultPage{Candidates: cands, StopReason: "exhausted"}
		st := testRunSettings()
		st.Concurrency = concurrency
		st.PerHost = perHost
		st.MaxCandidates = 20
		st.MaxDocuments = 6
		st.AllowedContentTypes = []string{"", "application/vnd.apple.mpegurl", "audio/x-mpegurl"}
		rep, err := Run(context.Background(), RunOptions{
			Settings: st, Providers: []Provider{p}, Seeds: []string{"iptv"},
			StateDir: t.TempDir(), RunID: fmt.Sprintf("run-conc-%d-%d", concurrency, perHost), Now: fixedNow,
			Crawler: testCrawler(loopbackFetcher(0, 2, nil), CrawlerOptions{}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	parallel := run(4, 4)
	serial := run(4, 1)
	maxOf := func(rep RunReport) int {
		for _, b := range rep.BudgetPhases {
			if b.Phase == "concurrency" {
				return b.Used
			}
		}
		return -1
	}
	gotParallel, gotSerial := maxOf(parallel), maxOf(serial)
	if gotParallel < 2 {
		t.Fatalf("paralelismo no observable: %d", gotParallel)
	}
	if gotSerial != 1 {
		t.Fatalf("per_host=1 no respetado: %d", gotSerial)
	}
}
