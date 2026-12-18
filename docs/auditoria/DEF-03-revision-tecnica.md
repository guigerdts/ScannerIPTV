# DEF-03 — Revisión técnica de `play.slow_start` y `play.decode_errors_low`

Fecha: 2026-12-17
Objeto revisado: `docs/auditoria/DEF-03-propuesta-contractual.md` (1–351)
Modalidad: revisión de solo lectura. No se modificó el contrato normativo, ni código,
ni pruebas existentes. Este informe es el único archivo creado.

## Veredicto

**RECHAZADO en su versión actual.**

El enfoque general es viable, pero la propuesta contiene defectos técnicos comprobables que
invalidan el camino de error alto que ella misma define como obligatorio y hacen que la
clasificación dependa de la ventana y de pistas limpias. Como mínimo deben corregirse los
hallazgos B1–B4 antes de volver a someterla a aprobación. Las observaciones O1–O5 deben
resolverse o documentarse expresamente en el texto normativo.

## Resumen de los 8 puntos solicitados

| Punto | Resultado | Referencia |
|---|---|---|
| Estructura JSON de ffprobe | Condicionado a versión; sin fallback para `packets`/`frames` separados | O1 |
| Fiabilidad paquete/frame por PTS | Falla con PTS duplicados al usar existencia de frame | B3 |
| PTS repetidos, reordenamiento, `D`, pistas sin frames | Reordenamiento y `D` no mostraron regresión; duplicados y pistas muertas sí presentan falsos negativos | B3, O3 |
| Determinismo de `-err_detect explode` | Repetible en el fixture probado; no es garante universal de detección | O2 |
| Alcance real de `-read_intervals %+#N` | Cuenta paquetes globales entre pistas; diluye errores y hace depender el ratio de N | B2 |
| `limits.probe_output_bytes` y `stderr` | `limitedWriter` convierte el exceso en `short write`; el `stderr` >4 KiB falla en `probe.failed` | B1 |
| Captura de `FirstByte` por intento | Implementable sin alterar SSRF/redirecciones/timeouts; falta precisar el plazo efectivo de la secuencia de sniff | O4 |
| Cuatro advertencias existentes | No se modifican en la propuesta; campos añadidos son aditivos, pero deben conservarse sus pruebas | O5 |

---

## Hallazgos bloqueantes

### B1 — El límite de 4 KiB de `stderr` falla con `short write` y rompe el caso de error alto

**Hallazgo.**
La propuesta indica que `stderr` se acota a 4 KiB y se descarta sin interpretarlo
(`DEF-03-propuesta-contractual.md:149-150, 171-172, 230-231, 294`). El código existente
que usaría esa cota no descarta silenciosamente: devuelve una escritura corta cuando el
texto excede el límite.

**Archivo y línea exacta.**
- `internal/media/probe.go:129-133`: `cmd.Stdout` y `cmd.Stderr` usan `limitedWriter`.
- `internal/media/probe.go:215-234`: `limitedWriter.Write` recorta `p` y devuelve `len(p)`
  del slice ya recortado, no el largo original.
- `internal/media/probe.go:134-144`: cualquier error de `cmd.Run()` que no sea timeout ni
  cancelación se traduce a `probe.failed` (`ClassFormat`).
- `internal/app/validator.go:474-491`: `l4File` propaga ese error `ClassFormat`.
- `internal/app/validator.go:435-439`: en un contenedor completo (`!truncated`) el error se
  devuelve como error de formato.

**Evidencia.**
Con los argumentos propuestos (`-v error -protocol_whitelist file -print_format json
-err_detect explode -show_streams -show_packets -show_frames ... -read_intervals %+#200`)
se ejecutó el mismo `limitedWriter` con `os/exec` sobre `/tmp/opencode/def03-probe/corrupt.ts`:

- `errLim=4096`, `outLim=262144`: `err=short write`, `outlen=10323`, `stderrlen=4096`.
- `errLim=8192`, `outLim=262144`: `err=<nil>`, `stderrlen=4532`.
- El mismo fixture bajo la métrica propuesta produce `E=7`, `U=8`, `ratio=0.875`, es decir,
  el caso que la propuesta dice debe ser `probe.decode_errors_high` / `indeterminate`.

También se comprobó el tope de salida estándar: con `valid.ts` (salida JSON de 54.813 bytes
para N=200), `outLim=50000` devuelve `err=short write`; con `outLim=262144` devuelve
`err=<nil>`.

**Consecuencia técnica.**
Un fixture con corrupción severa que genera más de 4 KiB de `stderr` no llega a evaluar
`E/U`. Termina en `probe.failed` (`ClassFormat`) y, al no estar truncado el prefijo, puede
terminar en `format_error` en lugar de `indeterminate` con `probe.decode_errors_high`.
Además, el fallo depende de `stderr`, que la propuesta declara excluido de toda decisión.
Un segundo defecto del mismo `limitedWriter` es que el exceso de `stdout` no se convierte
en un error de límite tipado: si se corrigiera para devolver el largo original, una salida
recortada podría producir un JSON ilegible (`probe.bad_json`) en lugar de una evidencia de
presupuesto insuficiente.

**Corrección propuesta.**
Separar el comportamiento de ambos flujos:

1. Para `stderr`, usar un sumidero que acepte todos los bytes y solo conserve un prefijo
   acotado (o corregir `Write` para devolver siempre `len(original)`), de modo que escribir
   más de 4 KiB nunca haga fallar `exec.Cmd`.
2. Para `stdout`, registrar explícitamente si se superó el tope y devolver un resultado
   tipado de límite (`probe.output_truncated` o equivalente) que el validador clasifique
   como evidencia insuficiente/`indeterminate`, nunca como `probe.failed` de formato.
3. Añadir una prueba con un fixture cuyo `stderr` supere 4 KiB y otra cuyo JSON supere
   `limits.probe_output_bytes`, verificando que no se emite `format_error` por esa causa.

---

### B2 — El ratio global `E_total / U_total` se diluye con audio limpio y depende de `-read_intervals %+#N`

**Hallazgo.**
La propuesta define `U_total = Σ U`, `E_total = Σ E`, `ratio = E_total / U_total`
(`DEF-03-propuesta-contractual.md:179-186`) y usa `-read_intervals "%+#N"` con un tope
global de paquetes (`:166-167`). El tope es global entre todas las pistas, de modo que el
denominador incluye audio limpio y el número de paquetes de video muestreados depende de
cuántos paquetes de audio entren en la misma ventana.

**Archivo y línea exacta.**
- `docs/auditoria/DEF-03-propuesta-contractual.md:166-167`: alcance de `-read_intervals`.
- `DEF-03-propuesta-contractual.md:179-186`: definición de `U`, `E`, `U_total`, `E_total`
  y `ratio`.
- `DEF-03-propuesta-contractual.md:193-198`: umbrales de veredicto.
- `internal/config/config.go:115-126`: `Validation` contiene el umbral, pero la propuesta
  añade la muestra y el mínimo como variables nuevas.

**Evidencia.**
Se probó `/tmp/opencode/def03-review/midgop.ts`, un TS con video H.264 y audio AAC que
comienza a mitad de GOP, con la misma invocación propuesta para distintos N:

| N | Video P/F | Video E | Audio U | `U_total` | `E_total` | `ratio` | Resultado propuesto |
|---:|---:|---:|---:|---:|---:|---:|---|
| 50 | 9 / 0 | — | 41 | 41 | 0 | 0 | pista de video excluida; `U_total < 50`, no evaluable |
| 100 | 19 / 10 | 9 | 81 | 100 | 9 | 0.09 | `> 0.05`: `probe.decode_errors_high`, `indeterminate` |
| 150 | 27 / 18 | 9 | 123 | 150 | 9 | 0.06 | `> 0.05`: `probe.decode_errors_high`, `indeterminate` |
| 200 | 36 / 27 | 9 | 164 | 200 | 9 | 0.045 | `≤ 0.05`: `play.decode_errors_low` si L5 avanza |
| 300 | 55 / 46 | 9 | 245 | 300 | 9 | 0.03 | `≤ 0.05`: `play.decode_errors_low` si L5 avanza |

También se comprobó que con `-read_intervals %+#200` sobre `long.ts` se obtienen
exactamente 37 paquetes de video + 163 de audio = 200 paquetes totales, y sobre `many.ts`
(7 pistas) 200 paquetes + 200 frames = 400 elementos. El tope no es por pista.

**Consecuencia técnica.**
El mismo contenido puede clasificarse como `indeterminate` o
`functional_with_warnings` según `validate.decode_sample_packets` y según la proporción de
paquetes de audio. Un error de video se diluye en un denominador dominado por audio; y un
corte sin keyframe puede quedar por debajo del 5 % al ampliar la ventana. El resultado no
es estable frente a una variable de configuración que la propuesta presenta como simple
muestra.

**Corrección propuesta.**
Definir la métrica por pista (o al menos calcular `E_t/U_t` por pista y aplicar el umbral
a la peor pista medida, con un mínimo de unidades por pista), o documentar y justificar
explícitamente una métrica global ponderada. Añadir pruebas de:
- una pista de audio limpia abundante que no debe ocultar un error de video;
- el mismo fixture con varios valores de N;
- una pista con `U_t < mínimo` que no se evalúa pero no contamina a las demás.

---

### B3 — La coincidencia por existencia de frame a igual PTS oculta frames faltantes con PTS duplicados

**Hallazgo.**
La propuesta considera decodificado un paquete si existe un frame de la misma pista con
PTS coincidente dentro de 1 ms (`DEF-03-propuesta-contractual.md:181-183, 235-236`).
La existencia no distingue cuántos paquetes y cuántos frames hay en ese PTS: si otro
paquete o segmento repite el timestamp, un frame ausente queda cubierto por el duplicado.

**Archivo y línea exacta.**
- `docs/auditoria/DEF-03-propuesta-contractual.md:181-183`: regla de coincidencia.
- `DEF-03-propuesta-contractual.md:235-236`: repetición normativa de la regla.
- `DEF-03-propuesta-contractual.md:181-186`: cálculo de `E`.

**Evidencia.**
`/tmp/opencode/def03-review/concat.ts` contiene un TS concatenado con PTS repetidos:
en la ventana de 200 paquetes que usa la propuesta hay 17 valores de PTS de video
duplicados y 75 de audio duplicados. Se creó
`/tmp/opencode/def03-review/concat_dup_corrupt.ts` copiando `concat.ts` y poniendo a cero
los bytes 568–571 (0-based), dentro del paquete TS que comienza en la posición 564.

Resultado con la invocación propuesta y `N=200`:

- `concat.ts` original: video `P=37, F=37, E_set=0`; audio `P=163, F=163`.
- `concat_dup_corrupt.ts`: video `P=36, F=27, stderr=1314 bytes`; el déficit real es de
  9 frames (`P - F` por PTS), pero la regla de existencia da `E_set=0` porque los PTS
  faltantes reaparecen en el segundo segmento concatenado. `ratio=0`.

**Consecuencia técnica.**
La métrica puede reportar `E=0` y dejar el canal como funcional aunque falten 9 frames y
ffprobe haya emitido errores de decodificación. El enunciado de la propuesta "un paquete
está decodificado si existe un frame..." no cubre la multiplicidad de PTS, que es normal
en concatenaciones, discontinuidades y algunos empaquetados.

**Corrección propuesta.**
Comparar cuentas por timestamp en vez de pertenencia a un conjunto: para cada PTS de
paquete computable, contar frames coincidentes y sumar a `E` el déficit
`max(0, paquetes_en_PTS - frames_en_PTS)`, o emparejar por orden cuando el contenedor lo
permita. Añadir una prueba de regresión con PTS duplicados y un frame faltante en uno de
los duplicados.

---

### B4 — El camino `ratio > umbral` no está especificado de forma compatible con los consumidores actuales

**Hallazgo.**
La propuesta exige que, por encima de `validate.decode_error_ratio`, L4 no conceda
evidencia (`probe.decode_errors_high`), el canal no alcance L5 y quede `indeterminate`
(`DEF-03-propuesta-contractual.md:196-198, 246-248`). Sin embargo, no define cómo debe
devolver `l4File` ese resultado ni cómo lo propagan los llamadores actuales.

**Archivo y línea exacta.**
- `docs/auditoria/DEF-03-propuesta-contractual.md:295-297`: solo dice que `l4File`
  "devuelve L4 no válida (`probe.decode_errors_high`) por encima del umbral".
- `internal/app/validator.go:474-499`: `l4File` solo devuelve error si la clase es
  `ClassFormat`; en otro caso devuelve `(0, nil)`.
- `internal/app/validator.go:435-439`: `inspectDirect` devuelve el error cuando está
  presente y el prefijo no está truncado; si el error es `ClassFormat`, el estado puede
  terminar en `format_error`, no `indeterminate`.
- `internal/app/validator.go:263, 319, 380`: los llamadores de HLS/DASH ignoran el error
  de `l4Media`/`l4Bytes` y deciden únicamente por `tracks == 0`.
- `internal/media/probe.go:150-157`: `Probe` actualmente siempre devuelve las pistas
  detectadas si el JSON es válido, sin un resultado de rechazo por ratio.

**Consecuencia técnica.**
Si la implementación devuelve un error `ClassFormat` para `probe.decode_errors_high`, un
archivo local o prefijo no truncado termina en `format_error` (regla 3) en contra de la
regla 7 de `indeterminate`. Si devuelve `tracks > 0` con error, HLS/DASH ignoran el error
y pueden continuar a L5. Si devuelve `tracks == 0` y `nil`, los llamadores HLS/DASH se
detienen, pero debe quedar explícito en la propuesta y en las pruebas.

**Corrección propuesta.**
Fijar el contrato de salida de `l4File`/`Probe` para el ratio alto: registrar la evidencia
`probe.decode_errors_high`, devolver `0` pistas y no devolver un error `ClassFormat` (o
introducir un estado/error no-format específico que los tres caminos de HLS/DASH/directo
clasifiquen como `indeterminate`). Añadir pruebas para directo completo, directo truncado,
HLS y DASH, comprobando que nunca se llega a L5 ni a `format_error` por este motivo.

---

## Observaciones técnicas

### O1 — Estructura JSON de ffprobe: sin fallback para salidas separadas

**Hallazgo.**
La propuesta parsea `streams` y `packets_and_frames` (`DEF-03-propuesta-contractual.md:278-279,
293-294`). Con ffprobe 9.0.2 se verificó:

- `-show_streams -show_packets -show_frames`: claves superiores
  `['packets_and_frames', 'programs', 'stream_groups', 'streams']`; los elementos de
  `packets_and_frames` llevan `type: "packet"` o `type: "frame"`.
- Solo `-show_packets`: claves `['packets', 'streams']`.
- Solo `-show_frames`: claves `['frames', 'streams']`.

No hay validación de versión de ffprobe ni fallback para `packets`/`frames` separados.
`ffprobe.path` es configurable (`internal/config/config.go:370-372`), y la propuesta no
fija una versión mínima en el contrato.

**Consecuencia técnica.**
Con otra versión de ffprobe que devuelva arrays separados pero JSON válido, el parser
obtiene `packets_and_frames` vacío: `U_total=0`, la medición no se evalúa y no se emite
advertencia ni error, silenciando la métrica. No contradice que el entorno medido use
9.0.2, pero sí la robustez esperada ante una opción/herramienta no soportada.

**Corrección propuesta.**
Aceptar tanto `packets_and_frames` como `packets`/`frames` separados (unificando por
`stream_index` y `type`), o declarar y validar una versión mínima de ffprobe y emitir una
evidencia explícita de salida no reconocida cuando falte la clave esperada.

---

### O2 — `-err_detect explode` no detecta todos los errores; el determinismo observado no es garantía universal

**Hallazgo.**
La propuesta afirma que `-err_detect explode` hace que un error de decodificación se
manifieste como ausencia del frame correspondiente (`DEF-03-propuesta-contractual.md:162-165,
304-312`). La observación local confirma el caso de corrupción leve de video (`mild_video.ts`:
`E/U=1/200` con `explode` y `E=0` sin la opción), pero no confirma que sea una garantía
general.

**Evidencia.**
- Repetibilidad: `mild_video.ts` con `explode` produjo 5 ejecuciones consecutivas con el
  mismo JSON (SHA-256 prefijo `d4f41201e6be`) y `stderr` de 244 bytes; `valid.ts` y
  `long.ts` dieron `E=0`.
- Falso negativo observado: al mutar 3 bits de `valid2.ts` (MPEG2/MP2) con el generador
  local `fuzz.py`, el seed 4 produjo `stderr` de 60 bytes con
  `[mpeg2video] Warning MVs not available`, pero `E=0` y `U=49`. Otras mutaciones del
  mismo ensayo dieron `E=1` o `E=0` sin mensajes.
- También se observó `mp2_audcor.ts` con audio MP2 corrompido sin mensajes ni frames
  faltantes (`E=0`, `stderr=0`).

**Consecuencia técnica.**
`E=0` debe interpretarse como "no se observaron frames faltantes en esta muestra", no como
"no hubo errores de decodificación". La detección depende del códec, del tipo de
corrupción, de la versión de ffprobe y del decodificador. No se puede prometer mediante
esta métrica una cobertura total de errores sin leer `stderr` (lo que la propuesta prohíbe
correctamente).

**Corrección propuesta.**
Ajustar la redacción normativa a la limitación observada, añadir un caso de control que
documente un falso negativo conocido y evitar que las pruebas o el contrato presenten
`E=0` como demostración de ausencia total de errores. Si el requisito del owner exige
detectar todos los errores, la métrica por frames no alcanza ese objetivo y debe abrirse
una decisión separada.

---

### O3 — Pistas sin frames: exclusión del ratio y cobertura de `play.track_missing`

**Hallazgo.**
La propuesta excluye del ratio a toda pista sin al menos un frame decodificado
(`DEF-03-propuesta-contractual.md:176-178, 237-238`) y afirma que esas pistas "siguen
rigiéndose por L4/`play.track_missing`". En el código actual `play.track_missing` solo se
emite en `inspectMaster` cuando el manifiesto declara `DeclaredTracks >= 2` y se
decodifican menos pistas que las declaradas (`internal/app/validator.go:267-270`); no
existe emisión equivalente en `inspectDirect`.

**Evidencia.**
- `valid_audio_dead.ts`: video `U=20,E=0`; audio `P=0,F=0`, excluido; `E/U=0`.
- `long_audio_dead.ts`: video `U=100,E=0`; audio `P=1,F=0`, excluido; `E/U=0`.
- En un TS directo sin manifiesto, la pista de audio muerta no entra en
  `play.track_missing` y el video puede sostener L5; el canal puede quedar `functional` sin
  advertencia.

**Consecuencia técnica.**
La frase de la propuesta no es cierta para streams directos: una pista completamente no
decodificada puede desaparecer del ratio y no producir advertencia. Esto puede ocultar un
audio muerto en un TS directo.

**Corrección propuesta.**
Decidir si una pista A/V declarada por el contenedor y con cero frames en la muestra debe
producir una advertencia/evidencia propia en directo (por ejemplo, una extensión explícita
de la condición de `play.track_missing` o una regla nueva documentada en doc 02 §4.1).
Como mínimo, documentar la limitación y añadir una prueba de directo con pista muerta.

---

### O4 — `play.slow_start`: precisión del plazo efectivo y puntos de captura de `FirstByte`

**Hallazgo.**
La definición de `TTFB` por intento exitoso (`DEF-03-propuesta-contractual.md:32-56,
69-81, 104-117`) es implementable sin tocar la política SSRF, redirecciones o timeouts:
el inicio del intento puede registrarse en `transport.Get`/`GetDetailed`
(`internal/transport/transport.go:194-238, 244-282`) y el observador del cuerpo fija
`FirstByte` en la primera lectura con `n>0`. `FetchResponse` hoy no tiene el campo
(`internal/contract/contract.go:438-443`), `localGet` y `prefetchedFetcher` devuelven cero
(`internal/app/validator.go:41-77`), `GetDetailed` devuelve `http.NoBody` en no-2xx
(`internal/transport/transport.go:266-274`), y la relectura con `v.get` no debe actualizar
el valor (`internal/app/validator.go:196-204, 1193-1219`). En eso la propuesta es
coherente.

La observación es sobre el plazo: `inspect` crea un único `sniffCtx` con
`transport.read_timeout` antes de llamar a `getSniff` (`internal/app/validator.go:157-166`),
y `getSniff` ejecuta todos los intentos/reintentos y backoff dentro de ese contexto
(`:1230-1242`); `RetryPolicy.Do` además aplica `retry.total_timeout` sobre el contexto
recibido (`internal/transport/transport.go:471-506`). Por tanto
`min(read_timeout, retry.total_timeout)` describe el presupuesto de la secuencia completa
de sniff, no el plazo residual de cada intento individual.

**Consecuencia técnica.**
La condición "el intento terminó con éxito dentro del plazo efectivo" sigue siendo segura
porque un fallo/agotamiento no emite advertencia, pero la justificación del límite
`slow_start_threshold < min(...)` es imprecisa: tras reintentos y backoff el intento
exitoso puede tener menos presupuesto que `read_timeout`. No se detectó un falso positivo
proveniente de esta imprecisión en el diseño, pero puede confundir la implementación y
las pruebas de timeout.

**Corrección propuesta.**
Redactar el plazo como presupuesto de la secuencia de lectura inicial (o definir
explícitamente que se mide por llamada a `Get` con el contexto residual que recibe) y
añadir pruebas con: TTFB bajo el umbral, TTFB sobre el umbral con éxito, timeout antes del
primer byte, error de red, ruta local y `prefetch://`. Verificar que el observador de
cuerpo no altera `CheckRedirect`, la guarda SSRF ni `idleBody`.

---

### O5 — Compatibilidad con las cuatro advertencias existentes

**Hallazgo.**
La propuesta declara que no altera los cuatro productores ya implementados
(`play.variant_degraded`, `play.segment_retry_recovered`, `play.live_edge_short`,
`play.bitrate_deviation`) (`DEF-03-propuesta-contractual.md:7-11, 335-337`). Los campos
nuevos (`FetchResponse.FirstByte`, `ProbeResult.DecodeErrors/DecodeUnits`) son aditivos en
structs; no se detectaron literales posicionales incompatibles en el código revisado.

**Consecuencia técnica.**
El riesgo es de integración: `validator.go` y `contract.go` son compartidos por los cuatro
productores y por HLS/DASH; cualquier cambio en el retorno de `l4File` (ver B4) o en
`limitedWriter` (ver B1) puede alterar sus estados y pruebas.

**Corrección propuesta.**
Mantener sin cambios los cuatro productores y ejecutar la suite completa existente,
incluyendo `TestPlayVariantDegraded`, `TestPlaySegmentRetryRecovered`,
`TestPlayLiveEdgeShort`, `TestPlayBitrateDeviation` y
`TestPlayBitrateDeviationDASH` (`internal/app/validator_test.go:1123, 1176, 1219, 1264, 1354`),
además de las nuevas pruebas de `play.slow_start` y `play.decode_errors_low`.

---

## Evidencia empírica de referencia

Entorno local de la revisión: `ffprobe` 9.0.2 (Termux), Linux/aarch64. Invocación base
de la propuesta:

```text
ffprobe -v error -protocol_whitelist file -print_format json -err_detect explode \
  -show_streams -show_packets -show_frames \
  -show_entries stream=index,codec_type,codec_name:packet=stream_index,pts_time,flags:frame=stream_index,pts_time,best_effort_timestamp_time \
  -read_intervals %+#200 -i <archivo-local>
```

Resultados representativos con la métrica de la propuesta (excluyendo pistas sin frames):

| Fixture | Resultado observado |
|---|---|
| `long.ts` (H.264/AAC válido) | `U=200, E=0`, `ratio=0`, salida 99.525 B, `stderr=0` |
| `valid.ts` (H.264/AAC válido) | `U=108, E=0`, salida 54.813 B |
| `valid2.ts` (MPEG2/MP2 válido) | `U=49, E=0`; por debajo de `decode_min_packets=50` no evalúa |
| `mild_video.ts` (corrupción leve de video) | `E/U=1/200`, `stderr=244 B`, repetible 5/5 |
| `mild_audio.ts` (corrupción leve de audio) | `E/U=2/200` |
| `corrupt.ts` (corrupción severa) | `E/U=7/8`, `ratio=0.875`, `stderr=4532 B` → falla por B1 con tope 4 KiB |
| `midgop.ts` (corte a mitad de GOP) | `ratio` variable entre 0 y 9 % según N (ver B2) |
| `concat_dup_corrupt.ts` (PTS duplicados + corrupción) | `P=36, F=27`, déficit 9, pero `E_set=0` (ver B3) |
| `fuzz.py` seed 4 sobre `valid2.ts` | `stderr` con `Warning MVs not available`, `E=0`, `U=49` (ver O2) |
| `valid_audio_dead.ts` / `long_audio_dead.ts` | audio sin frames excluido; `E/U=0` (ver O3) |

## Decisión recomendada

No aprobar la propuesta tal como está. Corregir B1–B4, decidir el alcance de O1–O3 y
reflejar O4–O5 en el texto normativo y en las pruebas. El enfoque de medir TTFB por
intento y errores de decodificación mediante frames de ffprobe es aprovechable, pero la
propuesta actual no es técnicamente válida para implementación sin esas correcciones.
