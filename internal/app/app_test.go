package app

import (
	"bytes"
	"context"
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

	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/source"
)

// makeSegments genera segmentos MPEG-TS reales con ffmpeg; sin ffmpeg la prueba se
// marca como bloqueada por entorno, nunca se simula evidencia.
func makeSegments(t *testing.T, dir string) bool {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Log("BLOQUEADA POR ENTORNO: ffmpeg ausente")
		return false
	}
	cmd := exec.Command(ffmpeg, "-v", "error",
		"-f", "lavfi", "-i", "testsrc=size=64x64:rate=10:duration=6",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=6",
		"-c:v", "mpeg2video", "-c:a", "mp2",
		"-f", "segment", "-segment_time", "2", "-segment_format", "mpegts",
		filepath.Join(dir, "seg%d.ts"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Logf("BLOQUEADA POR ENTORNO: no se pudo generar la muestra: %v %s", err, out)
		return false
	}
	return true
}

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.Transport.AllowLoopback = true // única excepción: 127.0.0.1 del servidor de prueba
	cfg.Journal.Dir = filepath.Join(t.TempDir(), "runs")
	cfg.Export.IncludeWarnings = false
	cfg.Retry.TotalTimeout = config.Duration(20 * time.Second)
	cfg.Jobs.Workers = 4
	cfg.Jobs.PerHost = 2
	cfg.Validation.AdvanceWindow = config.Duration(2 * time.Second)
	cfg.Validation.AdvanceMinMedia = config.Duration(time.Second)
	cfg.Validation.StabilityWindow = config.Duration(3 * time.Second)
	return cfg
}

func TestRunPublishesFunctionalAndClassifiesFailures(t *testing.T) {
	if testing.Short() {
		t.Skip("integración con ffprobe")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("BLOQUEADA POR ENTORNO: ffprobe ausente")
	}
	segDir := t.TempDir()
	if !makeSegments(t, segDir) {
		t.Skip("BLOQUEADA POR ENTORNO: sin muestras reales")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/live/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n"+
			"#EXTINF:2.0,\nseg0.ts\n#EXTINF:2.0,\nseg1.ts\n#EXTINF:2.0,\nseg2.ts\n#EXT-X-ENDLIST\n")
	})
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("/live/seg%d.ts", i)
		file := filepath.Join(segDir, fmt.Sprintf("seg%d.ts", i))
		mux.HandleFunc(name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "video/mp2t")
			http.ServeFile(w, r, file)
		})
	}
	mux.HandleFunc("/dead", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no está", http.StatusNotFound)
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<!DOCTYPE html><html><body>login</body></html>")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	list := filepath.Join(t.TempDir(), "lista.m3u")
	content := "#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"live\" tvg-logo=\"http://x/l.png\" group-title=\"G\",Canal vivo\n" +
		srv.URL + "/live/index.m3u8\n" +
		"#EXTINF:-1,Muerto\n" + srv.URL + "/dead\n" +
		"#EXTINF:-1,Html\n" + srv.URL + "/html\n"
	if err := os.WriteFile(list, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	cfg := testConfig(t)
	var stderr strings.Builder
	code, rep := Run(context.Background(), Options{
		Config: cfg, Inputs: []source.Input{{Ref: list}},
		Output: out, Version: "test", Stderr: &stderr,
	})
	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr.String())
	}
	if rep.Exportable != 1 {
		t.Fatalf("exportables %d, estados %v", rep.Exportable, rep.States)
	}
	if rep.States[contract.StateUnavailable] != 1 {
		t.Errorf("404 debía ser unavailable: %v", rep.States)
	}
	if rep.States[contract.StateFormatError] != 1 {
		t.Errorf("HTML debía ser format_error: %v", rep.States)
	}
	if n := rep.States[contract.StateFunctional] + rep.States[contract.StateFunctionalWithWarnings]; n != 1 {
		t.Errorf("un canal funcional esperado: %v", rep.States)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("artefacto ausente: %v", err)
	}
	text := string(data)
	if strings.Count(text, "#EXTINF") != 1 {
		t.Fatalf("el artefacto debe tener una entrada:\n%s", text)
	}
	if !strings.Contains(text, srv.URL+"/live/index.m3u8") {
		t.Fatalf("URL íntegra en el artefacto:\n%s", text)
	}
	if strings.Contains(text, "/dead") || strings.Contains(text, "/html") {
		t.Fatalf("no se exportan canales no funcionales:\n%s", text)
	}

	// El journal debe existir y no filtrar la URL en claro.
	runs, err := filepath.Glob(filepath.Join(cfg.Journal.Dir, "run-*", "events.jsonl"))
	if err != nil || len(runs) != 1 {
		t.Fatalf("events.jsonl: %v %v", runs, err)
	}
	events, _ := os.ReadFile(runs[0])
	if strings.Contains(string(events), "/live/index.m3u8") {
		t.Errorf("journal filtra la URL: %s", events)
	}
	if !strings.Contains(string(events), "\"state\":\"") {
		t.Errorf("eventos sin estado: %s", events)
	}
}

func TestRunWithoutExportableFailsAndPublishesNothing(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/dead", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no está", http.StatusNotFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	list := filepath.Join(t.TempDir(), "lista.m3u")
	if err := os.WriteFile(list, []byte("#EXTM3U\n#EXTINF:-1,Muerto\n"+srv.URL+"/dead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	cfg := testConfig(t)
	var stderr strings.Builder
	code, rep := Run(context.Background(), Options{
		Config: cfg, Inputs: []source.Input{{Ref: list}},
		Output: out, Version: "test", Stderr: &stderr,
	})
	if code != 1 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr.String())
	}
	if rep.Exportable != 0 {
		t.Fatalf("exportables %d", rep.Exportable)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("no debe existir artefacto")
	}
	if !strings.Contains(stderr.String(), "canales leídos") {
		t.Errorf("resumen ausente: %s", stderr.String())
	}
	// G-5: el resumen refleja el código de salida real.
	if !strings.Contains(stderr.String(), "código de salida: 1") {
		t.Errorf("resumen sin código de salida: %s", stderr.String())
	}
}

// functionalHLSList crea un servidor HLS local mínimo (ffmpeg real) y devuelve la
// lista M3U que apunta a él. Sin ffmpeg/ffprobe la prueba se bloquea por entorno.
func functionalHLSList(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integración con ffprobe")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("BLOQUEADA POR ENTORNO: ffprobe ausente")
	}
	segDir := t.TempDir()
	if !makeSegments(t, segDir) {
		t.Skip("BLOQUEADA POR ENTORNO: sin muestras reales")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/live/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n"+
			"#EXTINF:2.0,\nseg0.ts\n#EXTINF:2.0,\nseg1.ts\n#EXTINF:2.0,\nseg2.ts\n#EXT-X-ENDLIST\n")
	})
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("/live/seg%d.ts", i)
		file := filepath.Join(segDir, fmt.Sprintf("seg%d.ts", i))
		mux.HandleFunc(name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "video/mp2t")
			http.ServeFile(w, r, file)
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	list := filepath.Join(t.TempDir(), "lista.m3u")
	content := "#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"live\" tvg-logo=\"http://x/l.png\" group-title=\"G\",Canal vivo\n" +
		srv.URL + "/live/index.m3u8\n"
	if err := os.WriteFile(list, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return list
}

// G-2: una cancelación posterior al rename confirmado no convierte la publicación
// en ExitCancelled; el resultado queda publicado.
func TestPublishedResultSurvivesCancellationAfterRename(t *testing.T) {
	list := functionalHLSList(t)
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	cfg := testConfig(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr strings.Builder
	code, rep := Run(ctx, Options{
		Config: cfg, Inputs: []source.Input{{Ref: list}},
		Output: out, Version: "test", Stderr: &stderr,
		afterPublish: cancel,
	})
	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr.String())
	}
	if !rep.Published || rep.Cancelled {
		t.Fatalf("resultado publicado: published=%v cancelled=%v", rep.Published, rep.Cancelled)
	}
	if got := ExitForRun(ctx, code, rep); got != 0 {
		t.Fatalf("ExitForRun tras rename = %d, se esperaba 0", got)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("artefacto ausente: %v", err)
	}
}

// G-2: cancelación antes del rename no publica y devuelve 3; ExitForRun lo respeta.
func TestCancelledBeforePublishReturnsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := ExitForRun(ctx, 3, Report{Cancelled: true}); got != 3 {
		t.Fatalf("ExitForRun = %d", got)
	}
	if got := ExitForRun(ctx, 0, Report{Published: true}); got != 0 {
		t.Fatalf("publicación confirmada sobrescrita: %d", got)
	}
}

// G-2: re-ejecución idempotente sobre el mismo destino: mismo artefacto, sin
// temporales residuales y publicación confirmada en ambas corridas.
func TestRunRepublishIsIdempotent(t *testing.T) {
	list := functionalHLSList(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "ListaIPTV.m3u")
	cfg := testConfig(t)
	var first []byte
	for i := 0; i < 2; i++ {
		var stderr strings.Builder
		code, rep := Run(context.Background(), Options{
			Config: cfg, Inputs: []source.Input{{Ref: list}},
			Output: out, Version: "test", Stderr: &stderr,
		})
		if code != 0 || !rep.Published || rep.Cancelled {
			t.Fatalf("corrida %d: exit %d published=%v cancelled=%v\n%s", i, code, rep.Published, rep.Cancelled, stderr.String())
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("corrida %d: artefacto ausente: %v", i, err)
		}
		if i == 0 {
			first = data
		} else if !bytes.Equal(first, data) {
			t.Fatalf("artefacto no idempotente:\nprimera:\n%s\nsegunda:\n%s", first, data)
		}
	}
	tmp, err := filepath.Glob(filepath.Join(dir, ".iptvscan-*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tmp) != 0 {
		t.Fatalf("temporales residuales: %v", tmp)
	}
}

func TestRunStrictSourcesBlocksPartialPublish(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<!DOCTYPE html><html><body>x</body></html>")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	good := filepath.Join(dir, "buena.m3u")
	if err := os.WriteFile(good, []byte("#EXTM3U\n#EXTINF:-1,A\n"+srv.URL+"/html\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "mala.m3u")
	if err := os.WriteFile(bad, []byte("no es una lista"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	cfg := testConfig(t)
	var stderr strings.Builder
	code, _ := Run(context.Background(), Options{
		Config: cfg, Inputs: []source.Input{{Ref: good}, {Ref: bad}},
		StrictSources: true, Output: out, Version: "test", Stderr: &stderr,
	})
	if code != 1 {
		t.Fatalf("--strict-sources debía fallar: %d\n%s", code, stderr.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("no debe publicarse artefacto con fuente fallida y strict-sources")
	}
}

// Regresión MEDIO: un duplicado exacto no se exporta, pero su advertencia
// meta.duplicate_url debe contarse, no perderse en silencio.
func TestRunCountsDuplicateURLCWarning(t *testing.T) {
	cfg := testConfig(t)
	write := func(entries int) string {
		var b strings.Builder
		b.WriteString("#EXTM3U\n")
		for i := 0; i < entries; i++ {
			b.WriteString("#EXTINF:-1,Dead\nhttp://127.0.0.1:1/dead\n")
		}
		path := filepath.Join(t.TempDir(), "lista.m3u")
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}

	_, one := Run(context.Background(), Options{Config: cfg, Inputs: []source.Input{{Ref: write(1)}}, Stderr: io.Discard})
	_, two := Run(context.Background(), Options{Config: cfg, Inputs: []source.Input{{Ref: write(2)}}, Stderr: io.Discard})

	// Cada veredicto aporta las mismas advertencias de metadatos; el duplicado
	// añade exactamente una meta.duplicate_url.
	if two.Warnings != 2*one.Warnings+1 {
		t.Fatalf("advertencias: 1 entrada=%d, 2 entradas=%d; se esperaba %d", one.Warnings, two.Warnings, 2*one.Warnings+1)
	}
}
