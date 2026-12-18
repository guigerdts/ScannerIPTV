package classify

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"scanneriptv/internal/contract"
)

func ev(l contract.Level, ok bool, code string) contract.Evidence {
	return contract.Evidence{Level: l, OK: ok, Code: code}
}

func TestPrecedenceOrder(t *testing.T) {
	p := New(Options{})
	cases := []struct {
		name string
		evs  []contract.Evidence
		ws   []contract.Warning
		err  *contract.Error
		want contract.State
	}{
		{"incompatible gana a auth", []contract.Evidence{ev(contract.LevelTransport, true, CodeDRMDeclared)},
			nil, &contract.Error{Class: contract.ClassAuth, Code: "http.403"}, contract.StateIncompatible},
		{"auth gana a format", nil, nil, &contract.Error{Class: contract.ClassAuth, Code: "http.401"}, contract.StateAuthError},
		{"format gana a red", nil, nil, &contract.Error{Class: contract.ClassFormat, Code: "detect.unknown"}, contract.StateFormatError},
		{"red gana a unavailable", nil, nil, &contract.Error{Class: contract.ClassTimeout, Code: "net.timeout"}, contract.StateNetworkError},
		{"404 persistente", nil, nil, &contract.Error{Class: contract.ClassHTTPStatus, Code: "http.404"}, contract.StateUnavailable},
		{"410 persistente", nil, nil, &contract.Error{Class: contract.ClassHTTPStatus, Code: "http.410"}, contract.StateUnavailable},
		{"limit es format", nil, nil, &contract.Error{Class: contract.ClassLimit, Code: "limit.bytes"}, contract.StateFormatError},
		{"esquema prohibido", []contract.Evidence{ev(contract.LevelNone, false, CodeSchemeRejected)},
			nil, nil, contract.StateIncompatible},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := p.Classify(tc.evs, tc.ws, tc.err)
			if got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}

func TestL4AloneIsIndeterminate(t *testing.T) {
	p := New(Options{})
	got, level := p.Classify([]contract.Evidence{ev(contract.LevelProbe, true, "probe.ok")}, nil, nil)
	if got != contract.StateIndeterminate {
		t.Fatalf("got %s", got)
	}
	if level != contract.LevelProbe {
		t.Fatalf("nivel %s", level)
	}
}

func TestL5Functional(t *testing.T) {
	p := New(Options{})
	evs := []contract.Evidence{
		ev(contract.LevelProbe, true, "probe.ok"),
		ev(contract.LevelAdvance, true, CodeAdvanceOK),
	}
	got, level := p.Classify(evs, nil, nil)
	if got != contract.StateFunctional || level != contract.LevelAdvance {
		t.Fatalf("got %s %s", got, level)
	}
}

func TestMetadataWarningsNeverDegrade(t *testing.T) {
	p := New(Options{})
	evs := []contract.Evidence{ev(contract.LevelAdvance, true, CodeAdvanceOK)}
	warns := []contract.Warning{
		{Code: contract.MetaNoLogo, Class: contract.WarningMetadata},
		{Code: contract.MetaNoEPGMatch, Class: contract.WarningMetadata},
		{Code: contract.MetaNoGroup, Class: contract.WarningMetadata},
		{Code: contract.MetaNoTvgName, Class: contract.WarningMetadata},
		{Code: contract.MetaDuplicateName, Class: contract.WarningMetadata},
		{Code: contract.MetaDuplicateURL, Class: contract.WarningMetadata},
		{Code: contract.MetaUnusualExt, Class: contract.WarningMetadata},
		{Code: contract.MetaNameMismatch, Class: contract.WarningMetadata},
	}
	got, _ := p.Classify(evs, warns, nil)
	if got != contract.StateFunctional {
		t.Fatalf("metadatos no degradan: %s", got)
	}
	if !p.Export(got) {
		t.Fatal("functional se exporta por defecto")
	}
}

// Los tres nombres exigidos por doc 02 §7 se mantienen como pruebas reales:
// la auditoría DEF-06 exige que toda referencia normativa resuelva a un Test.
func TestMetadataWarningsDoNotAffectState(t *testing.T) {
	p := New(Options{})
	evs := []contract.Evidence{ev(contract.LevelAdvance, true, CodeAdvanceOK)}
	warns := []contract.Warning{
		{Code: contract.MetaNoLogo, Class: contract.WarningMetadata},
		{Code: contract.MetaNoEPGMatch, Class: contract.WarningMetadata},
		{Code: contract.MetaNoGroup, Class: contract.WarningMetadata},
		{Code: contract.MetaNoTvgName, Class: contract.WarningMetadata},
		{Code: contract.MetaDuplicateName, Class: contract.WarningMetadata},
		{Code: contract.MetaDuplicateURL, Class: contract.WarningMetadata},
		{Code: contract.MetaUnusualExt, Class: contract.WarningMetadata},
		{Code: contract.MetaNameMismatch, Class: contract.WarningMetadata},
	}
	got, _ := p.Classify(evs, warns, nil)
	if got != contract.StateFunctional || !p.Export(got) {
		t.Fatalf("los metadatos no degradan ni impiden exportar: %s", got)
	}
}

func TestFunctionalRequiresAdvance(t *testing.T) {
	p := New(Options{})
	for _, tc := range []struct {
		name string
		evs  []contract.Evidence
	}{
		{"solo L4", []contract.Evidence{ev(contract.LevelProbe, true, "probe.ok")}},
		{"L5 insuficiente", []contract.Evidence{
			ev(contract.LevelProbe, true, "probe.ok"),
			ev(contract.LevelAdvance, false, CodeAdvanceInsuffic),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := p.Classify(tc.evs, nil, nil); got != contract.StateIndeterminate {
				t.Fatalf("sin L5 el estado es indeterminate: %s", got)
			}
		})
	}
}

// El código eliminado no puede reaparecer en fuentes Go. El literal se arma en
// tiempo de ejecución para que la propia prueba no produzca un falso positivo.
func TestWindowShortRemoved(t *testing.T) {
	code := []byte("play." + "window_short")
	for _, root := range []string{"..", "../../cmd"} {
		if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || filepath.Ext(path) != ".go" {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.Contains(b, code) {
				t.Errorf("%s contiene el código eliminado", path)
			}
			return nil
		}); err != nil {
			t.Fatalf("raíl %s: %v", root, err)
		}
	}
}

func TestPlaybackWarningAndExportMatrix(t *testing.T) {
	evs := []contract.Evidence{ev(contract.LevelAdvance, true, CodeAdvanceOK)}
	warns := []contract.Warning{{Code: contract.PlaySlowStart, Class: contract.WarningPlayback}}
	def := New(Options{})
	got, _ := def.Classify(evs, warns, nil)
	if got != contract.StateFunctionalWithWarnings {
		t.Fatalf("got %s", got)
	}
	if def.Export(got) {
		t.Fatal("con advertencias no se exporta por defecto")
	}
	inc := New(Options{IncludeWarnings: true})
	if inc.Export(got) != true {
		t.Fatal("--include-warnings debe exportarlo")
	}
	strict := New(Options{IncludeWarnings: true, Strict: true})
	if strict.Export(got) {
		t.Fatal("--strict anula include_warnings")
	}
}

func TestUnstableRequiresEvidence(t *testing.T) {
	p := New(Options{})
	evs := []contract.Evidence{
		ev(contract.LevelAdvance, true, CodeAdvanceOK),
		ev(contract.LevelAdvance, false, CodeStabilityFailed),
	}
	if got, _ := p.Classify(evs, nil, nil); got != contract.StateUnstable {
		t.Fatalf("got %s", got)
	}
}

func TestAdvanceFailureIsIndeterminate(t *testing.T) {
	p := New(Options{})
	evs := []contract.Evidence{
		ev(contract.LevelProbe, true, "probe.ok"),
		ev(contract.LevelAdvance, false, CodeAdvanceInsuffic),
	}
	if got, _ := p.Classify(evs, nil, nil); got != contract.StateIndeterminate {
		t.Fatalf("got %s", got)
	}
}

func TestNonRetryableHTTPIsFormat(t *testing.T) {
	p := New(Options{})
	for _, code := range []string{"http.400", "http.418"} {
		got, _ := p.Classify(nil, nil, &contract.Error{Class: contract.ClassHTTPStatus, Code: code})
		if got != contract.StateFormatError {
			t.Errorf("%s: got %s", code, got)
		}
	}
}

func TestExportDependsOnlyOnD5(t *testing.T) {
	p := New(Options{IncludeWarnings: true})
	if !p.Export(contract.StateFunctional) {
		t.Fatal("D5 funcional debe exportarse")
	}
	if !p.Export(contract.StateFunctionalWithWarnings) {
		t.Fatal("funcional con advertencias + include-warnings debe exportarse")
	}
	for _, st := range []contract.State{
		contract.StateUnstable, contract.StateUnavailable, contract.StateAuthError,
		contract.StateFormatError, contract.StateNetworkError,
		contract.StateIncompatible, contract.StateIndeterminate,
	} {
		if p.Export(st) {
			t.Errorf("%s no se exporta: D5 es la única compuerta", st)
		}
	}
	// --strict anula la exportación de advertencias: D5 vuelve a solo FUNCIONAL.
	strict := New(Options{IncludeWarnings: true, Strict: true})
	if strict.Export(contract.StateFunctionalWithWarnings) {
		t.Fatal("--strict no debe exportar advertencias")
	}
	if !strict.Export(contract.StateFunctional) {
		t.Fatal("--strict conserva FUNCIONAL")
	}
}
