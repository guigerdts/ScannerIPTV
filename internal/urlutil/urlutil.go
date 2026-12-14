// Package urlutil resuelve referencias relativas contra la base correcta (I14) y aplica la
// guarda SSRF aprobada. La redacción vive en contract, única implementación.
package urlutil

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Resolve devuelve la URL efectiva de ref contra base.
//
// Una referencia absoluta se devuelve byte a byte sin pasar por url.Parse/String (I1).
// Una referencia relativa se resuelve contra la base explícita: URL de la playlist tras
// redirecciones, directorio de la playlist local, o manifiesto padre (I14).
func Resolve(base, ref string) string {
	if ref == "" {
		return ""
	}
	if isAbsoluteURL(ref) {
		return ref
	}
	if base == "" {
		return ref
	}
	if isAbsoluteURL(base) {
		bu, err := url.Parse(base)
		if err != nil {
			return ref
		}
		ru, err := url.Parse(ref)
		if err != nil {
			return ref
		}
		return bu.ResolveReference(ru).String()
	}
	// Base local: el directorio de la playlist.
	if filepath.IsAbs(base) {
		return filepath.Join(filepath.Dir(base), filepath.FromSlash(ref))
	}
	return ref
}

// IsAbsolute informa si la referencia trae esquema propio.
func IsAbsolute(ref string) bool { return isAbsoluteURL(ref) }

func isAbsoluteURL(s string) bool {
	scheme, rest, ok := strings.Cut(s, "://")
	if !ok || scheme == "" {
		return false
	}
	if rest == "" {
		return false
	}
	for _, r := range scheme {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '+' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// Origin devuelve el origen normalizado de una URL absoluta: esquema y host en
// minúsculas y puerto efectivo (80/443 cuando la URL no lo declara). Es la unidad de
// comparación para decidir si una cabecera sensible puede viajar a un recurso.
func Origin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("url inválida")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if scheme == "" || host == "" {
		return "", fmt.Errorf("url sin esquema u host")
	}
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	if port == "" {
		return scheme + "://" + host, nil
	}
	return scheme + "://" + net.JoinHostPort(host, port), nil
}

// SameOrigin informa si dos URLs comparten esquema, host normalizado y puerto
// efectivo. Una URL ininterpretable nunca se considera del mismo origen: ante la
// duda no se reenvían credenciales.
func SameOrigin(a, b string) bool {
	oa, ea := Origin(a)
	ob, eb := Origin(b)
	if ea != nil || eb != nil {
		return false
	}
	return oa == ob
}

// CheckScheme rechaza esquemas no autorizados para fuentes remotas.
func CheckScheme(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("url inválida")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return nil
	case "":
		return fmt.Errorf("url sin esquema")
	default:
		return fmt.Errorf("esquema no permitido: %s", u.Scheme)
	}
}

// HostClass clasifica una dirección IP según la guarda SSRF.
type HostClass int

const (
	HostPublic HostClass = iota
	HostLoopback
	HostPrivate
	HostLinkLocal
	HostMulticast
	HostUnspecified
)

func (c HostClass) String() string {
	switch c {
	case HostLoopback:
		return "loopback"
	case HostPrivate:
		return "private"
	case HostLinkLocal:
		return "link_local"
	case HostMulticast:
		return "multicast"
	case HostUnspecified:
		return "unspecified"
	}
	return "public"
}

// nonPublicRanges cubre bloques que net.IP no clasifica como privados pero que
// tampoco son destinos públicos legítimos (doc 03 §1: "y equivalentes").
var nonPublicRanges = mustCIDRs(
	"0.0.0.0/8",       // "esta red"
	"100.64.0.0/10",   // CGNAT (RFC 6598)
	"192.0.0.0/24",    // asignaciones de protocolo IETF
	"198.18.0.0/15",   // benchmarking (RFC 2544)
	"240.0.0.0/4",     // reservado / broadcast
	"192.0.2.0/24",    // TEST-NET-1
	"198.51.100.0/24", // TEST-NET-2
	"203.0.113.0/24",  // TEST-NET-3
	"64:ff9b::/96",    // NAT64
)

func mustCIDRs(cidrs ...string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic("CIDR inválido: " + c)
		}
		out = append(out, n)
	}
	return out
}

func inNonPublicRange(ip net.IP) bool {
	for _, n := range nonPublicRanges {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// ClassifyIP clasifica una IP sin consultar red.
func ClassifyIP(ip net.IP) HostClass {
	switch {
	case ip == nil:
		return HostUnspecified
	case ip.IsLoopback():
		return HostLoopback
	case ip.IsUnspecified():
		return HostUnspecified
	case ip.IsMulticast():
		return HostMulticast
	case ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast():
		return HostLinkLocal
	case ip.IsPrivate():
		return HostPrivate
	case inNonPublicRange(ip):
		return HostPrivate
	}
	return HostPublic
}

// Guard aplica la guarda SSRF. allowLoopback es la única excepción y solo habilita loopback.
type Guard struct {
	AllowLoopback bool
	Resolver      *net.Resolver
	Dialer        *net.Dialer
}

// NewGuard construye una guarda con timeouts de resolución.
func NewGuard(allowLoopback bool, dnsTimeout time.Duration) *Guard {
	return &Guard{
		AllowLoopback: allowLoopback,
		Resolver:      net.DefaultResolver,
		Dialer:        &net.Dialer{Timeout: dnsTimeout},
	}
}

// Check valida esquema y resuelve el host, rechazando destinos internos.
// Devuelve las IPs resueltas para que el llamador pueda fijar la conexión.
func (g *Guard) Check(ctx context.Context, raw string) ([]net.IP, error) {
	// La resolución DNS se acota con su propio presupuesto (transport.dns_timeout),
	// independiente del timeout de conexión TCP.
	if g.Dialer != nil && g.Dialer.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, g.Dialer.Timeout)
		defer cancel()
	}
	if err := CheckScheme(raw); err != nil {
		return nil, err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("url inválida")
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("url sin host")
	}
	if ip := net.ParseIP(host); ip != nil {
		if err := g.checkIP(ip); err != nil {
			return nil, err
		}
		return []net.IP{ip}, nil
	}
	ips, err := g.Resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolución de %s: %w", host, err)
	}
	if len(ips) == 0 {
		return nil, &net.DNSError{Err: "sin direcciones", Name: host, IsNotFound: true}
	}
	out := make([]net.IP, 0, len(ips))
	for _, a := range ips {
		if err := g.checkIP(a.IP); err != nil {
			return nil, err
		}
		out = append(out, a.IP)
	}
	return out, nil
}

func (g *Guard) checkIP(ip net.IP) error {
	class := ClassifyIP(ip)
	switch class {
	case HostPublic:
		return nil
	case HostLoopback:
		if g.AllowLoopback {
			return nil
		}
		return fmt.Errorf("destino loopback bloqueado: %s", ip)
	default:
		return fmt.Errorf("destino %s bloqueado: %s", class, ip)
	}
}

// IsLocalPath informa si la referencia parece una ruta de archivo local.
func IsLocalPath(ref string) bool {
	if isAbsoluteURL(ref) {
		return false
	}
	if strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "./") || strings.HasPrefix(ref, "../") {
		return true
	}
	if _, err := os.Stat(ref); err == nil {
		return true
	}
	return !strings.Contains(ref, "://")
}
