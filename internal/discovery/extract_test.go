package discovery

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/source"
)

// T-EXT-01: una lista M3U se parsea con el parser existente y las URLs relativas
// se resuelven contra la base efectiva; RawURL se conserva byte a byte.
func TestExtractPlaylistChannels(t *testing.T) {
	body := "#EXTM3U\n" +
		"#EXTVLCOPT:http-user-agent=MiUA/1.0\n" +
		"#EXTINF:-1 tvg-id=\"uno\",Canal Uno\n" +
		"http://otro.example/uno.ts\n" +
		"#EXTINF:-1 tvg-id=\"dos\",Canal Dos\n" +
		"canal2.ts\n"

	res := Extract(ExtractionInput{
		Body:        []byte(body),
		ContentType: "application/x-mpegurl",
		BaseURL:     "http://lists.example/dir/lista.m3u",
	})
	if res.Kind != contract.KindPlaylistM3U || res.Document != "playlist" {
		t.Fatalf("tipo = %v documento = %q", res.Kind, res.Document)
	}
	if res.State != ExtractExtracted {
		t.Fatalf("estado = %q", res.State)
	}
	if len(res.Channels) != 2 {
		t.Fatalf("canales = %d", len(res.Channels))
	}
	if res.Channels[0].RawURL != "http://otro.example/uno.ts" {
		t.Fatalf("URL absoluta alterada: %q", res.Channels[0].RawURL)
	}
	if res.Channels[1].RawURL != "canal2.ts" {
		t.Fatalf("RawURL relativa alterada: %q", res.Channels[1].RawURL)
	}
	if res.Channels[1].URL != "http://lists.example/dir/canal2.ts" {
		t.Fatalf("URL resuelta = %q", res.Channels[1].URL)
	}
}

// T-EXT-02: atributos de la lista cerrada, <base href> y URLs absolutas intactas.
func TestExtractHTMLReferencesAndBase(t *testing.T) {
	body := `<!DOCTYPE html><html><head>
<base href="http://base.example/dir/">
<link rel="stylesheet" href="estilo.css">
</head><body>
<a href="lista.m3u">relativa</a>
<a href="https://otro.example/pl.m3u?b=2&amp;a=1">absoluta</a>
<img src="/logo.png">
<source srcset="a.jpg 1x, b.jpg 2x">
<p>sigue http://lit.example/pl.m3u y listo</p>
<script src="app.js"></script>
</body></html>`

	res := Extract(ExtractionInput{
		Body:        []byte(body),
		ContentType: "text/html",
		BaseURL:     "http://orig.example/otra.html",
	})
	if res.Document != "html" || res.Kind != contract.KindUnknown {
		t.Fatalf("documento = %q tipo = %v", res.Document, res.Kind)
	}
	if len(res.Channels) != 0 {
		t.Fatalf("HTML produjo %d canales", len(res.Channels))
	}
	got := map[string]Reference{}
	for _, r := range res.References {
		got[r.URL] = r
	}
	want := []string{
		"http://base.example/dir/estilo.css",
		"http://base.example/dir/lista.m3u",
		"https://otro.example/pl.m3u?b=2&a=1",
		"http://base.example/logo.png",
		"http://base.example/dir/a.jpg",
		"http://base.example/dir/b.jpg",
		"http://lit.example/pl.m3u",
		"http://base.example/dir/app.js",
	}
	for _, w := range want {
		if _, ok := got[w]; !ok {
			t.Fatalf("falta referencia %q; obtuve %v", w, keysOf(got))
		}
	}
	if len(res.References) != len(want) {
		t.Fatalf("referencias = %d, quiero %d: %v", len(res.References), len(want), keysOf(got))
	}
	// Una URL absoluta no se toca: ni se reordena la query ni se recodifica.
	if r := got["https://otro.example/pl.m3u?b=2&a=1"]; r.Resolved {
		t.Fatalf("absoluta marcada como resuelta: %+v", r)
	}
	if r := got["http://base.example/dir/lista.m3u"]; !r.Resolved {
		t.Fatalf("relativa no marcada como resuelta: %+v", r)
	}
}

// T-EXT-03: dedupe por huella dentro del documento, primera aparición conservada.
func TestExtractDeduplicatesReferences(t *testing.T) {
	body := `<html><body>
<a href="/x.m3u">primera</a>
<a href="/x.m3u">segunda</a>
<a href="/x.m3u#frag">tercera</a>
</body></html>`
	res := Extract(ExtractionInput{Body: []byte(body), BaseURL: "http://a.example/"})
	if len(res.References) != 2 {
		t.Fatalf("referencias = %d, quiero 2: %+v", len(res.References), res.References)
	}
	if res.References[0].URL != "http://a.example/x.m3u" {
		t.Fatalf("primera = %q", res.References[0].URL)
	}
}

// T-EXT-04: más de 500 referencias trunca y lo registra sin fallar.
func TestExtractReferenceLimit(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("<html><body>")
	for i := 0; i < 600; i++ {
		fmt.Fprintf(&sb, "<a href=\"/c%d.m3u\">c</a>", i)
	}
	sb.WriteString("</body></html>")

	res := Extract(ExtractionInput{Body: []byte(sb.String()), BaseURL: "http://a.example/"})
	if len(res.References) != DefaultMaxReferences {
		t.Fatalf("referencias = %d, quiero %d", len(res.References), DefaultMaxReferences)
	}
	if !res.Truncated || res.Code != "size_exceeded" {
		t.Fatalf("truncado = %v código = %q", res.Truncated, res.Code)
	}
	if !hasWarning(res.Warnings, "extract.references_truncated") {
		t.Fatalf("advertencias = %v", res.Warnings)
	}
	if res.State != ExtractExtracted {
		t.Fatalf("estado = %q", res.State)
	}
}

// T-EXT-05: una URL de más de 8192 bytes se descarta y se registra.
func TestExtractURLLengthLimit(t *testing.T) {
	long := "/" + strings.Repeat("a", 9000) + ".m3u"
	body := `<html><body><a href="` + long + `">larga</a><a href="/ok.m3u">ok</a></body></html>`
	res := Extract(ExtractionInput{Body: []byte(body), BaseURL: "http://a.example/"})
	if len(res.References) != 1 || res.References[0].URL != "http://a.example/ok.m3u" {
		t.Fatalf("referencias = %+v", res.References)
	}
	if res.Code != "size_exceeded" || !hasWarning(res.Warnings, "extract.url_too_long") {
		t.Fatalf("código = %q advertencias = %v", res.Code, res.Warnings)
	}
	if res.Dropped != 1 {
		t.Fatalf("descartadas = %d", res.Dropped)
	}
}

// T-EXT-06: orden de charset (Content-Type), fallback UTF-8 y advertencia cuando el
// charset no es cierto.
func TestExtractCharsetOrder(t *testing.T) {
	latin1 := []byte("<html><body><p>canci\xf3n</p><a href=\"/l.m3u\">l</a></body></html>")
	decoded, name, certain, err := decodeHTML(latin1, "text/html; charset=iso-8859-1", 0)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.Contains(string(decoded), "canción") {
		t.Fatalf("charset declarado no aplicado (%s): %q", name, decoded)
	}
	if !certain {
		t.Fatalf("charset declarado marcado como incierto (%s)", name)
	}

	res := Extract(ExtractionInput{
		Body:        latin1,
		ContentType: "text/html; charset=x-no-existe",
		BaseURL:     "http://a.example/",
	})
	if !hasWarning(res.Warnings, "extract.charset_unknown") {
		t.Fatalf("falta advertencia de charset: %v", res.Warnings)
	}
	if res.State != ExtractExtracted || len(res.References) != 1 {
		t.Fatalf("charset desconocido abortó el documento: %+v", res)
	}
}

// T-EXT-07: W3U se reconoce y se rechaza con precisión: cero canales, cero
// referencias, estado propio y nunca «incompatible».
func TestExtractW3UUnsupported(t *testing.T) {
	body := `{"w3u":1,"channels":[{"name":"x","url":"http://x.example/a"}]}`
	res := Extract(ExtractionInput{Body: []byte(body), ContentType: "application/json"})
	if res.State != ExtractUnsupportedFormat {
		t.Fatalf("estado = %q", res.State)
	}
	if res.Code != "unsupported_format" || res.Class != contract.ClassUnsupported {
		t.Fatalf("código = %q clase = %q", res.Code, res.Class)
	}
	if len(res.Channels) != 0 || len(res.References) != 0 {
		t.Fatalf("W3U produjo canales/referencias: %+v", res)
	}
	if res.Document != "w3u" {
		t.Fatalf("documento = %q", res.Document)
	}
}

// T-EXT-08: el extractor delega en los detectores existentes y un manifiesto no es
// una lista de canales.
func TestExtractDelegatesToExistingDetectors(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		ctype    string
		document string
		state    CatalogExtractionState
	}{
		{"hls_master", "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nv1/index.m3u8\n", "application/vnd.apple.mpegurl", "hls_master", ExtractEmpty},
		{"hls_media", "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg1.ts\n#EXT-X-ENDLIST\n", "application/vnd.apple.mpegurl", "hls_media", ExtractEmpty},
		{"dash", `<?xml version="1.0"?><MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static"></MPD>`, "application/dash+xml", "dash", ExtractEmpty},
		{"xmltv", `<?xml version="1.0"?><tv><programme start="20261214000000 +0000" stop="20261214010000 +0000" channel="c"><title>t</title></programme></tv>`, "application/xml", "xmltv", ExtractEmpty},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Extract(ExtractionInput{Body: []byte(tc.body), ContentType: tc.ctype, BaseURL: "http://a.example/x"})
			if res.Document != tc.document {
				t.Fatalf("documento = %q", res.Document)
			}
			if res.State != tc.state {
				t.Fatalf("estado = %q", res.State)
			}
			if len(res.Channels) != 0 {
				t.Fatalf("manifiesto produjo %d canales", len(res.Channels))
			}
		})
	}

	// MPEG-TS por sincronía 0x47/188.
	ts := make([]byte, 188*4)
	for off := 0; off < len(ts); off += 188 {
		ts[off] = 0x47
	}
	if res := Extract(ExtractionInput{Body: ts, ContentType: "video/mp2t"}); res.Document != "mpegts" {
		t.Fatalf("TS documento = %q", res.Document)
	}
	// Un documento que no es lista se nombra como tal: C=parse_error, not_a_list.
	res := Extract(ExtractionInput{Body: []byte("texto suelto sin estructura\n"), ContentType: "text/plain"})
	if res.State != ExtractParseError || res.Code != "not_a_list" || res.Class != contract.ClassFormat {
		t.Fatalf("estado = %q código = %q clase = %q", res.State, res.Code, res.Class)
	}
	// Catálogo JSON Xtream: no hay parser de catálogo en el descubrimiento.
	xt := Extract(ExtractionInput{Body: []byte(`{"user_info":{"username":"u"},"stream_id":1}`), ContentType: "application/json"})
	if xt.State != ExtractUnsupportedFormat || xt.Code != "unsupported_format" {
		t.Fatalf("xtream = %+v", xt)
	}
}

// T-EXT-09: documento por encima del techo se procesa truncado y lo declara.
func TestExtractTruncatedDocument(t *testing.T) {
	body := "#EXTM3U\n#EXTINF:-1,c\nhttp://a.example/c.ts\n" + strings.Repeat("# relleno\n", 200)
	res := Extract(ExtractionInput{
		Body:             []byte(body),
		ContentType:      "application/x-mpegurl",
		BaseURL:          "http://a.example/l.m3u",
		MaxDocumentBytes: 80,
	})
	if !res.Truncated {
		t.Fatal("no se marcó truncamiento")
	}
	if res.Code != "size_exceeded" || res.Class != contract.ClassLimit {
		t.Fatalf("código = %q clase = %q", res.Code, res.Class)
	}
	if len(res.Channels) == 0 {
		t.Fatal("el prefijo acotado no se procesó")
	}

	// El crawler ya truncó: el extractor debe declararlo aunque el cuerpo quepa.
	res2 := Extract(ExtractionInput{Body: []byte("#EXTM3U\n"), Truncated: true})
	if !res2.Truncated || res2.Code != "size_exceeded" {
		t.Fatalf("truncamiento heredado perdido: %+v", res2)
	}
}

// T-EXT-10: anidamiento por encima de 512 es parse_error, no un crash.
func TestExtractDepthExceeded(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("<html><body>")
	for i := 0; i < 600; i++ {
		sb.WriteString("<div>")
	}
	sb.WriteString("x")
	for i := 0; i < 600; i++ {
		sb.WriteString("</div>")
	}
	sb.WriteString("</body></html>")

	res := Extract(ExtractionInput{Body: []byte(sb.String()), ContentType: "text/html", BaseURL: "http://a.example/"})
	if res.State != ExtractParseError || res.Code != "doc.depth_exceeded" {
		t.Fatalf("estado = %q código = %q", res.State, res.Code)
	}
	if res.Class != contract.ClassFormat {
		t.Fatalf("clase = %q", res.Class)
	}
}

// T-EXT-11: el tope de nodos del parser trunca la extracción y lo registra.
func TestExtractNodesLimit(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("<html><body>")
	for i := 0; i < 60; i++ {
		sb.WriteString("<a href=\"/x.m3u\">l</a>")
	}
	sb.WriteString("</body></html>")

	res := Extract(ExtractionInput{
		Body:     []byte(sb.String()),
		BaseURL:  "http://a.example/",
		MaxNodes: 10,
	})
	if !res.Truncated || !hasWarning(res.Warnings, "extract.nodes_exceeded") {
		t.Fatalf("truncado = %v advertencias = %v", res.Truncated, res.Warnings)
	}
	if res.Code != "size_exceeded" {
		t.Fatalf("código = %q", res.Code)
	}
	if len(res.References) == 0 {
		t.Fatal("no se extrajo ninguna referencia antes del tope")
	}
}

// T-EXT-12: esquemas ajenos (javascript:, mailto:, data:) se descartan y se cuentan;
// un documento hostil no rompe el extractor.
func TestExtractDropsForeignSchemes(t *testing.T) {
	body := `<html><body>
<a href="javascript:alert(1)">js</a>
<a href="mailto:x@example.com">mail</a>
<img src="data:image/png;base64,AAAA">
<a href="//protocol.example/rel.m3u">relativa a esquema</a>
</body></html>`
	res := Extract(ExtractionInput{Body: []byte(body), ContentType: "text/html", BaseURL: "http://a.example/dir/x.html"})
	if res.Dropped != 3 {
		t.Fatalf("descartadas = %d, quiero 3: %+v", res.Dropped, res.References)
	}
	for _, r := range res.References {
		if strings.HasPrefix(r.URL, "javascript:") || strings.HasPrefix(r.URL, "mailto:") || strings.HasPrefix(r.URL, "data:") {
			t.Fatalf("esquema ajeno conservado: %q", r.URL)
		}
	}
	if len(res.References) != 1 || res.References[0].URL != "http://protocol.example/rel.m3u" {
		t.Fatalf("referencias = %+v", res.References)
	}

	// HTML degenerado: el parser lo tolera y no hay pánico.
	degenerate := "<html><body><a href=<a <div <span hrEf= ><<>>>" + strings.Repeat("<p>", 50)
	res2 := Extract(ExtractionInput{Body: []byte(degenerate), ContentType: "text/html", BaseURL: "http://a.example/"})
	if res2.Document != "html" {
		t.Fatalf("documento = %q", res2.Document)
	}
}

// Regresión GGA: «host:puerto/ruta» es una ruta relativa, no un esquema ajeno; se
// resuelve contra la base en lugar de descartarse.
// Regresión GGA: el techo de detección es `limits.sniff_bytes`, no un 16 KiB fijo.
// Un documento cuya firma cae más allá del techo configurado no es una lista.
func TestExtractSniffBytesComesFromSettings(t *testing.T) {
	body := make([]byte, 96)
	for i := range body {
		body[i] = ' '
	}
	copy(body[64:], "#EXTM3U\n#EXTINF:-1,A\nhttp://h/a.m3u\n")

	narrow := Extract(ExtractionInput{Body: body, ContentType: "text/plain", SniffBytes: 32})
	if narrow.Kind == contract.KindPlaylistM3U || len(narrow.References) != 0 {
		t.Fatalf("con techo 32 no debe ver la firma: %+v", narrow)
	}
	wide := Extract(ExtractionInput{Body: body, ContentType: "text/plain", SniffBytes: len(body)})
	if wide.Kind != contract.KindPlaylistM3U {
		t.Fatalf("con techo suficiente debe detectar la lista: %q %+v", wide.Kind, wide.Warnings)
	}
}

func TestExtractKeepsHostPortReferences(t *testing.T) {
	body := `<html><body>
<a href="example.com:8080/live.m3u">a</a>
<a href="127.0.0.1:9000/b.m3u">b</a>
</body></html>`
	res := Extract(ExtractionInput{Body: []byte(body), ContentType: "text/html", BaseURL: "http://a.example/dir/x.html"})
	if res.Dropped != 0 {
		t.Fatalf("descartadas = %d: %+v", res.Dropped, res.References)
	}
	got := map[string]bool{}
	for _, r := range res.References {
		got[r.URL] = true
	}
	for _, want := range []string{
		"http://a.example/dir/example.com:8080/live.m3u",
		"http://a.example/dir/127.0.0.1:9000/b.m3u",
	} {
		if !got[want] {
			t.Fatalf("falta referencia resuelta %q: %+v", want, res.References)
		}
	}
}

// Regresión GGA: un catálogo JSON genérico no es W3U; sólo la firma declarada w3u
// se nombra como formato no soportado, y el mismo documento recibe la misma clase
// en descubrimiento y en validación de fuentes.
func TestExtractJSONCatalogIsNotW3U(t *testing.T) {
	generic := `{"channels":[{"name":"a","url":"http://h/1"}]}`
	res := Extract(ExtractionInput{Body: []byte(generic), ContentType: "application/json"})
	if res.Document == "w3u" || hasWarning(res.Warnings, "extract.w3u_unsupported") {
		t.Fatalf("catálogo JSON genérico confundido con W3U: %+v", res)
	}
	if res.State != ExtractParseError {
		t.Fatalf("estado = %q", res.State)
	}

	w3uDoc := `{"W3U":{"channels":[]}}`
	ext := Extract(ExtractionInput{Body: []byte(w3uDoc), ContentType: "application/json"})
	if ext.State != ExtractUnsupportedFormat || ext.Document != "w3u" {
		t.Fatalf("W3U mal clasificado en extracción: %+v", ext)
	}
	src := source.Load(context.Background(), source.Settings{}, source.Input{Ref: mustLocalFile(t, w3uDoc)})
	if src.Err == nil || src.Err.Class != contract.ClassUnsupported {
		t.Fatalf("la misma clase es obligatoria en validación: %#v", src.Err)
	}
	if ext.Class != contract.ClassUnsupported {
		t.Fatalf("clase de extracción = %q", ext.Class)
	}
}

// Regresión GGA: el techo del documento manda aunque sea menor que el cuerpo.
func TestDecodeHTMLRespectsTighterLimit(t *testing.T) {
	body := []byte(strings.Repeat("a", 100))
	decoded, _, _, err := decodeHTML(body, "text/html; charset=utf-8", 10)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(decoded) > 10 {
		t.Fatalf("decodeHTML devolvió %d bytes con techo 10", len(decoded))
	}
}

func mustLocalFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "doc.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func hasWarning(list []string, want string) bool {
	for _, w := range list {
		if w == want {
			return true
		}
	}
	return false
}

func keysOf(m map[string]Reference) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// F-02: delegar al parser y distinguir diagnósticos M3U.
func TestExtractM3UDiagnostics(t *testing.T) {
	// Solo cabecera: lista vacía diagnosticada, no not_a_list.
	empty := Extract(ExtractionInput{Body: []byte("#EXTM3U\n"), ContentType: "audio/x-mpegurl"})
	if empty.Kind != contract.KindPlaylistM3U || empty.Document != "playlist" {
		t.Fatalf("solo #EXTM3U debe clasificarse playlist: %+v", empty)
	}
	if empty.State != ExtractEmpty || empty.Code != "header_only" {
		t.Fatalf("solo #EXTM3U: estado=%q código=%q, quiero empty/header_only", empty.State, empty.Code)
	}
	if empty.Diagnostic.Phase != "m3u.parse" || empty.Diagnostic.Code != "header_only" {
		t.Fatalf("diagnóstico = %+v", empty.Diagnostic)
	}

	// Lista declarada con contenido no-entrada: estado empty con empty_list.
	emptyList := Extract(ExtractionInput{Body: []byte("#EXTM3U\n# comentario\n"), ContentType: "audio/x-mpegurl"})
	if emptyList.State != ExtractEmpty || emptyList.Code != "empty_list" || emptyList.Class != contract.ClassFormat {
		t.Fatalf("lista sin entradas: estado=%q código=%q clase=%q", emptyList.State, emptyList.Code, emptyList.Class)
	}

	// Entrada incompleta: #EXTINF sin URL.
	incomplete := Extract(ExtractionInput{Body: []byte("#EXTM3U\n#EXTINF:-1,Canal cortado\n"), ContentType: "audio/x-mpegurl"})
	if incomplete.State != ExtractParseError || incomplete.Code != "incomplete_entry" || incomplete.Class != contract.ClassFormat {
		t.Fatalf("entrada incompleta: estado=%q código=%q clase=%q", incomplete.State, incomplete.Code, incomplete.Class)
	}

	// 40 KiB de comentarios entre cabecera y primer #EXTINF: los canales se extraen.
	var sb strings.Builder
	sb.WriteString("#EXTM3U\n")
	for sb.Len() < 40<<10 {
		sb.WriteString("# comentario de relleno\n")
	}
	sb.WriteString("#EXTINF:-1,Canal Uno\nhttp://h/uno.m3u8\n")
	long := Extract(ExtractionInput{Body: []byte(sb.String()), ContentType: "audio/x-mpegurl", BaseURL: "http://h/"})
	if long.State != ExtractExtracted || len(long.Channels) != 1 || long.Channels[0].Name != "Canal Uno" {
		t.Fatalf("comentarios largos: estado=%q canales=%d", long.State, len(long.Channels))
	}

	// Documento truncado con #EXTINF incompleto: conserva size_exceeded y truncado.
	trunc := Extract(ExtractionInput{Body: []byte("#EXTM3U\n#EXTINF:-1,Cortado"), ContentType: "audio/x-mpegurl", Truncated: true})
	if !trunc.Truncated || trunc.Code != "size_exceeded" {
		t.Fatalf("truncado: %+v", trunc)
	}
}
