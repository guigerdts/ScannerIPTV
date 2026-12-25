// Package source carga una entrada (archivo, URL o catálogo Xtream), detecta su
// contenido y produce canales en orden. Una fuente que falla no cancela las demás.
package source

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"scanneriptv/internal/adapters/w3u"
	"scanneriptv/internal/adapters/xtream"
	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/detect"
	"scanneriptv/internal/epg"
	"scanneriptv/internal/m3u"
)

// State es el resultado de una fuente como unidad (doc 03 §2.1).
type State string

// DefaultLocalMaxBytes es el techo defensivo al leer una fuente local cuando el
// llamador no fija uno. La ruta de producción siempre pasa el límite configurado.
const DefaultLocalMaxBytes int64 = 8 << 20

const (
	StateOK         State = "ok"
	StateTruncated  State = "truncated"
	StateAuthError  State = "auth_error"
	StateFormatErr  State = "format_error"
	StateNetworkErr State = "network_error"
	StateEmpty      State = "empty"
	// StateUnsupported nombra un formato no soportado de forma explícita (por
	// ejemplo W3U). No es un fallo de red ni una fuente parcial.
	StateUnsupported State = "unsupported"
)

// Input describe una fuente pedida por el usuario.
type Input struct {
	Ref     string // ruta local o URL
	Xtream  *xtream.Credentials
	Headers contract.HTTPHeaders
}

// Result es el contrato de resultado por fuente.
type Result struct {
	ID         contract.SourceID
	Entries    int
	Exportable int
	State      State
	Channels   []contract.Channel
	Err        *contract.Error
}

// Settings acota la carga.
type Settings struct {
	Fetcher       contract.Fetcher
	Detector      contract.Detector
	MaxBytes      int64
	MaxEntries    int
	AllowLocalDir bool
	// SniffBytes es el techo de detección (`limits.sniff_bytes`). Cero usa el
	// default documentado del detector.
	SniffBytes int
}

// Load procesa una fuente completa.
func Load(ctx context.Context, s Settings, in Input) Result {
	return load(ctx, s, in)
}

func load(ctx context.Context, s Settings, in Input) Result {
	if in.Xtream != nil {
		return loadXtream(ctx, s, in)
	}
	id := sourceID(in.Ref)
	res := Result{ID: id}

	if isURL(in.Ref) {
		return loadURL(ctx, s, in, id, res)
	}
	data, truncated, err := readLocal(in.Ref, s.MaxBytes)
	if err != nil {
		res.Err = apperr.Wrap(contract.ClassFormat, "source", "source.unreadable", false, err)
		res.State = StateFormatErr
		return res
	}
	base := in.Ref
	if abs, aerr := filepath.Abs(in.Ref); aerr == nil {
		base = abs
	}
	out := decode(ctx, s, data, nil, in.Ref, base, id, res)
	// Una fuente cortada por el límite nunca se presenta como lectura completa,
	// haya o no canales aprovechables; el diagnóstico del parser se conserva
	// cuando existe.
	if truncated {
		out = markTruncated(out)
	}
	return out
}

// markTruncated fija el estado truncated. Si el parseo no dejó un error, añade
// limit.bytes como causa; si ya había uno (parser/red), ese diagnóstico se
// conserva y el estado sigue siendo truncated.
func markTruncated(res Result) Result {
	res.State = StateTruncated
	if res.Err == nil {
		res.Err = apperr.New(contract.ClassLimit, "source", "limit.bytes", false,
			"fuente truncada por el límite")
	}
	return res
}

func loadURL(ctx context.Context, s Settings, in Input, id contract.SourceID, res Result) Result {
	if s.Fetcher == nil {
		res.Err = apperr.New(contract.ClassInternal, "source", "fetcher.missing", false, "sin transporte")
		res.State = StateFormatErr
		return res
	}
	resp, err := s.Fetcher.Get(ctx, contract.FetchRequest{URL: in.Ref, Headers: in.Headers, MaxBytes: s.MaxBytes + 1})
	if err != nil {
		res.Err = apperr.AsError(err)
		if res.Err == nil {
			res.Err = apperr.New(contract.ClassInternal, "source", "source.fetch", false, "fallo de transporte")
		}
		res.State = stateFromError(res.Err)
		return res
	}
	defer resp.Body.Close()
	data, rerr := io.ReadAll(io.LimitReader(resp.Body, s.MaxBytes+1))
	if rerr != nil {
		ce := apperr.FromNet("source", rerr)
		out := Result{ID: res.ID}
		out.Err = ce
		out.State = StateTruncated
		if len(data) == 0 {
			out.State = stateFromError(ce)
			return out
		}
		// Con un prefijo disponible se intenta conservar lo ya leído.
		base := resp.FinalURL
		if base == "" {
			base = in.Ref
		}
		out = decode(ctx, s, data, resp.Header, in.Ref, base, id, out)
		return markTruncated(out)
	}
	truncated := int64(len(data)) > s.MaxBytes
	if truncated {
		data = data[:s.MaxBytes]
	}
	base := resp.FinalURL
	if base == "" {
		base = in.Ref
	}
	out := decode(ctx, s, data, resp.Header, in.Ref, base, id, res)
	if truncated {
		out = markTruncated(out)
	}
	return out
}

// decode detecta el contenido y lo despacha al parser correcto. raw es la referencia
// original pedida (se preserva en RawURL); base es la URL o ruta efectiva contra la
// cual se resuelven relativas y que queda en URL.
func decode(ctx context.Context, s Settings, data []byte, hdr map[string][]string, raw, base string, id contract.SourceID, res Result) Result {
	d := s.Detector
	if d == nil {
		d = detect.NewWithSniff(0, s.SniffBytes)
	}
	det := d.Detect(data, hdr, base)
	if det.Kind == contract.KindXMLTV {
		// XMLTV es guía auxiliar, nunca una lista de canales.
		if _, err := epg.Parse(strings.NewReader(string(data)), s.MaxEntries); err != nil {
			res.Err = apperr.AsError(err)
			res.State = StateFormatErr
			return res
		}
		res.State = StateOK
		return res
	}
	if det.Kind == contract.KindUnknown {
		if w3u.Detect(data) || evidenceHas(det.Evidence, "w3u") {
			res.Err = apperr.New(contract.ClassUnsupported, "source", "w3u.unsupported", false,
				"W3U es un formato no soportado: no hay especificación verificable ni adaptador implementado")
			res.State = StateUnsupported
			return res
		}
		res.Err = apperr.New(contract.ClassFormat, "source", "format.unreadable", false,
			"contenido no interpretable como ninguno de los formatos admitidos")
		res.State = StateFormatErr
		return res
	}
	if det.Kind == contract.KindXtreamCatalog {
		res.Err = apperr.New(contract.ClassFormat, "source", "xtream.requires_endpoint", false,
			"un catálogo Xtream se carga por su API, no como cuerpo suelto")
		res.State = StateFormatErr
		return res
	}
	if det.Kind != contract.KindPlaylistM3U && det.Kind != contract.KindDirectStream &&
		det.Kind != contract.KindMPEGTS && det.Kind != contract.KindHLSMaster &&
		det.Kind != contract.KindHLSMedia && det.Kind != contract.KindDASHManifest {
		res.Err = apperr.New(contract.ClassUnsupported, "source", "container.unsupported", false,
			"formato de entrada no admitido como lista")
		res.State = StateUnsupported
		return res
	}
	if det.Kind != contract.KindPlaylistM3U {
		// Un stream directo o manifiesto dado como entrada describe un solo canal.
		ch := contract.Channel{
			Seq: 0, RawURL: raw, URL: base, Name: nameFor(base), Source: id,
			Line: 1,
		}
		if len(data) > 0 && det.Kind == contract.KindDirectStream {
			ch.RawEXTINF = "#EXTINF:-1," + ch.Name
		}
		res.Channels = []contract.Channel{ch}
		res.Entries = 1
		res.State = StateOK
		return res
	}

	parser := m3u.Parser{}
	opt := contract.ParseOptions{Base: base, Source: id}
	stats, err := parser.Parse(ctx, strings.NewReader(string(data)), opt, func(ch contract.Channel) error {
		if s.MaxEntries > 0 && len(res.Channels) >= s.MaxEntries {
			return apperr.New(contract.ClassLimit, "source", "limit.entries", false, "demasiadas entradas")
		}
		res.Channels = append(res.Channels, ch)
		return nil
	})
	res.Entries = stats.Entries
	if err != nil {
		res.Err = apperr.AsError(err)
		if res.Err == nil {
			res.Err = apperr.New(contract.ClassInternal, "source", "source.parse", false, "fallo de parseo")
		}
		if len(res.Channels) > 0 {
			res.State = StateTruncated
			return res
		}
		res.State = stateFromError(res.Err)
		return res
	}
	res.State = StateOK
	if len(res.Channels) == 0 {
		res.State = StateEmpty
	}
	return res
}

func loadXtream(ctx context.Context, s Settings, in Input) Result {
	id := contract.SourceID{
		Kind:   contract.SourceXtream,
		Label:  contract.Redact(in.Xtream.Scheme + "://" + in.Xtream.Host),
		Digest: contract.Fingerprint(in.Xtream.Scheme + "://" + in.Xtream.Host),
	}
	res := Result{ID: id}
	if s.Fetcher == nil {
		res.Err = apperr.New(contract.ClassInternal, "source", "fetcher.missing", false, "sin transporte")
		res.State = StateFormatErr
		return res
	}
	cat, err := xtream.FetchCatalog(ctx, s.Fetcher, *in.Xtream, s.MaxBytes)
	if err != nil {
		res.Err = apperr.AsError(err)
		if res.Err == nil {
			res.Err = apperr.New(contract.ClassInternal, "source", "xtream.fetch", false, "fallo de catálogo")
		}
		res.State = stateFromError(res.Err)
		return res
	}
	res.Channels = cat.Channels
	res.Entries = len(cat.Channels)
	if res.Entries == 0 {
		res.State = StateEmpty
	} else {
		res.State = StateOK
	}
	return res
}

func evidenceHas(ev []string, needle string) bool {
	for _, e := range ev {
		if strings.Contains(strings.ToLower(e), needle) {
			return true
		}
	}
	return false
}

func nameFor(ref string) string {
	u := ref
	if strings.Contains(u, "://") {
		u = u[strings.Index(u, "://")+3:]
	}
	if i := strings.LastIndexAny(u, "/\\"); i >= 0 {
		u = u[i+1:]
	}
	if i := strings.IndexByte(u, '?'); i >= 0 {
		u = u[:i]
	}
	if u == "" {
		return "stream"
	}
	return u
}

func sourceID(ref string) contract.SourceID {
	if isURL(ref) {
		return contract.SourceID{Kind: contract.SourceHTTP, Label: contract.Redact(ref), Digest: contract.Fingerprint(ref)}
	}
	abs, err := filepath.Abs(ref)
	if err != nil {
		abs = ref
	}
	return contract.SourceID{Kind: contract.SourceFile, Label: filepath.Base(abs), Digest: contract.Fingerprint(abs)}
}

func isURL(ref string) bool {
	return strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://")
}

func readLocal(path string, maxBytes int64) ([]byte, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	if maxBytes <= 0 {
		// Default defensivo del lector local; la ruta de producción siempre pasa
		// config.limits. ManifestBytes.
		maxBytes = DefaultLocalMaxBytes
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > maxBytes {
		return data[:maxBytes], true, nil
	}
	return data, false, nil
}

func stateFromError(ce *contract.Error) State {
	if ce == nil {
		return StateOK
	}
	switch ce.Class {
	case contract.ClassUnsupported:
		return StateUnsupported
	case contract.ClassAuth:
		return StateAuthError
	case contract.ClassDNS, contract.ClassConnect, contract.ClassTLS, contract.ClassTimeout:
		return StateNetworkErr
	}
	return StateFormatErr
}
