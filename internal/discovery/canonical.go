package discovery

import (
	"net"
	"strconv"
	"strings"

	"golang.org/x/net/idna"

	"scanneriptv/internal/contract"
)

// CanonicalKey devuelve la clave de dedupe congelada por 03 §2.1:
//
//	scheme://host[:port]/path?query
//
// El esquema y el host van en minúsculas; el host IDN se convierte a punycode ASCII
// con idna.Lookup.ToASCII (IDNA2008 + UTS46); el puerto default se omite; la ruta y
// la query se conservan byte a byte, sin decodificar, reordenar ni recodificar; el
// fragmento se elimina porque nunca se envía al servidor. La URL raw del candidato
// no se modifica: esta clave solo sirve para deduplicar.
func CanonicalKey(raw string) (string, *contract.Error) {
	if raw == "" {
		return "", NewError(contract.ClassFormat, "canonical", "url.empty", false,
			"URL vacía", nil)
	}
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok || rest == "" {
		return "", NewError(contract.ClassFormat, "canonical", "url.invalid", false,
			"URL sin esquema o sin autoridad", nil)
	}
	scheme = strings.ToLower(scheme)
	if scheme != "http" && scheme != "https" {
		return "", NewError(contract.ClassUnsupported, "canonical", "scheme.not_allowed", false,
			"solo se admiten http y https", nil)
	}

	// El fragmento nunca viaja al servidor: se elimina antes de partir la autoridad.
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		rest = rest[:i]
	}

	authority := rest
	tail := ""
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		authority, tail = rest[:i], rest[i:]
	}
	if authority == "" {
		return "", NewError(contract.ClassFormat, "canonical", "url.invalid", false,
			"URL sin host", nil)
	}
	// userinfo solo se admite si el llamador ya verificó que las credenciales están
	// autorizadas; la canonicalización no puede asegurarlo y no las propaga.
	if strings.Contains(authority, "@") {
		return "", NewError(contract.ClassUnsupported, "canonical", "url.userinfo", false,
			"URL con userinfo impropio", nil)
	}

	host, port, cerr := splitAuthority(authority)
	if cerr != nil {
		return "", cerr
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return "", NewError(contract.ClassFormat, "canonical", "url.invalid", false,
			"URL sin host", nil)
	}
	if !isASCII(host) {
		ascii, err := idna.Lookup.ToASCII(host)
		if err != nil {
			return "", NewError(contract.ClassFormat, "canonical", "url.idn_invalid", false,
				"host IDN no convertible a punycode", nil)
		}
		host = ascii
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", NewError(contract.ClassFormat, "canonical", "url.port_invalid", false,
				"puerto fuera de rango", nil)
		}
		if (scheme == "http" && n == 80) || (scheme == "https" && n == 443) {
			port = ""
		}
	}
	// RFC 3986 §6.2.3: para http(s) una ruta vacía equivale a «/».
	if tail == "" {
		tail = "/"
	} else if tail[0] == '?' {
		tail = "/" + tail
	}

	var b strings.Builder
	b.Grow(len(scheme) + 3 + len(host) + 6 + len(tail))
	b.WriteString(scheme)
	b.WriteString("://")
	if strings.Contains(host, ":") {
		b.WriteString("[")
		b.WriteString(host)
		b.WriteString("]")
	} else {
		b.WriteString(host)
	}
	if port != "" {
		b.WriteString(":")
		b.WriteString(port)
	}
	b.WriteString(tail)
	return b.String(), nil
}

// splitAuthority separa host y puerto sin reinterpretar la ruta. Acepta IPv6 entre
// corchetes y rechaza corchetes desbalanceados.
func splitAuthority(authority string) (host, port string, err *contract.Error) {
	if strings.HasPrefix(authority, "[") {
		end := strings.IndexByte(authority, ']')
		if end < 0 {
			return "", "", NewError(contract.ClassFormat, "canonical", "url.invalid", false,
				"IPv6 sin corchete de cierre", nil)
		}
		host = authority[1:end]
		rest := authority[end+1:]
		if rest != "" {
			if rest[0] != ':' {
				return "", "", NewError(contract.ClassFormat, "canonical", "url.invalid", false,
					"caracteres tras IPv6", nil)
			}
			port = rest[1:]
		}
		if net.ParseIP(host) == nil {
			return "", "", NewError(contract.ClassFormat, "canonical", "url.invalid", false,
				"IPv6 inválida", nil)
		}
		return host, port, nil
	}
	if strings.Count(authority, ":") > 1 {
		return "", "", NewError(contract.ClassFormat, "canonical", "url.invalid", false,
			"IPv6 sin corchetes", nil)
	}
	if i := strings.IndexByte(authority, ':'); i >= 0 {
		return authority[:i], authority[i+1:], nil
	}
	return authority, "", nil
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
