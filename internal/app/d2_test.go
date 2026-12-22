package app

import (
	"strings"
	"testing"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// D2: todos los emisores de evidencia producen una duración real medida, no una
// constante. La comprobación se hace sobre el veredicto completo del validador.
func TestValidatorProducesRealEvidenceDuration(t *testing.T) {
	v := runValidate(t, stubFetcher{body: []byte("contenido sin formato")}, "http://example.test/unknown")
	if len(v.Evidence) == 0 {
		t.Fatal("sin evidencia para medir")
	}
	positive := 0
	for _, e := range v.Evidence {
		if e.Dur < 0 {
			t.Fatalf("duración negativa: %#v", e)
		}
		if e.Dur > 0 {
			positive++
		}
	}
	if positive == 0 {
		t.Fatalf("ninguna evidencia con duración real: %#v", v.Evidence)
	}
	// La duración no puede ser una constante: al menos dos observaciones reales
	// difieren entre sí cuando hay más de una.
	if len(v.Evidence) > 1 {
		same := true
		for i := 1; i < len(v.Evidence); i++ {
			if v.Evidence[i].Dur != v.Evidence[0].Dur {
				same = false
				break
			}
		}
		if same {
			t.Fatalf("duraciones constantes (valor ficticio): %#v", v.Evidence)
		}
	}
}

// D5: el validador propaga el detalle real del error de red junto al código
// estable, sin sustituirlo por un estado general.
func TestNetFailKeepsCodeAndDetail(t *testing.T) {
	f := stubFetcher{err: apperr.New(contract.ClassConnect, "fetch", "net.connect", true, "host=interno token=abc")}
	v := runValidate(t, f, "https://example.test/fail")
	found := false
	for _, e := range v.Evidence {
		if e.Code == "net.fail" {
			found = true
			if !strings.Contains(e.Detail, "net.connect") || !strings.Contains(e.Detail, "host=interno") {
				t.Fatalf("detalle descartado: %q", e.Detail)
			}
		}
	}
	if !found {
		t.Fatalf("sin evidencia net.fail: %#v", v.Evidence)
	}
}
