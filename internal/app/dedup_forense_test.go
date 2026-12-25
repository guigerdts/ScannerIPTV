package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/source"
)

type journalValidationLine struct {
	Type        string `json:"type"`
	ChannelSeq  int    `json:"channel_seq"`
	State       string `json:"state"`
	Fingerprint string `json:"fingerprint"`
	Warnings    []struct {
		Code string `json:"code"`
	} `json:"warnings"`
}

// latestJournalEvents devuelve las líneas de validación del journal más reciente.
func latestJournalEvents(t *testing.T, journalDir string) []journalValidationLine {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(journalDir, "run-*", "events.jsonl"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("sin journal de eventos en %s: %v", journalDir, err)
	}
	var newest string
	for _, m := range matches {
		if m > newest {
			newest = m
		}
	}
	data, err := os.ReadFile(newest)
	if err != nil {
		t.Fatalf("leer journal %s: %v", newest, err)
	}
	var out []journalValidationLine
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var ev journalValidationLine
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("línea de journal ilegible: %v\n%s", err, line)
		}
		if ev.Type == "validation" {
			out = append(out, ev)
		}
	}
	return out
}

func writeList(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lista.m3u")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// F-04: dos entradas exactamente iguales se validan una sola vez; la segunda
// reutiliza el veredicto, conserva su registro con meta.duplicate_url y no
// repite peticiones ni probes.
func TestF04ExactDuplicateValidatedOnce(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()

	entry := fmt.Sprintf("#EXTINF:-1 tvg-id=\"dup\" tvg-name=\"Canal\" group-title=\"G\" tvg-logo=\"https://img.test/logo.png\",Canal\n%s/live.ts\n", srv.URL)
	list := writeList(t, "#EXTM3U\n"+entry+entry)
	cfg := testConfig(t)
	rep := Report{}
	code, rep := Run(context.Background(), Options{
		Config: cfg, Inputs: []source.Input{{Ref: list}},
		Output: filepath.Join(t.TempDir(), "out.m3u"), Version: "test", Stderr: io.Discard,
	})
	if code == 3 || rep.Cancelled {
		t.Fatalf("corrida cancelada inesperadamente: code=%d", code)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("peticiones al servidor = %d, quiero 1 (el duplicado no se valida de nuevo)", got)
	}
	if rep.Entries != 2 || rep.UniqueEntries != 1 || rep.Duplicates != 1 || rep.Validated != 1 {
		t.Fatalf("contadores observadas/únicas/duplicadas/validadas = %d/%d/%d/%d, quiero 2/1/1/1",
			rep.Entries, rep.UniqueEntries, rep.Duplicates, rep.Validated)
	}
	if len(rep.Verdicts) != 1 {
		t.Fatalf("veredictos únicos = %d, quiero 1", len(rep.Verdicts))
	}
	if rep.Exportable != 0 {
		t.Fatalf("exportables = %d, quiero 0", rep.Exportable)
	}
	statesTotal := 0
	for st, n := range rep.States {
		if st == contract.State(0) {
			t.Fatalf("estado inválido en el reporte: %#v", rep.States)
		}
		statesTotal += n
	}
	if statesTotal != 1 {
		t.Fatalf("estados suman %d, quiero 1 (solo la entrada única validada)", statesTotal)
	}
	events := latestJournalEvents(t, cfg.Journal.Dir)
	if len(events) != 2 {
		t.Fatalf("eventos de validación=%d, quiero 2 (una por aparición registrada)", len(events))
	}
	dupWarnings := 0
	for _, ev := range events {
		for _, w := range ev.Warnings {
			if w.Code == string(contract.MetaDuplicateURL) {
				dupWarnings++
			}
		}
		if ev.State == "" {
			t.Fatalf("evento sin estado: %#v", ev)
		}
	}
	if dupWarnings != 1 {
		t.Fatalf("meta.duplicate_url registrado %d veces, quiero 1", dupWarnings)
	}
	if events[0].Fingerprint != events[1].Fingerprint {
		t.Fatalf("las apariciones del duplicado deben conservar la misma huella: %q vs %q", events[0].Fingerprint, events[1].Fingerprint)
	}
}

// F-04: solo se deduplica cuando URL efectiva, cabeceras y tvg-id coinciden.
// Diferencias en cabeceras, tvg-id o URL impiden deduplicar.
func TestF04DifferencesPreventDeduplication(t *testing.T) {
	cases := []struct {
		name string
		list func(base string) string
	}{
		{
			name: "headers",
			list: func(base string) string {
				url := base + "/live.ts"
				return "#EXTM3U\n" +
					"#EXTVLCOPT:http-user-agent=Agente-A\n#EXTINF:-1 tvg-id=\"same\" tvg-name=\"Canal\" group-title=\"G\" tvg-logo=\"https://img.test/l.png\",Canal\n" + url + "\n" +
					"#EXTVLCOPT:http-user-agent=Agente-B\n#EXTINF:-1 tvg-id=\"same\" tvg-name=\"Canal\" group-title=\"G\" tvg-logo=\"https://img.test/l.png\",Canal\n" + url + "\n"
			},
		},
		{
			name: "tvg-id",
			list: func(base string) string {
				url := base + "/live.ts"
				return "#EXTM3U\n" +
					"#EXTINF:-1 tvg-id=\"uno\" tvg-name=\"Canal\" group-title=\"G\" tvg-logo=\"https://img.test/l.png\",Canal\n" + url + "\n" +
					"#EXTINF:-1 tvg-id=\"dos\" tvg-name=\"Canal\" group-title=\"G\" tvg-logo=\"https://img.test/l.png\",Canal\n" + url + "\n"
			},
		},
		{
			name: "url",
			list: func(base string) string {
				return "#EXTM3U\n" +
					"#EXTINF:-1 tvg-id=\"same\" tvg-name=\"Canal\" group-title=\"G\" tvg-logo=\"https://img.test/l.png\",Canal\n" + base + "/a.ts\n" +
					"#EXTINF:-1 tvg-id=\"same\" tvg-name=\"Canal\" group-title=\"G\" tvg-logo=\"https://img.test/l.png\",Canal\n" + base + "/b.ts\n"
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			var mu sync.Mutex
			var agents []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				mu.Lock()
				agents = append(agents, r.UserAgent())
				mu.Unlock()
				http.NotFound(w, r)
			}))
			defer srv.Close()
			list := writeList(t, tc.list(srv.URL))
			cfg := testConfig(t)
			_, rep := Run(context.Background(), Options{
				Config: cfg, Inputs: []source.Input{{Ref: list}},
				Output: filepath.Join(t.TempDir(), "out.m3u"), Version: "test", Stderr: io.Discard,
			})
			if got := hits.Load(); got != 2 {
				t.Fatalf("peticiones = %d, quiero 2 (no deben deduplicarse)", got)
			}
			if rep.Entries != 2 || rep.UniqueEntries != 2 || rep.Duplicates != 0 || rep.Validated != 2 || len(rep.Verdicts) != 2 {
				t.Fatalf("contadores=%d/%d/%d/%d verdictos=%d, quiero 2/2/0/2/2",
					rep.Entries, rep.UniqueEntries, rep.Duplicates, rep.Validated, len(rep.Verdicts))
			}
			if tc.name == "headers" {
				mu.Lock()
				defer mu.Unlock()
				gotA, gotB := false, false
				for _, a := range agents {
					if a == "Agente-A" {
						gotA = true
					}
					if a == "Agente-B" {
						gotB = true
					}
				}
				if !gotA || !gotB {
					t.Fatalf("cabeceras por entrada no respetadas: %v", agents)
				}
			}
		})
	}
}
