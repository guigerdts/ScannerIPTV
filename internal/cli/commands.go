package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// commandSpec es la única fuente de la ayuda: la tabla alimenta la ayuda
// global, la de subcomandos y la documentación (DEF-08/DEF-10/N-07).
type commandSpec struct {
	Path  string
	Usage string
}

var commandTable = []commandSpec{
	{"scan", "iptvscan scan --input <ruta|URL> [--input ...] [--epg <xml>]"},
	{"scan", "              [--output <archivo>] [--config <json>]"},
	{"scan", "              [--include-warnings | --strict] [--strict-sources]"},
	{"scan", "              [--jobs N] [--per-host N] [--timeout <dur>]"},
	{"xtream", "iptvscan xtream --host <host> --user <usuario>"},
	{"xtream", "              (--password-env <VAR> | --password-stdin)"},
	{"xtream", "              [--output <archivo>] [--config <json>]"},
	{"xtream", "              [--include-warnings | --strict] [--strict-sources]"},
	{"discover", "iptvscan discover [--config <json>] [--provider <id> | --providers <id,...>]"},
	{"discover", "              [--out <json> | --report <json>] [--export <m3u>]"},
	{"discover", "              [--resume <run_id>] [--dry-run]"},
	{"discover", "              [--include-warnings | --strict]"},
	{"catalog init", "iptvscan catalog init [--config <json>]"},
	{"catalog import", "iptvscan catalog import --dir <run-dir> [--config <json>]"},
	{"catalog project", "iptvscan catalog project --input <ruta|URL> [--config <json>] [--timeout <dur>] [--concurrency N]"},
	{"catalog prune", "iptvscan catalog prune [--config <json>]"},
	{"catalog query", "iptvscan catalog query (channels|observations|counts|integrity) [flags] [--config <json>]"},
	{"health run", "iptvscan health run [--limit N] [--config <json>]"},
	{"health query", "iptvscan health query [--channel <id>] [--limit N] [--config <json>]"},
	{"epg import", "iptvscan epg import --file <guia.xmltv> [--config <json>]"},
	{"epg match", "iptvscan epg match [--limit N] [--config <json>]"},
	{"epg query", "iptvscan epg query [--channel <id>] [--from <RFC3339>] [--to <RFC3339>] [--limit N] [--config <json>]"},
	{"export", "iptvscan export --from-catalog [--output <m3u>] [--include-warnings | --strict]"},
	{"export", "              [--use-health] [--epg-required] [--group <nombre>] [--limit N] [--config <json>]"},
	{"frontier compact", "iptvscan frontier compact --run <run_id> [--dir <state_dir>] [--config <json>]"},
	{"version", "iptvscan version"},
}

// printCommands imprime solo las líneas del prefijo pedido: "" para la ayuda
// global (sin las de catalog) o "catalog" para la ayuda del subcomando.
func printCommands(w io.Writer, prefix string) {
	fmt.Fprintln(w, "uso:")
	for _, c := range commandTable {
		isCatalog := strings.HasPrefix(c.Path, "catalog ")
		if prefix == "" {
			if isCatalog {
				continue
			}
		} else if !strings.HasPrefix(c.Path, prefix+" ") {
			continue
		}
		fmt.Fprintln(w, "  "+c.Usage)
	}
	if prefix == "" {
		fmt.Fprintln(w, "  iptvscan catalog <init|import|project|prune|query|integrity> (ver iptvscan catalog --help)")
	}
}

var errHelpRequested = errors.New("ayuda solicitada")

// parseFlags centraliza el manejo de -h/--help para todos los subcomandos.
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if strings.HasPrefix(fs.Name(), "catalog ") {
				printCommands(fs.Output(), "catalog")
			} else {
				printCommands(fs.Output(), "")
			}
			return errHelpRequested
		}
		return err
	}
	return nil
}

// helpCode traduce el resultado de parseFlags a un código de salida único.
func helpCode(err error) int {
	if errors.Is(err, errHelpRequested) {
		return ExitOK
	}
	return exitFor("usage")
}
