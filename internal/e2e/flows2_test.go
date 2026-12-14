package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Flujo E — manifiesto DASH real generado por ffmpeg: L1/L2, L3 sobre init+primer
// segmento, L4 con pistas y L5 sobre dos segmentos con timeline monótona.
func TestFlowE_DASH(t *testing.T) {
	dir := t.TempDir()
	makeDASH(t, dir, 6)
	srv := serveDir(t, dir)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,DASH\n"+srv.URL+"/manifest.mpd\n")
	cfg := testConfig(t)
	cfgPath := configFile(t, cfg)
	code, stderr, out := scan(t, cfgPath, "--input", list)
	if code != 0 {
		dumpJournal(t, cfg.Journal.Dir)
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	pl := parsePlaylist(t, out)
	if len(pl.Channels) != 1 {
		t.Fatalf("canales exportados: %d", len(pl.Channels))
	}
	if !strings.HasSuffix(pl.Channels[0].URL, "/manifest.mpd") {
		t.Errorf("la salida debe conservar la URL del MPD: %q", pl.Channels[0].URL)
	}
	if n := verifyOutput(t, out); n != 1 {
		t.Errorf("verificación independiente: %d", n)
	}
}

// Flujo F — catálogo Xtream local: player_api.php con categorías y streams, URL
// construida con la extensión correcta, credenciales redactadas en el journal y un
// canal real que alcanza L5.
func TestFlowF_XtreamLocal(t *testing.T) {
	dir := t.TempDir()
	tsPath := makeTS(t, dir, 6)
	tsData, err := os.ReadFile(tsPath)
	if err != nil {
		t.Fatal(err)
	}

	const user, pass = "demo", "s3cr3t"
	mux := http.NewServeMux()
	mux.HandleFunc("/player_api.php", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("username") != user || r.URL.Query().Get("password") != pass {
			http.Error(w, "auth", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("action") {
		case "get_live_categories":
			_, _ = w.Write([]byte(`[{"category_id":"1","category_name":"Deportes"}]`))
		case "get_live_streams":
			_, _ = w.Write([]byte(`[{"stream_id":10,"name":"Señal X","stream_icon":"http://x/logo.png","epg_channel_id":"c1","category_id":"1","num":1}]`))
		default:
			http.Error(w, "accion", http.StatusBadRequest)
		}
	})
	mux.HandleFunc("/live/"+user+"/"+pass+"/10.ts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write(tsData)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	host := strings.TrimPrefix(srv.URL, "http://")
	cfg := testConfig(t)
	cfgPath := configFile(t, cfg)
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")

	// La contraseña viaja por stdin, nunca en argumentos.
	code, stderr := runCLI(t, strings.NewReader(pass+"\n"),
		"xtream", "--host", host, "--user", user, "--password-stdin",
		"--config", cfgPath, "--output", out)
	if code != 0 {
		dumpJournal(t, cfg.Journal.Dir)
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	pl := parsePlaylist(t, out)
	if len(pl.Channels) != 1 {
		t.Fatalf("canales: %d", len(pl.Channels))
	}
	ch := pl.Channels[0]
	if ch.Name != "Señal X" {
		t.Errorf("nombre: %q", ch.Name)
	}
	if !strings.HasSuffix(ch.URL, "/live/"+user+"/"+pass+"/10.ts") {
		t.Errorf("URL Xtream mal construida: %q", ch.URL)
	}
	if n := verifyOutput(t, out); n != 1 {
		t.Errorf("entradas: %d", n)
	}

	// Seguridad: ni la contraseña ni un valor de query sensible aparecen en el journal.
	dirs, _ := os.ReadDir(cfg.Journal.Dir)
	for _, d := range dirs {
		raw, _ := os.ReadFile(filepath.Join(cfg.Journal.Dir, d.Name(), "events.jsonl"))
		if strings.Contains(string(raw), pass) {
			t.Fatalf("la contraseña Xtream quedó registrada en el journal")
		}
	}
}

// Flujo G — guía XMLTV: un canal con tvg-id presente en la guía no genera advertencia
// de EPG; un canal sin coincidencia sí. Las advertencias metadata nunca rebajan el
// estado ni impiden la exportación por defecto.
func TestFlowG_XMLTVMetadataWarnings(t *testing.T) {
	dir := t.TempDir()
	makeHLSTS(t, dir, 6)
	srv := serveDir(t, dir)

	guide := writeFile(t, t.TempDir(), "guia.xml",
		`<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="c1"><display-name>Canal Uno</display-name></channel>
  <programme start="20261213000000 +0000" stop="20261213235900 +0000" channel="c1">
    <title>Documental</title>
  </programme>
</tv>`)

	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n"+
			"#EXTINF:-1 tvg-id=\"c1\" tvg-name=\"Canal Uno\" tvg-logo=\"http://x/logo.png\" group-title=\"Docs\",Canal Uno\n"+
			srv.URL+"/index.m3u8\n"+
			"#EXTINF:-1,Nombre distinto sin tvg-id\n"+
			srv.URL+"/index.m3u8?alt=2\n")

	cfg := testConfig(t)
	cfgPath := configFile(t, cfg)
	code, stderr, out := scan(t, cfgPath, "--input", list, "--epg", guide)
	if code != 0 {
		dumpJournal(t, cfg.Journal.Dir)
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}

	// D5 por defecto: los dos canales son funcionales y se exportan; las advertencias
	// metadata no rebajan el estado.
	pl := parsePlaylist(t, out)
	if len(pl.Channels) != 2 {
		t.Fatalf("canales exportados: %d (%v)", len(pl.Channels), stateText(pl))
	}
	summary := journalSummary(t, cfg.Journal.Dir)
	states, _ := summary["states"].(map[string]any)
	if states["functional"] == nil && states["functional_with_warnings"] == nil {
		t.Fatalf("el journal debe registrar canales funcionales: %#v", summary["states"])
	}
	if states["unstable"] != nil || states["indeterminate"] != nil {
		t.Errorf("advertencias metadata no deben rebajar el estado: %#v", summary["states"])
	}
	warns, _ := summary["warnings"].(map[string]any)
	if warns["meta.no_epg_match"] == nil {
		t.Errorf("se esperaba meta.no_epg_match para el canal sin coincidencia: %#v", warns)
	}
}
