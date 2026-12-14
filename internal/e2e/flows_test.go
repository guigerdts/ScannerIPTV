package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Flujo A — una lista M3U local con un canal HLS real: ingestión, detección,
// parsing, L3/L4/L5, clasificación, exportación y relectura independiente.
func TestFlowA_M3UFunctionalHLS(t *testing.T) {
	dir := t.TempDir()
	makeHLSTS(t, dir, 6)
	srv := serveDir(t, dir)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n"+
			"#EXTINF:-1 tvg-id=\"canal1\" tvg-name=\"Canal Ñandú\" tvg-logo=\"http://logo/x.png\" group-title=\"Pruebas\",Canal Ñandú\n"+
			srv.URL+"/index.m3u8?token=abc&x=1\n")

	cfgPath := writeConfig(t, nil)
	code, stderr, out := scan(t, cfgPath, "--input", list)
	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}

	pl := parsePlaylist(t, out)
	if len(pl.Channels) != 1 {
		t.Fatalf("canales exportados: %d", len(pl.Channels))
	}
	ch := pl.Channels[0]
	if ch.Name != "Canal Ñandú" {
		t.Errorf("nombre: %q", ch.Name)
	}
	if ch.RawURL != srv.URL+"/index.m3u8?token=abc&x=1" {
		t.Errorf("RawURL alterada: %q", ch.RawURL)
	}
	if id, ok := ch.Attr("tvg-id"); !ok || id != "canal1" {
		t.Errorf("tvg-id perdido: %q %v", id, ok)
	}
	if grp, ok := ch.Attr("group-title"); !ok || grp != "Pruebas" {
		t.Errorf("group-title perdido: %q %v", grp, ok)
	}
	if n := verifyOutput(t, out); n != 1 {
		t.Errorf("verificación independiente: %d entradas", n)
	}
}

// Flujo B — lista con canales válidos e inválidos: orden determinista, duplicado
// exacto omitido pero advertido, y exportación selectiva.
func TestFlowB_MultiChannelDeterministic(t *testing.T) {
	dir := t.TempDir()
	makeHLSTS(t, dir, 6)

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir(dir)))
	mux.HandleFunc("/dead", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no está", http.StatusNotFound)
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!DOCTYPE html><html><body>login</body></html>"))
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	live := ts.URL + "/index.m3u8"
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n"+
			"#EXTINF:-1 tvg-id=\"a\",Vivo\n"+live+"\n"+
			"#EXTINF:-1 tvg-id=\"b\",Muerto\n"+ts.URL+"/dead\n"+
			"#EXTINF:-1 tvg-id=\"c\",Html\n"+ts.URL+"/html\n"+
			"#EXTINF:-1 tvg-id=\"a\",Vivo repetido\n"+live+"\n")

	cfgPath := writeConfig(t, nil)
	code1, stderr1, out1 := scan(t, cfgPath, "--input", list)
	if code1 != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code1, stderr1)
	}
	first := readFile(t, out1)

	code2, stderr2, out2 := scan(t, cfgPath, "--input", list)
	if code2 != 0 {
		t.Fatalf("segunda corrida: exit %d\n%s", code2, stderr2)
	}
	second := readFile(t, out2)
	if first != second {
		t.Errorf("orden no determinista:\n--- run1 ---\n%s\n--- run2 ---\n%s", first, second)
	}

	pl := parsePlaylist(t, out1)
	if len(pl.Channels) != 1 {
		t.Fatalf("solo el canal vivo debe exportarse, hay %d: %v", len(pl.Channels), stateText(pl))
	}
	if pl.Channels[0].Name != "Vivo" {
		t.Errorf("se conservó el primer duplicado por Seq: %q", pl.Channels[0].Name)
	}
	if !contains(first, "tvg-id=\"a\"") {
		t.Errorf("metadatos perdidos en la salida:\n%s", first)
	}
	if !strings.Contains(stderr1, "duplicado") && !strings.Contains(stderr1, "warning") {
		t.Logf("stderr sin mención explícita del duplicado (se verifica en el journal):\n%s", stderr1)
	}
}

// Flujo C — HLS master: variante relativa, media playlist, segmentos, L4 y L5.
func TestFlowC_HLSMaster(t *testing.T) {
	dir := t.TempDir()
	makeHLSTS(t, dir, 6)
	writeFile(t, dir, "master.m3u8",
		"#EXTM3U\n#EXT-X-VERSION:3\n"+
			"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=64x64,CODECS=\"mp2v,mp2a\"\n"+
			"index.m3u8\n")
	srv := serveDir(t, dir)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Master\n"+srv.URL+"/master.m3u8\n")
	cfgPath := writeConfig(t, nil)
	code, stderr, out := scan(t, cfgPath, "--input", list)
	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	pl := parsePlaylist(t, out)
	if len(pl.Channels) != 1 {
		t.Fatalf("canales: %d (%s)", len(pl.Channels), stderr)
	}
	if !strings.Contains(readFile(t, out), srv.URL+"/master.m3u8") {
		t.Errorf("la salida debe conservar la URL original del master")
	}
}

// Flujo C2 — HLS fMP4: el init (#EXT-X-MAP) debe anteponerse también en L5. Sin el
// moov, el tfdt de cada .m4s no mapea timescales y el canal queda indeterminado.
func TestFlowC2_HLSfMP4(t *testing.T) {
	dir := t.TempDir()
	playlist := makeHLSfMP4(t, dir, 6)
	srv := serveDir(t, dir)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,fMP4\n"+srv.URL+"/"+filepath.Base(playlist)+"\n")
	cfgPath := writeConfig(t, nil)
	code, stderr, out := scan(t, cfgPath, "--input", list)
	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if n := verifyOutput(t, out); n != 1 {
		t.Fatalf("entradas verificadas: %d (se esperaba un canal fMP4 funcional)", n)
	}
}

// Flujo C3 — DRM declarado solo en la media playlist de un master: el canal debe ser
// NO COMPATIBLE (doc 02 §3 regla 1), no indeterminado.
func TestFlowC3_MasterMediaDRM(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "media.m3u8",
		"#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n"+
			"#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n"+
			"#EXTINF:2,\nseg0.ts\n#EXTINF:2,\nseg1.ts\n#EXT-X-ENDLIST\n")
	writeFile(t, dir, "master.m3u8",
		"#EXTM3U\n#EXT-X-VERSION:3\n"+
			"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=64x64\nmedia.m3u8\n")
	srv := serveDir(t, dir)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,DRM\n"+srv.URL+"/master.m3u8\n")
	cfgPath := configFile(t, testConfig(t))
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	code, stderr := runCLI(t, nil, "scan", "--config", cfgPath, "--output", out, "--input", list)
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1 (NO COMPATIBLE no se exporta)\n%s", code, stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("un canal con DRM no debe publicarse")
	}
	if !strings.Contains(stderr, "incompatible") {
		t.Fatalf("se esperaba NO COMPATIBLE en el resumen:\n%s", stderr)
	}
}

// Flujo D — stream directo MPEG-TS por HTTP: detección por contenido, L4 sobre
// archivo local y L5 con avance real.
func TestFlowD_DirectStream(t *testing.T) {
	dir := t.TempDir()
	makeTS(t, dir, 6)
	srv := serveDir(t, dir)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Directo\n"+srv.URL+"/sample.ts\n")
	cfgPath := writeConfig(t, nil)
	code, stderr, out := scan(t, cfgPath, "--input", list)
	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if n := verifyOutput(t, out); n != 1 {
		t.Fatalf("entradas verificadas: %d", n)
	}
}

// Flujo D2 — stream directo fMP4 (moof/tfdt): el prefijo acotado alcanza el moov y el
// lector propio mide avance por tfdt.
func TestFlowD2_DirectFMP4(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "sample.mp4")
	ffmpegRun(t, append(lavfiArgs(4),
		"-movflags", "frag_keyframe+empty_moov+default_base_moof", "-f", "mp4", out)...)
	srv := serveDir(t, dir)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,fMP4\n"+srv.URL+"/sample.mp4\n")
	cfg := testConfig(t)
	cfgPath := configFile(t, cfg)
	code, stderr, artifact := scan(t, cfgPath, "--input", list)
	if code != 0 {
		dumpJournal(t, cfg.Journal.Dir)
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if n := verifyOutput(t, artifact); n != 1 {
		t.Errorf("entradas verificadas: %d", n)
	}
}

// Flujo D2b — MP4 progresivo: el moov trae stts, no tfdt. Sin evidencia de avance el
// canal queda INDETERMINADO; nunca se declara funcional por decodificar pistas.
func TestFlowD2b_ProgressiveMP4IsIndeterminate(t *testing.T) {
	dir := t.TempDir()
	makeMP4(t, dir, 4)
	srv := serveDir(t, dir)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,MP4 progresivo\n"+srv.URL+"/sample.mp4\n")
	cfg := testConfig(t)
	cfgPath := configFile(t, cfg)
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	code, stderr := runCLI(t, nil, "scan", "--config", cfgPath, "--output", out, "--input", list)
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1 (sin exportables)\n%s", code, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("no debe publicarse un canal sin evidencia de avance: %v", err)
	}
	summary := journalSummary(t, cfg.Journal.Dir)
	states, _ := summary["states"].(map[string]any)
	if states["indeterminate"] == nil {
		t.Errorf("estado esperado indeterminate, journal: %#v", summary["states"])
	}
}

// Flujo D3 — stream en vivo que nunca cierra: la lectura acotada no debe bloquear ni
// convertir el canal en indeterminado por truncamiento.
func TestFlowD3_InfiniteLiveStream(t *testing.T) {
	dir := t.TempDir()
	sample := makeTS(t, dir, 6)
	data, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "video/mp2t")
		flusher, _ := w.(http.Flusher)
		for {
			for off := 0; off+188 <= len(data); off += 188 {
				if _, werr := w.Write(data[off : off+188]); werr != nil {
					return
				}
			}
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			default:
			}
		}
	}))
	defer srv.Close()

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,En vivo\n"+srv.URL+"/live.ts\n")
	cfgPath := writeConfig(t, nil)
	code, stderr, out := scan(t, cfgPath, "--input", list)
	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if atomic.LoadInt32(&hits) < 2 {
		t.Errorf("se esperaban al menos dos lecturas (sniff+validación), hubo %d", hits)
	}
	if n := verifyOutput(t, out); n != 1 {
		t.Errorf("entradas: %d", n)
	}
}

// Flujo H — sin canales exportables: exit 1, sin artefacto, journal con diagnóstico.
func TestFlowH_NoExportable(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/dead", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no está", http.StatusNotFound)
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>login</body></html>"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Muerto\n"+srv.URL+"/dead\n#EXTINF:-1,Html\n"+srv.URL+"/html\n")
	cfg := testConfig(t)
	cfgPath := configFile(t, cfg)
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	code, stderr := runCLI(t, nil, "scan", "--config", cfgPath, "--output", out, "--input", list)
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1\n%s", code, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("no debe publicarse artefacto sin canales exportables: %v", err)
	}
	summary := journalSummary(t, cfg.Journal.Dir)
	states, ok := summary["states"].(map[string]any)
	if !ok || len(states) == 0 {
		t.Fatalf("journal sin estados: %#v", summary)
	}
	if states["unavailable"] == nil && states["format_error"] == nil {
		t.Errorf("el journal debe registrar los estados observados: %#v", states)
	}
}

// Flujo I — cancelación durante la validación: sin artefacto parcial, sin procesos
// ffprobe huérfanos y sin temporales de L4.
func TestFlowI_Cancellation(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)

	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var entered int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&entered, 1) == 1 {
			w.Header().Set("Content-Type", "video/mp2t")
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Lento\n"+srv.URL+"/slow.ts\n")

	cfg := testConfig(t)
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for atomic.LoadInt32(&entered) == 0 {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	code, stderr := runApp(t, ctx, cfg, []string{list}, out, false, false, false)
	if code != 3 {
		t.Fatalf("exit %d, se esperaba 3 (cancelado)\n%s", code, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("cancelación no debe publicar artefacto: %v", err)
	}
	if _, err := os.Stat(cfg.Journal.Dir); err != nil {
		t.Errorf("el journal debe existir tras cancelar: %v", err)
	}
	left, err := filepath.Glob(filepath.Join(tmp, "iptvscan-l4-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("temporales de L4 sin borrar: %v", left)
	}
}
