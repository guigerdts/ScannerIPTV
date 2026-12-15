package discovery

import "strings"

// DefaultTerms son los términos IPTV desde los que se generan consultas cuando la
// configuración no aporta semillas. No son mediciones ni una lista infinita: son un
// conjunto cerrado y determinista que el motor expande en variantes acotadas.
var DefaultTerms = []string{
	"iptv",
	"m3u",
	"lista iptv",
	"iptv playlist",
	"xtream codes",
	"iptv-org",
}

// queryFormats son los sufijos de formato que se añaden a cada término para cubrir
// las variantes que usan los índices públicos. El nombre del formato es una pista de
// búsqueda, nunca una decisión de tipo de documento.
var queryFormats = []string{"m3u", "m3u8", "playlist"}

// DefaultQueryLimit acota cuántas consultas genera el motor sin semillas explícitas.
const DefaultQueryLimit = 12

// GenerateQueries devuelve las consultas efectivas de una corrida. Si hay semillas
// explícitas se usan literalmente, en el orden declarado y sin expandirlas: la
// configuración manda. Si no hay semillas, se generan variantes deterministas a partir
// de los términos por defecto, deduplicadas y acotadas.
func GenerateQueries(seeds []string, maxCandidates int) []string {
	if len(seeds) > 0 {
		out := make([]string, 0, len(seeds))
		seen := map[string]struct{}{}
		for _, s := range seeds {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if _, ok := seen[s]; ok {
				continue
			}
			seen[s] = struct{}{}
			out = append(out, s)
		}
		return out
	}
	limit := DefaultQueryLimit
	switch {
	case maxCandidates < 0:
		limit = 1
	case maxCandidates > 0 && maxCandidates < limit:
		limit = maxCandidates
	}
	if limit < 1 {
		limit = 1
	}
	return generatedQueries(DefaultTerms, limit)
}

// generatedQueries expande cada término en su forma base y sus variantes de formato,
// conservando el orden y deteniéndose en limit. Es puro y determinista.
func generatedQueries(terms []string, limit int) []string {
	out := make([]string, 0, limit)
	seen := map[string]struct{}{}
	add := func(q string) bool {
		q = strings.TrimSpace(q)
		if q == "" {
			return false
		}
		if _, ok := seen[q]; ok {
			return false
		}
		seen[q] = struct{}{}
		out = append(out, q)
		return len(out) >= limit
	}
	for _, term := range terms {
		if add(term) {
			return out
		}
		for _, format := range queryFormats {
			if add(term + " " + format) {
				return out
			}
		}
	}
	return out
}
