package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// eventsOf devuelve el contenido de events.jsonl de la única corrida del journal.
func eventsOf(t *testing.T, base string) string {
	t.Helper()
	return readFile(t, filepath.Join(journalDir(t, base), "events.jsonl"))
}

// TestSecurityRedirectToPrivateIPBlocked demuestra que una redirección hacia una IP
// interna se bloquea en el dial (barrera SSRF) y el canal no se exporta. Se usa una IP
// literal privada para que la guarda decida sin depender de DNS ni de la red.
func TestSecurityRedirectToPrivateIPBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.1/x.ts", http.StatusFound)
	}))
	defer srv.Close()

	cfg := testConfig(t)
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Redirigido\n"+srv.URL+"/redir\n")
	code, stderr, out := scan(t, configFile(t, cfg), "--input", list)
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1\n%s", code, stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatalf("un destino privado bloqueado no debe publicarse")
	}
	summary := journalSummary(t, cfg.Journal.Dir)
	states, _ := summary["states"].(map[string]any)
	if states["incompatible"] == nil {
		t.Fatalf("la redirección privada debe clasificarse incompatible (bloqueada): %#v\n%s", states, stderr)
	}
	if strings.Contains(eventsOf(t, cfg.Journal.Dir), "10.0.0.1") {
		t.Errorf("la IP interna redirigida no debe quedar registrada en el journal")
	}
}

// TestSecurityHLSVariantPrivateIPBlocked demuestra que una variante HLS apuntada a una
// IP interna no se descarga ni puede producir un estado funcional.
func TestSecurityHLSVariantPrivateIPBlocked(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "master.m3u8",
		"#EXTM3U\n#EXT-X-VERSION:3\n"+
			"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=64x64,CODECS=\"mp2v,mp2a\"\n"+
			"http://10.0.0.1/privada.m3u8\n")
	srv := serveDir(t, dir)

	cfg := testConfig(t)
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Variante privada\n"+srv.URL+"/master.m3u8\n")
	code, stderr, out := scan(t, configFile(t, cfg), "--input", list)
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1\n%s", code, stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatalf("una variante privada bloqueada no debe exportarse")
	}
	states, _ := journalSummary(t, cfg.Journal.Dir)["states"].(map[string]any)
	if states["functional"] != nil || states["functional_with_warnings"] != nil {
		t.Fatalf("una variante inaccesible nunca puede ser funcional: %#v", states)
	}
}

// TestSecurityDASHSegmentPrivateIPBlocked demuestra que init y segmentos DASH apuntados
// a una IP interna se bloquean y el canal no se exporta.
func TestSecurityDASHSegmentPrivateIPBlocked(t *testing.T) {
	dir := t.TempDir()
	mpd := makeDASH(t, dir, 6)
	raw := readFile(t, mpd)
	raw = strings.ReplaceAll(raw, `initialization="init-stream`, `initialization="http://10.0.0.1/init-stream`)
	raw = strings.ReplaceAll(raw, `media="chunk-stream`, `media="http://10.0.0.1/chunk-stream`)
	writeFile(t, dir, "manifest.mpd", raw)
	srv := serveDir(t, dir)

	cfg := testConfig(t)
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,DASH privado\n"+srv.URL+"/manifest.mpd\n")
	code, stderr, out := scan(t, configFile(t, cfg), "--input", list)
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1\n%s", code, stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatalf("un DASH con segmentos privados bloqueados no debe exportarse")
	}
	states, _ := journalSummary(t, cfg.Journal.Dir)["states"].(map[string]any)
	if states["functional"] != nil || states["functional_with_warnings"] != nil {
		t.Fatalf("un DASH con segmentos bloqueados nunca puede ser funcional: %#v", states)
	}
}

// TestSecurityJournalURLRedaction demuestra que el journal oculta userinfo, query y
// segmentos de ruta sensibles, aunque el artefacto de salida conserve la URL completa.
func TestSecurityJournalURLRedaction(t *testing.T) {
	base := t.TempDir()
	private := filepath.Join(base, "private", "secret")
	if err := os.MkdirAll(private, 0o755); err != nil {
		t.Fatal(err)
	}
	makeHLSTS(t, private, 6)
	srv := serveDir(t, base)

	full := srv.URL + "/private/secret/index.m3u8?token=SECRET123&user=alice"
	cfg := testConfig(t)
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Con secretos\n"+full+"\n")
	code, stderr, out := scan(t, configFile(t, cfg), "--input", list)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}

	events := eventsOf(t, cfg.Journal.Dir)
	for _, secret := range []string{"SECRET123", "alice", "/private/", "secret/"} {
		if strings.Contains(events, secret) {
			t.Errorf("el journal filtra %q:\n%s", secret, events)
		}
	}
	if !strings.Contains(events, "token=***") {
		t.Errorf("el journal debe conservar la forma redactada de la query:\n%s", events)
	}

	// El artefacto sí conserva la URL completa: la necesita el reproductor.
	if !strings.Contains(readFile(t, out), full) {
		t.Errorf("la salida debe conservar la URL completa del canal")
	}
}
