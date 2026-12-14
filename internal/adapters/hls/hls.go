// Package hls interpreta manifiestos HLS (RFC 8216). El tipo se decide por contenido:
// un master exige #EXT-X-STREAM-INF y una media playlist exige #EXT-X-TARGETDURATION con
// al menos un segmento. La extensión del recurso nunca participa de la decisión.
package hls

import (
	"bufio"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/urlutil"
)

const maxLineBytes = 4 << 20 // una línea patológica no debe tumbar el proceso

// Variant es una entrada de #EXT-X-STREAM-INF con su URI ya resuelta contra la base.
type Variant struct {
	URI        string
	Bandwidth  int
	Codecs     string
	Resolution string
}

// Master es un manifiesto maestro: variantes declaradas y pistas anunciadas.
type Master struct {
	Variants       []Variant
	DeclaredTracks int  // 1 (video implícito) + #EXT-X-MEDIA:TYPE=AUDIO
	DRM            bool // #EXT-X-KEY/#EXT-X-SESSION-KEY con METHOD distinto de NONE
}

// Segment es un segmento de media con su secuencia y la discontinuidad que lo precede.
type Segment struct {
	URI           string
	Duration      time.Duration
	Discontinuity bool // declarada por #EXT-X-DISCONTINUITY antes de este segmento
	Sequence      int
}

// Media es una media playlist: segmentos en orden y estado de ventana en vivo.
type Media struct {
	TargetDuration time.Duration
	Segments       []Segment
	Live           bool // false solo si #EXT-X-ENDLIST está presente
	DeclaredTracks int  // #EXT-X-MEDIA:TYPE=AUDIO; 0 significa "no declarado"
	MediaSequence  int
	DRM            bool   // #EXT-X-KEY/#EXT-X-SESSION-KEY con METHOD distinto de NONE
	Init           string // #EXT-X-MAP:URI, resuelto; vacío si no se declara (TS clásico)
}

// ParseMaster interpreta un master. Rechaza cualquier contenido sin #EXTM3U o sin
// #EXT-X-STREAM-INF con al menos una variante utilizable.
func ParseMaster(base string, r io.Reader) (Master, error) {
	lines, err := readLines(r)
	if err != nil {
		return Master{}, err
	}
	if !hasHeader(lines) {
		return Master{}, formatErr("hls.not_m3u", "falta #EXTM3U")
	}

	var m Master
	sawStreamInf := false
	pending := false
	var attrs map[string]string
	audio := 0

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			name, value := splitTag(trimmed)
			switch name {
			case "#EXT-X-STREAM-INF":
				sawStreamInf = true
				pending = true
				attrs = parseAttrs(value)
			case "#EXT-X-MEDIA":
				if strings.EqualFold(parseAttrs(value)["TYPE"], "AUDIO") {
					audio++
				}
			case "#EXT-X-KEY", "#EXT-X-SESSION-KEY":
				if keyEncrypted(value) {
					m.DRM = true
				}
			}
			continue // cualquier otra etiqueta se ignora, nunca es fatal
		}
		// URI de la variante: la primera línea no vacía ni comentada tras #EXT-X-STREAM-INF.
		if pending {
			m.Variants = append(m.Variants, Variant{
				URI:        urlutil.Resolve(base, trimmed),
				Bandwidth:  intValue(attrs["BANDWIDTH"]),
				Codecs:     attrs["CODECS"],
				Resolution: attrs["RESOLUTION"],
			})
			pending = false
			attrs = nil
		}
	}

	if !sawStreamInf {
		return Master{}, formatErr("hls.no_stream_inf", "no es un master HLS: falta #EXT-X-STREAM-INF")
	}
	if len(m.Variants) == 0 {
		return Master{}, formatErr("hls.no_variants", "ninguna variante declara URI")
	}
	m.DeclaredTracks = 1 + audio
	return m, nil
}

// ParseMedia interpreta una media playlist. Rechaza cualquier contenido sin #EXTM3U,
// sin #EXT-X-TARGETDURATION o sin al menos un segmento completo (#EXTINF + URI).
func ParseMedia(base string, r io.Reader) (Media, error) {
	lines, err := readLines(r)
	if err != nil {
		return Media{}, err
	}
	if !hasHeader(lines) {
		return Media{}, formatErr("hls.not_m3u", "falta #EXTM3U")
	}

	m := Media{Live: true}
	sawTarget := false
	pendingDuration := time.Duration(0)
	hasPending := false
	discontinuity := false
	audio := 0
	seq := 0

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			name, value := splitTag(trimmed)
			switch name {
			case "#EXT-X-TARGETDURATION":
				if secs, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil && secs > 0 {
					m.TargetDuration = secondsToDuration(secs)
					sawTarget = true
				}
			case "#EXT-X-MEDIA-SEQUENCE":
				if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && n >= 0 {
					m.MediaSequence = n
					seq = n
				}
			case "#EXT-X-DISCONTINUITY":
				discontinuity = true // aplica al siguiente segmento, no a este
			case "#EXT-X-ENDLIST":
				m.Live = false
			case "#EXTINF":
				pendingDuration = extinfDuration(value)
				hasPending = true
			case "#EXT-X-MEDIA":
				if strings.EqualFold(parseAttrs(value)["TYPE"], "AUDIO") {
					audio++
				}
			case "#EXT-X-KEY", "#EXT-X-SESSION-KEY":
				if keyEncrypted(value) {
					m.DRM = true
				}
			case "#EXT-X-MAP":
				// Inicialización de fMP4 (CMAF): sin su moov un segmento suelto no
				// decodifica. Se resuelve contra la URL de la playlist.
				if uri := strings.TrimSpace(parseAttrs(value)["URI"]); uri != "" && m.Init == "" {
					m.Init = urlutil.Resolve(base, uri)
				}
			}
			continue // etiquetas desconocidas se ignoran
		}
		if !hasPending {
			// Una URI sin #EXTINF no es un segmento válido; se descarta.
			continue
		}
		m.Segments = append(m.Segments, Segment{
			URI:           urlutil.Resolve(base, trimmed),
			Duration:      pendingDuration,
			Discontinuity: discontinuity,
			Sequence:      seq,
		})
		hasPending = false
		discontinuity = false
		pendingDuration = 0
		seq++
	}

	if !sawTarget {
		return Media{}, formatErr("hls.no_target_duration", "media playlist sin #EXT-X-TARGETDURATION")
	}
	if len(m.Segments) == 0 {
		return Media{}, formatErr("hls.no_segments", "media playlist sin segmentos")
	}
	m.DeclaredTracks = audio
	return m, nil
}

// SelectVariant devuelve la variante de mayor BANDWIDTH; en empate gana la primera.
func (m Master) SelectVariant() (Variant, bool) {
	if len(m.Variants) == 0 {
		return Variant{}, false
	}
	best := m.Variants[0]
	for _, v := range m.Variants[1:] {
		if v.Bandwidth > best.Bandwidth {
			best = v
		}
	}
	return best, true
}

// splitTag separa el nombre de la etiqueta de su valor. El nombre se normaliza a
// mayúsculas para tolerar manifiestos escritos en minúsculas; el valor se conserva.
func splitTag(line string) (string, string) {
	if i := strings.IndexByte(line, ':'); i >= 0 {
		return strings.ToUpper(strings.TrimSpace(line[:i])), line[i+1:]
	}
	return strings.ToUpper(strings.TrimSpace(line)), ""
}

// parseAttrs interpreta atributos HLS separados por comas. Los valores entre comillas
// pueden contener comas (CODECS="avc1.4d401f,mp4a.40.2") y se devuelven sin comillas.
func parseAttrs(s string) map[string]string {
	attrs := make(map[string]string)
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ',' || s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		start := i
		for i < len(s) && s[i] != '=' && s[i] != ',' {
			i++
		}
		key := strings.ToUpper(strings.TrimSpace(s[start:i]))
		if i >= len(s) || s[i] != '=' {
			continue // atributo sin valor: se ignora
		}
		i++ // '='
		var value string
		if i < len(s) && s[i] == '"' {
			i++
			begin := i
			for i < len(s) && s[i] != '"' {
				i++
			}
			value = s[begin:i]
			if i < len(s) {
				i++ // comilla de cierre
			}
		} else {
			begin := i
			for i < len(s) && s[i] != ',' {
				i++
			}
			value = strings.TrimSpace(s[begin:i])
		}
		if key != "" {
			attrs[key] = value
		}
	}
	return attrs
}

func readLines(r io.Reader) ([]string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxLineBytes)
	var lines []string
	first := true
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if first {
			line = strings.TrimPrefix(line, "\ufeff")
			first = false
		}
		lines = append(lines, line)
	}
	if err := sc.Err(); err != nil {
		return nil, apperr.Wrap(contract.ClassFormat, "parse", "hls.read", false, err)
	}
	return lines, nil
}

func hasHeader(lines []string) bool {
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		return strings.HasPrefix(strings.ToUpper(trimmed), "#EXTM3U")
	}
	return false
}

// keyEncrypted informa si una directiva de clave declara cifrado real.
// METHOD=NONE (o ausente) no es DRM; cualquier otro método lo es (doc 02 §3 regla 1).
func keyEncrypted(value string) bool {
	method := strings.ToUpper(strings.TrimSpace(parseAttrs(value)["METHOD"]))
	return method != "" && method != "NONE"
}

func extinfDuration(value string) time.Duration {
	number := value
	if i := strings.IndexByte(number, ','); i >= 0 {
		number = number[:i]
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
	if err != nil || secs <= 0 {
		return 0
	}
	return secondsToDuration(secs)
}

// secondsToDuration redondea al nanosegundo para no perder precisión en valores como 9.009.
func secondsToDuration(secs float64) time.Duration {
	return time.Duration(math.Round(secs * float64(time.Second)))
}

func intValue(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

func formatErr(code, detail string) *contract.Error {
	return apperr.New(contract.ClassFormat, "parse", code, false, detail)
}
