package contract

import (
	"strings"
	"testing"
)

func TestRightsStatesClosedAndAllowsRedistribution(t *testing.T) {
	cases := []struct {
		state RightsState
		valid bool
		allow bool
	}{
		{RightsAuthorized, true, true},
		{RightsLicenseDeclared, true, true},
		{RightsPermissionUnknown, true, false},
		{RightsRestricted, true, false},
		{RightsProhibited, true, false},
		{RightsNotApplicable, true, true},
		{RightsState("metido"), false, false},
		{RightsState(""), false, false},
	}
	for _, tc := range cases {
		if got := tc.state.Valid(); got != tc.valid {
			t.Errorf("%q.Valid() = %v, quiero %v", tc.state, got, tc.valid)
		}
		if got := tc.state.AllowsRedistribution(); got != tc.allow {
			t.Errorf("%q.AllowsRedistribution() = %v, quiero %v", tc.state, got, tc.allow)
		}
	}
}

func TestRightsValidateRequiresCompleteDeclaration(t *testing.T) {
	valid := []RightsRecord{
		{State: RightsAuthorized, Evidence: []string{"doc"}, Date: "2026-12-15", Scope: "M3U"},
		{State: RightsLicenseDeclared, License: "CC-BY-4.0", Evidence: []string{"doc"}, Date: "2026-12-15", Scope: "M3U"},
		{State: RightsRestricted},
		{State: RightsProhibited},
		{State: RightsPermissionUnknown},
		{State: RightsNotApplicable},
	}
	for i, r := range valid {
		if err := r.Validate(); err != nil {
			t.Errorf("caso %d (%s) debía ser válido: %v", i, r.State, err)
		}
	}

	invalid := []RightsRecord{
		{}, // sin estado
		{State: RightsState("inventado")},
		{State: RightsAuthorized, Date: "2026-12-15", Scope: "M3U"},                                   // sin evidencia
		{State: RightsAuthorized, Evidence: []string{" "}, Date: "2026-12-15", Scope: "M3U"},          // evidencia vacía
		{State: RightsAuthorized, Evidence: []string{"doc"}, Scope: "M3U"},                            // sin fecha
		{State: RightsAuthorized, Evidence: []string{"doc"}, Date: "2026-12-15"},                      // sin alcance
		{State: RightsLicenseDeclared, Evidence: []string{"doc"}, Date: "2026-12-15", Scope: "M3U"},   // sin licencia
		{State: RightsLicenseDeclared, License: "MIT", Date: "2026-12-15", Scope: "M3U"},              // sin evidencia
		{State: RightsLicenseDeclared, License: "MIT", Evidence: []string{"doc"}, Scope: "M3U"},       // sin fecha
		{State: RightsLicenseDeclared, License: "MIT", Evidence: []string{"doc"}, Date: "2026-12-15"}, // sin alcance
	}
	for i, r := range invalid {
		if err := r.Validate(); err == nil {
			t.Errorf("caso inválido %d (%#v) debía rechazarse", i, r)
		}
		if r.AllowsRedistribution() {
			t.Errorf("registro inválido %d no puede permitir redistribución", i)
		}
	}
}

func TestResolveRightsNeverInfersAuthorization(t *testing.T) {
	// Fuente descubierta sin declaración: falla cerrado.
	got := ResolveRights(RightsRecord{}, "https://example.test/list.m3u", SourceDiscovered)
	if got.State != RightsPermissionUnknown || got.AllowsRedistribution() {
		t.Fatalf("descubierta sin declaración = %#v", got)
	}
	// Entrada manual sin declaración: modo manual preservado.
	for _, kind := range []SourceKind{SourceFile, SourceHTTP, SourceDirect, SourceXtream} {
		got := ResolveRights(RightsRecord{}, "entrada", kind)
		if got.State != RightsNotApplicable || !got.AllowsRedistribution() {
			t.Fatalf("manual %s sin declaración = %#v", kind, got)
		}
	}
	// Declaración inválida no se convierte en permiso.
	bad := ResolveRights(RightsRecord{State: RightsAuthorized}, "https://example.test", SourceDiscovered)
	if bad.State != RightsPermissionUnknown || bad.AllowsRedistribution() {
		t.Fatalf("declaración inválida = %#v", bad)
	}
	if len(bad.Restrictions) == 0 || !strings.Contains(bad.Restrictions[0], "evidencia") {
		t.Fatalf("la restricción debe explicar el rechazo: %#v", bad)
	}
	// not_applicable no sirve para saltar la compuerta descubierta.
	na := ResolveRights(RightsRecord{State: RightsNotApplicable}, "https://example.test", SourceDiscovered)
	if na.State != RightsPermissionUnknown || na.AllowsRedistribution() {
		t.Fatalf("not_applicable en descubierta = %#v", na)
	}
	// Declaración completa y válida se conserva.
	decl := RightsRecord{
		State: RightsLicenseDeclared, License: "CC-BY-4.0",
		Evidence: []string{"https://example.test/licencia"},
		Date:     "2026-12-15", Scope: "redistribución del M3U",
	}
	ok := ResolveRights(decl, "https://example.test/list.m3u", SourceDiscovered)
	if ok.State != RightsLicenseDeclared || !ok.AllowsRedistribution() {
		t.Fatalf("declaración válida = %#v", ok)
	}
	if ok.Source != "https://example.test/list.m3u" {
		t.Fatalf("Source debía completarse: %q", ok.Source)
	}
}

func TestRedactURLInRedactsAllURLsRegardlessOfOrder(t *testing.T) {
	in := "ver https://a.test/x?token=SECRET1 y http://b.test/y?k=SECRET2 y otra https://c.test/priv/SECRET3/final.txt"
	out := redactURLIn(in)
	for _, secret := range []string{"SECRET1", "SECRET2", "SECRET3"} {
		if strings.Contains(out, secret) {
			t.Fatalf("quedó en claro %q en %q", secret, out)
		}
	}
	if !strings.Contains(out, "ver ") || !strings.Contains(out, " y ") {
		t.Fatalf("se perdió texto no URL: %q", out)
	}
}

func TestRightsRedactedHidesSecrets(t *testing.T) {
	r := RightsRecord{
		State:  RightsAuthorized,
		Source: "https://example.test/list.m3u?token=SECRET",
		Evidence: []string{
			"evidencia en https://example.test/permiso?user=u&pass=SECRET2#frag",
			"documento local",
		},
		License:      "CC-BY-4.0",
		Date:         "2026-12-15",
		Scope:        "redistribución M3U",
		Restrictions: []string{"no aplicar a https://example.test/SECRET3/x/list.m3u"},
	}
	out := r.Redacted()
	joined := out.Source + " " + strings.Join(out.Evidence, " ") + " " + strings.Join(out.Restrictions, " ")
	for _, secret := range []string{"SECRET", "SECRET2", "SECRET3", "user=u", "pass=SECRET2", "frag"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("Redacted filtró %q: %s", secret, joined)
		}
	}
	if out.License != r.License || out.Date != r.Date || out.Scope != r.Scope {
		t.Fatalf("los metadatos no URL se conservan sin cambios: %#v", out)
	}
	if r.Evidence[0] == out.Evidence[0] {
		t.Fatal("la copia redactada no debe mutar el original")
	}
}
