// Package cli interpreta los argumentos, aplica precedencia CLI > archivo >
// defaults, valida antes de tocar red o disco y delega la corrida en app.
package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"scanneriptv/internal/adapters/xtream"
	"scanneriptv/internal/app"
	"scanneriptv/internal/catalog"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/source"
)

// Códigos de salida del contrato (doc 03 §2).
const (
	ExitOK         = 0
	ExitNoArtifact = 1
	ExitUsage      = 2
	ExitCancelled  = 3
)

// multiString acumula un flag repetible.
type multiString []string

func (m *multiString) String() string { return strings.Join(*m, ",") }

// Set agrega un valor al acumulador.
func (m *multiString) Set(v string) error {
	*m = append(*m, v)
	return nil
}

// Run ejecuta el CLI y devuelve el código de salida.
func Run(args []string, stdin io.Reader, stderr io.Writer) int {
	if stderr == nil {
		stderr = os.Stderr
	}
	if len(args) == 0 {
		usage(stderr)
		return ExitUsage
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(stderr, version())
		return ExitOK
	case "discover":
		return runDiscover(args[1:], stdin, stderr)
	case "catalog":
		return runCatalog(args[1:], stdin, os.Stdout, stderr)
	case "health":
		return runHealth(args[1:], stdin, os.Stdout, stderr)
	case "epg":
		return runEPG(args[1:], stdin, os.Stdout, stderr)
	case "export":
		return runExport(args[1:], stdin, os.Stdout, stderr)
	case "scan":
		return runScan(args[1:], stdin, stderr)
	case "xtream":
		return runXtream(args[1:], stdin, stderr)
	case "-h", "--help", "help":
		usage(stderr)
		return ExitOK
	}
	fmt.Fprintf(stderr, "error: subcomando desconocido %q\n", args[0])
	usage(stderr)
	return ExitUsage
}

func runScan(args []string, stdin io.Reader, stderr io.Writer) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var inputs, epgs multiString
	output := fs.String("output", "", "archivo M3U de salida")
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	include := fs.Bool("include-warnings", false, "exportar también los canales con advertencias de reproducción")
	strict := fs.Bool("strict", false, "no exportar canales con advertencias (anula include_warnings)")
	strictSources := fs.Bool("strict-sources", false, "abortar si una fuente falla como unidad")
	jobs := fs.Int("jobs", 0, "workers concurrentes (0 = configuración)")
	perHost := fs.Int("per-host", 0, "conexiones simultáneas por host (0 = configuración)")
	timeout := fs.Duration("timeout", 0, "timeout total por canal (0 = configuración)")
	fs.Var(&inputs, "input", "ruta local o URL de lista (repetible)")
	fs.Var(&epgs, "epg", "guía XMLTV opcional (repetible)")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	if *include && *strict {
		fmt.Fprintln(stderr, "error: --include-warnings y --strict son mutuamente excluyentes")
		return ExitUsage
	}
	if len(inputs) == 0 {
		fmt.Fprintln(stderr, "error: se requiere al menos un --input")
		return ExitUsage
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	if err := applyOverrides(&cfg, *jobs, *perHost, *timeout); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitUsage
	}
	ins := make([]source.Input, 0, len(inputs)+len(epgs))
	for _, in := range inputs {
		ins = append(ins, source.Input{Ref: in})
	}
	for _, e := range epgs {
		ins = append(ins, source.Input{Ref: "epg:" + e})
	}
	return dispatch(cfg, ins, *include, *strict, *strictSources, *output, stderr)
}

func runXtream(args []string, stdin io.Reader, stderr io.Writer) int {
	fs := flag.NewFlagSet("xtream", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "host del portal (puede incluir :puerto)")
	user := fs.String("user", "", "usuario del portal")
	passEnv := fs.String("password-env", "", "variable de entorno con la contraseña")
	passStdin := fs.Bool("password-stdin", false, "leer la contraseña de stdin")
	output := fs.String("output", "", "archivo M3U de salida")
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	include := fs.Bool("include-warnings", false, "exportar también los canales con advertencias")
	strict := fs.Bool("strict", false, "no exportar canales con advertencias")
	strictSources := fs.Bool("strict-sources", false, "abortar si una fuente falla como unidad")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	if *include && *strict {
		fmt.Fprintln(stderr, "error: --include-warnings y --strict son mutuamente excluyentes")
		return ExitUsage
	}
	if *host == "" || *user == "" {
		fmt.Fprintln(stderr, "error: --host y --user son obligatorios")
		return ExitUsage
	}
	if (*passEnv != "") == *passStdin {
		fmt.Fprintln(stderr, "error: se requiere exactamente uno de --password-env o --password-stdin")
		return ExitUsage
	}
	var password string
	if *passEnv != "" {
		v, ok := os.LookupEnv(*passEnv)
		if !ok || v == "" {
			fmt.Fprintf(stderr, "error: la variable %s no existe o está vacía\n", *passEnv)
			return ExitUsage
		}
		password = v
	} else {
		data, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			fmt.Fprintln(stderr, "error: no se pudo leer la contraseña de stdin")
			return ExitUsage
		}
		password = strings.TrimRight(string(data), "\r\n")
		if password == "" {
			fmt.Fprintln(stderr, "error: contraseña vacía en stdin")
			return ExitUsage
		}
	}
	scheme := "http"
	if strings.HasPrefix(*host, "https://") || strings.HasPrefix(*host, "http://") {
		if i := strings.Index(*host, "://"); i > 0 {
			scheme = (*host)[:i]
			*host = (*host)[i+3:]
		}
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	in := source.Input{
		Ref:    scheme + "://" + *host,
		Xtream: &xtream.Credentials{Scheme: scheme, Host: *host, User: *user, Password: password},
	}
	return dispatch(cfg, []source.Input{in}, *include, *strict, *strictSources, *output, stderr)
}

// dispatch arma el contexto con cancelación por señal y ejecuta la corrida.
func dispatch(cfg config.Config, ins []source.Input, include, strict, strictSources bool, output string, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// La contraseña nunca viaja en el comando registrado.
	cmd := redactedCommand(ins)
	code, rep := app.Run(ctx, app.Options{
		Config: cfg, Inputs: ins,
		IncludeWarn: include || cfg.Export.IncludeWarnings,
		Strict:      strict, StrictSources: strictSources,
		Output: output, Version: version(), Command: cmd,
		Stderr: stderr,
	})
	// El resultado de app.Run ya distingue cancelación antes del rename de una
	// publicación confirmada; una señal posterior al rename no la reescribe (G-2).
	return app.ExitForRun(ctx, code, rep)
}

func redactedCommand(ins []source.Input) []string {
	out := []string{"iptvscan"}
	for _, in := range ins {
		if in.Xtream != nil {
			out = append(out, "xtream", in.Xtream.Scheme+"://"+in.Xtream.Host)
			continue
		}
		out = append(out, contract.Redact(in.Ref))
	}
	return out
}

func loadConfig(path string, stderr io.Writer) (config.Config, int) {
	if path == "" {
		return config.Default(), 0
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintf(stderr, "error de configuración: %v\n", err)
		return config.Config{}, ExitUsage
	}
	return cfg, 0
}

// applyOverrides aplica la precedencia CLI > archivo > defaults y revalida.
func applyOverrides(cfg *config.Config, jobs, perHost int, timeout time.Duration) error {
	if jobs > 0 {
		cfg.Jobs.Workers = jobs
		if cfg.Jobs.PerHost > jobs {
			cfg.Jobs.PerHost = jobs
		}
	}
	if perHost > 0 {
		cfg.Jobs.PerHost = perHost
	}
	if timeout > 0 {
		cfg.Retry.TotalTimeout = config.Duration(timeout)
	}
	return cfg.Validate()
}

func version() string { return "iptvscan 0.3.0 (producto ampliado)" }

func usage(w io.Writer) {
	fmt.Fprintln(w, `uso:
  iptvscan scan --input <ruta|URL> [--input ...] [--epg <xml>]
                [--output <archivo>] [--config <json>]
                [--include-warnings | --strict] [--strict-sources]
                [--jobs N] [--per-host N] [--timeout <dur>]
  iptvscan xtream --host <host> --user <usuario>
                  (--password-env <VAR> | --password-stdin)
                  [--output <archivo>] [--config <json>]
                  [--include-warnings | --strict] [--strict-sources]
  iptvscan discover [--config <json>] [--provider <id> | --providers <id,...>]
                    [--out <json> | --report <json>] [--export <m3u>]
                    [--resume <run_id>] [--dry-run]
                    [--include-warnings | --strict]
  iptvscan catalog init [--config <json>]
  iptvscan catalog import --dir <run-dir> [--config <json>]
  iptvscan catalog project --input <ruta|URL> [--config <json>]
  iptvscan catalog prune [--config <json>]
  iptvscan catalog query (channels|observations|counts|integrity) [flags] [--config <json>]
  iptvscan catalog project --input <ruta|URL> [--config <json>]
  iptvscan catalog prune [--config <json>]
  iptvscan health run [--limit N] [--config <json>]
  iptvscan health query [--channel <id>] [--limit N] [--config <json>]
  iptvscan epg import --file <guia.xmltv> [--config <json>]
  iptvscan epg match [--limit N] [--config <json>]
  iptvscan epg query [--channel <id>] [--from <RFC3339>] [--to <RFC3339>] [--limit N] [--config <json>]
  iptvscan export --from-catalog [--output <m3u>] [--include-warnings | --strict]
                  [--use-health] [--epg-required] [--group <nombre>] [--limit N] [--config <json>]
  iptvscan version

códigos de salida: 0 artefacto publicado, 1 sin artefacto, 2 uso/configuración, 3 cancelado`)
	fmt.Fprintln(w)
	fmt.Fprintln(w, NoticeResponsibility)
}

// runCatalog implements the optional SQLite catalog commands (D-A5). Queries
// open the catalog read-only and every emitted URL is already redacted. JSON
// results go to stdout; diagnostics go to stderr.
func runCatalog(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "error: falta el subcomando de catalog (init|import|query)")
		catalogUsage(stderr)
		return ExitUsage
	}
	switch args[0] {
	case "init":
		return runCatalogInit(args[1:], stdout, stderr)
	case "import":
		return runCatalogImport(args[1:], stdout, stderr)
	case "project":
		return runCatalogProject(args[1:], stdout, stderr)
	case "prune":
		return runCatalogPrune(args[1:], stdout, stderr)
	case "query":
		return runCatalogQuery(args[1:], stdout, stderr)
	case "integrity":
		return runCatalogQuery([]string{"integrity"}, stdout, stderr)
	case "-h", "--help", "help":
		catalogUsage(stderr)
		return ExitOK
	default:
		fmt.Fprintf(stderr, "error: subcomando catalog desconocido %q\n", args[0])
		catalogUsage(stderr)
		return ExitUsage
	}
}

func catalogUsage(w io.Writer) {
	fmt.Fprintln(w, `uso:
  iptvscan catalog init [--config <json>]
  iptvscan catalog import --dir <run-dir> [--config <json>]
  iptvscan catalog query channels [--state <estado>] [--limit N] [--config <json>]
  iptvscan catalog query observations [--channel <id>] [--since <RFC3339|dur>] [--limit N] [--config <json>]
  iptvscan catalog query counts [--config <json>]
  iptvscan catalog query integrity [--config <json>]`)
}

func runCatalogInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("catalog init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	cat, err := catalog.Open(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	defer func() { _ = cat.Close() }()
	out := struct {
		Path          string `json:"path"`
		SchemaVersion int    `json:"schema_version"`
	}{Path: cat.Path(), SchemaVersion: cat.SchemaVersion()}
	if err := writeJSON(stdout, out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func runCatalogImport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("catalog import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "directorio de corrida (journal o discovery)")
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	if strings.TrimSpace(*dir) == "" {
		fmt.Fprintln(stderr, "error: se requiere --dir")
		return ExitUsage
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	cat, err := catalog.Open(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	defer func() { _ = cat.Close() }()
	res, err := cat.ImportDir(context.Background(), *dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	if err := writeJSON(stdout, res); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func runCatalogQuery(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "error: se requiere query channels|observations|counts|integrity")
		catalogUsage(stderr)
		return ExitUsage
	}
	kind := args[0]
	rest := args[1:]
	switch kind {
	case "channels":
		return runCatalogQueryChannels(rest, stdout, stderr)
	case "observations":
		return runCatalogQueryObservations(rest, stdout, stderr)
	case "counts":
		return runCatalogQueryCounts(rest, stdout, stderr)
	case "integrity":
		return runCatalogQueryIntegrity(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: consulta de catálogo desconocida %q\n", kind)
		catalogUsage(stderr)
		return ExitUsage
	}
}

func openCatalogReadOnly(cfgPath string, stderr io.Writer) (*catalog.Catalog, int) {
	cfg, code := loadConfig(cfgPath, stderr)
	if code != 0 {
		return nil, code
	}
	cat, err := catalog.OpenReadOnly(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return nil, ExitNoArtifact
	}
	return cat, ExitOK
}

func runCatalogQueryChannels(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("catalog query channels", flag.ContinueOnError)
	fs.SetOutput(stderr)
	stateName := fs.String("state", "", "estado de validación (opcional)")
	limit := fs.Int("limit", 100, "máximo de filas")
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	if *limit < 1 {
		fmt.Fprintln(stderr, "error: --limit debe ser >= 1")
		return ExitUsage
	}
	var state contract.State
	if strings.TrimSpace(*stateName) != "" {
		parsed, ok := catalog.ParseState(strings.TrimSpace(*stateName))
		if !ok {
			fmt.Fprintf(stderr, "error: estado desconocido %q\n", *stateName)
			return ExitUsage
		}
		state = parsed
	}
	cat, code := openCatalogReadOnly(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	defer func() { _ = cat.Close() }()
	var (
		rows []catalog.ChannelRecord
		err  error
	)
	if state == 0 {
		rows, err = cat.Channels(*limit)
	} else {
		rows, err = cat.ChannelsByState(state, *limit)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	if err := writeJSON(stdout, rows); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func runCatalogQueryObservations(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("catalog query observations", flag.ContinueOnError)
	fs.SetOutput(stderr)
	channelID := fs.String("channel", "", "id de canal")
	sinceRaw := fs.String("since", "", "RFC3339 o duración (p. ej. 24h)")
	limit := fs.Int("limit", 100, "máximo de filas")
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	if *limit < 1 {
		fmt.Fprintln(stderr, "error: --limit debe ser >= 1")
		return ExitUsage
	}
	var since time.Time
	if strings.TrimSpace(*sinceRaw) != "" {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*sinceRaw)); err == nil {
			since = t
		} else if d, derr := time.ParseDuration(strings.TrimSpace(*sinceRaw)); derr == nil && d > 0 {
			since = time.Now().UTC().Add(-d)
		} else {
			fmt.Fprintf(stderr, "error: --since inválido %q\n", *sinceRaw)
			return ExitUsage
		}
	}
	if strings.TrimSpace(*channelID) != "" && !since.IsZero() {
		fmt.Fprintln(stderr, "error: --channel y --since son mutuamente excluyentes")
		return ExitUsage
	}
	cat, code := openCatalogReadOnly(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	defer func() { _ = cat.Close() }()
	var (
		rows []catalog.ObservationRecord
		err  error
	)
	if strings.TrimSpace(*channelID) != "" {
		rows, err = cat.ObservationsByChannel(strings.TrimSpace(*channelID))
		if err == nil && len(rows) > *limit {
			rows = rows[:*limit]
		}
	} else {
		rows, err = cat.RecentObservations(since, *limit)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	if err := writeJSON(stdout, rows); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func runCatalogQueryCounts(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("catalog query counts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	cat, code := openCatalogReadOnly(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	defer func() { _ = cat.Close() }()
	counts, err := cat.Counts()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	if err := writeJSON(stdout, counts); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func runCatalogQueryIntegrity(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("catalog query integrity", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	cat, code := openCatalogReadOnly(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	defer func() { _ = cat.Close() }()
	if err := cat.IntegrityCheck(); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	out := struct {
		OK            bool   `json:"ok"`
		Path          string `json:"path"`
		SchemaVersion int    `json:"schema_version"`
	}{OK: true, Path: cat.Path(), SchemaVersion: cat.SchemaVersion()}
	if err := writeJSON(stdout, out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("serializar salida JSON: %w", err)
	}
	return nil
}
