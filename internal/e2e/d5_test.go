package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"scanneriptv/internal/classify"
	"scanneriptv/internal/contract"
)

// makeTSNamed genera un MPEG-TS real de dur segundos con el nombre indicado.
func makeTSNamed(t *testing.T, dir, name string, dur int) {
	t.Helper()
	ffmpegRun(t, append(lavfiArgs(dur), "-f", "mpegts", filepath.Join(dir, name))...)
}

// makeDiscontinuousHLS construye una media playlist HLS real con un primer
// tramo de un solo segmento, una discontinuidad declarada y dos segmentos
// posteriores contiguos. Con N2 el avance se mide en el tramo posterior al
// salto, que es el único con dos segmentos: la advertencia es aplicable.
func makeDiscontinuousHLS(t *testing.T, dir string) string {
	t.Helper()
	// Tres segmentos reales con PTS continuos generados como HLS.
	ffmpegRun(t, append(lavfiArgs(6),
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "0",
		"-hls_segment_filename", filepath.Join(dir, "run%d.ts"),
		filepath.Join(dir, "run.m3u8"))...)
	return writeFile(t, dir, "disc.m3u8",
		"#EXTM3U\n"+
			"#EXT-X-VERSION:3\n"+
			"#EXT-X-TARGETDURATION:2\n"+
			"#EXT-X-MEDIA-SEQUENCE:0\n"+
			"#EXTINF:2.0,\n"+
			"run0.ts\n"+
			"#EXT-X-DISCONTINUITY\n"+
			"#EXTINF:2.0,\n"+
			"run1.ts\n"+
			"#EXTINF:2.0,\n"+
			"run2.ts\n"+
			"#EXT-X-ENDLIST\n")
}

// names devuelve los nombres de canal del artefacto releído.
func names(pl *contract.Playlist) []string {
	out := make([]string, 0, len(pl.Channels))
	for _, ch := range pl.Channels {
		out = append(out, ch.Name)
	}
	return out
}

// TestD5ExportMatrix demuestra la matriz D5: por defecto solo se exporta FUNCIONAL;
// --include-warnings añade FUNCIONAL CON ADVERTENCIAS; export.include_warnings también
// lo añade y --strict la anula. La combinación de ambas banderas es error de uso.
func TestD5ExportMatrix(t *testing.T) {
	// Canal continuo (FUNCIONAL) en su propio directorio.
	dirPlain := t.TempDir()
	makeHLSTS(t, dirPlain, 6)
	srvPlain := serveDir(t, dirPlain)

	// Canal con discontinuidad declarada (FUNCIONAL CON ADVERTENCIAS).
	dirDisc := t.TempDir()
	makeDiscontinuousHLS(t, dirDisc)
	srvDisc := serveDir(t, dirDisc)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n"+
			"#EXTINF:-1,Funcional\n"+srvPlain.URL+"/index.m3u8\n"+
			"#EXTINF:-1,Advertido\n"+srvDisc.URL+"/disc.m3u8\n")

	// 1) Sin banderas: solo FUNCIONAL se exporta.
	cfg := testConfig(t)
	code, stderr, out := scan(t, configFile(t, cfg), "--input", list)
	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	summary := journalSummary(t, cfg.Journal.Dir)
	if states, _ := summary["states"].(map[string]any); states != nil {
		if states["functional"] == nil {
			t.Errorf("falta functional en el journal: %#v", states)
		}
		if states["functional_with_warnings"] == nil {
			t.Errorf("falta functional_with_warnings en el journal: %#v", states)
		}
		if states["unstable"] != nil {
			t.Errorf("la discontinuidad declarada no debe producir unstable: %#v", states)
		}
	} else {
		t.Fatalf("summary sin estados: %#v", summary)
	}
	events := eventsOf(t, cfg.Journal.Dir)
	if !contains(events, string(contract.PlayTimestampDiscont)) {
		t.Errorf("el canal advertido debe registrar %s en events.jsonl", contract.PlayTimestampDiscont)
	}
	if contains(events, classify.CodeStabilityFailed) {
		t.Errorf("la discontinuidad declarada no debe registrar %s: %s", classify.CodeStabilityFailed, events)
	}
	pl := parsePlaylist(t, out)
	if got := names(pl); len(got) != 1 || got[0] != "Funcional" {
		t.Fatalf("por defecto solo FUNCIONAL debe exportarse: %v", got)
	}
	if n := verifyOutput(t, out); n != 1 {
		t.Errorf("verificación de salida: %d entradas", n)
	}

	// 2) --include-warnings añade el canal advertido.
	code2, stderr2, out2 := scan(t, configFile(t, testConfig(t)), "--input", list, "--include-warnings")
	if code2 != 0 {
		t.Fatalf("include-warnings exit %d\n%s", code2, stderr2)
	}
	if got := names(parsePlaylist(t, out2)); len(got) != 2 {
		t.Fatalf("--include-warnings debe exportar los dos canales: %v", got)
	}

	// 3) export.include_warnings también habilita los advertidos.
	cfg3 := testConfig(t)
	cfg3.Export.IncludeWarnings = true
	code3, stderr3, out3 := scan(t, configFile(t, cfg3), "--input", list)
	if code3 != 0 {
		t.Fatalf("config include_warnings exit %d\n%s", code3, stderr3)
	}
	if got := names(parsePlaylist(t, out3)); len(got) != 2 {
		t.Fatalf("export.include_warnings debe exportar los dos canales: %v", got)
	}

	// 4) --strict anula la configuración: vuelve a exportar solo FUNCIONAL.
	cfg4 := testConfig(t)
	cfg4.Export.IncludeWarnings = true
	code4, stderr4, out4 := scan(t, configFile(t, cfg4), "--input", list, "--strict")
	if code4 != 0 {
		t.Fatalf("strict exit %d\n%s", code4, stderr4)
	}
	if got := names(parsePlaylist(t, out4)); len(got) != 1 || got[0] != "Funcional" {
		t.Fatalf("--strict debe anular include_warnings: %v", got)
	}

	// 5) --include-warnings y --strict son mutuamente excluyentes: error de uso.
	code5, stderr5, _ := scan(t, configFile(t, testConfig(t)), "--input", list, "--include-warnings", "--strict")
	if code5 != 2 {
		t.Fatalf("combinación inválida debe dar exit 2, fue %d\n%s", code5, stderr5)
	}
}

// Integración completa L5 → revalidación → clasificación → D5 con el manifiesto
// [s0, D s1, s2]: el único tramo con dos segmentos es el posterior al salto,
// tanto en la primera ventana como en la revalidación. El estado queda
// functional_with_warnings y D5 lo excluye por defecto pero lo exporta con
// --include-warnings.
func TestDiscontinuityIntegrationL5RevalidationD5(t *testing.T) {
	dir := t.TempDir()
	makeDiscontinuousHLS(t, dir)
	srv := serveDir(t, dir)
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Discontinuo\n"+srv.URL+"/disc.m3u8\n")

	// D5 por defecto: functional_with_warnings no se exporta (exit 1).
	cfg := testConfig(t)
	code, stderr, out := scan(t, configFile(t, cfg), "--input", list)
	if code != 1 {
		t.Fatalf("D5 por defecto debe excluir el advertido: exit %d\n%s", code, stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatalf("no debía publicarse salida sin canal exportable: %s", out)
	}
	summary := journalSummary(t, cfg.Journal.Dir)
	states, _ := summary["states"].(map[string]any)
	if states == nil || states["functional_with_warnings"] == nil {
		t.Fatalf("se esperaba functional_with_warnings en el journal: %#v", summary)
	}
	if states["unstable"] != nil {
		t.Fatalf("la discontinuidad declarada no debe producir unstable: %#v", states)
	}
	if warns, _ := summary["warnings"].(map[string]any); warns != nil {
		if got := warns[string(contract.PlayTimestampDiscont)]; got != float64(1) {
			t.Fatalf("play.timestamp_discontinuity registrada %v veces, se esperaba 1: %#v", got, warns)
		}
	}
	events := eventsOf(t, cfg.Journal.Dir)
	if !contains(events, string(contract.PlayTimestampDiscont)) {
		t.Fatalf("falta %s en events.jsonl: %s", contract.PlayTimestampDiscont, events)
	}
	if contains(events, classify.CodeStabilityFailed) {
		t.Fatalf("falso %s en events.jsonl: %s", classify.CodeStabilityFailed, events)
	}

	// Con --include-warnings el canal advertido se publica con integridad M3U.
	code2, stderr2, out2 := scan(t, configFile(t, testConfig(t)), "--input", list, "--include-warnings")
	if code2 != 0 {
		t.Fatalf("--include-warnings exit %d\n%s", code2, stderr2)
	}
	pl := parsePlaylist(t, out2)
	if got := names(pl); len(got) != 1 || got[0] != "Discontinuo" {
		t.Fatalf("--include-warnings debe exportar el advertido: %v", got)
	}
	if n := verifyOutput(t, out2); n != 1 {
		t.Fatalf("verificación de salida: %d entradas", n)
	}
}
