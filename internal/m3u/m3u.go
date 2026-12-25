// Package m3u implementa el parser y el escritor de listas M3U aprobados.
// Una entrada es un bloque ordenado de directivas más una URL, no solo metadatos.
package m3u

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/urlutil"
)

const maxLineBytes = 4 << 20 // una línea patológica no debe tumbar el proceso

// Parser implementa contract.Parser.
type Parser struct{}

// NewParser construye el parser M3U.
func NewParser() *Parser { return &Parser{} }

// Parse implementa contract.Parser emitiendo canales en orden.
func (p *Parser) Parse(ctx context.Context, r io.Reader, opt contract.ParseOptions, emit contract.Sink) (contract.ParseStats, error) {
	pl, err := Parse(r, opt)
	if err != nil {
		return contract.ParseStats{}, err
	}
	if emit != nil {
		for _, ch := range pl.Channels {
			if err := ctx.Err(); err != nil {
				return pl.Stats, err
			}
			if err := emit(ch); err != nil {
				return pl.Stats, err
			}
		}
	}
	return pl.Stats, nil
}

// Parse interpreta una lista completa en memoria.
func Parse(r io.Reader, opt contract.ParseOptions) (*contract.Playlist, error) {
	pl := &contract.Playlist{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxLineBytes)

	var pending *contract.Channel
	var pre []contract.Directive
	lineNo, seq := 0, 0
	firstLine, sawHeader := true, false

	flushIncomplete := func() {
		if pending != nil {
			pl.Stats.Skipped++
			pending = nil
		}
	}

	for sc.Scan() {
		lineNo++
		line := sc.Text()
		if firstLine {
			line = strings.TrimPrefix(line, "\ufeff")
			firstLine = false
		}
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if strings.HasPrefix(trimmed, "#") {
			upper := strings.ToUpper(trimmed)
			switch {
			case strings.HasPrefix(upper, "#EXTM3U"):
				sawHeader = true
				if rest := strings.TrimSpace(trimmed[len("#EXTM3U"):]); rest != "" {
					pl.Header = append(pl.Header, contract.Directive{
						Tag: "#EXTM3U", Value: rest, Class: contract.DirectiveMetadata, Line: lineNo,
					})
				}
			case strings.HasPrefix(upper, "#EXTINF"):
				flushIncomplete()
				ch := parseEXTINF(line, lineNo, opt.Source)
				for _, d := range pre {
					ApplyHeaders(&ch, d)
				}
				ch.Directives = append(ch.Directives, pre...)
				pre = nil
				pending = &ch
			default:
				d := ClassifyDirective(trimmed, lineNo)
				if pending != nil {
					pending.Directives = append(pending.Directives, d)
					ApplyHeaders(pending, d)
				} else {
					// Las directivas entre entradas pertenecen a la siguiente; si no
					// aparece ninguna, terminan como directivas finales.
					pre = append(pre, d)
				}
			}
			continue
		}

		// Línea de URL.
		if pending == nil {
			// URL huérfana: se cuenta y se reporta; no se inventa una entrada.
			pl.Stats.Skipped++
			continue
		}
		seq++
		ch := *pending
		pending = nil
		ch.Seq = seq
		ch.RawURL = trimmed
		ch.URL = urlutil.Resolve(opt.Base, trimmed)
		if ch.Source.Kind == "" {
			ch.Source = opt.Source
		}
		pl.Channels = append(pl.Channels, ch)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("m3u: lectura: %w", err)
	}
	flushIncomplete()
	pl.Trailer = append(pl.Trailer, pre...)
	if !sawHeader {
		return nil, fmt.Errorf("m3u: falta la cabecera #EXTM3U")
	}
	pl.Stats.Entries = len(pl.Channels)
	return pl, nil
}

// parseEXTINF separa duración, atributos y nombre de una línea #EXTINF.
func parseEXTINF(line string, lineNo int, src contract.SourceID) contract.Channel {
	ch := contract.Channel{RawEXTINF: line, Line: lineNo, Source: src}
	rest := line
	if i := strings.IndexByte(line, ':'); i >= 0 {
		rest = line[i+1:]
	}
	meta, name := rest, ""
	if i := indexTopLevelComma(rest); i >= 0 {
		meta, name = rest[:i], rest[i+1:]
	}
	ch.Name = name
	attrs := ""
	if j := strings.IndexAny(meta, " \t"); j >= 0 {
		attrs = meta[j+1:]
	}
	ch.Attrs = ParseAttrs(attrs)
	return ch
}

// indexTopLevelComma devuelve la primera coma fuera de comillas, o -1.
// Dentro de comillas respeta las escapes \" y \\ del formato del escritor.
func indexTopLevelComma(s string) int {
	inQuote := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if inQuote && i+1 < len(s) {
				i++
			}
		case '"':
			inQuote = !inQuote
		case ',':
			if !inQuote {
				return i
			}
		}
	}
	return -1
}

// ParseAttrs interpreta pares clave=valor de #EXTINF preservando orden y repeticiones.
func ParseAttrs(s string) []contract.Attribute {
	var out []contract.Attribute
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		start := i
		for i < len(s) && s[i] != '=' && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		key := s[start:i]
		if i < len(s) && s[i] == '=' {
			i++
			var val string
			if i < len(s) && s[i] == '"' {
				i++
				var sb strings.Builder
				for i < len(s) && s[i] != '"' {
					if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
						sb.WriteByte(s[i+1])
						i += 2
						continue
					}
					sb.WriteByte(s[i])
					i++
				}
				val = sb.String()
				if i < len(s) {
					i++
				}
			} else {
				vs := i
				for i < len(s) && s[i] != ' ' && s[i] != '\t' {
					i++
				}
				val = s[vs:i]
			}
			out = append(out, contract.Attribute{Key: key, Value: val})
			continue
		}
		if key != "" {
			out = append(out, contract.Attribute{Key: key})
		} else {
			i++
		}
	}
	return out
}

// ClassifyDirective decide la clase de una línea que empieza con '#'.
func ClassifyDirective(line string, lineNo int) contract.Directive {
	tag, value, _ := strings.Cut(line, ":")
	d := contract.Directive{Tag: strings.ToUpper(strings.TrimSpace(tag)), Value: value, Line: lineNo}
	switch d.Tag {
	case "#EXTVLCOPT", "#EXTHTTP":
		d.Class = contract.DirectiveTransport
	case "#EXTGRP":
		d.Class = contract.DirectiveMetadata
	case "#KODIPROP":
		d.Class = contract.DirectiveUnsupported
	default:
		if strings.HasPrefix(d.Tag, "#EXT-X-") {
			d.Class = contract.DirectiveUnsupported
		} else {
			d.Class = contract.DirectiveComment
		}
	}
	return d
}

// ApplyHeaders deriva las cabeceras HTTP exigidas por una directiva de transporte.
func ApplyHeaders(ch *contract.Channel, d contract.Directive) {
	if d.Class != contract.DirectiveTransport {
		return
	}
	switch d.Tag {
	case "#EXTVLCOPT":
		k, v, ok := strings.Cut(d.Value, "=")
		if !ok {
			return
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "http-user-agent":
			ch.HTTP.UserAgent = v
		case "http-referrer", "http-referer":
			ch.HTTP.Referer = v
		}
	case "#EXTHTTP":
		for _, kv := range parseHeaderJSON(d.Value) {
			switch strings.ToLower(kv[0]) {
			case "user-agent":
				ch.HTTP.UserAgent = kv[1]
			case "referer", "referrer":
				ch.HTTP.Referer = kv[1]
			default:
				ch.HTTP.Extra = append(ch.HTTP.Extra, kv)
			}
		}
	}
}

// parseHeaderJSON lee un objeto JSON preservando el orden de las claves.
func parseHeaderJSON(s string) [][2]string {
	dec := json.NewDecoder(strings.NewReader(s))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil
	}
	var out [][2]string
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return out
		}
		k, _ := kt.(string)
		var v string
		if err := dec.Decode(&v); err != nil {
			return out
		}
		out = append(out, [2]string{k, v})
	}
	return out
}

// HasUnsupported informa si la entrada arrastra una directiva que impide exportarla.
func HasUnsupported(ch contract.Channel) bool {
	for _, d := range ch.Directives {
		if d.Class == contract.DirectiveUnsupported {
			return true
		}
	}
	return false
}

// ShouldExport decide si una directiva se re-emite (política de preservación aprobada).
func ShouldExport(d contract.Directive) bool {
	switch d.Class {
	case contract.DirectiveTransport:
		if d.Tag == "#EXTVLCOPT" {
			k, _, _ := strings.Cut(d.Value, "=")
			switch strings.ToLower(strings.TrimSpace(k)) {
			case "http-user-agent", "http-referrer", "http-referer":
				return true
			}
			return false
		}
		return d.Tag == "#EXTHTTP"
	case contract.DirectiveMetadata:
		return d.Tag == "#EXTGRP"
	case contract.DirectiveComment:
		return true
	}
	return false
}

// SanitizeMetadata normaliza un valor de metadato para una línea M3U: garantiza
// UTF-8 válido y reemplaza caracteres de control (incluidos CR/LF/TAB) por un
// espacio. Conserva el resto de caracteres, incluidas comillas, barras y Unicode.
func SanitizeMetadata(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\r' || r == '\n' || r == '\t' || unicode.IsControl(r) {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func hasControl(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if r == '\r' || r == '\n' || r == '\t' || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// validAttrKey acepta solo claves de atributo que no pueden romper la sintaxis
// clave="valor" de #EXTINF.
func validAttrKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

// escapeQuotedValue escapa barras y comillas para el valor entrecomillado de un
// atributo M3U; el parser invierte exactamente estas dos secuencias.
func escapeQuotedValue(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	return strings.ReplaceAll(v, `"`, `\"`)
}

// SynthesizeEXTINF construye una línea #EXTINF de una sola línea desde los
// metadatos tipados del canal. Es la política única que usan el writer, Xtream y
// el planificador de exportación: nunca confía en un RawEXTINF externo. Los
// caracteres de control se neutralizan y las comillas/barras se escapan; una
// clave de atributo sintácticamente inválida se rechaza de forma explícita.
func SynthesizeEXTINF(name string, attrs []contract.Attribute) (string, error) {
	var b strings.Builder
	b.WriteString("#EXTINF:-1")
	for _, a := range attrs {
		key := strings.TrimSpace(a.Key)
		if !validAttrKey(key) {
			return "", fmt.Errorf("m3u: atributo inválido %q", a.Key)
		}
		b.WriteByte(' ')
		b.WriteString(key)
		b.WriteString(`="`)
		b.WriteString(escapeQuotedValue(SanitizeMetadata(a.Value)))
		b.WriteByte('"')
	}
	b.WriteByte(',')
	b.WriteString(SanitizeMetadata(name))
	return b.String(), nil
}

// serializeDirective normaliza una directiva exportable a una única línea. Las
// etiquetas desconocidas que no son comentarios se rechazan; los comentarios
// conservan espacios pero pierden caracteres de control.
func serializeDirective(d contract.Directive) (string, error) {
	if d.Class == contract.DirectiveComment {
		line := SanitizeMetadata(d.Raw())
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			return "", fmt.Errorf("m3u: comentario inválido %q", d.Raw())
		}
		return line, nil
	}
	tag := strings.TrimSpace(d.Tag)
	if tag == "" || tag[0] != '#' || strings.ContainsAny(tag, " \t\r\n:") || hasControl(tag) {
		return "", fmt.Errorf("m3u: directiva inválida %q", d.Tag)
	}
	value := SanitizeMetadata(d.Value)
	if value == "" {
		return tag, nil
	}
	return tag + ":" + value, nil
}

func validateExportURL(raw string) error {
	if raw == "" {
		return fmt.Errorf("m3u: canal sin URL efectiva")
	}
	if hasControl(raw) {
		return fmt.Errorf("m3u: URL con caracteres de control")
	}
	if strings.HasPrefix(strings.TrimSpace(raw), "#") {
		return fmt.Errorf("m3u: URL que parece directiva")
	}
	return nil
}

// Writer serializa canales a M3U extendido.
type Writer struct{}

// Ext devuelve la extensión del artefacto.
func (Writer) Ext() string { return ".m3u" }

// Write serializa los canales en orden de Seq. La redacción no se aplica al artefacto.
func (Writer) Write(ctx context.Context, w io.Writer, chs []contract.Channel) error {
	ordered := make([]contract.Channel, len(chs))
	copy(ordered, chs)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Seq < ordered[j].Seq })

	bw := bufio.NewWriterSize(w, 64<<10)
	if _, err := bw.WriteString("#EXTM3U\n"); err != nil {
		return err
	}
	for _, ch := range ordered {
		if err := ctx.Err(); err != nil {
			return err
		}
		if HasUnsupported(ch) {
			continue
		}
		if err := validateExportURL(ch.URL); err != nil {
			return err
		}
		extinf, err := SynthesizeEXTINF(ch.Name, ch.Attrs)
		if err != nil {
			return fmt.Errorf("m3u: canal seq=%d: %w", ch.Seq, err)
		}
		if _, err := bw.WriteString(extinf); err != nil {
			return err
		}
		if err := bw.WriteByte('\n'); err != nil {
			return err
		}
		for _, d := range ch.Directives {
			if !ShouldExport(d) {
				continue
			}
			line, err := serializeDirective(d)
			if err != nil {
				return fmt.Errorf("m3u: canal seq=%d: %w", ch.Seq, err)
			}
			if _, err := bw.WriteString(line); err != nil {
				return err
			}
			if err := bw.WriteByte('\n'); err != nil {
				return err
			}
		}
		if _, err := bw.WriteString(ch.URL); err != nil {
			return err
		}
		if err := bw.WriteByte('\n'); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// Verify re-parsea el artefacto de forma independiente y comprueba los invariantes de I5.
// No confía en el writer: usa el parser del proyecto en modo estricto.
func Verify(r io.Reader, strict bool) (int, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return 0, fmt.Errorf("verificación: lectura: %w", err)
	}
	if strict && !utf8.Valid(data) {
		return 0, fmt.Errorf("verificación: artefacto no UTF-8")
	}
	pl, err := Parse(bytes.NewReader(data), contract.ParseOptions{})
	if err != nil {
		return 0, fmt.Errorf("verificación: %w", err)
	}
	if strict && pl.Stats.Skipped > 0 {
		return 0, fmt.Errorf("verificación: %d líneas descartadas", pl.Stats.Skipped)
	}
	if len(pl.Channels) == 0 {
		return 0, fmt.Errorf("verificación: artefacto sin entradas")
	}
	for _, ch := range pl.Channels {
		if ch.RawURL == "" || ch.URL == "" {
			return 0, fmt.Errorf("verificación: entrada seq=%d sin URL", ch.Seq)
		}
		if !strict {
			continue
		}
		if hasControl(ch.Name) || hasControl(ch.RawURL) || hasControl(ch.URL) {
			return 0, fmt.Errorf("verificación: entrada seq=%d con caracteres de control", ch.Seq)
		}
		for _, a := range ch.Attrs {
			if !validAttrKey(strings.TrimSpace(a.Key)) || hasControl(a.Value) {
				return 0, fmt.Errorf("verificación: entrada seq=%d con atributo inválido", ch.Seq)
			}
		}
		for _, d := range ch.Directives {
			if hasControl(d.Tag) || hasControl(d.Value) {
				return 0, fmt.Errorf("verificación: entrada seq=%d con directiva inválida", ch.Seq)
			}
		}
	}
	return len(pl.Channels), nil
}
