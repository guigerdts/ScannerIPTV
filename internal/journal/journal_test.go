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

type fakeClock struct{ t time.Time }

func (f fakeClock) Now() time.Time { return f.t }

func TestVerdictRedactsAndSummarizes(t *testing.T) {
	base := t.TempDir()
	clk := fakeClock{t: time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC)}
	j, err := New(base, RunInfo{Version: "test", Command: []string{"iptvscan", "scan", "http://u:p@h/x?token=abc"}}, 5, true, clk)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	v := contract.Verdict{
		Channel: contract.Channel{
			Seq: 1, URL: "http://user:pass@example.test/live/secret/stream.m3u8?token=abc",
			Source: contract.SourceID{Kind: contract.SourceHTTP, Label: "x", Digest: "d"},
		},
		State: contract.StateFunctional, Level: contract.LevelAdvance, Attempts: 2,
		Evidence: []contract.Evidence{{Level: contract.LevelAdvance, OK: true, Code: "advance.ok", Dur: 2 * time.Second}},
		Warnings: []contract.Warning{{Code: contract.MetaNoLogo, Class: contract.WarningMetadata}},
	}
	if err := j.Verdict(v); err != nil {
		t.Fatalf("Verdict: %v", err)
	}
	j.Partial([]contract.SourceID{{Kind: contract.SourceHTTP, Label: "caída", Digest: "d2"}}, nil)
	if err := j.Close(5); err != nil {
		t.Fatalf("Close: %v", err)
	}

	events, err := os.ReadFile(filepath.Join(j.Dir(), "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	line := string(events)
	for _, secret := range []string{"user", "pass", "abc", "secret"} {
		if strings.Contains(line, secret) {
			t.Errorf("evento filtra %q: %s", secret, line)
		}
	}
	if !strings.Contains(line, "***@example.test") {
		t.Errorf("userinfo no redactado: %s", line)
	}
	if !strings.Contains(line, `"fingerprint":"`) {
		t.Errorf("sin huella: %s", line)
	}

	var summary map[string]any
	data, err := os.ReadFile(filepath.Join(j.Dir(), "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatal(err)
	}
	if summary["partial"] != true {
		t.Errorf("partial: %v", summary["partial"])
	}
	if summary["verdicts"].(float64) != 1 {
		t.Errorf("verdicts: %v", summary["verdicts"])
	}

	runJSON, err := os.ReadFile(filepath.Join(j.Dir(), "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(runJSON), "token=abc") || strings.Contains(string(runJSON), "p@h") {
		t.Errorf("run.json filtra: %s", runJSON)
	}

	state, err := os.ReadFile(filepath.Join(j.Dir(), "state.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(state), "functional") {
		t.Errorf("state: %s", state)
	}
}

func TestRotationKeepsNewest(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{"run-20260101T000000Z-aaaaaa", "run-20260102T000000Z-bbbbbb", "run-20260103T000000Z-cccccc"} {
		if err := os.MkdirAll(filepath.Join(base, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	j, err := New(base, RunInfo{Version: "test"}, 2, false, fakeClock{t: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Close(2); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(base)
	var runs int
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "run-") {
			runs++
		}
	}
	if runs != 2 {
		t.Fatalf("rotación: %d corridas", runs)
	}
}
