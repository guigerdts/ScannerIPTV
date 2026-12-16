package w3u

import (
	"strings"
	"testing"

	"scanneriptv/internal/contract"
)

func TestCurrentReportsUnsupportedFormat(t *testing.T) {
	st := Current()
	if st.Format != FormatUnsupported {
		t.Fatalf("estado %s", st.Format)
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

func TestCurrentReportsUnsupportedFormatNoGate(t *testing.T) {
	st := Current()
	joined := strings.ToLower(st.Reason + " " + st.Evidence)
	if !strings.Contains(joined, "formato no soportado") {
		t.Fatalf("el motivo debe clasificar W3U como formato no soportado: %q", joined)
	}
	if strings.Contains(joined, "requisito pendiente") {
		t.Fatalf("W3U no debe seguir presentado como requisito pendiente: %q", joined)
	}
}
