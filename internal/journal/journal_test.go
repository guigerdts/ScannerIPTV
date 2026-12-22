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

// Regresión GGA (D6): run.json nunca guarda la configuración en claro; las claves
// sensibles y las URLs con credenciales se redactan y el resto se conserva.
func TestRunJSONRedactsConfig(t *testing.T) {
	base := t.TempDir()
	cfg := struct {
		Xtream struct {
			Host     string `json:"host"`
			Password string `json:"password"`
		} `json:"xtream"`
		AuthToken string `json:"auth_token"`
		Rtsp      string `json:"rtsp"`
		Seed      string `json:"seed"`
	}{}
	cfg.Xtream.Host = "http://u:p@portal.test:8080/get.php?username=alice&password=p@h"
	cfg.Xtream.Password = "p@h"
	cfg.AuthToken = "token-de-sesion"
	// Esquema no HTTP con credenciales: debe redactarse, no persistirse verbatim.
	cfg.Rtsp = "rtsp://u:p@cam.test/live?token=abc"
	cfg.Seed = "consulta publica de prueba"

	j, err := New(base, RunInfo{Version: "test", Config: cfg}, false, fakeClock{t: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := j.Close(0); err != nil {
		t.Fatalf("Close: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(j.Dir(), "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, secret := range []string{"p@h", "token-de-sesion", "username=alice", "cam.test", "token=abc"} {
		if strings.Contains(got, secret) {
			t.Fatalf("run.json filtra %q: %s", secret, got)
		}
	}
	if !strings.Contains(got, "consulta publica de prueba") {
		t.Fatalf("run.json debe conservar la configuración no sensible: %s", got)
	}

	// Regresión GGA: el journal usa el mismo criterio de permisos que la corrida de
	// descubrimiento (0700/0600); las huellas no quedan legibles para terceros.
	if info, err := os.Stat(j.Dir()); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("directorio del journal: %v %v", info, err)
	}
	for _, name := range []string{"events.jsonl", "run.json"} {
		info, err := os.Stat(filepath.Join(j.Dir(), name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s: permisos %o", name, info.Mode().Perm())
		}
	}
}

func TestVerdictRedactsAndSummarizes(t *testing.T) {
	base := t.TempDir()
	clk := fakeClock{t: time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC)}
	j, err := New(base, RunInfo{Version: "test", Command: []string{"iptvscan", "scan", "http://u:p@h/x?token=abc"}}, true, clk)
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
	j, err := New(base, RunInfo{Version: "test"}, false, fakeClock{t: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)})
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

// T1.3 / D1: el resumen separa el instante observado del de escritura y expone
// la duración de forma aditiva, sin romper summary.json anterior.
type stepClock struct{ t time.Time }

func (c *stepClock) Now() time.Time { return c.t }

func TestSummarySeparatesObservedAndWrittenTimestamps(t *testing.T) {
	base := t.TempDir()
	start := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	clk := &stepClock{t: start}
	j, err := New(base, RunInfo{Version: "test"}, false, clk)
	if err != nil {
		t.Fatal(err)
	}
	clk.t = start.Add(120 * time.Millisecond)
	v := contract.Verdict{
		Channel: contract.Channel{Seq: 1, Name: "A", RawURL: "http://example.test/a.ts"},
		State:   contract.StateFunctional, Level: contract.LevelAdvance,
		Evidence: []contract.Evidence{{Level: contract.LevelAdvance, OK: true, Code: "advance.ok", Dur: 40 * time.Millisecond}},
	}
	if err := j.Verdict(v); err != nil {
		t.Fatal(err)
	}
	clk.t = start.Add(400 * time.Millisecond)
	if err := j.Close(2); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(j.Dir(), "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var summary map[string]any
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatal(err)
	}
	if summary["ts_observed"] != start.Add(120*time.Millisecond).Format(time.RFC3339) {
		t.Fatalf("ts_observed = %v", summary["ts_observed"])
	}
	if summary["ts_written"] != start.Add(400*time.Millisecond).Format(time.RFC3339) {
		t.Fatalf("ts_written = %v", summary["ts_written"])
	}
	if summary["duration_ms"] != float64(400) {
		t.Fatalf("duration_ms = %v, quiero 400", summary["duration_ms"])
	}
	if summary["states"].(map[string]any)["functional"] != float64(1) {
		t.Fatalf("states = %v", summary["states"])
	}
}
