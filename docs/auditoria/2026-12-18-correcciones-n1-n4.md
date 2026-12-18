# Correcciones N1–N4 e investigación de CA-01/CA-04/CA-08

Fecha: 2026-12-18. Repositorio: `/root/ScannerIPTV`, rama `main`, HEAD de referencia
`1090fd3c84abdc401b00ca0837896a154f26214f`. Este documento es nuevo: no sobrescribe ni modifica
`docs/auditoria/2026-12-18-informe-auditoria-independiente.md` ni ningún otro informe.

## 1. Estado inicial y archivos modificados

Estado inicial observado antes de cualquier edición: 18 archivos modificados y 7 rutas no rastreadas
(incluidos los tres informes de auditoría, la propuesta/revisión de DEF-03 y el documento ODD). Se
preservaron todos los cambios locales y archivos no rastreados. No se ejecutó commit, push, reset,
checkout destructivo ni limpieza.

Modificados en esta ronda:

- `internal/app/validator.go` — N1 y N2.
- `internal/app/def03_test.go` — pruebas N1/N2 y ajuste de una aserción anterior.
- `internal/app/validator_test.go` — ajustes de aserciones N2 y una llamada interna por el nuevo parámetro.
- `internal/transport/transport_test.go` — N4.
- `internal/e2e/d5_test.go` — fixtures reales de la discontinuidad para conservar la intención de D5 bajo N2; las aserciones D5 no se cambiaron.
- `README.md` — N3.
- `docs/auditoria/2026-12-18-correcciones-n1-n4.md` — este informe.

No se tocaron los cuatro productores (`play.variant_degraded`, `play.segment_retry_recovered`,
`play.live_edge_short`, `play.bitrate_deviation`), `docs/arquitectura/EVOLUCION-ARQUITECTONICA.md`,
el contrato normativo, D5 ni la política L5.

## 2. Causa raíz y solución

### N1 — `play.decode_errors_low` condicionado a L5

**Causa.** `l4File` calculaba la métrica por pista y añadía inmediatamente la advertencia `playback` a
`warns`, antes de saber si el canal alcanzaba L5. El subcaso «ratio bajo sin L5» del informe anterior
confirmó un `indeterminate` con la advertencia presente en `Verdict.Warnings` (y por tanto en el journal,
que escribe ese mismo slice según `internal/app/app.go`).

**Solución.** Se separó cálculo de emisión:

- `revPlan` incorpora `decodeLow *contract.Warning` como resultado provisional.
- `l4File` ya no escribe en `warns` para el ratio bajo; construye la advertencia y la devuelve por el
  parámetro `decodeLow`. La métrica (`probe.ok`, detalle del ratio) y el resto de evidencias se conservan.
- El resultado provisional se propaga por las cuatro rutas: directo (`l4Direct`) y HLS maestro/media y
  DASH (`l4Media`/`l4Bytes`), hasta `inspect` y `validate`.
- `validate` incorpora la advertencia solo si el estado final es `functional` o
  `functional_with_warnings`, y vuelve a clasificar. Sin L5 no aparece en `Verdict.Warnings` ni en el
  journal. Las advertencias de ratio alto y muestra insuficiente siguen siendo evidencia L4, sin cambio.
- `play.track_unobserved` se deja sin gating: doc 02 §7 lo define expresamente también para
  `indeterminate`; no era parte de N1.

La precedencia, la clasificación y la matriz D5 no cambiaron: `classify` sigue decidiendo por estado.

### N2 — Advertencia de discontinuidad ligada al tramo medido

**Causa.** `l5Segments` y `revalidateManifest` usaban `hasDeclaredDiscontinuity(segs)`, que solo comprueba
si existe algún salto en el manifiesto. Como `continuousRunForL5` elige el primer tramo con dos segmentos,
un salto en índice 2 o posterior producía L5 sobre el tramo **previo** y aun así emitía
`play.timestamp_discontinuity`, en contra de doc 02 §4.1 («avance medible después del salto»).

**Solución.**

- `continuousRunForL5At` devuelve el tramo elegido **y su índice de inicio**. `continuousRunForL5`
  conserva su firma y delega, de modo que la selección de segmentos que corrigió DEF-01/DEF-02 queda intacta.
- `measuredAfterDiscontinuity(segs, start)` exige `start > 0` y `segs[start].Discontinuity`; la marca en
  el índice 0 sigue sin considerarse salto interno.
- `l5Segments` emite la advertencia solo si `ok` y el tramo medido empieza detrás de un salto declarado.
- `fetchManifestSegmentsWithRun` añade el índice del tramo medido; `revalidateManifest` usa ese índice
  para la misma regla en la segunda ventana. DASH no tiene este marcador y no emite la advertencia por esta vía.

### N3 — A20 en README

Se sustituyó la justificación obsoleta («DEF-04 sigue abierto») por el estado real: DEF-04 quedó corregido
y verificado mediante `discardByLimit` y cinco pruebas de cotas. El checkbox A20 **sigue sin marcar**:
quedan pendientes la evidencia original de CA-01/CA-04/CA-08 y la revisión de esta ronda. Se conservaron
los demás checkboxes.

### N4 — Test de TTFB intermitente

**Causa.** La aserción absoluta `FirstByte < 40 ms` dependía de la velocidad de la máquina; bajo ejecución
concurrente con `internal/media` se observó `71,45 ms`.

**Solución.** La prueba usa cuatro compuertas: el primer intento espera `firstStarted` y se libera solo
después de 300 ms; el segundo espera `secondStarted`, se retiene 80 ms y entonces escribe el primer byte.
La aserción es relativa a esas compuertas y al `total` observado: `FirstByte >= successHeld` y
`FirstByte < total - failedHeld/2`. No se aumentó un umbral arbitrario y no se cambió la semántica de
producción de `FirstByte` (`firstByteBody` sigue midiendo desde el inicio del `Get` del intento exitoso).

## 3. Pruebas nuevas y resultados

| Prueba | Propósito | Resultado |
|---|---|---|
| `TestPlayDecodeErrorsLowRequiresL5` | bajo con L5 emite; bajo/alto/insuficiente sin L5 no dejan advertencias en `Verdict.Warnings`; la métrica provisional sigue en `probe.ok`/evidencia | PASS (4 subcasos) |
| `TestPlayTimestampDiscontinuityMeasuredRun` | registra URLs pedidas y comprueba tramo medido vs. advertencia: salto tras el segundo (sin aviso), primer tramo insuficiente (aviso), índice posterior, índice cero, sin discontinuidad | PASS (5 subcasos) |
| `TestRevalidateDiscontinuityUsesMeasuredRun` | revalidación con avance anterior (sin aviso) y posterior (aviso), demostrando qué segmentos `.ts` se pidieron | PASS (2 subcasos) |
| `TestRetryFirstByteMeasuresOnlySuccessfulAttempt` | sincronización controlada de intentos; TTFB del exitoso, sin contaminación del fallo/backoff | PASS: 20/20 aislada y 3/3 en grupo concurrente; además 10/10 en la ronda final |
| Aserciones ajustadas | `TestPlayDecodeErrorsLow/ratio_bajo sin L5`, dos subcasos de `TestL5SegmentsDeclaredDiscontinuity`, `TestL5SegmentsInternalDiscontinuityGeneratesWarning`, `TestRevalidateManifestDiscontinuityDuringRevalidation` y el fixture real `makeDiscontinuousHLS` | PASS |

Comandos focalizados: `CGO_ENABLED=0 go test ./internal/app -run 'TestPlayDecodeErrorsLow|...' -count=1`
y `CGO_ENABLED=0 go test ./internal/transport -run TestRetryFirstByteMeasuresOnlySuccessfulAttempt -count=20`.

## 4. Regresiones ejecutadas

- `CGO_ENABLED=0 go test ./... -count=1` → 22 paquetes `ok`, 1 sin pruebas, 0 `FAIL`.
- `CGO_ENABLED=0 go vet ./...` → exit 0, sin salida.
- `gofmt -l .` → vacío. `git diff --check` → vacío.
- DEF-01/DEF-02: `TestL5SegmentsDeclaredDiscontinuity`, `TestL5SegmentsInternalDiscontinuityGeneratesWarning`,
  `TestL5SegmentsUndeclaredDiscontinuityRejected`, `TestFetchManifestSegmentsDiscontinuityRuns`,
  `TestRevalidateManifestDiscontinuity…` → PASS.
- DEF-04: cinco pruebas de cotas y descartes tipados en `internal/discovery` → PASS.
- D5 y L5: `TestD5ExportMatrix`, `TestDiscontinuityIntegrationL5RevalidationD5` con medios reales
  generados por `ffmpeg` → PASS. El fixture de discontinuidad se recolocó para que el tramo medido sea el
  posterior al salto; las aserciones de exportación D5 no se modificaron.
- SSRF/cross-origin y D6: `TestCrossOrigin*`, `TestSecurityJournalURLRedaction` → PASS.
- Atomicidad: `TestPublish*`, `TestRandomHexNoConstantFallback` → PASS.
- Cuatro productores: las cinco pruebas nombradas pasan; sus funciones no se editaron en esta ronda.

No se reabrió DEF-01, DEF-02 ni DEF-04; no se debilitó L5 ni se alteró la exportación D5.

## 5. Estado de CA-01, CA-04 y CA-08

**Investigación previa (sin mutar referencias).** `git reflog --all`, `git stash list` y
`git fsck --no-reflogs --unreachable` no muestran los fixtures: ningún blob quebrado contiene magia TS
(`0x47`) ni referencias a `fuzz.py`/`def03-probe`. `/tmp/opencode/def03-review` y
`/tmp/opencode/def03-probe` están ausentes. Los registros de salidas de shell sí conservan datos históricos
(`corrupt.ts` de 49.068 bytes con `stderr` de 4.532 bytes; `fuzz.py` de 3.296 bytes; seed 4 con
`Warning MVs not available`), pero **no los bytes originales**. No se afirma que se recuperaron.

| CA | Estado | Propuesta reproducible (pendiente de aprobación) |
|---|---|---|
| CA-01 | **PENDIENTE** | Generar un TS real con corrupción severa (mismo `ffmpeg`/codec que `corrupt.ts` y mutación controlada de bytes TS) y ejecutar la invocación exacta de L4; capturar `stderr` > 4 KiB, `OutputTruncated=false`, `E/U` alto y ausencia de `short write`/`probe.failed`. Coste estimado: una corrida `ffprobe` ≈ 240 ms y ≈ 30 MB RSS; 2–3 repeticiones. |
| CA-04 | **PENDIENTE** | Generar cuatro TS reales: GOP intermedio, concatenación con PTS duplicados y frame ausente, error leve de vídeo y error leve de audio independientes. Ejecutar N=10/20/50/100/150/200 y documentar **por pista** `U_t/F_t/E_t/r_t` y resultado (`track_unobserved`, `decode_sample_insufficient`, `decode_errors_low`, `decode_errors_high`); nunca ratios globales. Coste: 24 invocaciones secuenciales ≈ 6 s, una a la vez para no superar el presupuesto de memoria. |
| CA-08 | **PENDIENTE** | Reproducir un MP2 real con `Warning MVs not available` y `E=0` (seed 4 o equivalente aprobado), capturando `stderr` completo y la métrica por pista, más un control positivo con déficit. Coste: 6 corridas ≈ 2 s. La limitación de `-err_detect explode` se documenta, no se convierte en error artificial. |

No se declaró PASS ninguno de estos tres casos con fixtures distintos ni con mocks; quedan a la espera de
aprobación del owner y de los insumos originales o equivalentes autorizados.

## 6. Análisis contractual `ClassFormat` (sin cambios)

- **Ruta directa:** `l4File` devuelve el `ClassFormat` real (`probe.failed`, `probe.bad_json`,
  `probe.no_tracks`). Si el prefijo no está truncado, `inspectDirect` lo propaga → regla 3 →
  `format_error`. Si el prefijo está truncado, se conserva como evidencia insuficiente → `indeterminate`.
- **HLS maestro/media y DASH:** `l4Media`/`l4Bytes` devuelven el error, pero los llamadores lo descartan
  (`tracks, _, _`) y deciden por `tracks == 0`. Un fallo real de ffprobe termina en `indeterminate`,
  nunca en `format_error`. El comentario de `inspectDASH` lo justifica: un fallo de decodificación sobre
  un manifiesto válido no debe presentarse como formato inválido.
- **Diferencia:** el mismo error subyacente produce estados distintos según la ruta. La propuesta D4
  exige que los `ClassFormat` reales «se mantengan» en `l4File` (ahí se mantienen), pero no fija su
  propagación al veredicto en manifiestos.

**Alternativas (requieren aprobación antes de tocar código o contrato):**

1. Conservar el comportamiento y documentarlo explícitamente como nota de frontera en doc 02 §3;
   pruebas: un control `probe.failed` por cada ruta asserting `format_error` solo en directo e
   `indeterminate` en manifiestos.
2. Propagar `ClassFormat` en todas las rutas; pruebas: mis cuatro controles esperando `format_error`
   en todos, más regresión D5 (ambos estados quedan sin exportar por defecto).
3. Introducir un código de evidencia no-format propio para fallo de L4 y mapearlo a `indeterminate`
   en las cuatro rutas; pruebas: contrato nuevo, casos por ruta y actualización normativa.

## 7. Riesgos residuales

- CA-01/CA-04/CA-08 siguen sin evidencia original; las propuestas anteriores no han sido ejecutadas.
- La decisión `ClassFormat` queda pendiente; hoy no es regresión, es ambigüedad contractual.
- No hay línea base commiteada para el cambio completo; las aserciones de los cuatro productores se
  verifican en el árbol de trabajo, no contra un commit inmutable.
- `-race` no se ejecuta localmente en `android/arm64`; CI Linux `.github/workflows/race.yml` es la única
  fuente externa.

## 8. Estado final

| Ítems | Estado |
|---|---|
| N1 | Corregido y probado: advertencia baja solo con L5; cuatro rutas; sin residuos en `Verdict.Warnings`/journal. |
| N2 | Corregido y probado: advertencia solo si el avance se midió en el tramo posterior; inicial y revalidación; selection DEF-01/02 intacta. |
| N3 | Corregido: A20 sigue abierto pero ya no atribuye la razón a DEF-04. |
| N4 | Corregido y probado de forma repetida y concurrente; semántica de producción intacta. |
| DEF-01 / DEF-02 | Corregidos, sin reapertura. |
| DEF-03 | Núcleo conforme; N1 resuelto; CA-01/04/08 pendientes. |
| DEF-04 | Corregido y verificado; documentación coherente. |
| DEF-05 / DEF-06 | Corregidos; A20 justificado correctamente; nombres de pruebas resueltos. |
| CA-01 / CA-04 / CA-08 | **PENDIENTES** — fixtures originales no recuperados; propuestas a la espera de aprobación. |
| CA-02/03/05/06/07/09/10/11 | PASS con evidencia determinista y regresiones de la suite. |
| Observación `ClassFormat` | Sin cambios; análisis y alternativas entregadas, decisión pendiente. |

## 9. Comandos reproducibles

```text
git rev-parse HEAD                              -> 1090fd3c84abdc401b00ca0837896a154f26214f
git status --short                              -> cambios locales preservados + este informe

CGO_ENABLED=0 go test ./internal/app -run 'TestPlayDecodeErrorsLowRequiresL5|TestPlayTimestampDiscontinuityMeasuredRun|TestRevalidateDiscontinuityUsesMeasuredRun|TestL5SegmentsDeclaredDiscontinuity|TestRevalidateManifestDiscontinuity' -count=1 -> ok
CGO_ENABLED=0 go test ./internal/transport -run TestRetryFirstByteMeasuresOnlySuccessfulAttempt -count=20 -> ok
CGO_ENABLED=0 go test ./internal/media ./internal/transport ./internal/classify ./internal/config ./internal/contract -count=1 (x3) -> ok
CGO_ENABLED=0 go test ./internal/discovery -run 'TestRunMaxDepthRecordsOmittedReferences|TestRunMaxCandidatesRecordsRemainingCandidates|TestRunRepositoryExpansionTruncationReported|TestRunDepthTruncationRedactsSensitiveReferences|TestRunTruncationDetailIsBoundedWithSummary' -count=1 -> ok
CGO_ENABLED=0 go test ./internal/e2e -run 'TestD5ExportMatrix|TestDiscontinuityIntegrationL5RevalidationD5|TestCrossOrigin*|TestSecurityJournalURLRedaction' -count=1 -> ok
CGO_ENABLED=0 go test ./internal/atomicfile -run 'TestPublish*|TestRandomHexNoConstantFallback' -count=1 -> ok
CGO_ENABLED=0 go test ./... -count=1             -> 22 paquetes ok, 1 sin pruebas, 0 FAIL
CGO_ENABLED=0 go vet ./...                     -> exit 0
gofmt -l .                                     -> vacío
git diff --check                               -> vacío

Búsqueda de fixtures originales:
git reflog --all | head; git stash list; git fsck --no-reflogs --unreachable | head;
find /tmp/opencode -maxdepth 2 -type f \( -name '*.ts' -o -name 'fuzz.py' \) | head;
grep -h 'corrupt.ts\|midgop.ts\|mild_video.ts\|seed 4' /root/.local/share/opencode/shell/*/*.out | head
-> solo registros textuales; bytes originales no recuperados.
```

No se hizo commit ni push. Se detiene aquí a la espera de revisión.
