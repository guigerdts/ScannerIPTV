// Package contract define los tipos e interfaces aprobados en docs/fase-1/01-contratos.md.
// Es la única fuente de contratos entre módulos (C1). No importa ningún paquete del proyecto.
package contract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Level ordena la escalera de evidencia. Cada nivel prueba algo distinto y no reemplaza al anterior.
type Level uint8

const (
	LevelNone      Level = iota // sin evidencia
	LevelTransport              // L0: DNS + conexión TCP/TLS establecida
	LevelHTTP                   // L1: respuesta HTTP interpretable
	LevelStructure              // L2: manifiesto o lista interpretable
	LevelResources              // L3: recursos referenciados accesibles
	LevelProbe                  // L4: ffprobe reporta al menos una pista decodificable
	LevelAdvance                // L5: el contenido avanza durante la ventana
)

var levelNames = [...]string{"none", "transport", "http", "structure", "resources", "probe", "advance"}

func (l Level) String() string {
	if int(l) < len(levelNames) {
		return levelNames[l]
	}
	return fmt.Sprintf("level(%d)", int(l))
}

// Kind es el resultado de la detección por contenido. Nunca se deriva de la extensión.
type Kind uint8

const (
	KindUnknown       Kind = iota
	KindPlaylistM3U        // #EXTM3U con entradas de canal
	KindHLSMaster          // #EXT-X-STREAM-INF
	KindHLSMedia           // #EXT-X-TARGETDURATION con segmentos
	KindDASHManifest       // <MPD>
	KindMPEGTS             // paquetes sincronizados 0x47
	KindXMLTV              // <tv> — guía, nunca lista de canales
	KindDirectStream       // medio único provisto por el usuario
	KindXtreamCatalog      // respuesta JSON de la API Xtream
)

var kindNames = [...]string{
	"unknown", "playlist_m3u", "hls_master", "hls_media", "dash_manifest",
	"mpegts", "xmltv", "direct_stream", "xtream_catalog",
}

func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("kind(%d)", int(k))
}

// IsPlaylist informa si el tipo es una lista de canales (y no un manifiesto o un medio).
func (k Kind) IsPlaylist() bool { return k == KindPlaylistM3U || k == KindXtreamCatalog }

// Detection es el resultado explícito de la detección por contenido.
type Detection struct {
	Kind       Kind
	Confidence float64  // 0..1; por debajo de detect.min_confidence -> KindUnknown
	Evidence   []string // firmas, mime, headers: texto técnico, sin credenciales
}

// SourceKind identifica el tipo de origen sin exponerlo.
type SourceKind string

const (
	SourceFile   SourceKind = "file"
	SourceHTTP   SourceKind = "http"
	SourceXtream SourceKind = "xtream"
	SourceDirect SourceKind = "direct"
	// SourceDiscovered identifica una fuente hallada por el motor de descubrimiento.
	// Es la única ampliación de enum autorizada por Fase 1 bis (07 §4): semánticamente
	// idéntica a http en transporte y validación, distinta solo de forma declarativa.
	// No añade campos a SourceID ni altera la precedencia de validación.
	SourceDiscovered SourceKind = "discovered"
)

// SourceID identifica el origen sin exponerlo: el journal nunca guarda la fuente en claro.
type SourceID struct {
	Kind   SourceKind
	Label  string // nombre legible y redactado
	Digest string // sha256 hex de la referencia original
}

// DirectiveClass decide si una directiva se re-exporta.
type DirectiveClass uint8

const (
	DirectiveTransport   DirectiveClass = iota + 1 // afecta cómo se pide el recurso
	DirectiveMetadata                              // agrupación, nombre visible, EPG
	DirectiveUnsupported                           // DRM, descifrado, claves, plugins
	DirectiveComment                               // comentario u otra línea sin efecto
)

func (c DirectiveClass) String() string {
	switch c {
	case DirectiveTransport:
		return "transport"
	case DirectiveMetadata:
		return "metadata"
	case DirectiveUnsupported:
		return "unsupported"
	case DirectiveComment:
		return "comment"
	}
	return "unknown"
}

// Directive conserva una línea tal como llegó, sin normalizar.
type Directive struct {
	Tag   string // "#EXTVLCOPT", "#EXTHTTP", "#KODIPROP", "#EXTGRP", "" para comentario
	Value string // resto de la línea, byte a byte
	Class DirectiveClass
	Line  int
}

// Raw reconstruye la línea original de la directiva.
func (d Directive) Raw() string {
	if d.Value == "" {
		return d.Tag
	}
	return d.Tag + ":" + d.Value
}

// HTTPHeaders son las cabeceras de petición que la entrada exige para reproducir.
type HTTPHeaders struct {
	UserAgent string
	Referer   string
	Extra     [][2]string // preserva orden; los valores se redactan en el journal
}

// IsZero informa si no hay ninguna cabecera declarada.
func (h HTTPHeaders) IsZero() bool {
	return h.UserAgent == "" && h.Referer == "" && len(h.Extra) == 0
}

// Attribute conserva un atributo de #EXTINF en orden de aparición, incluso repetido.
type Attribute struct {
	Key   string
	Value string
}

// Channel es una entrada de lista con su URL original y su URL efectiva.
type Channel struct {
	Seq        int         // posición en la entrada; orden de exportación (I15)
	Name       string      // nombre visible, tras la coma de #EXTINF
	RawEXTINF  string      // línea #EXTINF original, íntegra
	Attrs      []Attribute // atributos en orden de aparición, incluso repetidos
	RawURL     string      // URL tal como llegó, byte a byte
	URL        string      // URL efectiva para el reproductor
	Directives []Directive // directivas asociadas, en orden original
	HTTP       HTTPHeaders // derivadas de las directivas de transporte
	Source     SourceID
	Line       int
}

// Attr devuelve el primer valor del atributo pedido sin perder el orden.
func (c Channel) Attr(key string) (string, bool) {
	for _, a := range c.Attrs {
		if a.Key == key {
			return a.Value, true
		}
	}
	return "", false
}

// Fingerprint identifica la URL efectiva en el journal: sha256 de sus bytes exactos.
func (c Channel) Fingerprint() string { return Fingerprint(c.URL) }

// Redacted devuelve la URL efectiva redactada por denegación (D6).
func (c Channel) Redacted() string { return Redact(c.URL) }

// Playlist conserva además las directivas de cabecera y las líneas finales.
type Playlist struct {
	Header   []Directive // directivas antes de la primera entrada
	Channels []Channel   // en el orden del origen
	Trailer  []Directive // líneas posteriores a la última entrada
	Stats    ParseStats
}

// ParseStats cuenta lo leído y lo descartado.
type ParseStats struct {
	Entries int
	Skipped int // líneas inválidas o incompletas, contadas y reportadas
}

// ParseOptions transporta la base de resolución (I13/I14) y el origen redactado.
type ParseOptions struct {
	Base   string // URL efectiva tras redirecciones, o ruta absoluta de la playlist local
	Source SourceID
}

// Evidence es una observación de un nivel de la escalera.
type Evidence struct {
	Level  Level
	OK     bool
	Code   string // código estable y documentado
	Detail string // texto redactado
	Dur    time.Duration
}

// WarningClass separa lo que afecta la reproducción de lo que no.
type WarningClass uint8

const (
	WarningPlayback WarningClass = iota + 1 // puede rebajar el estado
	WarningMetadata                         // nunca altera el estado
)

func (c WarningClass) String() string {
	switch c {
	case WarningPlayback:
		return "playback"
	case WarningMetadata:
		return "metadata"
	}
	return "unknown"
}

// WarningCode es el código estable de una advertencia (doc 02 §4 es la única fuente).
type WarningCode string

const (
	// play.*
	PlayVariantDegraded     WarningCode = "play.variant_degraded"
	PlaySegmentRetryRecover WarningCode = "play.segment_retry_recovered"
	PlayTimestampDiscont    WarningCode = "play.timestamp_discontinuity"
	PlayLiveEdgeShort       WarningCode = "play.live_edge_short"
	PlaySlowStart           WarningCode = "play.slow_start"
	PlayBitrateDeviation    WarningCode = "play.bitrate_deviation"
	PlayDecodeErrorsLow     WarningCode = "play.decode_errors_low"
	PlayTrackMissing        WarningCode = "play.track_missing"
	PlayTrackUnobserved     WarningCode = "play.track_unobserved"
	// meta.*
	MetaNoLogo        WarningCode = "meta.no_logo"
	MetaNoEPGMatch    WarningCode = "meta.no_epg_match"
	MetaNoGroup       WarningCode = "meta.no_group"
	MetaNoTvgName     WarningCode = "meta.no_tvg_name"
	MetaDuplicateName WarningCode = "meta.duplicate_name"
	MetaDuplicateURL  WarningCode = "meta.duplicate_url"
	MetaUnusualExt    WarningCode = "meta.unusual_extension"
	MetaNameMismatch  WarningCode = "meta.name_mismatch"
)

// Warning es una incidencia no fatal con clase y nivel.
type Warning struct {
	Code   WarningCode
	Class  WarningClass
	Level  Level
	Detail string
}

// State es el resultado único de clasificación. Existe una sola vez (I4).
type State uint8

const (
	StateFunctional             State = iota + 1 // functional
	StateFunctionalWithWarnings                  // functional_with_warnings
	StateUnstable                                // unstable
	StateUnavailable                             // unavailable
	StateAuthError                               // auth_error
	StateFormatError                             // format_error
	StateNetworkError                            // network_error
	StateIncompatible                            // incompatible
	StateIndeterminate                           // indeterminate
)

var stateNames = [...]string{
	"functional", "functional_with_warnings", "unstable", "unavailable",
	"auth_error", "format_error", "network_error", "incompatible", "indeterminate",
}

func (s State) String() string {
	if s >= 1 && int(s) <= len(stateNames) {
		return stateNames[s-1]
	}
	return fmt.Sprintf("state(%d)", uint8(s))
}

// IsExportableFunctional informa si el estado es funcional (exige L5).
func (s State) IsFunctional() bool {
	return s == StateFunctional || s == StateFunctionalWithWarnings
}

// Verdict es el resultado de validar un canal.
type Verdict struct {
	Channel  Channel
	State    State
	Level    Level
	Evidence []Evidence
	Warnings []Warning
	Attempts int
	Err      *Error
}

// Advance es la evidencia observable de L5. La produce el lector propio, no ffprobe.
type Advance struct {
	Units      int           // unidades de media observadas en orden
	MediaStart time.Duration // primer timestamp de media observado
	MediaEnd   time.Duration // último timestamp de media observado
	Wall       time.Duration // duración de reloj de la medición
	Gaps       int           // discontinuidades no explicadas
	Continuous bool          // true si la fuente es un stream continuo
}

// Satisfies informa si la evidencia alcanza la condición de éxito de L5.
//
// Una discontinuidad no explicada (Gaps > 0) impide el éxito de L5 tanto en un
// stream continuo como en una secuencia de segmentos: doc 02 §1.1. Una
// discontinuidad declarada por el manifiesto no se cuenta como gap; la capa que
// mide conoce la declaración y la excluye antes de llegar aquí.
func (a Advance) Satisfies(minUnits int, minMedia, window time.Duration) bool {
	span := a.MediaEnd - a.MediaStart
	if a.Continuous {
		return a.Wall >= window && span >= minMedia && a.Gaps == 0
	}
	return a.Units >= minUnits && span >= minMedia && a.Gaps == 0
}

// Budget acota una operación de validación.
type Budget struct {
	MaxDuration time.Duration
	MaxBytes    int64
	Deadline    time.Time
}

// Track es una pista detectada por ffprobe.
type Track struct {
	Type  string // video | audio | subtitle | data
	Codec string
}

// ProbeTrackDecode es la métrica de decodificación observada por pista en la
// invocación única de L4.
type ProbeTrackDecode struct {
	StreamIndex int    // índice de pista de ffprobe
	Type        string // "video" | "audio"
	Units       int    // U_t: paquetes computables de la muestra
	Frames      int    // F_t: frames con timestamp numérico menos frames de paquetes con flag D
	Errors      int    // E_t: paquetes computables sin frame propio
}

// ProbeResult es L4: pistas detectadas. Nunca demuestra avance.
type ProbeResult struct {
	Level                 Level // L4 como máximo
	Tracks                []Track
	Warnings              []Warning
	OutputTruncated       bool // stdout de ffprobe excedió limits.probe_output_bytes
	DecodeMetricAvailable bool // la salida trae una estructura de paquetes/frames reconocida
	TrackDecode           []ProbeTrackDecode
}

// ProbeRequest es la entrada de ffprobe: un archivo local ya obtenido por nuestro
// transporte. Nunca una URL: ffprobe no hace red en este diseño (barrera SSRF).
// El archivo lo escribe el validador con bytes que pasaron por la guarda y los
// límites; ffprobe solo lo interpreta.
type ProbeRequest struct {
	File string
}

// ErrorClass describe la causa, no el estado.
type ErrorClass string

const (
	ClassDNS         ErrorClass = "dns"
	ClassConnect     ErrorClass = "connect"
	ClassTLS         ErrorClass = "tls"
	ClassTimeout     ErrorClass = "timeout"
	ClassHTTPStatus  ErrorClass = "http_status"
	ClassAuth        ErrorClass = "auth"
	ClassFormat      ErrorClass = "format"
	ClassUnsupported ErrorClass = "unsupported"
	ClassLimit       ErrorClass = "limit"
	ClassCancelled   ErrorClass = "cancelled"
	ClassInternal    ErrorClass = "internal"
)

// Error es el error tipado del dominio. Implementa error con Unwrap hacia Err.
type Error struct {
	Class     ErrorClass
	Op        string // operación: "fetch", "probe", "parse"…
	Code      string // detalle estable, p.ej. "http.429"
	Retryable bool
	Detail    string
	Err       error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Detail != "" {
		return e.Op + ": " + string(e.Class) + " (" + e.Code + "): " + e.Detail
	}
	if e.Err != nil {
		return e.Op + ": " + string(e.Class) + " (" + e.Code + "): " + e.Err.Error()
	}
	return e.Op + ": " + string(e.Class) + " (" + e.Code + ")"
}

// Unwrap expone la causa subyacente.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Interfaces de módulo.

// Sink recibe canales ya parseados, en orden.
type Sink func(Channel) error

// Detector clasifica por contenido: primeros bytes, cabeceras y nombre. No parsea ni valida red.
type Detector interface {
	Detect(head []byte, hdr http.Header, name string) Detection
}

// Parser interpreta una lista de canales.
type Parser interface {
	Parse(ctx context.Context, r io.Reader, opt ParseOptions, emit Sink) (ParseStats, error)
}

// FormatAdapter interpreta un formato distinto de M3U.
type FormatAdapter interface {
	Name() string
	Supports(d Detection) bool
	Decode(ctx context.Context, r io.Reader, opt ParseOptions, emit Sink) (ParseStats, error)
}

// FetchRequest es una petición HTTP acotada.
//
// MaxBytes, si es > 0, lo aplica el transporte sobre el cuerpo ya descomprimido:
// entregar hasta MaxBytes bytes es válido y un cuerpo de ese tamaño exacto
// termina en EOF normal; intentar leer un byte más devuelve *contract.Error con
// Class limit y Code "limit.bytes". Un llamador que necesite distinguir "cuerpo
// completo" de "cuerpo excedido" debe pedir MaxBytes = limite+1 y comprobar si
// leyó limite+1 bytes, o bien propagar el error limit.bytes. Con MaxBytes <= 0
// el transporte no impone tope y el llamador conserva sus propios límites.
type FetchRequest struct {
	URL      string
	Headers  HTTPHeaders
	MaxBytes int64
}

// FetchResponse es una respuesta HTTP cuyo cuerpo respeta MaxBytes cuando el
// FetchRequest lo declaró (ver FetchRequest).
type FetchResponse struct {
	Status   int
	Header   http.Header
	Body     io.ReadCloser
	FinalURL string // tras redirecciones; base para resolver relativas
	// FirstByte es el TTFB del intento de obtención que entregó el primer byte del
	// cuerpo: desde el inicio del intento hasta la primera lectura con n > 0.
	// 0 significa no observado (respuesta no 2xx, cuerpo vacío o ruta local).
	FirstByte time.Duration
}

// Fetcher realiza una petición HTTP simple. El reintento vive en la capa de validación.
type Fetcher interface {
	Get(ctx context.Context, req FetchRequest) (*FetchResponse, error)
}

// Prober produce L4. Se invoca una sola vez por canal.
type Prober interface {
	Kind() Kind
	Probe(ctx context.Context, req ProbeRequest, b Budget) (ProbeResult, error)
}

// AdvanceReader mide avance sobre media real. No es un Prober y no invoca ffprobe.
type AdvanceReader interface {
	Kind() Kind
	Measure(ctx context.Context, ch Channel, b Budget) (Advance, []Warning, error)
}

// Policy clasifica evidencia y decide exportación.
type Policy interface {
	Classify(ev []Evidence, w []Warning, err *Error) (State, Level)
	Export(s State) bool
}

// Exporter serializa canales a un formato.
type Exporter interface {
	Ext() string
	Write(ctx context.Context, w io.Writer, chs []Channel) error
}

// Journal registra veredictos.
type Journal interface {
	Verdict(v Verdict) error
	Close() error
}

// Clock existe por determinismo: los tests inyectan tiempo fijo.
type Clock interface {
	Now() time.Time
}

// Redact aplica la política de denegación por defecto sobre una URL (doc 03 §6.1).
// Es la única implementación: ningún otro paquete duplica el algoritmo.
func Redact(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "***"
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		if u.Scheme == "" {
			return "***"
		}
		return u.Scheme + ":***"
	}
	var b strings.Builder
	b.WriteString(u.Scheme)
	b.WriteString("://")
	if u.User != nil {
		b.WriteString("***@")
	}
	b.WriteString(u.Host)
	b.WriteString(redactPath(u.EscapedPath()))
	if u.RawQuery != "" {
		b.WriteByte('?')
		b.WriteString(redactQuery(u.RawQuery))
	}
	if u.Fragment != "" {
		b.WriteString("#***")
	}
	return b.String()
}

func redactPath(p string) string {
	if p == "" || p == "/" {
		return p
	}
	segs := strings.Split(p, "/")
	out := make([]string, len(segs))
	for i, s := range segs {
		switch {
		case i == len(segs)-1:
			if safeLastSegment(s) {
				out[i] = s
			} else {
				out[i] = "***"
			}
		case s == "":
			out[i] = ""
		default:
			out[i] = "***"
		}
	}
	return strings.Join(out, "/")
}

// safeLastSegment conserva solo un último segmento inocuo: sin caracteres raros y sin
// secuencias largas que parezcan credenciales.
func safeLastSegment(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	run := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_', r == '-':
			run++
			if run >= 16 {
				return false
			}
		case r == '.':
			run = 0
		default:
			return false
		}
	}
	return true
}

func redactQuery(q string) string {
	parts := strings.Split(q, "&")
	for i, p := range parts {
		if k, _, ok := strings.Cut(p, "="); ok {
			parts[i] = k + "=***"
		} else if p != "" {
			parts[i] = p + "=***"
		}
	}
	return strings.Join(parts, "&")
}

// Fingerprint devuelve sha256 hex de los bytes exactos de una referencia.
func Fingerprint(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
