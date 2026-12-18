# Verificación final focalizada — N1, N2, N3 y N4

Fecha: 2026-12-18. Repositorio: `/root/ScannerIPTV`, rama `main`, HEAD `1090fd3c84abdc401b00ca0837896a154f26214f`.
Referencia: `docs/auditoria/2026-12-18-correcciones-n1-n4.md`. Alcance: solo N1–N4 y regresiones enumeradas;
no se repitió la auditoría DEF-01…DEF-06 ni se ejecutaron CA-01/CA-04/CA-08. Modalidad: solo lectura;
único archivo creado: este informe. No se modificaron código, documentos, contrato `ClassFormat`, ni se
hizo commit/push.

## 1. Estado inicial y método

Estado inicial verificado: `git status --short` mostraba 18 archivos modificados y 7 rutas no rastreadas,
incluidos los informes de auditoría y el documento de feature. Como la última ronda no produjo un commit,
no existe una frontera de commit que la separe del trabajo previo: se examinó el diff real del árbol de
trabajo frente a HEAD y se acotó la inspección a los archivos declarados en el informe de referencia
(`README.md`, `internal/app/validator.go`, `internal/app/validator_test.go`, `internal/app/def03_test.go`,
`internal/transport/transport_test.go`, `internal/e2e/d5_test.go`). Los hallazgos se verificaron leyendo
código y ejecutando pruebas propias; no se aceptó el informe anterior como suficiente.

## 2. Hallazgos confirmados

### N1 — `play.decode_errors_low` solo después de L5

**Código verificado.**

- `revPlan` contiene `decodeLow *contract.Warning` (`validator.go:118-120`).
- `l4File` calcula la métrica y construye la advertencia en `decodeLow`, sin escribir en `warns`
  (`validator.go:577-586`). El resultado provisional se propaga por `l4Bytes`, `l4Media`, `l4Direct` y las
  cuatro rutas de `inspect`; cada `revPlan` devuelto conserva el puntero (`validator.go:243-254`).
- `validate` incorpora la advertencia únicamente si el estado final es `functional` o
  `functional_with_warnings`, y reclasifica (`validator.go:165-171`). Con `indeterminate`, `unstable` o
  cualquier estado de error no se añade.
- `play.track_unobserved` sigue emitiéndose en L4 porque doc 02 §7 lo prevé también en `indeterminate`;
  no forma parte de N1.

**Pruebas propias.** `TestPlayDecodeErrorsLowRequiresL5` pasa sus cuatro subcasos: bajo con L5 emite una
advertencia; bajo sin L5 deja `Verdict.Warnings` vacío y conserva `probe.ok` como métrica provisional; alto
sin L5 y muestra insuficiente sin L5 tampoco dejan advertencias. `TestPlayDecodeErrorsLow` pasa los doce
subcasos anteriores, incluido el de HLS media sin L5.

**Journal.** `internal/app/app.go:218,238` escribe `jr.Verdict(*v)` usando exactamente `v.Warnings`, el
mismo slice que `validate` deja vacío cuando no hay L5. Por la cadena de datos, la advertencia no llega al
journal. No existe una prueba e2e que inspeccione `events.jsonl` para un canal con ratio bajo y sin L5; se
registra como limitación de evidencia directa, no como defecto.

**D5.** La reclasificación ocurre después de añadir una advertencia `playback` sobre un canal que ya tenía
L5. `classify.Export` sigue dependiendo solo del estado (`functional` → exportable;
`functional_with_warnings` → solo con `--include-warnings`). `TestD5ExportMatrix` y
`TestDiscontinuityIntegrationL5RevalidationD5` pasan con medios reales generados por `ffmpeg`.

**Cuatro rutas.** La verificación de emisión con L5 ejecutada es directa local; HLS maestro/media y DASH
se verificaron por el cableado idéntico del puntero `decodeLow` y por `TestPlayDecodeErrorsHighAllRoutes`
(cuatro rutas, bloqueo alto). No hay un caso de ratio **bajo con L5** ejecutado para HLS maestro/media y
DASH; se anota como discrepancia de cobertura.

### N2 — Advertencia ligada al tramo medido

**Código verificado.** `continuousRunForL5At` devuelve el tramo y su índice inicial
(`validator.go:802-816`); `continuousRunForL5` delega en él, por lo que la selección de DEF-01/DEF-02 no
cambió. `measuredAfterDiscontinuity` exige `start > 0` y marca en ese índice (`validator.go:827-829`).
`l5Segments` usa el mismo `runStart` para seleccionar los dos segmentos descargados y para decidir la
advertencia (`validator.go:968-997`). En revalidación,
`fetchManifestSegmentsWithRun` devuelve el índice del tramo que realmente acumula
(`validator.go:1251-1292`) y `revalidateManifest` lo usa para HLS maestro y media
(`validator.go:1161-1166`, `1179-1184`).

**URLs observadas.** `recordingFetcher` registra las peticiones. Las pruebas propias demuestran:

- salto en índice 2 → se piden `s0,s1` (tramo previo) y no hay advertencia;
- primer tramo de un segmento + salto en índice 1 → se piden `s1,s2` y hay advertencia;
- salto en índice 3 → se piden `s0,s1`, sin advertencia;
- salto en índice 0 → se piden `s0,s1`, sin advertencia;
- sin salto → se piden `s0,s1`, sin advertencia;
- revalidación con salto en índice 2 → `s0,s1`, sin advertencia; con salto en índice 1 → `s1,s2`, con advertencia.

Todos los subcasos pasan. Las pruebas de DEF-01/DEF-02 y de revalidación anteriores también pasan tras el
ajuste de expectativas; la selección de un solo segmento posterior sigue rechazándose.

### N3 — README A20

`README.md:775-781` mantiene A20 como `[ ]`, afirma que DEF-04 quedó corregido y verificado, y atribuye el
estado abierto a la evidencia original de CA-01/CA-04/CA-08 ya a la revisión de N1–N4. No se marca ninguna
evidencia pendiente como completada: los tres CA siguen descritos como no disponibles. Los demás checkboxes
no se tocaron en esta ronda.

### N4 — TTFB determinista

El test usa cuatro canales (`firstStarted`, `releaseFirst`, `secondStarted`, `releaseSecond`) y compuertas
de 300 ms y 80 ms. Ejecuta `RetryPolicy.Do` en goroutine, espera a cada intento y libera las compuertas en
orden. Las aserciones son relativas: `FirstByte >= successHeld` y
`FirstByte < total - failedHeld/2`. No hay umbral absoluto de velocidad. El primer byte se mide en el
cuerpo del intento exitoso; el intento fallido solo aporta `total`. Resultados propios: 20/20 aislada,
3/3 en grupo concurrente con `internal/media`, `internal/classify`, `internal/config` e
`internal/contract`, y 10/10 adicionales. La semántica de producción (`firstByteBody`) no cambió.

## 3. Pruebas propias ejecutadas

```text
CGO_ENABLED=0 go test ./internal/app -run 'TestPlayDecodeErrorsLow|TestPlayDecodeErrorsLowRequiresL5|TestPlayTimestampDiscontinuityMeasuredRun|TestRevalidateDiscontinuityUsesMeasuredRun|TestL5SegmentsDeclaredDiscontinuity|TestL5SegmentsInternalDiscontinuityGeneratesWarning|TestL5SegmentsUndeclaredDiscontinuityRejected|TestFetchManifestSegmentsDiscontinuityRuns|TestRevalidateManifestDiscontinuity|TestPlayDecodeErrorsHighAllRoutes' -count=1 -> ok
CGO_ENABLED=0 go test ./internal/transport -run TestRetryFirstByteMeasuresOnlySuccessfulAttempt -count=20 -> ok
CGO_ENABLED=0 go test ./internal/media ./internal/transport ./internal/classify ./internal/config ./internal/contract -count=1 (x3, concurrente) -> ok
CGO_ENABLED=0 go test ./... -count=1 -> 22 paquetes ok, 1 sin pruebas, 0 FAIL
CGO_ENABLED=0 go vet ./... -> exit 0
gofmt -l . -> vacío
git diff --check -> vacío
```

## 4. Discrepancias y limitaciones

1. **Cobertura de journal indirecta.** No hay un test e2e que abra `events.jsonl` para un canal con ratio
   bajo y sin L5; la comprobación se apoya en que `app.go` escribe `v.Warnings`, que las pruebas dejan vacío.
   No es un defecto de N1, pero la evidencia no es directa sobre el artefacto.
2. **Ratio bajo con L5 en HLS/DASH.** No existe un subcaso ejecutado con ratio bajo y L5 en HLS maestro,
   media HLS o DASH; se verificó el cableado del puntero y la ruta alta en esas cuatro rutas. Discrepancia
   de cobertura, no de comportamiento observado.
3. **Comentario interno obsoleto.** `validator.go:962-965` todavía dice «si el manifiesto declara
   discontinuidad y L5 se concede, se emite la advertencia», sin la condición «tramo posterior». El código
   y los contratos son correctos; el comentario no se actualizó.
4. **`hasDeclaredDiscontinuity`** quedó sin uso en producción (solo lo invoca una prueba). Código inerte, sin
   efecto funcional.
5. No se ejecutaron CA-01/CA-04/CA-08 ni se modificó el análisis `ClassFormat`, según las restricciones.

## 5. Regresiones

- DEF-01/DEF-02: pruebas de discontinuidad declarada, subsegmento único rechazado, tramos internos y
  revalidación → PASS.
- DEF-04: cinco pruebas de cotas/descartes tipados en `internal/discovery` → PASS.
- D5 y L5: `TestD5ExportMatrix`, `TestDiscontinuityIntegrationL5RevalidationD5` y pruebas de avance en
  `internal/app`/`internal/media` → PASS. No se rebajó L5.
- SSRF/cross-origin y D6: `TestCrossOrigin*`, `TestSecurityJournalURLRedaction`,
  `TestGetLoopbackBlockedByDefault` incluidos en la suite → PASS.
- Atomicidad: `TestPublish*`, `TestRandomHexNoConstantFallback` → PASS.
- Cuatro productores: las cinco pruebas nombradas → PASS. Los hunk headers del diff
  (`git diff -U0 HEAD -- internal/app/validator_test.go`) muestran que la última ronda no tocó sus rangos.

## 6. Veredicto

**APROBADO CON OBSERVACIONES.**

N1, N2, N3 y N4 están corregidos y verificados con pruebas propias, incluida ejecución bajo concurrencia
para N4. No se encontró regresión en D5, L5, SSRF, D6, atomicidad ni en los cuatro productores; DEF-01,
DEF-02 y DEF-04 siguen corregidos. Las observaciones de cobertura y el comentario interno obsoleto no
reabren los hallazgos, pero deben resolverse antes de declarar una cobertura exhaustiva.

No se modificó código ni documentación preexistente; no se hizo commit ni push. Se detiene aquí.
