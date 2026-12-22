package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"scanneriptv/internal/discovery"
)

// runFrontierCompact expone la compactación de frontier como operación
// explícita de mantenimiento (N-08). No se ejecuta automáticamente: el log
// sigue siendo la verdad hasta que el snapshot se publica y el rename del log
// se confirma dentro de Compact.
func runFrontierCompact(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("frontier compact", flag.ContinueOnError)
	fs.SetOutput(stderr)
	runID := fs.String("run", "", "run_id de la corrida a compactar")
	dir := fs.String("dir", "", "directorio de estado (default: discovery.state_dir)")
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := parseFlags(fs, args); err != nil {
		return helpCode(err)
	}
	if *runID == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "error: frontier compact requiere --run y no acepta posicionales")
		return exitFor("usage")
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	stateDir := *dir
	if stateDir == "" {
		stateDir = cfg.Discovery.StateDir
	}
	runDir := filepath.Join(stateDir, *runID)
	rc, err := discovery.ReadRunConfig(runDir)
	if err != nil {
		fmt.Fprintf(stderr, "error: configuración de corrida: %v\n", err)
		return exitFor("usage")
	}
	f, err := discovery.OpenFrontier(discovery.FrontierOptions{
		Dir: runDir, RunID: *runID, ConfigDigest: rc.ConfigDigest,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: frontier: %v\n", err)
		return exitFor("no_artifact")
	}
	defer func() { _ = f.Close() }()
	if err := f.Compact(); err != nil {
		fmt.Fprintf(stderr, "error: compactar frontier: %v\n", err)
		return exitFor("no_artifact")
	}
	out := struct {
		RunID     string `json:"run_id"`
		Compacted bool   `json:"compacted"`
	}{RunID: *runID, Compacted: true}
	if err := json.NewEncoder(stdout).Encode(out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitFor("no_artifact")
	}
	return exitFor("published")
}
