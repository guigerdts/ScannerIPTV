package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"scanneriptv/internal/catalog"
	"scanneriptv/internal/epg"
)

func epgUsage(w io.Writer) {
	fmt.Fprintln(w, `  iptvscan epg import --file <guia.xmltv> [--config <json>]
  iptvscan epg match [--limit N] [--config <json>]
  iptvscan epg query [--channel <id>] [--from <RFC3339>] [--to <RFC3339>] [--limit N] [--config <json>]`)
}

// runEPG implements the bounded XMLTV import/query commands (D-A5/D-A9).
// It never changes validation state, D5 or M3U export.
func runEPG(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "error: falta el subcomando de epg (import|match|query)")
		epgUsage(stderr)
		return ExitUsage
	}
	switch args[0] {
	case "import":
		return runEPGImport(args[1:], stdout, stderr)
	case "match":
		return runEPGMatch(args[1:], stdout, stderr)
	case "query":
		return runEPGQuery(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: subcomando epg desconocido %q\n", args[0])
		epgUsage(stderr)
		return ExitUsage
	}
}

func runEPGImport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("epg import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("file", "", "archivo XMLTV")
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := parseFlags(fs, args); err != nil {
		return helpCode(err)
	}
	if strings.TrimSpace(*file) == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "error: epg import requiere --file y no acepta posicionales")
		epgUsage(stderr)
		return ExitUsage
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	f, err := os.Open(*file)
	if err != nil {
		fmt.Fprintf(stderr, "error: guía ilegible: %v\n", err)
		return ExitNoArtifact
	}
	defer func() { _ = f.Close() }()
	guide, err := epg.ParseDetailed(f, cfg.EPG.MaxChannels, cfg.EPG.MaxProgrammes, cfg.EPG.MaxFieldBytes)
	if err != nil {
		fmt.Fprintf(stderr, "error: XMLTV inválido: %v\n", err)
		return ExitNoArtifact
	}
	cat, err := catalog.Open(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: catálogo no disponible: %v\n", err)
		return ExitNoArtifact
	}
	defer func() { _ = cat.Close() }()
	res, err := cat.ImportEPG(nil, guide, cfg.EPG.RetentionDays, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "error: importar EPG: %v\n", err)
		return ExitNoArtifact
	}
	if err := writeJSON(stdout, res); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func runEPGMatch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("epg match", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	limit := fs.Int("limit", 0, "máximo de canales a coincidir (0 = 100)")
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
	cat, err := catalog.Open(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: catálogo no disponible: %v\n", err)
		return ExitNoArtifact
	}
	defer func() { _ = cat.Close() }()
	matches, err := cat.MatchEPG(nil, cfg.EPG.MatchByName, cfg.EPG.MatchConfidence, *limit)
	if err != nil {
		fmt.Fprintf(stderr, "error: coincidencia EPG: %v\n", err)
		return ExitNoArtifact
	}
	out := struct {
		Count   int                      `json:"count"`
		Matches []catalog.EPGMatchRecord `json:"matches"`
	}{Count: len(matches), Matches: matches}
	if err := writeJSON(stdout, out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func runEPGQuery(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("epg query", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	channel := fs.String("channel", "", "channel_id del catálogo (opcional)")
	from := fs.String("from", "", "desde RFC3339 (opcional)")
	to := fs.String("to", "", "hasta RFC3339 (opcional)")
	limit := fs.Int("limit", 0, "máximo de programas (0 = 100)")
	if err := parseFlags(fs, args); err != nil {
		return helpCode(err)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	var fromAt, toAt time.Time
	var err error
	if *from != "" {
		fromAt, err = time.Parse(time.RFC3339, *from)
		if err != nil {
			fmt.Fprintf(stderr, "error: --from inválido: %v\n", err)
			return ExitUsage
		}
	}
	if *to != "" {
		toAt, err = time.Parse(time.RFC3339, *to)
		if err != nil {
			fmt.Fprintf(stderr, "error: --to inválido: %v\n", err)
			return ExitUsage
		}
	}
	cat, code := openCatalogReadOnly(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	defer func() { _ = cat.Close() }()
	rows, err := cat.Programmes(*channel, fromAt, toAt, *limit)
	if err != nil {
		fmt.Fprintf(stderr, "error: consultar EPG: %v\n", err)
		return ExitNoArtifact
	}
	out := struct {
		Count      int                          `json:"count"`
		Programmes []catalog.EPGProgrammeRecord `json:"programmes"`
	}{Count: len(rows), Programmes: rows}
	if err := writeJSON(stdout, out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}
