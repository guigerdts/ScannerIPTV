package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// TestStabilityManifestBecomesUnstable demuestra la ventana de estabilidad sobre un
// manifiesto: la primera lectura alcanza L5, pero al repetirla el proveedor falla. El
// canal debe quedar INESTABLE, no conservar el veredicto funcional (doc 02 §5).
func TestStabilityManifestBecomesUnstable(t *testing.T) {
	dir := t.TempDir()
	makeHLSTS(t, dir, 6)
	media, err := os.ReadFile(filepath.Join(dir, "index.m3u8"))
	if err != nil {
		t.Fatal(err)
	}

	var manifestHits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&manifestHits, 1) == 1 {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write(media)
			return
		}
		http.Error(w, "proveedor caído", http.StatusInternalServerError)
	})
	mux.Handle("/", http.FileServer(http.Dir(dir)))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := testConfig(t)
	cfgPath := configFile(t, cfg)
	list := "#EXTINF:-1,estable\n" + srv.URL + "/index.m3u8\n"
	code, stderr, published, states := runSingle(t, cfgPath, cfg.Journal.Dir, list)
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1 (inestable no se exporta)\n%s", code, stderr)
	}
	if published {
		t.Fatal("un canal inestable no debe publicarse")
	}
	if states["unstable"] == nil {
		t.Fatalf("se esperaba unstable, journal: %#v\nstderr:\n%s", states, stderr)
	}
	if states["functional"] != nil || states["functional_with_warnings"] != nil {
		t.Fatalf("no debe conservarse el veredicto funcional: %#v", states)
	}
}
