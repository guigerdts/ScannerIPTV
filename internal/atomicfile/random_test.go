package atomicfile

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// errReader siempre falla, para simular un crypto/rand inutilizable.
type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

func TestRandomHexFromNormal(t *testing.T) {
	got, err := RandomHexFrom(bytes.NewReader([]byte{0x01, 0x02, 0x03}), 3)
	if err != nil {
		t.Fatalf("RandomHexFrom: %v", err)
	}
	if got != "010203" {
		t.Errorf("RandomHexFrom = %q, se esperaba 010203", got)
	}
}

func TestRandomHexFromPropagatesReadError(t *testing.T) {
	sentinel := errors.New("entropía agotada")
	if _, err := RandomHexFrom(errReader{err: sentinel}, 4); !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, se esperaba el error de la fuente", err)
	}
}

// Una lectura incompleta (menos bytes que n) es un error, nunca un identificador
// truncado o rellenado con ceros.
func TestRandomHexFromShortRead(t *testing.T) {
	cases := []struct {
		name string
		src  []byte
	}{
		{"dos de cuatro", []byte{1, 2}},
		{"vacío", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := RandomHexFrom(bytes.NewReader(c.src), 4)
			if err == nil {
				t.Fatalf("se esperaba error por lectura corta, se obtuvo %q", got)
			}
			if got != "" {
				t.Errorf("no debe devolverse identificador parcial: %q", got)
			}
		})
	}
}

func TestRandomHexFromRejectsNonPositiveLength(t *testing.T) {
	for _, n := range []int{0, -1, -8} {
		if got, err := RandomHexFrom(strings.NewReader("xx"), n); err == nil {
			t.Errorf("n=%d: se esperaba error, se obtuvo %q", n, got)
		}
	}
}

// Sin fallback constante: ante fallo de la fuente no se devuelve ningún valor.
func TestRandomHexNoConstantFallback(t *testing.T) {
	got, err := RandomHexFrom(errReader{err: errors.New("boom")}, 3)
	if err == nil {
		t.Fatalf("se esperaba error, se obtuvo %q", got)
	}
	if got != "" {
		t.Errorf("no debe devolverse un valor constante: %q", got)
	}
}

func TestRandomHexDistinctIDs(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 8; i++ {
		id, err := RandomHex(8)
		if err != nil {
			t.Fatalf("RandomHex: %v", err)
		}
		if len(id) != 16 {
			t.Fatalf("longitud inesperada: %q", id)
		}
		if seen[id] {
			t.Fatalf("identificador repetido: %q", id)
		}
		seen[id] = true
	}
}
