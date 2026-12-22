package journal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/contract"
)

type advanceClock struct {
	t    time.Time
	step time.Duration
}

func (c *advanceClock) Now() time.Time {
	c.t = c.t.Add(c.step)
	return c.t
}

// D1/D6/DEF-21/DEF-22: representación canónica y secuencia única del journal.
func TestJournalCanonicalEventRepresentation(t *testing.T) {
	base := t.TempDir()
	start := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	clk := &advanceClock{t: start, step: 2 * time.Second}
	j, err := New(base, RunInfo{Version: "v0.4.0", Command: []string{"iptvscan", "scan"}}, false, clk)
	if err != nil {
		t.Fatal(err)
	}
	v := contract.Verdict{
		Channel: contract.Channel{Seq: 7, Name: "A", RawURL: "http://example.test/a.ts"},
		State:   contract.StateFunctional, Level: contract.LevelAdvance, Attempts: 2,
		Evidence: []contract.Evidence{{
			Level: contract.LevelAdvance, OK: true, Code: "advance.ok",
			Detail: "http://user:secret@example.test/x?token=abc dur=40ms", Dur: 40 * time.Millisecond,
		}},
	}
	// Dos canales con el mismo Channel.Seq deben producir seq de journal distintos.
	for i := 0; i < 2; i++ {
		if err := j.Verdict(v); err != nil {
			t.Fatal(err)
		}
	}
	if err := j.Close(2); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(mustRead(t, filepath.Join(j.Dir(), "events.jsonl")))), "\n")
	if len(lines) != 2 {
		t.Fatalf("eventos = %d, quiero 2", len(lines))
	}
	var seqs []uint64
	for _, line := range lines {
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		seqs = append(seqs, uint64(ev["seq"].(float64)))
		if ev["channel_seq"] != float64(7) {
			t.Fatalf("channel_seq = %v", ev["channel_seq"])
		}
		if ev["ts_observed"] == ev["ts_written"] {
			t.Fatalf("ts observado y escrito iguales: %v", ev["ts_observed"])
		}
		if ev["level"] != "advance" || ev["level_num"] != float64(5) {
			t.Fatalf("nivel no canónico: %v / %v", ev["level"], ev["level_num"])
		}
		evd := ev["evidence"].([]any)[0].(map[string]any)
		if evd["level_num"] != float64(5) || evd["dur_ms"] != float64(40) {
			t.Fatalf("evidencia no canónica: %#v", evd)
		}
		if evd["code"] != "advance.ok" {
			t.Fatalf("código generalizado: %v", evd["code"])
		}
		detail := evd["detail"].(string)
		if strings.Contains(detail, "secret") || strings.Contains(detail, "token=abc") || strings.Contains(detail, "user:") {
			t.Fatalf("detalle sin redactar: %q", detail)
		}
	}
	if seqs[0] == seqs[1] || seqs[1] != seqs[0]+1 {
		t.Fatalf("secuencias no únicas/monótonas: %v", seqs)
	}
	runData := mustRead(t, filepath.Join(j.Dir(), "run.json"))
	var run map[string]any
	if err := json.Unmarshal(runData, &run); err != nil {
		t.Fatal(err)
	}
	env, ok := run["environment"].(map[string]any)
	if !ok || env["os"] == nil || env["arch"] == nil || env["go_version"] == nil {
		t.Fatalf("environment ausente: %#v", run["environment"])
	}
	if run["finished"] == nil || run["duration_ms"] == nil {
		t.Fatalf("run.json sin duración: %#v", run)
	}
	var summary map[string]any
	if err := json.Unmarshal(mustRead(t, filepath.Join(j.Dir(), "summary.json")), &summary); err != nil {
		t.Fatal(err)
	}
	if summary["duration_ms"] != run["duration_ms"] {
		t.Fatalf("duraciones incompatibles: summary=%v run=%v", summary["duration_ms"], run["duration_ms"])
	}
}

// D5: cinco net.fail conservan su detalle redactado y su código exacto.
func TestJournalPreservesFiveNetFailDetails(t *testing.T) {
	base := t.TempDir()
	j, err := New(base, RunInfo{Version: "test"}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		v := contract.Verdict{
			Channel: contract.Channel{Seq: i + 1, Name: "n", RawURL: "http://example.test/n.ts"},
			State:   contract.StateNetworkError, Level: contract.LevelTransport,
			Evidence: []contract.Evidence{{
				Level: contract.LevelTransport, OK: false, Code: "net.fail",
				Detail: "http://u:pw@host.test/x?token=T" + string(rune('A'+i)) + " intento=" + string(rune('1'+i)),
			}},
		}
		if err := j.Verdict(v); err != nil {
			t.Fatal(err)
		}
	}
	if err := j.Close(2); err != nil {
		t.Fatal(err)
	}
	data := string(mustRead(t, filepath.Join(j.Dir(), "events.jsonl")))
	for i := 0; i < 5; i++ {
		want := "intento=" + string(rune('1'+i))
		if !strings.Contains(data, want) {
			t.Fatalf("detalle %q perdido: %s", want, data)
		}
	}
	if got := strings.Count(data, `"code":"net.fail"`); got != 5 {
		t.Fatalf("códigos net.fail = %d, quiero 5", got)
	}
	if strings.Contains(data, "u:pw@") || strings.Contains(data, "token=T") {
		t.Fatalf("detalle sensible filtrado: %s", data)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
