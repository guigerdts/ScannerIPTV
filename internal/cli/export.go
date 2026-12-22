package cli

import (
	"flag"
	"fmt"
	"io"

	"scanneriptv/internal/catalog"
	"scanneriptv/internal/exportplan"
)

func exportUsage(w io.Writer) {
	fmt.Fprintln(w, `  iptvscan export --from-catalog [--output <m3u>] [--include-warnings | --strict]
                   [--use-health] [--epg-required] [--group <nombre>] [--limit N] [--config <json>]`)
}

// runExport implements the opt-in catalog-driven export (D-A10). The classic
// scan/xtream output path is untouched.
func runExport(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fromCatalog := fs.Bool("from-catalog", false, "planificar desde el índice SQLite")
	output := fs.String("output", "", "archivo M3U de salida")
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	include := fs.Bool("include-warnings", false, "incluir FUNCIONAL CON ADVERTENCIAS")
	strict := fs.Bool("strict", false, "anular include_warnings")
	useHealth := fs.Bool("use-health", false, "exigir salud healthy (opt-in)")
	epgRequired := fs.Bool("epg-required", false, "exigir programa EPG (opt-in)")
	group := fs.String("group", "", "filtrar por group-title")
	limit := fs.Int("limit", 0, "máximo de candidatos (0 = 100)")
	if err := parseFlags(fs, args); err != nil {
		return helpCode(err)
	}
	if *include && *strict {
		fmt.Fprintln(stderr, "error: --include-warnings y --strict son excluyentes")
		exportUsage(stderr)
		return ExitUsage
	}
	if !*fromCatalog || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "error: export requiere --from-catalog y no acepta posicionales")
		exportUsage(stderr)
		return ExitUsage
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	if *output != "" {
		cfg.Export.Output = *output
	}
	cat, err := catalog.Open(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: catálogo no disponible: %v\n", err)
		return ExitNoArtifact
	}
	defer func() { _ = cat.Close() }()
	plan, manifestID, err := exportplan.Publish(nil, cfg, cat, exportplan.Options{
		IncludeWarnings: *include,
		Strict:          *strict,
		UseHealth:       *useHealth,
		EPGRequired:     *epgRequired,
		Group:           *group,
		Limit:           *limit,
	}, cfg.Export.Output)
	if err != nil {
		fmt.Fprintf(stderr, "error: exportar desde catálogo: %v\n", err)
		return ExitNoArtifact
	}
	published := plan.ManifestError == ""
	if !published {
		fmt.Fprintf(stderr, "M3U publicado; manifiesto no registrado: %s (salida %d)\n",
			plan.ManifestError, ExitPublishedIncomplete)
	}
	out := struct {
		Output        string `json:"output"`
		Included      int    `json:"included"`
		Excluded      int    `json:"excluded"`
		ManifestID    string `json:"manifest_id"`
		Policy        string `json:"policy"`
		ManifestError string `json:"manifest_error,omitempty"`
		Published     bool   `json:"published"`
	}{Output: cfg.Export.Output, Included: plan.Included, Excluded: plan.Excluded,
		ManifestID: manifestID, Policy: plan.Policy, ManifestError: plan.ManifestError,
		Published: published}
	if err := writeJSON(stdout, out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	if !published {
		return exitFor("published_incomplete")
	}
	return ExitOK
}
