package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"scanneriptv/internal/adapters/dash"
	"scanneriptv/internal/adapters/hls"
	"scanneriptv/internal/apperr"
	"scanneriptv/internal/classify"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/detect"
	"scanneriptv/internal/m3u"
	"scanneriptv/internal/media"
	"scanneriptv/internal/transport"
	"scanneriptv/internal/urlutil"
)

// routerFetcher envía URLs al transporte HTTP y rutas locales al lector de archivos.
type routerFetcher struct {
	remote contract.Fetcher
}

func (r routerFetcher) Get(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	if urlutil.IsLocalPath(req.URL) {
		return localGet(req)
	}
	return r.remote.Get(ctx, req)
}

// localGet sirve un archivo local como respuesta de lectura, con tope de bytes.
func localGet(req contract.FetchRequest) (*contract.FetchResponse, error) {
	// El tope se valida antes de abrir: así el descriptor no se filtra en el error.
	if req.MaxBytes <= 0 {
		return nil, apperr.New(contract.ClassInternal, "fetch", "limit.missing", false,
			"lectura local sin tope de bytes")
	}
	f, err := os.Open(req.URL)
	if err != nil {
		return nil, apperr.Wrap(contract.ClassFormat, "fetch", "file.unreadable", false, err)
	}
	max := req.MaxBytes
	return &contract.FetchResponse{
		Status:   200,
		Header:   http.Header{},
		Body:     &limitedCloser{r: io.LimitReader(f, max), c: f},
		FinalURL: req.URL,
	}, nil
}

type limitedCloser struct {
	r io.Reader
	c io.Closer
}

func (l *limitedCloser) Read(p []byte) (int, error) { return l.r.Read(p) }
func (l *limitedCloser) Close() error               { return l.c.Close() }

// prefetchedFetcher entrega bytes ya descargados al lector L5.
type prefetchedFetcher struct{ data []byte }

func (p prefetchedFetcher) Get(context.Context, contract.FetchRequest) (*contract.FetchResponse, error) {
	return &contract.FetchResponse{
		Status: 200, Header: http.Header{},
		Body:     io.NopCloser(bytes.NewReader(p.data)),
		FinalURL: "prefetch://local",
	}, nil
}

// sniffBytes es el default documentado de limits.sniff_bytes; la ruta de
// producción usa siempre el valor validado de la configuración.
const sniffBytes int64 = config.DefaultSniffBytes

type validator struct {
	cfg    config.Config
	router contract.Fetcher
	// prober implementa contract.Prober. Es una interfaz para poder verificar en
	// pruebas que L4 nunca recibe una URL.
	prober contract.Prober
	det    *detect.Detector
	retry  transport.RetryPolicy
	policy classify.Policy
}

func newValidator(cfg config.Config, router contract.Fetcher) *validator {
	return &validator{
		cfg:    cfg,
		router: router,
		prober: media.NewProber(media.Settings{
			Binary: cfg.FFprobe.Path, MaxProcs: cfg.Jobs.MediaProcs,
			Timeout: cfg.Retry.TotalTimeout.Std(), OutputBytes: cfg.Limits.ProbeOutputBytes,
			DecodeSamplePackets: cfg.Validation.DecodeSamplePackets,
		}),
		det:    detect.NewWithSniff(cfg.Detect.MinConfidence, int(cfg.Limits.SniffBytes)),
		retry:  transport.NewRetryPolicy(cfg.Retry.MaxAttempts, cfg.Retry.Base.Std(), cfg.Retry.Cap.Std(), cfg.Retry.TotalTimeout.Std(), cfg.Retry.Seed),
		policy: classify.New(classify.Options{}),
	}
}

// validate produce el veredicto completo de un canal.
// revPlan indica cómo repetir L5 en la ventana de estabilidad sin ffprobe (D3).
// kind == KindUnknown significa que el canal no es revalidable.
type revPlan struct {
	kind  contract.Kind
	final string // URL final del manifiesto (solo HLS/DASH)
	// firstByte es el TTFB del intento exitoso de getSniff que alimentó la
	// detección; la relectura posterior del manifiesto no lo actualiza.
	firstByte time.Duration
	// decodeLow es el resultado provisional de la métrica L4. No se incorpora a
	// Verdict.Warnings hasta que la validación final confirme L5 (doc 02 §4.1).
	decodeLow *contract.Warning
}

func (v *validator) validate(ctx context.Context, ch contract.Channel, progress func()) contract.Verdict {
	ver := contract.Verdict{Channel: ch, Level: contract.LevelNone}
	var ev []contract.Evidence
	startEvidenceClock(&ev)
	defer stopEvidenceClock(&ev)
	var warns []contract.Warning

	ce, attempts, plan := v.inspect(ctx, &ver.Channel, &ev, &warns, progress)
	ver.Err = ce
	ver.Attempts = attempts
	ver.State, ver.Level = v.policy.Classify(ev, warns, ce)

	// Revalidación (doc 02 §5): solo una vez, solo sobre un veredicto funcional.
	// Un stream continuo se vuelve a medir como flujo; un manifiesto se vuelve a
	// pedir por segmentos. En ambos casos sin volver a invocar ffprobe.
	if plan.kind != contract.KindUnknown &&
		(ver.State == contract.StateFunctional || ver.State == contract.StateFunctionalWithWarnings) {
		switch plan.kind {
		case contract.KindHLSMaster, contract.KindHLSMedia, contract.KindDASHManifest:
			v.revalidateManifest(ctx, &ver.Channel, plan, &ev, &warns)
		default:
			v.revalidate(ctx, &ver.Channel, &ev, &warns, ver.State)
		}
		ver.State, ver.Level = v.policy.Classify(ev, warns, ce)
	}
	// play.slow_start solo se incorpora si el canal alcanza L5: un timeout,
	// un error de red o un indeterminate no se convierten en advertencia.
	if (ver.State == contract.StateFunctional || ver.State == contract.StateFunctionalWithWarnings) &&
		plan.firstByte > 0 {
		threshold := v.cfg.Validation.SlowStartThreshold.Std()
		if threshold <= 0 {
			threshold = config.DefaultSlowStartThreshold.Std()
		}
		if plan.firstByte > threshold {
			appendWarningOnce(&warns, contract.Warning{
				Code:   contract.PlaySlowStart,
				Class:  contract.WarningPlayback,
				Level:  contract.LevelHTTP,
				Detail: fmt.Sprintf("ttfb=%s umbral=%s", plan.firstByte.Round(time.Millisecond), threshold),
			})
			ver.State, ver.Level = v.policy.Classify(ev, warns, ce)
		}
	}
	// La advertencia de ratio bajo se calcula en L4, pero solo se emite cuando el
	// veredicto final confirma L5. Así no aparece en Verdict.Warnings (ni en el
	// journal) un canal indeterminate que no alcanzó a demostrar avance.
	if (ver.State == contract.StateFunctional || ver.State == contract.StateFunctionalWithWarnings) &&
		plan.decodeLow != nil {
		appendWarningOnce(&warns, *plan.decodeLow)
		ver.State, ver.Level = v.policy.Classify(ev, warns, ce)
	}
	ver.Evidence = ev
	ver.Warnings = warns
	return ver
}

// inspect recorre la escalera L0–L5 y devuelve solo errores que deciden estado.
func (v *validator) inspect(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning, progress func()) (*contract.Error, int, revPlan) {
	add := func(l contract.Level, ok bool, code, detail string) {
		appendTimedEvidence(ev, contract.Evidence{Level: l, OK: ok, Code: code, Detail: detail})
	}
	// Resultado provisional de L4: se propaga por las cuatro rutas y solo se
	// convierte en advertencia en validate si el canal alcanza L5.
	var decodeLow *contract.Warning

	if m3u.HasUnsupported(*ch) {
		add(contract.LevelNone, false, classify.CodeDRMDeclared, "directiva de licencia/descifrado")
		return nil, 0, revPlan{}
	}

	// Lectura acotada: detecta el contenido sin consumir un stream infinito.
	// El timeout de lectura acota también un servidor que gotea bytes.
	sniffCtx := ctx
	cancelSniff := func() {}
	if rt := v.cfg.Transport.ReadTimeout.Std(); rt > 0 {
		sniffCtx, cancelSniff = context.WithTimeout(ctx, rt)
	}
	sniffLimit := v.cfg.Limits.SniffBytes
	if sniffLimit <= 0 {
		sniffLimit = sniffBytes
	}
	data, hdr, final, attempts, firstByte, err := v.getSniff(sniffCtx, ch.URL, ch, sniffLimit)
	cancelSniff()
	if err != nil {
		// D5: el código estable se conserva y el detalle real del error viaja en
		// Evidence.Detail; el journal lo redacta, nunca lo generaliza ni lo pierde.
		detail := err.Code
		if err.Detail != "" {
			detail = err.Code + ": " + err.Detail
		}
		add(contract.LevelTransport, false, "net.fail", detail)
		return err, attempts, revPlan{}
	}
	progress()
	add(contract.LevelTransport, true, "net.ok", "")
	add(contract.LevelHTTP, true, "http.ok", "")

	// El detector aplica `limits.sniff_bytes` (Detector.SniffBytes): truncar aquí a
	// 4096 volvía inútil el límite configurado y podía confundir un master HLS con
	// una lista plana.
	det := v.det.Detect(data, hdr, ch.URL)
	progress()
	switch det.Kind {
	case contract.KindUnknown:
		add(contract.LevelStructure, false, "detect.unknown", strings.Join(det.Evidence, ","))
		return apperr.New(contract.ClassFormat, "inspect", "format.unreadable", false,
			"contenido no interpretable como formato admitido"), attempts, revPlan{}
	case contract.KindPlaylistM3U:
		add(contract.LevelStructure, false, "structure.nested_playlist", "")
		return apperr.New(contract.ClassFormat, "inspect", "structure.nested_playlist", false,
			"un canal no puede ser otra lista"), attempts, revPlan{}
	case contract.KindXMLTV:
		add(contract.LevelStructure, false, "structure.xmltv", "")
		return apperr.New(contract.ClassFormat, "inspect", "structure.xmltv", false,
			"XMLTV es guía, no canal"), attempts, revPlan{}
	case contract.KindHLSMaster, contract.KindHLSMedia, contract.KindDASHManifest:
		// Un manifiesto truncado por el sniff se relee completo con su propio límite.
		if int64(len(data)) >= sniffLimit {
			full, fhdr, ffinal, again, ferr := v.get(ctx, ch.URL, ch, v.cfg.Limits.ManifestBytes)
			attempts += again
			if ferr != nil {
				add(contract.LevelStructure, false, "structure.manifest_read", ferr.Code)
				return ferr, attempts, revPlan{}
			}
			data, hdr, final = full, fhdr, ffinal
		}
		switch det.Kind {
		case contract.KindHLSMaster:
			return v.inspectMaster(ctx, ch, ev, warns, &decodeLow, add, final, data, progress), attempts,
				revPlan{kind: contract.KindHLSMaster, final: final, firstByte: firstByte, decodeLow: decodeLow}
		case contract.KindHLSMedia:
			return v.inspectMedia(ctx, ch, ev, warns, &decodeLow, add, final, data, progress), attempts,
				revPlan{kind: contract.KindHLSMedia, final: final, firstByte: firstByte, decodeLow: decodeLow}
		default:
			return v.inspectDASHWithDecode(ctx, ch, ev, warns, &decodeLow, add, final, data, progress), attempts,
				revPlan{kind: contract.KindDASHManifest, final: final, firstByte: firstByte, decodeLow: decodeLow}
		}
	case contract.KindMPEGTS, contract.KindDirectStream:
		return v.inspectDirectWithDecode(ctx, ch, ev, warns, &decodeLow, add, final, data, progress), attempts,
			revPlan{kind: det.Kind, final: final, firstByte: firstByte, decodeLow: decodeLow}
	}
	add(contract.LevelStructure, false, "detect.unknown", "")
	return apperr.New(contract.ClassFormat, "inspect", "format.unreadable", false, "tipo no admitido"), attempts, revPlan{}
}

func (v *validator) inspectMaster(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	decodeLow **contract.Warning, add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
	master, err := hls.ParseMaster(final, bytes.NewReader(data))
	if err != nil {
		add(contract.LevelStructure, false, "structure.hls_master", "")
		return asFormat("structure.hls_master", err)
	}
	add(contract.LevelStructure, true, "structure.hls_master", fmt.Sprintf("%d variantes", len(master.Variants)))
	if master.DRM {
		add(contract.LevelNone, false, classify.CodeDRMDeclared, "HLS declara cifrado de licencia")
		return nil
	}

	variant, ok := master.SelectVariant()
	if !ok {
		add(contract.LevelStructure, false, "structure.no_variant", "")
		return nil
	}
	md, _, mfinal, _, gerr := v.get(ctx, variant.URI, ch, v.cfg.Limits.ManifestBytes)
	progress()
	if gerr != nil {
		add(contract.LevelResources, false, "resources.variant", gerr.Code)
		return nil
	}
	media, perr := hls.ParseMedia(mfinal, bytes.NewReader(md))
	if perr != nil {
		add(contract.LevelResources, false, "resources.media_playlist", "")
		return nil
	}
	// El master puede no declarar cifrado y sí hacerlo su media playlist
	// (#EXT-X-KEY con AES-128). Doc 02 §3 regla 1: DRM declarado es incompatible.
	if media.DRM {
		add(contract.LevelNone, false, classify.CodeDRMDeclared, "media playlist declara cifrado de licencia")
		return nil
	}
	add(contract.LevelResources, true, "resources.variant", "")
	noteLiveEdgeShort(warns, media, v.cfg.Validation.AdvanceMinUnits)

	// L4 sobre bytes locales de la variante elegida: ffprobe nunca recibe la URL.
	tracks, firstLen, _ := v.l4Media(ctx, ch, media, nil, ev, warns, decodeLow)
	if tracks > 0 && len(media.Segments) > 0 {
		noteBitrateDeviation(warns, variant.Bandwidth, firstLen, media.Segments[0].Duration)
	}
	if tracks > 0 && master.DeclaredTracks >= 2 && tracks < master.DeclaredTracks {
		*warns = append(*warns, contract.Warning{Code: contract.PlayTrackMissing, Class: contract.WarningPlayback, Level: contract.LevelProbe,
			Detail: fmt.Sprintf("declara %d pistas, decodifica %d", master.DeclaredTracks, tracks)})
	}
	if tracks == 0 {
		return nil
	}
	if v.l5Segments(ctx, ch, media.Init, media.Segments, media.TargetDuration, ev, warns) {
		v.noteDegradedVariants(ctx, ch, master, variant, warns)
	}
	return nil
}

func (v *validator) inspectMedia(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	decodeLow **contract.Warning, add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
	media, err := hls.ParseMedia(final, bytes.NewReader(data))
	if err != nil {
		add(contract.LevelStructure, false, "structure.hls_media", "")
		return asFormat("structure.hls_media", err)
	}
	add(contract.LevelStructure, true, "structure.hls_media", fmt.Sprintf("%d segmentos", len(media.Segments)))
	if media.DRM {
		add(contract.LevelNone, false, classify.CodeDRMDeclared, "media playlist declara cifrado de licencia")
		return nil
	}
	noteLiveEdgeShort(warns, media, v.cfg.Validation.AdvanceMinUnits)

	if len(media.Segments) < 2 {
		add(contract.LevelResources, false, "resources.insufficient", "")
		return nil
	}
	// L3: los dos primeros segmentos responden con tamaño coherente. Se conserva el
	// primero para L4: ffprobe interpreta bytes locales, nunca la URL del canal.
	ok := 0
	var first []byte
	for i := 0; i < 2 && i < len(media.Segments); i++ {
		b, _, _, attempts, err := v.get(ctx, media.Segments[i].URI, ch, v.cfg.Limits.SegmentBytes)
		if err == nil && len(b) > 0 {
			noteSegmentRetry(warns, attempts)
			if i == 0 {
				first = b
			}
			ok++
		}
	}
	progress()
	if ok < 2 {
		add(contract.LevelResources, false, "resources.segments", "")
		return nil
	}
	add(contract.LevelResources, true, "resources.segments", "")

	tracks, _, _ := v.l4Media(ctx, ch, media, first, ev, warns, decodeLow)
	if tracks == 0 {
		return nil
	}
	v.l5Segments(ctx, ch, media.Init, media.Segments, media.TargetDuration, ev, warns)
	return nil
}

func (v *validator) inspectDASH(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
	var decodeLow *contract.Warning
	return v.inspectDASHWithDecode(ctx, ch, ev, warns, &decodeLow, add, final, data, progress)
}

func (v *validator) inspectDASHWithDecode(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	decodeLow **contract.Warning, add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
	mpd, err := dash.Parse(final, bytes.NewReader(data))
	if err != nil {
		add(contract.LevelStructure, false, "structure.mpd", "")
		return asFormat("structure.mpd", err)
	}
	rep, ok := mpd.SelectRepresentation()
	if !ok {
		add(contract.LevelStructure, false, "structure.no_representation", "")
		return nil
	}
	add(contract.LevelStructure, true, "structure.mpd", rep.ID)
	if rep.DRM {
		add(contract.LevelNone, false, classify.CodeDRMDeclared, "MPD declara ContentProtection")
		return nil
	}

	mediaSegs := rep.MediaSegments()
	if len(mediaSegs) == 0 {
		add(contract.LevelResources, false, "resources.no_segments", "")
		return nil
	}

	// L3: init (si existe) y primer segmento de media responden. Se conserva el
	// init: un segmento fMP4 suelto no decodifica sin su moov (ALTO-3).
	var initBytes []byte
	if rep.Initialization != "" {
		b, _, _, attempts, ierr := v.get(ctx, rep.Initialization, ch, v.cfg.Limits.SegmentBytes)
		if ierr != nil || len(b) == 0 {
			add(contract.LevelResources, false, "resources.initialization", ceCode(apperr.AsError(ierr)))
			return nil
		}
		noteSegmentRetry(warns, attempts)
		initBytes = b
	}
	// OJO: no reutilizar `err`, que aquí tiene tipo `error` tras dash.Parse. Un
	// *contract.Error nulo asignado a una interfaz `error` NO es nil, y el canal
	// quedaría indeterminate aunque el segmento se descargue bien (defecto real
	// detectado por la validación E2E de Fase 3).
	first, _, _, segAttempts, segErr := v.get(ctx, mediaSegs[0], ch, v.cfg.Limits.SegmentBytes)
	progress()
	if segErr != nil || len(first) == 0 {
		add(contract.LevelResources, false, "resources.segment", ceCode(segErr))
		return nil
	}
	noteSegmentRetry(warns, segAttempts)
	add(contract.LevelResources, true, "resources.segment", "")

	// L4 sobre init+media concatenados: ffprobe necesita el moov para decodificar.
	// Un fallo de decodificación en un manifiesto válido no convierte el canal en
	// format_error: sin evidencia de pistas el estado es indeterminate (regla 7).
	probe := append(append([]byte{}, initBytes...), first...)
	tracks, _ := v.l4Bytes(ctx, probe, ev, warns, decodeLow)
	if tracks == 0 {
		return nil
	}
	if len(rep.SegmentDurations) > 0 {
		noteBitrateDeviation(warns, rep.Bandwidth, len(first), rep.SegmentDurations[0])
	}

	// L5 sobre dos segmentos de media consecutivos. El init se antepone para que
	// el lector mapee tracks a timescales; no aporta timestamps por sí mismo.
	if len(mediaSegs) < 2 {
		add(contract.LevelAdvance, false, classify.CodeAdvanceInsuffic, "")
		return nil
	}
	buf := append([]byte{}, initBytes...)
	for i := 0; i < 2; i++ {
		b, _, _, attempts, gerr := v.get(ctx, mediaSegs[i], ch, v.cfg.Limits.SegmentBytes)
		if gerr != nil {
			add(contract.LevelAdvance, false, "advance.fetch_failed", ceCode(apperr.AsError(gerr)))
			return nil
		}
		noteSegmentRetry(warns, attempts)
		buf = append(buf, b...)
	}
	window := v.window(0)
	v.l5Bytes(ctx, buf, window, ev, warns)
	return nil
}

func (v *validator) inspectDirect(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
	var decodeLow *contract.Warning
	return v.inspectDirectWithDecode(ctx, ch, ev, warns, &decodeLow, add, final, data, progress)
}

func (v *validator) inspectDirectWithDecode(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	decodeLow **contract.Warning, add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
	add(contract.LevelStructure, true, "structure.container", "")
	// Una sola decisión L3 coherente por canal: la muestra corta se registra como
	// short_read y nunca junto a un resources.read verdadero. En local, una muestra
	// corta no se entrega a L4 (no hay más bytes que leer); en remoto el prefijo ya
	// leído se conserva como evidencia de sondeo, sin volver a emitir L3.
	minSample := v.cfg.Limits.DirectMinSampleBytes
	if minSample <= 0 {
		minSample = config.DefaultDirectMinSampleBytes
	}
	short := int64(len(data)) < minSample
	if short {
		add(contract.LevelResources, false, "resources.short_read", "")
	} else {
		add(contract.LevelResources, true, "resources.read", "")
	}
	progress()
	if short && urlutil.IsLocalPath(ch.URL) {
		return nil
	}

	// L4 sobre un prefijo local acotado obtenido por nuestro transporte, o sobre el
	// archivo local completo. ffprobe no abre red: no puede llegar a un destino
	// interno ni seguir redirecciones.
	tracks, perr, truncated := v.l4Direct(ctx, ch, final, data, ev, warns, decodeLow)
	if perr != nil && !truncated {
		// Un contenedor completo que no decodifica pistas no es "sin evidencia": es
		// format_error (doc 02 §3 nota de frontera).
		return perr
	}
	if tracks == 0 {
		// Con un prefijo truncado la ausencia de pistas no demuestra formato
		// inválido: queda como evidencia insuficiente (indeterminate).
		return nil
	}
	window := v.window(0)
	reader := media.NewAdvanceReader(media.Settings{
		Fetcher: v.router, Timeout: v.cfg.Retry.TotalTimeout.Std(),
		MaxUnits: v.cfg.Validation.AdvanceMinUnits, MaxMediaSpan: window,
	})
	adv, msWarn, err := reader.Measure(ctx, contract.Channel{URL: final, HTTP: headersFor(ch, final)},
		contract.Budget{MaxDuration: window, MaxBytes: v.cfg.Limits.ChannelBytes})
	*warns = append(*warns, msWarn...)
	if err != nil {
		ce := apperr.AsError(err)
		if ce != nil && (ce.Class == contract.ClassCancelled || ce.Code == "advance.timeout") {
			add(contract.LevelAdvance, false, classify.CodeAdvanceInsuffic, "")
			return nil
		}
		add(contract.LevelAdvance, false, "advance.fetch_failed", ceCode(ce))
		if ce != nil && (ce.Class == contract.ClassDNS || ce.Class == contract.ClassConnect || ce.Class == contract.ClassTimeout || ce.Class == contract.ClassTLS) {
			return ce
		}
		return nil
	}
	v.recordAdvance(adv, window, ev, warns)
	return nil
}

// l4 ejecuta ffprobe una sola vez y devuelve cuántas pistas decodifican.
//
// El segundo valor distingue causas que deciden estado distinto: ffprobe ausente
// es presupuesto (indeterminate, doc 03 `ffprobe.path`), mientras que un
// contenedor que ffprobe no puede interpretar es format_error (doc 02 §3).
func (v *validator) l4File(ctx context.Context, path string, ev *[]contract.Evidence, warns *[]contract.Warning, decodeLow **contract.Warning) (int, *contract.Error) {
	res, err := v.prober.Probe(ctx, contract.ProbeRequest{File: path},
		contract.Budget{MaxDuration: v.cfg.Retry.TotalTimeout.Std()})
	if err != nil {
		ce := apperr.AsError(err)
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.unavailable", Detail: "ffprobe ausente"})
			return 0, nil
		}
		code := "probe.failed"
		if ce != nil && ce.Code != "" {
			code = ce.Code
		}
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: code, Detail: ceCode(ce)})
		if ce != nil && ce.Class == contract.ClassFormat {
			return 0, ce
		}
		return 0, nil
	}
	// Un exceso de stdout es un límite de recursos, no un formato inválido:
	// resultado tipado, sin probe.ok y sin format_error.
	if res.OutputTruncated {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.output_truncated",
			Detail: "salida de ffprobe excedió limits.probe_output_bytes"})
		return 0, nil
	}
	outcome := trackDecodeNone
	var worst contract.ProbeTrackDecode
	var worstRatio float64
	var unobserved []contract.ProbeTrackDecode
	if res.DecodeMetricAvailable {
		outcome, worst, worstRatio, unobserved = evaluateTrackDecode(res.TrackDecode,
			v.cfg.Validation.DecodeMinPackets, v.cfg.Validation.DecodeErrorRatio)
		switch outcome {
		case trackDecodeHigh:
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.decode_errors_high",
				Detail: fmt.Sprintf("pista %d (%s) ratio=%.4f (%d/%d)", worst.StreamIndex, worst.Type, worstRatio, worst.Errors, worst.Units)})
			return 0, nil
		case trackDecodeInsufficient:
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.decode_sample_insufficient",
				Detail: fmt.Sprintf("pista %d (%s) muestra=%d errores=%d", worst.StreamIndex, worst.Type, worst.Units, worst.Errors)})
			return 0, nil
		}
	} else {
		// Estructura de paquetes/frames no reconocida: no se infiere E=0 ni se
		// rechaza L4 por ratio; el criterio de pistas no cambia.
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.decode_metric_unavailable",
			Detail: "salida JSON sin packets_and_frames ni packets/frames"})
	}
	if len(res.Tracks) < v.cfg.Validation.MinTracks {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.too_few_tracks", Detail: fmt.Sprintf("%d pistas", len(res.Tracks))})
		return 0, nil
	}
	appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: true, Code: "probe.ok", Detail: fmt.Sprintf("%d pistas", len(res.Tracks))})
	if res.DecodeMetricAvailable {
		if outcome == trackDecodeLow && decodeLow != nil {
			// Métrica calculada aquí; la emisión se decide en validate cuando ya
			// se conoce si el canal alcanzó L5. No se toca warns todavía.
			pending := contract.Warning{
				Code:   contract.PlayDecodeErrorsLow,
				Class:  contract.WarningPlayback,
				Level:  contract.LevelProbe,
				Detail: fmt.Sprintf("pista %d (%s) ratio=%.4f (%d/%d)", worst.StreamIndex, worst.Type, worstRatio, worst.Errors, worst.Units),
			}
			*decodeLow = &pending
		}
		if warns != nil {
			for _, t := range unobserved {
				*warns = append(*warns, contract.Warning{
					Code:   contract.PlayTrackUnobserved,
					Class:  contract.WarningPlayback,
					Level:  contract.LevelProbe,
					Detail: fmt.Sprintf("pista %d (%s) sin frames observados en la muestra", t.StreamIndex, t.Type),
				})
			}
		}
	}
	return len(res.Tracks), nil
}

// trackDecodeOutcome ordena la precedencia por pista: ratio alto > muestra
// insuficiente con déficits > ratio bajo > sin advertencia.
type trackDecodeOutcome int

const (
	trackDecodeNone trackDecodeOutcome = iota
	trackDecodeLow
	trackDecodeInsufficient
	trackDecodeHigh
)

func trackDecodeRank(o trackDecodeOutcome) int { return int(o) }

// evaluateTrackDecode aplica la métrica por pista de la invocación única de L4.
// Una pista con F_t = 0 no entra en el ratio: queda en unobserved y nunca se
// declara limpia. No existe un ratio global que sume pistas.
func evaluateTrackDecode(tracks []contract.ProbeTrackDecode, minPackets int, ratio float64) (trackDecodeOutcome, contract.ProbeTrackDecode, float64, []contract.ProbeTrackDecode) {
	if minPackets <= 0 {
		minPackets = config.DefaultDecodeMinPackets
	}
	outcome := trackDecodeNone
	var worst contract.ProbeTrackDecode
	var worstRatio float64
	var unobserved []contract.ProbeTrackDecode
	consider := func(o trackDecodeOutcome, t contract.ProbeTrackDecode, r float64) {
		if trackDecodeRank(o) > trackDecodeRank(outcome) || (o == outcome && r > worstRatio) {
			outcome, worst, worstRatio = o, t, r
		}
	}
	for _, t := range tracks {
		if t.Frames == 0 {
			unobserved = append(unobserved, t)
			continue
		}
		if t.Units < minPackets {
			if t.Errors > 0 {
				consider(trackDecodeInsufficient, t, float64(t.Errors)/float64(t.Units))
			}
			continue
		}
		r := float64(t.Errors) / float64(t.Units)
		switch {
		case t.Errors > 0 && r > ratio:
			consider(trackDecodeHigh, t, r)
		case t.Errors > 0:
			consider(trackDecodeLow, t, r)
		}
	}
	return outcome, worst, worstRatio, unobserved
}

// l4Bytes ejecuta L4 sobre bytes ya obtenidos (fMP4 init+media) mediante un
// archivo temporal. ffprobe acepta una ruta local; el archivo se elimina siempre.
func (v *validator) l4Bytes(ctx context.Context, data []byte, ev *[]contract.Evidence, warns *[]contract.Warning, decodeLow **contract.Warning) (int, *contract.Error) {
	f, err := os.CreateTemp("", "iptvscan-l4-*.bin")
	if err != nil {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.temp", Detail: "no se pudo crear temporal"})
		return 0, nil
	}
	name := f.Name()
	defer os.Remove(name)
	if _, werr := f.Write(data); werr != nil {
		_ = f.Close()
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.temp", Detail: "no se pudo escribir temporal"})
		return 0, nil
	}
	_ = f.Close()
	return v.l4File(ctx, name, ev, warns, decodeLow)
}

// l4Media ejecuta L4 sobre el primer segmento de una media playlist HLS y su
// inicialización (#EXT-X-MAP) si se declara. `first` son los bytes ya descargados
// del primer segmento, si el llamador los tiene.
//
// ffprobe no puede recibir la playlist ni la URL de la variante: si las recibiera,
// pediría los segmentos por su cuenta y podría alcanzar destinos internos.
func (v *validator) l4Media(ctx context.Context, ch *contract.Channel, md hls.Media, first []byte, ev *[]contract.Evidence, warns *[]contract.Warning, decodeLow **contract.Warning) (int, int, *contract.Error) {
	if len(md.Segments) == 0 {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: "sin segmento para L4"})
		return 0, 0, nil
	}
	var buf []byte
	if md.Init != "" {
		b, _, _, attempts, err := v.get(ctx, md.Init, ch, v.cfg.Limits.SegmentBytes)
		if err != nil || len(b) == 0 {
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: "inicialización inaccesible"})
			return 0, 0, nil
		}
		noteSegmentRetry(warns, attempts)
		buf = append(buf, b...)
	}
	if len(first) == 0 {
		b, _, _, attempts, err := v.get(ctx, md.Segments[0].URI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil || len(b) == 0 {
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: "segmento inaccesible"})
			return 0, 0, nil
		}
		noteSegmentRetry(warns, attempts)
		first = b
	}
	firstLen := len(first)
	buf = append(buf, first...)
	tracks, perr := v.l4Bytes(ctx, buf, ev, warns, decodeLow)
	return tracks, firstLen, perr
}

// probePrefixBytes es el default documentado de limits.probe_prefix_bytes: el
// máximo de bytes locales que se entregan a L4 para un stream directo remoto. Cubre
// PAT/PMT de MPEG-TS, el moov de fMP4 y MP4 con faststart; no intenta descargar el
// medio completo. Un contenedor mayor sin pistas en el prefijo queda como evidencia
// insuficiente, nunca como format_error.
const probePrefixBytes = config.DefaultProbePrefixBytes

// l4Direct obtiene la entrada de L4 para un stream directo. Devuelve también si el
// prefijo quedó truncado, para no confundir "no hay pistas en lo leído" con "formato
// inválido".
func (v *validator) l4Direct(ctx context.Context, ch *contract.Channel, final string, head []byte, ev *[]contract.Evidence, warns *[]contract.Warning, decodeLow **contract.Warning) (int, *contract.Error, bool) {
	// Archivo local: ffprobe lo lee directamente; no hay red de por medio.
	if urlutil.IsLocalPath(final) {
		tracks, perr := v.l4File(ctx, final, ev, warns, decodeLow)
		return tracks, perr, false
	}
	prefixLimit := v.cfg.Limits.ProbePrefixBytes
	if prefixLimit <= 0 {
		prefixLimit = probePrefixBytes
	}
	prefix, _, err := v.getPrefix(ctx, final, ch, prefixLimit)
	if err != nil {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: ceCode(err)})
		return 0, nil, false
	}
	if len(prefix) < len(head) {
		prefix = head
	}
	if len(prefix) == 0 {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: "sin bytes para L4"})
		return 0, nil, false
	}
	tracks, perr := v.l4Bytes(ctx, prefix, ev, warns, decodeLow)
	return tracks, perr, int64(len(prefix)) >= prefixLimit
}

// getPrefix lee hasta max bytes y tolera el truncamiento: un stream en vivo es
// infinito, así que cortar la muestra de L4 no es un límite excedido ni un fallo,
// es el tamaño de la ventana que ffprobe interpreta. Usar ReadLimited aquí
// convertiría todo canal en vivo en `indeterminate`.
func (v *validator) getPrefix(ctx context.Context, raw string, ch *contract.Channel, max int64) ([]byte, string, *contract.Error) {
	var data []byte
	var final string
	h := headersFor(ch, raw)
	_, attempts, err := v.retry.Do(ctx, func(c context.Context) (*contract.FetchResponse, error) {
		resp, ferr := v.router.Get(c, contract.FetchRequest{URL: raw, Headers: h, MaxBytes: max + 1})
		if ferr != nil {
			return nil, ferr
		}
		defer resp.Body.Close()
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, max+1))
		if rerr != nil {
			return nil, apperr.FromNet("prefix", rerr)
		}
		data, final = body, resp.FinalURL
		return resp, nil
	})
	_ = attempts
	if err != nil {
		ce := apperr.AsError(err)
		if ce == nil {
			ce = apperr.New(contract.ClassInternal, "prefix", "internal", false, "fallo al leer la muestra de L4")
		}
		return nil, "", ce
	}
	if int64(len(data)) > max {
		data = data[:max]
	}
	return data, final, nil
}

// continuousRuns parte los segmentos en tramos contiguos separados por
// discontinuidades declaradas. La marca de segs[0] se refiere a contenido previo
// fuera de la playlist: no abre un salto dentro de ella.
func continuousRuns(segs []hls.Segment) [][]hls.Segment {
	if len(segs) == 0 {
		return nil
	}
	runs := make([][]hls.Segment, 0, 1)
	start := 0
	for i := 1; i < len(segs); i++ {
		if segs[i].Discontinuity {
			runs = append(runs, segs[start:i])
			start = i
		}
	}
	return append(runs, segs[start:])
}

// continuousRunForL5At elige el primer tramo contiguo con al menos dos segmentos
// y devuelve el índice donde empieza. Un solo segmento no demuestra avance
// (doc 02 §1.1). El índice identifica qué salto declarado, si alguno, precede al
// tramo medido; es necesario para no atribuir la advertencia de discontinuidad a
// un avance medido antes del salto (N2).
func continuousRunForL5At(segs []hls.Segment) ([]hls.Segment, int) {
	start := 0
	for i := 1; i < len(segs); i++ {
		if segs[i].Discontinuity {
			if i-start >= 2 {
				return segs[start:i], start
			}
			start = i
		}
	}
	if len(segs)-start >= 2 {
		return segs[start:], start
	}
	return nil, 0
}

// continuousRunForL5 conserva la firma usada por las pruebas de selección.
func continuousRunForL5(segs []hls.Segment) []hls.Segment {
	run, _ := continuousRunForL5At(segs)
	return run
}

// measuredAfterDiscontinuity informa si el tramo medido empieza detrás de un
// salto declarado. La marca en el índice 0 se refiere a contenido previo fuera
// de la playlist y no cuenta como salto interno.
func measuredAfterDiscontinuity(segs []hls.Segment, start int) bool {
	return start > 0 && start < len(segs) && segs[start].Discontinuity
}

// hasDeclaredDiscontinuity informa si el manifiesto declara una discontinuidad
// interna: la marca de segs[0] se refiere a contenido previo fuera de la playlist
// y no cuenta como discontinuidad del manifiesto (misma convención que continuousRuns).
func hasDeclaredDiscontinuity(segs []hls.Segment) bool {
	for i := 1; i < len(segs); i++ {
		if segs[i].Discontinuity {
			return true
		}
	}
	return false
}

// appendWarningOnce agrega una advertencia si su código aún no está presente.
func appendWarningOnce(warns *[]contract.Warning, w contract.Warning) {
	if warns == nil {
		return
	}
	for _, existing := range *warns {
		if existing.Code == w.Code {
			return
		}
	}
	*warns = append(*warns, w)
}

// Umbrales canónicos de doc 02 §4.1. No son parámetros de red: son las
// definiciones de la tabla de advertencias (3 × target, 50 % / 200 %).
const (
	liveEdgeTargetFactor = 3
	bitrateMinRatio      = 0.5
	bitrateMaxRatio      = 2.0
)

// noteSegmentRetry marca recuperación por reintento de un segmento (L3). Solo se
// llama cuando la descarga terminó con éxito: un error final no es recuperación.
func noteSegmentRetry(warns *[]contract.Warning, attempts int) {
	if attempts <= 1 {
		return
	}
	appendWarningOnce(warns, contract.Warning{
		Code:   contract.PlaySegmentRetryRecover,
		Class:  contract.WarningPlayback,
		Level:  contract.LevelResources,
		Detail: fmt.Sprintf("recuperado tras %d intentos", attempts),
	})
}

// noteLiveEdgeShort avisa una playlist en vivo con menos de 3 × target de
// contenido declarado, siempre que conserve al menos advance_min_units segmentos.
func noteLiveEdgeShort(warns *[]contract.Warning, md hls.Media, minUnits int) {
	if !md.Live || md.TargetDuration <= 0 || len(md.Segments) < minUnits {
		return
	}
	var total time.Duration
	for _, s := range md.Segments {
		if s.Duration <= 0 {
			return // duración desconocida: no se inventa contenido disponible
		}
		total += s.Duration
	}
	if total > 0 && total < liveEdgeTargetFactor*md.TargetDuration {
		appendWarningOnce(warns, contract.Warning{
			Code:   contract.PlayLiveEdgeShort,
			Class:  contract.WarningPlayback,
			Level:  contract.LevelStructure,
			Detail: fmt.Sprintf("contenido=%s target=%s", total, md.TargetDuration),
		})
	}
}

// noteBitrateDeviation compara el bitrate medido del primer segmento (bytes reales
// descargados / duración declarada) con el BANDWIDTH/@bandwidth declarado.
func noteBitrateDeviation(warns *[]contract.Warning, declared, measuredBytes int, duration time.Duration) {
	if declared <= 0 || measuredBytes <= 0 || duration <= 0 {
		return
	}
	measured := float64(measuredBytes) * 8 / duration.Seconds()
	ratio := measured / float64(declared)
	if ratio >= bitrateMinRatio && ratio <= bitrateMaxRatio {
		return
	}
	appendWarningOnce(warns, contract.Warning{
		Code:   contract.PlayBitrateDeviation,
		Class:  contract.WarningPlayback,
		Level:  contract.LevelProbe,
		Detail: fmt.Sprintf("declarado=%d medido=%.0f", declared, measured),
	})
}

// noteDegradedVariants verifica las demás variantes del master tras alcanzar L5
// con la elegida. Una variante que falla en L2/L3 produce la advertencia; los
// fallos de otras variantes no alteran la evidencia ni el veredicto.
func (v *validator) noteDegradedVariants(ctx context.Context, ch *contract.Channel, master hls.Master, selected hls.Variant, warns *[]contract.Warning) {
	if len(master.Variants) < 2 {
		return
	}
	for _, candidate := range master.Variants {
		if candidate == selected {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		md, _, final, _, gerr := v.get(ctx, candidate.URI, ch, v.cfg.Limits.ManifestBytes)
		if gerr != nil {
			if gerr.Class == contract.ClassCancelled || ctx.Err() != nil {
				return
			}
			appendWarningOnce(warns, contract.Warning{
				Code:   contract.PlayVariantDegraded,
				Class:  contract.WarningPlayback,
				Level:  contract.LevelAdvance,
				Detail: "otra variante no accesible: " + gerr.Code,
			})
			return
		}
		if _, perr := hls.ParseMedia(final, bytes.NewReader(md)); perr != nil {
			appendWarningOnce(warns, contract.Warning{
				Code:   contract.PlayVariantDegraded,
				Class:  contract.WarningPlayback,
				Level:  contract.LevelAdvance,
				Detail: "otra variante no interpretable como media playlist",
			})
			return
		}
	}
}

// l5Segments mide avance sobre dos segmentos distintos y contiguos del manifiesto.
// Devuelve true solo si la evidencia alcanza L5.
//
// Una discontinuidad declarada separa tramos contiguos: el salto no entra al
// buffer ni cuenta como gap (doc 02 §1.1). Se elige el primer tramo con al menos
// dos segmentos; un solo segmento —aun posterior a un salto— no demuestra avance.
// Si el manifiesto declara discontinuidad y L5 se concede, se emite
// `play.timestamp_discontinuity` como advertencia de reproducción.
func (v *validator) l5Segments(ctx context.Context, ch *contract.Channel, initURI string, segs []hls.Segment, target time.Duration, ev *[]contract.Evidence, warns *[]contract.Warning) bool {
	run, runStart := continuousRunForL5At(segs)
	if run == nil {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceInsuffic})
		return false
	}
	window := v.window(target)
	// El init (#EXT-X-MAP) trae el moov: sin él un .m4s suelto no mapea timescales y
	// L5 no puede leer su tfdt. Se antepone igual que en L4, sin invocar ffprobe (D3).
	prefix, ok := v.fetchInit(ctx, ch, initURI, ev, warns)
	if !ok {
		return false
	}
	buf := append([]byte{}, prefix...)
	for i := 0; i < 2; i++ {
		b, _, _, attempts, err := v.get(ctx, run[i].URI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil {
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: "advance.fetch_failed", Detail: ceCode(err)})
			return false
		}
		noteSegmentRetry(warns, attempts)
		buf = append(buf, b...)
	}
	if len(buf) == 0 {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceInsuffic})
		return false
	}
	ok = v.l5Bytes(ctx, buf, window, ev, warns)
	if ok && measuredAfterDiscontinuity(segs, runStart) {
		appendWarningOnce(warns, contract.Warning{Code: contract.PlayTimestampDiscont, Class: contract.WarningPlayback, Level: contract.LevelAdvance})
	}
	return ok
}

// fetchInit descarga el segmento de inicialización si la playlist lo declara. Un
// fallo de recurso deja evidencia y evita medir avance sin el moov.
func (v *validator) fetchInit(ctx context.Context, ch *contract.Channel, initURI string, ev *[]contract.Evidence, warns *[]contract.Warning) ([]byte, bool) {
	if initURI == "" {
		return nil, true
	}
	b, _, _, attempts, err := v.get(ctx, initURI, ch, v.cfg.Limits.SegmentBytes)
	if err != nil {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: "advance.fetch_failed", Detail: ceCode(err)})
		return nil, false
	}
	noteSegmentRetry(warns, attempts)
	return append([]byte{}, b...), true
}

// l5Bytes mide sobre bytes ya obtenidos, sin volver a invocar ffprobe. Devuelve
// true sólo cuando la evidencia alcanza L5.
func (v *validator) l5Bytes(ctx context.Context, data []byte, window time.Duration, ev *[]contract.Evidence, warns *[]contract.Warning) bool {
	adv, msWarn, err := v.measureBytes(ctx, data, window)
	*warns = append(*warns, msWarn...)
	if err != nil {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: "advance.measure_failed"})
		return false
	}
	adv.Continuous = false
	return v.recordAdvance(adv, window, ev, warns)
}

// measureBytes ejecuta el lector de avance sobre un buffer local (nunca ffprobe).
func (v *validator) measureBytes(ctx context.Context, data []byte, window time.Duration) (contract.Advance, []contract.Warning, error) {
	slack := v.cfg.Validation.MeasureSlack.Std()
	if slack <= 0 {
		slack = config.DefaultMeasureSlack.Std()
	}
	timeout := window + slack
	reader := media.NewAdvanceReader(media.Settings{
		Fetcher: prefetchedFetcher{data: data}, Timeout: timeout,
		MaxUnits: v.cfg.Validation.AdvanceMinUnits, MaxMediaSpan: window,
	})
	return reader.Measure(ctx, contract.Channel{URL: "prefetch://local"},
		contract.Budget{MaxDuration: timeout, MaxBytes: int64(len(data))})
}

func (v *validator) recordAdvance(adv contract.Advance, window time.Duration, ev *[]contract.Evidence, warns *[]contract.Warning) bool {
	ok := adv.Satisfies(v.cfg.Validation.AdvanceMinUnits, v.cfg.Validation.AdvanceMinMedia.Std(), window)
	if ok {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: true, Code: classify.CodeAdvanceOK,
			Detail: fmt.Sprintf("span=%s unidades=%d", (adv.MediaEnd - adv.MediaStart).Truncate(time.Millisecond), adv.Units)})
		return true
	}
	code := classify.CodeAdvanceInsuffic
	if adv.Units == 0 {
		code = "advance.no_timestamps"
	}
	if adv.Gaps > 0 {
		// Una discontinuidad no explicada impide L5 (doc 02 §1.1): no es una
		// advertencia de reproducción, es falta de evidencia concluyente.
		code = "advance.discontinuity"
	}
	appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: code,
		Detail: fmt.Sprintf("span=%s unidades=%d gaps=%d", (adv.MediaEnd - adv.MediaStart).Truncate(time.Millisecond), adv.Units, adv.Gaps)})
	return false
}

// revalidate vuelve a medir L5 para la ventana de estabilidad, sin ffprobe.
//
// La segunda ventana es la única evidencia L5 que decide el estado final: si no
// alcanza L5, el veredicto previo no se conserva (doc 02 §5). Se elimina la
// evidencia de avance de la primera ventana antes de medir para que un `advance.ok`
// obsoleto no mantenga `functional`.
func (v *validator) revalidate(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning, state contract.State) contract.State {
	window := v.cfg.Validation.StabilityWindow.Std()
	*ev = stripLevel(*ev, contract.LevelAdvance)
	reader := media.NewAdvanceReader(media.Settings{
		Fetcher: v.router, Timeout: v.cfg.Retry.TotalTimeout.Std(),
		MaxUnits: v.cfg.Validation.AdvanceMinUnits, MaxMediaSpan: window,
	})
	adv, msWarn, err := reader.Measure(ctx, *ch, contract.Budget{MaxDuration: window, MaxBytes: v.cfg.Limits.ChannelBytes})
	*warns = append(*warns, msWarn...)
	if err != nil {
		ce := apperr.AsError(err)
		switch {
		case ce != nil && ce.Class == contract.ClassCancelled:
			// Cancelación externa: no es veredicto del canal ni del recurso.
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
			return contract.StateIndeterminate
		case ce != nil && ce.Class == contract.ClassTimeout:
			// Presupuesto agotado sin evidencia mínima: indeterminate (doc 02 §5).
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
			return contract.StateIndeterminate
		case ce != nil && (ce.Class == contract.ClassDNS || ce.Class == contract.ClassConnect || ce.Class == contract.ClassTLS || ce.Class == contract.ClassHTTPStatus):
			// Fallo del recurso tras una primera ventana buena: unstable.
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeStabilityFailed})
			return contract.StateUnstable
		default:
			appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceInsuffic})
			return contract.StateIndeterminate
		}
	}
	if adv.Satisfies(v.cfg.Validation.AdvanceMinUnits, v.cfg.Validation.AdvanceMinMedia.Std(), window) {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: true, Code: "stability.ok"})
		return state
	}
	if adv.Units == 0 {
		// Sin evidencia mínima por presupuesto: indeterminate, no se conserva el
		// veredicto anterior (doc 02 §5).
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
		return contract.StateIndeterminate
	}
	// Vio media pero no alcanzó L5 (gaps o ventana corta): fallo del recurso.
	appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeStabilityFailed})
	return contract.StateUnstable
}

// revalidateManifest repite L5 sobre una copia nueva del manifiesto y sus segmentos,
// sin invocar ffprobe (D3). Cubre la ventana de estabilidad de HLS/DASH, que no se
// puede re-medir como un contenedor continuo (doc 02 §5, SPEC §10.6).
func (v *validator) revalidateManifest(ctx context.Context, ch *contract.Channel, plan revPlan, ev *[]contract.Evidence, warns *[]contract.Warning) {
	window := v.cfg.Validation.StabilityWindow.Std()
	*ev = stripLevel(*ev, contract.LevelAdvance)

	data, _, final, _, gerr := v.get(ctx, plan.final, ch, v.cfg.Limits.ManifestBytes)
	if gerr != nil {
		v.revResourceFail(gerr, ev)
		return
	}

	var buf []byte
	hasDisc := false
	switch plan.kind {
	case contract.KindHLSMaster:
		master, err := hls.ParseMaster(final, bytes.NewReader(data))
		if err != nil {
			v.addStabilityFailed(ev, "structure.hls_master")
			return
		}
		if master.DRM {
			v.addDRM(ev)
			return
		}
		variant, ok := master.SelectVariant()
		if !ok {
			v.addStabilityFailed(ev, "structure.no_variant")
			return
		}
		md, _, mfinal, _, verr := v.get(ctx, variant.URI, ch, v.cfg.Limits.ManifestBytes)
		if verr != nil {
			v.revResourceFail(verr, ev)
			return
		}
		media, perr := hls.ParseMedia(mfinal, bytes.NewReader(md))
		if perr != nil {
			v.addStabilityFailed(ev, "structure.hls_media")
			return
		}
		if media.DRM {
			v.addDRM(ev)
			return
		}
		segs := media.Segments
		b, ok, runStart := v.fetchManifestSegmentsWithRun(ctx, ch, media.Init, segs, window, ev, warns)
		if !ok {
			return
		}
		buf = b
		hasDisc = measuredAfterDiscontinuity(segs, runStart)

	case contract.KindHLSMedia:
		media, perr := hls.ParseMedia(final, bytes.NewReader(data))
		if perr != nil {
			v.addStabilityFailed(ev, "structure.hls_media")
			return
		}
		if media.DRM {
			v.addDRM(ev)
			return
		}
		segs := media.Segments
		b, ok, runStart := v.fetchManifestSegmentsWithRun(ctx, ch, media.Init, segs, window, ev, warns)
		if !ok {
			return
		}
		buf = b
		hasDisc = measuredAfterDiscontinuity(segs, runStart)

	case contract.KindDASHManifest:
		mpd, err := dash.Parse(final, bytes.NewReader(data))
		if err != nil {
			v.addStabilityFailed(ev, "structure.mpd")
			return
		}
		rep, ok := mpd.SelectRepresentation()
		if !ok {
			v.addStabilityFailed(ev, "structure.no_representation")
			return
		}
		if rep.DRM {
			v.addDRM(ev)
			return
		}
		segs := rep.MediaSegments()
		if len(segs) < 2 {
			v.addStabilityFailed(ev, "resources.insufficient")
			return
		}
		var b []byte
		if rep.Initialization != "" {
			init, _, _, attempts, ierr := v.get(ctx, rep.Initialization, ch, v.cfg.Limits.SegmentBytes)
			if ierr != nil {
				v.addStabilityFailed(ev, ceCode(ierr))
				return
			}
			noteSegmentRetry(warns, attempts)
			b = append(b, init...)
		}
		for i := 0; i < 2; i++ {
			seg, _, _, attempts, serr := v.get(ctx, segs[i], ch, v.cfg.Limits.SegmentBytes)
			if serr != nil {
				v.addStabilityFailed(ev, ceCode(serr))
				return
			}
			noteSegmentRetry(warns, attempts)
			b = append(b, seg...)
		}
		buf = b
	}

	v.applyRevalidation(ctx, buf, window, ev, warns)
	if hasDisc && classify.HasLevel(*ev, contract.LevelAdvance, true) {
		appendWarningOnce(warns, contract.Warning{Code: contract.PlayTimestampDiscont, Class: contract.WarningPlayback, Level: contract.LevelAdvance})
	}
}

// fetchManifestSegments vuelve a pedir init y segmentos para la segunda ventana.
//
// Los tramos contiguos se separan por discontinuidades declaradas: se elige un
// tramo con al menos dos segmentos y se acumula sólo dentro de él, sin cruzar el
// salto ni medirlo como gap (doc 02 §1.1). Devuelve false cuando ya dejó evidencia.
func (v *validator) fetchManifestSegments(ctx context.Context, ch *contract.Channel, initURI string, segs []hls.Segment, window time.Duration, ev *[]contract.Evidence) ([]byte, bool) {
	b, ok, _ := v.fetchManifestSegmentsWithRun(ctx, ch, initURI, segs, window, ev, nil)
	return b, ok
}

func (v *validator) fetchManifestSegmentsWithWarnings(ctx context.Context, ch *contract.Channel, initURI string, segs []hls.Segment, window time.Duration, ev *[]contract.Evidence, warns *[]contract.Warning) ([]byte, bool) {
	b, ok, _ := v.fetchManifestSegmentsWithRun(ctx, ch, initURI, segs, window, ev, warns)
	return b, ok
}

// fetchManifestSegmentsWithRun devuelve además el índice del tramo medido para
// que la revalidación decida si la discontinuidad precede o sigue al avance.
func (v *validator) fetchManifestSegmentsWithRun(ctx context.Context, ch *contract.Channel, initURI string, segs []hls.Segment, window time.Duration, ev *[]contract.Evidence, warns *[]contract.Warning) ([]byte, bool, int) {
	run, runStart := continuousRunForL5At(segs)
	if run == nil {
		v.addStabilityFailed(ev, "resources.insufficient")
		return nil, false, 0
	}
	var prefix []byte
	if initURI != "" {
		b, _, _, attempts, err := v.get(ctx, initURI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil {
			v.addStabilityFailed(ev, ceCode(err))
			return nil, false, 0
		}
		noteSegmentRetry(warns, attempts)
		prefix = append(prefix, b...)
	}
	buf := prefix
	var acc time.Duration
	count := 0
	maxSegs := v.cfg.Limits.MaxManifestSegments
	if maxSegs <= 0 {
		maxSegs = config.DefaultMaxManifestSegments
	}
	for _, s := range run {
		if count >= maxSegs || (count >= 2 && acc >= window) {
			break
		}
		b, _, _, attempts, err := v.get(ctx, s.URI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil {
			v.addStabilityFailed(ev, ceCode(err))
			return nil, false, 0
		}
		noteSegmentRetry(warns, attempts)
		buf = append(buf, b...)
		acc += s.Duration
		count++
	}
	if count < 2 {
		v.addStabilityFailed(ev, "resources.insufficient")
		return nil, false, 0
	}
	return buf, true, runStart
}

// applyRevalidation mide la segunda ventana y traduce el resultado a evidencia.
func (v *validator) applyRevalidation(ctx context.Context, data []byte, window time.Duration, ev *[]contract.Evidence, warns *[]contract.Warning) {
	adv, msWarn, err := v.measureBytes(ctx, data, window)
	*warns = append(*warns, msWarn...)
	if err != nil {
		v.revResourceFail(apperr.AsError(err), ev)
		return
	}
	if adv.Satisfies(v.cfg.Validation.AdvanceMinUnits, v.cfg.Validation.AdvanceMinMedia.Std(), window) {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: true, Code: classify.CodeAdvanceOK,
			Detail: fmt.Sprintf("stability span=%s unidades=%d", (adv.MediaEnd - adv.MediaStart).Truncate(time.Millisecond), adv.Units)})
		return
	}
	if adv.Units == 0 {
		// Sin evidencia mínima por presupuesto: indeterminate, no se conserva el
		// veredicto anterior (doc 02 §5).
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
		return
	}
	v.addStabilityFailed(ev, "advance.discontinuity")
}

func (v *validator) addStabilityFailed(ev *[]contract.Evidence, detail string) {
	appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeStabilityFailed, Detail: detail})
}

func (v *validator) addDRM(ev *[]contract.Evidence) {
	appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelNone, OK: false, Code: classify.CodeDRMDeclared,
		Detail: "la segunda lectura declara cifrado de licencia"})
}

// revResourceFail traduce un fallo al repetir la ventana: cancelación o presupuesto
// agotado no son veredicto del recurso; el resto es inestabilidad (doc 02 §5).
func (v *validator) revResourceFail(ce *contract.Error, ev *[]contract.Evidence) {
	if ce != nil && (ce.Class == contract.ClassCancelled || ce.Class == contract.ClassTimeout) {
		appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
		return
	}
	appendTimedEvidence(ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeStabilityFailed, Detail: ceCode(ce)})
}

// stripLevel devuelve la evidencia sin las entradas del nivel indicado.
func stripLevel(ev []contract.Evidence, l contract.Level) []contract.Evidence {
	out := ev[:0]
	for _, e := range ev {
		if e.Level != l {
			out = append(out, e)
		}
	}
	return out
}

// window = max(advance_window, 2×target), acotada por advance_window_max.
func (v *validator) window(target time.Duration) time.Duration {
	w := v.cfg.Validation.AdvanceWindow.Std()
	if d := 2 * target; d > w {
		w = d
	}
	if max := v.cfg.Validation.AdvanceWindowMax.Std(); w > max {
		w = max
	}
	return w
}

// headersFor aplica la política de origen: las cabeceras declaradas por la entrada
// solo viajan a su propio origen. Un recurso secundario (variante, media playlist,
// segmento, EXT-X-MAP, init o segmento DASH) en otro esquema, host o puerto no las
// recibe; tampoco se reenvía un Referer que podría contener tokens.
func headersFor(ch *contract.Channel, target string) contract.HTTPHeaders {
	if ch == nil {
		return contract.HTTPHeaders{}
	}
	if urlutil.SameOrigin(ch.URL, target) {
		return ch.HTTP
	}
	return contract.HTTPHeaders{}
}

// get realiza una petición con reintentos y devuelve el cuerpo limitado.
//
// El cuerpo se consume DENTRO del intento: RetryPolicy.Do cancela el contexto de
// la corrida al volver, así que un cuerpo leído después quedaría cancelado. Leer
// aquí también permite que un corte de lectura se reintente de verdad.
func (v *validator) get(ctx context.Context, raw string, ch *contract.Channel, max int64) ([]byte, http.Header, string, int, *contract.Error) {
	var data []byte
	var hdr http.Header
	var final string
	h := headersFor(ch, raw)
	_, attempts, err := v.retry.Do(ctx, func(c context.Context) (*contract.FetchResponse, error) {
		resp, ferr := v.router.Get(c, contract.FetchRequest{URL: raw, Headers: h, MaxBytes: max})
		if ferr != nil {
			return nil, ferr
		}
		defer resp.Body.Close()
		body, rerr := transport.ReadLimited(resp.Body, max)
		if rerr != nil {
			return nil, rerr
		}
		data, hdr, final = body, resp.Header, resp.FinalURL
		return resp, nil
	})
	if err != nil {
		ce := apperr.AsError(err)
		if ce == nil {
			ce = apperr.New(contract.ClassInternal, "fetch", "internal", false, "fallo de transporte")
		}
		return nil, nil, "", attempts, ce
	}
	return data, hdr, final, attempts, nil
}

// getSniff realiza una lectura acotada para detectar el contenido y reunir la
// evidencia de L3 de un stream directo. A diferencia de get, no falla cuando el
// cuerpo supera el tope: se queda con los primeros bytes y cierra. Un stream en
// vivo nunca termina, así que leer channel_bytes completos bloquearía la corrida.
func (v *validator) getSniff(ctx context.Context, raw string, ch *contract.Channel, max int64) ([]byte, http.Header, string, int, time.Duration, *contract.Error) {
	var data []byte
	var hdr http.Header
	var final string
	h := headersFor(ch, raw)
	resp, attempts, err := v.retry.Do(ctx, func(c context.Context) (*contract.FetchResponse, error) {
		resp, ferr := v.router.Get(c, contract.FetchRequest{URL: raw, Headers: h, MaxBytes: max})
		if ferr != nil {
			return nil, ferr
		}
		defer resp.Body.Close()
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, max))
		if rerr != nil {
			return nil, apperr.FromNet("sniff", rerr)
		}
		data, hdr, final = body, resp.Header, resp.FinalURL
		return resp, nil
	})
	if err != nil {
		ce := apperr.AsError(err)
		if ce == nil {
			ce = apperr.New(contract.ClassInternal, "sniff", "internal", false, "fallo de transporte")
		}
		// Un servidor que gotea bytes agota el presupuesto de lectura: eso es un
		// timeout de red, no una cancelación del usuario.
		if ctx.Err() == context.DeadlineExceeded && ce.Class == contract.ClassCancelled {
			ce = apperr.New(contract.ClassTimeout, "sniff", "net.read_timeout", true, "lectura inicial agotó el tiempo")
		}
		return nil, nil, "", attempts, 0, ce
	}
	// Solo el intento exitoso que devolvió retry.Do aporta TTFB; los intentos
	// fallidos, el backoff y la relectura posterior no lo actualizan.
	return data, hdr, final, attempts, resp.FirstByte, nil
}

func asFormat(code string, err error) *contract.Error {
	if ce := apperr.AsError(err); ce != nil {
		return ce
	}
	return apperr.Wrap(contract.ClassFormat, "inspect", code, false, err)
}

func ceCode(ce *contract.Error) string {
	if ce == nil {
		return ""
	}
	return ce.Code
}
