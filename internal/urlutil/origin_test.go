package urlutil

import "testing"

func TestOriginNormalizesSchemeHostAndPort(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"http://Example.COM/x", "http://example.com:80"},
		{"http://example.com:80/x", "http://example.com:80"},
		{"http://example.com:8080/x", "http://example.com:8080"},
		{"HTTPS://example.com/y", "https://example.com:443"},
		{"https://example.com:443/y", "https://example.com:443"},
		{"http://example.com./z", "http://example.com:80"},
		{"http://user:pass@example.com/q?t=1", "http://example.com:80"},
		{"http://[::1]:9000/a", "http://[::1]:9000"},
	}
	for _, c := range cases {
		got, err := Origin(c.raw)
		if err != nil {
			t.Fatalf("Origin(%q): %v", c.raw, err)
		}
		if got != c.want {
			t.Errorf("Origin(%q) = %q, se esperaba %q", c.raw, got, c.want)
		}
	}
}

func TestOriginRejectsInvalidReferences(t *testing.T) {
	for _, raw := range []string{"", "/ruta/local.m3u", "index.m3u8", "http://", "://x"} {
		if got, err := Origin(raw); err == nil {
			t.Errorf("Origin(%q) = %q, se esperaba error", raw, got)
		}
	}
}

func TestSameOrigin(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"http://a.test/x", "http://a.test/y", true},
		{"http://a.test/x", "http://a.test:80/y", true},
		{"https://a.test/x", "https://a.test:443/y", true},
		{"HTTP://A.TEST/x", "http://a.test/y", true},
		{"http://a.test/x", "http://a.test:8080/y", false}, // puerto distinto
		{"http://a.test/x", "https://a.test/x", false},     // esquema distinto
		{"http://a.test/x", "http://b.test/x", false},      // host distinto
		{"http://a.test/x", "http://sub.a.test/x", false},  // subdominio no es el mismo origen
		{"http://a.test/x", "/ruta/local.m3u", false},      // no interpretable: nunca same-origin
		{"", "http://a.test/x", false},                     // vacío: nunca same-origin
		{"http://a.test./x", "http://a.test/y", true},      // punto final normalizado
		{"http://a.test/x", "https://a.test:80/x", false},  // el puerto por defecto depende del esquema
		{"http://[::1]:80/x", "http://[::1]:80/y", true},   // IPv6 con puerto efectivo
	}
	for _, c := range cases {
		if got := SameOrigin(c.a, c.b); got != c.want {
			t.Errorf("SameOrigin(%q, %q) = %v, se esperaba %v", c.a, c.b, got, c.want)
		}
	}
}
