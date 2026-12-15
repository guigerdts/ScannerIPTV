package discovery

import (
	"strconv"
	"strings"
	"time"
)

// robots.txt se parsea como texto simple (RFC 9309), nunca con el parser de HTML.
// Se reconocen User-agent, Allow, Disallow y Crawl-delay; todo lo demás se ignora.

type robotsRule struct {
	path  string
	allow bool
}

type robotsGroup struct {
	agents     []string
	rules      []robotsRule
	crawlDelay time.Duration
}

// Robots es la política efectiva de un origen. Un zero Robots permite todo.
type Robots struct {
	groups []robotsGroup
}

// ParseRobots interpreta el texto de robots.txt. Los grupos se delimitan por una
// línea User-agent que sigue a una regla; varias líneas User-agent consecutivas
// comparten las mismas reglas.
func ParseRobots(body []byte) *Robots {
	r := &Robots{}
	var cur *robotsGroup
	lastWasAgent := false
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if i := strings.IndexByte(value, '#'); i >= 0 {
			value = strings.TrimSpace(value[:i])
		}
		switch key {
		case "user-agent":
			if !lastWasAgent || cur == nil {
				r.groups = append(r.groups, robotsGroup{})
				cur = &r.groups[len(r.groups)-1]
			}
			cur.agents = append(cur.agents, strings.ToLower(value))
			lastWasAgent = true
		case "allow", "disallow":
			if cur == nil {
				continue
			}
			lastWasAgent = false
			if value == "" {
				continue
			}
			cur.rules = append(cur.rules, robotsRule{path: value, allow: key == "allow"})
		case "crawl-delay":
			if cur == nil {
				continue
			}
			lastWasAgent = false
			if secs, err := strconv.ParseFloat(value, 64); err == nil && secs >= 0 {
				cur.crawlDelay = time.Duration(secs * float64(time.Second))
			}
		}
	}
	return r
}

// agentGroup elige el grupo más específico para el User-Agent: el token de producto
// (o el prefijo de agente) más largo, y «*» como último recurso.
func (r *Robots) agentGroup(ua string) *robotsGroup {
	if r == nil {
		return nil
	}
	ua = strings.ToLower(strings.TrimSpace(ua))
	best := -1
	bestLen := -1
	star := -1
	for i := range r.groups {
		for _, a := range r.groups[i].agents {
			switch {
			case a == "*":
				if star < 0 {
					star = i
				}
			case a != "" && strings.HasPrefix(ua, a) && len(a) > bestLen:
				best, bestLen = i, len(a)
			}
		}
	}
	if best >= 0 {
		return &r.groups[best]
	}
	if star >= 0 {
		return &r.groups[star]
	}
	return nil
}

// Allowed decide si una ruta puede rastrearse. Gana la regla con prefijo más largo;
// en empate gana Allow (RFC 9309 §2.2.2).
func (r *Robots) Allowed(path, ua string) bool {
	g := r.agentGroup(ua)
	if g == nil {
		return true
	}
	if path == "" {
		path = "/"
	}
	bestLen := -1
	bestAllow := true
	for _, rule := range g.rules {
		if !robotsPathMatches(rule.path, path) {
			continue
		}
		n := len(rule.path)
		if n > bestLen || (n == bestLen && rule.allow) {
			bestLen, bestAllow = n, rule.allow
		}
	}
	return bestAllow
}

// CrawlDelay devuelve la espera declarada para el agente, si la hay.
func (r *Robots) CrawlDelay(ua string) time.Duration {
	if g := r.agentGroup(ua); g != nil {
		return g.crawlDelay
	}
	return 0
}

// robotsPathMatches aplica los comodines de RFC 9309: «*» en cualquier posición y
// «$» como fin de ruta.
func robotsPathMatches(pattern, path string) bool {
	if pattern == "" {
		return false
	}
	anchored := strings.HasSuffix(pattern, "$")
	if anchored {
		pattern = strings.TrimSuffix(pattern, "$")
	}
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		if anchored {
			return path == pattern
		}
		return strings.HasPrefix(path, pattern)
	}
	if anchored {
		// El último segmento debe cerrar la ruta; los previos se buscan en orden.
		if !strings.HasSuffix(path, parts[len(parts)-1]) {
			return false
		}
		path = path[:len(path)-len(parts[len(parts)-1])]
		parts = parts[:len(parts)-1]
	}
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	rest := path[len(parts[0]):]
	for _, p := range parts[1:] {
		i := strings.Index(rest, p)
		if i < 0 {
			return false
		}
		rest = rest[i+len(p):]
	}
	return true
}
