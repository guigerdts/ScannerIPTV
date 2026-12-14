package e2e

import (
	"os"
	"strings"
	"testing"
)

// TestFlowW3UUnsupported demuestra que un documento W3U se rechaza con precisión como
// formato no soportado (requisito pendiente), nunca como un canal muerto ni exportable.
func TestFlowW3UUnsupported(t *testing.T) {
	src := writeFile(t, t.TempDir(), "portal.w3u", `{"w3u":{"channels":[]}}`)
	cfg := testConfig(t)
	code, stderr, out := scan(t, configFile(t, cfg), "--input", src)
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1\n%s", code, stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatalf("W3U no soportado no debe producir artefacto")
	}
	if !strings.Contains(stderr, "w3u.unsupported") || !strings.Contains(stderr, "no soportada") {
		t.Fatalf("el rechazo debe nombrar W3U con precisión:\n%s", stderr)
	}
}
