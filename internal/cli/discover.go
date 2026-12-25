package cli

import (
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
	"time"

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
		AllowLoopback:    t.AllowLoopback,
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
		RobotsCacheTTL:   d.RobotsCacheTTL.Std(),
	}
}

// newDiscoverProviders construye los proveedores declarados. GitHub y GitLab usan
// sus APIs públicas sin credenciales ni scraping: no hay ningún secreto que leer ni
// pasar por flag.
func newDiscoverProviders(cfg config.Config, ids []string) ([]discovery.Provider, error) {
	settings := providerSettingsFrom(cfg)
	ua := userAgent()
	registry := discovery.NewProviderRegistry()
	register := func(id discovery.ProviderID, factory discovery.ProviderFactory) {
		// El registro se construye aquí; un error sería un defecto de cableado.
		_ = registry.Register(id, factory)
	}
	register("github", func(id discovery.ProviderID, opt discovery.ProviderOptions) (discovery.Provider, error) {
		return discovery.NewGitHub(discovery.GitHubOptions{
			UserAgent: ua, MaxBytes: cfg.Discovery.MaxWireBytes, Settings: settings,
		}), nil
	})
	register("gitlab", func(id discovery.ProviderID, opt discovery.ProviderOptions) (discovery.Provider, error) {
		return discovery.NewGitLab(discovery.GitLabOptions{
			UserAgent: ua, MaxBytes: cfg.Discovery.MaxWireBytes, Settings: settings,
		}), nil
	})
	register("webindex", func(id discovery.ProviderID, opt discovery.ProviderOptions) (discovery.Provider, error) {
		return discovery.NewWebIndex(discovery.WebIndexOptions{
			ID: id, Indexes: cfg.Discovery.WebIndexes, UserAgent: ua,
			MaxBytes: cfg.Discovery.MaxWireBytes, Settings: settings,
			AllowedContentTypes:    cfg.Discovery.AllowedContentTypes,
			RequirementKey:         "discovery.web_indexes",
			RequirementDescription: "lista de URLs http(s) de índices, directorios, catálogos, blogs, foros o documentos públicos autorizados",
			ReadyWithConfiguration: true,
		}), nil
	})
	register("websearch", func(id discovery.ProviderID, opt discovery.ProviderOptions) (discovery.Provider, error) {
		return discovery.NewWebIndex(discovery.WebIndexOptions{
			ID: id, SearchTemplate: cfg.Discovery.WebSearchURL, UserAgent: ua,
			MaxBytes: cfg.Discovery.MaxWireBytes, Settings: settings,
			AllowedContentTypes:    cfg.Discovery.AllowedContentTypes,
			RequirementKey:         "discovery.web_search_url",
			RequirementDescription: "URL http(s) de un endpoint de búsqueda autorizado con marcadores {q} y opcionalmente {page}",
			ReadyWithConfiguration: true,
		}), nil
	})
	register("hn", func(id discovery.ProviderID, opt discovery.ProviderOptions) (discovery.Provider, error) {
		return discovery.NewHackerNews(discovery.HackerNewsOptions{
			UserAgent: ua, MaxBytes: cfg.Discovery.MaxWireBytes, Settings: settings,
		}), nil
	})
	register("iptvindex", func(id discovery.ProviderID, opt discovery.ProviderOptions) (discovery.Provider, error) {
		return discovery.NewWebIndex(discovery.WebIndexOptions{
			ID: id, Indexes: []string{discovery.PublicIPTVIndexURL}, UserAgent: ua,
			MaxBytes: cfg.Discovery.MaxWireBytes, Settings: settings,
			AllowedContentTypes: append(cfg.Discovery.AllowedContentTypes, "audio/x-mpegurl"),
		}), nil
	})
	opt := discovery.ProviderOptions{
		Settings: settings, UserAgent: ua, MaxBytes: cfg.Discovery.MaxWireBytes,
		AllowedContentTypes: cfg.Discovery.AllowedContentTypes,
	}
	// Sin acotación explícita, el universo de adaptadores sale del registro: todo
	// adaptador registrado se construye y evalúa su disponibilidad; nunca hay una
	// lista fija paralela que decida qué existe.
	if len(ids) == 0 {
		return registry.BuildAll(opt), nil
	}
	parsed := make([]discovery.ProviderID, 0, len(ids))
	for _, id := range ids {
		parsed = append(parsed, discovery.ProviderID(id))
	}
	return registry.Build(parsed, opt)
}

// runDiscoverWith ejecuta `discover` con dependencias inyectables. Aplica la
// precedencia de cuatro niveles solo al grupo discovery: flag > entorno
// IPTVSCAN_DISCOVERY_* > archivo > default. Los demás subcomandos no pasan por aquí.
func runDiscoverWith(args []string, stdin io.Reader, stderr io.Writer, deps discoverDeps) int {
	if stderr == nil {
		stderr = os.Stderr
	}
	started := time.Now()
	_ = stdin
	fs := flag.NewFlagSet("discover", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var providersFlag multiString
	var providerFlag multiString
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	out := fs.String("out", "", "archivo JSON del informe (default: <state_dir>/<run_id>/report.json)")
	reportPathFlag := fs.String("report", "", "alias de --out para el informe JSON")
	exportPath := fs.String("export", "", "archivo M3U de salida (default: export.output de la configuración)")
	dryRun := fs.Bool("dry-run", false, "solo describir las consultas previstas e imprimir el informe por stderr; no consulta, no descarga, no escribe")
	// DEF-22: la duración se informa una sola vez al final. En --dry-run la salida
	// de stderr debe seguir siendo exclusivamente el JSON del informe.
	defer func() {
		if !*dryRun {
			fmt.Fprintf(stderr, "duración: %dms\n", time.Since(started).Milliseconds())
		}
	}()
	resume := fs.String("resume", "", "reanudar la corrida con este run_id en state_dir")
	includeWarn := fs.Bool("include-warnings", false, "exportar también FUNCIONAL CON ADVERTENCIAS")
	strict := fs.Bool("strict", false, "exportar solo FUNCIONAL (incompatible con --include-warnings)")
	fs.Var(&providersFlag, "providers", "proveedores a consultar, separados por comas o repetibles (anula el archivo)")
	fs.Var(&providerFlag, "provider", "proveedor a consultar (repetible; alias de --providers)")
	if err := parseFlags(fs, args); err != nil {
		return helpCode(err)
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
	report, runErr := discovery.Run(ctx, discovery.RunOptions{
		Settings:  runSettingsFrom(cfg.Discovery, cfg.Transport, cfg.Detect, cfg.Limits),
		UserAgent: userAgent(),
		Providers: providers,
		Seeds:     cfg.Discovery.Seeds,
		StateDir:  cfg.Discovery.StateDir,
		RunID:     *resume,
		Resume:    *resume != "",
		DryRun:    *dryRun,
		OnSource: func(_ discovery.DiscoveredSource, chans []contract.Channel) {
			channels = append(channels, chans...)
		},
	})
	// Sólo es cancelación si el motor no completó. Una señal después de publicar el
	// informe no convierte en cancelada una corrida ya confirmada.
	if ctx.Err() != nil && runErr != nil {
		return exitFor("cancelled")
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
	// Publicación única: si hay validación, se retrasa hasta adjuntar el resumen
	// (T1.3) para que el archivo y el valor devuelto nunca discorden.
	publish := func(rep discovery.RunReport) int {
		if err := publishReport(ctx, reportPath, rep); err != nil {
			if cerr := ctx.Err(); cerr != nil && errors.Is(err, cerr) {
				return ExitCancelled
			}
			fmt.Fprintf(stderr, "error: publicar informe: %v\n", err)
			return ExitNoArtifact
		}
		return ExitOK
	}
	willValidate := runErr == nil && (len(channels) > 0 || *exportPath != "")
	if !willValidate {
		if code := publish(report); code != ExitOK {
			return code
		}
	}
	for _, p := range report.Providers {
		if p.Availability.Operational() {
			continue
		}
		missing := make([]string, 0, len(p.Requirements))
		for _, r := range p.Requirements {
			if !r.Satisfied {
				missing = append(missing, r.Key+": "+r.Description)
			}
		}
		if p.InitError != "" {
			missing = append(missing, "init: "+p.InitError)
		}
		if len(missing) == 0 {
			missing = append(missing, "sin requisitos declarados")
		}
		fmt.Fprintf(stderr, "proveedor %s: %s (requisitos: %s)\n",
			p.ID, p.Availability, strings.Join(missing, "; "))
	}
	fmt.Fprintf(stderr,
		"descubrimiento: %d proveedores, %d consultas, %d candidatos, %d repositorios, %d documentos, %d fuentes, %d canales (%d extraídos) → %s\n",
		report.Totals.Providers, report.Totals.Queries, report.Totals.Candidates,
		report.Totals.Repositories, report.Totals.Documents, report.Totals.Sources,
		report.Totals.Channels, report.Totals.ChannelsExtracted, reportPath)
	// T4.3: el corte de referencias y el resto de motivos son visibles en CLI,
	// no solo en el JSON del informe.
	fmt.Fprintf(stderr,
		"motivos: rejected=%d truncated=%d budget_exhausted=%d depth_exceeded=%d reference_limit=%d channel_limit=%d\n",
		report.Reasons["rejected"], report.Reasons["truncated"], report.Reasons["budget_exhausted"],
		report.Reasons["depth_exceeded"], report.Reasons[discovery.ReasonReferenceLimit],
		report.Reasons[discovery.ReasonChannelLimit])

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
	observedAt := time.Now()
	code, vrep := app.Run(ctx, app.Options{
		Config:      cfg,
		Channels:    channels,
		IncludeWarn: discoverIncludeWarnings(*includeWarn, cfg),
		Strict:      *strict,
		Output:      outFile,
		Version:     Version(),
		Command:     []string{"discover"},
		Stderr:      stderr,
	})
	attachValidationSummary(&report, vrep.Verdicts, observedAt, time.Now())
	report.Metrics.ValidatedChannels = len(vrep.Verdicts)
	if vrep.Published {
		report.Metrics.ExportedChannels = vrep.Exportable
	}
	// T6.2: cierra el grafo de procedencia con endpoint/validation/export,
	// conectado a los canales del informe ya persistido.
	byFP := map[string]string{}
	for _, c := range report.Channels {
		if c.Fingerprint != "" {
			byFP[c.Fingerprint] = c.ChannelID
		}
	}
	exported := map[string]bool{}
	// --strict anula include_warnings en la política de exportación (D5); la
	// procedencia debe reflejar exactamente lo publicado, no la config cruda.
	includeWarnings := !*strict && discoverIncludeWarnings(*includeWarn, cfg)
	for _, v := range vrep.Verdicts {
		fp := contract.Fingerprint(v.Channel.URL)
		exported[fp] = vrep.Published && (v.State == contract.StateFunctional ||
			(includeWarnings && v.State == contract.StateFunctionalWithWarnings))
	}
	runDir := filepath.Join(cfg.Discovery.StateDir, report.RunID)
	if err := discovery.RecordTailOutcomes(runDir, report.RunID, discovery.TailOutcomes{
		Verdicts: vrep.Verdicts, ChannelID: byFP, Exported: exported,
	}, time.Now); err != nil {
		fmt.Fprintf(stderr, "advertencia: procedencia final: %v\n", err)
	}
	if pcode := publish(report); pcode != ExitOK {
		return pcode
	}
	if vrep.Duplicates > 0 {
		fmt.Fprintf(stderr, "duplicados exactos reutilizaron veredicto: %d (entradas %d, únicas %d)\n",
			vrep.Duplicates, vrep.Entries, vrep.UniqueEntries)
	}
	fmt.Fprintf(stderr, "validación: %d canales, %d exportables\n", vrep.Entries, vrep.Exportable)
	return app.ExitForRun(ctx, code, vrep)
}

// attachValidationSummary conecta los veredictos del validador con el informe
// antes de publicarlo (T1.3). No reclasifica: solo proyecta contract.Verdict.
func attachValidationSummary(rep *discovery.RunReport, verdicts []contract.Verdict, observedAt, writtenAt time.Time) {
	summary := discovery.BuildValidationSummary(verdicts, observedAt, writtenAt)
	rep.Summary = &discovery.RunSummary{Validation: &summary}
}

// discoverIncludeWarnings aplica la precedencia CLI > archivo: el flag activa
// advertencias y la configuración también; --strict las anula en la política.
func discoverIncludeWarnings(flag bool, cfg config.Config) bool {
	return flag || cfg.Export.IncludeWarnings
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

func runSettingsFrom(d config.Discovery, t config.Transport, det config.Detect, lim config.Limits) discovery.RunSettings {
	return discovery.RunSettings{
		MinConfidence:           det.MinConfidence,
		SniffBytes:              int(lim.SniffBytes),
		DNSTimeout:              t.DNSTimeout.Std(),
		ConnectTimeout:          t.ConnectTimeout.Std(),
		TLSTimeout:              t.TLSTimeout.Std(),
		MaxCandidates:           d.MaxCandidates,
		PageSize:                d.PageSize,
		MaxPages:                d.MaxPages,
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
		StallTimeout:            d.StallTimeout.Std(),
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
	parts := strings.Split(v, ",")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.Trim(p, " \t")
	}
	return out
}
