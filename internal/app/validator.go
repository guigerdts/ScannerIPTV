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
}

func (v *validator) validate(ctx context.Context, ch contract.Channel, progress func()) contract.Verdict {
	ver := contract.Verdict{Channel: ch, Level: contract.LevelNone}
	var ev []contract.Evidence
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
	ver.Evidence = ev
	ver.Warnings = warns
	return ver
}

// inspect recorre la escalera L0–L5 y devuelve solo errores que deciden estado.
func (v *validator) inspect(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning, progress func()) (*contract.Error, int, revPlan) {
	add := func(l contract.Level, ok bool, code, detail string) {
		*ev = append(*ev, contract.Evidence{Level: l, OK: ok, Code: code, Detail: detail})
	}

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
	data, hdr, final, attempts, err := v.getSniff(sniffCtx, ch.URL, ch, sniffLimit)
	cancelSniff()
	if err != nil {
		add(contract.LevelTransport, false, "net.fail", err.Code)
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
			return v.inspectMaster(ctx, ch, ev, warns, add, final, data, progress), attempts,
				revPlan{kind: contract.KindHLSMaster, final: final}
		case contract.KindHLSMedia:
			return v.inspectMedia(ctx, ch, ev, warns, add, final, data, progress), attempts,
				revPlan{kind: contract.KindHLSMedia, final: final}
		default:
			return v.inspectDASH(ctx, ch, ev, warns, add, final, data, progress), attempts,
				revPlan{kind: contract.KindDASHManifest, final: final}
		}
	case contract.KindMPEGTS, contract.KindDirectStream:
		return v.inspectDirect(ctx, ch, ev, warns, add, final, data, progress), attempts,
			revPlan{kind: det.Kind}
	}
	add(contract.LevelStructure, false, "detect.unknown", "")
	return apperr.New(contract.ClassFormat, "inspect", "format.unreadable", false, "tipo no admitido"), attempts, revPlan{}
}

func (v *validator) inspectMaster(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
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

	// L4 sobre bytes locales de la variante elegida: ffprobe nunca recibe la URL.
	tracks, _ := v.l4Media(ctx, ch, media, nil, ev)
	if tracks > 0 && master.DeclaredTracks >= 2 && tracks < master.DeclaredTracks {
		*warns = append(*warns, contract.Warning{Code: contract.PlayTrackMissing, Class: contract.WarningPlayback, Level: contract.LevelProbe,
			Detail: fmt.Sprintf("declara %d pistas, decodifica %d", master.DeclaredTracks, tracks)})
	}
	if tracks == 0 {
		return nil
	}
	v.l5Segments(ctx, ch, media.Init, media.Segments, media.TargetDuration, ev, warns)
	return nil
}

func (v *validator) inspectMedia(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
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

	if len(media.Segments) < 2 {
		add(contract.LevelResources, false, "resources.insufficient", "")
		return nil
	}
	// L3: los dos primeros segmentos responden con tamaño coherente. Se conserva el
	// primero para L4: ffprobe interpreta bytes locales, nunca la URL del canal.
	ok := 0
	var first []byte
	for i := 0; i < 2 && i < len(media.Segments); i++ {
		b, _, _, _, err := v.get(ctx, media.Segments[i].URI, ch, v.cfg.Limits.SegmentBytes)
		if err == nil && len(b) > 0 {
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

	tracks, _ := v.l4Media(ctx, ch, media, first, ev)
	if tracks == 0 {
		return nil
	}
	v.l5Segments(ctx, ch, media.Init, media.Segments, media.TargetDuration, ev, warns)
	return nil
}

func (v *validator) inspectDASH(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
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
		b, _, _, _, ierr := v.get(ctx, rep.Initialization, ch, v.cfg.Limits.SegmentBytes)
		if ierr != nil || len(b) == 0 {
			add(contract.LevelResources, false, "resources.initialization", ceCode(apperr.AsError(ierr)))
			return nil
		}
		initBytes = b
	}
	// OJO: no reutilizar `err`, que aquí tiene tipo `error` tras dash.Parse. Un
	// *contract.Error nulo asignado a una interfaz `error` NO es nil, y el canal
	// quedaría indeterminate aunque el segmento se descargue bien (defecto real
	// detectado por la validación E2E de Fase 3).
	first, _, _, _, segErr := v.get(ctx, mediaSegs[0], ch, v.cfg.Limits.SegmentBytes)
	progress()
	if segErr != nil || len(first) == 0 {
		add(contract.LevelResources, false, "resources.segment", ceCode(segErr))
		return nil
	}
	add(contract.LevelResources, true, "resources.segment", "")

	// L4 sobre init+media concatenados: ffprobe necesita el moov para decodificar.
	// Un fallo de decodificación en un manifiesto válido no convierte el canal en
	// format_error: sin evidencia de pistas el estado es indeterminate (regla 7).
	probe := append(append([]byte{}, initBytes...), first...)
	tracks, _ := v.l4Bytes(ctx, probe, ev)
	if tracks == 0 {
		return nil
	}

	// L5 sobre dos segmentos de media consecutivos. El init se antepone para que
	// el lector mapee tracks a timescales; no aporta timestamps por sí mismo.
	if len(mediaSegs) < 2 {
		add(contract.LevelAdvance, false, classify.CodeAdvanceInsuffic, "")
		return nil
	}
	buf := append([]byte{}, initBytes...)
	for i := 0; i < 2; i++ {
		b, _, _, _, gerr := v.get(ctx, mediaSegs[i], ch, v.cfg.Limits.SegmentBytes)
		if gerr != nil {
			add(contract.LevelAdvance, false, "advance.fetch_failed", ceCode(apperr.AsError(gerr)))
			return nil
		}
		buf = append(buf, b...)
	}
	window := v.window(0)
	v.l5Bytes(ctx, buf, window, ev, warns)
	return nil
}

func (v *validator) inspectDirect(ctx context.Context, ch *contract.Channel, ev *[]contract.Evidence, warns *[]contract.Warning,
	add func(contract.Level, bool, string, string), final string, data []byte, progress func()) *contract.Error {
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
	tracks, perr, truncated := v.l4Direct(ctx, ch, final, data, ev)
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
func (v *validator) l4File(ctx context.Context, path string, ev *[]contract.Evidence) (int, *contract.Error) {
	res, err := v.prober.Probe(ctx, contract.ProbeRequest{File: path},
		contract.Budget{MaxDuration: v.cfg.Retry.TotalTimeout.Std()})
	if err != nil {
		ce := apperr.AsError(err)
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.unavailable", Detail: "ffprobe ausente"})
			return 0, nil
		}
		code := "probe.failed"
		if ce != nil && ce.Code != "" {
			code = ce.Code
		}
		*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: code, Detail: ceCode(ce)})
		if ce != nil && ce.Class == contract.ClassFormat {
			return 0, ce
		}
		return 0, nil
	}
	if len(res.Tracks) < v.cfg.Validation.MinTracks {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.too_few_tracks", Detail: fmt.Sprintf("%d pistas", len(res.Tracks))})
		return 0, nil
	}
	*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: true, Code: "probe.ok", Detail: fmt.Sprintf("%d pistas", len(res.Tracks))})
	return len(res.Tracks), nil
}

// l4Bytes ejecuta L4 sobre bytes ya obtenidos (fMP4 init+media) mediante un
// archivo temporal. ffprobe acepta una ruta local; el archivo se elimina siempre.
func (v *validator) l4Bytes(ctx context.Context, data []byte, ev *[]contract.Evidence) (int, *contract.Error) {
	f, err := os.CreateTemp("", "iptvscan-l4-*.bin")
	if err != nil {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.temp", Detail: "no se pudo crear temporal"})
		return 0, nil
	}
	name := f.Name()
	defer os.Remove(name)
	if _, werr := f.Write(data); werr != nil {
		_ = f.Close()
		*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.temp", Detail: "no se pudo escribir temporal"})
		return 0, nil
	}
	_ = f.Close()
	return v.l4File(ctx, name, ev)
}

// l4Media ejecuta L4 sobre el primer segmento de una media playlist HLS y su
// inicialización (#EXT-X-MAP) si se declara. `first` son los bytes ya descargados
// del primer segmento, si el llamador los tiene.
//
// ffprobe no puede recibir la playlist ni la URL de la variante: si las recibiera,
// pediría los segmentos por su cuenta y podría alcanzar destinos internos.
func (v *validator) l4Media(ctx context.Context, ch *contract.Channel, md hls.Media, first []byte, ev *[]contract.Evidence) (int, *contract.Error) {
	if len(md.Segments) == 0 {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: "sin segmento para L4"})
		return 0, nil
	}
	var buf []byte
	if md.Init != "" {
		b, _, _, _, err := v.get(ctx, md.Init, ch, v.cfg.Limits.SegmentBytes)
		if err != nil || len(b) == 0 {
			*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: "inicialización inaccesible"})
			return 0, nil
		}
		buf = append(buf, b...)
	}
	if len(first) == 0 {
		b, _, _, _, err := v.get(ctx, md.Segments[0].URI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil || len(b) == 0 {
			*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: "segmento inaccesible"})
			return 0, nil
		}
		first = b
	}
	buf = append(buf, first...)
	return v.l4Bytes(ctx, buf, ev)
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
func (v *validator) l4Direct(ctx context.Context, ch *contract.Channel, final string, head []byte, ev *[]contract.Evidence) (int, *contract.Error, bool) {
	// Archivo local: ffprobe lo lee directamente; no hay red de por medio.
	if urlutil.IsLocalPath(final) {
		tracks, perr := v.l4File(ctx, final, ev)
		return tracks, perr, false
	}
	prefixLimit := v.cfg.Limits.ProbePrefixBytes
	if prefixLimit <= 0 {
		prefixLimit = probePrefixBytes
	}
	prefix, _, err := v.getPrefix(ctx, final, ch, prefixLimit)
	if err != nil {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: ceCode(err)})
		return 0, nil, false
	}
	if len(prefix) < len(head) {
		prefix = head
	}
	if len(prefix) == 0 {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelProbe, OK: false, Code: "probe.no_input", Detail: "sin bytes para L4"})
		return 0, nil, false
	}
	tracks, perr := v.l4Bytes(ctx, prefix, ev)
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

// l5Segments mide avance sobre los dos primeros segmentos concatenados.
//
// Una discontinuidad declarada por el manifiesto entre ambos segmentos es un salto
// de timestamps explicado: no cuenta como gap no explicado (doc 02 §1.1). En ese
// caso se mide solo el segmento posterior al salto, que es continuo consigo mismo,
// y se emite `play.timestamp_discontinuity` como advertencia de reproducción.
func (v *validator) l5Segments(ctx context.Context, ch *contract.Channel, initURI string, segs []hls.Segment, target time.Duration, ev *[]contract.Evidence, warns *[]contract.Warning) {
	if len(segs) < 2 {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceInsuffic})
		return
	}
	window := v.window(target)
	// El init (#EXT-X-MAP) trae el moov: sin él un .m4s suelto no mapea timescales y
	// L5 no puede leer su tfdt. Se antepone igual que en L4, sin invocar ffprobe (D3).
	prefix, ok := v.fetchInit(ctx, ch, initURI, ev)
	if !ok {
		return
	}
	if segs[1].Discontinuity {
		b, _, _, _, err := v.get(ctx, segs[1].URI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil {
			*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: "advance.fetch_failed", Detail: ceCode(err)})
			return
		}
		*warns = append(*warns, contract.Warning{Code: contract.PlayTimestampDiscont, Class: contract.WarningPlayback, Level: contract.LevelAdvance})
		v.l5Bytes(ctx, append(prefix, b...), window, ev, warns)
		return
	}
	buf := prefix
	for i := 0; i < 2; i++ {
		b, _, _, _, err := v.get(ctx, segs[i].URI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil {
			*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: "advance.fetch_failed", Detail: ceCode(err)})
			return
		}
		buf = append(buf, b...)
	}
	if len(buf) == 0 {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceInsuffic})
		return
	}
	v.l5Bytes(ctx, buf, window, ev, warns)
}

// fetchInit descarga el segmento de inicialización si la playlist lo declara. Un
// fallo de recurso deja evidencia y evita medir avance sin el moov.
func (v *validator) fetchInit(ctx context.Context, ch *contract.Channel, initURI string, ev *[]contract.Evidence) ([]byte, bool) {
	if initURI == "" {
		return nil, true
	}
	b, _, _, _, err := v.get(ctx, initURI, ch, v.cfg.Limits.SegmentBytes)
	if err != nil {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: "advance.fetch_failed", Detail: ceCode(err)})
		return nil, false
	}
	return append([]byte{}, b...), true
}

// l5Bytes mide sobre bytes ya obtenidos, sin volver a invocar ffprobe.
func (v *validator) l5Bytes(ctx context.Context, data []byte, window time.Duration, ev *[]contract.Evidence, warns *[]contract.Warning) {
	adv, msWarn, err := v.measureBytes(ctx, data, window)
	*warns = append(*warns, msWarn...)
	if err != nil {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: "advance.measure_failed"})
		return
	}
	adv.Continuous = false
	v.recordAdvance(adv, window, ev, warns)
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

func (v *validator) recordAdvance(adv contract.Advance, window time.Duration, ev *[]contract.Evidence, warns *[]contract.Warning) {
	ok := adv.Satisfies(v.cfg.Validation.AdvanceMinUnits, v.cfg.Validation.AdvanceMinMedia.Std(), window)
	if ok {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: true, Code: classify.CodeAdvanceOK,
			Detail: fmt.Sprintf("span=%s unidades=%d", (adv.MediaEnd - adv.MediaStart).Truncate(time.Millisecond), adv.Units)})
		return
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
	*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: code,
		Detail: fmt.Sprintf("span=%s unidades=%d gaps=%d", (adv.MediaEnd - adv.MediaStart).Truncate(time.Millisecond), adv.Units, adv.Gaps)})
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
			*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
			return contract.StateIndeterminate
		case ce != nil && ce.Class == contract.ClassTimeout:
			// Presupuesto agotado sin evidencia mínima: indeterminate (doc 02 §5).
			*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
			return contract.StateIndeterminate
		case ce != nil && (ce.Class == contract.ClassDNS || ce.Class == contract.ClassConnect || ce.Class == contract.ClassTLS || ce.Class == contract.ClassHTTPStatus):
			// Fallo del recurso tras una primera ventana buena: unstable.
			*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeStabilityFailed})
			return contract.StateUnstable
		default:
			*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceInsuffic})
			return contract.StateIndeterminate
		}
	}
	if adv.Satisfies(v.cfg.Validation.AdvanceMinUnits, v.cfg.Validation.AdvanceMinMedia.Std(), window) {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: true, Code: "stability.ok"})
		return state
	}
	if adv.Units == 0 {
		// Sin evidencia mínima por presupuesto: indeterminate, no se conserva el
		// veredicto anterior (doc 02 §5).
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
		return contract.StateIndeterminate
	}
	// Vio media pero no alcanzó L5 (gaps o ventana corta): fallo del recurso.
	*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeStabilityFailed})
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
		b, ok := v.fetchManifestSegments(ctx, ch, media.Init, media.Segments, window, ev)
		if !ok {
			return
		}
		buf = b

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
		b, ok := v.fetchManifestSegments(ctx, ch, media.Init, media.Segments, window, ev)
		if !ok {
			return
		}
		buf = b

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
			init, _, _, _, ierr := v.get(ctx, rep.Initialization, ch, v.cfg.Limits.SegmentBytes)
			if ierr != nil {
				v.addStabilityFailed(ev, ceCode(ierr))
				return
			}
			b = append(b, init...)
		}
		for i := 0; i < 2; i++ {
			seg, _, _, _, serr := v.get(ctx, segs[i], ch, v.cfg.Limits.SegmentBytes)
			if serr != nil {
				v.addStabilityFailed(ev, ceCode(serr))
				return
			}
			b = append(b, seg...)
		}
		buf = b
	}

	v.applyRevalidation(ctx, buf, window, ev, warns)
}

// fetchManifestSegments vuelve a pedir init y segmentos para la segunda ventana. Si
// el segundo segmento declara discontinuidad se mide solo el posterior al salto,
// igual que en la primera ventana. Devuelve false cuando ya dejó evidencia.
func (v *validator) fetchManifestSegments(ctx context.Context, ch *contract.Channel, initURI string, segs []hls.Segment, window time.Duration, ev *[]contract.Evidence) ([]byte, bool) {
	if len(segs) < 2 {
		v.addStabilityFailed(ev, "resources.insufficient")
		return nil, false
	}
	var prefix []byte
	if initURI != "" {
		b, _, _, _, err := v.get(ctx, initURI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil {
			v.addStabilityFailed(ev, ceCode(err))
			return nil, false
		}
		prefix = append(prefix, b...)
	}
	if segs[1].Discontinuity {
		b, _, _, _, err := v.get(ctx, segs[1].URI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil {
			v.addStabilityFailed(ev, ceCode(err))
			return nil, false
		}
		return append(prefix, b...), true
	}
	buf := prefix
	var acc time.Duration
	count := 0
	maxSegs := v.cfg.Limits.MaxManifestSegments
	if maxSegs <= 0 {
		maxSegs = config.DefaultMaxManifestSegments
	}
	for _, s := range segs {
		if count >= maxSegs || (count >= 2 && acc >= window) {
			break
		}
		b, _, _, _, err := v.get(ctx, s.URI, ch, v.cfg.Limits.SegmentBytes)
		if err != nil {
			v.addStabilityFailed(ev, ceCode(err))
			return nil, false
		}
		buf = append(buf, b...)
		acc += s.Duration
		count++
	}
	if count < 2 {
		v.addStabilityFailed(ev, "resources.insufficient")
		return nil, false
	}
	return buf, true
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
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: true, Code: classify.CodeAdvanceOK,
			Detail: fmt.Sprintf("stability span=%s unidades=%d", (adv.MediaEnd - adv.MediaStart).Truncate(time.Millisecond), adv.Units)})
		return
	}
	if adv.Units == 0 {
		// Sin evidencia mínima por presupuesto: indeterminate, no se conserva el
		// veredicto anterior (doc 02 §5).
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
		return
	}
	v.addStabilityFailed(ev, "advance.discontinuity")
}

func (v *validator) addStabilityFailed(ev *[]contract.Evidence, detail string) {
	*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeStabilityFailed, Detail: detail})
}

func (v *validator) addDRM(ev *[]contract.Evidence) {
	*ev = append(*ev, contract.Evidence{Level: contract.LevelNone, OK: false, Code: classify.CodeDRMDeclared,
		Detail: "la segunda lectura declara cifrado de licencia"})
}

// revResourceFail traduce un fallo al repetir la ventana: cancelación o presupuesto
// agotado no son veredicto del recurso; el resto es inestabilidad (doc 02 §5).
func (v *validator) revResourceFail(ce *contract.Error, ev *[]contract.Evidence) {
	if ce != nil && (ce.Class == contract.ClassCancelled || ce.Class == contract.ClassTimeout) {
		*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeAdvanceBudget})
		return
	}
	*ev = append(*ev, contract.Evidence{Level: contract.LevelAdvance, OK: false, Code: classify.CodeStabilityFailed, Detail: ceCode(ce)})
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
func (v *validator) getSniff(ctx context.Context, raw string, ch *contract.Channel, max int64) ([]byte, http.Header, string, int, *contract.Error) {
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
		return nil, nil, "", attempts, ce
	}
	return data, hdr, final, attempts, nil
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
