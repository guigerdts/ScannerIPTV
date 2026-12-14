package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/app"
	"scanneriptv/internal/cli"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/m3u"
	"scanneriptv/internal/source"
)

// ─── medios reales ────────────────────────────────────────────────────────────

// ffmpegBin devuelve ffmpeg o marca la prueba como bloqueada por entorno. Nunca se
// sustituye un medio real por datos sintéticos para demostrar reproducción.
func ffmpegBin(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("BLOQUEADA POR ENTORNO: ffmpeg ausente; no se simula evidencia multimedia")
	}
	return bin
}

func ffmpegRun(t *testing.T, args ...string) {
	t.Helper()
	bin := ffmpegBin(t)
	cmd := exec.Command(bin, append([]string{"-v", "error", "-y"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg %v: %v\n%s", args, err, out)
	}
}

func lavfiArgs(dur int) []string {
	return []string{
		"-f", "lavfi", "-i", fmt.Sprintf("testsrc=size=64x64:rate=10:duration=%d", dur),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:duration=%d", dur),
		"-c:v", "mpeg2video", "-c:a", "mp2", "-g", "20",
	}
}

// makeTS genera un MPEG-TS real de dur segundos.
func makeTS(t *testing.T, dir string, dur int) string {
	t.Helper()
	out := filepath.Join(dir, "sample.ts")
	ffmpegRun(t, append(lavfiArgs(dur), "-f", "mpegts", out)...)
	return out
}

// makeMP4 genera un MP4 real con faststart (moov al inicio, la única variante que un
// prefijo acotado puede decodificar).
func makeMP4(t *testing.T, dir string, dur int) string {
	t.Helper()
	out := filepath.Join(dir, "sample.mp4")
	ffmpegRun(t, append(lavfiArgs(dur), "-movflags", "+faststart", "-f", "mp4", out)...)
	return out
}

// makeHLSTS genera una media playlist HLS con segmentos TS reales y ENDLIST.
func makeHLSTS(t *testing.T, dir string, dur int) string {
	t.Helper()
	playlist := filepath.Join(dir, "index.m3u8")
	ffmpegRun(t, append(lavfiArgs(dur),
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "0",
		"-hls_segment_filename", filepath.Join(dir, "seg%d.ts"), playlist)...)
	return playlist
}

// makeHLSfMP4 genera una media playlist HLS fMP4 con #EXT-X-MAP real.
func makeHLSfMP4(t *testing.T, dir string, dur int) string {
	t.Helper()
	playlist := filepath.Join(dir, "index.m3u8")
	ffmpegRun(t, append(lavfiArgs(dur),
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "0", "-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", "init.mp4",
		"-hls_segment_filename", filepath.Join(dir, "seg%d.m4s"), playlist)...)
	return playlist
}

// makeDASH genera un MPD con SegmentTemplate, SegmentTimeline e inicialización.
func makeDASH(t *testing.T, dir string, dur int) string {
	t.Helper()
	mpd := filepath.Join(dir, "manifest.mpd")
	ffmpegRun(t, append(lavfiArgs(dur),
		"-f", "dash", "-seg_duration", "2", "-use_template", "1", "-use_timeline", "1", mpd)...)
	return mpd
}

// ─── servidores y archivos ────────────────────────────────────────────────────

// serveDir publica un directorio por HTTP en loopback: es un servidor de prueba
// propio, no una fuente externa.
func serveDir(t *testing.T, dir string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	return srv
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("escribir %s: %v", name, err)
	}
	return path
}

// writeConfig serializa la configuración completa a JSON, de modo que el CLI real la
// cargue con el esquema cerrado.
func writeConfig(t *testing.T, mutate func(*config.Config)) string {
	t.Helper()
	cfg := testConfig(t)
	if mutate != nil {
		mutate(&cfg)
	}
	return configFile(t, cfg)
}

// configFile serializa una configuración concreta para el CLI real.
func configFile(t *testing.T, cfg config.Config) string {
	t.Helper()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatalf("serializar config: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("escribir config: %v", err)
	}
	return path
}

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.Transport.AllowLoopback = true // servidor de prueba propio en 127.0.0.1
	cfg.Journal.Dir = filepath.Join(t.TempDir(), "runs")
	cfg.Retry.TotalTimeout = config.Duration(25 * time.Second)
	cfg.Jobs.Workers = 4
	cfg.Jobs.PerHost = 2
	cfg.Validation.AdvanceWindow = config.Duration(2 * time.Second)
	cfg.Validation.AdvanceMinMedia = config.Duration(time.Second)
	cfg.Validation.StabilityWindow = config.Duration(3 * time.Second)
	return cfg
}

// runCLI ejecuta el CLI real y devuelve código de salida y stderr.
func runCLI(t *testing.T, stdin io.Reader, args ...string) (int, string) {
	t.Helper()
	var stderr bytes.Buffer
	code := cli.Run(args, stdin, &stderr)
	return code, stderr.String()
}

// scan corre `scan` con la configuración dada y devuelve código, stderr y salida.
func scan(t *testing.T, cfgPath string, extra ...string) (int, string, string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	args := append([]string{"scan", "--config", cfgPath, "--output", out}, extra...)
	code, stderr := runCLI(t, nil, args...)
	return code, stderr, out
}

// ─── inspección de resultados ────────────────────────────────────────────────

func parsePlaylist(t *testing.T, path string) *contract.Playlist {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("abrir salida: %v", err)
	}
	defer f.Close()
	pl, err := m3u.Parse(f, contract.ParseOptions{})
	if err != nil {
		t.Fatalf("relectura independiente: %v", err)
	}
	return pl
}

// verifyOutput relee el artefacto con el verificador del escritor: cada #EXTINF debe
// tener su URL y el archivo debe ser un M3U completo.
func verifyOutput(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("abrir salida: %v", err)
	}
	defer f.Close()
	n, err := m3u.Verify(f, true)
	if err != nil {
		t.Fatalf("verificación de salida: %v", err)
	}
	return n
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("leer %s: %v", path, err)
	}
	return string(data)
}

// journalDir devuelve el directorio de la única corrida registrada.
func journalDir(t *testing.T, base string) string {
	t.Helper()
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatalf("journal ausente en %s: %v", base, err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, filepath.Join(base, e.Name()))
		}
	}
	if len(dirs) != 1 {
		t.Fatalf("corridas en journal: %d", len(dirs))
	}
	return dirs[0]
}

// journalSummary lee summary.json y devuelve el conteo por estado.
func journalSummary(t *testing.T, base string) map[string]any {
	t.Helper()
	raw := readFile(t, filepath.Join(journalDir(t, base), "summary.json"))
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("summary ilegible: %v", err)
	}
	return out
}

// runApp ejecuta app.Run con contexto controlable (cancelación, plazos).
func runApp(t *testing.T, ctx context.Context, cfg config.Config, refs []string, output string, include, strict, strictSources bool) (int, string) {
	t.Helper()
	ins := make([]source.Input, 0, len(refs))
	for _, r := range refs {
		ins = append(ins, source.Input{Ref: r})
	}
	var stderr bytes.Buffer
	code, _ := app.Run(ctx, app.Options{
		Config: cfg, Inputs: ins, IncludeWarn: include, Strict: strict,
		StrictSources: strictSources, Output: output, Version: "test", Stderr: &stderr,
	})
	return code, stderr.String()
}

// stateOf devuelve el estado de la primera entrada del artefacto como texto.
func stateText(pl *contract.Playlist) []string {
	out := make([]string, 0, len(pl.Channels))
	for _, ch := range pl.Channels {
		out = append(out, ch.Name+":"+ch.URL)
	}
	return out
}

func contains(haystack, needle string) bool { return strings.Contains(haystack, needle) }

// dumpJournal vuelca la evidencia registrada: se usa solo para diagnosticar fallos.
func dumpJournal(t *testing.T, base string) {
	t.Helper()
	dir, err := os.ReadDir(base)
	if err != nil {
		t.Logf("journal ausente: %v", err)
		return
	}
	for _, e := range dir {
		if !e.IsDir() {
			continue
		}
		full := filepath.Join(base, e.Name())
		for _, name := range []string{"summary.json", "events.jsonl", "run.json"} {
			if data, rerr := os.ReadFile(filepath.Join(full, name)); rerr == nil {
				t.Logf("=== %s/%s ===\n%s", e.Name(), name, data)
			}
		}
	}
}
