package detect

import (
	"net/http"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
)

func hdr(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return h
}

func TestDetectPlaylist(t *testing.T) {
	body := "#EXTM3U\n#EXTINF:-1 tvg-id=\"a\",Canal\nhttp://h/1.m3u8\n"
	d := New(0.8).Detect([]byte(body), hdr(), "lista.m3u")
	if d.Kind != contract.KindPlaylistM3U || d.Confidence < 0.9 {
		t.Fatalf("got %s conf=%.2f ev=%v", d.Kind, d.Confidence, d.Evidence)
	}
}

func TestDetectHLSMasterAndMedia(t *testing.T) {
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\nv1/index.m3u8\n"
	if d := New(0.8).Detect([]byte(master), hdr(), "x"); d.Kind != contract.KindHLSMaster {
		t.Fatalf("master no detectado: %s", d.Kind)
	}
	media := "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg1.ts\n"
	if d := New(0.8).Detect([]byte(media), hdr(), "x"); d.Kind != contract.KindHLSMedia {
		t.Fatalf("media no detectado: %s", d.Kind)
	}
}

func TestDetectDASHAndXMLTV(t *testing.T) {
	mpd := `<?xml version="1.0"?><MPD xmlns="urn:mpeg:dash:schema:mpd:2011"></MPD>`
	if d := New(0.8).Detect([]byte(mpd), hdr(), "x.mpd"); d.Kind != contract.KindDASHManifest {
		t.Fatalf("MPD no detectado: %s", d.Kind)
	}
	tv := `<?xml version="1.0"?><tv generator-info-name="x"><channel id="a"/></tv>`
	if d := New(0.8).Detect([]byte(tv), hdr(), "guia.xml"); d.Kind != contract.KindXMLTV {
		t.Fatalf("XMLTV no detectado: %s", d.Kind)
	}
}

func TestDetectMPEGTS(t *testing.T) {
	body := make([]byte, 188*4)
	for off := 0; off < len(body); off += 188 {
		body[off] = 0x47
	}
	if d := New(0.8).Detect(body, hdr(), "x"); d.Kind != contract.KindMPEGTS {
		t.Fatalf("TS no detectado: %s", d.Kind)
	}
}

func TestDetectDirectContainers(t *testing.T) {
	mp4 := make([]byte, 32)
	copy(mp4[4:8], "ftyp")
	if d := New(0.8).Detect(mp4, hdr(), "x"); d.Kind != contract.KindDirectStream {
		t.Fatalf("ftyp no detectado: %s", d.Kind)
	}
	mkv := append([]byte{0x1A, 0x45, 0xDF, 0xA3}, make([]byte, 16)...)
	if d := New(0.8).Detect(mkv, hdr(), "x"); d.Kind != contract.KindDirectStream {
		t.Fatalf("matroska no detectado: %s", d.Kind)
	}
}

func TestDetectXtreamAndUnsupportedJSON(t *testing.T) {
	xt := `{"user_info":{"username":"u"},"server_info":{},"available_channels":[]}`
	if d := New(0.8).Detect([]byte(xt), hdr(), "x"); d.Kind != contract.KindXtreamCatalog {
		t.Fatalf("Xtream no detectado: %s", d.Kind)
	}
	// Regresión: un catálogo JSON genérico con clave "channels" NO es W3U; sólo la
	// firma declarada w3u se nombra como formato no soportado.
	generic := `{"channels":[{"name":"a","url":"http://h/1"}]}`
	d := New(0.8).Detect([]byte(generic), hdr(), "x.w3u")
	if d.Kind != contract.KindUnknown {
		t.Fatalf("catálogo JSON genérico no debe declararse soportado, got %s", d.Kind)
	}
	if strings.Contains(strings.Join(d.Evidence, " "), "W3U") {
		t.Fatalf("el catálogo JSON genérico no debe confundirse con W3U: %v", d.Evidence)
	}
	w3u := `{"w3u":{"channels":[]}}`
	d = New(0.8).Detect([]byte(w3u), hdr(), "x")
	if d.Kind != contract.KindUnknown {
		t.Fatalf("W3U no debe declararse soportado, got %s", d.Kind)
	}
	if !strings.Contains(strings.Join(d.Evidence, " "), "W3U") {
		t.Fatalf("la evidencia debe nombrar el formato no soportado: %v", d.Evidence)
	}
}

// Regresión: la firma W3U ignora mayúsculas y reconoce la clave en cualquier
// posición del documento, sin dar falsos positivos fuera de JSON.
func TestHasW3USignature(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{`{"W3U":1}`, true},
		{`{"a":1,"W3u":{}}`, true},
		{`{"w3u":1}`, true},
		{`{"channels":[]}`, false},
		{`#EXTM3U`, false},
		{`{"w3ux":1}`, false},
		// El nombre W3U como VALOR de un catálogo genérico no es una firma W3U.
		{`{"provider":"w3u"}`, false},
		{`{"channels":[{"name":"w3u"}]}`, false},
		// Con espacios entre la clave y los dos puntos sí es la clave W3U.
		{`{"w3u" : 1}`, true},
		{``, false},
	}
	for _, tc := range cases {
		if got := HasW3USignature([]byte(tc.in)); got != tc.want {
			t.Errorf("HasW3USignature(%q) = %v", tc.in, got)
		}
	}
}

func TestDetectSniffBytesComesFromConfig(t *testing.T) {
	// Una firma M3U más allá del techo por defecto sólo se ve si el llamador pasa un
	// techo mayor; el detector no impone 16 KiB fijos (regla: los límites son
	// configuración, no literales).
	body := make([]byte, DefaultSniffBytes+32)
	for i := range body {
		body[i] = ' '
	}
	copy(body[DefaultSniffBytes:], "#EXTM3U\n#EXTINF:-1,A\nhttp://h/a\n")

	if d := NewWithSniff(0.5, 64).Detect(body, hdr(), ""); d.Kind == contract.KindPlaylistM3U {
		t.Fatalf("un techo menor no debe ver la firma: %s", d.Kind)
	}
	wide := NewWithSniff(0.5, len(body))
	if d := wide.Detect(body, hdr(), ""); d.Kind != contract.KindPlaylistM3U {
		t.Fatalf("el techo configurado debe alcanzar la firma: %s (%v)", d.Kind, d.Evidence)
	}
	if wide.SniffBytes != len(body) {
		t.Fatalf("SniffBytes no se conservó: %d", wide.SniffBytes)
	}
	if got := NewWithSniff(0.5, 0).SniffBytes; got != DefaultSniffBytes {
		t.Fatalf("techo cero debe caer al default: %d", got)
	}
}

func TestDetectExtensionIsOnlyAHint(t *testing.T) {
	// Extensión .m3u con contenido HTML: no es una lista.
	if d := New(0.8).Detect([]byte("<!DOCTYPE html><html><body>login</body></html>"), hdr(), "lista.m3u"); d.Kind != contract.KindUnknown {
		t.Fatalf("HTML con extensión .m3u no debe aceptarse: %s", d.Kind)
	}
	// Extensión .ts con contenido de lista: manda el contenido.
	if d := New(0.8).Detect([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://h/a\n"), hdr(), "x.ts"); d.Kind != contract.KindPlaylistM3U {
		t.Fatalf("contenido M3U con extensión .ts debe detectarse: %s", d.Kind)
	}
}

func TestDetectConfidenceThreshold(t *testing.T) {
	// F-02: un #EXTM3U solo es candidato M3U con confianza suficiente para el
	// umbral por defecto (0.8); el parser completo decide vacío/incompleto/válido.
	d := New(0.8).Detect([]byte("#EXTM3U\nhttp://h/a\n"), hdr(), "x")
	if d.Kind != contract.KindPlaylistM3U {
		t.Fatalf("#EXTM3U debe aceptarse con umbral 0.8: %s", d.Kind)
	}
	// El umbral sigue siendo configurable: por encima de la confianza del
	// candidato, se degrada a unknown.
	d = New(0.9).Detect([]byte("#EXTM3U\nhttp://h/a\n"), hdr(), "x")
	if d.Kind != contract.KindUnknown {
		t.Fatalf("umbral 0.9 debe degradar el candidato: %s", d.Kind)
	}
	d = New(0.5).Detect([]byte("#EXTM3U\nhttp://h/a\n"), hdr(), "x")
	if d.Kind != contract.KindPlaylistM3U {
		t.Fatalf("con umbral menor debe aceptarse: %s", d.Kind)
	}
}

func TestDetectBOMAndContentType(t *testing.T) {
	bom := append([]byte{0xEF, 0xBB, 0xBF}, []byte("#EXTM3U\n#EXTINF:-1,A\nhttp://h/a\n")...)
	if d := New(0.8).Detect(bom, hdr(), "x"); d.Kind != contract.KindPlaylistM3U {
		t.Fatalf("BOM no tolerado: %s", d.Kind)
	}
	if d := New(0.8).Detect(nil, hdr("Content-Type", "video/mp2t"), "x"); d.Kind != contract.KindUnknown {
		t.Fatalf("content-type sin bytes no prueba el formato: %s", d.Kind)
	}
	if d := New(0.4).Detect(nil, hdr("Content-Type", "video/mp2t"), "x"); d.Kind != contract.KindDirectStream {
		t.Fatalf("con umbral bajo el content-type de medio se acepta: %s", d.Kind)
	}
}

// F-02: #EXTM3U es señal suficiente de candidato M3U; el parser decide después
// si la lista es válida, vacía o incompleta. #EXTINF puede estar más allá del
// sniff inicial (comentarios largos).
func TestDetectM3UCandidateBeyondSniff(t *testing.T) {
	candidate := "#EXTM3U\nhttp://h/a\n"
	if d := New(0.8).Detect([]byte(candidate), hdr(), "x"); d.Kind != contract.KindPlaylistM3U {
		t.Fatalf("candidato #EXTM3U no detectado con umbral 0.8: %s conf=%.2f ev=%v", d.Kind, d.Confidence, d.Evidence)
	}
	// Umbral configurable por encima de la confianza del candidato.
	if d := New(0.9).Detect([]byte(candidate), hdr(), "x"); d.Kind != contract.KindUnknown {
		t.Fatalf("umbral 0.9 debía rechazar el candidato de confianza menor: %s conf=%.2f", d.Kind, d.Confidence)
	}

	var sb strings.Builder
	sb.WriteString("#EXTM3U\n")
	for sb.Len() < DefaultSniffBytes+40<<10 {
		sb.WriteString("# comentario largo de relleno\n")
	}
	sb.WriteString("#EXTINF:-1,Canal Tardío\nhttp://h/tarde.m3u8\n")
	d := New(0.8).Detect([]byte(sb.String()), hdr(), "lista")
	if d.Kind != contract.KindPlaylistM3U || d.Confidence < 0.8 {
		t.Fatalf("#EXTM3U con #EXTINF más allá del sniff debe ser candidato M3U: %s conf=%.2f ev=%v",
			d.Kind, d.Confidence, d.Evidence)
	}
}

func TestDetectHTMLOrJSONWithM3UTextIsNotM3U(t *testing.T) {
	html := "<!DOCTYPE html><html><body><pre>#EXTM3U\n#EXTINF:-1,x</pre></body></html>"
	if d := New(0.8).Detect([]byte(html), hdr("Content-Type", "text/html"), "x"); d.Kind == contract.KindPlaylistM3U {
		t.Fatalf("HTML no debe clasificarse M3U: %s", d.Kind)
	}
	js := `{"note":"#EXTM3U\n#EXTINF:-1,x","channels":[]}`
	if d := New(0.8).Detect([]byte(js), hdr("Content-Type", "application/json"), "x"); d.Kind == contract.KindPlaylistM3U {
		t.Fatalf("JSON no debe clasificarse M3U: %s", d.Kind)
	}
}
