package e2e

import (
	"path/filepath"
	"testing"

	"scanneriptv/internal/contract"
)

// makeTSNamed genera un MPEG-TS real de dur segundos con el nombre indicado.
func makeTSNamed(t *testing.T, dir, name string, dur int) {
	t.Helper()
	ffmpegRun(t, append(lavfiArgs(dur), "-f", "mpegts", filepath.Join(dir, name))...)
}

// makeDiscontinuousHLS construye una media playlist HLS con dos segmentos reales y
// una discontinuidad declarada entre ellos (#EXT-X-DISCONTINUITY). La duración de
// target es 2s para que la ventana de avance sea 4s y el segmento posterior (6s)
// pueda demostrar avance por sí mismo.
func makeDiscontinuousHLS(t *testing.T, dir string) string {
	t.Helper()
	makeTSNamed(t, dir, "a.ts", 6)
	makeTSNamed(t, dir, "b.ts", 6)
	return writeFile(t, dir, "disc.m3u8",
		"#EXTM3U\n"+
			"#EXT-X-VERSION:3\n"+
			"#EXT-X-TARGETDURATION:2\n"+
			"#EXT-X-MEDIA-SEQUENCE:0\n"+
			"#EXTINF:6.0,\n"+
			"a.ts\n"+
			"#EXT-X-DISCONTINUITY\n"+
			"#EXTINF:6.0,\n"+
			"b.ts\n"+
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
	} else {
		t.Fatalf("summary sin estados: %#v", summary)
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
