package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
)

func TestCatalogProjectAndExportFromLiveSource(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	dir := t.TempDir()
	media := filepath.Join(dir, "live.ts")
	cmd := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi",
		"-i", "testsrc=size=64x64:rate=10:duration=2",
		"-c:v", "mpeg2video", "-b:v", "200k", "-f", "mpegts", media)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot generate media: %v %s", err, out)
	}
	playlist := filepath.Join(dir, "entrada.m3u")
	body := "#EXTM3U\n#EXTINF:-1 tvg-id=\"ch1\",Canal\n" + media + "\n"
	if err := os.WriteFile(playlist, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "cfg.json")
	cfgBody := `{"storage":{"path":"` + filepath.Join(dir, "store", "db.sqlite") + `"},` +
		`"journal":{"dir":"` + filepath.Join(dir, "runs") + `","keep_runs":5,"state":false},` +
		`"export":{"output":"` + filepath.Join(dir, "salida.m3u") + `"}}`
	if err := os.WriteFile(cfgPath, []byte(cfgBody), 0o600); err != nil {
		t.Fatal(err)
	}

	var projectOut, projectErr strings.Builder
	code := runCatalog([]string{"project", "--input", playlist, "--config", cfgPath}, nil, &projectOut, &projectErr)
	out := projectOut.String()
	if code != ExitOK {
		t.Fatalf("project exit=%d out=%s err=%s", code, out, projectErr.String())
	}
	var projected struct {
		Projected int            `json:"projected"`
		States    map[string]int `json:"states"`
	}
	if err := json.Unmarshal([]byte(out), &projected); err != nil {
		t.Fatalf("project JSON: %v (%s)", err, out)
	}
	if projected.Projected != 1 || projected.States[contract.StateFunctional.String()] != 1 {
		t.Fatalf("projected=%+v out=%s", projected, out)
	}

	var exportOut, exportErr strings.Builder
	code = runExport([]string{"--from-catalog", "--config", cfgPath}, nil, &exportOut, &exportErr)
	if code != ExitOK {
		t.Fatalf("export exit=%d out=%s err=%s", code, exportOut.String(), exportErr.String())
	}
	artifact, err := os.ReadFile(filepath.Join(dir, "salida.m3u"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(artifact), media) {
		t.Fatalf("artifact missing full URL: %s", artifact)
	}
	if !strings.Contains(string(artifact), `tvg-id="ch1"`) {
		t.Fatalf("artifact missing EXTINF attribute: %s", artifact)
	}
}
