package contract

import (
	"strings"
	"testing"
)

func TestStatesAreNine(t *testing.T) {
	want := []string{
		"functional", "functional_with_warnings", "unstable", "unavailable",
		"auth_error", "format_error", "network_error", "incompatible", "indeterminate",
	}
	if len(want) != 9 {
		t.Fatalf("el contrato declara %d estados, se esperaban 9", len(want))
	}
	for i, w := range want {
		s := State(i + 1)
		if s.String() != w {
			t.Errorf("State(%d).String() = %q, se esperaba %q", i+1, s.String(), w)
		}
	}
	if State(0).String() != "state(0)" {
		t.Errorf("estado inválido no reportado: %q", State(0).String())
	}
}

func TestLevelLadder(t *testing.T) {
	if LevelNone != 0 || LevelAdvance != 6 {
		t.Fatalf("la escalera cambió: none=%d advance=%d", LevelNone, LevelAdvance)
	}
	if LevelAdvance.String() != "advance" || LevelProbe.String() != "probe" {
		t.Errorf("tokens de nivel inesperados: %q %q", LevelProbe.String(), LevelAdvance.String())
	}
}

func TestKindTokens(t *testing.T) {
	cases := map[Kind]string{
		KindUnknown: "unknown", KindPlaylistM3U: "playlist_m3u", KindHLSMaster: "hls_master",
		KindHLSMedia: "hls_media", KindDASHManifest: "dash_manifest", KindMPEGTS: "mpegts",
		KindXMLTV: "xmltv", KindDirectStream: "direct_stream", KindXtreamCatalog: "xtream_catalog",
	}
	for k, want := range cases {
		if k.String() != want {
			t.Errorf("%d.String() = %q, se esperaba %q", k, k.String(), want)
		}
	}
	if !KindPlaylistM3U.IsPlaylist() || KindHLSMaster.IsPlaylist() || KindXMLTV.IsPlaylist() {
		t.Error("IsPlaylist mal clasificado")
	}
}

func TestRedactDeniesByDefault(t *testing.T) {
	in := "https://user:pass@example.com:8080/live/secret/segment.ts?token=abc123&id=deadbeef&plain=1#frag"
	got := Redact(in)
	if strings.Contains(got, "pass") || strings.Contains(got, "abc123") || strings.Contains(got, "deadbeef") {
		t.Fatalf("la redacción filtró un secreto: %s", got)
	}
	if strings.Contains(got, "user") {
		t.Fatalf("la redacción filtró el usuario: %s", got)
	}
	if !strings.Contains(got, "example.com:8080") {
		t.Fatalf("el host debe conservarse: %s", got)
	}
	if !strings.Contains(got, "token=***") || !strings.Contains(got, "id=***") {
		t.Fatalf("todas las claves de query se conservan con valor oculto: %s", got)
	}
	if !strings.Contains(got, "/***/***/segment.ts") {
		t.Fatalf("solo el último segmento inocuo se conserva: %s", got)
	}
	if !strings.HasSuffix(got, "#***") {
		t.Fatalf("el fragmento debe ocultarse: %s", got)
	}
}

func TestRedactHidesTokenLikeLastSegment(t *testing.T) {
	in := "https://cdn.example.com/live/0123456789abcdef0123456789abcdef/index.m3u8"
	got := Redact(in)
	if strings.Contains(got, "0123456789abcdef") {
		t.Fatalf("secuencia larga hex no debe conservarse: %s", got)
	}
	if !strings.Contains(got, "index.m3u8") {
		t.Fatalf("un último segmento inocuo se conserva: %s", got)
	}
}

func TestRedactNonHTTP(t *testing.T) {
	if got := Redact("ftp://example.com/x"); !strings.Contains(got, "***") {
		t.Errorf("esquema no HTTP debe redactarse: %s", got)
	}
	if got := Redact("no-es-una-url"); got != "***" {
		t.Errorf("referencia sin esquema debe redactarse: %s", got)
	}
}

func TestFingerprintIsStableAndExact(t *testing.T) {
	a := Fingerprint("https://h/p?x=1")
	b := Fingerprint("https://h/p?x=1")
	c := Fingerprint("https://h/p?x=2")
	if a != b || a == c || len(a) != 64 {
		t.Fatalf("huella inestable: %s %s %s", a, b, c)
	}
}

func TestChannelAttrPreservesOrder(t *testing.T) {
	ch := Channel{Attrs: []Attribute{
		{Key: "tvg-id", Value: "uno"},
		{Key: "tvg-id", Value: "dos"},
	}}
	if v, ok := ch.Attr("tvg-id"); !ok || v != "uno" {
		t.Fatalf("Attr debe devolver el primer valor: %q %v", v, ok)
	}
	if _, ok := ch.Attr("group-title"); ok {
		t.Fatal("Attr no debe inventar atributos")
	}
}

func TestAdvanceSatisfies(t *testing.T) {
	ok := Advance{Units: 2, MediaStart: 0, MediaEnd: 2e9, Gaps: 0}
	if !ok.Satisfies(2, 1e9, 2e9) {
		t.Error("dos unidades con 2 s de avance deben satisfacer L5")
	}
	if (Advance{Units: 1, MediaEnd: 2e9}).Satisfies(2, 1e9, 2e9) {
		t.Error("una sola unidad no demuestra avance")
	}
	if (Advance{Units: 2, MediaEnd: 500e6}).Satisfies(2, 1e9, 2e9) {
		t.Error("medio segundo no alcanza el mínimo de 1 s")
	}
	if (Advance{Units: 3, MediaEnd: 3e9, Gaps: 1}).Satisfies(2, 1e9, 2e9) {
		t.Error("un gap no explicado impide el éxito")
	}
	cont := Advance{Continuous: true, Wall: 3e9, MediaEnd: 2e9}
	if !cont.Satisfies(2, 1e9, 2e9) {
		t.Error("una fuente continua con ventana y avance debe satisfacer L5")
	}
	if (Advance{Continuous: true, Wall: 1e9, MediaEnd: 2e9}).Satisfies(2, 1e9, 2e9) {
		t.Error("una fuente continua con ventana corta no alcanza L5")
	}
	// Regresión CRÍTICO-1: un gap no explicado impide L5 también en flujo continuo.
	if (Advance{Continuous: true, Wall: 3e9, MediaEnd: 2e9, Gaps: 1}).Satisfies(2, 1e9, 2e9) {
		t.Error("un flujo continuo con gap no explicado no debe satisfacer L5")
	}
}

func TestErrorImplementsError(t *testing.T) {
	e := &Error{Class: ClassTimeout, Op: "fetch", Code: "net.timeout", Retryable: true}
	if !strings.Contains(e.Error(), "timeout") || !strings.Contains(e.Error(), "fetch") {
		t.Fatalf("formato inesperado: %s", e.Error())
	}
	var nilErr *Error
	if nilErr.Error() != "<nil>" {
		t.Fatalf("error nil inesperado: %s", nilErr.Error())
	}
}
