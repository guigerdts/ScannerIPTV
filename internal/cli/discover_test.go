package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/discovery"
)

// --- stubs -----------------------------------------------------------------

type stubProvider struct {
	id     discovery.ProviderID
	status discovery.ProviderStatus
	page   discovery.ResultPage
	err    error
	calls  int
}

func (s *stubProvider) ID() discovery.ProviderID              { return s.id }
func (s *stubProvider) Capabilities() discovery.CapabilitySet { return discovery.CapRepository }
func (s *stubProvider) Status() discovery.ProviderStatus      { return s.status }
func (s *stubProvider) Close() error                          { return nil }

func (s *stubProvider) SearchRepositories(ctx context.Context, q discovery.Query, page discovery.Page) (discovery.ResultPage, error) {
	s.calls++
	if s.err != nil {
		return discovery.ResultPage{}, s.err
	}
	return s.page, nil
}

type discoverReport struct {
	Version     int    `json:"version"`
	ResultModel string `json:"result_model"`
	RunID       string `json:"run_id"`
	DryRun      bool   `json:"dry_run"`
	Providers   []struct {
		ID         string `json:"id"`
		Status     string `json:"status"`
		Queries    int    `json:"queries"`
		Candidates int    `json:"candidates"`
		Error      string `json:"error"`
	} `json:"providers"`
	Queries    []map[string]any `json:"queries"`
	Candidates []map[string]any `json:"candidates"`
	Documents  []map[string]any `json:"documents"`
	Sources    []map[string]any `json:"sources"`
	Budget     struct {
		MaxDocuments int `json:"max_documents"`
		MaxDepth     int `json:"max_depth"`
		Concurrency  int `json:"concurrency"`
	} `json:"budget"`
	Totals struct {
		Providers  int `json:"providers"`
		Queries    int `json:"queries"`
		Candidates int `json:"candidates"`
		Documents  int `json:"documents"`
		Sources    int `json:"sources"`
	} `json:"totals"`
	Channels     []map[string]any `json:"channels"`
	BudgetPhases []struct {
		Phase string `json:"phase"`
		Limit int    `json:"limit"`
		Used  int    `json:"used"`
	} `json:"budget_phases"`
	Reasons map[string]int `json:"reasons"`
	Summary *struct {
		Validation *struct {
			Total      int    `json:"total"`
			DurationMs int64  `json:"duration_ms"`
			ObservedAt string `json:"observed_at"`
			WrittenAt  string `json:"written_at"`
		} `json:"validation"`
	} `json:"summary"`
}

func (r discoverReport) ResultModelName() string {
	if r.ResultModel == "" {
		return discovery.ResultModelLegacy
	}
	return r.ResultModel
}

func runDiscoverCLI(t *testing.T, deps discoverDeps, stdin string, args ...string) (int, string) {
	t.Helper()
	var sb strings.Builder
	if len(args) > 0 && args[0] == "discover" {
		args = args[1:]
	}
	code := runDiscoverWith(args, strings.NewReader(stdin), &sb, deps)
	return code, sb.String()
}

func writeCfg(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cfg.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readReport(t *testing.T, path string) discoverReport {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("informe: %v", err)
	}
	var r discoverReport
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatalf("informe ilegible: %v\n%s", err, data)
	}
	return r
}

func factory(providers ...discovery.Provider) discoverDeps {
	return discoverDeps{providers: func(config.Config, []string) ([]discovery.Provider, error) {
		return providers, nil
	}}
}

// --- T-CLI -----------------------------------------------------------------

// T-CLI-01: discover sin providers produce un array vacío y exit 0.
func TestDiscoverNoProviders(t *testing.T) {
	dir := t.TempDir()
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"state_dir":%q}}`, filepath.ToSlash(dir)+"/state"))
	out := filepath.Join(dir, "report.json")
	code, stderr := runDiscoverCLI(t, factory(), "", "discover", "--config", cfg, "--out", out)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	r := readReport(t, out)
	if len(r.Providers) != 0 || len(r.Candidates) != 0 {
		t.Fatalf("se esperaba informe vacío: %#v", r)
	}
	if len(r.Queries) != 0 || len(r.Documents) != 0 {
		t.Fatalf("sin proveedores no hay consultas ni documentos: %#v", r)
	}
}

// T-CLI-02: clave desconocida en el grupo ⇒ exit 2 con mensaje claro.
func TestDiscoverUnknownConfigKey(t *testing.T) {
	cfg := writeCfg(t, `{"discovery":{"nueva":1}}`)
	code, stderr := runDiscoverCLI(t, factory(), "", "discover", "--config", cfg)
	if code != ExitUsage {
		t.Fatalf("exit %d, se esperaba 2", code)
	}
	if !strings.Contains(stderr, "unknown field") && !strings.Contains(stderr, "configuración") {
		t.Fatalf("mensaje: %q", stderr)
	}
}

// T-CLI-03: el flag --providers gana sobre el archivo.
func TestDiscoverFlagBeatsFile(t *testing.T) {
	dir := t.TempDir()
	stub := &stubProvider{id: "github", status: discovery.StatusEnabled}
	var seen []string
	deps := discoverDeps{providers: func(_ config.Config, ids []string) ([]discovery.Provider, error) {
		seen = append(seen, ids...)
		return []discovery.Provider{stub}, nil
	}}
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"providers":[],"seeds":["iptv"],"state_dir":%q}}`,
		filepath.ToSlash(dir)+"/state"))
	out := filepath.Join(dir, "report.json")
	code, stderr := runDiscoverCLI(t, deps, "", "discover", "--config", cfg, "--providers", "github", "--out", out)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if len(seen) != 1 || seen[0] != "github" {
		t.Fatalf("el flag debía fijar providers: %v", seen)
	}
	r := readReport(t, out)
	if len(r.Providers) != 1 || r.Providers[0].ID != "github" {
		t.Fatalf("informe: %#v", r.Providers)
	}
}

// T-CLI-03b: el entorno gana sobre el archivo configurado.
func TestDiscoverEnvBeatsFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("IPTVSCAN_DISCOVERY_MAX_DOCUMENTS", "7")
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"max_documents":3,"state_dir":%q}}`,
		filepath.ToSlash(dir)+"/state"))
	out := filepath.Join(dir, "report.json")
	code, stderr := runDiscoverCLI(t, factory(), "", "discover", "--config", cfg, "--out", out)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if r := readReport(t, out); r.Budget.MaxDocuments != 7 {
		t.Fatalf("max_documents efectivo = %d, se esperaba 7", r.Budget.MaxDocuments)
	}
}

// T-CLI-03c: el flag gana sobre el entorno. El entorno trae un id inválido: si
// ganara, la validación fallaría con exit 2; si gana el flag, el run termina en 0.
func TestDiscoverFlagBeatsEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("IPTVSCAN_DISCOVERY_PROVIDERS", "bogus")
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"seeds":["iptv"],"state_dir":%q}}`,
		filepath.ToSlash(dir)+"/state"))
	out := filepath.Join(dir, "report.json")
	code, stderr := runDiscoverCLI(t, factory(&stubProvider{id: "github", status: discovery.StatusEnabled}),
		"", "discover", "--config", cfg, "--providers", "github", "--out", out)
	if code != ExitOK {
		t.Fatalf("exit %d, el flag debía anular al entorno: %s", code, stderr)
	}
	if r := readReport(t, out); len(r.Providers) != 1 || r.Providers[0].ID != "github" {
		t.Fatalf("informe: %#v", r.Providers)
	}
}

// T-CLI-04: un secreto por flag no existe como opción; se rechaza antes de correr.
func TestDiscoverRejectsSecretFlags(t *testing.T) {
	const secret = "S3cr3t-T0ken"
	code, stderr := runDiscoverCLI(t, factory(), "", "discover", "--token", secret)
	if code != ExitUsage {
		t.Fatalf("exit %d, se esperaba 2", code)
	}
	if strings.Contains(stderr, secret) {
		t.Fatalf("stderr filtra el secreto: %s", stderr)
	}
}

// T-CLI-05: auth/env ausente deja el proveedor unavailable y el run sigue (exit 0).
func TestDiscoverUnavailableProviderDoesNotAbort(t *testing.T) {
	dir := t.TempDir()
	stub := &stubProvider{id: "github", status: discovery.StatusUnavailable}
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"providers":["github"],"seeds":["iptv"],"state_dir":%q}}`,
		filepath.ToSlash(dir)+"/state"))
	out := filepath.Join(dir, "report.json")
	code, stderr := runDiscoverCLI(t, factory(stub), "", "discover", "--config", cfg, "--out", out)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	r := readReport(t, out)
	if len(r.Providers) != 1 || r.Providers[0].Status != "unavailable" {
		t.Fatalf("proveedor: %#v", r.Providers)
	}
	if r.Providers[0].Queries != 0 || stub.calls != 0 {
		t.Fatalf("un proveedor unavailable no se consulta: %#v calls=%d", r.Providers, stub.calls)
	}
}

// T-CLI-06: todos los proveedores consultados fallan ⇒ exit 1.
func TestDiscoverAllProvidersFailed(t *testing.T) {
	dir := t.TempDir()
	stub := &stubProvider{id: "github", status: discovery.StatusEnabled,
		err: discovery.NewError(contract.ClassConnect, "provider", "network.test", false, "caído", nil)}
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"providers":["github"],"seeds":["iptv"],"state_dir":%q}}`,
		filepath.ToSlash(dir)+"/state"))
	out := filepath.Join(dir, "report.json")
	code, stderr := runDiscoverCLI(t, factory(stub), "", "discover", "--config", cfg, "--out", out)
	if code != ExitNoArtifact {
		t.Fatalf("exit %d, se esperaba 1: %s", code, stderr)
	}
	if !strings.Contains(stderr, "informe publicado") {
		t.Fatalf("stderr debe declarar que el informe se publicó pese al fallo: %q", stderr)
	}
	r := readReport(t, out)
	if len(r.Providers) != 1 || r.Providers[0].Error == "" {
		t.Fatalf("el informe debe conservar el fallo: %#v", r.Providers)
	}
}

// La configuración export.include_warnings también aplica en `discover`.
func TestDiscoverIncludeWarningsConfigPrecedence(t *testing.T) {
	cfg := config.Default()
	if discoverIncludeWarnings(false, cfg) {
		t.Fatal("por defecto no debe incluir advertencias")
	}
	cfg.Export.IncludeWarnings = true
	if !discoverIncludeWarnings(false, cfg) {
		t.Fatal("export.include_warnings debe activar advertencias en discover")
	}
	if !discoverIncludeWarnings(true, config.Default()) {
		t.Fatal("--include-warnings debe activar advertencias")
	}
}

// T-CLI-07: cero candidatos es éxito, no fallo.
func TestDiscoverZeroCandidatesSucceeds(t *testing.T) {
	dir := t.TempDir()
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"providers":["github"],"seeds":["iptv"],"state_dir":%q}}`,
		filepath.ToSlash(dir)+"/state"))
	out := filepath.Join(dir, "report.json")
	code, stderr := runDiscoverCLI(t, factory(&stubProvider{id: "github", status: discovery.StatusEnabled}),
		"", "discover", "--config", cfg, "--out", out)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	r := readReport(t, out)
	if len(r.Candidates) != 0 || r.Totals.Queries != 1 {
		t.Fatalf("informe: %#v", r)
	}
}

// T-CLI-08: --dry-run no consulta proveedores, no descarga y no escribe frontier.
func TestDiscoverDryRunTouchesNothing(t *testing.T) {
	dir := t.TempDir()
	stub := &stubProvider{id: "github", status: discovery.StatusEnabled}
	state := filepath.Join(dir, "state")
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"providers":["github"],"seeds":["iptv m3u"],"state_dir":%q}}`,
		filepath.ToSlash(state)))
	out := filepath.Join(dir, "report.json")
	code, stderr := runDiscoverCLI(t, factory(stub), "", "discover", "--config", cfg, "--out", out, "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if stub.calls != 0 {
		t.Fatalf("dry-run no debe consultar: %d llamadas", stub.calls)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("dry-run no debe escribir el informe en --out")
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("dry-run no debe crear el directorio de estado/frontier")
	}
	if !strings.Contains(stderr, "iptv m3u") {
		t.Fatalf("dry-run debe mostrar la consulta: %s", stderr)
	}
	if !json.Valid([]byte(strings.TrimSpace(stderr))) {
		t.Fatalf("dry-run debe imprimir un informe JSON: %s", stderr)
	}
}

// T-CLI-09: export.policy se rechaza como clave desconocida.
func TestDiscoverRejectsExportPolicy(t *testing.T) {
	cfg := writeCfg(t, `{"export":{"policy":"warn"}}`)
	code, stderr := runDiscoverCLI(t, factory(), "", "discover", "--config", cfg)
	if code != ExitUsage {
		t.Fatalf("exit %d, se esperaba 2", code)
	}
	if !strings.Contains(stderr, "policy") {
		t.Fatalf("mensaje: %q", stderr)
	}
}

// T-CLI-10: discovery.respect_robots se rechaza: robots es incondicional.
func TestDiscoverRejectsRespectRobots(t *testing.T) {
	cfg := writeCfg(t, `{"discovery":{"respect_robots":false}}`)
	code, stderr := runDiscoverCLI(t, factory(), "", "discover", "--config", cfg)
	if code != ExitUsage {
		t.Fatalf("exit %d, se esperaba 2", code)
	}
	if !strings.Contains(stderr, "respect_robots") {
		t.Fatalf("mensaje: %q", stderr)
	}
}

// T-CLI-20: los límites de red y reintento de los proveedores salen de
// `discovery.*`; la función de mapeo no deja ningún literal escondido.
func TestProviderSettingsFromConfig(t *testing.T) {
	cfg := config.Config{
		Transport: config.Transport{
			DNSTimeout:     config.Duration(150 * time.Millisecond),
			ConnectTimeout: config.Duration(400 * time.Millisecond),
			TLSTimeout:     config.Duration(600 * time.Millisecond),
		},
		Discovery: config.Discovery{
			RequestTimeout:   config.Duration(7 * time.Second),
			MaxRedirects:     4,
			RetryMaxAttempts: 5,
			RetryBackoff: config.DiscoveryBackoff{
				Base:   config.Duration(250 * time.Millisecond),
				Factor: 3,
				Jitter: 0.1,
				Cap:    config.Duration(2 * time.Second),
			},
		},
	}
	got := providerSettingsFrom(cfg)
	if got.DNSTimeout != 150*time.Millisecond || got.ConnectTimeout != 400*time.Millisecond || got.TLSTimeout != 600*time.Millisecond {
		t.Fatalf("fases de red = %+v", got)
	}
	if got.RequestTimeout != 7*time.Second || got.MaxRedirects != 4 || got.RetryMaxAttempts != 5 {
		t.Fatalf("límites = %+v", got)
	}
	if got.RetryBase != 250*time.Millisecond || got.RetryFactor != 3 || got.RetryJitter != 0.1 || got.RetryCap != 2*time.Second {
		t.Fatalf("backoff = %+v", got)
	}
}

// El gate manual de derechos se retiró: --source-rights ya no existe y se rechaza.
func TestSourceRightsFlagRemoved(t *testing.T) {
	code, stderr := runDiscoverCLI(t, factory(), "", "discover", "--source-rights", "x.json")
	if code != ExitUsage {
		t.Fatalf("exit %d, se esperaba 2: %s", code, stderr)
	}
	if !strings.Contains(stderr, "source-rights") {
		t.Fatalf("el error debe nombrar el flag retirado: %q", stderr)
	}
}

// T1.1/T1.2: el informe publicado por el CLI conserva los campos aditivos del
// modelo de resultado y el presupuesto por fases.
func TestDiscoverReportCarriesAdditiveResultModel(t *testing.T) {
	dir := t.TempDir()
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"providers":["github"],"seeds":["iptv"],"state_dir":%q}}`,
		filepath.ToSlash(dir)+"/state"))
	out := filepath.Join(dir, "report.json")
	code, stderr := runDiscoverCLI(t, factory(&stubProvider{id: "github", status: discovery.StatusEnabled}),
		"", "discover", "--config", cfg, "--out", out)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	r := readReport(t, out)
	if r.ResultModelName() != discovery.ResultModelV2 {
		t.Fatalf("modelo = %q", r.ResultModelName())
	}
	if len(r.BudgetPhases) == 0 || len(r.Reasons) == 0 {
		t.Fatalf("campos aditivos ausentes: budget=%#v reasons=%#v", r.BudgetPhases, r.Reasons)
	}
}

// T1.3 / P-DEF13: el CLI proyecta los veredictos reales en summary.validation
// antes de publicar, separando observación de escritura.
func TestAttachValidationSummary(t *testing.T) {
	rep := discovery.RunReport{ResultModel: discovery.ResultModelV2}
	observed := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	written := observed.Add(150 * time.Millisecond)
	attachValidationSummary(&rep, []contract.Verdict{
		{State: contract.StateFunctional, Level: contract.LevelAdvance, Attempts: 1},
		{State: contract.StateUnavailable, Level: contract.LevelTransport},
	}, observed, written)
	if rep.Summary == nil || rep.Summary.Validation == nil {
		t.Fatal("summary.validation no adjuntado")
	}
	v := rep.Summary.Validation
	if v.Total != 2 || v.Functional != 1 || v.NonFunctional != 1 {
		t.Fatalf("summary.validation = %#v", v)
	}
	if v.DurationMs != 150 || len(v.Observations) != 2 {
		t.Fatalf("observabilidad = %#v", v)
	}
	if !v.ObservedAt.Equal(observed) || !v.WrittenAt.Equal(written) {
		t.Fatalf("timestamps = observed %v written %v", v.ObservedAt, v.WrittenAt)
	}
}

// DEF-22: la salida CLI informa la duración de la corrida.
func TestDiscoverReportsDuration(t *testing.T) {
	dir := t.TempDir()
	cfg := writeCfg(t, fmt.Sprintf(`{"discovery":{"providers":["github"],"seeds":["iptv"],"state_dir":%q}}`,
		filepath.ToSlash(dir)+"/state"))
	code, stderr := runDiscoverCLI(t, factory(&stubProvider{id: "github", status: discovery.StatusEnabled}),
		"", "discover", "--config", cfg, "--out", filepath.Join(dir, "report.json"))
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "duración:") || !strings.Contains(stderr, "ms") {
		t.Fatalf("sin duración en la salida CLI: %q", stderr)
	}
}

// T2.1: el CLI construye los proveedores web declarados desde la configuración.
func TestDiscoverBuildsWebProviders(t *testing.T) {
	cfg := config.Default()
	cfg.Discovery.Providers = []string{"webindex", "websearch"}
	cfg.Discovery.WebIndexes = []string{"https://example.test/index.html"}
	cfg.Discovery.WebSearchURL = "https://example.test/search?q={q}&page={page}"
	got, err := newDiscoverProviders(cfg, cfg.Discovery.Providers)
	if err != nil {
		t.Fatalf("proveedores: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("proveedores = %d, quiero 2", len(got))
	}
	for _, p := range got {
		if p.Status() != discovery.StatusEnabled {
			t.Fatalf("%s no está habilitado: %s", p.ID(), p.Status())
		}
	}
}

// T2.1: sin lista fija, el registro enumera todos los adaptadores. Los públicos
// operan sin configuración; los que exigen configuración permanecen visibles con
// su requisito exacto y nunca se presentan como operativos.
func TestDiscoverDefaultProvidersAreReady(t *testing.T) {
	cfg := config.Default()
	got, err := newDiscoverProviders(cfg, cfg.Discovery.Providers)
	if err != nil {
		t.Fatalf("proveedores: %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("proveedores registrados = %d, quiero 6", len(got))
	}
	byID := map[string]discovery.Provider{}
	for _, p := range got {
		byID[string(p.ID())] = p
	}
	for _, id := range []string{"github", "gitlab", "hn", "iptvindex"} {
		p := byID[id]
		if p == nil {
			t.Fatalf("falta proveedor registrado %s", id)
		}
		if p.Status() != discovery.StatusEnabled {
			t.Fatalf("%s no está habilitado por defecto: %s", id, p.Status())
		}
		if av := discovery.ProviderAvailability(p); av != discovery.AvailabilityReady {
			t.Fatalf("%s disponibilidad = %s, quiero ready", id, av)
		}
	}
	for _, id := range []string{"webindex", "websearch"} {
		p := byID[id]
		if p == nil {
			t.Fatalf("falta proveedor registrado %s", id)
		}
		if av := discovery.ProviderAvailability(p); av != discovery.AvailabilityConfigurationRequired {
			t.Fatalf("%s disponibilidad = %s, quiero configuration_required", id, av)
		}
		reqs := discovery.ProviderRequirements(p)
		if len(reqs) == 0 || reqs[0].Satisfied || reqs[0].Description == "" {
			t.Fatalf("%s requisitos = %#v", id, reqs)
		}
	}
	if !byID["hn"].Capabilities().Has(discovery.CapSearch) {
		t.Fatalf("hn sin capacidad de búsqueda: %s", byID["hn"].Capabilities())
	}
	if !byID["iptvindex"].Capabilities().Has(discovery.CapPublicIndex) {
		t.Fatalf("iptvindex sin capacidad de índice público: %s", byID["iptvindex"].Capabilities())
	}
}

// T2.1: el proveedor de índice público tiene URL canónica sin configuración manual.
func TestDiscoverBuildsRealWebProviders(t *testing.T) {
	cfg := config.Default()
	cfg.Discovery.Providers = []string{"hn", "iptvindex", "gitlab"}
	got, err := newDiscoverProviders(cfg, cfg.Discovery.Providers)
	if err != nil {
		t.Fatalf("proveedores: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("proveedores = %d, quiero 3", len(got))
	}
	for _, p := range got {
		if p.Status() != discovery.StatusEnabled {
			t.Fatalf("%s no habilitado: %s", p.ID(), p.Status())
		}
	}
}
