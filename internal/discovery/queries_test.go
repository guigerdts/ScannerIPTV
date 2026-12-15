package discovery

import (
	"reflect"
	"strings"
	"testing"
)

// T-QRY-01: sin semillas el motor genera variantes deterministas y acotadas.
func TestGenerateQueriesFromDefaults(t *testing.T) {
	a := GenerateQueries(nil, 0)
	b := GenerateQueries(nil, 0)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("generación no determinista:\n%v\n%v", a, b)
	}
	if len(a) == 0 || len(a) > DefaultQueryLimit {
		t.Fatalf("consultas = %d", len(a))
	}
	if a[0] != "iptv" {
		t.Fatalf("primera consulta = %q", a[0])
	}
	joined := strings.Join(a, "\n")
	for _, want := range []string{"iptv", "iptv m3u", "iptv m3u8", "iptv playlist"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("falta variante %q en:\n%s", want, joined)
		}
	}
	seen := map[string]bool{}
	for _, q := range a {
		if seen[q] {
			t.Fatalf("consulta duplicada %q", q)
		}
		seen[q] = true
	}
}

// T-QRY-02: las semillas explícitas se usan literalmente, en orden y sin expandir.
func TestGenerateQueriesUsesExplicitSeedsLiterally(t *testing.T) {
	got := GenerateQueries([]string{" iptv m3u ", "iptv m3u", "", "xtream"}, 0)
	want := []string{"iptv m3u", "xtream"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("consultas = %#v, se esperaba %#v", got, want)
	}
}

// T-QRY-03: el límite se respeta y nunca es cero.
func TestGenerateQueriesRespectsLimit(t *testing.T) {
	if got := GenerateQueries(nil, 3); len(got) != 3 {
		t.Fatalf("límite 3: %d", len(got))
	}
	if got := GenerateQueries(nil, -5); len(got) != 1 {
		t.Fatalf("límite no positivo debe ser 1: %d", len(got))
	}
}
