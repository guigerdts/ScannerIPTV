# Fase 1 — Niveles, estados y advertencias

Documento normativo. Define qué prueba cada nivel, qué significa cada estado y qué advertencia puede o no
alterar el veredicto. Si algo aquí contradice `SPEC.md`, gana la especificación.

Revisión 2 (auditoría de Fase 1): `functional` y `functional_with_warnings` exigen **L5**; se elimina
`play.window_short`; se define cómo se mide el avance sin ffprobe; se añade la ruta de evidencia por tipo de
recurso (manifiesto vs. stream directo).

## 1. Escalera de evidencia L0–L5

Cada nivel prueba algo distinto. Alcanzar L1 no dice nada sobre la reproducción.

| Nivel | Qué prueba | Condición de éxito | Qué **no** prueba | Coste típico |
|---|---|---|---|---|
| L0 | Transporte | DNS resuelto y conexión TCP/TLS establecida dentro del timeout | Nada del contenido | 0,1–1 s |
| L1 | HTTP | Status interpretable; 2xx o redirección seguida hasta límite | Que el cuerpo sea un medio | 0,1–1 s |
| L2 | Estructura | El cuerpo parsea como lista, master HLS, media HLS, MPD, TS o XMLTV según detección | Que los recursos existan | < 50 ms |
| L3 | Recursos | Los recursos referenciados responden y tienen tamaño coherente | Que decodifiquen | 0,5–3 s |
| L4 | Decodificación | `ffprobe` reporta ≥ 1 pista de audio o video con códec reconocido | Que el contenido avance | ~0,24 s |
| L5 | Avance | El tiempo de media avanza sobre bytes reales, medido con parser propio durante la ventana | Que el canal sea estable durante horas | 3–12 s |

Reglas duras:

- **L4 exige L2/L3** cuando la fuente es un manifiesto. Si el manifiesto no se entiende, no se invoca
  ffprobe: se ahorra el coste y se evita un falso positivo por contenido cacheado.
- **L5 exige L4.** Sin pistas reconocidas no hay nada cuyo avance medir.
- **`functional` y `functional_with_warnings` exigen L5.** L4 solo, por sí solo, nunca autoriza exportar.
  Esta es la corrección de B1: detección de pistas no es reproducción sostenida.
- **La escalera se puede *detener* por presupuesto (→ `indeterminate`), nunca *saltar*.** No existe un
  atajo a L5.

### 1.1 Cómo se mide L5 (sin convertir ffprobe en sonda de red)

L5 no vuelve a invocar ffprobe: D3 lo reserva a L4. L5 mide avance sobre **bytes de media ya obtenidos**,
con el mismo parser de contenedor que usa L2/L3:

| Tipo de fuente | Evidencia de L5 |
|---|---|
| Playlist HLS de medios | ≥ 2 segmentos distintos en orden, timestamps (PTS/DTS o `tfdt`) monótonos, delta de media ≥ `advance_min_media`, sin huecos |
| Manifiesto HLS maestro | Se selecciona una variante y se aplica la regla anterior a su media playlist |
| Manifiesto DASH | ≥ 2 segmentos consecutivos de la `Representation` elegida; tiempo de `SegmentTimeline`/`tfdt` monótono |
| Stream directo MPEG-TS / fMP4 | Lectura continua durante `advance_window`; PTS/DTS de PES o `tfdt` con delta ≥ `advance_min_media` |
| XMLTV | No aplica: no es un canal y nunca llega a L4/L5 |

Reglas de medición:

- La ventana efectiva es `max(advance_window, 2 × EXT-X-TARGETDURATION)`, acotada por
  `advance_window_max` (default 20 s). Si el tope impide observar la evidencia mínima, el resultado es
  `indeterminate` con código `advance.insufficient_window`, **no** una advertencia.
- Un solo segmento no demuestra avance: prueba que hay contenido, no que el tiempo avance.
- El delta de media se mide entre el primer y el último timestamp observados, no por el tamaño descargado.
- Una discontinuidad **declarada** por el manifiesto (`EXT-X-DISCONTINUITY`) o por el contenedor no cuenta
  como gap; una discontinuidad no explicada sí cuenta y, por sí sola, impide el éxito de L5.
- Un `200` con bytes que no parsean no aporta evidencia de L5.

### 1.2 Ruta de evidencia por tipo de recurso

La dependencia L2/L3 → L4 no es rígida para todos los tipos. Se particulariza así:

| Recurso | L2 | L3 | L4 | L5 |
|---|---|---|---|---|
| Lista M3U | Parseo de la lista | No aplica (cada canal sigue su propia ruta) | Por canal | Por canal |
| HLS maestro | Variantes listadas | Media playlist de la variante elegida accesible | ffprobe sobre el primer segmento de la variante (+`#EXT-X-MAP` si se declara) | Segmentos de esa variante |
| HLS medios | Segmentos listados | ≥ 2 segmentos accesibles | ffprobe sobre el primer segmento ya descargado (+`#EXT-X-MAP` si se declara) | ≥ 2 segmentos con timestamps monótonos |
| DASH | MPD válido, `Representation` elegida | Segmento inicial accesible | ffprobe sobre init+primer segmento ya descargados | ≥ 2 segmentos con timeline monótona |
| Stream directo | Sniff de contenedor por bytes (TS `0x47`, `ftyp`, etc.) | Lectura sostenida con tamaño coherente | ffprobe sobre un prefijo local acotado (256 KiB) | Lectura continua con PTS/tfdt avanzando |

**Refinamiento de Fase 2 (ffprobe sin red).** `ffprobe` recibe siempre **bytes locales** obtenidos por
nuestro propio transporte, nunca una URL. Es la barrera que impide que un manifiesto dirija al proceso
externo hacia un destino interno, siga redirecciones por su cuenta o pida recursos secundarios: la guarda
SSRF, el tope de redirecciones y los límites de bytes se aplican una sola vez, en nuestro cliente. Un
contenedor mayor que el prefijo y sin pistas dentro de él queda `indeterminate`, nunca `format_error`: leer
poco no demuestra que el formato sea inválido.
| XMLTV | Parseo de guía | No aplica | No aplica | No aplica |

Un stream directo **no se clasifica inválido por carecer de manifiesto**: su L2 es el reconocimiento de
contenedor, no la ausencia de un `.m3u8`. Un MPD válido, en cambio, **no autoriza** estado funcional: solo
habilita L3.

## 2. Los nueve estados

| Token | Etiqueta | Definición operativa | ¿Se exporta por defecto? |
|---|---|---|---|
| `functional` | FUNCIONAL | Alcanzó **L5** con multimedia válido y sin advertencias de clase `playback` | Sí |
| `functional_with_warnings` | FUNCIONAL CON ADVERTENCIAS | Alcanzó **L5** con ≥ 1 advertencia `playback`; ninguna incidencia impide reproducir | Solo con `--include-warnings` |
| `unstable` | INESTABLE | Alcanzó L5 y dejó de funcionar dentro de la ventana de estabilidad, o la continuidad cae bajo el umbral | No |
| `unavailable` | NO DISPONIBLE | Inaccesible de forma persistente tras agotar la política de reintentos (404/410 sostenidos) | No |
| `auth_error` | ERROR DE AUTENTICACIÓN | 401/403, o credenciales Xtream rechazadas. No se reintenta | No |
| `format_error` | ERROR DE FORMATO | Respuesta no interpretable: HTML, cuerpo vacío, manifiesto roto, esquema inválido | No |
| `network_error` | ERROR DE RED | DNS, conexión, TLS o timeout agotados los reintentos | No |
| `incompatible` | NO COMPATIBLE | Formato o protección fuera del perfil soportado: DRM, esquema prohibido, contenedor no soportado | No |
| `indeterminate` | INDETERMINADO | Evidencia insuficiente: presupuesto agotado, ffprobe ausente, ventana incompleta, menos de la evidencia mínima de L5 | No |

`FUNCIONAL` significa "reproduce ahora, con este contenido, en esta ventana", no "reproducirá siempre". La
revalidación (§5) existe por eso.

## 3. Mapeo evidencia → estado

Precedencia estricta: **la primera regla que aplica gana**. El orden importa y está congelado.

| # | Condición | Estado |
|---|---|---|
| 1 | DRM declarado (`ContentProtection`, `#KODIPROP` de licencia), esquema no `http(s)`, o contenedor fuera del perfil | `incompatible` |
| 2 | 401/403 (incluye credenciales Xtream) | `auth_error` |
| 3 | Cuerpo no interpretable como ninguno de los `Kind` admitidos | `format_error` |
| 4 | DNS/connect/TLS/timeout agotados los reintentos | `network_error` |
| 5 | 404/410 persistentes | `unavailable` |
| 6 | Alcanzó L5 y falló después dentro de `validate.stability_window` | `unstable` |
| 7 | No se alcanzó L5 con la evidencia mínima (presupuesto, ffprobe ausente, ventana insuficiente) | `indeterminate` |
| 8 | L5 correcto con ≥ 1 advertencia `playback` | `functional_with_warnings` |
| 9 | L5 correcto sin advertencias `playback` | `functional` |

Notas de frontera:

- Un `200` con HTML es `format_error` (regla 3), no `functional` ni `network_error`.
- Un `404` no se reintenta: es permanente. Si afecta a una sola variante y otra alcanza L5, el canal es
  `functional_with_warnings`; el canal entero solo es `unavailable` si no queda ninguna ruta sana.
- Un timeout aislado seguido de éxito es `functional`: el reintento resolvió el problema (R8).
- La ausencia de pistas **declaradas por un manifiesto** no es lo mismo que un contenedor sin pistas: lo
  primero puede ser advertencia `play.track_missing`, lo segundo es `format_error`.
- L4 con pistas y L5 sin evidencia suficiente es `indeterminate`, **nunca** `functional_with_warnings`.
- `indeterminate` nunca se presenta como funcional, ni con `--include-warnings`, ni con `--strict`.

## 4. Clasificación de advertencias (canonical)

Esta sección es la fuente única. El resto de los documentos referencia estos códigos; no los redefine.

### 4.1 Clase `playback` — sí afecta la reproducción

Solo estas pueden rebajar un canal **que ya alcanzó L5** a `functional_with_warnings`.

| Código | Condición medible | Nivel | Default del umbral |
|---|---|---|---|
| `play.variant_degraded` | Master con ≥ 2 variantes; la variante validada llega a L5 y al menos otra falla en L2/L3 | L5 | — |
| `play.segment_retry_recovered` | ≥ 1 segmento falló de forma transitoria (nunca 404/410) y se obtuvo en un reintento dentro del límite | L3 | `retry.max_attempts = 3` |
| `play.track_missing` | El manifiesto declara N ≥ 2 pistas; decodifica ≥ 1, pero no todas | L4 | — |
| `play.timestamp_discontinuity` | Discontinuidad declarada (`EXT-X-DISCONTINUITY` o salto de timeline marcado), con avance medible después del salto | L5 | — |
| `play.bitrate_deviation` | Bitrate medido < 50 % o > 200 % del declarado (`BANDWIDTH` HLS / `@bandwidth` DASH) | L4 | 50 % / 200 % |
| `play.live_edge_short` | Playlist en vivo con menos de 3 × `EXT-X-TARGETDURATION` de contenido disponible, pero aún con ≥ `advance_min_units` segmentos | L2 | 3 × target |
| `play.decode_errors_low` | En la invocación única de L4 sobre archivo local, alguna pista A/V con `F_t > 0`, `U_t ≥ validate.decode_min_packets` y `0 < E_t/U_t ≤ validate.decode_error_ratio`, sin pista con ratio alto ni muestra insuficiente con déficits, y L5 avanza | L4 | `validate.decode_error_ratio = 0.05`; `validate.decode_min_packets = 10`; `validate.decode_sample_packets = 200` |
| `play.slow_start` | TTFB del intento HTTP(S) exitoso que entrega el primer byte del cuerpo del recurso de entrada, medido en la lectura acotada de entrada, supera `validate.slow_start_threshold` dentro de su plazo de lectura, y el canal alcanza L5 | L1 | `validate.slow_start_threshold = 5s` |
| `play.track_unobserved` | En la invocación única de L4 sobre archivo local, una pista A/V presente en `streams` tiene `F_t = 0` frames con timestamp numérico en la muestra, sin otra pista con ratio alto, muestra insuficiente con déficits o salida truncada que abra un bloqueo de L4 | L4 | `validate.decode_sample_packets = 200`; `validate.decode_min_packets = 10` |

**Medición de `play.slow_start`.** El TTFB se mide del intento de obtención HTTP(S) exitoso que
entrega el primer byte del cuerpo del recurso de entrada del canal (manifiesto inicial o stream
directo), en la lectura acotada de entrada con la que se detecta el contenido, desde el inicio
del intento, antes de DNS/conexión/TLS, hasta el primer byte del cuerpo de la respuesta 2xx
final de ese intento, incluidas las redirecciones internas del intento. No incluye intentos
fallidos previos, backoff ni descargas posteriores (variante, media playlist, init, segmentos o
prefijo de L4). Si la lectura acotada se truncó y el manifiesto se relee completo, esa segunda
lectura no actualiza el TTFB. `TTFB = 0` significa no observado y no emite advertencia.

La secuencia de sniff está acotada por un único contexto con
`transport.read_timeout` y, además, por `retry.total_timeout`; el presupuesto máximo de la
secuencia completa es `min(transport.read_timeout, retry.total_timeout)`, no el plazo residual
de cada intento. Cada intento dispone del plazo residual que quede en ese contexto después de
reintentos y backoff. `validate.slow_start_threshold` debe ser positivo y menor que ese
presupuesto máximo. La advertencia exige `TTFB > validate.slow_start_threshold`, éxito del
intento dentro de su contexto efectivo y que el canal alcance L5; un timeout, un error de red
o un intento agotado conserva el estado de error correspondiente y no emite la advertencia.

**Medición de `play.decode_errors_low`.** Se mide en la misma y única invocación de ffprobe de
L4, siempre sobre un archivo local y con `-protocol_whitelist file`. ffprobe usa `-err_detect
explode`, `-show_streams -show_packets -show_frames`, `-print_format json` y una ventana
acotada por `validate.decode_sample_packets`. `stderr` se acota a 4 KiB, se conserva como máximo
ese prefijo y se descarta: nunca se interpreta. `stdout` se acota por
`limits.probe_output_bytes`; su exceso se detecta y produce el resultado tipado
`ProbeResult.OutputTruncated`, sin `format_error`.

Por cada pista A/V declarada en `streams`, `U_t` son los paquetes con `pts_time` numérico y sin
flag `D`; `F_raw,t` son los frames con timestamp numérico y `F_t` es `F_raw,t` menos un frame
por cada paquete con flag `D` y PTS numérico, retirado uno a uno con tolerancia de 1 ms antes
del emparejamiento; los frames de paquetes excluidos no se usan para emparejar paquetes
computables. `E_t` se calcula emparejando los paquetes computables y los frames restantes por
multiplicidad, uno a uno, con tolerancia de 1 ms, y contando paquetes sin frame propio; los
frames sobrantes se descartan y no compensan déficits. `r_t = E_t/U_t`; no hay ratio global que
sume pistas. Toda pista con `F_t = 0` se excluye del ratio y recibe `play.track_unobserved`
(advertencia `playback`, nivel L4), incluidas las de stream directo; no se la declara limpia,
salvo que otra pista evaluada abra un bloqueo de L4 (ratio alto, muestra insuficiente con
déficits o salida truncada), que prevalece. `play.track_missing` conserva su semántica y
emisión existentes para la pista declarada en un maestro HLS que no aparece en la evidencia de
L4; no se reutiliza para `F_t = 0` en `streams`. `validate.decode_min_packets = 10` se justifica
con la sensibilidad N=10/20/50/100 de §2.2.3: con `U_t = 10` un único paquete fallido da
`0.10 > 0.05`, con `U_t = 20` da `0.05` (ratio bajo) y los controles limpios mantienen
`E_t = 0`; `validate.decode_error_ratio` permanece en `0.05`. Si una pista con frames tiene
`U_t < validate.decode_min_packets` y `E_t > 0`, se registra
`probe.decode_sample_insufficient` y el canal no alcanza L5; si `E_t = 0` no se evalúa para
advertencia. Con `U_t ≥ min`: `E_t = 0` está limpia; `0 < r_t ≤ validate.decode_error_ratio`
aporta `play.decode_errors_low` (clase playback, nivel L4) si no hay una pista peor; y
`r_t > validate.decode_error_ratio` produce `probe.decode_errors_high`, L4 no concede evidencia
de decodificación, el canal no alcanza L5 y queda `indeterminate` (regla 7). El estado solo pasa
a `functional_with_warnings` si el canal alcanza L5. Un JSON válido sin `packets_and_frames` ni
`packets`/`frames` registra `probe.decode_metric_unavailable`, no infiere ausencia de errores y
conserva el criterio de pistas de L4. `-err_detect explode` no garantiza detectar todos los
errores y `E = 0` solo significa ausencia de déficits observados en la muestra.

**Código eliminado: `play.window_short`.** Su definición anterior ("L5 validó menos de la ventana pero
avanzó") contradecía la regla de que una advertencia solo describe algo que funciona con una imperfección
medida. Una ventana que no alcanza la evidencia mínima no demuestra avance: es `indeterminate` con
`advance.insufficient_window` o `advance.budget_exhausted`. Se elimina el código y todas sus referencias;
no se conserva por compatibilidad documental.

### 4.2 Clase `metadata` — no afecta la reproducción

Se registran en el journal y en el resumen. **Nunca** cambian el estado. Un canal `functional` con las ocho
advertencias de esta tabla sigue siendo `functional` y se exporta por defecto.

| Código | Condición | Qué NO significa |
|---|---|---|
| `meta.no_logo` | No hay `tvg-logo`, o está vacío | No es un problema de reproducción |
| `meta.no_epg_match` | `tvg-id` sin coincidencia en la guía, o no hay guía | No afecta la reproducción |
| `meta.no_group` | No hay `group-title` | No afecta la reproducción |
| `meta.no_tvg_name` | No hay `tvg-name` | No afecta la reproducción |
| `meta.duplicate_name` | Nombre repetido entre entradas | No implica URL repetida |
| `meta.name_mismatch` | `tvg-name` difiere del nombre visible | No afecta la reproducción |
| `meta.unusual_extension` | Extensión ausente o incoherente con el contenido detectado | Es solo un indicio; la detección va por contenido |
| `meta.duplicate_url` | La misma URL efectiva, las mismas cabeceras y el mismo `tvg-id` aparecen en más de una entrada | Solo ese triple exacto se deduplica (se conserva el primero por `Seq`); nombre igual no es duplicado |

### 4.3 Regla de frontera

Si una incidencia **impide** decodificar o impide demostrar avance, no es advertencia: es estado
(`format_error`, `incompatible`, `indeterminate`, `network_error`). Una advertencia describe algo que
funciona con una imperfección medida.

## 5. Revalidación

`SPEC.md` §8 exige revalidar según la ventana de estabilidad. La revalidación **vuelve a medir L5**, no
vuelve a invocar ffprobe: D3 fija una sola invocación de ffprobe por canal y la revalidación no puede
romper esa regla.

- Solo se revalida una vez por canal, y solo si el primer veredicto fue `functional`,
  `functional_with_warnings` o `unstable`.
- La revalidación toma una ventana nueva de `validate.stability_window` sobre el mismo recurso y mide
  avance con `AdvanceReader`. Si necesita volver a pedir segmentos, los pide; no ejecuta ffprobe otra vez.
- `functional`/`functional_with_warnings` → `functional` si la segunda ventana alcanza L5 sin advertencias
  `playback`; si conserva advertencias, `functional_with_warnings`.
- `functional`/`functional_with_warnings` → `unstable` si la segunda ventana no alcanza L5 por fallo del
  recurso una vez que el primero sí lo hizo.
- `unstable` → `functional` o `functional_with_warnings` si la segunda ventana alcanza L5; nunca se
  conserva `unstable` por inercia.
- Si la segunda ventana no alcanza la evidencia mínima por presupuesto, el estado final es `indeterminate`
  con `advance.budget_exhausted`; no se conserva el veredicto anterior.
- El journal conserva ambas observaciones.
- La revalidación no puede convertir un estado fallido en funcional: eso sería reintentar hasta acertar.

## 6. Matriz de exportación (D5 ratificada)

| Estado | Sin flags | `--include-warnings` | `--strict` |
|---|---|---|---|
| `functional` | ✅ | ✅ | ✅ |
| `functional_with_warnings` | ❌ | ✅ | ❌ |
| `unstable` | ❌ | ❌ | ❌ |
| `unavailable` | ❌ | ❌ | ❌ |
| `auth_error` | ❌ | ❌ | ❌ |
| `format_error` | ❌ | ❌ | ❌ |
| `network_error` | ❌ | ❌ | ❌ |
| `incompatible` | ❌ | ❌ | ❌ |
| `indeterminate` | ❌ | ❌ | ❌ |

`--strict` existe para anular `export.include_warnings: true` de un archivo de configuración. Sin archivo de
configuración es idéntico al comportamiento por defecto; con `--include-warnings` es un error de uso
(salida `2`).

## 7. Criterio de prueba por advertencia

Cada código necesita una prueba que lo produzca de forma determinista. Sin eso, el código no existe.

| Código | Fixture o escenario | Aserción |
|---|---|---|
| `play.variant_degraded` | Master con 2 variantes; una sirve 404 en su media playlist | `functional_with_warnings` y el código presente |
| `play.segment_retry_recovered` | Servidor que falla 1 vez el primer segmento y luego lo sirve | `functional_with_warnings` |
| `play.track_missing` | Master declara audio+video; media solo sirve video | `functional_with_warnings` |
| `play.timestamp_discontinuity` | TS con `EXT-X-DISCONTINUITY` declarada entre dos segmentos | `functional_with_warnings` |
| `play.bitrate_deviation` | Playlist declara `BANDWIDTH` 10× el real | `functional_with_warnings` |
| `play.live_edge_short` | Playlist en vivo con 2 segmentos cuando el target exigiría 3 | `functional_with_warnings` |
| `play.decode_errors_low` | TS local con pista A/V con `F_t > 0`, `U_t ≥ validate.decode_min_packets` (p. ej. 200 paquetes), corrupción leve determinista en un paquete no clave que con `-err_detect explode` produce `0 < E_t/U_t ≤ validate.decode_error_ratio`, sin pista con ratio alto, y stream apto para L5 | `functional_with_warnings` y `play.decode_errors_low` presente; control limpio: `functional` sin la advertencia |
| `play.slow_start` | Servidor local que retrasa el primer byte del cuerpo por encima de `validate.slow_start_threshold` configurado para la prueba (p. ej. umbral `100ms`, retardo `300ms`) y luego sirve un stream válido | `functional_with_warnings` y `play.slow_start` presente; control con retardo menor al umbral: `functional` sin la advertencia |
| `play.track_unobserved` | Stream directo o de manifiesto con pista A/V declarada en `streams` y `F_t = 0` en la muestra, sin bloqueo de L4 que prevalezca | `functional_with_warnings` con `play.track_unobserved` si L5 avanza; `indeterminate` si no; nunca `play.decode_errors_low` |
| `meta.*` (los 8) | Fixture con esos metadatos ausentes o incoherentes | Estado `functional`, códigos solo en el journal |

Pruebas de conjunto obligatorias:

- `TestMetadataWarningsDoNotAffectState` recorre los ocho códigos `meta.*` y verifica que el estado no
  cambia y que el canal se exporta por defecto.
- `TestFunctionalRequiresAdvance` verifica que L4 sin L5 produce `indeterminate`.
- `TestWindowShortRemoved` verifica que ninguna referencia a `play.window_short` sobrevive en el código ni
  en la salida del journal.

Casos obligatorios adicionales de la métrica de decodificación (DEF-03):

- Caso por pista con audio limpio abundante y video con `r_video > validate.decode_error_ratio`:
  `probe.decode_errors_high`, `indeterminate`, nunca diluido por el audio.
- Caso con PTS duplicados y un frame faltante en uno de los PTS repetidos: dos paquetes con el
  mismo PTS y un solo frame dan `E_t = 1`; con dos frames `E_t = 0`; el control sin corrupción
  da `E_t = 0`.
- Caso con PTS reordenados: paquetes y frames en orden no monotónico se ordenan antes del
  emparejamiento; un frame faltante sigue produciendo `E_t = 1` y sin faltantes `E_t = 0`.
- Caso con frames adicionales: frames sin paquete correspondiente se descartan como sobrantes
  y no reducen `E_t`; dos paquetes sin frame con frames en otros instantes dan `E_t = 2`.
- Caso con paquete computable sin frame: cada paquete computable sin pareja incrementa `E_t`
  aunque haya frames sobrantes en otro instante.
- Caso con paquete con flag `D` (p. ej. `Skip Samples` de fMP4): el paquete se excluye de
  `U_t`; su frame se retira de `F_raw,t` antes del emparejamiento. Si un paquete `D` y su frame
  conviven con un paquete computable sin frame propio y solo hay un frame, el frame se retira
  para el `D` y el computable queda con `E_t = 1`; si el `D` no tiene frame, no afecta a `F_t`
  ni cuenta error. Un paquete `D` y su frame con control sin otros paquetes dan `E_t = 0`, sin
  advertencia.
- Casos de propagación de ratio alto en directo completo, directo truncado, HLS y DASH:
  `indeterminate`, sin L5 y sin `format_error`.
- Caso con `U_t < validate.decode_min_packets` y `E_t > 0`: `probe.decode_sample_insufficient`,
  sin advertencia baja y sin L5; caso con `U_t < min` y `E_t = 0`: no contamina a otras pistas.
- Caso con pista A/V directa o de manifiesto sin frames (`F_t = 0`): `play.track_unobserved` y
  nunca `play.decode_errors_low`; si L5 avanza, `functional_with_warnings`. Con una pista que
  abre bloqueo de L4 (ratio alto, muestra insuficiente o salida truncada), prevalece el bloqueo
  y no se emite `play.track_unobserved`. `play.track_missing` conserva su emisión en maestros
  HLS sin duplicarse.
- Casos de `stderr > 4 KiB` y de salida `stdout` que excede el tope: no `format_error`; el
  segundo da `probe.output_truncated` e `indeterminate`.
- Casos de JSON con `packets_and_frames`, con `packets`/`frames` separados y con estructura no
  reconocida (`probe.decode_metric_unavailable`, sin inventar `E = 0`).
- Caso documental de falso negativo conocido de `-err_detect explode` (`E = 0` con `stderr`
  no vacío), sin interpretar `stderr`.
