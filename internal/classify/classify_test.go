package classify

import (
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

func TestExportWithRightsIsIndependentAxis(t *testing.T) {
	p := New(Options{IncludeWarnings: true})
	if !p.ExportWithRights(contract.StateFunctional, contract.RightsRecord{State: contract.RightsNotApplicable}) {
		t.Fatal("D5 funcional + manual debe exportarse")
	}
	for _, st := range []contract.RightsState{
		contract.RightsPermissionUnknown,
		contract.RightsRestricted,
		contract.RightsProhibited,
	} {
		if p.ExportWithRights(contract.StateFunctional, contract.RightsRecord{State: st}) {
			t.Errorf("%s no puede exportarse aunque el canal sea funcional", st)
		}
	}
	// El estado técnico no se altera por derechos: D5 sigue decidiendo capacidad.
	if p.ExportWithRights(contract.StateUnavailable, contract.RightsRecord{State: contract.RightsNotApplicable}) {
		t.Fatal("un canal no funcional no se exporta aunque tenga permiso")
	}
	decl := contract.RightsRecord{
		State: contract.RightsLicenseDeclared, License: "CC-BY-4.0",
		Evidence: []string{"doc"}, Date: "2026-12-15", Scope: "M3U",
	}
	if !p.ExportWithRights(contract.StateFunctionalWithWarnings, decl) {
		t.Fatal("licencia declarada + include-warnings debe exportarse")
	}
}
