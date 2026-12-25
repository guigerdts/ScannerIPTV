package m3u

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"scanneriptv/internal/contract"
)

func parse(t *testing.T, src string, base string) *contract.Playlist {
	t.Helper()
	pl, err := Parse(strings.NewReader(src), contract.ParseOptions{Base: base})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return pl
}

func TestParseQuotedAttrs(t *testing.T) {
	src := "#EXTM3U\n#EXTINF:-1 tvg-id=\"a,b\" tvg-name=\"Canal, Uno\" group-title=\"News\",Nombre Visible\nhttp://h/1\n"
	pl := parse(t, src, "")
	if len(pl.Channels) != 1 {
		t.Fatalf("entradas: %d", len(pl.Channels))
	}
	ch := pl.Channels[0]
	if ch.Name != "Nombre Visible" {
		t.Errorf("nombre: %q", ch.Name)
	}
	if v, _ := ch.Attr("tvg-name"); v != "Canal, Uno" {
		t.Errorf("atributo con coma: %q", v)
	}
	if v, _ := ch.Attr("group-title"); v != "News" {
		t.Errorf("group-title: %q", v)
	}
}

func TestParseAttrsPreservesOrderAndDuplicates(t *testing.T) {
	attrs := ParseAttrs(`a=1 b="dos" a=3 novalue`)
	want := []contract.Attribute{
		{Key: "a", Value: "1"},
		{Key: "b", Value: "dos"},
		{Key: "a", Value: "3"},
		{Key: "novalue", Value: ""},
	}
	if len(attrs) != len(want) {
		t.Fatalf("got %#v", attrs)
	}
	for i := range want {
		if attrs[i] != want[i] {
			t.Errorf("attr %d: got %#v want %#v", i, attrs[i], want[i])
		}
	}
}

func TestRoundTripEXTINF(t *testing.T) {
	line := "#EXTINF:-1 tvg-id=\"x\" tvg-logo=\"http://l/1.png\",Canal 1"
	src := "#EXTM3U\n" + line + "\nhttp://h/1\n"
	pl := parse(t, src, "")
	if pl.Channels[0].RawEXTINF != line {
		t.Fatalf("RawEXTINF alterado:\n got %q\nwant %q", pl.Channels[0].RawEXTINF, line)
	}
	var out bytes.Buffer
	if err := (Writer{}).Write(context.Background(), &out, pl.Channels); err != nil {
		t.Fatalf("write: %v", err)
	}
	if !strings.Contains(out.String(), line) {
		t.Fatalf("EXTINF no se re-emitió íntegro:\n%s", out.String())
	}
}

func TestRawURLAndEffectiveURL(t *testing.T) {
	src := "#EXTM3U\n#EXTINF:-1,A\nseg/uno.ts\n"
	pl := parse(t, src, "https://h/live/lista.m3u8")
	ch := pl.Channels[0]
	if ch.RawURL != "seg/uno.ts" {
		t.Errorf("RawURL: %q", ch.RawURL)
	}
	if ch.URL != "https://h/live/seg/uno.ts" {
		t.Errorf("URL efectiva: %q", ch.URL)
	}

	abs := "https://cdn/x/a.ts?t=1"
	pl = parse(t, "#EXTM3U\n#EXTINF:-1,A\n"+abs+"\n", "https://h/live/lista.m3u8")
	if pl.Channels[0].URL != abs || pl.Channels[0].RawURL != abs {
		t.Errorf("absoluta alterada: %q %q", pl.Channels[0].RawURL, pl.Channels[0].URL)
	}
}

func TestDirectiveRoundTripAndClasses(t *testing.T) {
	src := "#EXTM3U\n" +
		"#EXTVLCOPT:http-user-agent=Mozilla/5.0\n" +
		"#EXTHTTP:{\"Referer\":\"https://ref/x\",\"X-Api-Key\":\"secreto\"}\n" +
		"#EXTGRP:Deportes\n" +
		"#EXTINF:-1,A\nhttp://h/1\n"
	pl := parse(t, src, "")
	ch := pl.Channels[0]
	if len(ch.Directives) != 3 {
		t.Fatalf("directivas: %d", len(ch.Directives))
	}
	for i, want := range []contract.DirectiveClass{
		contract.DirectiveTransport, contract.DirectiveTransport, contract.DirectiveMetadata,
	} {
		if ch.Directives[i].Class != want {
			t.Errorf("directiva %d clase %v, se esperaba %v", i, ch.Directives[i].Class, want)
		}
	}
	if ch.HTTP.UserAgent != "Mozilla/5.0" {
		t.Errorf("UA no derivado: %q", ch.HTTP.UserAgent)
	}
	if ch.HTTP.Referer != "https://ref/x" {
		t.Errorf("Referer no derivado: %q", ch.HTTP.Referer)
	}
	if len(ch.HTTP.Extra) != 1 || ch.HTTP.Extra[0][0] != "X-Api-Key" {
		t.Errorf("cabecera extra perdida: %#v", ch.HTTP.Extra)
	}

	var out bytes.Buffer
	if err := (Writer{}).Write(context.Background(), &out, pl.Channels); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"#EXTVLCOPT:http-user-agent=Mozilla/5.0",
		"#EXTHTTP:{\"Referer\":\"https://ref/x\",\"X-Api-Key\":\"secreto\"}",
		"#EXTGRP:Deportes",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("falta la directiva %q en:\n%s", want, got)
		}
	}
	// El orden también importa: las directivas van antes de la URL.
	if strings.Index(got, "#EXTGRP") > strings.Index(got, "http://h/1") {
		t.Errorf("directiva después de la URL:\n%s", got)
	}
}

func TestDRMDirectiveNeverExported(t *testing.T) {
	src := "#EXTM3U\n#KODIPROP:inputstream.adaptive.license_key=abc\n#EXTINF:-1,Cifrado\nhttp://h/1\n"
	pl := parse(t, src, "")
	ch := pl.Channels[0]
	if !HasUnsupported(ch) {
		t.Fatal("KODIPROP debe marcar la entrada como no exportable")
	}
	var out bytes.Buffer
	if err := (Writer{}).Write(context.Background(), &out, pl.Channels); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := out.String()
	if strings.Contains(got, "KODIPROP") || strings.Contains(got, "abc") || strings.Contains(got, "http://h/1") {
		t.Fatalf("la entrada con DRM no debe exportarse:\n%s", got)
	}
	if got != "#EXTM3U\n" {
		t.Fatalf("artefacto inesperado:\n%q", got)
	}
}

func TestIncompleteAndOrphanEntriesCounted(t *testing.T) {
	src := "#EXTM3U\n#EXTINF:-1,Sin URL\n#EXTINF:-1,Con URL\nhttp://h/2\nhttp://h/huerfana\n"
	pl := parse(t, src, "")
	if pl.Stats.Entries != 1 || pl.Stats.Skipped != 2 {
		t.Fatalf("stats: %+v", pl.Stats)
	}
	if pl.Channels[0].Name != "Con URL" {
		t.Fatalf("entrada incorrecta: %q", pl.Channels[0].Name)
	}
}

func TestMissingHeaderIsAnError(t *testing.T) {
	_, err := Parse(strings.NewReader("#EXTINF:-1,A\nhttp://h/1\n"), contract.ParseOptions{})
	if err == nil {
		t.Fatal("un archivo sin #EXTM3U no es una lista M3U")
	}
}

func TestCRLFAndBlankLines(t *testing.T) {
	src := "\ufeff#EXTM3U\r\n\r\n#EXTINF:-1,A\r\nhttp://h/1\r\n"
	pl := parse(t, src, "")
	if len(pl.Channels) != 1 || pl.Channels[0].URL != "http://h/1" {
		t.Fatalf("CRLF/BOM: %+v", pl.Channels)
	}
	if strings.Contains(pl.Channels[0].RawEXTINF, "\r") {
		t.Error("RawEXTINF conservó el CR")
	}
}

func TestSeqIsInputOrder(t *testing.T) {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 0; i < 5; i++ {
		b.WriteString("#EXTINF:-1,C\nhttp://h/x\n")
	}
	pl := parse(t, b.String(), "")
	for i, ch := range pl.Channels {
		if ch.Seq != i+1 {
			t.Fatalf("Seq %d en posición %d", ch.Seq, i)
		}
	}
}

func TestWriterOrdersBySeq(t *testing.T) {
	chs := []contract.Channel{
		{Seq: 2, Name: "dos", URL: "http://h/2", RawEXTINF: "#EXTINF:-1,dos"},
		{Seq: 1, Name: "uno", URL: "http://h/1", RawEXTINF: "#EXTINF:-1,uno"},
	}
	var out bytes.Buffer
	if err := (Writer{}).Write(context.Background(), &out, chs); err != nil {
		t.Fatalf("write: %v", err)
	}
	if strings.Index(out.String(), "http://h/1") > strings.Index(out.String(), "http://h/2") {
		t.Fatalf("orden inestable:\n%s", out.String())
	}
}

func TestWriterRequiresURL(t *testing.T) {
	err := (Writer{}).Write(context.Background(), &bytes.Buffer{}, []contract.Channel{{Seq: 1, Name: "x"}})
	if err == nil {
		t.Fatal("un canal sin URL no debe serializarse en silencio")
	}
}

func TestVerifyRejectsBadArtifacts(t *testing.T) {
	if _, err := Verify(strings.NewReader("sin cabecera\n"), true); err == nil {
		t.Error("artefacto sin #EXTM3U debe rechazarse")
	}
	if _, err := Verify(strings.NewReader("#EXTM3U\n"), true); err == nil {
		t.Error("artefacto sin entradas debe rechazarse")
	}
	bad := "#EXTM3U\n#EXTINF:-1,A\nhttp://h/1\nhttp://h/huerfana\n"
	if _, err := Verify(strings.NewReader(bad), true); err == nil {
		t.Error("línea huérfana debe rechazarse en modo estricto")
	}
	good := "#EXTM3U\n#EXTINF:-1,A\nhttp://h/1\n"
	n, err := Verify(strings.NewReader(good), true)
	if err != nil || n != 1 {
		t.Fatalf("artefacto válido rechazado: n=%d err=%v", n, err)
	}
}

func TestParseContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	src := "#EXTM3U\n#EXTINF:-1,A\nhttp://h/1\n"
	if _, err := NewParser().Parse(ctx, strings.NewReader(src), contract.ParseOptions{}, func(contract.Channel) error { return nil }); err == nil {
		t.Fatal("el parser debe respetar la cancelación")
	}
}

func TestHeaderAndTrailerDirectivesPreserved(t *testing.T) {
	src := "#EXTM3U x-tvg-url=\"http://epg/x.xml\"\n#EXTINF:-1,A\nhttp://h/1\n#EXTALIAS:foo\n"
	pl := parse(t, src, "")
	if len(pl.Header) == 0 || len(pl.Trailer) == 0 {
		t.Fatalf("directivas globales perdidas: header=%d trailer=%d", len(pl.Header), len(pl.Trailer))
	}
	if pl.Header[0].Tag != "#EXTM3U" {
		t.Errorf("cabecera inesperada: %+v", pl.Header[0])
	}
}

// Contrato de salida M3U propio: fixture de compatibilidad sintáctica. Verifica que
// el escritor conserva directivas de transporte, atributos, UTF-8 y URLs byte a byte,
// y excluye la entrada con directiva DRM. No depende de ningún reproductor externo
// (ver docs/operatividad/contrato-salida-m3u.md).
func TestOutputContractFixtureRoundTrip(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "contrato-salida.m3u"))
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.Valid(raw) {
		t.Fatal("el fixture debe ser UTF-8 válido")
	}
	pl, err := Parse(bytes.NewReader(raw), contract.ParseOptions{})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(pl.Channels) != 3 {
		t.Fatalf("canales = %d", len(pl.Channels))
	}
	var out bytes.Buffer
	if err := (Writer{}).Write(context.Background(), &out, pl.Channels); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := out.String()
	if !utf8.ValidString(got) {
		t.Fatal("salida no UTF-8")
	}
	for _, want := range []string{
		"#EXTVLCOPT:http-user-agent=Mozilla/5.0",
		"#EXTHTTP:{\"Referer\":\"https://ref.example/x\",\"X-Api-Key\":\"clave-no-secreta\"}",
		"#EXTGRP:Deportes",
		`tvg-id="canal1"`,
		`tvg-name="Canal Uno"`,
		`tvg-logo="https://img.example/1.png"`,
		`group-title="Deportes"`,
		"Canal Uno — Español",
		"http://stream.example/live/1.ts?token=abc&x=1",
		"https://cdn.example/live/3.m3u8",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en la salida:\n%s", want, got)
		}
	}
	// Orden: directivas antes de la URL de su entrada.
	firstURL := strings.Index(got, "http://stream.example/live/1.ts")
	for _, tag := range []string{"#EXTVLCOPT", "#EXTHTTP", "#EXTGRP"} {
		if i := strings.Index(got, tag); i < 0 || i > firstURL {
			t.Errorf("%s debe ir antes de la URL (índice %d, URL %d)", tag, i, firstURL)
		}
	}
	if strings.Contains(got, "KODIPROP") || strings.Contains(got, "stream.example/drm/2.ts") {
		t.Fatalf("la entrada DRM no debe exportarse:\n%s", got)
	}
	n, err := Verify(strings.NewReader(got), true)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if n != 2 {
		t.Fatalf("Verify entradas = %d, se esperaban 2 exportables", n)
	}
}

// F-01: la síntesis y el escritor no permiten inyección de líneas, directivas ni
// URLs a través de nombres o atributos; conservan comillas, barras y Unicode.
func TestWriterSanitizesMetadataInjection(t *testing.T) {
	chs := []contract.Channel{
		{
			Seq:       1,
			Name:      "Canal\r\n#EXTINF:-1,Inyectado\r\nhttp://evil.example/x",
			RawEXTINF: "#EXTINF:-1,Ignorado\n#EXTINF:-1,Otro\nhttp://evil.example/y",
			Attrs: []contract.Attribute{
				{Key: "tvg-id", Value: "id\" onclick=\"x\n#EXTINF:-1,AttrInyectado"},
				{Key: "tvg-name", Value: "A\\B \"C\" — Ñandú"},
			},
			URL: "http://good.example/live.ts?token=abc",
		},
		{
			Seq:   2,
			Name:  "Segundo,\n#EXTINF:-1,Tercero",
			Attrs: []contract.Attribute{{Key: "group-title", Value: "Grupo\r\nhttp://evil.example/z"}},
			URL:   "http://good.example/second.ts",
		},
	}
	var out bytes.Buffer
	if err := (Writer{}).Write(context.Background(), &out, chs); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := out.String()
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "http://evil.example") {
			t.Fatalf("URL inyectada presente como línea en artefacto:\n%s", got)
		}
	}
	if n, err := Verify(strings.NewReader(got), true); err != nil || n != 2 {
		t.Fatalf("Verify estricto: n=%d err=%v\n%s", n, err, got)
	}
	pl := parse(t, got, "")
	if len(pl.Channels) != 2 {
		t.Fatalf("entradas=%d, quiero 2:\n%s", len(pl.Channels), got)
	}
	if pl.Channels[0].URL != chs[0].URL || pl.Channels[1].URL != chs[1].URL {
		t.Fatalf("URL legítima alterada: %q / %q", pl.Channels[0].URL, pl.Channels[1].URL)
	}
	if strings.ContainsAny(pl.Channels[0].Name, "\r\n") || strings.ContainsAny(pl.Channels[1].Name, "\r\n") {
		t.Fatalf("nombre con salto de línea: %q / %q", pl.Channels[0].Name, pl.Channels[1].Name)
	}
	if v, _ := pl.Channels[0].Attr("tvg-name"); v != "A\\B \"C\" — Ñandú" {
		t.Fatalf("atributo legítimo no se conservó: %q", v)
	}
	if v, _ := pl.Channels[0].Attr("tvg-id"); strings.ContainsAny(v, "\r\n") {
		t.Fatalf("atributo con salto de línea: %q", v)
	}
}

func TestWriterRejectsInvalidAttributeKeyAndUnsafeURL(t *testing.T) {
	badKey := contract.Channel{Seq: 1, Name: "A", URL: "http://good/x", Attrs: []contract.Attribute{{Key: "bad key=", Value: "v"}}}
	if err := (Writer{}).Write(context.Background(), &bytes.Buffer{}, []contract.Channel{badKey}); err == nil {
		t.Fatal("clave de atributo inválida debe rechazarse")
	}
	badURL := contract.Channel{Seq: 1, Name: "A", URL: "http://good/x\nhttp://evil/y"}
	if err := (Writer{}).Write(context.Background(), &bytes.Buffer{}, []contract.Channel{badURL}); err == nil {
		t.Fatal("URL con salto de línea debe rechazarse")
	}
	badComment := contract.Channel{Seq: 1, Name: "A", URL: "http://good/x", Directives: []contract.Directive{
		{Tag: "sin-almohadilla", Value: "x", Class: contract.DirectiveComment},
	}}
	if err := (Writer{}).Write(context.Background(), &bytes.Buffer{}, []contract.Channel{badComment}); err == nil {
		t.Fatal("directiva sin # debe rechazarse")
	}
}

func TestWriterSanitizesDirectiveLines(t *testing.T) {
	ch := contract.Channel{Seq: 1, Name: "A", URL: "http://good/x", Directives: []contract.Directive{
		{Tag: "#EXTGRP", Value: "Grupo\n#EXTINF:-1,Evil\nhttp://evil/x", Class: contract.DirectiveMetadata},
		{Tag: "# comentario libre", Value: "", Class: contract.DirectiveComment},
	}}
	var out bytes.Buffer
	if err := (Writer{}).Write(context.Background(), &out, []contract.Channel{ch}); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := out.String()
	if strings.Contains(got, "evil/x") && strings.Contains(got, "\nhttp://evil/x") {
		t.Fatalf("directiva inyectó URL:\n%s", got)
	}
	pl := parse(t, got, "")
	if len(pl.Channels) != 1 || pl.Channels[0].URL != "http://good/x" {
		t.Fatalf("entradas inesperadas:\n%s", got)
	}
}

func TestVerifyStrictRejectsControlCharacters(t *testing.T) {
	bad := "#EXTM3U\n#EXTINF:-1,A\x00B\nhttp://h/1\n"
	if _, err := Verify(strings.NewReader(bad), true); err == nil {
		t.Fatal("control embebido debe rechazarse en estricto")
	}
}
