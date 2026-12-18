package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/config"
)

// runSingle valida una lista de un solo canal y devuelve el código, el stderr, si se
// publicó artefacto y el conteo por estado del journal. Es la base de la escalera L0–L5.
func runSingle(t *testing.T, cfgPath, journalDir, listContent string) (int, string, bool, map[string]any) {
	t.Helper()
	list := writeFile(t, t.TempDir(), "lista.m3u", "#EXTM3U\n"+listContent)
	out := filepath.Join(t.TempDir(), "ListaIPTV.m3u")
	code, stderr := runCLI(t, nil, "scan", "--config", cfgPath, "--output", out, "--input", list)
	_, err := os.Stat(out)
	published := err == nil
	states := map[string]any{}
	if _, jerr := os.Stat(journalDir); jerr == nil {
		if summary := journalSummarySoft(journalDir); summary != nil {
			if s, ok := summary["states"].(map[string]any); ok {
				states = s
			}
		}
	}
	return code, stderr, published, states
}

func journalSummarySoft(base string) map[string]any {
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(base, e.Name(), "summary.json"))
		if rerr != nil {
			continue
		}
		var out map[string]any
		if json.Unmarshal(raw, &out) == nil {
			return out
		}
	}
	return nil
}

// TestLadderFailureStates demuestra que cada nivel de fallo (L0–L2) produce el estado
// correcto y nunca se disfraza de funcional. Cada caso es un canal independiente.
func TestLadderFailureStates(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/dead", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no está", http.StatusNotFound)
	})
	mux.HandleFunc("/auth", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "credenciales", http.StatusUnauthorized)
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!DOCTYPE html><html><body>login</body></html>"))
	})
	mux.HandleFunc("/provider500", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "error del proveedor", http.StatusInternalServerError)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cases := []struct {
		name   string
		url    string
		extra  string
		expect string
	}{
		{"dns_falla", "http://no-existe-scanneriptv.invalid/x.ts", "", "network_error"},
		{"connect_rechazado", "http://127.0.0.1:1/x.ts", "", "network_error"},
		{"http_404", srv.URL + "/dead", "", "unavailable"},
		{"http_401", srv.URL + "/auth", "", "auth_error"},
		// 500 agotados los reintentos es un fallo del proveedor, no un formato ilegible.
		{"http_500", srv.URL + "/provider500", "", "network_error"},
		{"cuerpo_html", srv.URL + "/html", "", "format_error"},
		// DRM: la directiva de licencia impide exportar; el canal es NO COMPATIBLE.
		{"drm", srv.URL + "/dead", "#KODIPROP:inputstream.adaptive.license_key=http://lic/x\n", "incompatible"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(t)
			cfgPath := configFile(t, cfg)
			content := "#EXTINF:-1," + tc.name + "\n" + tc.extra + tc.url + "\n"
			code, stderr, published, states := runSingle(t, cfgPath, cfg.Journal.Dir, content)
			if code != 1 {
				t.Fatalf("exit %d, se esperaba 1 (sin exportables)\n%s", code, stderr)
			}
			if published {
				t.Errorf("%s no debe publicarse como artefacto", tc.name)
			}
			if states[tc.expect] == nil {
				t.Fatalf("estado esperado %q, journal: %#v\nstderr:\n%s", tc.expect, states, stderr)
			}
			if states["functional"] != nil || states["functional_with_warnings"] != nil {
				t.Errorf("un fallo nunca puede clasificarse funcional: %#v", states)
			}
		})
	}
}

// TestLadderManifestTruncated demuestra el fallo de límite (L2): un manifiesto mayor
// que el presupuesto no se acepta como lista completa.
func TestLadderManifestTruncated(t *testing.T) {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 0; b.Len() < 4096; i++ {
		b.WriteString("#EXTINF:-1,Relleno\nhttp://127.0.0.1:1/x.ts\n")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(b.String()))
	}))
	defer srv.Close()

	cfg := testConfig(t)
	cfg.Limits.ManifestBytes = 1024 // presupuesto pequeño a propósito
	cfgPath := configFile(t, cfg)
	code, stderr, published, states := runSingle(t, cfgPath, cfg.Journal.Dir,
		"#EXTINF:-1,Grande\n"+srv.URL+"/lista.m3u\n")
	_ = published
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1\n%s", code, stderr)
	}
	if states["format_error"] == nil && states["network_error"] == nil {
		t.Fatalf("un manifiesto truncado por el límite no debe aceptarse: %#v", states)
	}
}

// TestLadderTimeout demuestra el agotamiento de presupuesto de red (L1): un servidor
// que nunca responde termina en network_error dentro del timeout configurado.
func TestLadderTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	cfg := testConfig(t)
	cfg.Transport.DNSTimeout = config.Duration(time.Second)
	cfg.Transport.ConnectTimeout = config.Duration(time.Second)
	cfg.Transport.ReadTimeout = config.Duration(300 * time.Millisecond)
	cfg.Transport.TLSTimeout = config.Duration(time.Second)
	cfg.Retry.TotalTimeout = config.Duration(5 * time.Second)
	// El default de 5s de slow_start_threshold excede el read_timeout de 300ms
	// de esta prueba y la validación lo rechazaría antes de abrir red.
	cfg.Validation.SlowStartThreshold = config.Duration(100 * time.Millisecond)
	cfgPath := configFile(t, cfg)
	code, stderr, published, states := runSingle(t, cfgPath, cfg.Journal.Dir,
		"#EXTINF:-1,Lento\n"+srv.URL+"/x.ts\n")
	if code != 1 {
		t.Fatalf("exit %d, se esperaba 1\n%s", code, stderr)
	}
	if published {
		t.Errorf("un timeout no debe publicar artefacto")
	}
	if states["network_error"] == nil {
		t.Fatalf("estado esperado network_error, journal: %#v\nstderr:\n%s", states, stderr)
	}
}
