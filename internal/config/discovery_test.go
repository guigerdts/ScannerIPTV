package config

import (
	"strings"
	"testing"
	"time"
)

func TestDiscoveryDefaults(t *testing.T) {
	d := Default().Discovery
	// Sin lista fija de proveedores: vacío significa "todos los adaptadores
	// registrados". El registro de capacidades decide el universo y cada adaptador
	// declara su disponibilidad y requisitos. Las semillas nacen vacías y el motor
	// las genera de forma determinista.
	if len(d.Providers) != 0 {
		t.Fatalf("providers por defecto deben estar vacíos (todos los registrados): %#v", d.Providers)
	}
	if len(d.Seeds) != 0 {
		t.Fatalf("seeds deben nacer vacíos: %#v", d.Seeds)
	}
	if d.StateDir != "discovery-runs" {
		t.Fatalf("state_dir: %q", d.StateDir)
	}
	checks := []struct {
		name string
		got  any
		want any
	}{
		{"max_candidates", d.MaxCandidates, 1000},
		{"max_depth", d.MaxDepth, 3},
		{"max_documents", d.MaxDocuments, 500},
		{"max_documents_per_provider", d.MaxDocumentsPerProvider, 200},
		{"max_documents_per_domain", d.MaxDocumentsPerDomain, 50},
		{"max_hosts", d.MaxHosts, 100},
		{"max_repositories", d.MaxRepositories, 8},
		{"max_repository_files", d.MaxRepositoryFiles, 50},
		{"max_channels", d.MaxChannels, 50},
		{"concurrency", d.Concurrency, 8},
		{"per_host", d.PerHost, 2},
		{"request_timeout", d.RequestTimeout.Std(), 10 * time.Second},
		{"stall_timeout", d.StallTimeout.Std(), 30 * time.Second},
		{"provider_timeout", d.ProviderTimeout.Std(), 300 * time.Second},
		{"run_timeout", d.RunTimeout.Std(), 30 * time.Minute},
		{"max_document_bytes", d.MaxDocumentBytes, int64(10485760)},
		{"max_wire_bytes", d.MaxWireBytes, int64(10485760)},
		{"max_parser_nodes", d.MaxParserNodes, 100000},
		{"max_references", d.MaxReferences, 500},
		{"max_redirects", d.MaxRedirects, 5},
		{"retry_max_attempts", d.RetryMaxAttempts, 3},
		{"robots_cache_ttl", d.RobotsCacheTTL.Std(), time.Hour},
		{"backoff.base", d.RetryBackoff.Base.Std(), time.Second},
		{"backoff.factor", d.RetryBackoff.Factor, 2.0},
		{"backoff.jitter", d.RetryBackoff.Jitter, 0.2},
		{"backoff.cap", d.RetryBackoff.Cap.Std(), 30 * time.Second},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, se esperaba %v", c.name, c.got, c.want)
		}
	}
	if len(d.AllowedSchemes) != 2 || d.AllowedSchemes[0] != "http" || d.AllowedSchemes[1] != "https" {
		t.Fatalf("allowed_schemes: %v", d.AllowedSchemes)
	}
	if len(d.AllowedContentTypes) == 0 {
		t.Fatal("allowed_content_types no puede nacer vacío")
	}
}

// Las dos claves prohibidas y cualquier clave desconocida del grupo se rechazan: el
// esquema de configuración sigue siendo cerrado.
func TestDiscoveryRejectsUnknownAndForbiddenKeys(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"export.policy", `{"export":{"policy":"warn"}}`, "unknown field"},
		{"respect_robots", `{"discovery":{"respect_robots":false}}`, "unknown field"},
		{"clave nueva", `{"discovery":{"nueva":1}}`, "unknown field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tc.body))
			if err == nil {
				t.Fatal("debía rechazarse")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error: %v", err)
			}
		})
	}
}

func TestDiscoveryValidates(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Discovery)
		want   string
	}{
		{"provider vacío", func(d *Discovery) { d.Providers = []string{" "} }, "discovery.providers"},
		{"provider duplicado", func(d *Discovery) { d.Providers = []string{"github", "github"} }, "discovery.providers"},
		{"state_dir vacío", func(d *Discovery) { d.StateDir = " " }, "discovery.state_dir"},
		{"max_candidates", func(d *Discovery) { d.MaxCandidates = 0 }, "discovery.max_candidates"},
		{"max_depth negativo", func(d *Discovery) { d.MaxDepth = -1 }, "discovery.max_depth"},
		{"max_documents", func(d *Discovery) { d.MaxDocuments = 0 }, "discovery.max_documents"},
		{"por proveedor", func(d *Discovery) { d.MaxDocumentsPerProvider = 0 }, "discovery.max_documents_per_provider"},
		{"por dominio", func(d *Discovery) { d.MaxDocumentsPerDomain = 0 }, "discovery.max_documents_per_domain"},
		{"hosts", func(d *Discovery) { d.MaxHosts = 0 }, "discovery.max_hosts"},
		{"concurrency", func(d *Discovery) { d.Concurrency = 0 }, "discovery.concurrency"},
		{"per_host", func(d *Discovery) { d.PerHost = 9 }, "discovery.per_host"},
		{"request_timeout", func(d *Discovery) { d.RequestTimeout = 0 }, "discovery.request_timeout"},
		{"stall_timeout negativo", func(d *Discovery) { d.StallTimeout = Duration(-time.Second) }, "discovery.stall_timeout"},
		{"stall_timeout demasiado corto", func(d *Discovery) { d.StallTimeout = Duration(19 * time.Millisecond) }, "discovery.stall_timeout"},
		{"stall_timeout excesivo", func(d *Discovery) { d.StallTimeout = Duration(6 * time.Minute) }, "discovery.stall_timeout"},
		{"provider_timeout", func(d *Discovery) { d.ProviderTimeout = 0 }, "discovery.provider_timeout"},
		{"run_timeout", func(d *Discovery) { d.RunTimeout = 0 }, "discovery.run_timeout"},
		{"max_document_bytes", func(d *Discovery) { d.MaxDocumentBytes = 0 }, "discovery.max_document_bytes"},
		{"max_wire_bytes", func(d *Discovery) { d.MaxWireBytes = 0 }, "discovery.max_wire_bytes"},
		{"max_parser_nodes", func(d *Discovery) { d.MaxParserNodes = 0 }, "discovery.max_parser_nodes"},
		{"max_references", func(d *Discovery) { d.MaxReferences = 0 }, "discovery.max_references"},
		{"max_redirects", func(d *Discovery) { d.MaxRedirects = 21 }, "discovery.max_redirects"},
		{"retry_max_attempts", func(d *Discovery) { d.RetryMaxAttempts = 0 }, "discovery.retry_max_attempts"},
		{"backoff base", func(d *Discovery) { d.RetryBackoff.Base = 0 }, "discovery.retry_backoff.base"},
		{"backoff factor", func(d *Discovery) { d.RetryBackoff.Factor = 0.5 }, "discovery.retry_backoff.factor"},
		{"backoff jitter", func(d *Discovery) { d.RetryBackoff.Jitter = 2 }, "discovery.retry_backoff.jitter"},
		{"backoff cap", func(d *Discovery) { d.RetryBackoff.Cap = Duration(time.Millisecond) }, "discovery.retry_backoff.cap"},
		{"robots ttl", func(d *Discovery) { d.RobotsCacheTTL = 0 }, "discovery.robots_cache_ttl"},
		{"scheme ajeno", func(d *Discovery) { d.AllowedSchemes = []string{"ftp"} }, "discovery.allowed_schemes"},
		{"schemes vacío", func(d *Discovery) { d.AllowedSchemes = nil }, "discovery.allowed_schemes"},
		{"content type ajeno", func(d *Discovery) { d.AllowedContentTypes = []string{"application/pdf"} }, "discovery.allowed_content_types"},
		{"seeds vacías", func(d *Discovery) { d.Seeds = []string{" "} }, "discovery.seeds"},
		{"web_indexes inválido", func(d *Discovery) { d.WebIndexes = []string{"ftp://ejemplo.test/indice"} }, "discovery.web_indexes"},
		{"web_indexes relativo", func(d *Discovery) { d.WebIndexes = []string{"/indice.html"} }, "discovery.web_indexes"},
		{"web_search_url inválido", func(d *Discovery) { d.WebSearchURL = "ftp://ejemplo.test/buscar?q={q}" }, "discovery.web_search_url"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Default()
			tc.mutate(&c.Discovery)
			err := c.Validate()
			if err == nil {
				t.Fatal("debía fallar")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, se esperaba %s", err, tc.want)
			}
		})
	}
}

func TestDiscoveryAllowsRestrictedSubsets(t *testing.T) {
	c := Default()
	c.Discovery.AllowedSchemes = []string{"https"}
	c.Discovery.AllowedContentTypes = []string{"text/plain", "application/vnd.apple.mpegurl"}
	c.Discovery.StallTimeout = Duration(20 * time.Millisecond)
	if err := c.Validate(); err != nil {
		t.Fatalf("un subconjunto restrictivo es válido: %v", err)
	}
}

func TestApplyDiscoveryEnvPrecedence(t *testing.T) {
	env := map[string]string{
		"IPTVSCAN_DISCOVERY_MAX_DOCUMENTS":   "7",
		"IPTVSCAN_DISCOVERY_PAGE_SIZE":       "12",
		"IPTVSCAN_DISCOVERY_MAX_PAGES":       "3",
		"IPTVSCAN_DISCOVERY_STALL_TIMEOUT":   "15s",
		"IPTVSCAN_DISCOVERY_PROVIDERS":       "github",
		"IPTVSCAN_DISCOVERY_SEEDS":           "m3u, iptv",
		"IPTVSCAN_DISCOVERY_WEB_INDEXES":     "https://example.test/a.html, https://example.test/b.html",
		"IPTVSCAN_DISCOVERY_WEB_SEARCH_URL":  "https://example.test/search?q={q}",
		"IPTVSCAN_DISCOVERY_RUN_TIMEOUT":     "5m",
		"IPTVSCAN_DISCOVERY_RETRY_BACKOFF":   `{"base":"2s","factor":3,"jitter":0.1,"cap":"1m"}`,
		"IPTVSCAN_DISCOVERY_ALLOWED_SCHEMES": "https",
	}
	c := Default()
	c.Discovery.MaxDocuments = 3
	c.Discovery.RunTimeout = Duration(time.Minute)
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	if err := ApplyDiscoveryEnv(&c, lookup); err != nil {
		t.Fatalf("ApplyDiscoveryEnv: %v", err)
	}
	if c.Discovery.MaxDocuments != 7 {
		t.Fatalf("el entorno debe ganar al archivo: %d", c.Discovery.MaxDocuments)
	}
	if c.Discovery.PageSize != 12 || c.Discovery.MaxPages != 3 {
		t.Fatalf("page_size/max_pages: %d/%d", c.Discovery.PageSize, c.Discovery.MaxPages)
	}
	if c.Discovery.StallTimeout.Std() != 15*time.Second {
		t.Fatalf("stall_timeout: %v", c.Discovery.StallTimeout.Std())
	}
	if len(c.Discovery.Providers) != 1 || c.Discovery.Providers[0] != "github" {
		t.Fatalf("providers: %v", c.Discovery.Providers)
	}
	if len(c.Discovery.Seeds) != 2 || c.Discovery.Seeds[1] != "iptv" {
		t.Fatalf("seeds: %v", c.Discovery.Seeds)
	}
	if len(c.Discovery.WebIndexes) != 2 || c.Discovery.WebIndexes[0] != "https://example.test/a.html" {
		t.Fatalf("web_indexes: %v", c.Discovery.WebIndexes)
	}
	if c.Discovery.WebSearchURL != "https://example.test/search?q={q}" {
		t.Fatalf("web_search_url: %q", c.Discovery.WebSearchURL)
	}
	if c.Discovery.RunTimeout.Std() != 5*time.Minute {
		t.Fatalf("run_timeout: %v", c.Discovery.RunTimeout.Std())
	}
	if c.Discovery.RetryBackoff.Base.Std() != 2*time.Second || c.Discovery.RetryBackoff.Factor != 3 {
		t.Fatalf("backoff: %#v", c.Discovery.RetryBackoff)
	}
	if len(c.Discovery.AllowedSchemes) != 1 || c.Discovery.AllowedSchemes[0] != "https" {
		t.Fatalf("schemes: %v", c.Discovery.AllowedSchemes)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestApplyDiscoveryEnvRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		key  string
		val  string
		want string
	}{
		{"entero", "IPTVSCAN_DISCOVERY_MAX_DOCUMENTS", "muchos", "IPTVSCAN_DISCOVERY_MAX_DOCUMENTS"},
		{"duración", "IPTVSCAN_DISCOVERY_RUN_TIMEOUT", "pronto", "IPTVSCAN_DISCOVERY_RUN_TIMEOUT"},
		{"backoff", "IPTVSCAN_DISCOVERY_RETRY_BACKOFF", "{", "IPTVSCAN_DISCOVERY_RETRY_BACKOFF"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Default()
			lookup := func(k string) (string, bool) {
				if k == tc.key {
					return tc.val, true
				}
				return "", false
			}
			err := ApplyDiscoveryEnv(&c, lookup)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error: %v", err)
			}
		})
	}
}
