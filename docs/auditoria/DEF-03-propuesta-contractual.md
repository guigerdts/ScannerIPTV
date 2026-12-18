# DEF-03 — Propuesta contractual revisada (correcciones B1–B4, O1–O5 y ajustes finales)

Estado: **propuesta revisada pendiente de aprobación del owner**. La versión anterior fue
**RECHAZADA** en `docs/auditoria/DEF-03-revision-tecnica.md`; esta revisión corrige B1–B4 y
resuelve O1–O5 sin implementar todavía ningún cambio.

No se ha modificado el contrato normativo (`docs/fase-1/02`, `docs/fase-1/03`), ni
`internal/contract`, `internal/config`, el transporte, el prober, el validador ni los cuatro
productores ya implementados. No hay commit ni push. Este documento es el único archivo
actualizado en esta fase.

Esta propuesta cubre los dos códigos sin productor `play.slow_start` y
`play.decode_errors_low`, y propone un código independiente nuevo, `play.track_unobserved`,
para no reutilizar `play.track_missing` con una semántica distinta. Los cuatro productores ya
implementados y probados
(`play.variant_degraded`, `play.segment_retry_recovered`, `play.live_edge_short`,
`play.bitrate_deviation`) no se alteran, ni tampoco D5, L5, la barrera SSRF, el transporte ni
los hallazgos DEF-01/DEF-02/DEF-04 previamente cerrados.

## 1. `play.slow_start` — propuesta revisada

### 1.1 Limitaciones actuales

- `contract.FetchResponse` no expone el tiempo hasta el primer byte. `get` y `getSniff`
  consumen el cuerpo dentro del intento de `RetryPolicy.Do`; el único tiempo observable hoy es
  el de la descarga completa o hasta `sniff_bytes`, no el TTFB.
- El intento de entrada se mide en `getSniff`, que corre bajo un único contexto acotado por
  `transport.read_timeout` (default `10s`). Ese contexto cubre **toda la secuencia de sniff**,
  incluidos reintentos y backoff; además `RetryPolicy.Do` aplica `retry.total_timeout` sobre el
  contexto recibido. Por tanto el presupuesto de la secuencia completa es
  `min(transport.read_timeout, retry.total_timeout)` (con los defaults, `10s`), y cada intento
  dispone únicamente del plazo residual que quede en ese contexto.
- `config.Validation` no tiene umbral de aviso. Fijar `5 s` como constante contradice la regla
  del proyecto: los umbrales de clasificación son configuración con defaults documentados.
- La condición actual de §4.1 ("primer byte o primer segmento") es ambigua: no dice qué
  petición, qué intento, desde cuándo ni hasta qué byte se mide.

### 1.2 Definición exacta propuesta

- **Recurso y petición:** el intento HTTP(S) exitoso que entrega el primer byte del cuerpo del
  recurso de entrada del canal: la URL de la entrada (para HLS/DASH, el manifiesto inicial; para
  stream directo, el propio stream). No se miden variantes, playlists de medios, init,
  segmentos ni el prefijo de L4.
- **Punto de captura:** la medición se toma en `getSniff`, sobre el intento exitoso que
  alimenta la detección y la evidencia L1. Si el sniff se truncó y el manifiesto se relee
  completo con `v.get`, esa segunda lectura no actualiza el TTFB ni la advertencia.
- **Intervalo `TTFB`:** desde el inicio del intento de obtención (entrada de `Get`/`GetDetailed`,
  antes de DNS/conexión/TLS) hasta el primer byte del cuerpo de la respuesta 2xx final de ese
  intento. Incluye las redirecciones internas de ese intento y el tiempo hasta que la primera
  lectura del cuerpo devuelve `n > 0` bytes.
- **Por intento:** no incluye intentos fallidos previos, backoff ni esperas entre reintentos. El
  valor es el del intento exitoso que realmente entregó el cuerpo; un reintento exitoso no suma
  el tiempo de los intentos fallidos, y un intento fallido que alcanzó a leer bytes no aporta
  ningún valor. `getSniff` conserva únicamente el `FirstByte` de la respuesta exitosa que
  devuelve su `retry.Do`.
- **Valor no observado:** `TTFB = 0` cuando no hay primer byte (ruta local, `prefetch://`, cuerpo
  vacío o intento fallido). Sin TTFB observado no se emite advertencia.
- **Umbral:** `validate.slow_start_threshold` (`Duration`, JSON `slow_start_threshold`, default
  `5s`, validación `> 0` y `< min(transport.read_timeout, retry.total_timeout)`; con los
  defaults, menor que `10s`).
- **Presupuesto efectivo:** `min(transport.read_timeout, retry.total_timeout)` es el techo del
  presupuesto de la secuencia de sniff, no el plazo garantizado de cada intento. Cada intento
  exitoso dispone del plazo residual de `sniffCtx`/`RetryPolicy.Do`, que puede ser menor tras
  reintentos y backoff. La condición de emisión exige que el intento haya observado el primer
  byte y haya terminado dentro de ese contexto; un timeout, un fallo de red o un intento
  agotado conserva el estado de error/indeterminado de las reglas 3, 4 y 7 de §3 y nunca se
  convierte en `functional_with_warnings` por esta advertencia.
- **Condición de emisión:** se emite `play.slow_start` (clase `playback`, nivel L1) si y solo si
  hay TTFB observado del intento exitoso de `getSniff`, `TTFB > validate.slow_start_threshold`,
  el intento terminó con éxito dentro de su contexto efectivo y el canal alcanza L5. Si el
  canal no alcanza L5, no se incorpora la advertencia al resultado final.

### 1.3 Cambios exactos propuestos

**`docs/fase-1/02` §4.1 — reemplazo de la fila:**

```markdown
| `play.slow_start` | TTFB del intento HTTP(S) exitoso que entrega el primer byte del cuerpo del recurso de entrada, medido en la lectura acotada de entrada, supera `validate.slow_start_threshold` dentro de su plazo de lectura, y el canal alcanza L5 | L1 | `validate.slow_start_threshold = 5s` |
```

**`docs/fase-1/02` §4.1 — notas normativas a añadir debajo de la tabla:**

```markdown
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
```

**`docs/fase-1/02` §7 — reemplazo de la fila:**

```markdown
| `play.slow_start` | Servidor local que retrasa el primer byte del cuerpo por encima de `validate.slow_start_threshold` configurado para la prueba (p. ej. umbral `100ms`, retardo `300ms`) y luego sirve un stream válido | `functional_with_warnings` y `play.slow_start` presente; control con retardo menor al umbral: `functional` sin la advertencia |
```

**`docs/fase-1/03` §1 — configuración y ejemplo JSON:**

- Añadir a la tabla de rangos:

```markdown
| `validate.slow_start_threshold` | duración | `5s` | `> 0` y `< min(transport.read_timeout, retry.total_timeout)` | error |
```

- Añadir `"slow_start_threshold": "5s"` al objeto `validate` del ejemplo JSON.
- Explicar que el TTFB se mide por intento según doc 02 §4.1, que el presupuesto de la
  secuencia de sniff es compartido por reintentos/backoff y que un timeout no emite la
  advertencia.

**Contrato e implementación (solo tras aprobación):**

- `internal/contract/contract.go`: añadir `FirstByte time.Duration` a `FetchResponse`, con
  comentario de que es el TTFB del intento de obtención que entregó el primer byte del cuerpo y
  que `0` significa no observado.
- `internal/transport/transport.go`: registrar el inicio del intento en `Get`/`GetDetailed`;
  envolver el cuerpo con un observador que fije `FetchResponse.FirstByte` en la primera lectura
  con `n > 0` bytes. El observador no cambia bytes, errores, `CheckRedirect`, cabeceras, SSRF ni
  timeouts; las respuestas no 2xx y las rutas sin cuerpo dejan `FirstByte = 0`.
- `internal/app/validator.go`: `getSniff` conserva el `FirstByte` de la respuesta exitosa que
  devuelve su `retry.Do` (el intento que alimenta la detección/L1) y lo emite como advertencia
  L1 cuando corresponde; la relectura completa con `v.get` no lo actualiza. Los reintentos
  fallidos, backoff, recursos posteriores, rutas locales y `prefetch://` no aportan valor. La
  advertencia solo se incorpora si el canal alcanza L5.
- Pruebas: `TestPlaySlowStart` con servidor local de retardo configurable (umbral de prueba
  pequeño) y casos control por debajo del umbral, timeout/error de red, ruta local,
  `prefetch://`, reintento exitoso con backoff y presupuesto compartido; verificar
  `functional_with_warnings` solo en el caso exitoso lento con L5.

### 1.4 Justificación y limitaciones

- El TTFB es lo que observa el usuario antes de recibir contenido; medir el primer byte del
  cuerpo cubre tanto la demora de cabeceras como la del cuerpo (la demora de cabeceras ya la
  acota `ResponseHeaderTimeout`, pero no se distinguía de una respuesta lenta de cuerpo).
- Medir por intento evita confundir backoff o un fallo previo con arranque lento y mantiene
  separada la semántica de `play.segment_retry_recovered`.
- Exigir éxito del intento y L5 impide convertir un timeout, un `network_error` o un
  `indeterminate` en `functional_with_warnings`; la regla 8 de §3 solo rebaja un canal que ya
  alcanzó L5.
- El umbral configurable respeta la regla de umbrales configurables con default documentado; el
  límite `< min(transport.read_timeout, retry.total_timeout)` usa el presupuesto máximo de la
  secuencia de sniff y evita umbrales que no podrían superarse en un intento exitoso.
- **Limitaciones:** mide solo la obtención del recurso de entrada, no la latencia de segmentos
  posteriores, la reproducción completa ni la disponibilidad futura; no distingue latencia de
  red de latencia del servidor; un `TTFB = 0` no genera advertencia; tras reintentos el intento
  exitoso puede tener menos plazo residual que el presupuesto máximo; la advertencia es
  informativa y no altera por sí sola el estado fuera de la regla 8.

## 2. `play.decode_errors_low` — propuesta revisada

### 2.1 Limitaciones actuales

- `media.Prober` ejecuta `ffprobe -v error ... -i <archivo>` y descarta `stderr`; solo parsea
  `streams` (`codec_type`, `codec_name`).
- `contract.ProbeResult` no devuelve ninguna métrica de decodificación ni denominador.
- `config.Validation.DecodeErrorRatio = 0.05` existe, pero nada lo compara con una medición.
- Matchear texto de `stderr` está prohibido y además no es estable entre versiones, formatos ni
  idiomas de ffprobe. El parser propio de L5 mide avance de timestamps, no errores de
  decodificación.
- La propuesta anterior tenía cuatro defectos bloqueantes: el límite de `stderr`/`stdout`
  convertía excesos en `short write` (`probe.failed`), el ratio global se diluía con audio
  limpio y dependía de `-read_intervals %+#N`, la existencia de un frame a un PTS no contaba
  duplicados, y el camino de ratio alto no estaba especificado para los consumidores actuales.

### 2.2 Método de medición exacto propuesto

Se mantiene **una sola invocación de ffprobe por canal** (L4), siempre sobre el archivo local que
ya pasó por nuestro transporte y con la barrera SSRF intacta (`-protocol_whitelist file`,
rechazo de entradas con esquema y de archivos que parecen manifiesto). No se agrega otro proceso,
no se abre red desde ffprobe y `stderr` se acota a 4 KiB y se descarta sin leerlo ni interpretarlo.

La invocación única de L4 añade a la actual:

```text
-v error -protocol_whitelist file -print_format json -err_detect explode
-show_streams -show_packets -show_frames
-show_entries stream=index,codec_type,codec_name:packet=stream_index,pts_time,flags:frame=stream_index,pts_time,best_effort_timestamp_time
-read_intervals %+#<validate.decode_sample_packets>
-i <archivo-local>
```

- `-err_detect explode` hace que, en los casos observados con ffprobe 9.0.2, un error de
  decodificación se manifieste como la ausencia del frame correspondiente en el JSON; **no es
  una garantía general** (ver O2). `E = 0` significa únicamente que no se observaron déficits de
  frames en la muestra, no que no existan errores de decodificación.
- `-read_intervals "%+#N"` acota la muestra a como máximo N paquetes leídos en total, entre
  todas las pistas. El tope es global por semántica de ffprobe; la métrica, el denominador y el
  veredicto son por pista. Se elige la ventana de los primeros N paquetes porque una sola
  invocación no puede limitar por pista sin un segundo proceso, y porque acota de forma
  determinista tiempo, memoria y lectura de streams largos o infinitos.
- La salida JSON de `stdout` se acota por `limits.probe_output_bytes`. La validación exige
  `limits.probe_output_bytes ≥ 1024 × validate.decode_sample_packets` para que la muestra máxima
  admitida no produzca truncamiento en los formatos probados, sin delegar la seguridad del
  límite a esa cota: cualquier desborde se maneja de forma tipada (ver B1).
- `stderr` no participa en ninguna decisión: no se parsea, no se buscan patrones, no se cuentan
  líneas y no se introduce en el error ni en la advertencia.

#### 2.2.1 Separación de `stdout` y `stderr` (B1)

- **`stderr`:** usa un sumidero que acepta siempre la escritura completa (`Write` devuelve
  `len(p)`, `nil`) y conserva como máximo los primeros 4 KiB; el resto se descarta. Nunca
  devuelve una escritura corta ni provoca `probe.failed`/`ClassFormat` por exceso. Los bytes
  retenidos son solo un tope de memoria y se descartan al terminar; no se leen para clasificar.
- **`stdout`:** usa un buffer acotado que acepta siempre la escritura completa, conserva hasta
  `limits.probe_output_bytes`, marca `truncated = true` si la salida excede el tope y nunca
  devuelve una escritura corta a `os/exec`. Al terminar el proceso:
  - si `truncated` está activo, `Probe` devuelve un resultado tipado con
    `ProbeResult.OutputTruncated = true`, sin error `ClassFormat`, sin intentar parsear JSON y
    sin usar pistas parciales;
  - `l4File` registra la evidencia `probe.output_truncated` y devuelve `(0, nil)`; el canal no
    obtiene evidencia L4 y queda `indeterminate` por la regla 7, nunca `format_error`;
  - un fallo real de ffprobe, un JSON ilegible no truncado o una salida sin pistas siguen el
    tratamiento existente de `probe.failed`/`probe.bad_json`/`probe.no_tracks` y pueden producir
    `format_error`; un límite de recursos nunca se convierte en `format_error`.
- La prioridad de causas es: timeout del proceso → `probe.timeout` (`ClassTimeout`);
  cancelación → `ctx.cancelled`; salida truncada → resultado tipado
  `OutputTruncated = true`; error de proceso no relacionado con límites → tratamiento de probe
  existente; JSON ilegible → `probe.bad_json`; JSON válido sin pistas → `probe.no_tracks`.

#### 2.2.2 Estructura JSON de ffprobe (O1)

- Se aceptan las dos formas observadas:
  1. `packets_and_frames` (ffprobe 9.0.2 con `-show_streams -show_packets -show_frames`), con
     elementos `type: "packet"` y `type: "frame"`;
  2. `packets` y `frames` como arrays separados (versiones que no emiten el array combinado),
     asignando respectivamente el tipo `packet` y `frame` a cada elemento.
- Si `packets_and_frames` está presente se usa esa forma; si no, se usan `packets` y `frames`
  solo cuando ambos arrays estén presentes. Los elementos de tipo desconocido se ignoran.
- Si el JSON es válido y tiene `streams`, pero no presenta ninguna de las dos formas
  reconocibles, la métrica no se evalúa: `ProbeResult.DecodeMetricAvailable = false`,
  `l4File` registra la evidencia `probe.decode_metric_unavailable` y **no** infiere
  `E = 0`, no emite `play.decode_errors_low`, no rechaza L4 por ratio y no produce
  `format_error` por esa causa. L4 conserva su criterio actual de pistas reconocidas.
- Un JSON sintácticamente inválido (no truncado) conserva `probe.bad_json` (`ClassFormat`); una
  salida truncada se trata primero como B1 y nunca como `probe.bad_json`.

#### 2.2.3 Métrica por pista, muestra y selección de paquetes (B2)

Para cada pista `t` declarada en `streams` con `codec_type` `video` o `audio`:

- **Paquetes y frames observados:** se asocian por `stream_index`. Los frames usan
  `pts_time` si es numérico y, en su defecto, `best_effort_timestamp_time`.
- **Unidad computable `U_t`:** cada paquete de la pista con `pts_time` numérico y cuyo campo
  `flags` no contiene `D` (marcado como descartado). Los paquetes sin PTS numérico o con flag
  `D` no forman parte del denominador. `U_t` es el número de esas unidades en la muestra.
- **Frames `F_raw,t` y `F_t`:** frames de la pista con timestamp numérico (prefiriendo
  `pts_time` y usando `best_effort_timestamp_time` como respaldo). `F_raw,t` es su número en la
  muestra. `F_t` es `F_raw,t` menos un frame por cada paquete con flag `D` y PTS numérico,
  emparejado uno a uno con tolerancia de 1 ms; los frames de paquetes excluidos no participan
  del emparejamiento y no pueden compensar paquetes computables sin frame.
- **Errores `E_t`:** número de paquetes computables sin un frame decodificado propio, calculado
  por multiplicidad y emparejamiento uno-a-uno, no por pertenencia a un conjunto:
  1. convertir los timestamps a microsegundos enteros (redondeo al microsegundo más cercano);
  2. ordenar la lista de PTS de paquetes computables `P_t` y la de frames `F_raw,t` manteniendo
     duplicados;
  3. retirar de `F_raw,t`, uno a uno y con tolerancia de 1 ms, un frame por cada paquete con
     flag `D` y PTS numérico; la lista restante es `F_t`. Los frames correspondientes a
     paquetes excluidos no se usan para emparejar paquetes computables;
  4. recorrer `P_t` y `F_t` con dos punteros y emparejar un paquete con un frame solo si
     `|P_t[i] - F_t[j]| ≤ 1000 µs`; si el paquete es anterior a `F_t[j] - 1000`, queda sin frame
     (`E_t++`); si el frame es anterior a `P_t[i] - 1000`, se descarta como frame sobrante; al
     agotar frames, los paquetes restantes incrementan `E_t`.
  Esto garantiza que dos paquetes con el mismo PTS necesiten dos frames distintos, que los
  frames sobrantes no compensen paquetes sin frame y que un frame de un paquete excluido no
  oculte un déficit, aunque el PTS reaparezca en otro segmento concatenado.
- **Ratio por pista:** `r_t = E_t / U_t` solo se evalúa si `U_t ≥ validate.decode_min_packets`.
  No existe un ratio global que sume pistas: `U_total` y `E_total` no gobiernan el veredicto;
  así el audio limpio no diluye un error de video y el video no diluye un error de audio.

**Muestra mínima y clasificación:**

- `validate.decode_sample_packets` (int, default `200`, rango `50–300`) es el tope global de
  paquetes de `-read_intervals %+#N`; `validate.decode_min_packets` (int, default `10`, rango
  `5–validate.decode_sample_packets`) es el mínimo de unidades computables **por pista** para
  evaluar `r_t`. El default baja respecto de la propuesta anterior (50) porque con el tope
  global una pista de video puede tener menos paquetes que el audio aunque contenga un error
  sistemático; 10 permite evaluar esas pistas y descarta fragmentos por debajo del mínimo (con
  el default, menos de 10 unidades computables).
- **Justificación de `decode_min_packets = 10`:** se midió la misma regla de emparejamiento
  sobre los fixtures deterministas en muestras de N=10, 20, 50 y 100 unidades. La evidencia
  observada fue:
  - `midgop.ts`, video (`U_t/F_t/E_t`, ratio): N=10 `0/0/0` (sin frames);
    N=20 `4/0/4` (`F_t = 0`); N=50 `9/0/9` (`F_t = 0`); N=100 `19/10/9`
    (`r_t = 0.4737`). Audio limpio `E_t = 0` en todos.
  - `concat_dup_corrupt.ts`, video: N=10 `0/0/0`; N=20 `4/0/4` (`F_t = 0`);
    N=50 `9/0/9` (`F_t = 0`); N=100 `17/8/9` (`r_t = 0.5294`). Audio `E_t = 0`.
  - `mild_video.ts`, video: N=10 `1/1/0`; N=20 `5/4/1` (`U_t < 10`); N=50 `9/8/1`
    (`U_t < 10`); N=100 `19/18/1` (`r_t = 0.0526 > 0.05`); N=150 `27/26/1`
    (`r_t = 0.037`); N=200 `37/36/1` (`r_t = 0.027`).
  - `mild_audio.ts`, audio: N=10 `9/9/0` (`U_t < 10`); N=20 `15/15/0`;
    N=50 `41/39/2` (`r_t = 0.0488`); N=100 `81/79/2` (`r_t = 0.0247`); N=200 `163/161/2`
    (`r_t = 0.0123`).
  - `valid.ts`, `long.ts` y `concat.ts`: `E_t = 0` en video y audio para N=10/20/50/100
    (controles limpios, sin falsos positivos).
  - `valid_audio_dead.ts`: video `U_t = 10/20/20/20`, `E_t = 0`; audio `P = 0, F_t = 0` en
    todos. `long_audio_dead.ts`: video `U_t = 10/20/50/100`, `E_t = 0`; audio sin frames
    (`P = 0, F_t = 0` en N=10..100 y `P = 1, F_t = 0` en N=150/200).
  - **Lectura:** con `decode_min_packets = 10`, el video de `midgop.ts` y
    `concat_dup_corrupt.ts` queda sin evaluar por ratio en N=10/20/50 porque `F_t = 0` (recibe
    `play.track_unobserved`), y se evalúa en N=100 con `U_t = 17–19` y ratio alto; si el mínimo
    fuera 50, incluso N=100 quedaría sin evaluar. Con N=10/20/50 el mínimo 10 evita ratios
    calculados sobre denominadores menores que 10. La conclusión es válida para los fixtures
    probados; no afirma estabilidad universal ni justifica cambiar `decode_error_ratio`.
- **Comportamiento cuando falla un único paquete (`E_t = 1`)** con
  `decode_min_packets = 10` y `decode_error_ratio = 0.05`:

  | `U_t` | `E_t` | `r_t` | Resultado |
  | --- | --- | --- | --- |
  | 4 | 1 | 0.25 | `U_t < 10`: no se evalúa ratio; `probe.decode_sample_insufficient` si `F_t > 0` |
  | 9 | 1 | 0.1111 | `U_t < 10`: no se evalúa ratio; `probe.decode_sample_insufficient` si `F_t > 0` |
  | 10 | 1 | 0.10 | `r_t > 0.05`: `probe.decode_errors_high`, L4 sin evidencia, `indeterminate` |
  | 20 | 1 | 0.05 | `r_t ≤ 0.05`: ratio bajo, `play.decode_errors_low` si L5 y no hay pista peor |
  | 50 | 1 | 0.02 | ratio bajo |
  | 100 | 1 | 0.01 | ratio bajo |

  Con `U_t < 10` y `F_t > 0`, un paquete fallido no se convierte en advertencia baja: produce
  muestra insuficiente y el canal no alcanza L5. Con `U_t = 10`, un único fallo ya supera el
  umbral (`0.10 > 0.05`) y se clasifica alto; con `U_t = 20`, el mismo fallo cae exactamente en
  `0.05`, que por la condición `≤ validate.decode_error_ratio` es ratio bajo. El umbral
  `validate.decode_error_ratio = 0.05` **no se modifica** en esta propuesta: la evidencia de
  sensibilidad no justifica cambiarlo y cualquier cambio requeriría un análisis separado de
  falsos positivos/negativos y aprobación del owner.
- Una pista con `F_t = 0` (sin frames decodificados en la muestra) **no entra en el ratio**:
  no se la declara limpia ni se la excluye silenciosamente. Se emite el código independiente
  `play.track_unobserved` (clase `playback`, nivel L4) para toda pista A/V presente en `streams`
  con `F_t = 0`, incluidos los streams directos (ver O3). No se reutiliza `play.track_missing`:
  ese código conserva su semántica actual de pista declarada en un maestro que no aparece en la
  evidencia de L4, y no se redefine aquí. `play.track_missing` y `play.track_unobserved` pueden
  coexistir porque describen hechos distintos y no duplican el mismo código. Si otra pista
  evaluada abre un bloqueo de L4 (ratio alto, muestra insuficiente con déficits o salida
  truncada), ese bloqueo prevalece: el canal queda `indeterminate` con su evidencia y no se
  añade `play.track_unobserved` por la muestra, porque L4 no concedió evidencia de pistas y las
  guardas de emisión condicionadas a `tracks > 0` no se disparan.
- Para `F_t > 0`:
  - `U_t < validate.decode_min_packets` y `E_t = 0`: pista no evaluada para advertencia/rechazo
    por ratio; no contamina a las demás pistas.
  - `U_t < validate.decode_min_packets` y `E_t > 0`: muestra insuficiente para concluir; se
    registra `probe.decode_sample_insufficient`, L4 no concede evidencia de decodificación y el
    canal no alcanza L5 (`indeterminate`); nunca se emite `play.decode_errors_low` por esa pista.
  - `U_t ≥ validate.decode_min_packets` y `E_t = 0`: pista limpia en la muestra; no aporta
    advertencia.
  - `U_t ≥ validate.decode_min_packets` y `0 < r_t ≤ validate.decode_error_ratio`: pista con
    errores bajos; si ninguna pista tiene ratio alto ni muestra insuficiente con déficits, se
    emite una sola advertencia `play.decode_errors_low` (clase `playback`, nivel L4) y L4 concede
    evidencia de pistas; el estado solo pasa a `functional_with_warnings` si el canal alcanza L5.
  - `U_t ≥ validate.decode_min_packets` y `r_t > validate.decode_error_ratio`: pista con ratio
    alto; prevalece sobre cualquier pista limpia o baja: se registra
    `probe.decode_errors_high`, L4 no concede evidencia de decodificación, no se emite
    `play.decode_errors_low` y el canal no alcanza L5 (`indeterminate`, regla 7).
- **Precedencia entre pistas:** ratio alto (`probe.decode_errors_high`) > muestra insuficiente
  con déficits (`probe.decode_sample_insufficient`) > ratio bajo (`play.decode_errors_low`) >
  sin advertencia. Un resultado alto o insuficiente no habilita L5 aunque otra pista esté limpia.
- **Variación del presupuesto N y límites de la evidencia:** el tope es global, pero al
  evaluar por pista el aumento de paquetes de audio no diluye el ratio de video. En los
  fixtures probados con N=10/20/50/100 (sección anterior): `midgop.ts` y
  `concat_dup_corrupt.ts` tienen video con `F_t = 0` en N=10/20/50, por lo que reciben
  `play.track_unobserved` y no se evalúa su ratio; en N=100 ambos tienen `U_t ≥ 10`, `F_t > 0`,
  `E_t = 9` y ratio alto (`0.4737` y `0.5294`). `mild_video.ts` tiene `U_t < 10` y `E_t = 1`
  en N=20/50 (muestra insuficiente), ratio alto en N=100 (`0.0526`) y ratio bajo en N=150/200
  (`0.037`/`0.027`). Esa variación es un hecho observado de esos fixtures, no una garantía de
  estabilidad universal: la conclusión de cada canal queda limitada a la muestra y al fixture
  probados. Si N es tan bajo que una pista queda por debajo del mínimo, no se la declara
  limpia: se aplica la regla de muestra insuficiente si tiene frames y déficits, o
  `play.track_unobserved` si no tiene frames.

#### 2.2.4 Contrato de propagación del ratio alto (B4)

`l4File` es la única puerta de evaluación de L4 y devuelve `(tracks, error)` con este contrato:

- **Ratio alto:** añade evidencia `probe.decode_errors_high` (nivel Probe, `OK: false`, detalle
  de la peor pista), **no** añade `probe.ok`, devuelve `(0, nil)` —cero pistas y error nulo—.
  No devuelve `ClassFormat` ni ningún error que la clasificación pueda mapear a
  `format_error`.
- **Muestra insuficiente con déficits:** añade `probe.decode_sample_insufficient`, no añade
  `probe.ok` y devuelve `(0, nil)`; mismo efecto de detener L5 sin `format_error`.
- **Salida truncada (B1):** añade `probe.output_truncated`, no añade `probe.ok` y devuelve
  `(0, nil)`; mismo efecto.
- **Métrica no reconocida (O1):** añade `probe.decode_metric_unavailable` y **no** altera el
  criterio existente de pistas; no hay veredicto por ratio.
- **Fallo real de formato:** `probe.failed`, `probe.bad_json` o `probe.no_tracks` conservan su
  error `ClassFormat` y su propagación actual; solo se devuelve a los llamadores cuando no es
  un límite de recursos ni un ratio alto.
- **Efecto en cada ruta:** al recibir `tracks == 0` y `perr == nil`,
  - `inspectDirect` (completo o con prefijo truncado) retorna antes de L5 y no devuelve
    `format_error` por este motivo;
  - `inspectMaster`, `inspectMedia` e `inspectDASH` retornan antes de L5; no se continua a L5
    con evidencia insuficiente de decodificación, y las guardas existentes de
    `noteBitrateDeviation`, la emisión de `play.track_missing` y la nueva emisión de
    `play.track_unobserved` condicionadas a `tracks > 0` no se disparan por este camino.
- En todos los casos de ratio alto el resultado final es `indeterminate` (regla 7) con
  evidencia `probe.decode_errors_high`, nunca `functional_with_warnings` y nunca `format_error`.

#### 2.2.5 Límite de detección de `-err_detect explode` (O2)

- `-err_detect explode` es una ayuda de decodificación de ffprobe que en los fixtures probados
  convirtió corrupción leve en frames ausentes, pero **no garantiza detectar todos los errores**:
  depende del códec, del tipo de corrupción, de la versión de ffprobe y del decodificador. Se
  observó un falso negativo en un MPEG2/MP2 mutado (seed 4) con `stderr` no vacío
  (`Warning MVs not available`) y `E = 0`, y otro en audio MP2 corrompido con `E = 0`.
- Por eso `E = 0` se documenta como "sin déficits de frames observados en esta muestra", nunca
  como "sin errores de decodificación" ni como prueba de corrección total. No se lee `stderr`
  para compensar esta limitación; si el owner exige detectar todos los errores, la métrica por
  frames no alcanza ese objetivo y requiere una decisión separada.
- Se añade un caso de prueba documental con un fixture determinista derivado de ese falso
  negativo: la prueba afirma que la salida es `E = 0` y sin advertencia por ratio, y deja
  constancia de la limitación; no se presenta como demostración de ausencia total de errores.

#### 2.2.6 Pistas A/V declaradas sin frames (O3)

- Toda pista declarada `video` o `audio` en `streams` con `F_t = 0` en la muestra queda fuera
  del ratio, pero no se atribuye salud: se emite `play.track_unobserved` (advertencia
  `playback`, nivel L4), con el detalle de que no se decodificaron frames en la muestra. Esto
  cubre streams directos sin manifiesto y también HLS/DASH, donde la evidencia `streams` de L4
  es la declaración observada. Si otra pista evaluada abre un bloqueo de L4 (ratio alto, muestra
  insuficiente con déficits o salida truncada), ese bloqueo prevalece y no se emite
  `play.track_unobserved`, porque L4 no concedió evidencia de pistas. `play.track_missing`
  conserva su semántica y emisión existentes en un maestro HLS para la diferencia entre pistas
  declaradas y pistas decodificadas; no se reutiliza para este caso ni se duplica.
- `valid_audio_dead.ts` (audio con `P = 0, F = 0`) y `long_audio_dead.ts` (audio con `P = 1,
  F = 0`) no quedan `functional` silenciosos: reciben `play.track_unobserved`; si el video
  alcanza L5 el estado es `functional_with_warnings`, y si no alcanza L5 es `indeterminate`.
  Nunca se emite `play.decode_errors_low` por una pista excluida por cero frames. Una pista
  declarada en un maestro pero ausente de `streams` sigue rigiéndose por `play.track_missing`.
- Limitación: una pista puede tener cero frames en una muestra corta por el tope global de
  paquetes, no porque esté permanentemente muerta; `play.track_unobserved` describe la muestra
  observada y no afirma que la pista falte ni que esté permanentemente muerta.

### 2.3 Cambios exactos propuestos en el texto normativo

**`docs/fase-1/02` §4.1 — reemplazo de la fila:**

```markdown
| `play.decode_errors_low` | En la invocación única de L4 sobre archivo local, alguna pista A/V con `F_t > 0`, `U_t ≥ validate.decode_min_packets` y `0 < E_t/U_t ≤ validate.decode_error_ratio`, sin pista con ratio alto ni muestra insuficiente con déficits, y L5 avanza | L4 | `validate.decode_error_ratio = 0.05`; `validate.decode_min_packets = 10`; `validate.decode_sample_packets = 200` |
```

**`docs/fase-1/02` §4.1 — fila nueva propuesta para el código independiente:**

```markdown
| `play.track_unobserved` | En la invocación única de L4 sobre archivo local, una pista A/V presente en `streams` tiene `F_t = 0` frames con timestamp numérico en la muestra, sin otra pista con ratio alto, muestra insuficiente con déficits o salida truncada que abra un bloqueo de L4 | L4 | `validate.decode_sample_packets = 200`; `validate.decode_min_packets = 10` |
```

**`docs/fase-1/02` §4.1 — notas normativas a añadir debajo de la tabla:**

```markdown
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
```

**`docs/fase-1/02` §7 — reemplazo de la fila y casos obligatorios:**

```markdown
| `play.decode_errors_low` | TS local con pista A/V con `F_t > 0`, `U_t ≥ validate.decode_min_packets` (p. ej. 200 paquetes), corrupción leve determinista en un paquete no clave que con `-err_detect explode` produce `0 < E_t/U_t ≤ validate.decode_error_ratio`, sin pista con ratio alto, y stream apto para L5 | `functional_with_warnings` y `play.decode_errors_low` presente; control limpio: `functional` sin la advertencia |
| `play.track_unobserved` | Stream directo o de manifiesto con pista A/V declarada en `streams` y `F_t = 0` en la muestra, sin bloqueo de L4 que prevalezca | `functional_with_warnings` con `play.track_unobserved` si L5 avanza; `indeterminate` si no; nunca `play.decode_errors_low` |
```

Añadir a las pruebas de conjunto obligatorias de §7:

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
  segundo da `probe.output_truncated` y `indeterminate`.
- Casos de JSON con `packets_and_frames`, con `packets`/`frames` separados y con estructura no
  reconocida (`probe.decode_metric_unavailable`, sin inventar `E = 0`).
- Caso documental de falso negativo conocido de `-err_detect explode` (`E = 0` con `stderr`
  no vacío), sin interpretar `stderr`.

**`docs/fase-1/03` §1 — configuración y ejemplo JSON:**

- Añadir a la tabla de rangos:

```markdown
| `validate.decode_sample_packets` | int | `200` | `50–300` y `limits.probe_output_bytes ≥ 1024 × validate.decode_sample_packets` | error |
| `validate.decode_min_packets` | int | `10` | `5–validate.decode_sample_packets` | error |
```

- Mantener `validate.decode_error_ratio` con su default `0.05` y rango `0–1`; documentar que es
  el umbral máximo de `E_t / U_t` **por pista**, no de un ratio global.
- Añadir `"decode_sample_packets": 200` y `"decode_min_packets": 10` al objeto `validate` del
  ejemplo JSON.
- Documentar que la medición usa `streams` y `packets_and_frames` o `packets`/`frames` de la
  salida JSON de ffprobe, que `stderr` se descarta, que la invocación es única por canal y que
  un exceso de `stdout` es un resultado tipado sin `format_error`.
- Documentar que `play.track_unobserved` es un código nuevo de nivel L4 para una pista A/V
  presente en `streams` con `F_t = 0`, distinto de `play.track_missing` (pista declarada en
  maestro HLS ausente de la evidencia L4).

### 2.4 Contrato e implementación propuestos (solo tras aprobación)

- `internal/contract/contract.go`:
  - añadir a `FetchResponse`: `FirstByte time.Duration`.
  - añadir a `ProbeResult` los campos aditivos `OutputTruncated bool`,
    `DecodeMetricAvailable bool` y `TrackDecode []ProbeTrackDecode`, donde:

```go
type ProbeTrackDecode struct {
    StreamIndex int    // índice de pista de ffprobe
    Type        string // "video" | "audio"
    Units       int    // U_t: paquetes computables de la muestra
    Frames      int    // F_t: frames con timestamp numérico menos frames de paquetes con flag D
    Errors      int    // E_t: paquetes computables sin frame propio
}
```

  - añadir la constante de advertencia `PlayTrackUnobserved WarningCode =
    "play.track_unobserved"`; `PlayTrackMissing` conserva su valor y semántica.
- `internal/config/config.go`: añadir a `Validation` `SlowStartThreshold Duration`,
  `DecodeSamplePackets int` y `DecodeMinPackets int`, con defaults `5s`, `200` y `10` y las
  validaciones anteriores. Mantener `DecodeErrorRatio = 0.05`; la justificación del default 10
  es la de §2.2.3 y no se cambia el umbral.
- `internal/media/probe.go`: `Settings` recibe `DecodeSamplePackets`; la invocación única usa
  los argumentos ampliados; `stdout` y `stderr` usan escritores separados con aceptación
  completa de bytes y detección de truncamiento solo en `stdout`; el parser acepta las dos
  formas JSON, ordena timestamps conservando duplicados, retira primero los frames de paquetes
  con flag `D` y luego empareja paquetes computables con los frames restantes descartando
  sobrantes, calcula `TrackDecode` por pista y devuelve los resultados tipados. `stderr` nunca
  se interpreta.
- `internal/app/validator.go`: `l4File` evalúa la métrica por pista, aplica la precedencia de
  B2/O3 y el contrato de propagación de B4; `l4Direct`, `l4Media`, `l4Bytes`, `inspectDirect`,
  `inspectMaster`, `inspectMedia` e `inspectDASH` no continúan a L5 cuando L4 devuelve cero
  pistas por ratio alto, muestra insuficiente o salida truncada, y no propagan `format_error`
  por esas causas. Emite `play.track_unobserved` para una pista A/V presente en `streams` con
  `F_t = 0` cuando no prevalece un bloqueo de L4, sin reutilizar ni duplicar
  `play.track_missing`, cuya emisión HLS existente se conserva. `getSniff` conserva `FirstByte`
  del intento exitoso.
- Pruebas: `TestPlaySlowStart`, `TestPlayDecodeErrorsLow`, `TestPlayTrackUnobserved`, pruebas
  de `internal/media` para escritores/JSON/multiplicidad/reordenamiento/frames sobrantes/flag
  `D`, y pruebas de rutas para ratio alto en directo completo, directo truncado, HLS y DASH.
  Mantener intactas las pruebas de los cuatro productores existentes.

### 2.5 Justificación y limitaciones

- La evidencia estructurada de frames frente a paquetes es verificable, está en el JSON de
  ffprobe y no depende del texto, idioma o formato de `stderr`.
- `-err_detect explode` convirtió corrupción leve en ausencia de frame en los fixtures probados
  (`mild_video.ts`: `E = 1`, `U = 37`, ratio `0.027` en N=200; `mild_audio.ts`: `E = 2`,
  `U = 163`, ratio `0.0123` en N=200), pero es una herramienta con falsos negativos conocidos;
  por eso la propuesta lo usa como ayuda observacional y no como garantía universal.
- La métrica por pista elimina la dilución entre audio limpio y video defectuoso; el conteo por
  multiplicidad evita que PTS repetidos oculten frames faltantes; la separación de escritores
  evita que un límite de recursos se traduzca en `format_error`; y el contrato de `l4File`
  detiene todas las rutas antes de L5 sin depender de que los llamadores ignoren errores.
- Mantener una sola invocación de ffprobe y archivo local conserva la barrera SSRF, la
  restricción de L4 y la regla D3 de una invocación por canal; no se agrega un segundo proceso
  ni una fuente de red.
- **Limitaciones:** la muestra es acotada y no prueba el canal completo; el tope global de
  paquetes puede dejar una pista por debajo del mínimo en ventanas muy cortas; una pista con
  cero frames en la muestra recibe `play.track_unobserved` aunque pueda deberse al corte de
  muestra; los resultados de sensibilidad N=10/20/50/100 se limitan a los fixtures probados y
  no demuestran estabilidad universal frente a otros tamaños o canales; `E = 0` no demuestra
  ausencia total de errores; versiones de ffprobe con estructuras adicionales no reconocidas
  quedan documentadas con `probe.decode_metric_unavailable` y sin veredicto por ratio; no se
  busca detectar DRM, errores de red ni contenido fuera de perfil.

## 3. Decisiones técnicas

Cada decisión indica regla exacta, justificación, limitaciones, casos de prueba, impacto en
configuración e impacto en estados y advertencias.

### D1 — Separación de `stdout` y `stderr` y límites tipados (B1)

- **Regla exacta:** `stderr` acepta la escritura completa y conserva como máximo 4 KiB
  descartando el resto; nunca se interpreta ni causa `short write`. `stdout` acepta la escritura
  completa, conserva hasta `limits.probe_output_bytes` y marca truncamiento; si se excede, el
  resultado es `ProbeResult.OutputTruncated = true`, `probe.output_truncated` y `(0, nil)` en
  `l4File`, sin parsear JSON parcial ni devolver `format_error`.
- **Justificación:** `limitedWriter` actual devuelve `len(p)` recortado, provocando
  `probe.failed` y `format_error` por exceso de `stderr` o `stdout`; un límite de recursos no es
  evidencia de formato inválido.
- **Limitaciones:** el exceso de salida impide evaluar la métrica y deja L4 sin evidencia
  (indeterminado) aun si el prefijo parcial fuera JSON válido; el tope de 4 KiB de `stderr` es
  fijo y no se expone como configuración.
- **Casos de prueba:** `corrupt.ts` con `stderr > 4 KiB` no produce `probe.failed` ni
  `format_error`; `valid.ts` con `OutputBytes` forzado por debajo de la salida produce
  `OutputTruncated`, `probe.output_truncated` e `indeterminate`; control con `stderr` normal y
  control con JSON intacto.
- **Impacto en configuración:** ninguno nuevo; se usa `limits.probe_output_bytes` y su relación
  con `decode_sample_packets`; el tope de `stderr` (4 KiB) queda documentado como constante
  interna. No cambia ningún default existente.
- **Impacto en estados y advertencias:** el truncamiento de `stdout` deja `indeterminate` por
  ausencia de evidencia L4/L5, nunca `format_error`; no emite advertencia `playback`. El exceso
  de `stderr` no cambia estado ni advertencia.

### D2 — Métrica por pista, muestra mínima y clasificación (B2)

- **Regla exacta:** para cada pista `t`, `U_t` = paquetes con PTS numérico y sin flag `D`;
  `F_raw,t` = frames con timestamp numérico; `F_t` = `F_raw,t` menos un frame por paquete con
  flag `D` y PTS numérico, retirado uno a uno con tolerancia 1 ms antes de emparejar; `E_t` =
  paquetes computables sin frame propio por emparejamiento uno-a-uno con tolerancia 1 ms contra
  los frames restantes, descartando sobrantes. Se evalúa `r_t = E_t/U_t` solo con
  `U_t ≥ validate.decode_min_packets` y sin ratio global; `F_t = 0` no entra en el ratio y
  recibe `play.track_unobserved`. Precedencia: ratio alto > muestra insuficiente con déficits >
  ratio bajo > sin advertencia. `decode_sample_packets` (default 200, rango 50–300) es el tope
  global de `-read_intervals`; `decode_min_packets` (default 10, rango 5–sample) es el mínimo
  por pista; `decode_error_ratio` (default 0.05, rango 0–1) es el umbral por pista.
- **Justificación:** el tope global de paquetes de ffprobe emitía un ratio global `ΣE/ΣU` que
  diluía errores de video con audio limpio y hacía que el veredicto dependiera de N; el cálculo
  por pista mantiene el denominador y el numerador propios de cada pista. El default 10 se
  justifica con la sensibilidad N=10/20/50/100 de §2.2.3: en `midgop.ts` y
  `concat_dup_corrupt.ts` permite evaluar el video en N=100 (`U=17–19`) y lo deja sin evaluar
  en N=20/50 (`U=4–9`), mientras un mínimo 50 dejaría sin evaluar incluso N=100. Con un único
  paquete fallido, `U=10` da ratio `0.10` (alto), `U=20` da `0.05` (bajo) y `U<10` da muestra
  insuficiente; `decode_error_ratio` permanece en `0.05` porque la evidencia no justifica
  cambiarlo.
- **Limitaciones:** el tope `%+#N` sigue siendo global y no puede garantizar el mismo número de
  paquetes por pista sin una segunda invocación; una pista con `U_t < mínimo` no obtiene
  veredicto; la muestra no prueba el canal completo; una pista con frames y déficits en muestra
  insuficiente bloquea conservadoramente el canal; la sensibilidad observada es de los fixtures
  probados (p. ej. `mild_video.ts` pasa de ratio alto en N=100 a bajo en N=150/200) y no
  demuestra estabilidad universal frente a otros tamaños, canales o contenidos.
- **Casos de prueba:** audio limpio abundante + video con ratio alto da
  `probe.decode_errors_high`; `midgop.ts` con N=10/20/50 tiene video `F_t=0` y recibe
  `play.track_unobserved` (no ratio); con N=100/150/200/300 el video tiene ratios aproximados
  0.474/0.333/0.250/0.164 y `probe.decode_errors_high`; `mild_video.ts` muestra sensibilidad
  (N=20/50 `U<10,E=1` → muestra insuficiente; N=100 ratio alto; N=150/200 ratio bajo) sin
  afirmar estabilidad universal; un único paquete fallido con `U=10` da ratio alto y con `U=20`
  da `0.05` (ratio bajo); pista con `U_t < min, E_t > 0` da
  `probe.decode_sample_insufficient`; pista con `U_t < min, E_t = 0` no contamina a las demás;
  control limpio sin advertencia. Las conclusiones se limitan a los fixtures y muestras
  probados.
- **Impacto en configuración:** `validate.decode_sample_packets` default 200 rango 50–300;
  `validate.decode_min_packets` default 10 rango 5–sample; relación
  `limits.probe_output_bytes ≥ 1024 × decode_sample_packets`; `validate.decode_error_ratio`
  conserva default 0.05 y rango 0–1; no se usa `U_total`/`E_total` como umbral.
- **Impacto en estados y advertencias:** `0 < r_t ≤ umbral` emite una `play.decode_errors_low`
  (`playback`, L4) si no hay una pista peor; `r_t > umbral` produce
  `probe.decode_errors_high`, sin evidencia L4 y `indeterminate` (regla 7), sin
  `play.decode_errors_low`; muestra insuficiente con déficits produce
  `probe.decode_sample_insufficient` e `indeterminate`; pista limpia no agrega advertencia.

### D3 — Multiplicidad de PTS y emparejamiento robusto (B3)

- **Regla exacta:** los timestamps se convierten a microsegundos y se ordenan conservando
  duplicados. Primero se retiran de `F_raw,t`, uno a uno y con dos punteros sobre listas
  ordenadas con tolerancia de 1 ms, un frame por cada paquete con flag `D` y PTS numérico; la
  lista restante es `F_t` y esos frames no se usan para emparejar paquetes computables. Luego
  se emparejan `P_t` (paquetes computables) y `F_t` uno a uno con dos punteros y tolerancia de
  1 ms; `E_t` cuenta los paquetes computables sin pareja y los frames sobrantes se descartan.
  No se usa pertenencia a un conjunto ni existencia única de frame. Si un frame cae dentro de
  1 ms tanto de un paquete `D` como de uno computable, se retira para el `D` antes de emparejar,
  de modo que nunca compensa un déficit computable.
- **Justificación:** la regla anterior de "existe un frame con igual PTS" daba `E_set = 0` en
  `concat_dup_corrupt.ts` pese a faltar 9 frames porque los PTS reaparecían en el segundo
  segmento; contar multiplicidades recupera el déficit real y tolera reordenamiento. La
  retirada previa de frames de paquetes `D` impide que frames de paquetes excluidos del
  denominador compensen paquetes computables sin frame, y descartar sobrantes evita que frames
  adicionales oculten déficits.
- **Limitaciones:** la tolerancia de 1 ms es una regla fija del contrato, no un umbral
  configurable; timestamps sin PTS numérico no son computables; frames adicionales sin paquete
  no cuentan como error y se descartan; el emparejamiento es por orden temporal y no
  reconstruye el orden de presentación del decodificador; la asignación conservadora de un
  frame ambiguo al paquete `D` puede aumentar `E_t`, nunca reducirlo.
- **Casos de prueba:** `concat_dup_corrupt.ts` da video `U=36, F=27, E=9` y ratio 0.25 (alto);
  `concat.ts` control da `U=37, F=37, E=0`. Casos unitarios:
  1. PTS repetidos: dos paquetes con el mismo PTS y un solo frame dan `E=1`; con dos frames,
     `E=0`.
  2. PTS reordenados: paquetes y frames en orden no monotónico se ordenan; con un frame
     faltante `E=1` y sin faltantes `E=0`.
  3. Frames adicionales: frames sin paquete correspondiente se descartan y no reducen `E_t`;
     dos paquetes sin frame con frames en otros instantes dan `E=2`.
  4. Paquetes computables sin frame: cada uno incrementa `E_t` aunque haya frames sobrantes.
  5. Flag `D`: el paquete se excluye de `U_t` y su frame se retira de `F_raw,t` antes del
     emparejamiento; un paquete `D` y uno computable al mismo PTS con un solo frame dejan el
     frame para el `D` y `E=1` en el computable; un `D` sin frame no altera `F_t` ni cuenta
     error; control con solo un paquete `D` y su frame da `E=0` y ninguna advertencia.
- **Impacto en configuración:** sin claves nuevas; los limites son `decode_min_packets`,
  `decode_sample_packets` y `decode_error_ratio`; la tolerancia 1 ms queda fijada en la
  definición normativa.
- **Impacto en estados y advertencias:** un déficit recuperado por multiplicidad puede convertir
  un falso `E=0` en `probe.decode_errors_high` (`indeterminate`) o en
  `play.decode_errors_low` según el ratio y la pista; no crea códigos nuevos.

### D4 — Propagación del ratio alto sin `format_error` (B4)

- **Regla exacta:** `l4File` devuelve `(0, nil)` con evidencia `probe.decode_errors_high` (y sin
  `probe.ok`) cuando el ratio alto; el mismo retorno con `probe.decode_sample_insufficient` para
  muestra insuficiente con déficits y con `probe.output_truncated` para salida truncada. Los
  verdaderos errores `ClassFormat` (`probe.failed`, `probe.bad_json`, `probe.no_tracks`) se
  mantienen. Directo completo, directo truncado, HLS y DASH reciben cero pistas y retornan antes
  de L5 sin `format_error`.
- **Justificación:** los llamadores actuales solo propagan `ClassFormat` desde `l4File` y
  HLS/DASH ignoran `perr` de `l4Media`/`l4Bytes`, decidiendo por `tracks == 0`; un error
  `ClassFormat` produciría `format_error` (regla 3) en directo y un `tracks > 0` con error
  permitiría L5. Cero pistas con error nulo detiene todas las rutas de forma uniforme.
- **Limitaciones:** el camino de ratio alto pierde el detalle de pistas para L4 (el detalle
  queda en la evidencia); la decisión de `indeterminate` depende de la regla 7 existente y no
  introduce un estado nuevo; no se agrega un error específico que otros consumidores deban
  interpretar.
- **Casos de prueba:** ratio alto en directo local completo, directo remoto con prefijo
  truncado, HLS maestro/media y DASH: todos sin `format_error`, sin evidencia L5 y con estado
  `indeterminate`; control con `probe.failed` real conserva `format_error`; control con ratio
  bajo permite L5 y `functional_with_warnings`.
- **Impacto en configuración:** sin claves nuevas; se conservan `min_tracks`,
  `probe_prefix_bytes`, `decode_min_packets` y `decode_error_ratio`.
- **Impacto en estados y advertencias:** ratio alto → `indeterminate` con
  `probe.decode_errors_high`, no `functional_with_warnings` y no `play.decode_errors_low`;
  muestra insuficiente con déficits y salida truncada → `indeterminate` con su evidencia, sin
  advertencia `playback`; no se altera la precedencia de estados existente.

### D5 — Compatibilidad JSON y salida no reconocida (O1)

- **Regla exacta:** el parser acepta `packets_and_frames` con `type: packet|frame` o, en su
  defecto, los arrays separados `packets` y `frames`; si ninguno está presente en un JSON válido
  con `streams`, marca `DecodeMetricAvailable = false` y registra
  `probe.decode_metric_unavailable`, sin inferir `E=0`, sin advertencia/rechazo por ratio y sin
  `format_error`, conservando el criterio de pistas de L4.
- **Justificación:** ffprobe 9.0.2 emite `packets_and_frames` con las tres opciones, mientras
  otras versiones emiten `packets`/`frames` separados; `ffprobe.path` es configurable y la
  ausencia de clave no puede confundirse con una muestra limpia ni con un formato inválido.
- **Limitaciones:** una estructura desconocida desactiva la métrica de decodificación sin
  bloquear L4; no se fija versión mínima de ffprobe; un JSON inválido no truncado sigue siendo
  `probe.bad_json` (`ClassFormat`); la forma combinada tiene preferencia si ambas existen.
- **Casos de prueba:** salida real de 9.0.2 con `packets_and_frames`; salida sintética/legacy
  con `packets`+`frames` (mismos `U/E`); JSON válido sin ninguna de las dos formas →
  `probe.decode_metric_unavailable`, sin `E=0` y sin `format_error`; JSON inválido no truncado →
  `probe.bad_json` existente; JSON truncado → prioridad de B1.
- **Impacto en configuración:** sin claves nuevas; `limits.probe_output_bytes` y
  `decode_sample_packets` mantienen su relación; `ffprobe.path` sigue siendo configurable sin
  versión mínima declarada.
- **Impacto en estados y advertencias:** la estructura no reconocida no produce estado ni
  advertencia por sí sola (evidencia explícita de métrica no disponible; L4 sigue por pistas);
  no se inventa `play.decode_errors_low` ni `probe.decode_errors_high`; un JSON inválido conserva
  su estado de formato actual.

### D6 — Límite de detección de `-err_detect explode` (O2)

- **Regla exacta:** `E=0` significa "sin frames faltantes observados en la muestra bajo esta
  invocación, versión, decodificador y códec"; nunca se documenta ni se usa como demostración de
  ausencia total de errores. `-err_detect explode` se mantiene como ayuda, no como garantía; no
  se interpreta `stderr` para compensar sus falsos negativos.
- **Justificación:** se observó un falso negativo con MPEG2/MP2 (seed 4): `stderr` advertía
  `Warning MVs not available` y `E=0`; otro audio MP2 corrompido también dio `E=0`. La lectura
  de `stderr` es inestable y está prohibida.
- **Limitaciones:** la métrica no cubre todos los errores de decodificación ni codecs/tipos de
  corrupción no observados; si el owner necesita detección total, hace falta una decisión
  separada (no se promete mediante frames).
- **Casos de prueba:** fixture determinista derivado del seed 4: `E=0`, `stderr` no vacío, sin
  advertencia por ratio y documentación de la limitación; `mild_video.ts` como control positivo;
  `valid.ts`/`long.ts` como controles limpios `E=0`.
- **Impacto en configuración:** sin claves nuevas; el tope de `stderr` sigue en 4 KiB y no es
  fuente de decisión; `decode_error_ratio` no se reutiliza para medir texto.
- **Impacto en estados y advertencias:** `E=0` no emite advertencia ni evidencia de error; un
  falso negativo conocido no se convierte artificialmente en error ni en advertencia; no cambia
  la precedencia de estados.

### D7 — Pistas A/V presentes en `streams` sin frames observados (O3)

- **Regla exacta:** toda pista `video` o `audio` presente en `streams` de L4 con `F_t = 0` en la
  muestra se excluye del ratio `E_t/U_t`, pero no se considera saludable: recibe el código
  independiente `play.track_unobserved` (`playback`, L4), también en streams directos sin
  manifiesto, salvo que otra pista evaluada abra un bloqueo de L4 (ratio alto, muestra
  insuficiente con déficits o salida truncada), caso en que prevalece el bloqueo y el canal
  queda `indeterminate` sin emitir `play.track_unobserved`. `play.track_missing` conserva su
  semántica y emisión existentes para una pista declarada en un maestro HLS que no aparece en
  la evidencia de L4; no se reutiliza para `F_t = 0` en `streams` ni se duplica. Nunca se
  declara `functional` por excluir esa pista.
- **Justificación:** la propuesta anterior afirmaba que esas pistas quedaban regidas por
  `play.track_missing`, pero en directo no existía emisión equivalente y una pista sin frames
  podía desaparecer del ratio y dejar el canal `functional`. Un código independiente separa
  "pista declarada en el maestro pero ausente de la evidencia L4" (`play.track_missing`) de
  "pista presente en `streams` de L4 pero sin frames observados en la muestra"
  (`play.track_unobserved`), sin redefinir la semántica del código existente.
- **Limitaciones:** `F_t = 0` puede deberse a una muestra demasiado corta o al corte global de
  paquetes, no necesariamente a una pista permanentemente muerta; `play.track_unobserved`
  describe la muestra observada y no afirma ausencia permanente ni disponibilidad futura; no se
  agrega un estado nuevo; si coexiste una pista con bloqueo de L4, prevalece el bloqueo y no
  hay emisión de `play.track_unobserved`.
- **Casos de prueba:** `valid_audio_dead.ts` y `long_audio_dead.ts` como streams directos:
  `play.track_unobserved`, sin `play.decode_errors_low`; con video que alcanza L5 →
  `functional_with_warnings`; sin L5 → `indeterminate`; control mixto con otra pista de ratio
  alto → prevalece `probe.decode_errors_high` e `indeterminate` sin `play.track_unobserved`;
  control HLS con `play.track_missing` existente sin duplicado; control de maestro HLS con
  pista declarada ausente de `streams` que sigue emitiendo `play.track_missing`; pista con
  `F_t > 0` sigue evaluándose por ratio.
- **Impacto en configuración:** sin claves nuevas; `min_tracks` y `decode_min_packets` no
  convierten una pista sin frames en pista limpia; se añade `play.track_unobserved` al
  contrato de códigos (`internal/contract/contract.go`) y `play.track_missing` conserva su
  código y clase.
- **Impacto en estados y advertencias:** pista A/V presente en `streams` sin frames →
  advertencia `playback` `play.track_unobserved`; si L5 avanza el estado es
  `functional_with_warnings`; si no avanza es `indeterminate`; no se emite advertencia baja por
  ratio.

### D8 — TTFB, presupuesto compartido de sniff, reintentos y backoff (O4)

- **Regla exacta:** el TTFB se mide desde el inicio de `Get`/`GetDetailed` del intento exitoso de
  `getSniff` hasta el primer byte del cuerpo de la respuesta 2xx final, incluidas redirecciones
  internas; excluye intentos fallidos, backoff, relectura completa posterior y recursos
  posteriores. El presupuesto de la secuencia de sniff es
  `min(transport.read_timeout, retry.total_timeout)`; cada intento usa el plazo residual, y
  `ResponseHeaderTimeout`/`idleBody` conservan su comportamiento. La advertencia L1
  `play.slow_start` exige TTFB observado `> validate.slow_start_threshold`, éxito dentro del
  contexto efectivo y L5.
- **Justificación:** registrar el inicio por intento y no por secuencia evita atribuir backoff o
  fallos previos al servidor; la observación empírica y la revisión muestran que el contexto de
  `inspect` acota toda la secuencia de sniff y `RetryPolicy.Do` añade `total_timeout`, por lo que
  el `min` es un techo de secuencia, no el plazo residual de cada intento.
- **Limitaciones:** mide solo el primer byte del recurso de entrada; no mide segmentos,
  variantes, reproducción completa ni disponibilidad futura; TTFB 0 (local, `prefetch://`,
  cuerpo vacío o fallo) no emite advertencia; tras reintentos el intento exitoso puede tener
  menos presupuesto que el techo; un timeout/fallo conserva su estado y no se convierte en
  advertencia.
- **Casos de prueba:** retardo bajo umbral → `functional`; retardo sobre umbral con L5 →
  `functional_with_warnings` + `play.slow_start`; timeout antes del primer byte y error de red
  → estado de error correspondiente sin advertencia; local/`prefetch://` → TTFB 0 sin
  advertencia; reintento exitoso con backoff → TTFB solo del intento exitoso; presupuesto
  compartido con `read_timeout`/`retry.total_timeout` agotado → sin advertencia; relectura de
  manifiesto con `v.get` no actualiza TTFB; `CheckRedirect`, guarda SSRF e `idleBody` sin
  cambios.
- **Impacto en configuración:** añadir `validate.slow_start_threshold` Duration default `5s`,
  rango `>0` y `< min(transport.read_timeout, retry.total_timeout)`, JSON
  `slow_start_threshold`; no cambian `transport.read_timeout`, `retry.total_timeout` ni
  `limits.sniff_bytes`.
- **Impacto en estados y advertencias:** `play.slow_start` es `playback` L1 y solo rebaja a
  `functional_with_warnings` si el canal alcanza L5; sin L5 no se incorpora; timeout/error de
  red conserva reglas 4/7; nunca convierte un fallo en `functional_with_warnings`.

### D9 — Compatibilidad con los cuatro productores existentes y sus pruebas (O5)

- **Regla exacta:** no se modifican los cuatro productores ya implementados
  (`play.variant_degraded`, `play.segment_retry_recovered`, `play.live_edge_short`,
  `play.bitrate_deviation`) ni sus pruebas; los cambios propuestos son aditivos en
  `FetchResponse`/`ProbeResult` y en el comportamiento de L4. La suite existente debe pasar
  completa, incluidos `TestPlayVariantDegraded`, `TestPlaySegmentRetryRecovered`,
  `TestPlayLiveEdgeShort`, `TestPlayBitrateDeviation` y `TestPlayBitrateDeviationDASH`.
- **Justificación:** `validator.go` y `contract.go` son compartidos por los cuatro productores y
  por HLS/DASH; cambiar el retorno de `l4File` (B4) o los escritores de recursos (B1) puede
  alterar sus estados y pruebas si no se conserva el contrato existente.
- **Limitaciones:** la verificación es de regresión del repositorio y no sustituye la
  aprobación del owner ni la comprobación de integración con fuentes reales; los campos
  añadidos son aditivos y no crean productores nuevos por sí mismos.
- **Casos de prueba:** ejecutar las cinco pruebas nombradas y la suite de `internal/app` y
  `internal/media`; añadir las nuevas pruebas de `play.slow_start`, `play.decode_errors_low`,
  `play.track_unobserved`, B1, B2, B3, B4 y O1–O4 sin modificar aserciones de los cuatro
  productores; comprobar que D5, SSRF, L5 y la exportación conservan su comportamiento.
- **Impacto en configuración:** sin claves nuevas por compatibilidad; los defaults y rangos
  nuevos son los de D1/D2/D8 y no reemplazan claves existentes.
- **Impacto en estados y advertencias:** los cuatro códigos existentes conservan sus estados y
  advertencias; las nuevas advertencias/evidencias son aditivas y no los sustituyen.

## 4. Casos de aceptación

Todos los casos son deterministas y se ejecutarán tras aprobación; los fixtures nuevos deben
ser pequeños y vivir en los paquetes de prueba, sin usar red real para la aceptación local.

- **CA-01 — `stderr > 4 KiB` no rompe L4.** Fixture con corrupción severa equivalente a
  `corrupt.ts` (stderr de 4.532 bytes con la invocación propuesta): el proceso termina sin
  `short write`, sin `probe.failed` y sin `format_error`; el exceso de `stderr` no cambia el
  resultado respecto de una ejecución con `stderr` truncado; la métrica produce el veredicto que
  corresponda a `E/U` (ratio alto en el fixture) y nunca `functional`.
- **CA-02 — Desborde de `stdout` tipado.** Invocación como la de `valid.ts` con
  `OutputBytes` forzado por debajo de la salida JSON (p. ej. 50.000 bytes para una salida de
  54.813 bytes en N=200): el escritor marca truncamiento sin devolver escritura corta;
  `ProbeResult.OutputTruncated = true`; `l4File` registra `probe.output_truncated`, devuelve
  `(0, nil)`, no parsea JSON parcial, no produce `probe.bad_json` ni `format_error`, y el canal
  queda `indeterminate` sin L5 ni advertencia `playback`.
- **CA-03 — Aislamiento por pista.** Audio limpio abundante y video con corrupción sistemática
  (ratio de video por encima de `decode_error_ratio`): el resultado es
  `probe.decode_errors_high` e `indeterminate`; el audio limpio no reduce el ratio de video ni
  permite L5. Control recíproco con video limpio y audio defectuoso: el audio por pista decide.
- **CA-04 — Sensibilidad a N y muestra mínima (limitada a los fixtures probados).** Se
  evalúan N=10/20/50/100 en los fixtures deterministas y las conclusiones se limitan a esos
  fixtures y muestras; no se afirma estabilidad universal frente a otros tamaños, canales o
  contenidos:
  - `midgop.ts` video: N=10/20/50 tienen `F_t = 0` (no se evalúa ratio) y reciben
    `play.track_unobserved`; N=100 da `U=19, E=9, r=0.4737` → `probe.decode_errors_high` e
    `indeterminate`.
  - `concat_dup_corrupt.ts` video: N=10/20/50 tienen `F_t = 0` → `play.track_unobserved`;
    N=100 da `U=17, E=9, r=0.5294` → `probe.decode_errors_high`.
  - `mild_video.ts` video: N=10 `E=0`; N=20/50 `U=5/9, E=1` → `probe.decode_sample_insufficient`;
    N=100 `U=19, E=1, r=0.0526` → ratio alto; N=150/200 `U=27/37, E=1, r=0.037/0.027` →
    ratio bajo. Es el ejemplo observado de que el veredicto depende de N en el fixture.
  - `mild_audio.ts` audio: N=10 `U=9 < 10, E=0` no evalúa; N=20 `U=15, E=0`; N=50/100
    `U=41/81, E=2, r=0.0488/0.0247` → ratio bajo.
  - Controles `valid.ts`, `long.ts`, `concat.ts`: `E=0` en N=10/20/50/100.
  - Reglas de umbral: una pista con `U_t < 10` y `E_t > 0` da
    `probe.decode_sample_insufficient`; una pista con `U_t < 10` y `E_t = 0` no contamina a
    las demás; un único paquete fallido con `U=10` da `0.10` (ratio alto) y con `U=20` da
    `0.05` (ratio bajo).
- **CA-05 — PTS duplicados, reordenados, frames sobrantes y flag `D`.** Controles y casos
  unitarios:
  - `concat_dup_corrupt.ts` (video P=36, F=27, PTS duplicados, déficit real 9) da `U=36,
    F=27, E=9, ratio=0.25`, `probe.decode_errors_high` e `indeterminate`; `concat.ts` control
    da `U=37, F=37, E=0, ratio=0` y sin advertencia.
  - PTS repetidos: dos paquetes con el mismo PTS y un solo frame → `E=1`; con dos frames →
    `E=0`.
  - PTS reordenados: listas en orden no monotónico se ordenan conservando duplicados; con un
    frame faltante → `E=1`; sin faltantes → `E=0`.
  - Frames adicionales: frames sin paquete correspondiente se descartan y no reducen `E_t`;
    dos paquetes sin frame con frames en otros instantes → `E=2`.
  - Paquete computable sin frame: cada uno incrementa `E_t` aunque existan frames sobrantes;
    los sobrantes no compensan.
  - Flag `D`: el paquete `D` se excluye de `U_t` y su frame se retira de `F_raw,t` antes de
    emparejar; un paquete `D` y un computable al mismo PTS con un solo frame dejan el frame
    para el `D` y `E=1` en el computable; un `D` sin frame no altera `F_t` ni cuenta error;
    control con solo un paquete `D` y su frame → `E=0`, sin advertencia.
- **CA-06 — Ratio alto en las cuatro rutas.** Con una medición por pista que produzca
  `r_t > decode_error_ratio` con `U_t ≥ decode_min_packets`, comprobar:
  1. stream directo local completo; 2. stream directo remoto con prefijo truncado; 3. HLS
  maestro y media; 4. DASH con init+segmento. En las cuatro rutas: `probe.decode_errors_high`,
  `indeterminate`, sin evidencia L5, sin `format_error` y sin `play.decode_errors_low`; el
  control de un fallo real de formato conserva `format_error`.
- **CA-07 — JSON `packets_and_frames` vs `packets`/`frames` vs no reconocido.** La salida real
  de ffprobe 9.0.2 (`packets_and_frames`) y una salida equivalente con `packets`/`frames`
  separados producen los mismos `U_t/E_t`; un JSON válido con `streams` sin ninguna de las dos
  formas produce `DecodeMetricAvailable=false`, `probe.decode_metric_unavailable`, no infiere
  `E=0`, no emite advertencia/ratio alto y no produce `format_error`; un JSON inválido no
  truncado conserva `probe.bad_json`.
- **CA-08 — Falso negativo documentado de `-err_detect explode`.** Fixture MPEG2/MP2
  determinista derivado del seed 4: `stderr` no vacío con `Warning MVs not available`, `E=0`,
  ninguna advertencia por ratio; el caso afirma explícitamente la limitación y que `E=0` no
  demuestra ausencia total de errores; `mild_video.ts` conserva el déficit observado como
  control positivo (`E=1`, `U=19`, ratio `0.0526` en N=100; `E=1`, `U=37`, ratio `0.027` en
  N=200).
- **CA-09 — Pista sin frames observados en directo.** `valid_audio_dead.ts` (audio `P=0,F=0`)
  y `long_audio_dead.ts` (audio `P=1,F=0` en N=200) servidos como stream directo sin
  manifiesto: `play.track_unobserved` presente, nunca `play.decode_errors_low`; con video que
  alcanza L5 → `functional_with_warnings`; si no alcanza L5 → `indeterminate`; la emisión HLS
  existente de `play.track_missing` no se duplica y una pista declarada en maestro ausente de
  `streams` sigue emitiendo `play.track_missing`. Control mixto (audio sin frames y video con
  ratio alto): prevalece `probe.decode_errors_high` e `indeterminate`, sin
  `play.track_unobserved`.
- **CA-10 — TTFB, presupuesto de sniff, reintentos y backoff.** Servidor local con retardo
  configurable: control bajo umbral → `functional` sin `play.slow_start`; sobre umbral con L5 →
  `functional_with_warnings` con `play.slow_start`; timeout antes del primer byte y error de red
  → estado de error correspondiente sin advertencia; local y `prefetch://` → TTFB 0 sin
  advertencia. Con `read_timeout` y `retry.total_timeout` configurados: el presupuesto
  compartido de la secuencia es `min(...)`; un reintento exitoso tras backoff mide solo su
  intento; si el contexto se agota no hay advertencia; `CheckRedirect`, guarda SSRF e
  `idleBody` conservan su comportamiento; la relectura con `v.get` no cambia el TTFB.
- **CA-11 — Regresión de los cuatro productores.** Ejecutar
  `TestPlayVariantDegraded`, `TestPlaySegmentRetryRecovered`, `TestPlayLiveEdgeShort`,
  `TestPlayBitrateDeviation` y `TestPlayBitrateDeviationDASH`, además de la suite existente;
  todas pasan sin cambios de aserciones, y las nuevas pruebas de B1–B4/O1–O5 no alteran D5,
  SSRF, L5 ni la exportación.

## 5. Archivos que se modificarían tras aprobación

- `docs/fase-1/02-estados-y-advertencias.md` (§4.1 filas y notas; §7 filas y pruebas).
- `docs/fase-1/03-reglas-de-funcionamiento.md` (§1 tabla, ejemplo JSON y notas).
- `internal/contract/contract.go` (`FetchResponse.FirstByte`; `ProbeResult.OutputTruncated`,
  `DecodeMetricAvailable`, `TrackDecode`, `ProbeTrackDecode` y el código
  `PlayTrackUnobserved`).
- `internal/config/config.go` (`slow_start_threshold`, `decode_sample_packets`,
  `decode_min_packets`, defaults y validaciones).
- `internal/transport/transport.go` (TTFB por intento y observador de primer byte sin alterar
  redirecciones, SSRF ni timeouts).
- `internal/media/probe.go` (invocación única ampliada, escritores separados, parser de
  `packets_and_frames`/`packets`/`frames`, emparejamiento por multiplicidad y `TrackDecode`).
- `internal/app/validator.go` (captura de TTFB inicial, evaluación por pista, precedencia y
  propagación de B4; emisión de `play.track_unobserved` en directo y conservación de la
  emisión existente de `play.track_missing` en maestros HLS).
- Pruebas deterministas y fixtures en `internal/app/validator_test.go`,
  `internal/media/media_test.go` y, si aplica, `internal/e2e`; sin tocar los cuatro productores
  actuales ni sus pruebas salvo ajustes de firma estrictamente necesarios.

## 6. Decisiones pendientes de revisión del owner

1. Aprobación del texto normativo revisado (filas, notas y fixtures de §4.1/§7 de doc 02 y
   configuración de doc 03).
2. Confirmar los defaults propuestos: `slow_start_threshold = 5s`,
   `decode_sample_packets = 200`, `decode_min_packets = 10` (por pista, con la justificación
   de sensibilidad N=10/20/50/100 de §2.2.3) y `decode_error_ratio = 0.05` sin cambios.
3. Confirmar que, por encima de `decode_error_ratio` en cualquier pista evaluada, L4 no concede
   evidencia y el estado es `indeterminate` (`probe.decode_errors_high`), nunca
   `functional_with_warnings` ni `format_error`.
4. Confirmar que `play.slow_start` se mide solo sobre el recurso de entrada (TTFB por intento
   exitoso de `getSniff`) y no sobre el primer segmento posterior.
5. Confirmar que una pista A/V presente en `streams` sin frames en la muestra se excluye del
   ratio pero recibe el código independiente `play.track_unobserved`, incluido el stream
   directo, y no se declara saludable; `play.track_missing` conserva su semántica actual para
   pista declarada en maestro HLS ausente de la evidencia L4.

Hasta recibir esta revisión no se implementa ningún productor ni se modifica el contrato
normativo. DEF-03 permanece abierto por estos dos códigos.
