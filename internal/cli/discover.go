package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"scanneriptv/internal/app"
	"scanneriptv/internal/atomicfile"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/discovery"
)

// discoverDeps agrupa las dependencias inyectables de `discover`. El factory de
// proveedores existe para que las pruebas no dependan de la red externa; en
// producción construye los proveedores declarados por la configuración.
type discoverDeps struct {
	providers func(config.Config, []string) ([]discovery.Provider, error)
}

// runDiscover es el punto de entrada del subcomando dentro de Run.
func runDiscover(args []string, stdin io.Reader, stderr io.Writer) int {
	return runDiscoverWith(args, stdin, stderr, discoverDeps{providers: newDiscoverProviders})
}

// providerSettingsFrom traduce `transport.*` y `discovery.*` a los límites de red de
// un proveedor. Es el único origen de timeouts y reintentos: no hay literales en la
// ruta de producción.
func providerSettingsFrom(cfg config.Config) discovery.ProviderSettings {
	d, t := cfg.Discovery, cfg.Transport
	return discovery.ProviderSettings{
		DNSTimeout:       t.DNSTimeout.Std(),
		ConnectTimeout:   t.ConnectTimeout.Std(),
		TLSTimeout:       t.TLSTimeout.Std(),
		RequestTimeout:   d.RequestTimeout.Std(),
		MaxRedirects:     d.MaxRedirects,
		RetryMaxAttempts: d.RetryMaxAttempts,
		RetryBase:        d.RetryBackoff.Base.Std(),
		RetryFactor:      d.RetryBackoff.Factor,
		RetryJitter:      d.RetryBackoff.Jitter,
		RetryCap:         d.RetryBackoff.Cap.Std(),
	}
}

// newDiscoverProviders construye los proveedores declarados. GitHub y GitLab usan
// sus APIs públicas sin credenciales ni scraping: no hay ningún secreto que leer ni
// pasar por flag.
func newDiscoverProviders(cfg config.Config, ids []string) ([]discovery.Provider, error) {
	settings := providerSettingsFrom(cfg)
	out := make([]discovery.Provider, 0, len(ids))
	for _, id := range ids {
		switch id {
		case "github":
			out = append(out, discovery.NewGitHub(discovery.GitHubOptions{
				UserAgent: "iptvscan/" + version(),
				MaxBytes:  cfg.Discovery.MaxWireBytes,
				Settings:  settings,
			}))
		case "gitlab":
			out = append(out, discovery.NewGitLab(discovery.GitLabOptions{
				UserAgent: "iptvscan/" + version(),
				MaxBytes:  cfg.Discovery.MaxWireBytes,
				Settings:  settings,
			}))
		default:
			return nil, fmt.Errorf("proveedor no declarado %q", id)
		}
	}
	return out, nil
}

// runDiscoverWith ejecuta `discover` con dependencias inyectables. Aplica la
// precedencia de cuatro niveles solo al grupo discovery: flag > entorno
// IPTVSCAN_DISCOVERY_* > archivo > default. Los demás subcomandos no pasan por aquí.
func runDiscoverWith(args []string, stdin io.Reader, stderr io.Writer, deps discoverDeps) int {
	if stderr == nil {
		stderr = os.Stderr
	}
	_ = stdin
	fs := flag.NewFlagSet("discover", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var providersFlag multiString
	var providerFlag multiString
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	out := fs.String("out", "", "archivo JSON del informe (default: <state_dir>/<run_id>/report.json)")
	reportPathFlag := fs.String("report", "", "alias de --out para el informe JSON")
	exportPath := fs.String("export", "", "archivo M3U de salida (default: export.output de la configuración)")
	dryRun := fs.Bool("dry-run", false, "solo describir las consultas previstas; no consulta, no descarga, no escribe")
	resume := fs.String("resume", "", "reanudar la corrida con este run_id en state_dir")
	includeWarn := fs.Bool("include-warnings", false, "exportar también FUNCIONAL CON ADVERTENCIAS")
	strict := fs.Bool("strict", false, "exportar solo FUNCIONAL (incompatible con --include-warnings)")
	sourceRightsPath := fs.String("source-rights", "", "archivo JSON con declaraciones de derechos por fuente (A-D9); sin declaración no se exporta contenido descubierto")
	fs.Var(&providersFlag, "providers", "proveedores a consultar, separados por comas o repetibles (anula el archivo)")
	fs.Var(&providerFlag, "provider", "proveedor a consultar (repetible; alias de --providers)")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	if *strict && *includeWarn {
		fmt.Fprintln(stderr, "error: --include-warnings y --strict son incompatibles")
		return ExitUsage
	}

	cfg := config.Default()
	if *cfgPath != "" {
		loaded, err := config.Load(*cfgPath)
		if err != nil {
			fmt.Fprintf(stderr, "error de configuración: %v\n", err)
			return ExitUsage
		}
		cfg = loaded
	}
	if err := config.ApplyDiscoveryEnv(&cfg, os.LookupEnv); err != nil {
		fmt.Fprintf(stderr, "error de configuración: %v\n", err)
		return ExitUsage
	}
	if len(providersFlag) > 0 {
		cfg.Discovery.Providers = splitFlagList(providersFlag)
	}
	if len(providerFlag) > 0 {
		cfg.Discovery.Providers = splitFlagList(providerFlag)
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "error de configuración: %v\n", err)
		return ExitUsage
	}

	var sourceRights map[string]contract.RightsRecord
	if *sourceRightsPath != "" {
		loaded, err := loadSourceRights(*sourceRightsPath)
		if err != nil {
			fmt.Fprintf(stderr, "error en --source-rights: %v\n", err)
			return ExitUsage
		}
		sourceRights = loaded
	}

	if deps.providers == nil {
		fmt.Fprintln(stderr, "error: no hay factory de proveedores")
		return ExitUsage
	}
	providers, err := deps.providers(cfg, cfg.Discovery.Providers)
	if err != nil {
		fmt.Fprintf(stderr, "error de configuración: %v\n", err)
		return ExitUsage
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var channels []contract.Channel
	var channelRights []contract.RightsRecord
	report, runErr := discovery.Run(ctx, discovery.RunOptions{
		Settings:     runSettingsFrom(cfg.Discovery, cfg.Transport),
		Providers:    providers,
		Seeds:        cfg.Discovery.Seeds,
		StateDir:     cfg.Discovery.StateDir,
		RunID:        *resume,
		Resume:       *resume != "",
		DryRun:       *dryRun,
		SourceRights: sourceRights,
		OnSource: func(src discovery.DiscoveredSource, chans []contract.Channel) {
			channels = append(channels, chans...)
			for range chans {
				channelRights = append(channelRights, src.Rights)
			}
		},
	})
	if ctx.Err() != nil {
		return ExitCancelled
	}

	if *dryRun {
		data, err := discovery.MarshalReport(report)
		if err != nil {
			fmt.Fprintf(stderr, "error: serializar informe: %v\n", err)
			return ExitNoArtifact
		}
		// Dry-run: el informe es la única salida, sin archivos ni red.
		_, _ = stderr.Write(data)
		if runErr != nil {
			return ExitNoArtifact
		}
		return ExitOK
	}

	reportPath := *out
	if reportPath == "" {
		reportPath = *reportPathFlag
	}
	if reportPath == "" {
		reportPath = filepath.Join(cfg.Discovery.StateDir, report.RunID, "report.json")
	}
	if err := publishReport(ctx, reportPath, report); err != nil {
		if cerr := ctx.Err(); cerr != nil && errors.Is(err, cerr) {
			return ExitCancelled
		}
		fmt.Fprintf(stderr, "error: publicar informe: %v\n", err)
		return ExitNoArtifact
	}
	fmt.Fprintf(stderr,
		"descubrimiento: %d proveedores, %d consultas, %d candidatos, %d repositorios, %d documentos, %d fuentes, %d canales (%d extraídos) → %s\n",
		report.Totals.Providers, report.Totals.Queries, report.Totals.Candidates,
		report.Totals.Repositories, report.Totals.Documents, report.Totals.Sources,
		report.Totals.Channels, report.Totals.ChannelsExtracted, reportPath)

	if runErr != nil {
		// El informe se publicó como diagnóstico de la corrida fallida; la salida 1
		// corresponde a que no hay M3U exportable. Se declara explícitamente para que
		// no quede ambiguo entre el informe presente y el código de salida.
		fmt.Fprintf(stderr, "error de descubrimiento: %v (informe publicado: %s)\n", runErr, reportPath)
		return ExitNoArtifact
	}

	// Sin canales no hay nada que validar ni exportar: el descubrimiento informa y
	// termina en 0 (cero candidatos es un resultado válido, no un fallo).
	if len(channels) == 0 && *exportPath == "" {
		return ExitOK
	}
	outFile := *exportPath
	if outFile == "" {
		outFile = cfg.Export.Output
	}
	code, vrep := app.Run(ctx, app.Options{
		Config:        cfg,
		Channels:      channels,
		ChannelRights: channelRights,
		IncludeWarn:   discoverIncludeWarnings(*includeWarn, cfg),
		Strict:        *strict,
		Output:        outFile,
		Version:       version(),
		Command:       []string{"discover"},
		Stderr:        stderr,
	})
	fmt.Fprintf(stderr, "validación: %d canales, %d exportables\n", vrep.Entries, vrep.Exportable)
	return app.ExitForRun(ctx, code, vrep)
}

// discoverIncludeWarnings aplica la precedencia CLI > archivo: el flag activa
// advertencias y la configuración también; --strict las anula en la política.
func discoverIncludeWarnings(flag bool, cfg config.Config) bool {
	return flag || cfg.Export.IncludeWarnings
}

// loadSourceRights lee declaraciones de derechos revisadas por el operador
// (A-D9). Cada entrada se valida completa: una declaración incompleta es un error
// de uso, no un permiso implícito.
func loadSourceRights(path string) (map[string]contract.RightsRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el archivo: %w", err)
	}
	var doc struct {
		Declarations map[string]contract.RightsRecord `json:"declarations"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("JSON inválido: %w", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("JSON con contenido extra después de las declaraciones")
	}
	for key, rec := range doc.Declarations {
		if strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("clave de fuente vacía")
		}
		if err := rec.Validate(); err != nil {
			return nil, fmt.Errorf("fuente %q: %w", key, err)
		}
	}
	return doc.Declarations, nil
}

func publishReport(ctx context.Context, path string, report discovery.RunReport) error {
	data, err := discovery.MarshalReport(report)
	if err != nil {
		return err
	}
	return atomicfile.PublishContext(ctx, path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}, func(b []byte) error {
		// La misma comprobación que writeReport: el informe debe releerse como
		// RunReport. Una comprobación más débil aquí publicaría un JSON inválido.
		var check discovery.RunReport
		if err := json.Unmarshal(b, &check); err != nil {
			return fmt.Errorf("informe ilegible: %w", err)
		}
		if check.Version < 1 {
			return fmt.Errorf("informe sin versión")
		}
		return nil
	})
}

func runSettingsFrom(d config.Discovery, t config.Transport) discovery.RunSettings {
	return discovery.RunSettings{
		DNSTimeout:              t.DNSTimeout.Std(),
		ConnectTimeout:          t.ConnectTimeout.Std(),
		TLSTimeout:              t.TLSTimeout.Std(),
		MaxCandidates:           d.MaxCandidates,
		MaxDepth:                d.MaxDepth,
		MaxDocuments:            d.MaxDocuments,
		MaxDocumentsPerProvider: d.MaxDocumentsPerProvider,
		MaxDocumentsPerDomain:   d.MaxDocumentsPerDomain,
		MaxHosts:                d.MaxHosts,
		MaxRepositories:         d.MaxRepositories,
		MaxRepositoryFiles:      d.MaxRepositoryFiles,
		MaxChannels:             d.MaxChannels,
		Concurrency:             d.Concurrency,
		PerHost:                 d.PerHost,
		RequestTimeout:          d.RequestTimeout.Std(),
		ProviderTimeout:         d.ProviderTimeout.Std(),
		RunTimeout:              d.RunTimeout.Std(),
		MaxDocumentBytes:        d.MaxDocumentBytes,
		MaxWireBytes:            d.MaxWireBytes,
		MaxParserNodes:          d.MaxParserNodes,
		MaxReferences:           d.MaxReferences,
		MaxRedirects:            d.MaxRedirects,
		RetryMaxAttempts:        d.RetryMaxAttempts,
		Backoff: discovery.RetryBackoff{
			Base:   d.RetryBackoff.Base.Std(),
			Factor: d.RetryBackoff.Factor,
			Jitter: d.RetryBackoff.Jitter,
			Cap:    d.RetryBackoff.Cap.Std(),
		},
		RobotsCacheTTL:      d.RobotsCacheTTL.Std(),
		AllowedSchemes:      d.AllowedSchemes,
		AllowedContentTypes: d.AllowedContentTypes,
	}
}

// splitFlagList acepta tanto `--providers a,b` como `--providers a --providers b`.
func splitFlagList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		for _, part := range splitOnComma(v) {
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func splitOnComma(v string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(v); i++ {
		if i == len(v) || v[i] == ',' {
			token := v[start:i]
			for len(token) > 0 && (token[0] == ' ' || token[0] == '\t') {
				token = token[1:]
			}
			for len(token) > 0 && (token[len(token)-1] == ' ' || token[len(token)-1] == '\t') {
				token = token[:len(token)-1]
			}
			out = append(out, token)
			start = i + 1
		}
	}
	return out
}
