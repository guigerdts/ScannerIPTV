# Auditoría independiente — DEF-01 a DEF-06

Fecha: 2026-12-18. Repositorio: `/root/ScannerIPTV`, rama `main`, HEAD `1090fd3c84abdc401b00ca0837896a154f26214f`.
Modalidad: revisión de solo lectura de código, pruebas y contratos. Único archivo creado: este informe.
No se modificó código ni documentación existente; no se hizo commit ni push.

## 1. Alcance y método

Se verificó el estado real del árbol de trabajo (18 archivos modificados y 6 rutas no rastreadas frente a
HEAD) sin tomar como suficiente el informe previo de OpenCode ni el documento de feature. Se leyeron los
contratos normativos (`SPEC.md`, `AGENTS.md`, `docs/fase-1/01`–`03`, `README.md` §11/§15/§19), la propuesta
contractual DEF-03, su revisión técnica (B1–B4, O1–O5) y el código implicado. Se ejecutaron pruebas propias
focalizadas, la suite completa, `go vet`, `gofmt -l` y `git diff --check`. Dos ejes de revisión independientes
(estándares y especificación) se usaron solo como pistas: todo hallazgo aquí fue reverificado contra código,
contrato o ejecución real.

Limitación metodológica: los fixtures originales de la revisión técnica residían en
`/tmp/opencode/def03-review` y `/tmp/opencode/def03-probe`; ambos directorios están ausentes, no hay archivos
`.ts` en el repositorio ni generador `fuzz.py` versionado. Por tanto CA-01, CA-04 y CA-08 no pudieron
reproducirse con los insumos originales. No se aceptaron mocks como sustituto y no se inventaron resultados.

## 2. Veredicto

**APROBADO CON OBSERVACIONES.**

Las correcciones centrales de DEF-01, DEF-02, DEF-03, DEF-04, DEF-05 y DEF-06 están presentes y la suite
completa pasa. No se encontró regresión en D5, L5, SSRF, D6, atomicidad ni en los cuatro productores.
Impiden la aprobación plena: dos desviaciones normativas nuevas en la emisión de advertencias, una
justificación documental obsoleta, un test de temporización intermitente y tres evidencias especiales
pendientes por ausencia de los fixtures originales.

## 3. Hallazgos corregidos (verificados)

| Ítem | Verificación independiente |
|---|---|
| DEF-01 | `continuousRunForL5` exige un tramo contiguo de ≥ 2 segmentos. El subcaso «un solo segmento posterior válido se rechaza» de `TestL5SegmentsDeclaredDiscontinuity` pasa; la evidencia `advance.insufficient_window` aparece. Corregido. |
| DEF-02 | `fetchManifestSegments` y `revalidateManifest` separan tramos por discontinuidad declarada en cualquier índice. `TestFetchManifestSegmentsDiscontinuityRuns`, `TestRevalidateManifestDiscontinuityDuringRevalidation` y `TestRevalidateManifestDiscontinuityIndexZeroAndInternal` pasan. Corregido en la medición; véase N2 para la advertencia. |
| DEF-04 | `discardByLimit` registra motivos tipados, contadores y procedencia redactada (`internal/discovery/run.go:778-878`); cinco pruebas de cotas pasan (`TestRunMaxDepthRecordsOmittedReferences`, `TestRunMaxCandidatesRecordsRemainingCandidates`, `TestRunRepositoryExpansionTruncationReported`, `TestRunDepthTruncationRedactsSensitiveReferences`, `TestRunTruncationDetailIsBoundedWithSummary`). Corregido en lo funcional. |
| DEF-05 | `README.md` §15 cita pruebas concretas para cada `[x]`; A11 y A20 permanecen abiertos con justificación. Parcialmente corregido: véase N3. |
| DEF-06 | `TestMetadataWarningsDoNotAffectState`, `TestFunctionalRequiresAdvance` y `TestWindowShortRemoved` existen en `internal/classify/classify_test.go` y pasan. Toda referencia `Test…` en los documentos 02/03 resuelve a una función real; no aparece `play.window_short` en fuentes Go. Corregido. |
| DEF-03 núcleo | TTFB por intento con `firstByteBody` (`internal/transport/transport.go:288-312`), `getSniff` conserva solo el intento exitoso (`validator.go:1378-1380`), la relectura no lo actualiza; writers acotados y truncado tipado; `packets_and_frames`/`packets`+`frames`; métrica por pista con multiplicidad, flag `D` y tolerancia 1 ms; precedencia alto > insuficiente > bajo; `(0,nil)` sin `format_error` en las cuatro rutas; `play.track_unobserved` distinto de `play.track_missing`; configuración y bloques normativos aplicados. Implementado conforme a la propuesta revisada, salvo N1. |

## 4. Defectos nuevos confirmados

### N1 — `play.decode_errors_low` se emite sin L5 (MEDIO)

El contrato exige que la condición incluya «y L5 avanza» (`docs/fase-1/02-estados-y-advertencias.md:141`;
propuesta §2.3, fila de reemplazo) y la prueba obligatoria exige un «stream apto para L5» (`doc 02:277`).
`l4File` añade la advertencia en L4 (`internal/app/validator.go:551-558`), antes de que exista evidencia de
avance. El subcaso «ratio bajo sin L5» de `internal/app/def03_test.go:342` verifica explícitamente que el
veredicto es `indeterminate` **con** la advertencia presente. El estado y D5 son correctos (indeterminate no
se exporta), pero el journal y el `Verdict.Warnings` registran una advertencia `playback` que la condición
normativa no autoriza. `play.slow_start` sí está condicionado al estado final (`validator.go:145-160`), lo
que acentúa la asimetría. Corrección: retener la advertencia hasta confirmar L5 o reformular la fila normativa.

### N2 — `play.timestamp_discontinuity` se emite aunque L5 se midió antes del salto (MEDIO)

La fila normativa exige «avance medible **después del salto**» (`docs/fase-1/02-estados-y-advertencias.md:138`).
`l5Segments` elige el primer tramo contiguo con dos segmentos (`continuousRunForL5`, `validator.go:753-789`);
si la discontinuidad está en el índice 2 o posterior, mide `[segs0,segs1]`, es decir, el tramo **previo**, y
sin embargo emite la advertencia cuando `hasDeclaredDiscontinuity(segs)` es verdadero (`validator.go:944`).
Lo mismo hace la revalidación (`validator.go:1176`). El subcaso «discontinuidad antes del tercero conserva el
tramo previo» de `TestL5SegmentsDeclaredDiscontinuity` consolida ese resultado. Es un efecto colateral de la
corrección de DEF-01/DEF-02: la medición se volvió correcta, la semántica de la advertencia quedó
incoherente con el contrato.

### N3 — Justificación obsoleta de A20 en README (BAJO)

La propuesta describe DEF-04 como «previamente cerrado» (`DEF-03-propuesta-contractual.md:17-18`) y el código
y las cinco pruebas citadas en §3 acreditan el cierre. Sin embargo `README.md:775-777` mantiene A20 abierto
afirmando que «DEF-04 … sigue abierto». `AGENTS.md` establece que el estado del producto vive solo en
README. El checkbox podría seguir abierto por otras observaciones, pero no por ese motivo.

### N4 — Prueba de temporización intermitente bajo carga (BAJO / riesgo)

`TestRetryFirstByteMeasuresOnlySuccessfulAttempt` (`internal/transport/transport_test.go:573-609`) exige
`FirstByte < 40 ms`. En una ejecución concurrente con `internal/media` falló con `FirstByte=71,45 ms`
(`total=146 ms`); aislado pasó 20/20 y en tres repeticiones posteriores del mismo grupo pasó 3/3. La
implementación de TTFB es correcta (el reloj se toma dentro de cada `Get`), pero el umbral de la aserción es
demasiado ajustado para un entorno con `ffprobe` en paralelo. Riesgo de CI rojo intermitente, no defecto de
producto.

### Observaciones no confirmadas como defecto

- HLS/DASH descartan el `*contract.Error` devuelto por `l4Media`/`l4Bytes` (`validator.go:285,341,402`), por
  lo que un `probe.failed` real termina en `indeterminate`, no en `format_error`. La propuesta D4 exige que
  los errores `ClassFormat` reales «se mantengan» en `l4File` (ahí sí se mantienen), pero el diseño previo ya
  ignoraba ese error en manifiestos. Es una ambigüedad de contrato; el control de fallo real solo se prueba
  en la ruta directa (`def03_test.go:603-609`). Requiere decisión, no se cuenta como defecto confirmado.
- `docs/fase-1/02:287-288` afirma que `TestWindowShortRemoved` comprueba también la salida del journal; la
  prueba solo escanea fuentes `.go`. Sobreclaim documental menores; el grep independiente confirma la ausencia.
- `internal/discovery/run.go:1161-1164` contiene un `continue` sin registro tras `url.Parse`, pero
  `CanonicalKey` ya garantiza esquema http(s), host no vacío y puerto válido (`canonical.go:22-67`), así que
  la rama es inalcanzable en la práctica. No se confirma descarte silencioso real.

## 5. Matriz CA-01 a CA-11

| CA | Resultado | Evidencia |
|---|---|---|
| CA-01 | **PENDIENTE** | No existe `corrupt.ts` ni su stderr real de 4.532 bytes. `TestBoundedWriterAndStderrOver4KiB` usa entrada sintética; no se acepta como sustituto. |
| CA-02 | PASS | `TestProbeStdoutOverOutputBytesTruncates` y subcaso «stdout truncado» en app: `OutputTruncated`, `probe.output_truncated`, `(0,nil)`, `indeterminate`. |
| CA-03 | PASS | Subcasos de aislamiento audio/video en `TestPlayDecodeErrorsLow`; `probe.decode_errors_high` no se diluye. |
| CA-04 | **PENDIENTE** | No están `midgop.ts`, `concat_dup_corrupt.ts`, `mild_video.ts`, `mild_audio.ts` ni la tabla N=10/20/50/100/150/200. Solo se verifican reglas de umbral (`U=10/E=1`, `U=20/E=1`, `U<min`) y parser por pista. |
| CA-05 | PASS | `TestParseTrackDecodeMultiplicityReorderSurplusAndD`: duplicados, reordenamiento, sobrantes y flag `D`. |
| CA-06 | PASS | `TestPlayDecodeErrorsHighAllRoutes`: directo local, directo remoto truncado, HLS maestro/media y DASH; sin L5, sin `format_error`; control de fallo real en directo. |
| CA-07 | PASS | `TestParseTrackDecodeJSONForms` y subcaso «metrica no disponible»: ambas formas JSON y estructura no reconocida sin inferir `E=0`. |
| CA-08 | **PENDIENTE** | No está el fixture MP2/seed 4 con `Warning MVs not available`. `TestProbeBadJSONMetricUnavailableAndKnownFalseNegative` es sintético; `TestProbeRealMediaIfAvailable` pasa con clip sano generado, no sustituye el falso negativo original. |
| CA-09 | PASS | `TestPlayTrackUnobserved`: con/sin L5, prevalencia de bloqueos y `play.track_missing` sin duplicar en master HLS. |
| CA-10 | PASS con observación N4 | `TestGetFirstByteObservedWithDelayAndRedirect`, `TestGetFirstByteZeroOnEmptyBody`, `TestGetDetailedFirstByteZeroOnNon2xx`, `TestRetryFirstByteMeasuresOnlySuccessfulAttempt` y ocho subcasos de `TestPlaySlowStart`. |
| CA-11 | PASS | Los cinco productores están presentes y pasan. Son cambios no confirmados frente a HEAD, así que no existe baseline commiteado con el que comparar aserciones. |

## 6. Evidencia reproducible

```text
HEAD: git rev-parse HEAD -> 1090fd3c84abdc401b00ca0837896a154f26214f
Estado: git status --short (18 modificados, 6 no rastreados; ver §1)

CGO_ENABLED=0 go test ./internal/app -run 'TestL5SegmentsDeclaredDiscontinuity|TestL5SegmentsInternalDiscontinuityGeneratesWarning|TestL5SegmentsUndeclaredDiscontinuityRejected|TestFetchManifestSegmentsDiscontinuityRuns|TestRevalidateManifestDiscontinuityDuringRevalidation|TestRevalidateManifestDiscontinuityIndexZeroAndInternal' -count=1  -> ok
CGO_ENABLED=0 go test ./internal/discovery -run 'TestRunMaxDepthRecordsOmittedReferences|TestRunMaxCandidatesRecordsRemainingCandidates|TestRunRepositoryExpansionTruncationReported|TestRunDepthTruncationRedactsSensitiveReferences|TestRunTruncationDetailIsBoundedWithSummary' -count=1 -> ok
CGO_ENABLED=0 go test ./internal/e2e -run 'TestD5ExportMatrix|TestDiscontinuityIntegrationL5RevalidationD5' -count=1 -> ok
CGO_ENABLED=0 go test ./internal/e2e -run 'TestCrossOrigin*|TestSecurityJournalURLRedaction' -count=1 -> ok
CGO_ENABLED=0 go test ./internal/atomicfile -run 'TestPublish*|TestRandomHexNoConstantFallback' -count=1 -> ok
CGO_ENABLED=0 go test ./internal/app -run 'TestPlayVariantDegraded|TestPlaySegmentRetryRecovered|TestPlayLiveEdgeShort|TestPlayBitrateDeviation|TestPlayBitrateDeviationDASH|TestPlayDecodeErrorsLow|TestPlayTrackUnobserved' -count=1 -> ok
CGO_ENABLED=0 go test ./internal/media -run 'TestProbeRealMediaIfAvailable|TestProbeRealMediaDecodeMetricsIfAvailable' -count=1 -v -> ambos PASS (ffprobe real)
CGO_ENABLED=0 go test ./internal/transport -run TestRetryFirstByteMeasuresOnlySuccessfulAttempt -count=20 -> ok (ver N4)

CGO_ENABLED=0 go test ./... -count=1 -> 22 paquetes ok, 1 sin pruebas, 0 FAIL
CGO_ENABLED=0 go vet ./... -> exit 0, sin salida
gofmt -l . -> vacío
git diff --check -> vacío

Búsqueda de fixtures: find /root/ScannerIPTV /tmp/opencode -type f -name '*.ts' -> sin resultados;
ls /tmp/opencode/def03-review, /tmp/opencode/def03-probe -> ambos ausentes;
git log --all --name-only -- '*.ts' -> sin resultados.
```

## 7. Riesgos residuales

1. CA-01, CA-04 y CA-08 carecen de evidencia con los insumos originales; la sensibilidad frente a N y el
   falso negativo MP2 quedan respaldados por la revisión técnica, no re-ejecutados.
2. N1 y N2 contaminan el journal con advertencias no autorizadas por el contrato. No alteran la matriz D5
   porque `classify` decide por estado, pero pueden inducir a error a un operador.
3. N4 puede hacer fallar CI de forma intermitente en ejecuciones con carga.
4. La semisymétrica propagación de `ClassFormat` en HLS/DASH (observación §4) merece una decisión normativa.
5. `-race` no se ejecutó localmente: `android/arm64` no lo soporta; solo CI Linux `.github/workflows/race.yml`.
6. Los productores y gran parte del cambio siguen sin commitear; no hay línea base inmutable para auditorías futuras.

## 8. Condiciones para aprobación plena

1. Condicionar `play.decode_errors_low` a L5 confirmado, o corregir la fila normativa si se decide conservar
   la advertencia en `indeterminate`.
2. Emitir `play.timestamp_discontinuity` solo cuando el avance se midió en el tramo posterior al salto.
3. Aportar los fixtures originales (o equivalentes aceptados por el owner) y re-ejecutar CA-01/CA-04/CA-08,
   además de corregir la justificación de A20 y reforzar el umbral temporal del test de TTFB.

## 9. Cierre

Veredicto: **APROBADO CON OBSERVACIONES**. No se modificó código ni documentación preexistente; no se
realizó commit ni push. Único archivo creado: `docs/auditoria/2026-12-18-informe-auditoria-independiente.md`.
