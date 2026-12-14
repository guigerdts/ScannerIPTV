package urlutil

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestAbsoluteURLByteExact(t *testing.T) {
	// Una URL absoluta se devuelve tal cual: nada de url.Parse -> String.
	raw := "https://cdn.example.com/a/b.ts?token=A%2FB&x=1&x=2#frag"
	if got := Resolve("https://other.example.com/base/", raw); got != raw {
		t.Fatalf("la URL absoluta cambió:\n got %q\nwant %q", got, raw)
	}
	if got := Resolve("", raw); got != raw {
		t.Fatalf("sin base, la absoluta debe quedar igual: %q", got)
	}
}

func TestRelativeURLResolved(t *testing.T) {
	if got := Resolve("https://h/live/list.m3u8", "seg/1.ts"); got != "https://h/live/seg/1.ts" {
		t.Errorf("relativa contra playlist remota: %q", got)
	}
	if got := Resolve("https://h/live/list.m3u8", "/abs/1.ts"); got != "https://h/abs/1.ts" {
		t.Errorf("relativa absoluta de raíz: %q", got)
	}
	if got := Resolve("https://h/manifest/media.m3u8", "../v2/seg.ts"); got != "https://h/v2/seg.ts" {
		t.Errorf("relativa contra manifiesto padre: %q", got)
	}
}

func TestRelativeLocalPlaylist(t *testing.T) {
	base := filepath.Join("/tmp", "listas", "mia.m3u")
	got := Resolve(base, "sub/uno.ts")
	want := filepath.Join("/tmp", "listas", "sub", "uno.ts")
	if got != want {
		t.Fatalf("relativa local: got %q want %q", got, want)
	}
}

func TestResolveEmptyRef(t *testing.T) {
	if got := Resolve("https://h/x", ""); got != "" {
		t.Fatalf("referencia vacía debe quedar vacía: %q", got)
	}
}

func TestCheckScheme(t *testing.T) {
	for _, ok := range []string{"http://h/x", "https://h/x"} {
		if err := CheckScheme(ok); err != nil {
			t.Errorf("%s debería aceptarse: %v", ok, err)
		}
	}
	for _, bad := range []string{"ftp://h/x", "file:///etc/passwd", "data:text/plain,x", "gopher://h"} {
		if err := CheckScheme(bad); err == nil {
			t.Errorf("%s debería rechazarse", bad)
		}
	}
}

func TestClassifyIP(t *testing.T) {
	cases := map[string]HostClass{
		"8.8.8.8":         HostPublic,
		"127.0.0.1":       HostLoopback,
		"10.1.2.3":        HostPrivate,
		"172.16.0.1":      HostPrivate,
		"192.168.1.1":     HostPrivate,
		"169.254.169.254": HostLinkLocal,
		"224.0.0.1":       HostMulticast,
		"0.0.0.0":         HostUnspecified,
		"::1":             HostLoopback,
		"fd00::1":         HostPrivate,
		"fe80::1":         HostLinkLocal,
		"100.64.0.1":      HostPrivate,
		"192.0.2.10":      HostPrivate,
		"198.51.100.10":   HostPrivate,
		"203.0.113.10":    HostPrivate,
		"198.18.0.1":      HostPrivate,
		"0.1.2.3":         HostPrivate,
		"240.0.0.1":       HostPrivate,
		"64:ff9b::1":      HostPrivate,
	}
	for ip, want := range cases {
		if got := ClassifyIP(net.ParseIP(ip)); got != want {
			t.Errorf("%s: got %s want %s", ip, got, want)
		}
	}
}

func TestGuardBlocksInternalTargets(t *testing.T) {
	g := NewGuard(false, time.Second)
	ctx := context.Background()
	for _, raw := range []string{
		"http://127.0.0.1/x",
		"http://[::1]/x",
		"http://10.0.0.5/x",
		"http://169.254.169.254/latest/meta-data",
		"http://192.168.0.1/x",
		"ftp://example.com/x",
	} {
		if _, err := g.Check(ctx, raw); err == nil {
			t.Errorf("%s debería bloquearse", raw)
		}
	}
}

func TestGuardAllowsLoopbackOnlyWhenConfigured(t *testing.T) {
	g := NewGuard(true, time.Second)
	ctx := context.Background()
	if _, err := g.Check(ctx, "http://127.0.0.1:8080/x"); err != nil {
		t.Fatalf("loopback debería permitirse con allow_loopback: %v", err)
	}
	// La excepción no habilita rangos privados.
	if _, err := g.Check(ctx, "http://10.0.0.5/x"); err == nil {
		t.Fatal("allow_loopback no debe habilitar RFC1918")
	}
}

func TestGuardAllowsPublicIPLiteral(t *testing.T) {
	g := NewGuard(false, time.Second)
	if _, err := g.Check(context.Background(), "http://8.8.8.8/x"); err != nil {
		t.Fatalf("una IP pública literal debe aceptarse: %v", err)
	}
}

func TestGuardHonorsDNSTimeout(t *testing.T) {
	// Con un presupuesto de resolución ridículo, un nombre que exige DNS debe fallar
	// rápido en vez de quedar acotado por el timeout de conexión.
	g := NewGuard(true, time.Nanosecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := g.Check(ctx, "http://nombre-que-no-resuelve.invalid/x"); err == nil {
		t.Fatal("debía fallar por presupuesto de DNS")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("dns_timeout no se aplicó: %v", elapsed)
	}
}

func TestIsLocalPath(t *testing.T) {
	if !IsLocalPath("/tmp/x.m3u") || !IsLocalPath("./x.m3u") {
		t.Error("rutas locales no reconocidas")
	}
	if IsLocalPath("https://h/x.m3u") {
		t.Error("una URL no es ruta local")
	}
}
