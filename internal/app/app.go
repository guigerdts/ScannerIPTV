// Package app orquesta una corrida: carga fuentes, valida cada canal, clasifica,
// registra y publica el M3U de forma atómica. No decide estados fuera de classify.
package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/atomicfile"
	"scanneriptv/internal/classify"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/detect"
	"scanneriptv/internal/discovery"
	"scanneriptv/internal/epg"
	"scanneriptv/internal/jobs"
	"scanneriptv/internal/journal"
	"scanneriptv/internal/m3u"
	"scanneriptv/internal/source"
	"scanneriptv/internal/transport"
)

// Options describe una corrida ya validada.
type Options struct {
	Config config.Config
	Inputs []source.Input
	// Channels son canales ya extraídos por el motor de descubrimiento. Entran al
	// mismo pipeline de validación, clasificación, journal y exportación que los
	// leídos de fuentes: el descubrimiento no emite veredictos propios.
	Channels      []contract.Channel
	IncludeWarn   bool
	Strict        bool
	StrictSources bool
	Output        string
	Version       string
	Command       []string
	Clock         contract.Clock
	Stderr        io.Writer

	// afterPublish es un punto de inyección de pruebas: se ejecuta una vez
	// confirmado el rename, antes de cerrar el journal y devolver el resultado.
	afterPublish func()
}

// Report resume la corrida.
type Report struct {
	Exportable int
	// Entries son las apariciones leídas (incluidas duplicadas); UniqueEntries
	// las claves exactas distintas (URL + cabeceras + tvg-id), Duplicates las
	// apariciones repetidas y Validated las efectivamente validadas.
	Entries       int
	UniqueEntries int
	Duplicates    int
	Validated     int
	States        map[contract.State]int
	// Verdicts son los veredictos únicos ya calculados por el validador (T1.3).
	// Permiten construir el resumen de validación del informe sin reimplementar
	// classify. Los duplicados reutilizan el veredicto y solo se registran en el
	// journal con meta.duplicate_url.
	Verdicts []contract.Verdict
	Partial  bool
	Warnings int
	// Published indica que el rename atómico del M3U quedó confirmado (G-2). Una
	// cancelación posterior no cambia este resultado.
	Published bool
	// Cancelled indica que la cancelación impidió publicar (antes del rename).
	Cancelled bool
}

// Run ejecuta la corrida completa y devuelve el código de salida del contrato.
func Run(ctx context.Context, opt Options) (int, Report) {
	if opt.Clock == nil {
		opt.Clock = journal.RealClock{}
	}
	if opt.Stderr == nil {
		opt.Stderr = os.Stderr
	}
	rep := Report{States: map[contract.State]int{}}

	fetcher := transport.New(transport.Settings{
		AllowLoopback: opt.Config.Transport.AllowLoopback,
		DNS:           opt.Config.Transport.DNSTimeout.Std(),
		Connect:       opt.Config.Transport.ConnectTimeout.Std(),
		TLS:           opt.Config.Transport.TLSTimeout.Std(),
		Read:          opt.Config.Transport.ReadTimeout.Std(),
		MaxRedirects:  opt.Config.Transport.MaxRedirects,
		KeepAlive:     opt.Config.Transport.KeepAlive,
		UserAgent:     discovery.UserAgent(opt.Version),
	})
	router := routerFetcher{remote: fetcher}

	var all []contract.Channel

	var failed, truncated []contract.SourceID
	srcResults := make([]source.Result, 0, len(opt.Inputs))
	for _, in := range opt.Inputs {
		if strings.HasPrefix(in.Ref, "epg:") {
			continue
		}
		// Una fuente remota que gotea bytes re-arma el timeout de lectura; el plazo
		// total evita que una corrida quede colgada cargando el catálogo/lista.
		sctx := ctx
		cancel := func() {}
		if tt := opt.Config.Retry.TotalTimeout.Std(); tt > 0 {
			sctx, cancel = context.WithTimeout(ctx, tt)
		}
		srcResults = append(srcResults, source.Load(sctx, source.Settings{
			Fetcher: router, Detector: detect.NewWithSniff(opt.Config.Detect.MinConfidence, int(opt.Config.Limits.SniffBytes)),
			MaxBytes: opt.Config.Limits.ManifestBytes, MaxEntries: opt.Config.Limits.MaxEntries,
		}, in))
		cancel()
	}
	for _, r := range srcResults {
		if r.State == source.StateAuthError || r.State == source.StateFormatErr || r.State == source.StateNetworkErr {
			failed = append(failed, r.ID)
		}
		if r.State == source.StateTruncated {
			truncated = append(truncated, r.ID)
		}
		for _, ch := range r.Channels {
			all = append(all, ch)
		}
		if r.Err != nil && r.Err.Class == contract.ClassUnsupported {
			// Un formato no soportado se nombra con precisión, nunca como canal muerto.
			fmt.Fprintf(opt.Stderr, "aviso: fuente %s no soportada (%s)\n", r.ID.Label, r.Err.Code)
		}
	}
	// Los canales descubiertos se validan exactamente como los leídos de una fuente.
	// La exportación la decide D5/L5; la responsabilidad legal del uso es del usuario.
	for _, ch := range opt.Channels {
		all = append(all, ch)
	}

	jr, err := journal.New(opt.Config.Journal.Dir, journal.RunInfo{
		Version: opt.Version, Command: opt.Command, Config: opt.Config,
		Seed: opt.Config.Retry.Seed, Started: opt.Clock.Now(),
	}, opt.Config.Journal.State, opt.Clock)
	if err != nil {
		fmt.Fprintf(opt.Stderr, "error: no se pudo crear el journal: %v\n", err)
		return 1, rep
	}
	if ctx.Err() != nil && len(all) == 0 {
		rep.Cancelled = true
		jr.Partial(failed, truncated)
		_ = jr.Close(opt.Config.Journal.KeepRuns)
		fmt.Fprintln(opt.Stderr, "cancelado")
		return 3, rep
	}
	if len(all) == 0 {
		jr.Partial(failed, truncated)
		_ = jr.Close(opt.Config.Journal.KeepRuns)
		fmt.Fprintln(opt.Stderr, "error: no se leyó ningún canal de las fuentes")
		return 1, rep
	}

	// Guía opcional: solo aporta la advertencia meta.no_epg_match.
	var guide *epg.Guide
	guideGiven := false
	if path := findEPG(opt.Inputs); path != "" {
		// Solo una guía leída y parseada cuenta como «guía dada». Si falla, se
		// informa el error y no se propaga un `meta.no_epg_match` engañoso a todos
		// los canales: un fallo conocido no se arrastra en silencio.
		if f, err := os.Open(path); err == nil {
			parsed, perr := epg.Parse(f, opt.Config.Limits.MaxEntries)
			_ = f.Close()
			if perr != nil {
				fmt.Fprintf(opt.Stderr, "advertencia: guía EPG ilegible: %v\n", perr)
			} else {
				guide = parsed
				guideGiven = true
			}
		} else {
			fmt.Fprintf(opt.Stderr, "advertencia: no se pudo abrir la guía EPG: %v\n", err)
		}
	}

	// F-04: deduplicación exacta antes de validar. Un duplicado (misma URL
	// efectiva, cabeceras y tvg-id) no dispara red ni probes: reutiliza el
	// veredicto del primer canal con esa clave y conserva su aparición en el
	// journal con meta.duplicate_url.
	uniqueChannels := make([]contract.Channel, 0, len(all))
	slotByKey := make(map[string]int, len(all))
	slotOf := make([]int, len(all))
	for i, ch := range all {
		key := ch.URL + "\x00" + headersKey(ch.HTTP) + "\x00" + tvgID(ch)
		slot, ok := slotByKey[key]
		if !ok {
			slot = len(uniqueChannels)
			slotByKey[key] = slot
			uniqueChannels = append(uniqueChannels, ch)
		}
		slotOf[i] = slot
	}

	validator := newValidator(opt.Config, router)
	policy := classify.New(classify.Options{IncludeWarnings: opt.IncludeWarn, Strict: opt.Strict})
	exec := jobs.New(jobs.Options{
		Workers: opt.Config.Jobs.Workers, PerHost: opt.Config.Jobs.PerHost,
		StallTimeout: opt.Config.Jobs.StallTimeout.Std(),
	})

	uniqueVerdicts := make([]contract.Verdict, len(uniqueChannels))
	err = jobs.Run(ctx, exec, len(uniqueChannels),
		func(i int) string { return hostOf(uniqueChannels[i].URL) },
		func(wctx context.Context, i int, progress func()) (contract.Verdict, error) {
			v := validator.validate(wctx, uniqueChannels[i], progress)
			return v, nil
		},
		func(i int, v contract.Verdict, jerr error) {
			if jerr != nil {
				// El watchdog u otro fallo del ejecutor es un veredicto de red
				// reintentable, no una cancelación del canal. Se conserva el
				// veredicto parcial (evidencia, intentos y estado de la operación)
				// y solo se añade la causa real del timeout cuando falta.
				if v.Channel.URL == "" {
					v.Channel = uniqueChannels[i]
				}
				if v.Err == nil {
					v.Err = apperr.AsError(jerr)
				}
			}
			uniqueVerdicts[i] = v
		})
	if err != nil {
		rep.Cancelled = true
		fmt.Fprintln(opt.Stderr, "cancelado")
		_ = jr.Close(opt.Config.Journal.KeepRuns)
		return 3, rep
	}

	// Advertencias de metadatos y nombres duplicados sobre los canales únicos.
	seenNames := map[string]bool{}
	for i := range uniqueVerdicts {
		v := &uniqueVerdicts[i]
		if v.Channel.URL == "" {
			v.Channel = uniqueChannels[i]
		}
		addMetadataWarnings(v, guide, guideGiven)
		if seenNames[v.Channel.Name] {
			v.Warnings = append(v.Warnings, contract.Warning{Code: contract.MetaDuplicateName, Class: contract.WarningMetadata})
		}
		seenNames[v.Channel.Name] = true
		// El estado no cambia por advertencias de metadatos; se reclasifica igual.
		v.State, v.Level = policy.Classify(v.Evidence, v.Warnings, v.Err)
	}

	// Un veredicto y un export por clave única; cada aparición repetida queda
	// registrada en el journal con meta.duplicate_url, sin sumar estado ni
	// revalidar. Los contadores y la exportación reflejan canales únicos.
	emittedSlot := make([]bool, len(uniqueChannels))
	exportable := make([]contract.Channel, 0, len(uniqueChannels))
	for i := range all {
		slot := slotOf[i]
		v := uniqueVerdicts[slot]
		if !emittedSlot[slot] {
			emittedSlot[slot] = true
			rep.States[v.State]++
			rep.Warnings += len(v.Warnings)
			// D5 decide la exportación por capacidad técnica: solo FUNCIONAL (o
			// FUNCIONAL CON ADVERTENCIAS con --include-warnings). La responsabilidad
			// legal del uso de la lista corresponde al usuario.
			if policy.Export(v.State) {
				exportable = append(exportable, v.Channel)
			}
			if err := jr.Verdict(v); err != nil {
				fmt.Fprintf(opt.Stderr, "error: journal: %v\n", err)
			}
			continue
		}
		dup := v
		dup.Channel = all[i]
		dup.Warnings = nil
		addMetadataWarnings(&dup, guide, guideGiven)
		dup.Warnings = append(dup.Warnings, contract.Warning{Code: contract.MetaDuplicateURL, Class: contract.WarningMetadata})
		dup.State, dup.Level = policy.Classify(dup.Evidence, dup.Warnings, dup.Err)
		// El marcador de duplicado cuenta una vez; los metadatos repetidos ya
		// están representados por el veredicto único y no se vuelven a sumar.
		rep.Warnings++
		if err := jr.Verdict(dup); err != nil {
			fmt.Fprintf(opt.Stderr, "error: journal: %v\n", err)
		}
	}

	rep.Entries = len(all)
	rep.UniqueEntries = len(uniqueChannels)
	rep.Duplicates = len(all) - len(uniqueChannels)
	rep.Validated = len(uniqueVerdicts)
	rep.Exportable = len(exportable)
	rep.Verdicts = uniqueVerdicts
	partial := len(failed)+len(truncated) > 0
	rep.Partial = partial
	jr.Partial(failed, truncated)

	exit := 0
	if len(exportable) == 0 {
		exit = 1
	} else if opt.StrictSources && partial {
		exit = 1
	} else {
		out := opt.Output
		if out == "" {
			out = opt.Config.Export.Output
		}
		if err := publish(ctx, out, exportable); err != nil {
			// Cancelación antes del rename: no hay artefacto y la salida es 3.
			// Una vez confirmado el rename, PublishContext devuelve nil aunque el
			// contexto se haya cancelado después: ese es el punto de commit.
			if cerr := ctx.Err(); cerr != nil && errors.Is(err, cerr) {
				rep.Cancelled = true
				fmt.Fprintln(opt.Stderr, "cancelado")
				exit = 3
			} else {
				fmt.Fprintf(opt.Stderr, "error: no se publicó el artefacto: %v\n", err)
				exit = 1
			}
		} else {
			rep.Published = true
			// T6.2: `export` solo después del rename atómico confirmado, con
			// secuencia única del journal y URL redactada.
			for _, ch := range exportable {
				if err := jr.Export(ch.Fingerprint(), ch.URL, true); err != nil {
					fmt.Fprintf(opt.Stderr, "advertencia: journal export: %v\n", err)
				}
			}
			if opt.afterPublish != nil {
				opt.afterPublish()
			}
		}
	}
	if err := jr.Close(opt.Config.Journal.KeepRuns); err != nil {
		fmt.Fprintf(opt.Stderr, "advertencia: journal: %v\n", err)
	}
	writeSummary(opt.Stderr, rep, partial, failed, truncated, exit)
	return exit, rep
}

// publish escribe el M3U mediante temporal + relectura + rename atómico.
func publish(ctx context.Context, path string, chs []contract.Channel) error {
	var w m3u.Writer
	return atomicfile.PublishContext(ctx, path, func(out io.Writer) error {
		return w.Write(ctx, out, chs)
	}, func(b []byte) error {
		n, err := m3u.Verify(bytes.NewReader(b), true)
		if err != nil {
			return err
		}
		if n != len(chs) {
			return fmt.Errorf("verificación independiente: %d entradas, se esperaban %d", n, len(chs))
		}
		return nil
	})
}

func writeSummary(w io.Writer, rep Report, partial bool, failed, truncated []contract.SourceID, exit int) {
	fmt.Fprintf(w, "canales leídos: %d, exportables: %d\n", rep.Entries, rep.Exportable)
	for _, s := range []contract.State{
		contract.StateFunctional, contract.StateFunctionalWithWarnings, contract.StateUnstable,
		contract.StateUnavailable, contract.StateAuthError, contract.StateFormatError,
		contract.StateNetworkError, contract.StateIncompatible, contract.StateIndeterminate,
	} {
		if n := rep.States[s]; n > 0 {
			fmt.Fprintf(w, "  %-26s %d\n", s.String(), n)
		}
	}
	if rep.Exportable == 0 && rep.States[contract.StateFunctionalWithWarnings] > 0 {
		fmt.Fprintf(w, "sugerencia: %d canales son funcionales con advertencias; use --include-warnings para exportarlos\n",
			rep.States[contract.StateFunctionalWithWarnings])
	}
	if partial {
		fmt.Fprintf(w, "PARTIAL: %d fuentes fallidas, %d truncadas\n", len(failed), len(truncated))
		for _, s := range append(append([]contract.SourceID{}, failed...), truncated...) {
			fmt.Fprintf(w, "  fuente %s (%s)\n", s.Label, shortDigest(s.Digest))
		}
	}
	if exit != 0 {
		fmt.Fprintf(w, "código de salida: %d\n", exit)
	}
}

// ExitForRun resuelve el código del CLI sin sobrescribir una publicación ya
// confirmada (G-2): solo una cancelación que impidió publicar devuelve 3.
func ExitForRun(ctx context.Context, code int, rep Report) int {
	const exitCancelled = 3
	if rep.Published {
		return code
	}
	if rep.Cancelled {
		return exitCancelled
	}
	if ctx != nil && ctx.Err() != nil && code == 0 {
		return exitCancelled
	}
	return code
}

// findEPG busca un argumento --epg entre las entradas; el CLI lo convierte en Input.
func findEPG(inputs []source.Input) string {
	for _, in := range inputs {
		if strings.HasPrefix(in.Ref, "epg:") {
			return strings.TrimPrefix(in.Ref, "epg:")
		}
	}
	return ""
}

func hostOf(raw string) string {
	if !strings.Contains(raw, "://") {
		return "local"
	}
	rest := raw[strings.Index(raw, "://")+3:]
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		rest = rest[i+1:]
	}
	return rest
}

func headersKey(h contract.HTTPHeaders) string {
	var b strings.Builder
	b.WriteString(h.UserAgent)
	b.WriteByte('\x00')
	b.WriteString(h.Referer)
	for _, kv := range h.Extra {
		b.WriteByte('\x00')
		b.WriteString(kv[0])
		b.WriteByte('=')
		b.WriteString(kv[1])
	}
	return b.String()
}

func tvgID(ch contract.Channel) string {
	v, _ := ch.Attr("tvg-id")
	return v
}

// addMetadataWarnings agrega solo advertencias de clase metadata.
func addMetadataWarnings(v *contract.Verdict, guide *epg.Guide, guideGiven bool) {
	add := func(code contract.WarningCode) {
		v.Warnings = append(v.Warnings, contract.Warning{Code: code, Class: contract.WarningMetadata})
	}
	if v, ok := v.Channel.Attr("tvg-logo"); !ok || strings.TrimSpace(v) == "" {
		add(contract.MetaNoLogo)
	}
	// Sin guía solicitada no se inventa una advertencia de EPG.
	if guideGiven {
		id, hasID := v.Channel.Attr("tvg-id")
		if !hasID || id == "" || guide == nil || !guide.HasChannel(id) {
			add(contract.MetaNoEPGMatch)
		}
	}
	if g, ok := v.Channel.Attr("group-title"); !ok || strings.TrimSpace(g) == "" {
		add(contract.MetaNoGroup)
	}
	name, hasName := v.Channel.Attr("tvg-name")
	if !hasName || name == "" {
		add(contract.MetaNoTvgName)
	} else if name != v.Channel.Name {
		add(contract.MetaNameMismatch)
	}
	if !knownExtension(v.Channel.URL) {
		add(contract.MetaUnusualExt)
	}
}

func knownExtension(raw string) bool {
	u := raw
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	ext := strings.ToLower(filepath.Ext(u))
	switch ext {
	case ".m3u8", ".ts", ".mp4", ".m4s", ".mkv", ".mpg", ".mpeg", ".mp3", ".aac", ".flv", ".webm", ".m4v":
		return true
	}
	return false
}

// shortDigest acorta la huella para el resumen sin pánico si llega vacía o corta.
func shortDigest(d string) string {
	if len(d) <= 12 {
		return d
	}
	return d[:12]
}
