// Package dash interpreta manifiestos MPD (ISO/IEC 23009-1). El formato se decide por
// el elemento raíz <MPD>, nunca por la extensión. Un MPD válido solo habilita L3: este
// paquete no concluye nada sobre reproducción.
package dash

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/urlutil"
)

// maxSegmentsPerRepresentation acota manifiestos patológicos con repeticiones enormes.
const maxSegmentsPerRepresentation = 10000

// Representation es una representación seleccionable del MPD.
type Representation struct {
	ID             string
	MimeType       string
	Bandwidth      int
	BaseURL        string // base efectiva tras resolver la cadena MPD -> AdaptationSet -> Representation
	Initialization string // segmento de inicialización ya resuelto; vacío si no se declara
	SegmentURLs    []string
	// SegmentDurations es paralelo a SegmentURLs: duración declarada de cada
	// segmento de media cuando el manifiesto la aporta (SegmentTimeline o
	// SegmentList@duration). Cero significa duración desconocida.
	SegmentDurations []time.Duration
	Timescale        uint64 // declarada por SegmentTemplate/SegmentList; 1 si no se declara, 0 si no aplica
	DRM              bool   // la representación o su AdaptationSet declaran <ContentProtection>
}

// Manifest es un MPD con sus representaciones aplanadas, en orden de aparición.
type Manifest struct {
	BaseURL         string // base efectiva del MPD, resuelta contra la base original
	Representations []Representation
}

// Parse interpreta un MPD completo. Rechaza cualquier XML cuya raíz no sea <MPD>.
func Parse(base string, r io.Reader) (Manifest, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return Manifest{}, apperr.Wrap(contract.ClassFormat, "parse", "dash.read", false, err)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if err := checkRoot(data); err != nil {
		return Manifest{}, err
	}

	var doc xmlMPD
	if err := xml.Unmarshal(data, &doc); err != nil {
		return Manifest{}, apperr.Wrap(contract.ClassFormat, "parse", "dash.invalid_xml", false, err)
	}

	m := Manifest{BaseURL: base}
	if raw := strings.TrimSpace(doc.BaseURL); raw != "" {
		m.BaseURL = urlutil.Resolve(base, raw)
	}
	for _, period := range doc.Periods {
		for _, set := range period.AdaptationSets {
			for _, node := range set.Representations {
				m.Representations = append(m.Representations, buildRepresentation(set, node, m.BaseURL))
			}
		}
	}
	return m, nil
}

// SelectRepresentation devuelve la representación de mayor BANDWIDTH; en empate gana la primera.
func (m Manifest) SelectRepresentation() (Representation, bool) {
	if len(m.Representations) == 0 {
		return Representation{}, false
	}
	best := m.Representations[0]
	for _, rep := range m.Representations[1:] {
		if rep.Bandwidth > best.Bandwidth {
			best = rep
		}
	}
	return best, true
}

// Segments devuelve el segmento de inicialización (si existe) y luego los de media.
func (r Representation) Segments() []string {
	out := make([]string, 0, len(r.SegmentURLs)+1)
	if r.Initialization != "" {
		out = append(out, r.Initialization)
	}
	out = append(out, r.SegmentURLs...)
	return out
}

// MediaSegments devuelve solo los segmentos de media, sin el de inicialización.
// L5 necesita dos segmentos consecutivos de media: el init no aporta timestamps.
func (r Representation) MediaSegments() []string {
	return r.SegmentURLs
}

// checkRoot valida el elemento raíz antes de unmarshal para distinguir "no es MPD"
// de un XML malformado, con códigos estables distintos.
func checkRoot(data []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return formatErr("dash.not_mpd", "XML sin elemento raíz")
		}
		if err != nil {
			return apperr.Wrap(contract.ClassFormat, "parse", "dash.invalid_xml", false, err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue // declaración, comentario, doctype o texto previo
		}
		if start.Name.Local != "MPD" {
			return formatErr("dash.not_mpd", "raíz <"+start.Name.Local+">; se esperaba <MPD>")
		}
		return nil
	}
}

func buildRepresentation(set xmlAdaptationSet, node xmlRepresentation, mpdBase string) Representation {
	// Cadena de bases DASH: MPD -> AdaptationSet -> Representation -> url original.
	base := mpdBase
	if raw := strings.TrimSpace(set.BaseURL); raw != "" {
		base = urlutil.Resolve(base, raw)
	}
	if raw := strings.TrimSpace(node.BaseURL); raw != "" {
		base = urlutil.Resolve(base, raw)
	}

	mime := node.MimeType
	if mime == "" {
		mime = set.MimeType
	}
	rep := Representation{
		ID:        node.ID,
		MimeType:  mime,
		Bandwidth: intValue(node.Bandwidth),
		BaseURL:   base,
		DRM:       len(node.ContentProtection) > 0 || len(set.ContentProtection) > 0,
	}

	// SegmentTemplate/SegmentList pueden declararse en AdaptationSet y heredarse.
	tpl := node.SegmentTemplate
	if tpl == nil {
		tpl = set.SegmentTemplate
	}
	list := node.SegmentList
	if list == nil {
		list = set.SegmentList
	}
	if tpl != nil {
		applyTemplate(&rep, tpl, base)
	}
	if list != nil {
		applyList(&rep, list, base)
	}
	return rep
}

func applyTemplate(rep *Representation, tpl *xmlSegmentTemplate, base string) {
	timescale := uint64(1)
	if v, ok := uintValue(tpl.Timescale); ok && v > 0 {
		timescale = v
	}
	rep.Timescale = timescale

	start := int64(1)
	if v, ok := intValueOK(tpl.StartNumber); ok && v >= 0 {
		start = v
	}

	if tpl.Initialization != "" {
		vars := templateVars(rep.ID, rep.Bandwidth, start, 0)
		// $Time$ solo tiene sentido con SegmentTimeline; sin ella no se inventa.
		if tpl.Timeline != nil && len(tpl.Timeline.S) > 0 {
			first, _ := firstTimelineTime(tpl.Timeline)
			vars["Time"] = strconv.FormatInt(first, 10)
		}
		if url, ok := expandTemplate(tpl.Initialization, vars); ok {
			rep.Initialization = urlutil.Resolve(base, url)
		}
	}
	if tpl.Media == "" {
		return
	}
	rep.SegmentURLs, rep.SegmentDurations = expandTimeline(base, tpl.Media, rep, start, tpl.Timeline)
}

func applyList(rep *Representation, list *xmlSegmentList, base string) {
	if rep.Timescale == 0 {
		timescale := uint64(1)
		if v, ok := uintValue(list.Timescale); ok && v > 0 {
			timescale = v
		}
		rep.Timescale = timescale
	}
	if rep.Initialization == "" && list.Initialization != nil {
		if raw := strings.TrimSpace(list.Initialization.SourceURL); raw != "" {
			rep.Initialization = urlutil.Resolve(base, raw)
		}
	}
	if len(rep.SegmentURLs) > 0 {
		return // el template ya enumeró la representación; no se duplican URLs
	}
	var segDur time.Duration
	if d, ok := intValueOK(list.Duration); ok && d > 0 && rep.Timescale > 0 {
		segDur = scaleDuration(d, rep.Timescale)
	}
	for _, item := range list.SegmentURLs {
		if len(rep.SegmentURLs) >= maxSegmentsPerRepresentation {
			return
		}
		raw := strings.TrimSpace(item.Media)
		if raw == "" {
			continue
		}
		rep.SegmentURLs = append(rep.SegmentURLs, urlutil.Resolve(base, raw))
		rep.SegmentDurations = append(rep.SegmentDurations, segDur)
	}
}

// expandTimeline expande @media de un SegmentTemplate sobre su SegmentTimeline.
// Sin timeline no se conoce la cantidad de segmentos: no se fabrican URLs. Devuelve
// URLs y duraciones paralelas; la duración de cada ocurrencia es @d / @timescale.
func expandTimeline(base, media string, rep *Representation, start int64, tl *xmlSegmentTimeline) ([]string, []time.Duration) {
	if tl == nil || len(tl.S) == 0 {
		return nil, nil
	}
	var urls []string
	var durations []time.Duration
	var cur int64
	timeSet := false
	number := start

	for _, s := range tl.S {
		if s.T != "" {
			if v, ok := intValueOK(s.T); ok {
				cur = v
				timeSet = true
			}
		}
		if !timeSet {
			cur = 0
			timeSet = true
		}
		var step int64
		if s.D != "" {
			if v, ok := intValueOK(s.D); ok {
				step = v
			}
		}
		reps := int64(1)
		if s.R != "" {
			if v, ok := intValueOK(s.R); ok && v > 0 {
				if v >= maxSegmentsPerRepresentation {
					reps = maxSegmentsPerRepresentation
				} else {
					reps = v + 1 // r repeticiones => r+1 ocurrencias
				}
			}
			// r = 0 o r = -1 (repetir hasta el fin del Period, desconocido): una ocurrencia.
		}
		if step <= 0 {
			reps = 1 // sin duración no hay forma de avanzar el timeline
		}
		for i := int64(0); i < reps; i++ {
			if len(urls) >= maxSegmentsPerRepresentation {
				return urls, durations
			}
			vars := templateVars(rep.ID, rep.Bandwidth, number, cur)
			url, ok := expandTemplate(media, vars)
			if !ok {
				return urls, durations
			}
			urls = append(urls, urlutil.Resolve(base, url))
			var dur time.Duration
			if step > 0 && rep.Timescale > 0 {
				dur = scaleDuration(step, rep.Timescale)
			}
			durations = append(durations, dur)
			cur += step
			number++
		}
	}
	return urls, durations
}

// scaleDuration convierte unidades de media a duración real usando el timescale.
func scaleDuration(units int64, timescale uint64) time.Duration {
	if units <= 0 || timescale == 0 {
		return 0
	}
	return time.Duration(float64(units) * float64(time.Second) / float64(timescale))
}

// templateVars prepara las variables DASH soportadas por este parser.
func templateVars(reprID string, bandwidth int, number, tm int64) map[string]string {
	return map[string]string{
		"RepresentationID": reprID,
		"Bandwidth":        strconv.Itoa(bandwidth),
		"Number":           strconv.FormatInt(number, 10),
		"Time":             strconv.FormatInt(tm, 10),
	}
}

// expandTemplate sustituye $Identificador$ y su formato de ancho opcional (%0Nd).
// Devuelve false si la plantilla usa un identificador no soportado o no disponible.
func expandTemplate(tpl string, vars map[string]string) (string, bool) {
	var b strings.Builder
	rest := tpl
	for {
		i := strings.IndexByte(rest, '$')
		if i < 0 {
			b.WriteString(rest)
			return b.String(), true
		}
		b.WriteString(rest[:i])
		rest = rest[i+1:]
		j := strings.IndexByte(rest, '$')
		if j < 0 {
			// '$' sin cierre: se conserva como literal.
			b.WriteString("$")
			b.WriteString(rest)
			return b.String(), true
		}
		expr := rest[:j]
		rest = rest[j+1:]

		name, format := expr, ""
		if k := strings.IndexByte(expr, '%'); k >= 0 {
			name, format = expr[:k], expr[k:]
		}
		value, ok := vars[name]
		if !ok {
			return "", false
		}
		if format != "" {
			formatted, ok := applyWidth(value, format)
			if !ok {
				return "", false
			}
			value = formatted
		}
		b.WriteString(value)
	}
}

// applyWidth aplica el formato $Identificador%0Nd$ de DASH.
func applyWidth(number, format string) (string, bool) {
	if format == "%d" {
		return number, true
	}
	if !strings.HasPrefix(format, "%0") || !strings.HasSuffix(format, "d") {
		return "", false
	}
	width, err := strconv.Atoi(format[2 : len(format)-1])
	if err != nil || width < 0 || width > 32 {
		return "", false
	}
	if len(number) >= width {
		return number, true
	}
	return strings.Repeat("0", width-len(number)) + number, true
}

// firstTimelineTime devuelve el primer instante del timeline: t del primer S o 0.
func firstTimelineTime(tl *xmlSegmentTimeline) (int64, bool) {
	if tl == nil || len(tl.S) == 0 {
		return 0, false
	}
	if tl.S[0].T == "" {
		return 0, true
	}
	v, ok := intValueOK(tl.S[0].T)
	return v, ok
}

func intValue(s string) int {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return int(v)
}

func intValueOK(s string) (int64, bool) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func uintValue(s string) (uint64, bool) {
	v, err := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func formatErr(code, detail string) *contract.Error {
	return apperr.New(contract.ClassFormat, "parse", code, false, detail)
}

// Estructuras de XML: los atributos numéricos se leen como texto para que un valor
// malformado en una representación no invalide el manifiesto completo.

type xmlMPD struct {
	XMLName xml.Name    `xml:"MPD"`
	BaseURL string      `xml:"BaseURL"`
	Periods []xmlPeriod `xml:"Period"`
}

type xmlPeriod struct {
	AdaptationSets []xmlAdaptationSet `xml:"AdaptationSet"`
}

type xmlAdaptationSet struct {
	MimeType          string                 `xml:"mimeType,attr"`
	BaseURL           string                 `xml:"BaseURL"`
	SegmentTemplate   *xmlSegmentTemplate    `xml:"SegmentTemplate"`
	SegmentList       *xmlSegmentList        `xml:"SegmentList"`
	ContentProtection []xmlContentProtection `xml:"ContentProtection"`
	Representations   []xmlRepresentation    `xml:"Representation"`
}

type xmlRepresentation struct {
	ID                string                 `xml:"id,attr"`
	MimeType          string                 `xml:"mimeType,attr"`
	Bandwidth         string                 `xml:"bandwidth,attr"`
	BaseURL           string                 `xml:"BaseURL"`
	SegmentTemplate   *xmlSegmentTemplate    `xml:"SegmentTemplate"`
	SegmentList       *xmlSegmentList        `xml:"SegmentList"`
	ContentProtection []xmlContentProtection `xml:"ContentProtection"`
}

// xmlContentProtection solo necesita su presencia: cualquier declaración de
// protección impide el perfil soportado (doc 02 §3 regla 1).
type xmlContentProtection struct {
	SchemeIDURI string `xml:"schemeIdUri,attr"`
	Value       string `xml:"value,attr"`
}

type xmlSegmentTemplate struct {
	Media          string              `xml:"media,attr"`
	Initialization string              `xml:"initialization,attr"`
	StartNumber    string              `xml:"startNumber,attr"`
	Timescale      string              `xml:"timescale,attr"`
	Timeline       *xmlSegmentTimeline `xml:"SegmentTimeline"`
}

type xmlSegmentTimeline struct {
	S []xmlS `xml:"S"`
}

type xmlS struct {
	T string `xml:"t,attr"`
	D string `xml:"d,attr"`
	R string `xml:"r,attr"`
}

type xmlSegmentList struct {
	Timescale      string          `xml:"timescale,attr"`
	Duration       string          `xml:"duration,attr"`
	Initialization *xmlURLType     `xml:"Initialization"`
	SegmentURLs    []xmlSegmentURL `xml:"SegmentURL"`
}

type xmlURLType struct {
	SourceURL string `xml:"sourceURL,attr"`
}

type xmlSegmentURL struct {
	Media string `xml:"media,attr"`
}
