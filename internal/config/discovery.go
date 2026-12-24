package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"scanneriptv/internal/discovery"
)

// DefaultDiscoveryStateDir es el directorio donde `discover` crea <run_id>/ con su
// frontier, procedencia y run.json. Está fuera del journal de validación (05 §6).
const DefaultDiscoveryStateDir = "discovery-runs"

// DiscoveryBackoff es discovery.retry_backoff (08 §1.4): Base·Factor^n con jitter ±Jitter
// y tope Cap (02 §6).
type DiscoveryBackoff struct {
	Base   Duration `json:"base"`
	Factor float64  `json:"factor"`
	Jitter float64  `json:"jitter"`
	Cap    Duration `json:"cap"`
}

// Discovery es el grupo `discovery.*` del contrato 08 §1.4. Tiene dos claves
// documentadas como extensión mínima: `seeds` (las consultas semilla son configurables
// y nunca se hardcodean, 03-motor-y-proveedores §6) y `state_dir` (la frontier vive
// en su propio directorio, fuere del journal del validador, 05 §6). No existen
// `discovery.respect_robots` ni `export.policy` (08 §1.4).
type Discovery struct {
	Providers               []string `json:"providers"`
	Seeds                   []string `json:"seeds"`
	StateDir                string   `json:"state_dir"`
	MaxCandidates           int      `json:"max_candidates"`
	PageSize                int      `json:"page_size,omitempty"`
	MaxDepth                int      `json:"max_depth"`
	MaxDocuments            int      `json:"max_documents"`
	MaxDocumentsPerProvider int      `json:"max_documents_per_provider"`
	MaxDocumentsPerDomain   int      `json:"max_documents_per_domain"`
	MaxHosts                int      `json:"max_hosts"`
	MaxPages                int      `json:"max_pages,omitempty"`
	MaxRepositories         int      `json:"max_repositories"`
	MaxRepositoryFiles      int      `json:"max_repository_files"`
	MaxChannels             int      `json:"max_channels"`
	Concurrency             int      `json:"concurrency"`
	PerHost                 int      `json:"per_host"`
	RequestTimeout          Duration `json:"request_timeout"`
	// StallTimeout es la inactividad máxima permitida entre latidos de una
	// operación, distinta del timeout de una solicitud individual (Defecto A).
	// Cero usa discovery.DefaultStallTimeout; si se especifica, debe ser >=
	// discovery.MinStallTimeout para que el latido derivado (stall_timeout/4,
	// tope discovery.HeartbeatCap) no sature el scheduler ni supere stall.
	StallTimeout        Duration         `json:"stall_timeout,omitempty"`
	ProviderTimeout     Duration         `json:"provider_timeout"`
	RunTimeout          Duration         `json:"run_timeout"`
	MaxDocumentBytes    int64            `json:"max_document_bytes"`
	MaxWireBytes        int64            `json:"max_wire_bytes"`
	MaxParserNodes      int              `json:"max_parser_nodes"`
	MaxReferences       int              `json:"max_references"`
	MaxRedirects        int              `json:"max_redirects"`
	RetryMaxAttempts    int              `json:"retry_max_attempts"`
	RetryBackoff        DiscoveryBackoff `json:"retry_backoff"`
	RobotsCacheTTL      Duration         `json:"robots_cache_ttl"`
	AllowedSchemes      []string         `json:"allowed_schemes"`
	AllowedContentTypes []string         `json:"allowed_content_types"`
	// WebIndexes son índices públicos declarados (directorios, catálogos, blogs,
	// páginas y foros). Sin entradas el proveedor webindex queda inactivo.
	WebIndexes []string `json:"web_indexes,omitempty"`
	// WebSearchURL es la plantilla de un endpoint de búsqueda autorizado; admite
	// {q} y {page}. Sin valor el proveedor websearch queda inactivo.
	WebSearchURL string `json:"web_search_url,omitempty"`
}

// discoveryContentTypes reproduce la lista cerrada de 03 §5 para los defaults; la
// validación usa discovery.KnownContentType como única fuente de verdad.
var discoveryContentTypes = []string{
	"", "text/plain", "text/html", "application/xhtml+xml", "application/xml",
	"text/xml", "application/vnd.apple.mpegurl", "application/x-mpegurl",
	"audio/x-mpegurl", "audio/mpegurl", "application/dash+xml", "video/mp2t",
	"application/octet-stream", "application/json",
}

func defaultDiscovery() Discovery {
	types := append([]string(nil), discoveryContentTypes...)
	return Discovery{
		// Sin lista fija: vacío significa "todos los adaptadores registrados". El
		// registro de capacidades es la única autoridad del universo; una lista
		// explícita solo acota qué adaptadores se consultan.
		Providers:               nil,
		StateDir:                DefaultDiscoveryStateDir,
		MaxCandidates:           1000,
		PageSize:                30,
		MaxDepth:                3,
		MaxDocuments:            500,
		MaxDocumentsPerProvider: 200,
		MaxDocumentsPerDomain:   50,
		MaxHosts:                100,
		MaxPages:                5,
		MaxRepositories:         8,
		MaxRepositoryFiles:      50,
		MaxChannels:             50,
		Concurrency:             8,
		PerHost:                 2,
		RequestTimeout:          Duration(10 * time.Second),
		StallTimeout:            Duration(discovery.DefaultStallTimeout),
		ProviderTimeout:         Duration(300 * time.Second),
		RunTimeout:              Duration(30 * time.Minute),
		MaxDocumentBytes:        10485760,
		MaxWireBytes:            10485760,
		MaxParserNodes:          100000,
		MaxReferences:           500,
		MaxRedirects:            5,
		RetryMaxAttempts:        3,
		RetryBackoff: DiscoveryBackoff{
			Base:   Duration(time.Second),
			Factor: 2,
			Jitter: 0.2,
			Cap:    Duration(30 * time.Second),
		},
		RobotsCacheTTL:      Duration(time.Hour),
		AllowedSchemes:      []string{"http", "https"},
		AllowedContentTypes: types,
	}
}

func (d Discovery) validate() error {
	fail := func(key string, value any, reason string) error {
		return &ConfigError{Section: "discovery", Key: key, Value: fmt.Sprint(value), Reason: reason}
	}
	seenProviders := map[string]bool{}
	for _, id := range d.Providers {
		if strings.TrimSpace(id) == "" {
			return fail("providers", id, "identificador de proveedor vacío")
		}
		if seenProviders[id] {
			return fail("providers", id, "proveedor duplicado")
		}
		seenProviders[id] = true
	}
	for _, s := range d.Seeds {
		if strings.TrimSpace(s) == "" {
			return fail("seeds", s, "la consulta semilla no puede estar vacía")
		}
	}
	if strings.TrimSpace(d.StateDir) == "" {
		return fail("state_dir", d.StateDir, "no puede estar vacío")
	}
	if d.MaxCandidates < 1 || d.MaxCandidates > 1_000_000 {
		return fail("max_candidates", d.MaxCandidates, "rango 1–1000000")
	}
	if d.StallTimeout < 0 || d.StallTimeout > Duration(5*time.Minute) ||
		(d.StallTimeout > 0 && d.StallTimeout < Duration(discovery.MinStallTimeout)) {
		return fail("stall_timeout", d.StallTimeout,
			"0 (default "+discovery.DefaultStallTimeout.String()+") o rango "+
				discovery.MinStallTimeout.String()+"–5m")
	}
	if d.PageSize < 0 || d.PageSize > 100 {
		return fail("page_size", d.PageSize, "rango 0–100")
	}
	if d.MaxPages < 0 || d.MaxPages > 100 {
		return fail("max_pages", d.MaxPages, "rango 0–100 (0 usa el default del proveedor)")
	}
	for _, raw := range d.WebIndexes {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fail("web_indexes", raw, "se requiere una URL http(s) absoluta")
		}
	}
	if d.WebSearchURL != "" {
		u, err := url.Parse(strings.ReplaceAll(strings.ReplaceAll(d.WebSearchURL, "{q}", "q"), "{page}", "1"))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fail("web_search_url", d.WebSearchURL, "se requiere una URL http(s) absoluta")
		}
	}
	if d.MaxDepth < 0 || d.MaxDepth > 10 {
		return fail("max_depth", d.MaxDepth, "rango 0–10")
	}
	if d.MaxDocuments < 1 || d.MaxDocuments > 1_000_000 {
		return fail("max_documents", d.MaxDocuments, "rango 1–1000000")
	}
	if d.MaxDocumentsPerProvider < 1 || d.MaxDocumentsPerProvider > 1_000_000 {
		return fail("max_documents_per_provider", d.MaxDocumentsPerProvider, "rango 1–1000000")
	}
	if d.MaxDocumentsPerDomain < 1 || d.MaxDocumentsPerDomain > 1_000_000 {
		return fail("max_documents_per_domain", d.MaxDocumentsPerDomain, "rango 1–1000000")
	}
	if d.MaxHosts < 1 || d.MaxHosts > 10000 {
		return fail("max_hosts", d.MaxHosts, "rango 1–10000")
	}
	if d.MaxRepositories < 1 || d.MaxRepositories > 10000 {
		return fail("max_repositories", d.MaxRepositories, "rango 1–10000")
	}
	if d.MaxRepositoryFiles < 1 || d.MaxRepositoryFiles > 10000 {
		return fail("max_repository_files", d.MaxRepositoryFiles, "rango 1–10000")
	}
	if d.MaxChannels < 1 || d.MaxChannels > 1000000 {
		return fail("max_channels", d.MaxChannels, "rango 1–1000000")
	}
	if d.Concurrency < 1 || d.Concurrency > 64 {
		return fail("concurrency", d.Concurrency, "rango 1–64")
	}
	if d.PerHost < 1 || d.PerHost > d.Concurrency {
		return fail("per_host", d.PerHost, "debe ser ≥ 1 y ≤ discovery.concurrency")
	}
	for _, k := range []struct {
		name string
		v    Duration
	}{
		{"request_timeout", d.RequestTimeout},
		{"provider_timeout", d.ProviderTimeout},
		{"run_timeout", d.RunTimeout},
		{"robots_cache_ttl", d.RobotsCacheTTL},
	} {
		if time.Duration(k.v) <= 0 {
			return fail(k.name, time.Duration(k.v), "debe ser > 0")
		}
	}
	if d.MaxDocumentBytes <= 0 {
		return fail("max_document_bytes", d.MaxDocumentBytes, "debe ser > 0")
	}
	if d.MaxWireBytes <= 0 {
		return fail("max_wire_bytes", d.MaxWireBytes, "debe ser > 0")
	}
	if d.MaxParserNodes <= 0 {
		return fail("max_parser_nodes", d.MaxParserNodes, "debe ser > 0")
	}
	if d.MaxReferences <= 0 {
		return fail("max_references", d.MaxReferences, "debe ser > 0")
	}
	if d.MaxRedirects < 0 || d.MaxRedirects > 20 {
		return fail("max_redirects", d.MaxRedirects, "rango 0–20")
	}
	if d.RetryMaxAttempts < 1 || d.RetryMaxAttempts > 10 {
		return fail("retry_max_attempts", d.RetryMaxAttempts, "rango 1–10")
	}
	bo := d.RetryBackoff
	if time.Duration(bo.Base) <= 0 {
		return fail("retry_backoff.base", time.Duration(bo.Base), "debe ser > 0")
	}
	if bo.Factor < 1 {
		return fail("retry_backoff.factor", bo.Factor, "debe ser ≥ 1")
	}
	if bo.Jitter < 0 || bo.Jitter > 1 {
		return fail("retry_backoff.jitter", bo.Jitter, "rango 0–1")
	}
	if time.Duration(bo.Cap) < time.Duration(bo.Base) {
		return fail("retry_backoff.cap", time.Duration(bo.Cap), "debe ser ≥ discovery.retry_backoff.base")
	}
	if len(d.AllowedSchemes) == 0 {
		return fail("allowed_schemes", d.AllowedSchemes, "no puede quedar vacío")
	}
	for _, s := range d.AllowedSchemes {
		if s != "http" && s != "https" {
			return fail("allowed_schemes", s, "solo puede restringir entre http y https")
		}
	}
	if len(d.AllowedContentTypes) == 0 {
		return fail("allowed_content_types", d.AllowedContentTypes, "no puede quedar vacío")
	}
	for _, ct := range d.AllowedContentTypes {
		if !discovery.KnownContentType(ct) {
			return fail("allowed_content_types", ct, "fuera de la lista cerrada de 03 §5")
		}
	}
	return nil
}

// ApplyDiscoveryEnv aplica la precedencia de nivel 2 (08 §1.3): cada variable
// IPTVSCAN_DISCOVERY_<CLAVE> sobrescribe el valor cargado del archivo o el default.
// Las listas se leen separadas por comas; retry_backoff es un objeto JSON. Un valor
// mal formado es error de configuración, nunca se ignora en silencio.
func ApplyDiscoveryEnv(c *Config, lookup func(string) (string, bool)) error {
	if lookup == nil {
		return nil
	}
	d := &c.Discovery
	env := func(suffix string) (string, bool) { return lookup("IPTVSCAN_DISCOVERY_" + suffix) }
	fail := func(key, full string, reason string) error {
		return &ConfigError{Section: "discovery", Key: key, Value: full, Reason: reason}
	}
	applyInt := func(suffix, key string, dst *int) error {
		v, ok := env(suffix)
		if !ok {
			return nil
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fail(key, v, "variable IPTVSCAN_DISCOVERY_"+suffix+" no es un entero")
		}
		*dst = n
		return nil
	}
	applyInt64 := func(suffix, key string, dst *int64) error {
		v, ok := env(suffix)
		if !ok {
			return nil
		}
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return fail(key, v, "variable IPTVSCAN_DISCOVERY_"+suffix+" no es un entero")
		}
		*dst = n
		return nil
	}
	applyDuration := func(suffix, key string, dst *Duration) error {
		v, ok := env(suffix)
		if !ok {
			return nil
		}
		n, err := time.ParseDuration(strings.TrimSpace(v))
		if err != nil {
			return fail(key, v, "variable IPTVSCAN_DISCOVERY_"+suffix+" no es una duración")
		}
		*dst = Duration(n)
		return nil
	}
	applyList := func(suffix string, dst *[]string) {
		v, ok := env(suffix)
		if !ok {
			return
		}
		*dst = splitList(v)
	}

	applyList("PROVIDERS", &d.Providers)
	applyList("SEEDS", &d.Seeds)
	applyList("WEB_INDEXES", &d.WebIndexes)
	if v, ok := env("WEB_SEARCH_URL"); ok {
		d.WebSearchURL = strings.TrimSpace(v)
	}
	if v, ok := env("STATE_DIR"); ok {
		d.StateDir = strings.TrimSpace(v)
	}
	for _, item := range []struct {
		suffix string
		key    string
		dst    *int
	}{
		{"MAX_CANDIDATES", "max_candidates", &d.MaxCandidates},
		{"MAX_DEPTH", "max_depth", &d.MaxDepth},
		{"MAX_DOCUMENTS", "max_documents", &d.MaxDocuments},
		{"MAX_DOCUMENTS_PER_PROVIDER", "max_documents_per_provider", &d.MaxDocumentsPerProvider},
		{"MAX_DOCUMENTS_PER_DOMAIN", "max_documents_per_domain", &d.MaxDocumentsPerDomain},
		{"MAX_HOSTS", "max_hosts", &d.MaxHosts},
		{"PAGE_SIZE", "page_size", &d.PageSize},
		{"MAX_PAGES", "max_pages", &d.MaxPages},
		{"MAX_REPOSITORIES", "max_repositories", &d.MaxRepositories},
		{"MAX_REPOSITORY_FILES", "max_repository_files", &d.MaxRepositoryFiles},
		{"MAX_CHANNELS", "max_channels", &d.MaxChannels},
		{"CONCURRENCY", "concurrency", &d.Concurrency},
		{"PER_HOST", "per_host", &d.PerHost},
		{"MAX_PARSER_NODES", "max_parser_nodes", &d.MaxParserNodes},
		{"MAX_REFERENCES", "max_references", &d.MaxReferences},
		{"MAX_REDIRECTS", "max_redirects", &d.MaxRedirects},
		{"RETRY_MAX_ATTEMPTS", "retry_max_attempts", &d.RetryMaxAttempts},
	} {
		if err := applyInt(item.suffix, item.key, item.dst); err != nil {
			return err
		}
	}
	for _, item := range []struct {
		suffix string
		key    string
		dst    *int64
	}{
		{"MAX_DOCUMENT_BYTES", "max_document_bytes", &d.MaxDocumentBytes},
		{"MAX_WIRE_BYTES", "max_wire_bytes", &d.MaxWireBytes},
	} {
		if err := applyInt64(item.suffix, item.key, item.dst); err != nil {
			return err
		}
	}
	for _, item := range []struct {
		suffix string
		key    string
		dst    *Duration
	}{
		{"REQUEST_TIMEOUT", "request_timeout", &d.RequestTimeout},
		{"STALL_TIMEOUT", "stall_timeout", &d.StallTimeout},
		{"PROVIDER_TIMEOUT", "provider_timeout", &d.ProviderTimeout},
		{"RUN_TIMEOUT", "run_timeout", &d.RunTimeout},
		{"ROBOTS_CACHE_TTL", "robots_cache_ttl", &d.RobotsCacheTTL},
	} {
		if err := applyDuration(item.suffix, item.key, item.dst); err != nil {
			return err
		}
	}
	if v, ok := env("RETRY_BACKOFF"); ok {
		dec := json.NewDecoder(bytes.NewReader([]byte(v)))
		dec.DisallowUnknownFields()
		var bo DiscoveryBackoff
		if err := dec.Decode(&bo); err != nil {
			return fail("retry_backoff", v, "variable IPTVSCAN_DISCOVERY_RETRY_BACKOFF no es un objeto JSON válido")
		}
		d.RetryBackoff = bo
	}
	applyList("ALLOWED_SCHEMES", &d.AllowedSchemes)
	applyList("ALLOWED_CONTENT_TYPES", &d.AllowedContentTypes)
	return nil
}

// splitList separa por comas, recorta espacios y descarta tokens vacíos. El tipo de
// contenido vacío («» en la lista cerrada) solo puede expresarse por archivo.
func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
