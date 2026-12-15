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

// RedactedConfig devuelve un mapa con la configuración efectiva sin secretos.
func RedactedConfig(cfg config.Config) map[string]any {
	data, err := json.Marshal(cfg)
	if err != nil {
		return map[string]any{"error": "configuración no serializable"}
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return map[string]any{"error": "configuración no interpretable"}
	}
	return out
}

func version() string { return "iptvscan 0.2.0 (fase-2)" }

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
                    [--source-rights <json>]
                    [--resume <run_id>] [--dry-run]
                    [--include-warnings | --strict]
  iptvscan version

códigos de salida: 0 artefacto publicado, 1 sin artefacto, 2 uso/configuración, 3 cancelado`)
}
