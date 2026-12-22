package cli

import (
	"flag"
	"fmt"
	"io"

	"scanneriptv/internal/catalog"
	"scanneriptv/internal/health"
)

func healthUsage(w io.Writer) {
	fmt.Fprintln(w, `  iptvscan health run [--limit N] [--config <json>]
  iptvscan health query [--channel <id>] [--limit N] [--config <json>]`)
}

// runHealth implements the bounded, CLI-invoked health monitor (D-A5/D-A7).
// It never starts a resident daemon and never exposes full URLs.
func runHealth(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "error: falta el subcomando de health (run|query)")
		healthUsage(stderr)
		return ExitUsage
	}
	switch args[0] {
	case "run":
		return runHealthRun(args[1:], stdout, stderr)
	case "query":
		return runHealthQuery(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: subcomando health desconocido %q\n", args[0])
		healthUsage(stderr)
		return ExitUsage
	}
}

func runHealthRun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("health run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	limit := fs.Int("limit", 0, "máximo de canales a revalidar (0 = configuración)")
	if err := parseFlags(fs, args); err != nil {
		return helpCode(err)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	if *limit > 0 {
		cfg.Health.Limit = *limit
	}
	cat, err := catalog.Open(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: catálogo no disponible: %v\n", err)
		return ExitNoArtifact
	}
	defer func() { _ = cat.Close() }()
	candidates, err := cat.HealthCandidates(cfg.Health.Limit)
	if err != nil {
		fmt.Fprintf(stderr, "error: consultar candidatos: %v\n", err)
		return ExitNoArtifact
	}
	results, err := health.Run(nil, cfg, cat, candidates)
	if err != nil {
		fmt.Fprintf(stderr, "error: ejecutar health: %v\n", err)
		return ExitNoArtifact
	}
	out := struct {
		Checked int             `json:"checked"`
		Results []health.Result `json:"results"`
	}{Checked: len(results), Results: results}
	if err := writeJSON(stdout, out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func runHealthQuery(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("health query", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	channel := fs.String("channel", "", "channel_id a consultar (opcional)")
	limit := fs.Int("limit", 0, "máximo de observaciones (0 = 100)")
	if err := parseFlags(fs, args); err != nil {
		return helpCode(err)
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
	rows, err := cat.HealthChecks(*channel, *limit)
	if err != nil {
		fmt.Fprintf(stderr, "error: consultar health: %v\n", err)
		return ExitNoArtifact
	}
	out := struct {
		Count int                         `json:"count"`
		Rows  []catalog.HealthCheckRecord `json:"checks"`
	}{Count: len(rows), Rows: rows}
	if err := writeJSON(stdout, out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}
