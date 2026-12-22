# Fase 1 — Contratos

Estado: **entregados, corregidos (B1–B12) y aprobados por el propietario el 2026-12-13** (evidencia primaria
en `SPEC.md` §24). La línea siguiente conserva el estado previo de las 21:13, ocho minutos antes de la
aprobación, y se mantiene como registro histórico, no como estado vigente.
`Estado original al cierre de la auditoría: entregados, pendientes de aprobación del usuario.`

Un cambio en este documento requiere: entrada en `README.md` §13.1, actualización de
`05-trazabilidad.md` y justificación técnica. No se cambia un contrato para que el código compile.

Revisión 2 (auditoría de Fase 1): incorpora preservación de directivas M3U, `RawURL`/`URL` efectiva,
`Seq` de entrada, `Advance` de L5 sin ffprobe y el tope global de procesos multimedia. Las doce
correcciones están identificadas en `README.md` §13.1.

Base: D1 ratificada (Go 1.27, stdlib, sin CGO). Todo lo que sigue es Go; no hay dependencias externas.

## 1. Reglas del contrato

| Regla | Contenido |
|---|---|
| C1 | Solo lo declarado aquí es contrato entre módulos. Los ayudantes internos no lo son |
| C2 | Un contrato no conoce a quien lo consume: `internal/*` no importa `cli` ni `config` |
| C3 | Ningún estado, nivel, clase de error o código de advertencia se representa con literales fuera de su enum |
| C4 | Los esquemas JSON de configuración y journal (Fase 1, doc 03) se derivan de estos tipos; no se definen dos veces |
| C5 | `SPEC.md` manda. Si un contrato contradice la especificación, el contrato está mal |

## 2. Tipos base

```go
package contract

// Level ordena la escalera de evidencia. Cada nivel prueba algo distinto y no reemplaza al anterior.
type Level uint8

const (
	LevelNone      Level = iota // sin evidencia
	LevelTransport              // L0: DNS + conexión TCP/TLS establecida
	LevelHTTP                   // L1: respuesta HTTP interpretable (status + headers)
	LevelStructure              // L2: manifiesto o lista interpretable por el parser
	LevelResources              // L3: recursos referenciados accesibles y con tamaño válido
	LevelProbe                  // L4: ffprobe reporta al menos una pista decodificable
	LevelAdvance                // L5: el contenido avanza durante la ventana de validación
)

// La numeración documental L0–L5 es int(Level)-1 (LevelNone no tiene número).
// events.jsonl emite de forma sincronizada `level` textual y `level_num`
// documental, junto con `dur_ms` real: ver 03-reglas-de-funcionamiento.md §6.

// Kind es el resultado de la detección por contenido. Nunca se deriva de la extensión.
type Kind uint8

const (
	KindUnknown     Kind = iota
	KindPlaylistM3U      // #EXTM3U con entradas de canal
	KindHLSMaster        // #EXT-X-STREAM-INF
	KindHLSMedia         // #EXT-X-TARGETDURATION con segmentos
	KindDASHManifest     // <MPD>
	KindMPEGTS           // paquetes sincronizados 0x47
	KindXMLTV            // <tv> — guía, nunca lista de canales
	KindDirectStream     // URL de un medio provista por el usuario
	KindXtreamCatalog    // respuesta JSON de la API Xtream
)

type Detection struct {
	Kind       Kind
	Confidence float64  // 0..1; por debajo de config.detect.min_confidence -> KindUnknown
	Evidence   []string // firmas, mime, headers: texto técnico, sin credenciales
}

// SourceID identifica el origen sin exponerlo: el journal nunca guarda la fuente en claro.
type SourceID struct {
	Kind   SourceKind // file | http | xtream | direct
	Label  string     // nombre legible y redactado
	Digest string     // sha256 hex de la referencia original
}

type SourceKind string

const (
	SourceFile   SourceKind = "file"
	SourceHTTP   SourceKind = "http"
	SourceXtream SourceKind = "xtream"
	SourceDirect SourceKind = "direct"
)
```

## 3. Canal, directivas y playlist

El modelo anterior de `Channel` no garantizaba conservar las directivas M3U que afectan la reproducción.
La revisión 2 lo corrige: una entrada M3U es un **bloque ordenado** de directivas más una URL, no solo
metadatos.

```go
type DirectiveClass uint8

const (
	DirectiveTransport  DirectiveClass = iota + 1 // afecta cómo se pide el recurso: UA, Referer, header
	DirectiveMetadata                             // agrupación, nombre visible, EPG
	DirectiveUnsupported                          // DRM, descifrado, claves, plugins de player
	DirectiveComment                              // comentario u otra línea sin efecto
)

// Directive conserva una línea tal como llegó, sin normalizar.
type Directive struct {
	Tag   string         // "#EXTVLCOPT", "#EXTHTTP", "#KODIPROP", "#EXTGRP", "" para comentario
	Value string         // resto de la línea, byte a byte
	Class DirectiveClass // decide si se re-exporta o no
	Line  int            // línea del origen
}

// HTTPHeaders son las cabeceras de petición que la entrada exige para reproducir.
type HTTPHeaders struct {
	UserAgent string
	Referer   string
	Extra     [][2]string // preserva orden; valores redactados en el journal
}

// Attribute conserva un atributo de #EXTINF en orden de aparición, incluso repetido.
type Attribute struct {
	Key   string
	Value string
}

type Channel struct {
	Seq       int         // posición en la entrada; orden de exportación (I15)
	Name      string      // nombre visible, tal como aparece tras la coma de #EXTINF
	RawEXTINF string      // línea #EXTINF original, íntegra (R5)
	Attrs     []Attribute // tvg-id, tvg-name, tvg-logo, group-title, atributos desconocidos, en orden
	RawURL    string            // URL tal como llegó, byte a byte (auditoría)
	URL       string            // URL efectiva para el reproductor (I13, I14)
	Directives []Directive      // directivas asociadas a esta entrada, en orden original
	HTTP       HTTPHeaders      // derivadas de las directivas de transporte
	Source     SourceID
	Line       int // línea del origen, para diagnóstico
}

// Playlist conserva además las directivas de cabecera y las líneas finales.
type Playlist struct {
	Header   []Directive // directivas antes de la primera entrada
	Channels []Channel   // en el orden del origen
	Trailer  []Directive // líneas posteriores a la última entrada
	Stats    ParseStats
}
```

Métodos requeridos (implementación en Fase 2):

| Método | Contrato |
|---|---|
| `Fingerprint() string` | `sha256(URL)` en hex minúscula, sobre los bytes de la URL efectiva. Es la única forma de identificar la URL en el journal |
| `Redacted() string` | URL con credenciales y valores sensibles sustituidos por `***` (reglas en doc 03 §6) |
| `Attr(key string) (string, bool)` | Primer valor del atributo pedido; no crea un mapa interno que pierda orden |

**Invariante I1.** Una URL absoluta no se reconstruye nunca a partir de sus partes. No hay `url.Parse`
seguido de `String()` sobre una URL absoluta de reproducción: ese ida y vuelta reordena y re-codifica. Solo
se resuelven URLs *relativas*, y solo contra la base explícita que corresponda.

**Invariante I2.** `RawEXTINF` y cada `Directive.Value` se conservan para no perder información desconocida.
Solo se regeneran si el usuario pide normalización explícita; nunca por defecto.

**Invariante I11.** Toda directiva de clase `DirectiveTransport` que llegó asociada a una entrada se
re-emite con esa entrada, en el mismo orden relativo y antes de la URL. `User-Agent`, `Referer` y cabeceras
adicionales no pueden desaparecer entre parseo y exportación.

**Invariante I12.** Una directiva de clase `DirectiveUnsupported` (p. ej. `#KODIPROP` con clave de licencia
DRM) nunca se exporta. Su presencia marca la entrada para clasificación: si la directiva implica protección
de contenido, el estado es `incompatible`, no `functional`.

**Invariante I13.** Si la URL de origen era absoluta, `URL == RawURL` byte a byte. Si era relativa,
`RawURL` conserva el valor original y `URL` contiene la dirección efectiva resuelta contra la base correcta.

**Invariante I14.** Una URL relativa se resuelve contra: la URL efectiva de la playlist tras redirecciones
si la playlist es remota, el directorio de la playlist si es local, o la URL del manifiesto padre si la
referencia está dentro de un manifiesto. Nunca contra la URL del canal ni contra el directorio de trabajo.

**Política de preservación.** Se re-exporta lo que el reproductor necesita para pedir el mismo recurso:
`#EXTVLCOPT:http-user-agent`, `#EXTVLCOPT:http-referrer`/`http-referer`, `#EXTHTTP` con cabeceras,
`#EXTGRP` y comentarios inocuos. No se re-exporta nada que descifre, autorice o evada controles: claves
DRM, tokens de licencia, `#KODIPROP` de descifrado, rutas a plugins del reproductor. Lo que no se exporta
se registra con nombre y clase, nunca con su valor.

**Directivas globales.** `Playlist.Header` y `Playlist.Trailer` se conservan y se re-emiten en su posición
original. Una directiva de transporte global (UA o Referer por defecto) se aplica a las entradas que no
declaran la suya, sin duplicar líneas. Si no puede determinarse que una directiva global de transporte se
aplica a todas las entradas, se conserva donde estaba y no se propaga.


## 4. Evidencia y advertencias

```go
type Evidence struct {
	Level  Level
	OK     bool
	Code   string // código estable y documentado, p.ej. "http.401", "hls.no_segments"
	Detail string // texto redactado, para el journal
	Dur    time.Duration
}

type WarningClass uint8

const (
	WarningPlayback WarningClass = iota + 1 // puede rebajar el estado a FUNCIONAL CON ADVERTENCIAS
	WarningMetadata                         // nunca altera el estado
)

type WarningCode string

type Warning struct {
	Code   WarningCode
	Class  WarningClass
	Level  Level
	Detail string // redactado
}
```

Los códigos concretos, sus clases y sus umbrales están en
[`02-estados-y-advertencias.md`](02-estados-y-advertencias.md) §4. Ese documento es la única fuente.

**Invariante I3.** Una `Warning` con `Class == WarningMetadata` no participa del cálculo de estado. El
clasificador no la lee; el journal la registra.

### 4.1 Avance de contenido (L5) sin ffprobe

`L4` prueba que el medio es decodificable. `L5` prueba que el contenido **avanza en el tiempo**. Son
evidencias distintas y D3 impide resolver la segunda volviendo a invocar ffprobe: ffprobe se ejecuta una
sola vez, en L4.

L5 se mide con parser propio sobre bytes de media ya obtenidos (segmentos descargados o lectura continua),
nunca sobre un `200` ni sobre metadatos de manifiesto:

```go
// Advance es la evidencia observable de L5. La produce el lector propio, no ffprobe.
type Advance struct {
	Units      int           // unidades de media observadas en orden (segmentos o lecturas)
	MediaStart time.Duration // primer timestamp de media observado (PTS/DTS/tfdt/timeline)
	MediaEnd   time.Duration // último timestamp de media observado
	Wall       time.Duration // duración de reloj de la medición
	Gaps       int           // discontinuidades no explicadas entre unidades consecutivas
	Continuous bool          // true si la fuente es un stream continuo sin segmentos
}

// AdvanceReader mide avance sobre media real. No es un Prober y no invoca ffprobe.
type AdvanceReader interface {
	Kind() Kind
	Measure(ctx context.Context, ch Channel, b Budget) (Advance, []Warning, error)
}
```

El lector traduce el resultado a una `Evidence` con `Level == LevelAdvance`: `OK: true` y
`Code: "advance.ok"` solo si se cumple la condición de éxito; en cualquier otro caso `OK: false` con
`advance.insufficient_window` o `advance.budget_exhausted`. `ProbeResult` (L4) nunca produce esa evidencia.

Condición de éxito de L5 (detalle normativo en doc 02 §1.1):

- Fuente segmentada: `Units >= validate.advance_min_units` (default 2), `MediaEnd-MediaStart >=
  validate.advance_min_media` (default 1 s) y `Gaps == 0`.
- Fuente continua: `Continuous == true`, `Wall >= validate.advance_window` y `MediaEnd-MediaStart >=
  validate.advance_min_media`.
- Cualquier otra combinación es evidencia insuficiente: el canal queda `indeterminate`, nunca
  `functional_with_warnings`.


## 5. Estado y veredicto

```go
type State uint8

const (
	StateFunctional State = iota + 1 // functional
	StateFunctionalWithWarnings      // functional_with_warnings
	StateUnstable                    // unstable
	StateUnavailable                 // unavailable
	StateAuthError                   // auth_error
	StateFormatError                 // format_error
	StateNetworkError                // network_error
	StateIncompatible                // incompatible
	StateIndeterminate               // indeterminate
)

type Verdict struct {
	Channel  Channel
	State    State
	Level    Level
	Evidence []Evidence
	Warnings []Warning // solo advertencias; las de tipo metadata también se registran
	Attempts int
	Err      *Error // nil si no hubo error terminal
}
```

Métodos requeridos: `State.String() string` devuelve el token en inglés (`functional`,
`functional_with_warnings`, …). Es el token que va al journal; las etiquetas en español son solo para el
usuario y viven en la capa de presentación.

**Invariante I4.** Los nueve estados existen una sola vez, en este enum. `State` es la única autoridad.

**Invariante I16.** `StateFunctional` y `StateFunctionalWithWarnings` exigen evidencia `LevelAdvance` con
`OK == true`. Un `Verdict` que no contiene esa evidencia no puede tener ninguno de esos dos estados; el
clasificador devuelve `StateIndeterminate`. L4 solo, por sí solo, nunca autoriza exportación.

`Verdict.Channel.Seq` transporta el orden de entrada. La publicación reordena por `Seq` antes de escribir
(I15), de modo que el orden de finalización de las goroutines no influye en el archivo.

## 6. Interfaces

```go
type Sink func(Channel) error

type ParseStats struct {
	Entries int
	Skipped int // líneas inválidas o incompletas, contadas y reportadas
}

// ParseOptions transporta la base de resolución (I13/I14) y el origen redactado.
// Detector clasifica por contenido: primeros bytes, cabeceras y nombre. No parsea ni valida red.
type Detector interface {
	Detect(head []byte, hdr http.Header, name string) Detection
}

type ParseOptions struct {
	Base   string // URL efectiva tras redirecciones, o ruta absoluta de la playlist local
	Source SourceID
}

type Parser interface {
	Parse(ctx context.Context, r io.Reader, opt ParseOptions, emit Sink) (ParseStats, error)
}

type FormatAdapter interface {
	Name() string
	Supports(d Detection) bool
	Decode(ctx context.Context, r io.Reader, opt ParseOptions, emit Sink) (ParseStats, error)
}

type FetchRequest struct {
	URL      string
	Headers  HTTPHeaders // UA, Referer y cabeceras de la entrada; nunca se registran sus valores
	MaxBytes int64
}

type FetchResponse struct {
	Status   int
	Header   http.Header
	Body     io.ReadCloser // limitado por MaxBytes
	FinalURL string        // tras redirecciones; base para resolver relativas
}

type Fetcher interface {
	Get(ctx context.Context, req FetchRequest) (*FetchResponse, error)
}

type Budget struct {
	MaxDuration time.Duration
	MaxBytes    int64
	Deadline    time.Time
}

type Track struct {
	Type  string // video | audio | subtitle | data
	Codec string
}

type ProbeResult struct {
	Level  Level    // L4 como máximo; este resultado no demuestra avance
	Tracks []Track
	Warnings []Warning
}

// ProbeRequest es la entrada de ffprobe: un archivo local ya obtenido por nuestro
// transporte (guarda SSRF, límites, redirecciones controladas). Nunca una URL: ffprobe
// no hace red. Refinamiento de Fase 2 sobre el contrato aprobado (ver 02 §1.2).
type ProbeRequest struct {
	File string
}

type Prober interface {
	Kind() Kind
	Probe(ctx context.Context, req ProbeRequest, b Budget) (ProbeResult, error)
}

type Policy interface {
	Classify(ev []Evidence, w []Warning, err *Error) (State, Level)
	Export(s State) bool
}

type Exporter interface {
	Ext() string
	Write(ctx context.Context, w io.Writer, chs []Channel) error
}

type Journal interface {
	Verdict(v Verdict) error
	Close() error
}

type Clock interface {
	Now() time.Time
}
```

`Clock` existe por determinismo: los tests inyectan tiempo fijo. Ningún paquete de dominio llama a
`time.Now()` directamente.

## 7. Errores

```go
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

type Error struct {
	Class     ErrorClass
	Op        string // operación: "fetch", "probe", "parse"…
	Code      string // detalle estable, p.ej. "http.429"
	Retryable bool
	Err       error
}
```

`Error` implementa `error` con `Unwrap()` hacia `Err`. El mapeo clase → estado final está en
[`02-estados-y-advertencias.md`](02-estados-y-advertencias.md) §3, no aquí: el error describe la causa, el
clasificador decide el estado.

## 8. Invariantes verificables

Cada invariante tiene una prueba concreta asociada. Sin prueba, no es invariante: es una intención.

| ID | Invariante | Prueba |
|---|---|---|
| I1 | URL absoluta byte a byte | `TestAbsoluteURLByteExact` compara `[]byte` del fixture contra el del parser |
| I2 | `RawEXTINF` y directivas íntegros | `TestRoundTripEXTINF`, `TestDirectiveRoundTrip` |
| I3 | Advertencias `metadata` no cambian estado | `TestMetadataWarningsDoNotAffectState` tabla con los 8 códigos |
| I4 | Un solo enum de estados | `TestStatesAreNine` + ausencia de literales de estado fuera del paquete |
| I5 | Publicación atómica | `TestPublishRejectsInvalidArtifact` con writer manipulado |
| I6 | ffprobe solo en L4 | `TestProberNotCalledBelowL4`, `TestAdvanceReaderDoesNotExecFFprobe` y `TestRetryAfterL4DoesNotReprobe` con espías |
| I7 | Journal sin URLs completas ni secretos | `TestJournalContainsNoFullURL`, `TestNoKnownSecretInAnyArtifact` |
| I8 | Orden de salida estable | `TestOutputOrderMatchesInput` con resultados que terminan en orden inverso |
| I9 | Cancelación acotada | `TestCancelStopsWithin2s` y sin artefacto publicado |
| I10 | Política de exportación | `TestExportPolicyMatrix` con los tres modos de D5 |
| I11 | Directivas de transporte preservadas | `TestPreservesEXTVLCOPT`, `TestEXTHTTPHeadersExported` |
| I12 | Directivas DRM nunca exportadas | `TestKODIPROPDrmNotExported` + estado `incompatible` |
| I13 | `RawURL`/`URL` correctos | `TestRawURLPreserved`, `TestRelativeURLResolved` |
| I14 | Base de resolución correcta | `TestRelativeAgainstPlaylist`, `TestNestedManifestBase`, `TestRedirectBaseUsed` |
| I15 | Reordenamiento por `Seq` | `TestReorderBufferRestoresInputOrder` |
| I16 | `functional*` exige L5 | `TestFunctionalRequiresAdvance`, `TestL4OnlyIsIndeterminate` |

## 9. Dirección de dependencias

```
cmd/iptvscan -> internal/app -> {source, detect, m3u, adapters, xtream, epg,
                                 transport, media, validate, classify, jobs,
                                 journal, atomicfile, apperr, urlutil, config}
todos -> contract (hoja: no importa ningún otro paquete del proyecto)
```

| Paquete | Puede importar | No puede importar |
|---|---|---|
| `contract` (este doc) | stdlib | cualquier otro paquete del proyecto |
| `classify` | `contract`, stdlib | `transport`, `media`, `journal`, `cli` |
| `validate` | `contract`, `media`, `transport` | `cli`, `config`, `journal` |
| `media` | `contract`, `urlutil`, stdlib | `classify`, `journal`, `cli` |
| `m3u`, `detect` | `contract`, stdlib | `transport`, `jobs`, `cli` |
| `cli` | `config`, `app`, stdlib | dominio interno directo |

Prueba: `TestDependencyDirection` recorre `go list -json ./...` y verifica los imports prohibidos. Una
violación rompe el build de tests, no una revisión manual.

## 10. Lo que este contrato no fija

- Nombres de ayudantes internos y estructura de archivos dentro de cada paquete.
- Texto exacto de los mensajes de log (sí está congelada la ausencia de secretos, I7).
- Valores de configuración: son configuración con defaults documentados (doc 03 §1), no contrato de tipos.
- Estrategia interna de un `Prober` concreto: solo se fija su resultado observable.
