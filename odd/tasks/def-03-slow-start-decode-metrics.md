# DEF-03 + DEF-05 + DEF-06 — slow start, decode metrics y cierre documental

Branch: `main` (HEAD `1090fd3`; preservar cambios locales existentes). Delivery: `ask-on-risk`. Test runner: `CGO_ENABLED=0 go test ./... -count=1`.

## Specs

S1. DEF-05: actualizar en `README.md` §15 los checkboxes de aceptación con evidencia reproducible; cada `[x]` debe citar prueba/evidencia y cada `[ ]` restante debe justificarse. Cambio documental, sin tocar `docs/arquitectura/EVOLUCION-ARQUITECTONICA.md`.

S2. DEF-06: sincronizar los nombres de pruebas obligatorias de `docs/fase-1/02-estados-y-advertencias.md` §7 con pruebas reales `func Test...` de la suite, o renombrar las pruebas; toda referencia debe resolver y la suite debe quedar verde.

S3. DEF-03 `play.slow_start`: medir TTFB en `getSniff` sobre el intento HTTP(S) exitoso que entrega el primer byte del cuerpo del recurso de entrada, desde el inicio de `Get`/`GetDetailed` antes de DNS/conexión/TLS hasta el primer byte de la respuesta 2xx final, incluyendo redirecciones internas del intento; excluir intentos fallidos, backoff, relecturas y recursos posteriores. `TTFB=0` significa no observado (local, `prefetch://`, cuerpo vacío o intento fallido). Añadir `FetchResponse.FirstByte time.Duration`; el observador no altera bytes, errores, redirecciones, SSRF, cabeceras ni timeouts. Añadir `validate.slow_start_threshold` (`slow_start_threshold`, default `5s`, validación `>0` y `< min(transport.read_timeout, retry.total_timeout)`). Emitir `play.slow_start` (`playback`, L1) solo si hay TTFB observado, `TTFB > threshold`, intento exitoso dentro del contexto efectivo y el canal alcanza L5; timeout/error conserva estado de error/indeterminado. La relectura con `v.get` no actualiza TTFB.

S4. DEF-03 config/contrato: añadir a `Validation` `SlowStartThreshold`, `DecodeSamplePackets` (default `200`, rango `50–300`), `DecodeMinPackets` (default `10`, rango `5–decode_sample_packets`); validar `limits.probe_output_bytes >= 1024 * decode_sample_packets`; mantener `decode_error_ratio=0.05` (rango `0–1`) por pista. Añadir `ProbeResult.OutputTruncated bool`, `DecodeMetricAvailable bool`, `TrackDecode []ProbeTrackDecode`; `type ProbeTrackDecode struct { StreamIndex int; Type string; Units int; Frames int; Errors int }`; `PlayTrackUnobserved WarningCode = "play.track_unobserved"`.

S5. DEF-03 L4 invocation/writers/JSON: una sola invocación de ffprobe sobre archivo local con `-v error -protocol_whitelist file -print_format json -err_detect explode -show_streams -show_packets -show_frames -show_entries stream=index,codec_type,codec_name:packet=stream_index,pts_time,flags:frame=stream_index,pts_time,best_effort_timestamp_time -read_intervals %+#<validate.decode_sample_packets> -i <local>`. `stderr`: acepta escritura completa (`len(p), nil`), conserva hasta 4 KiB, descarta resto, nunca corta escritura ni causa `probe.failed`/`format_error`, nunca se interpreta. `stdout`: acepta escritura completa, conserva hasta `limits.probe_output_bytes`, marca `truncated`; exceso devuelve `ProbeResult.OutputTruncated=true` sin `ClassFormat`, sin parsear JSON ni usar pistas parciales; `l4File` registra `probe.output_truncated` y devuelve `(0,nil)`, sin `format_error`. Prioridad de causas: timeout `probe.timeout`/`ClassTimeout`; cancelación `ctx.cancelled`; truncado; fallo real de probe existente; `probe.bad_json`; `probe.no_tracks`. Parser acepta `packets_and_frames` (`type: packet|frame`) con preferencia; en su defecto `packets` y `frames` solo si ambos están; elementos desconocidos se ignoran. JSON válido con `streams` sin forma reconocible: `DecodeMetricAvailable=false`, evidencia `probe.decode_metric_unavailable`, sin inferir `E=0`, sin ratio/advertencia/`format_error`; conserva criterio L4 de pistas.

S6. DEF-03 per-track metric: para cada pista `video`/`audio` en `streams`: frames usan `pts_time` numérico o `best_effort_timestamp_time`; `U_t` = paquetes con PTS numérico y `flags` sin `D`; `F_raw,t` = frames con timestamp numérico; `F_t` = `F_raw,t` menos un frame por paquete `D` con PTS numérico, emparejado uno-a-uno con tolerancia 1 ms antes de emparejar computables; `E_t` = paquetes computables sin frame propio usando microsegundos enteros redondeados, ordenación con duplicados y dos punteros con tolerancia `<=1000µs`; frames sobrantes se descartan; frames de paquetes `D` no compensan. `r_t=E_t/U_t` solo con `U_t >= decode_min_packets`; sin ratio global. Clasificación: `F_t=0` excluida del ratio y emite `play.track_unobserved` (`playback`, L4) para toda pista A/V en `streams`, también directo, salvo bloqueo L4 prevaleciente (ratio alto, muestra insuficiente con déficits o salida truncada); nunca `play.decode_errors_low`; no reutilizar/duplicar `play.track_missing`. Para `F_t>0`: `U_t<min & E_t=0` no evalúa ni contamina; `U_t<min & E_t>0` → `probe.decode_sample_insufficient`, L4 sin evidencia, sin L5, `indeterminate`; `U_t>=min & E_t=0` limpia; `U_t>=min & 0<r_t<=ratio` → una sola `play.decode_errors_low` si no hay pista peor y L4 concede evidencia, `functional_with_warnings` solo si L5; `U_t>=min & r_t>ratio` → `probe.decode_errors_high`, L4 sin evidencia, sin `play.decode_errors_low`, sin L5, `indeterminate` (regla 7). Precedencia: alto > insuficiente con déficits > bajo > sin advertencia.

S7. DEF-03 `l4File` propagation/routes: ratio alto añade `probe.decode_errors_high` (nivel Probe, `OK:false`, detalle peor pista), no `probe.ok`, devuelve `(0,nil)`; insuficiente añade `probe.decode_sample_insufficient` y `(0,nil)`; truncado añade `probe.output_truncated` y `(0,nil)`; métrica no disponible añade `probe.decode_metric_unavailable` y no altera criterio de pistas; fallos reales `probe.failed`/`bad_json`/`no_tracks` conservan `ClassFormat`. Con `tracks==0 && perr==nil`, directo completo/truncado, HLS maestro/media y DASH retornan antes de L5 sin `format_error`; guardas condicionadas a `tracks>0` (bitrate deviation, `play.track_missing`, `play.track_unobserved`) no se disparan por ese camino. Emitir `play.track_unobserved` cuando corresponda y L5 no esté bloqueado.

S8. DEF-03 docs: actualizar `docs/fase-1/02-estados-y-advertencias.md` §4.1 y §7 y `docs/fase-1/03-reglas-de-funcionamiento.md` §1 según los bloques exactos de la propuesta aprobada (filas, notas de medición, pruebas obligatorias, claves/rangos, ejemplo JSON y notas). No modificar `docs/arquitectura/EVOLUCION-ARQUITECTONICA.md`.

S9. DEF-03 tests/aceptación: añadir pruebas deterministas `TestPlaySlowStart`, `TestPlayDecodeErrorsLow`, `TestPlayTrackUnobserved`; pruebas unitarias `internal/media` de writers, JSON forms, multiplicidad/reordenamiento/sobrantes/flag D/falso negativo; pruebas de ratio alto en directo completo, directo truncado, HLS maestro/media y DASH; cubrir CA-01..CA-11 de la propuesta. No eliminar pruebas existentes ni cambiar aserciones de los cuatro productores (`TestPlayVariantDegraded`, `TestPlaySegmentRetryRecovered`, `TestPlayLiveEdgeShort`, `TestPlayBitrateDeviation`, `TestPlayBitrateDeviationDASH`).

S10. Verificación final: `CGO_ENABLED=0 go test ./... -count=1`, `go vet ./...`, `gofmt -l .`, `git diff --check`; confirmar D5/L5/SSRF/D6/atomicidad y los cuatro productores; preservar cambios locales preexistentes; no commit/push; no tocar SQLite/evolución.

## Tasks

- T1 — Crear documento de feature y espejo Engram; corregir DEF-05 (`README.md` §15). S1. inline. DONE: §15 reescrito con evidencia reproducible por checkbox; A11 y A20 quedan abiertos con justificación.
- T2 — Corregir DEF-06 (`docs/fase-1/02` §7 nombres de pruebas) resolviendo contra la suite real. S2. inline. DONE: `TestMetadataWarningsDoNotAffectState`, `TestFunctionalRequiresAdvance` y `TestWindowShortRemoved` existen y pasan en `internal/classify`.
- T3 — Contrato y configuración: `FetchResponse.FirstByte`, `ProbeResult`/`ProbeTrackDecode`, `PlayTrackUnobserved`, nuevos campos/defaults/rangos de `Validation` y validación de `probe_output_bytes`. S3,S4. inline. DONE.
- T4 — Transporte: medición TTFB por intento con observador de primera lectura; `Get`/`GetDetailed`. S3. inline. DONE: 4 pruebas de FirstByte.
- T5 — `internal/media`: Settings `DecodeSamplePackets`, invocación ampliada, writers separados con truncado tipado, parser de formas JSON, métrica por pista, `TrackDecode`. S5,S6. inline. DONE.
- T6 — `internal/app/validator.go`: `getSniff` TTFB y `play.slow_start`, propagación L4/`l4File`, emisión `play.decode_errors_low`/`play.track_unobserved`, guardas y rutas. S3,S6,S7. inline. DONE.
- T7 — Pruebas nuevas y fixtures deterministas para CA-01..CA-11. S9. inline. DONE: `internal/app/def03_test.go` (`TestPlaySlowStart`, `TestPlayDecodeErrorsLow`, `TestPlayTrackUnobserved`, `TestPlayDecodeErrorsHighAllRoutes`) y pruebas de `internal/media`. Parcial: CA-04 no incorpora los fixtures originales `midgop.ts`/`concat_dup_corrupt.ts`/`mild_video.ts`/`mild_audio.ts`; cubre las reglas de umbral `U=10/E=1` vs `U=20/E=1`, `U<min` con/sin errores y la multiplicidad en parser.
- T8 — Documentación normativa DEF-03 y verificación final completa. S8,S10. inline. DONE: bloques exactos §1.3/§2.3 aplicados a docs 02 y 03; sin tocar `docs/arquitectura/EVOLUCION-ARQUITECTONICA.md`.

## Log

L1 (original, verbatim): «Cerrar los pendientes de la auditoría de ScannerIPTV: corregir DEF-05 y DEF-06 (inconsistencias documentales) e implementar la remediación contractual aprobada DEF-03 (`play.slow_start`, `play.decode_errors_low`, `play.track_unobserved`, métricas de decodificación por pista, multiplicidad de PTS, manejo de flag D, stdout/stderr acotados, propagación indeterminada que impide L5, preservando productores/rutas/configuración/documentación existentes y pruebas CA-01..CA-11). No modificar `docs/arquitectura/EVOLUCION-ARQUITECTONICA.md`.»

L2 (fecha 2026-12-17): propuesta aprobada por el owner; se implementa sin simplificar semántica ni cambiar aserciones de los cuatro productores. Se preservan cambios locales preexistentes.

L3 (fecha 2026-12-18, cierre): verificación final observada —
`CGO_ENABLED=0 go test ./... -count=1` → 22 paquetes `ok`, 1 sin tests, 0 `FAIL`;
`CGO_ENABLED=0 go vet ./...` → salida vacía, exit 0; `gofmt -l .` → vacío;
`git diff --check` → vacío. Pruebas focalizadas: `TestPlaySlowStart`, `TestPlayDecodeErrorsLow`,
`TestPlayTrackUnobserved`, `TestPlayDecodeErrorsHighAllRoutes`,
`TestBoundedWriterAndStderrOver4KiB`, `TestProbeStdoutOverOutputBytesTruncates`,
`TestParseTrackDecodeJSONForms`, `TestParseTrackDecodeMultiplicityReorderSurplusAndD`,
`TestProbeBadJSONMetricUnavailableAndKnownFalseNegative`, `TestGetFirstByteObservedWithDelayAndRedirect`,
`TestGetFirstByteZeroOnEmptyBody`, `TestGetDetailedFirstByteZeroOnNon2xx`,
`TestRetryFirstByteMeasuresOnlySuccessfulAttempt`, y los cinco productores existentes: todas PASS.
`TestLadderTimeout` requería ajustar su fixture (`slow_start_threshold=100ms` < `read_timeout=300ms`)
por la nueva validación de configuración; pasa tras ese ajuste. Sin commit ni push.

L4 (limitaciones honestas): CA-04 se verifica solo por las reglas de umbral y por pruebas unitarias de
parser, no con los fixtures reales de la propuesta (`midgop.ts`, `concat_dup_corrupt.ts`,
`mild_video.ts`, `mild_audio.ts`) ni con su tabla completa N=10/20/50/100/150/200; la sensibilidad
observacional queda documentada en la propuesta, no re-ejecutada aquí. CA-01/CA-08 usan entrada
sintética controlada (stderr de 4.532 bytes, falso negativo MP2 con stderr no vacío), no un archivo
real corrupto. `TestProbeRealMediaDecodeMetricsIfAvailable` y `TestProbeRealMediaIfAvailable` se omiten
si `ffmpeg`/`ffprobe` no están disponibles; en esta corrida el paquete `internal/media` pasó, pero el
resultado exacto de esas dos pruebas depende del entorno. Las corridas reales siguen siendo la única
evidencia de integración; los mocks solo prueban mecánica.
