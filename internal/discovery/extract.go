package discovery

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"scanneriptv/internal/adapters/dash"
	"scanneriptv/internal/adapters/hls"
	"scanneriptv/internal/adapters/w3u"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/detect"
	"scanneriptv/internal/epg"
	"scanneriptv/internal/m3u"
	"scanneriptv/internal/urlutil"
)

// Valores por defecto del extractor (03 §3, 04 §5).
const (
	DefaultMaxReferences  = 500
	DefaultMaxParserNodes = 100_000
	DefaultMaxURLLength   = 8192
	parseDepthLimit       = 512
)

// ExtractionInput es un documento ya descargado y acotado por el crawler.
type ExtractionInput struct {
	Body             []byte
	ContentType      string
	BaseURL          string // URL efectiva tras redirecciones (o directorio del archivo local)
	Source           contract.SourceID
	Truncated        bool // el crawler ya recortó el cuerpo al techo del documento
	MaxDocumentBytes int64
	MaxReferences    int
	MaxNodes         int
	MaxURLLength     int
	// MinConfidence es el umbral de detección efectivo (detect.min_confidence).
	// Cero usa el default del detector: el extractor no fija umbrales propios.
	MinConfidence float64
	// SniffBytes es el techo de detección (`limits.sniff_bytes`). Cero usa el
	// default documentado; el extractor no fija un techo propio.
	SniffBytes int
}

// Reference es una URL extraída de un documento. Resolved solo es true cuando era
// relativa y se resolvió contra la base correcta; una URL absoluta se conserva
// byte a byte.
type Reference struct {
	URL      string
	Origin   string // a.href, link.href, img.src, source.srcset, text, …
	Resolved bool
}

// ExtractionResult describe el desenlace de extraer un documento. No descarga, no
// valida canales y no decide exportación. El extractor nunca devuelve error: cada
// desenlace queda descrito por State, Code y Class (10 §1.1, conversión única).
type ExtractionResult struct {
	Kind       contract.Kind
	Document   string
	State      CatalogExtractionState
	Class      contract.ErrorClass
	References []Reference
	Channels   []contract.Channel
	Charset    string
	Warnings   []string
	Code       string
	Truncated  bool
	Dropped    int
	// ReferencesOmitted cuenta solo las referencias cortadas por maxRefs; se
	// suma a Dropped para hacer visible el límite de 500 (DEF-16).
	ReferencesOmitted int
	// H3/H4 se conservan por separado (DEF-15): un documento puede tener
	// referencias y no canales sin que eso sea una extracción vacía genérica.
	HasReferences    bool   `json:"has_references"`
	HasChannels      bool   `json:"has_channels"`
	ExtractionReason string `json:"extraction_reason,omitempty"`
	// Diagnostic lleva fase, código, posición y muestra redactada (DEF-17).
	Diagnostic Diagnostic `json:"diagnostic,omitempty"`
}

// Diagnostic es el contexto de observación de un fallo de extracción. Nunca
// contiene secretos: la muestra pasa por redactSample antes de guardarse.
type Diagnostic struct {
	Phase    string `json:"phase"`
	Code     string `json:"code"`
	Position int    `json:"position"`
	Sample   string `json:"sample,omitempty"`
}

// Extract decodifica, detecta y extrae un documento acotado. El resultado refleja
// el estado C del eje de extracción y el código estable del desenlace.
func Extract(in ExtractionInput) (res ExtractionResult) {
	defer res.finalizeH3H4()
	maxDoc := in.MaxDocumentBytes
	if maxDoc <= 0 {
		maxDoc = DefaultMaxDocumentBytes
	}
	maxRefs := in.MaxReferences
	if maxRefs <= 0 {
		maxRefs = DefaultMaxReferences
	}
	maxNodes := in.MaxNodes
	if maxNodes <= 0 {
		maxNodes = DefaultMaxParserNodes
	}
	maxURL := in.MaxURLLength
	if maxURL <= 0 {
		maxURL = DefaultMaxURLLength
	}

	res = ExtractionResult{State: ExtractEmpty}
	body := in.Body
	// El crawler ya recorta al techo (10 §1.1: size_exceeded = truncar). El extractor
	// procesa ese prefijo acotado y lo declara truncado: nunca presenta el resultado
	// como completo.
	if int64(len(body)) > maxDoc {
		body = body[:maxDoc]
		res.Truncated = true
		res.setCode("size_exceeded")
		res.setDiagnostic("transport", "size_exceeded", body, 0)
	}
	if in.Truncated {
		res.Truncated = true
		res.setCode("size_exceeded")
		res.setDiagnostic("transport", "size_exceeded", body, 0)
	}

	hdr := http.Header{}
	if in.ContentType != "" {
		hdr.Set("Content-Type", in.ContentType)
	}
	det := detect.NewWithSniff(in.MinConfidence, in.SniffBytes).Detect(body, hdr, "")
	res.Kind = det.Kind

	// W3U es un formato no soportado (D8): se reconoce para rechazarlo con precisión.
	// La firma es la misma que usa la validación de fuentes, así el mismo documento no
	// recibe dos clases distintas. No genera canales y jamás se marca «incompatible».
	if w3u.Detect(body) || evidenceMentions(det.Evidence, "w3u") {
		res.Document = "w3u"
		res.State = ExtractUnsupportedFormat
		res.setCode("unsupported_format")
		res.setDiagnostic("detect", "unsupported_format", body, 0)
		res.Warnings = append(res.Warnings, "extract.w3u_unsupported")
		return res
	}

	if isHTMLDocument(body, in.ContentType) {
		return extractHTML(in, body, res, maxRefs, maxNodes, maxURL)
	}

	switch det.Kind {
	case contract.KindPlaylistM3U:
		res.Document = "playlist"
		pl, err := m3u.Parse(bytes.NewReader(body), contract.ParseOptions{Base: in.BaseURL, Source: in.Source})
		if err != nil {
			res.State = ExtractParseError
			res.setCode("parse_error")
			res.setDiagnostic("m3u.parse", "parse_error", body, 0)
			return res
		}
		res.Channels = pl.Channels
		if len(pl.Channels) > 0 {
			res.State = ExtractExtracted
		} else if res.Code != "size_exceeded" {
			// Diferenciar cabecera M3U sin ninguna línea de contenido (header_only),
			// lista declarada sin entradas (empty_list) y entrada incompleta
			// (#EXTINF sin URL o URL huérfana). Un documento truncado conserva
			// size_exceeded como diagnóstico primero.
			switch {
			case pl.Stats.Skipped > 0:
				res.State = ExtractParseError
				res.setCode("incomplete_entry")
				res.setDiagnostic("m3u.parse", "incomplete_entry", body, 0)
			case m3uHeaderOnly(body):
				res.State = ExtractEmpty
				res.setCode("header_only")
				res.setDiagnostic("m3u.parse", "header_only", body, 0)
			default:
				res.State = ExtractEmpty
				res.setCode("empty_list")
				res.setDiagnostic("m3u.parse", "empty_list", body, 0)
			}
		}
	case contract.KindHLSMaster:
		// Un manifiesto no es una lista de canales: C=empty salvo que un contrato
		// posterior defina lo contrario. Nunca se inventan canales desde variantes.
		res.Document = "hls_master"
		if _, err := hls.ParseMaster(in.BaseURL, bytes.NewReader(body)); err != nil {
			res.State = ExtractParseError
			res.setCode("parse_error")
			res.setDiagnostic("hls.master.parse", "parse_error", body, 0)
		}
	case contract.KindHLSMedia:
		res.Document = "hls_media"
		if _, err := hls.ParseMedia(in.BaseURL, bytes.NewReader(body)); err != nil {
			res.State = ExtractParseError
			res.setCode("parse_error")
			res.setDiagnostic("hls.media.parse", "parse_error", body, 0)
		}
	case contract.KindDASHManifest:
		res.Document = "dash"
		if _, err := dash.Parse(in.BaseURL, bytes.NewReader(body)); err != nil {
			res.State = ExtractParseError
			res.setCode("parse_error")
			res.setDiagnostic("dash.parse", "parse_error", body, 0)
		}
	case contract.KindMPEGTS:
		res.Document = "mpegts"
	case contract.KindXMLTV:
		res.Document = "xmltv"
		if _, err := epg.Parse(bytes.NewReader(body), maxRefs); err != nil {
			res.State = ExtractParseError
			res.setCode("parse_error")
			res.setDiagnostic("xmltv.parse", "parse_error", body, 0)
		}
	case contract.KindDirectStream:
		res.Document = "direct_stream"
	case contract.KindXtreamCatalog:
		// Un catálogo JSON Xtream no tiene parser en el descubrimiento: se nombra la
		// carencia con precisión en lugar de tratarlo como documento inválido.
		res.Document = "json_catalog"
		res.State = ExtractUnsupportedFormat
		res.setCode("unsupported_format")
		res.setDiagnostic("detect", "unsupported_format", body, 0)
		res.Warnings = append(res.Warnings, "extract.json_catalog_unsupported")
	default:
		res.Document = "unknown"
		res.State = ExtractParseError
		res.setCode("not_a_list")
		res.setDiagnostic("detect", "not_a_list", body, 0)
	}
	return res
}

// finalizeH3H4 conserva los hechos observables por separado: H3 (había
// referencias) y H4 (había canales). No cambia el enum de estados ni la
// precedencia de classify; solo añade un motivo verificable.
func (r *ExtractionResult) finalizeH3H4() {
	r.HasReferences = len(r.References) > 0
	r.HasChannels = len(r.Channels) > 0
	switch {
	case r.HasReferences && r.HasChannels:
		r.ExtractionReason = "channels_extracted"
	case r.HasReferences && !r.HasChannels:
		r.ExtractionReason = "references_without_channels"
	case !r.HasReferences && r.HasChannels:
		r.ExtractionReason = "channels_without_references"
	default:
		r.ExtractionReason = "no_references_no_channels"
	}
}

// setDiagnostic registra fase, código, posición y una muestra redactada.
func (r *ExtractionResult) setDiagnostic(phase, code string, body []byte, pos int) {
	if r.Diagnostic.Code != "" {
		return
	}
	if pos < 0 {
		pos = 0
	}
	if pos > len(body) {
		pos = len(body)
	}
	end := pos + 96
	if end > len(body) {
		end = len(body)
	}
	r.Diagnostic = Diagnostic{
		Phase: phase, Code: code, Position: pos, Sample: redactSample(string(body[pos:end])),
	}
}

// redactSample aplica D6 también al diagnóstico: URLs completas y valores de
// claves sensibles se tapan antes de persistir la muestra.
func redactSample(s string) string {
	if s == "" {
		return ""
	}
	fields := strings.Fields(s)
	for i, f := range fields {
		if strings.Contains(f, "://") {
			fields[i] = contract.Redact(f)
			continue
		}
		if key, _, ok := strings.Cut(f, "="); ok {
			lower := strings.ToLower(key)
			if strings.Contains(lower, "token") || strings.Contains(lower, "secret") ||
				strings.Contains(lower, "password") || strings.Contains(lower, "pass") ||
				strings.Contains(lower, "key") {
				fields[i] = key + "=***"
			}
		}
	}
	return strings.Join(fields, " ")
}

// setCode fija el primer código y su clase de error (conversión única, 10 §1.1).
func (r *ExtractionResult) setCode(code string) {
	if r.Code != "" {
		return
	}
	r.Code = code
	r.Class = classForCode(code)
}

// classForCode es el único punto donde un motivo del extractor se convierte en
// contract.ErrorClass (10 §1.1).
func classForCode(code string) contract.ErrorClass {
	switch code {
	case "size_exceeded":
		return contract.ClassLimit
	case "content_type_not_allowed", "unsupported_format", "scheme_not_allowed":
		return contract.ClassUnsupported
	case "parse_error", "not_a_list", "doc.depth_exceeded", "incomplete_entry", "header_only", "empty_list":
		return contract.ClassFormat
	case "":
		return ""
	default:
		return contract.ClassInternal
	}
}

func isHTMLDocument(body []byte, contentType string) bool {
	ct := strings.ToLower(contentType)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	ct = strings.TrimSpace(ct)
	if ct == "text/html" || ct == "application/xhtml+xml" {
		return true
	}
	head := body
	if len(head) > 512 {
		head = head[:512]
	}
	lower := bytes.ToLower(head)
	return bytes.HasPrefix(lower, []byte("<!doctype html")) || bytes.HasPrefix(lower, []byte("<html"))
}

// extractHTML decodifica el charset antes del parser, resuelve <base> y recorre el
// árbol una sola vez con contadores de profundidad, nodos y referencias.
func extractHTML(in ExtractionInput, body []byte, res ExtractionResult, maxRefs, maxNodes, maxURL int) ExtractionResult {
	res.Document = "html"
	res.Kind = contract.KindUnknown

	decoded, name, certain, derr := decodeHTML(body, in.ContentType, in.MaxDocumentBytes)
	res.Charset = name
	if derr != nil || !certain || name == "" {
		res.Warnings = append(res.Warnings, "extract.charset_unknown")
	}

	doc, err := html.Parse(bytes.NewReader(decoded))
	if err != nil {
		// x/net/html aborta con «open stack of elements exceeds 512 nodes»: ese
		// límite ES el anidamiento máximo del contrato (04 §2.1, §6), no un fallo
		// genérico de parseo. Se nombra con su código propio.
		if isDepthError(err) {
			res.State = ExtractParseError
			res.setCode("doc.depth_exceeded")
			res.setDiagnostic("html.parse", "doc.depth_exceeded", decoded, 0)
			return res
		}
		res.State = ExtractParseError
		res.setCode("parse_error")
		res.setDiagnostic("html.parse", "parse_error", decoded, 0)
		return res
	}
	if exceeded := depthExceeded(doc, parseDepthLimit); exceeded {
		res.State = ExtractParseError
		res.setCode("doc.depth_exceeded")
		res.setDiagnostic("html.parse", "doc.depth_exceeded", decoded, 0)
		return res
	}

	base := in.BaseURL
	if b := firstBaseHref(doc); b != "" {
		base = urlutil.Resolve(base, b)
	}

	refs, dropped, flags := collectReferences(doc, base, maxRefs, maxNodes, maxURL)
	res.References = refs
	res.Dropped = dropped + flags.omitted
	res.ReferencesOmitted = flags.omitted
	if flags.referencesTruncated {
		res.Warnings = append(res.Warnings, "extract.references_truncated")
		res.Truncated = true
		res.setCode("size_exceeded")
		res.setDiagnostic("html.collect", "size_exceeded", decoded, 0)
	}
	if flags.nodesTruncated {
		res.Warnings = append(res.Warnings, "extract.nodes_exceeded")
		res.Truncated = true
		res.setCode("size_exceeded")
		res.setDiagnostic("html.collect", "size_exceeded", decoded, 0)
	}
	if flags.urlTooLong {
		res.Warnings = append(res.Warnings, "extract.url_too_long")
		res.setCode("size_exceeded")
		res.setDiagnostic("html.collect", "size_exceeded", decoded, 0)
	}
	if len(refs) > 0 {
		res.State = ExtractExtracted
	} else {
		res.State = ExtractEmpty
	}
	return res
}

// decodeHTML aplica el orden de 04 §3.1: BOM, Content-Type, <meta> y fallback UTF-8
// con reemplazo U+FFFD. Un charset desconocido nunca aborta el documento.
func decodeHTML(body []byte, contentType string, maxDoc int64) ([]byte, string, bool, error) {
	_, name, certain := charset.DetermineEncoding(body, contentType)
	r, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err != nil {
		return utf8Replacement(body), name, certain, err
	}
	if name == "" {
		name = "utf-8"
	}
	limit := int64(len(body))
	if maxDoc > 0 && maxDoc < limit {
		limit = maxDoc
	}
	decoded, rerr := io.ReadAll(io.LimitReader(r, limit+1))
	if rerr != nil {
		// Un error de decodificación no invalida el documento: se continúa con el
		// prefijo legible y se registra la advertencia.
		return decoded, name, certain, rerr
	}
	if int64(len(decoded)) > limit {
		decoded = decoded[:limit]
	}
	return decoded, name, certain, nil
}

// utf8Replacement interpreta los bytes como UTF-8 sustituyendo cada secuencia
// inválida por U+FFFD, sin descartar el resto del documento.
func utf8Replacement(body []byte) []byte {
	out := make([]byte, 0, len(body)+8)
	for len(body) > 0 {
		r, size := utf8.DecodeRune(body)
		if r == utf8.RuneError && size == 1 {
			out = append(out, "\uFFFD"...)
			body = body[1:]
			continue
		}
		out = append(out, body[:size]...)
		body = body[size:]
	}
	return out
}

// isDepthError reconoce el límite de anidamiento del parser (512 elementos en la
// pila abierta). Es el mismo número que el contrato, no una coincidencia: si el
// parser lo cambiara, el límite contractual seguiría aplicándose por depthExceeded.
func isDepthError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "open stack of elements exceeds")
}

// depthExceeded informa si el árbol supera el anidamiento permitido. Usa una pila
// explícita: un documento hostil no puede agotar la pila del proceso.
func depthExceeded(root *html.Node, limit int) bool {
	type frame struct {
		n     *html.Node
		depth int
	}
	stack := []frame{{root, 0}}
	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if f.depth > limit {
			return true
		}
		for c := f.n.FirstChild; c != nil; c = c.NextSibling {
			stack = append(stack, frame{c, f.depth + 1})
		}
	}
	return false
}

// firstBaseHref devuelve el primer <base href> del documento, si lo hay.
func firstBaseHref(root *html.Node) string {
	stack := []*html.Node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "base") {
			for _, a := range n.Attr {
				if strings.EqualFold(a.Key, "href") {
					if v := strings.TrimSpace(a.Val); v != "" {
						return v
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			stack = append(stack, c)
		}
	}
	return ""
}

type refFlags struct {
	referencesTruncated bool
	nodesTruncated      bool
	urlTooLong          bool
	omitted             int // referencias omitidas por el tope (límite de 500)
}

// collectReferences recorre el árbol en orden de documento (pre-orden, pila
// explícita) y aplica 04 §5: lista cerrada de atributos, resolución contra la base
// correcta, dedupe por huella, tope de referencias y longitud máxima.
func collectReferences(root *html.Node, base string, maxRefs, maxNodes, maxURL int) ([]Reference, int, refFlags) {
	var (
		refs    []Reference
		dropped int
		flags   refFlags
		nodes   int
		seen    = map[string]struct{}{}
	)

	add := func(raw, origin string) {
		if flags.referencesTruncated {
			flags.omitted++
			return
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		if hasForeignScheme(raw) {
			dropped++
			return
		}
		resolved := raw
		if !urlutil.IsAbsolute(raw) {
			if base == "" {
				dropped++
				return
			}
			rel := raw
			if hostPortRef(raw) {
				// «host:puerto/ruta» no declara esquema: url.Parse lo leería como
				// esquema «host» y la referencia se perdería. Se resuelve como ruta
				// relativa (RFC 3986 §4.2) anteponiendo «./».
				rel = "./" + raw
			}
			resolved = urlutil.Resolve(base, rel)
		}
		if err := urlutil.CheckScheme(resolved); err != nil {
			dropped++
			return
		}
		if len(resolved) > maxURL {
			flags.urlTooLong = true
			dropped++
			return
		}
		fp := contract.Fingerprint(resolved)
		if _, ok := seen[fp]; ok {
			return
		}
		seen[fp] = struct{}{}
		if len(refs) >= maxRefs {
			flags.referencesTruncated = true
			flags.omitted++
			return
		}
		refs = append(refs, Reference{URL: resolved, Origin: origin, Resolved: resolved != raw})
	}

	stack := []*html.Node{root}
	for len(stack) > 0 && !flags.nodesTruncated {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		nodes++
		if nodes > maxNodes {
			flags.nodesTruncated = true
			break
		}
		if n.Type == html.ElementNode {
			name := strings.ToLower(n.Data)
			switch name {
			case "a", "link":
				add(attrValue(n, "href"), name+".href")
			case "img", "script", "video", "audio":
				add(attrValue(n, "src"), name+".src")
			case "source":
				add(attrValue(n, "src"), "source.src")
				if srcset := attrValue(n, "srcset"); srcset != "" {
					for _, part := range strings.Split(srcset, ",") {
						if fields := strings.Fields(part); len(fields) > 0 {
							add(fields[0], "source.srcset")
						}
					}
				}
			}
		} else if n.Type == html.TextNode {
			for _, u := range textURLs(n.Data) {
				add(u, "text")
			}
		}
		// Empujar en orden inverso conserva el orden de aparición al desapilar.
		var children []*html.Node
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			children = append(children, c)
		}
		for i := len(children) - 1; i >= 0; i-- {
			stack = append(stack, children[i])
		}
	}
	return refs, dropped, flags
}

func attrValue(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

// hasForeignScheme detecta esquemas como javascript:, mailto: o data: antes de
// resolver: url.Parse los trataría como referencias relativas.
func hasForeignScheme(raw string) bool {
	if hostPortRef(raw) {
		// Un puerto no es un esquema: «host:8080/path» se resuelve contra la base.
		return false
	}
	i := strings.IndexByte(raw, ':')
	if i <= 0 {
		return false
	}
	head := raw[:i]
	if strings.ContainsAny(head, "/?#") {
		return false
	}
	if strings.EqualFold(head, "http") || strings.EqualFold(head, "https") {
		return false
	}
	// Un esquema empieza por letra y continúa con letras, dígitos, «+», «-» o «.».
	for j, r := range head {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9' && j > 0, r == '+', r == '-', r == '.':
			if j == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// hostPortRef informa si raw tiene forma «host:puerto» o «host:puerto/ruta» sin
// esquema declarado. El prefijo tras «:» debe ser numérico y terminar ahí o en «/»,
// «?» o «#»; «http:8080/x» y «mailto:a@b» no califican.
func hostPortRef(raw string) bool {
	i := strings.IndexByte(raw, ':')
	if i <= 0 {
		return false
	}
	head := raw[:i]
	if strings.ContainsAny(head, "/?#") {
		return false
	}
	if strings.EqualFold(head, "http") || strings.EqualFold(head, "https") {
		return false
	}
	rest := raw[i+1:]
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	if digits == 0 {
		return false
	}
	return digits == len(rest) || strings.ContainsRune("/?#", rune(rest[digits]))
}

// evidenceMentions informa si alguna evidencia nombra el término (sin distinguir
// mayúsculas). Se usa para alinear el extractor con el detector.
func evidenceMentions(ev []string, needle string) bool {
	for _, e := range ev {
		if strings.Contains(strings.ToLower(e), needle) {
			return true
		}
	}
	return false
}

// textURLs extrae URLs http(s) literales de un nodo de texto. No interpreta
// entidades ni resuelve nada: el texto ya viene decodificado por el parser.
func textURLs(s string) []string {
	var out []string
	lower := strings.ToLower(s)
	off := 0
	for off < len(s) {
		best := -1
		for _, prefix := range []string{"http://", "https://"} {
			if i := strings.Index(lower[off:], prefix); i >= 0 {
				if best < 0 || i < best {
					best = i
				}
			}
		}
		if best < 0 {
			break
		}
		start := off + best
		end := start
		for end < len(s) && !isURLStop(s[end]) {
			end++
		}
		if end > start {
			out = append(out, s[start:end])
		}
		if end == start {
			end = start + 1
		}
		off = end
	}
	return out
}

func isURLStop(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '"', '\'', '<', '>', '(', ')', '[', ']', ',', ';':
		return true
	}
	return false
}

// m3uHeaderOnly informa si el documento M3U contiene solo la cabecera #EXTM3U y
// líneas vacías, sin comentarios, directivas ni entradas. No sustituye al parser:
// solo elige el diagnóstico cuando el parser devolvió cero canales.
func m3uHeaderOnly(body []byte) bool {
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if bytes.EqualFold(line, []byte("#EXTM3U")) {
			continue
		}
		return false
	}
	return true
}
