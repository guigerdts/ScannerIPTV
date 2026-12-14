package w3u

import (
	"testing"

	"scanneriptv/internal/contract"
)

func TestCurrentRequirementStaysOpen(t *testing.T) {
	st := Current()
	if st.Requirement != StatePending {
		t.Fatalf("estado %s", st.Requirement)
	}
	if st.ClosesA4 {
		t.Fatal("W3U no puede cerrar A4 sin especificación")
	}
	if st.Reason == "" || st.Evidence == "" {
		t.Fatal("falta justificación trazable")
	}
}

func TestUnsupportedErrorIsUnsupported(t *testing.T) {
	ce := UnsupportedError()
	if ce.Class != contract.ClassUnsupported {
		t.Fatalf("clase %s", ce.Class)
	}
	if ce.Code != "w3u.unsupported" {
		t.Fatalf("código %s", ce.Code)
	}
	if ce.Retryable {
		t.Fatal("no reintentable")
	}
}

func TestDetectRequiresDeclaredKey(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{`{"w3u":{"channels":[]}}`, true},
		{`{"lista":{"w3u":1}}`, true},
		{`{"hola":1}`, false},
		{`#EXTM3U`, false},
		{``, false},
	}
	for _, tc := range cases {
		if got := Detect([]byte(tc.in)); got != tc.want {
			t.Errorf("Detect(%q) = %v", tc.in, got)
		}
	}
}
