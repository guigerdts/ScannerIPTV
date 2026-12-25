# 04 — Contrato del extractor de documentos

**ESTADO HISTÓRICO (Fase 1 Bis — diseño de contratos).** El extractor de descubrimiento sí existe
desde v0.5.0 (`internal/discovery/extract.go`) y está implementado y probado; las menciones a
«NO IMPLEMENTADO» o «documento futuro» describen el momento de diseño, no el estado actual. El
extractor de listas (`internal/m3u`, `internal/detect`) se reutiliza. Ver `README.md` y `SPEC.md` §31.

## 1. Responsabilidad

Recibir un documento ya descargado y acotado, decodificarlo, detectar su formato y producir referencias
y canales. **No** descarga, **no** valida canales, **no** decide exportación y **no** ejecuta contenido.

Entrada: `[]byte` (cuerpo acotado por el crawler), `content_type` declarado y URL efectiva (base).
Salida: `ExtractionResult{Kind, References, Channels, Charset, Warnings, State}`.

## 2. PR-02 — `golang.org/x/net/html`: **RESUELTO (adoptado, pendiente de ratificación de dependencia)**

| Criterio | Evidencia verificada | Fuente |
|---|---|---|
| Versión | `golang.org/x/net v0.65.0`, publicada 2026-12-09 | pkg.go.dev `golang.org/x/net@v0.65.0/html` |
| Licencia | **BSD-3-Clause**, marcada «Redistributable license» | misma página, ficha del módulo |
| `go.mod` válido | Sí, módulo taggeado | misma página |
| CGO | No usa CGO; paquete Go puro | API del paquete (sin directivas cgo) |
| ARM64 / Termux | Compatible: sin CGO y sin syscalls específicas | consecuencia de lo anterior |
| Adopción real | `html` importado por **12.900 módulos / 16.083 paquetes** | pkg.go.dev, «Imported by» |
| Tamaño | **No medido** en este entorno; se medirá al implementar (F2 bis) | — |

Decisión: **se adopta `html.Parse`** como único parser de documentos HTML del descubrimiento.
`NewTokenizer` queda disponible pero **no** se usa en la ruta principal (§3.2).

### 2.1 Restricciones documentadas del paquete

- `Parse` **rechaza HTML anidado a más de 512 elementos** (doc oficial). Se mapea a error tipado
  `format`, código `doc.depth_exceeded`; no aborta el run.
- La entrada se **asume UTF-8** (doc oficial de `Parse` y `NewTokenizer`). Por eso el paso de charset
  (§4) es obligatorio y va **antes** del parseo.
- Aviso de seguridad del paquete: si se toman decisiones de confianza sobre el árbol, hay que
  re-serializar. **No aplica** aquí: el extractor no toma decisiones de confianza; solo extrae URLs, y
  toda URL se revalida en el fetch (SSRF, esquema, origen).
- `Tokenizer.SetMaxBuf` + `ErrBufferExceeded` existen, pero **no** se usan en la ruta principal porque el
  documento ya viene acotado en bytes por el crawler. Quedan como segunda barrera si se habilita
  streaming (§3.2).

### 2.2 Por qué `Parse` y no `Tokenizer` en la ruta principal

`<base href>` debe aplicarse a **todas** las referencias relativas del documento, y el tokenizer es de una
sola pasada: al encontrar `<base>` no puede retroactivamente corregir enlaces ya emitidos. `Parse`
construye el árbol y permite resolver después. El coste de memoria queda acotado por:

- tamaño de documento ≤ 10 MiB (default propuesto),
- profundidad ≤ 512 (límite del paquete),
- referencias por documento ≤ 500.

`Tokenizer` se reserva para documentos que excedan el límite de árbol pero estén dentro del límite de
bytes, con la limitación explícita de que `<base>` posterior no se aplica. Esta variante **no** se
habilita en F2 bis sin medición.

## 3. PR-03 — Charset: **RESUELTO (adoptado, dependencia transitiva declarada)**

| Criterio | Evidencia verificada | Fuente |
|---|---|---|
| Paquete | `golang.org/x/net/html/charset`, mismo módulo v0.65.0 | pkg.go.dev |
| Licencia | BSD-3-Clause (heredada del módulo) | pkg.go.dev |
| API | `NewReader(r io.Reader, contentType string) (io.Reader, error)`, `DetermineEncoding(content []byte, contentType string) (encoding.Encoding, string, bool)`, `Lookup(label string)`, `NewReaderLabel(label string, input io.Reader)` | doc oficial del paquete |
| Dependencia transitiva | **`golang.org/x/text`**, porque la firma usa `encoding.Encoding` de `golang.org/x/text/encoding` | firma de `DetermineEncoding` |
| `x/text` | v0.45.0 disponible; misma familia oficial, misma licencia | `go list -m -versions golang.org/x/text` |
| Mapeo de etiquetas | Según WHATWG Encoding Standard (declarado en el doc del paquete) | doc oficial |

Decisión: **se adopta** `charset.NewReader` como envoltorio obligatorio antes de `html.Parse`.
Consecuencia contractual: la capa de descubrimiento introduce **dos módulos** (`x/net`, `x/text`), ambos
oficiales del proyecto Go, BSD-3, sin CGO, cubiertos por D1 (`F0A/10:19-20`). Ninguno se añade a
`go.mod` en esta fase.

### 3.1 Orden de determinación de charset (contrato)

1. BOM si existe (UTF-8, UTF-16LE/BE).
2. `Content-Type` declarado (`charset=`).
3. `<meta charset>` / `<meta http-equiv>` dentro de los primeros 1024 bytes (`DetermineEncoding`).
4. Fallback **UTF-8** con reemplazo U+FFFD y advertencia `extract.charset_unknown`.

Un charset desconocido **nunca** aborta el documento ni cambia el estado de la fuente: se registra la
advertencia y se continúa (coherente con `F0A/05:80`).

## 4. Detección de formato

El extractor **no** implementa un detector nuevo. Delega en lo existente:

| Formato | Detección | Decisión |
|---|---|---|
| M3U / M3U8 (lista) | `#EXTM3U` + estructura de entradas | Reutiliza `internal/detect`/`internal/m3u` |
| HLS master/media | ya implementado | Reutiliza `internal/adapters/hls` |
| DASH MPD | ya implementado | Reutiliza `internal/adapters/dash` |
| MPEG-TS | ya implementado | Reutiliza la detección por contenido |
| XMLTV | ya implementado | Reutiliza `internal/epg` |
| **W3U** | `w3u.Detect(head)` (`internal/adapters/w3u/w3u.go:46`) | **Reconocer y registrar; no extraer** |

Regla W3U: `CatalogExtractionState=unsupported_format`, `reason=parse_error` **no**; se usa el estado
propio y se registra `unsupported_format` con evidencia. No se genera ningún canal, no se asigna
`incompatible` y no se declara soporte. W3U es formato no soportado con motivo explícito (decisión
2026-12-16) y no condiciona el cierre.

La detección es **por contenido y estructura**, con la extensión como pista secundaria únicamente.

**Precisión v0.5.1 (F-02, 2026-12-25).** `#EXTM3U` es por sí solo señal de candidato M3U (confianza 0.85,
comparable con el umbral configurable `detect.min_confidence`), y la decisión lista válida/vacía/incompleta/
malformada se delega al parser M3U. HTML o JSON estructurado que contenga texto `#EXTM3U` no se clasifica
como M3U. El extractor distingue diagnósticos: `not_a_list` (contenido que no es lista), `header_only`
(`#EXTM3U` sin entradas), `empty_list`, `incomplete_entry` (`#EXTINF` sin URL), `size_exceeded` (truncado
por límite) y `parse_error`; todos mapean a clase `format` salvo `size_exceeded` (límite/truncamiento). Los
preámbulos largos y un `#EXTINF` situado más allá de `sniff_bytes` se detectan y extraen sin leer documentos
ilimitados.

## 5. Extracción de referencias

Atributos aceptados (lista cerrada; ampliarla es cambio de contrato):

| Contexto | Atributo | Uso |
|---|---|---|
| `<a>`, `<link>` | `href` | Referencia a documento/fuente |
| `<img>`, `<script>`, `<source>`, `<video>`, `<audio>` | `src` | Referencia embebida |
| `<source>` | `srcset` (solo la primera URL de cada candidato) | Referencia embebida |
| Texto | URL absoluta `http(s)://` en nodo de texto | Referencia literal, acotada |

Reglas:

1. Toda referencia se resuelve contra la base correcta: `<base href>` si existe; si no, la **URL efectiva
   tras redirecciones** del documento; si el documento es local, el directorio del archivo.
2. Una URL absoluta se conserva **byte a byte** (I1 de Fase 1 v1); solo se resuelven relativas.
3. Se descartan esquemas no `http(s)` (`javascript:`, `mailto:`, `data:`) con `scheme_not_allowed`.
4. Se deduplican por huella **dentro** del documento, conservando la primera aparición.
5. Máximo 500 referencias por documento; al exceder se trunca y se registra `size_exceeded`
   (truncamiento, no fallo).
6. Longitud máxima de URL aceptada: 8192 bytes; por encima, `size_exceeded` y descarte de la referencia.

## 6. Límites y errores

| Situación | Resultado | Código |
|---|---|---|
| Documento > `max_document_bytes` | No se extrae | `size_exceeded` |
| `Content-Type` no permitido | No se extrae | `content_type_not_allowed` |
| HTML no parseable | C=`parse_error` | `parse_error` |
| Anidamiento > 512 | C=`parse_error` | `doc.depth_exceeded` |
| Formato reconocido sin parser (W3U) | C=`unsupported_format` | `unsupported_format` |
| Charset desconocido | Continúa con UTF-8 | advertencia `extract.charset_unknown` |
| Referencias > 500 | Trunca | `size_exceeded` (advertencia) |

Ningún error del extractor detiene el run: se registra y se continúa con la siguiente tarea.

## 7. Seguridad

- No se ejecuta JavaScript ni se resuelven entidades externas.
- No se sigue ningún enlace durante la extracción: extraer ≠ descargar.
- Toda referencia extraída se valida **otra vez** en el fetch (esquema, host, rangos privados,
  redirecciones). El extractor no es una frontera de seguridad por sí mismo.
- Los nombres de archivo temporales derivan de la huella, nunca de la URL (`F0A/11:22`).

## 8. Pruebas contractuales (Nivel 1 y 3)

| ID | Caso | Esperado |
|---|---|---|
| T-EXT-01 | HTML bien formado con 3 `<a href>` | 3 referencias, orden de aparición |
| T-EXT-02 | HTML malformado (etiquetas sin cerrar) | Extrae lo posible; C=`extracted` o `empty`, sin pánico |
| T-EXT-03 | `<base href>` en `<head>` + relativas | Todas resueltas contra `base` |
| T-EXT-04 | Anidamiento 600 | `parse_error` / `doc.depth_exceeded` |
| T-EXT-05 | Latin-1 con `Content-Type: text/html; charset=iso-8859-1` | Texto correcto, sin U+FFFD |
| T-EXT-06 | Charset inventado | UTF-8 + advertencia, no aborta |
| T-EXT-07 | Documento W3U | C=`unsupported_format`, 0 canales |
| T-EXT-08 | M3U con 2 canales | Se delega a `m3u`; 2 canales identificados |
| T-EXT-09 | 600 referencias | 500 conservadas + truncamiento |
| T-EXT-10 | `javascript:` y `mailto:` | Descartadas con `scheme_not_allowed` |
| T-EXT-11 | URL de 9000 bytes | Descartada con `size_exceeded` |
| T-EXT-12 | Documento de 12 MiB | No se extrae; `size_exceeded` |
