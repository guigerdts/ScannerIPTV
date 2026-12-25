// Package detect clasifica un recurso por su contenido. La extensión es solo una pista y
// nunca decide el tipo. Un HTTP 200 tampoco convierte el recurso en multimedia.
package detect

import (
	"bytes"
	"net/http"
	"strings"

	"scanneriptv/internal/contract"
)

// DefaultSniffBytes es el techo documentado de `limits.sniff_bytes`. Es solo el
// default: la ruta de producción pasa el valor configurado con NewWithSniff.
const DefaultSniffBytes = 32 << 10

// Detector implementa contract.Detector con un umbral de confianza y el techo de
// bytes que inspecciona.
type Detector struct {
	MinConfidence float64
	SniffBytes    int
}

// New crea un detector con el techo documentado de sniffing. Un umbral <= 0 usa 0.8.
func New(minConfidence float64) *Detector {
	return NewWithSniff(minConfidence, DefaultSniffBytes)
}

// NewWithSniff crea un detector con el techo explícito del llamador (por ejemplo
// `limits.sniff_bytes`). Un techo <= 0 cae al default documentado.
func NewWithSniff(minConfidence float64, sniffBytes int) *Detector {
	if minConfidence <= 0 || minConfidence > 1 {
		minConfidence = 0.8
	}
	if sniffBytes <= 0 {
		sniffBytes = DefaultSniffBytes
	}
	return &Detector{MinConfidence: minConfidence, SniffBytes: sniffBytes}
}

// Detect clasifica los primeros bytes y las cabeceras. El nombre del recurso se
// acepta por compatibilidad de llamadas pero nunca decide: la extensión es solo una
// pista (D2), no una prueba de formato.
func (d *Detector) Detect(head []byte, hdr http.Header, name string) contract.Detection {
	_ = name
	res := classify(head, hdr, d.SniffBytes)
	if res.Kind != contract.KindUnknown && res.Confidence < d.MinConfidence {
		res.Evidence = append(res.Evidence,
			"confianza "+ftoa(res.Confidence)+" < umbral "+ftoa(d.MinConfidence))
		return contract.Detection{Kind: contract.KindUnknown, Confidence: res.Confidence, Evidence: res.Evidence}
	}
	return res
}

func ftoa(f float64) string {
	switch {
	case f >= 0.999:
		return "0.99"
	case f >= 0.9:
		return "0.90"
	case f >= 0.8:
		return "0.80"
	case f >= 0.5:
		return "0.50"
	}
	return "0.00"
}

func classify(head []byte, hdr http.Header, sniff int) contract.Detection {
	if len(head) == 0 {
		if ct := contentType(hdr); isMediaType(ct) {
			return contract.Detection{Kind: contract.KindDirectStream, Confidence: 0.4,
				Evidence: []string{"content-type: " + ct}}
		}
		return contract.Detection{Kind: contract.KindUnknown}
	}

	body := trimBOM(head)

	if k, conf, ev := classifyText(body, hdr, sniff); k != contract.KindUnknown || len(ev) > 0 {
		return contract.Detection{Kind: k, Confidence: conf, Evidence: ev}
	}
	if k, conf, ev := classifyBinary(body, hdr); k != contract.KindUnknown {
		return contract.Detection{Kind: k, Confidence: conf, Evidence: ev}
	}

	// Fallback: el servidor declara multimedia y el contenido no es manifiesto.
	if ct := contentType(hdr); isMediaType(ct) {
		return contract.Detection{Kind: contract.KindDirectStream, Confidence: 0.55,
			Evidence: []string{"content-type: " + ct}}
	}
	return contract.Detection{Kind: contract.KindUnknown}
}

func trimBOM(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	return b
}

func classifyText(body []byte, hdr http.Header, sniff int) (contract.Kind, float64, []string) {
	if sniff <= 0 {
		sniff = DefaultSniffBytes
	}
	limit := len(body)
	if limit > sniff {
		limit = sniff
	}
	text := body[:limit]
	upper := bytes.ToUpper(text)

	// Un documento que empieza por marca de marcado o JSON no es una lista M3U,
	// aunque su texto contenga la cadena «#EXTM3U» (por ejemplo dentro de un
	// <pre> o de una cadena JSON).
	trimmed := bytes.TrimSpace(text)
	structured := len(trimmed) > 0 &&
		(trimmed[0] == '<' || trimmed[0] == '{' || trimmed[0] == '[')

	// Manifest HLS: master vs media.
	if !structured && bytes.Contains(upper, []byte("#EXT-X-STREAM-INF")) {
		return contract.KindHLSMaster, 0.99, []string{"tag:#EXT-X-STREAM-INF"}
	}
	if !structured && (bytes.Contains(upper, []byte("#EXT-X-TARGETDURATION")) ||
		bytes.Contains(upper, []byte("#EXT-X-MEDIA-SEQUENCE")) ||
		bytes.Contains(upper, []byte("#EXT-X-PLAYLIST-TYPE"))) {
		return contract.KindHLSMedia, 0.98, []string{"tag:#EXT-X-TARGETDURATION"}
	}
	hasM3U := !structured && bytes.Contains(upper, []byte("#EXTM3U"))
	if hasM3U && bytes.Contains(upper, []byte("#EXTINF")) {
		return contract.KindPlaylistM3U, 0.97, []string{"tag:#EXTM3U", "tag:#EXTINF"}
	}
	if hasM3U {
		// Candidato suficiente por sí solo: el parser completo decide si la lista
		// es válida, vacía o incompleta. No depende de que #EXTINF caiga dentro
		// del sniff (comentarios largos o preámbulos pueden empujarlo más allá).
		return contract.KindPlaylistM3U, 0.85, []string{"tag:#EXTM3U", "candidato: el parser decide"}
	}

	// XML: DASH y XMLTV.
	if bytes.Contains(upper, []byte("<MPD")) {
		ev := []string{"root:<MPD"}
		if bytes.Contains(upper, []byte("URN:MPEG:DASH:SCHEMA:MPD")) {
			ev = append(ev, "namespace:mpeg-dash")
		}
		return contract.KindDASHManifest, 0.99, ev
	}
	if isXMLTVRoot(upper) {
		return contract.KindXMLTV, 0.98, []string{"root:<tv>"}
	}
	if bytes.HasPrefix(upper, []byte("<HTML")) || bytes.Contains(upper[:min(256, len(upper))], []byte("<!DOCTYPE HTML")) {
		return contract.KindUnknown, 0, []string{"html: no es un recurso multimedia"}
	}

	// JSON: Xtream sí; W3U se reconoce como formato no soportado (D8).
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		if bytes.Contains(trimmed, []byte(`"user_info"`)) ||
			bytes.Contains(trimmed, []byte(`"server_info"`)) ||
			bytes.Contains(trimmed, []byte(`"available_channels"`)) ||
			bytes.Contains(trimmed, []byte(`"stream_id"`)) {
			return contract.KindXtreamCatalog, 0.9, []string{"json: claves de la API Xtream"}
		}
		// Sólo se nombra W3U cuando el documento declara la clave W3U. Un catálogo
		// JSON genérico (por ejemplo con una clave "channels") no se confunde con W3U.
		if HasW3USignature(trimmed) {
			return contract.KindUnknown, 0, []string{"json: firma W3U; formato no soportado (sin adaptador, D8)"}
		}
		return contract.KindUnknown, 0, []string{"json: sin adaptador de catálogo"}
	}
	return contract.KindUnknown, 0, nil
}

// HasW3USignature es la única fuente de verdad de la firma W3U: un documento JSON
// (objeto o arreglo) que declara una clave "w3u" sin distinguir mayúsculas. No
// valida el esquema ni infiere soporte: sólo permite rechazarlo con precisión.
// Un catálogo JSON genérico no es W3U.
func HasW3USignature(head []byte) bool {
	trimmed := bytes.TrimPrefix(head, []byte{0xEF, 0xBB, 0xBF})
	trimmed = bytes.TrimSpace(trimmed)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return false
	}
	const max = 512
	if len(trimmed) > max {
		trimmed = trimmed[:max]
	}
	for i := 0; i+6 <= len(trimmed); i++ {
		if trimmed[i] != '"' {
			continue
		}
		if !bytes.EqualFold(trimmed[i+1:i+4], []byte("w3u")) || trimmed[i+4] != '"' {
			continue
		}
		// Debe ser una clave, no un valor: tras el cierre se exige «:». Un catálogo
		// genérico con `"name":"w3u"` o `"provider":"w3u"` no es W3U.
		j := i + 5
		for j < len(trimmed) && (trimmed[j] == ' ' || trimmed[j] == '\t' || trimmed[j] == '\n' || trimmed[j] == '\r') {
			j++
		}
		if j < len(trimmed) && trimmed[j] == ':' {
			return true
		}
	}
	return false
}

func isXMLTVRoot(upper []byte) bool {
	for _, pat := range [][]byte{[]byte("<TV>"), []byte("<TV "), []byte("<TV\n"), []byte("<TV\r"), []byte("<TV\t")} {
		if idx := bytes.Index(upper, pat); idx >= 0 {
			// Un <tv> dentro de un MPD u otro XML no convierte el recurso en guía.
			if bytes.Contains(upper[:idx], []byte("<MPD")) {
				return false
			}
			return true
		}
	}
	return false
}

func classifyBinary(body []byte, hdr http.Header) (contract.Kind, float64, []string) {
	// MPEG-TS: byte de sincronía 0x47 cada 188 bytes.
	sync := 0
	for off := 0; off+1 < len(body) && off < 188*6; off += 188 {
		if body[off] == 0x47 {
			sync++
		}
	}
	if sync >= 3 && body[0] == 0x47 {
		return contract.KindMPEGTS, 0.95, []string{"sync:0x47/188"}
	}
	if sync == 2 && len(body) >= 188*3 {
		return contract.KindMPEGTS, 0.75, []string{"sync:0x47 parcial"}
	}

	// Contenedores reconocibles: son un medio directo, no una lista.
	switch {
	case len(body) >= 8 && bytes.Equal(body[4:8], []byte("ftyp")):
		return contract.KindDirectStream, 0.95, []string{"box:ftyp"}
	case len(body) >= 4 && bytes.Equal(body[0:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return contract.KindDirectStream, 0.95, []string{"magic:matroska"}
	case bytes.HasPrefix(body, []byte("OggS")):
		return contract.KindDirectStream, 0.95, []string{"magic:ogg"}
	case bytes.HasPrefix(body, []byte("FLV")):
		return contract.KindDirectStream, 0.95, []string{"magic:flv"}
	case len(body) >= 2 && body[0] == 0xFF && body[1]&0xF0 == 0xF0:
		return contract.KindDirectStream, 0.7, []string{"sync:adts"}
	case bytes.Contains(body[:min(len(body), 64)], []byte("ID3")):
		return contract.KindDirectStream, 0.7, []string{"magic:id3"}
	}

	if ct := contentType(hdr); isMediaType(ct) {
		return contract.KindDirectStream, 0.6, []string{"content-type: " + ct}
	}
	return contract.KindUnknown, 0, nil
}

func contentType(hdr http.Header) string {
	if hdr == nil {
		return ""
	}
	ct := hdr.Get("Content-Type")
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	return strings.ToLower(strings.TrimSpace(ct))
}

func isMediaType(ct string) bool {
	switch {
	case strings.HasPrefix(ct, "video/"), strings.HasPrefix(ct, "audio/"):
		return true
	case ct == "application/vnd.apple.mpegurl", ct == "application/x-mpegurl",
		ct == "application/mpegurl":
		return true
	case ct == "application/dash+xml":
		return true
	}
	return false
}
