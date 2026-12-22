package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/discovery"
)

// T4.3 / P-DEF16: reference_limit aparece en la salida CLI del descubrimiento.
func TestDiscoverReportsReferenceLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		var b strings.Builder
		b.WriteString("<html><body>")
		for i := 0; i < 520; i++ {
			fmt.Fprintf(&b, `<a href="/r%d.html">r</a>`, i)
		}
		b.WriteString("</body></html>")
		_, _ = w.Write([]byte(b.String()))
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "cfg.json")
	body := fmt.Sprintf(`{"discovery":{"providers":["github"],"seeds":["iptv"],"state_dir":%q,"max_depth":0,"max_documents":1}}`,
		filepath.ToSlash(filepath.Join(dir, "state")))
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	stub := &stubProvider{id: "github", status: discovery.StatusEnabled, page: discovery.ResultPage{
		Candidates: []discovery.Candidate{{URL: srv.URL + "/index.html", Title: "indice"}},
	}}
	code, stderr := runDiscoverCLI(t, factory(stub), "", "discover", "--config", cfgPath,
		"--out", filepath.Join(dir, "report.json"))
	if code != 0 {
		t.Fatalf("exit=%d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "reference_limit=") {
		t.Fatalf("sin reference_limit en CLI: %q", stderr)
	}
}
