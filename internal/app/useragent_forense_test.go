package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"scanneriptv/internal/discovery"
	"scanneriptv/internal/source"
)

// Regresión GGA: app.Run construía el transporte sin UserAgent y las peticiones
// de validación salían con el literal obsoleto «iptvscan/0.2». Deben usar la
// versión efectiva de la corrida mediante discovery.UserAgent.
func TestRunUsesEffectiveVersionUserAgent(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("User-Agent"))
		mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	dir := t.TempDir()
	list := filepath.Join(dir, "lista.m3u")
	if err := os.WriteFile(list, []byte("#EXTM3U\n#EXTINF:-1,Canal\n"+srv.URL+"/dead.ts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t)
	var stderr strings.Builder
	Run(context.Background(), Options{
		Config: cfg, Inputs: []source.Input{{Ref: list}},
		Output: filepath.Join(dir, "out.m3u"), Version: "0.5.1", Stderr: &stderr,
	})

	mu.Lock()
	got := append([]string(nil), seen...)
	mu.Unlock()
	if len(got) == 0 {
		t.Fatalf("no hubo peticiones de validación; stderr:\n%s", stderr.String())
	}
	want := discovery.UserAgent("0.5.1")
	for _, ua := range got {
		if ua != want {
			t.Fatalf("User-Agent = %q, quiero %q", ua, want)
		}
		if strings.Contains(ua, "0.2") {
			t.Fatalf("User-Agent obsoleto: %q", ua)
		}
	}
}
