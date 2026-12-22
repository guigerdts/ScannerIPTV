# Pruebas de aceptación propuestas — correcciones posteriores a v0.3.0

Documento de planificación. Los IDs `P-*` son **propuestos**; ninguna prueba de este documento se presenta como
ejecutada en la planificación. Cuando se nombre una prueba existente se marca explícitamente como **existente**;
las pruebas nuevas son a crear. Las pruebas simuladas (`httptest`/fixtures) solo demuestran mecánica y nunca
sustituyen evidencia de una corrida real autorizada. Las tareas citadas existen en `IMPLEMENTATION_PLAN.md`.

## 1. Niveles de prueba

| Nivel | Definición | No demuestra |
|---|---|---|
| Unitaria | Lógica aislada con entrada controlada | Integración ni funcionamiento real |
| Simulada | Flujo completo con servidor local o fixture sintético | Descubrimiento web ni reproducción real |
| Integración | Componentes reales del repositorio acoplados con recursos locales | Fuentes públicas |
| Recuperación | Interrupción/reanudación real sobre estado persistente | Disponibilidad futura |
| Real | Fuente pública autorizada, ejecutada por el owner | Derechos de redistribución |
| Rendimiento | Medición de tiempo, RSS, CPU, disco en ARM64/PRoot | Corrección funcional por sí sola |
| Seguridad | Efecto observable de SSRF, redacción y permisos | Funcionalidad general |
| Documental | Correspondencia entre documentación y comportamiento/evidencia | Ejecución de código |

Reglas de nivel:
- Una prueba `Simulada` no cuenta como `Integración` ni como `Real`.
- `P-DEF07`, `P-WEB-01`, `P-PAGE-01` (paginación real), `P-L5-01` y `P-DEF23` requieren nivel `Real` o
  `Integración`+`Real` según su fila; un mock local solo cubre la mecánica.
- N-04 es una **hipótesis** hasta ejecutar `-race` en Linux; no se afirma PASS ni FAIL sin esa salida.
- Las migraciones SQLite se prueban sobre copia aislada, nunca sobre datos reales durante la planificación.

## 2. Matriz por defecto y hallazgo

| ID | Defectos | Tarea | Nivel | Procedimiento | Resultado esperado | Evidencia / PASS |
|---|---|---|---|---|---|---|
| P-DEF01 | DEF-01 | T8.3 | Integración | Manifest con discontinuidad declarada; validar L5; prueba existente `TestL5SegmentsDeclaredDiscontinuity` | Dos segmentos posteriores contiguos conceden L5; uno solo no | PASS si la regla se cumple; FAIL si L5 se concede con un segmento |
| P-DEF02 | DEF-02 | T8.3 | Integración | Discontinuidad en índice ≥2; validar y revalidar; existentes `TestL5SegmentsDeclaredDiscontinuity`, `TestRevalidateDiscontinuityUsesMeasuredRun` | Sin `stability.failed` falso; aviso solo si el tramo medido es posterior | PASS si ambos periodos son coherentes |
| P-DEF03 | DEF-03 | T8.3 | Integración | Ejecutar `internal/app`/`internal/media`; existente `def03_test.go`; CA-01/08 y CA-04 | Códigos `play.*` con productor; CA-04 conserva limitación documentada | PASS si productores y límites constan |
| P-DEF04 | DEF-04 | T8.3 | Unitaria | Cotas pequeñas; existente `TestRunMaxDepthRecordsOmittedReferences` y afines | Todo corte registra motivo, contador y redacción | PASS si no hay corte silencioso |
| P-DEF05 | DEF-05 | T9.1 | Documental | Verificar cada `[x]` de README §15 contra comando citado | Cada checkbox con evidencia; `[ ]` justificado; A11/A20 resueltos o aceptados | PASS si ningún `[x]` carece de evidencia |
| P-DEF06 | DEF-06 | T8.3, T9.1 | Documental | Resolver cada `Test...` de docs 02/03 contra la suite; existen tres pruebas reales en `internal/classify/classify_test.go` | Cero referencias huérfanas | PASS si todas resuelven |
| P-DEF07 | DEF-07 | T2.1, T2.2, T2.3 | Integración/Real | Registrar proveedor nuevo sin tocar `run.go`; ejecutar proveedor web real autorizado | Múltiples superficies descubiertas; un proveedor nuevo produce candidato con evidencia | PASS si hay proveedor real autorizado y registro extensible |
| P-DEF08 | DEF-08 | T9.1 | Unitaria | Ejecutar `iptvscan --help` y `catalog --help` | Cero comandos duplicados (`catalog project`/`prune` una sola vez) | PASS si no hay líneas repetidas |
| P-DEF09 | DEF-09 | T9.1 | Integración | `make build` y ejecutar la ruta documentada | `version` funciona desde la ruta documentada | PASS si ruta y docs coinciden |
| P-DEF10 | DEF-10 | T9.1 | Unitaria | Ejecutar `-h`, `--help`, `help` y `cmd --help` | Código 0 y contenido equivalente en las variantes | PASS si son consistentes |
| P-DEF11 | DEF-11 | T1.1, T1.2 | Integración | Corrida con rechazos; sumar proveedores/candidatos/canales/motivos | Totales y fases cuadran | PASS si diferencia = 0 |
| P-DEF12 | DEF-12 | T1.2 | Integración | Corrida con múltiples cotas; leer `reasons` | Cada rechazo tiene motivo y conteo | PASS si ningún rechazo queda sin motivo |
| P-DEF13 | DEF-13 | T1.3, T1.1 | Integración | Corrida con canales; leer `summary.validation` | Estados, niveles y conteos por canal | PASS si cuadra con objetos de canal |
| P-DEF15 | DEF-15 | T4.1 | Integración | Documento con referencias no IPTV; extraer | Estado H3 con motivo y sin H4 | PASS si el hecho queda conservado y explicado |
| P-DEF16 | DEF-16 | T4.3, T1.2 | Integración | Documento con >500 referencias; extraer con cota | `reasons.reference_limit` visible en CLI/reporte/journal | PASS si truncamiento y conteo son visibles |
| P-DEF17 | DEF-17 | T4.2 | Integración | XMLTV/M3U inválido con secreto; parsear | Error con fase, código, posición y muestra redactada; sin secreto | PASS si es seguro y reproducible |
| P-DEF18 | DEF-18 | T2.3 | Simulada + Real | Corpus etiquetado y corrida autorizada; medir precisión y descartes | Métrica publicada y candidatos irrelevantes justificados | PASS si se cumple el umbral acordado por el owner; la mejora por ranking es hipótesis medida, no supuesta |
| P-DEF19 | DEF-19 | T6.1, T1.3 | Integración/Real | Corrida real; verificar artefactos y journal | Entradas, salidas y resultados enlazados y reconstruibles | PASS si el journal permite reconstruir la corrida |
| P-DEF20 | DEF-20 | T6.2 | Integración | Corrida con proveedor; leer journal | Eventos `run_started`, `run_finished`, `provider_query`, `candidate`, `document`, `extraction`, `channel`, `export` | PASS si todos están presentes |
| P-DEF21 | DEF-21 | T6.2 | Unitaria/Integración | Journal generado; verificar secuencias | Únicas y monótonas; cero duplicados (superar 49/50 observado) | PASS si violaciones = 0 |
| P-DEF22 | DEF-22 | T6.1 | Integración | Corrida controlada; comparar CLI vs artefactos | `duration_ms = finished - started` en CLI y artefactos | PASS si diferencia = 0 |
| P-DEF23 | DEF-23 | T8.1, T8.2 | Integración/Real | Descubrimiento real autorizado → journal → catálogo → exportar; no solo `catalog project` | Canales funcionales exportados con metadatos y endpoints bajo D-A4; manifiesto coherente | PASS si el flujo real exporta; FAIL si falla por endpoints/metadatos o URLs redactadas |
| P-DEF25 | DEF-25 | T5.1, T1.1 | Integración | Corrida con >50 canales extraídos; leer reporte | 7.226 objetos en referencia; 50 emitidos; 49 documentos con 7.152 canales limitados/explicados | PASS si ningún canal desaparece sin motivo |
| P-DEF26 | DEF-26 | T5.2, T1.1 | Integración | Corrida con procedencia; verificar aristas | 6.167 nodos con relaciones; sin `parent_id: null` injustificado; cero aristas huérfanas | PASS si el grafo completo es alcanzable |
| P-DEF27 | DEF-27 | T1.2, T1.1 | Integración | Corrida con cotas; CLI + reporte + journal | Uso/límite/motivo por fase visible; 8.153 `budget_exhausted` dejan de ser invisibles en el reporte | PASS si visible y consistente |
| P-DEF28 | DEF-28 | T7.1, T6.2 | Recuperación | Corrida interrumpida; reanudar | Sin colisiones, sin sobrescritura, contadores/grafo consistentes, tareas hijas reencoladas | PASS si la continuidad total se verifica |
| P-D01 | D1 | T6.1, T1.3 | Integración | Comparar `ts_observed` y `ts_written` en eventos controlados | Timestamps separados y verificables; no todos iguales por sellado al escribir | PASS si la separación es observable |
| P-D02 | D2 | T6.1, T1.3 | Integración | Eventos con duración en producción | Todo evento aplicable con `dur_ms > 0` y coherente | PASS si 0/50 deja de ocurrir en corrida de prueba |
| P-D03 | D3 | T6.1 | Integración | Forzar timeout de watchdog con evidencia parcial | Evidencia parcial e intentos se conservan; no se sustituyen por veredicto vacío | PASS si los intentos/evidencia persisten |
| P-D04 | D4 | T6.1 | Integración | Corrida controlada; leer `run.json` | `environment` completo y redactado en `run.json` | PASS si está presente |
| P-D05 | D5 | T6.1 | Integración | Forzar `net.fail`; leer journal | `Detail` redactado conservado en journal | PASS si no se pierde el detalle |
| P-D06 | D6 | T6.1, T1.3 | Integración | Comparar contrato documental con `events.jsonl` | Representación única de nivel y duración; sin divergencia contrato/artefacto | PASS si contrato y artefacto coinciden |
| P-N01 | N-01 | T7.2 | Rendimiento/Integración | Configurar workers y correr | Concurrencia observable >1 con `per_host`/`media_procs` respetados | PASS si hay paralelismo real medido; no basta `concurrency: 8` reportada |
| P-N02 | N-02 | T3.1, T2.1 | Integración | Configurar tipos restringidos y crawlear | Tipos configurados aplicados; mapa fijo eliminado o explícito | PASS si la config cambia el comportamiento |
| P-N03 | N-03 | T3.1 | Integración | Corrida con proveedor y crawler; capturar UA | Un solo User-Agent contractual | PASS si coincide en ambos |
| P-N04 | N-04 | T7.2 | Seguridad/Concurrencia | Linux con `go test -race ./internal/jobs` | Sin data race o hallazgo reproducido | PASS si limpio; `PENDING` si no se ejecuta; la hipótesis no se declara confirmada sin salida |
| P-N05 | N-05 | T8.2 | Integración | Catálogo con permisos; forzar error de manifiesto tras rename | Código de salida y estado coherentes con artefacto publicado | PASS si nunca se contradice el estado publicado |
| P-N06 | N-06 | T8.1 | Unitaria/Integración | Canal con múltiples endpoints y estados mixtos; consultar `ExportCandidates` | Un canal por fila, filtro D5 previo y límite sobre canales únicos | PASS si no hay duplicados ni filas infladas |
| P-N07 | N-07 | T9.1 | Documental | Comparar README/manual/CLI en `resume`, `dry-run` y ayuda | Descripción coincide con comportamiento | PASS si divergencias = 0 |
| P-N08 | N-08 | T5.2, T6.2, T7.1 | Integración | Trazar `Compact`, `CrawlRetryWait`, `SearchAll`, `AddEdge`, eventos y rearmado | Código productivo usado o eliminado; eventos presentes; sin ramas inalcanzables | PASS si no hay rutas muertas |
| P-N09 | N-09 | T3.1 | Integración | `catalog project` con cancelación y timeout | Contexto cancelable, timeout efectivo y concurrencia acotada | PASS si cancelación y límites se observan |
| P-N10 | N-10 | T9.2 | Integración | Matriz de errores, vacíos, `--strict`, `--include-warnings`, exportación | Código uniforme por condición en todos los comandos | PASS si la matriz se cumple |
| P-N11 | N-11 | T8.3 | Regresión | Ejecutar casos conformes de redacción/permisos/SSRF | Sin cambio; sigue conforme | No es PASS de defecto; confirma conformidad y se registra como `CONFORMING` |

Cobertura: DEF-01…DEF-28 excepto DEF-14 y DEF-24 (`RETRACTED`, sin prueba y sin reactivar); D1–D6 y
N-01…N-11 cubiertos. Las filas que citan pruebas existentes las marcan como **existente**; el resto es a crear.

## 3. Pruebas transversales de resultado, presupuesto y journal

| ID | Defectos | Tareas | Nivel | Procedimiento y resultado esperado | PASS / Evidencia |
|---|---|---|---|---|---|
| P-RES-01 | DEF-11, DEF-13, DEF-25, DEF-26 | T1.1 | Integración | Corrida controlada; contar entidades por fase y verificar IDs/estados/motivos | PASS si cada canal extraído tiene objeto y los totales cuadran; reporte JSON |
| P-RES-02 | compatibilidad | T1.1 | Unitaria/Integración | Leer un reporte antiguo sin campos nuevos | PASS si se interpreta como `legacy_unknown` sin error; salida + diff |
| P-BUD-01 | DEF-12, DEF-27 | T1.2 | Integración | Sumar presupuestos por fase y comparar con totales | PASS si suma y límites cuadran; reporte + journal |
| P-REAS-01 | DEF-12, DEF-16, DEF-27 | T1.2, T4.3 | Integración | Motivos de rechazo y truncamiento de 500 referencias visibles | PASS si `reasons` y `reference_limit` aparecen en CLI/reporte/journal |
| P-JRN-01 | DEF-19, D1, D2 | T1.3, T6.1 | Integración | Reconstruir una corrida desde journal y artefactos; separar observación/escritura | PASS si entradas, salidas y resultados son verificables |
| P-JRN-02 | DEF-22, D2 | T6.1 | Integración | Comparar `dur_ms`, `duration_ms` y `finished-started` | PASS si coinciden; salida + JSON |
| P-JRN-03 | DEF-20, N-08 | T6.2 | Integración | Verificar eventos de descubrimiento y exportación | PASS si están los eventos requeridos y sin huecos |
| P-JRN-04 | DEF-21, N-08 | T6.2 | Unitaria/Integración | Generar journal y validar secuencias | PASS si secuencias únicas y monótonas por corrida; violaciones = 0 |
| P-JRN-05 | D4 | T6.1 | Integración | Inspeccionar `run.json` | PASS si `environment` está completo y redactado |
| P-JRN-06 | D5, D6 | T6.1 | Integración | Inspeccionar `net.fail` y contrato de `level`/`dur_ms` | PASS si detalle redactado y nivel/duración coinciden con contrato |
| P-WD-01 | D3 | T6.1 | Integración | Simular timeout de watchdog con evidencia parcial | PASS si intentos y evidencia parcial se conservan |
| P-PROV-01 | DEF-26, N-08 | T5.2 | Integración | Verificar aristas y alcanzabilidad del grafo | PASS si cada nodo tiene relación y `AddEdge` es productivo; D6 intacto |
| P-CH-01 | DEF-25 | T5.1 | Integración | Corrida con 7.226 canales extraídos; contar objetos | PASS si hay 7.226 objetos individuales con estado y motivo |
| P-CH-02 | DEF-25 | T5.1 | Integración | Revisar 50 emitidos y 49 documentos con 7.152 canales no emitidos | PASS si todos los canales limitados tienen motivo |

## 4. Pruebas transversales de proveedores, extracción, persistencia y operación

| ID | Defectos | Tareas | Nivel | Procedimiento y resultado esperado | PASS / Evidencia |
|---|---|---|---|---|---|
| P-PORT-01 | DEF-07, N-02 | T2.1 | Integración | Registrar proveedor nuevo sin editar `run.go`; verificar capacidades | PASS si registro y tipos de contenido funcionan; diff + prueba |
| P-CFG-01 | N-02, N-03 | T3.1, T2.1 | Integración | Configurar tipos y UA; crawlear | PASS si config se consume y UA es único; log de petición |
| P-PREC-01 | DEF-18 | T2.3 | Simulada/Real | Corpus etiquetado y corrida autorizada; medir precisión | PASS si métrica documentada y descartes trazables; la mejora por ranking es hipótesis medida |
| P-WEB-01 | DEF-07, DEF-18 | T2.3 | Real | Corrida web real autorizada con fuentes permitidas | PASS si produce candidato con `source_evidence`; informe fechado + hashes |
| P-PAGE-01 | DEF-07, DEF-18 | T2.2 | Integración/Real | Proveedor con múltiples páginas; consumir tokens y `exhausted` | PASS si todas las páginas se procesan o se limitan con motivo; eventos por página |
| P-EXT-01 | DEF-15, DEF-17 | T4.1, T4.2 | Integración | Corpus M3U/HLS/DASH/TS/XMLTV/JSON y documento con refs sin canal | PASS si cada formato se detecta por contenido/estructura y H3/H4 se conserva; evidencia de extracción |
| P-DIAG-01 | DEF-17 | T4.2 | Integración | Parsear entradas inválidas con secretos | PASS si error incluye fase/código/posición/muestra redactada y cero secretos |
| P-CAT-01 | DEF-23 | T8.1 | Integración | Importar journal real a catálogo y leer metadatos/endpoints/observaciones | PASS si el catálogo conserva datos completos bajo D-A4 y `legacy_unknown`; consulta SQL |
| P-EXP-01 | DEF-23 | T8.1, T8.2 | Integración | Generar M3U y validar contrato de salida | PASS si `m3u` verifica pares `#EXTINF`/URL, directivas, publicación atómica y D5 por defecto |
| P-EXP-02 | N-06 | T8.1 | Unitaria/Integración | Canal con múltiples endpoints/estados; consultar `ExportCandidates` | PASS si un canal por fila/entidad, filtro previo y límite sobre canales únicos |
| P-EXP-03 | N-05 | T8.2 | Integración | Forzar error de manifiesto/permisos tras rename | PASS si el estado publicado y el código de salida son coherentes |
| P-EXP-04 | DEF-23, N-05 | T8.1, T8.2 | Real/Integración | Flujo descubrimiento real→journal→catálogo→exportación y copia aislada | PASS si exporta canales funcionales con endpoints y metadatos; copia 0600 sin filtrar secretos |
| P-CLI-01 | DEF-08, DEF-09, N-07 | T9.1 | Unitaria/Integración | Ayuda global/subcomando y ruta documentada | PASS si sin duplicados, ruta reproducible y docs coinciden |
| P-CLI-02 | DEF-10 | T9.1 | Unitaria | `-h`, `--help`, `help`, `cmd --help` | PASS si salida/código equivalentes |
| P-CLI-03 | N-09 | T3.1 | Integración | `catalog project` con cancelación/timeout/concurrencia | PASS si contexto cancela, timeout actúa y la concurrencia es acotada |
| P-CLI-04 | N-10 | T9.2 | Integración | Matriz de errores/vacíos/flags/exportación | PASS si mismo insumo produce mismo código en todos los comandos |
| P-DOC-01 | DEF-05, DEF-06 | T9.1 | Documental | Revisar README §15 y referencias de pruebas | PASS si cada checkbox tiene evidencia y cada `Test...` resuelve |
| P-MIG-01 | DEF-23 | T8.1 | Integración/Recuperación | Migrar copia aislada con backup, `user_version`, `integrity_check` e interrupción | PASS si idempotencia, integridad y recuperación verificadas; datos previos conservados |
| P-PERF-01 | DEF-27, N-01, R-17 | T7.2, T1.2 | Rendimiento | Medir tiempo, RSS, CPU y disco en ARM64/PRoot con 100k entradas | PASS si RSS ~260.960 KB baseline o acordado y sin OOM; evidencia de medición |
| P-L5-01 | protección L5 | T8.3, T4.2 | Real | Validar canal real con bytes reales y parser propio | PASS si `advance.ok` mide avance real; L4 solo no basta |
| P-SEC-01 | protección SSRF | T8.3 | Seguridad | Dos orígenes locales; verificar headers efectivamente recibidos y redirecciones | PASS si no se filtran credenciales/cookies/headers cruzan origen y el guard bloquea SSRF |
| P-D6-01 | protección D6 | T8.3 | Seguridad | Inspeccionar journal/procedencia/manifiesto | PASS si no hay secretos, userinfo, query values ni URLs completas fuera de D-A4 |
| P-REG-01 | protección general | T8.3 | Integración | Suite completa de regresión | PASS si suite verde sin regresiones D5/L5/SSRF/D6 |
| P-CONC-01 | N-01 | T7.2 | Rendimiento/Integración | Configurar workers y medir paralelismo real | PASS si concurrencia efectiva observable y límites respetados |
| P-CONC-02 | N-04 | T7.2 | Seguridad/Concurrencia | `go test -race` en Linux | PASS si limpio; si no se ejecuta queda `PENDING`, no se declara descartado |
| P-FRN-01 | DEF-28 | T7.1 | Recuperación | Interrumpir y reanudar corrida con frontier/procedencia/journal | PASS si estado, contadores, hijas, proveedores y reportes son continuos |

## 5. Pruebas existentes citadas como antecedente

Las siguientes pruebas existen en el baseline y se citan como evidencia previa, no como ejecución de esta
planificación: `TestL5SegmentsDeclaredDiscontinuity`, `TestFetchManifestSegmentsDiscontinuityRuns`,
`TestRevalidateDiscontinuityUsesMeasuredRun`, `TestRunMaxDepthRecordsOmittedReferences` y afines,
`internal/app/def03_test.go`, y tres pruebas reales en `internal/classify/classify_test.go`. También existen
`T-FRN-01`…`T-FRN-13` en el ámbito de frontier, pero **no** constituyen prueba integral de DEF-28.

## 6. Reglas de evidencia

Cada ejecución registra: comando, exit code, HEAD, versión de Go/ffmpeg/ffprobe, timestamp, hashes de artefactos,
salida acotada y clasificación del nivel. No se incluyen secretos ni URLs completas en log de journal. Los
datos de la corrida observada en `MASTER_DEFECT_REGISTER.md` §0 no se extrapolan a otras corridas. Una prueba
`Simulada` no sustituye una `Real`; una prueba no ejecutada no se reporta como PASS.

## 7. Criterio global de cierre

Una corrección se declara cerrada solo si: prueba PASS en el nivel requerido, regresión ejecutada, GGA verificó
el candidato cuando corresponda, artefacto reproducible y documentación actualizada. Ninguna prueba pendiente,
omitida o simulada se cuenta como PASS real. DEF-23 no se cierra sin flujo integral descubrimiento real →
journal → catálogo → exportación; N-04 no se cierra hasta `-race` en Linux; DEF-14/DEF-24 no se reactivan;
N-11 no se registra como defecto.

## Apéndice — convención canónica de IDs

- DEF-14 y DEF-24: `RETRACTED`; no reactivar ni reasignar.
- N-11: `CONFORMING`; no registrarlo como defecto.
- DEF-23: `PARTIAL`; el cierre exige flujo integral descubrimiento real → journal → catálogo → exportación, no
  solo `catalog project`.
- D1: timestamps de escritura frente a observación. D2: `Evidence.Dur` no producido (0/50). D3: watchdog pierde
  evidencia e intentos (4 `network_error` con intentos 0). D4: `run.json` sin entorno exigido. D5: `Detail` de
  `net.fail` descartado (5 eventos). D6: nivel numérico documental frente a nivel textual real y sin `dur_ms`.
- N-01…N-10: formulaciones en el registro maestro; N-04 pendiente de confirmación con `-race` en Linux.

## Cierre verificado de Fase 1 — v0.4.0 (2026-12-19)

| Elemento | Estado | Evidencia reproducible |
|---|---|---|
| T1.1 modelo de resultado | CLOSED_VERIFIED | `TestRunChannelIdentitySurvivesResume`, `TestChannelRegistryCollisionAndDuplicate`, `TestRunDiscoveryEventsReconstructExecution` PASS |
| T1.2 presupuesto y razones | CLOSED_VERIFIED | `TestRunBudgetEvidenceAndObservedConcurrency`, `TestRunBudgetPhasesAndTypedReasons` PASS; `reasons.truncated`, motivos por fase, `frontier:`/`report:` verificables, concurrencia observada |
| T1.3 resumen y observabilidad | CLOSED_VERIFIED | `TestBuildValidationSummaryFromVerdicts`, `TestAttachValidationSummary`, pruebas D1–D6 PASS |
| DEF-19 | CLOSED_VERIFIED | Journal de descubrimiento con entradas, salidas y artefactos verificables |
| DEF-20 | CLOSED_VERIFIED | `run_started`, `provider_query`, `candidate`, `document`, `extraction`, `channel`, `run_finished` |
| DEF-21 | CLOSED_VERIFIED | `seq` único y monótono; `channel_seq` separado; continuidad al reabrir |
| DEF-22 | CLOSED_VERIFIED | `finished`/`duration_ms` en `run.json`, coherencia con `summary.json` y salida CLI |
| D1 | CLOSED_VERIFIED | `ts_observed`/`ts_written` en `events.jsonl` y `summary.json` |
| D2 | CLOSED_VERIFIED | `Evidence.Dur` medido en los emisores; `dur_ms` real en el journal |
| D3 | CLOSED_VERIFIED | Veredicto parcial, intentos y causa de timeout conservados |
| D4 | CLOSED_VERIFIED | `environment` técnico y redactado en `run.json` |
| D5 | CLOSED_VERIFIED | Cinco `net.fail` con `Detail` redactado y códigos exactos |
| D6 | CLOSED_VERIFIED | `level` textual + `level_num` L0–L5 + `dur_ms`; código y `docs/fase-1/01`, `03` sincronizados |

La evidencia de cierre es unitaria, simulada y de integración local: no sustituye una corrida real autorizada.
N-04 permanece `PENDING_CONFIRMATION` hasta `-race` en Linux; DEF-23, DEF-25, DEF-26 y DEF-28 conservan su estado.

## Avance de Fase 2 — v0.4.0 (2026-12-19)

| Tarea | Estado | Evidencia reproducible |
|---|---|---|
| T2.1 registro y proveedores | CERRADA (criterio de integración real) | Corrida real contra la API pública de GitHub: 2 páginas, 60 candidatos con procedencia; `webindex`/`websearch` probados localmente. Superficies web generales sin endpoint autorizado siguen pendientes. |
| T2.2 paginación real | CERRADA | 5 pruebas unitarias PASS + evidencia real: `provider_page` 1/2 con `next_token_hash`, `max_pages`; consulta acotada con agotamiento real; reanudación sin repetir página. |
| T2.3 precisión y consultas | CERRADA | Corpus etiquetado de 60 referencias y 8 categorías: accuracy/precision/recall 1.000; corrida real con 60/60 candidatos clasificados y razones. |

Proveedores implementados y probados localmente: `github`, `gitlab` (existentes, sin regresión), `webindex` y
`websearch` (adaptadores nuevos con robots.txt, Crawl-delay, Retry-After, allowlist de contenido, SSRF y D6).
Superficies pendientes de integración real autorizada: motores de búsqueda públicos sin endpoint declarado y
fuentes web concretas no configuradas. DEF-07 y DEF-18 permanecen PARCIAL: falta evidencia de descubrimiento web amplio y precisión medida sobre resultados reales con ground truth. Las pruebas con httptest son simuladas; la evidencia real está en `docs/operatividad/2026-12-19-fase2-corrida-real.md`.

## Cierre definitivo de Fase 2 — v0.4.0 (2026-12-19)

| Elemento | Estado | Evidencia |
|---|---|---|
| T2.1 | CERRADO | Integraciones reales: GitHub, GitLab, Hacker News (Algolia) e índice público iptv-org; corrida multi-superficie con 3/3 proveedores operativos y 80 candidatos. |
| T2.2 | CERRADO | Paginación real verificada en GitHub, GitLab y HN; agotamiento, `max_pages`, cuota, ciclos, reanudación y procedencia cubiertos por pruebas y corridas reales. |
| T2.3 | CERRADO | Corpus sintético y corpus real etiquetados por separado, con accuracy/precision/recall, FP/FN y razones por candidato. |
| DEF-07 | CLOSED_VERIFIED | Descubrimiento real más allá de repositorios: foro público y catálogo IPTV con procedencia. |
| DEF-18 | CLOSED_VERIFIED | Relevancia con evidencia y razones; errores medidos en corpus real (accuracy 0.883, precision 0.750, recall 0.947, FP 6, FN 1). |

La revisión nativa de Gentle AI no pudo iniciarse: `lens_context_budget_exceeded`, sin autoridad creada;
no se reintentó el mismo candidato. Se aplicaron como controles alternativos `review assess` (medium,
`under_budget`), análisis de impacto con Codegraph, documentación oficial verificada con Context7 y la
suite completa. `review validate --gate post-apply` informó `invalidated/unmanaged` conforme a la política
del repositorio. Las superficies no integradas están documentadas en
`docs/operatividad/2026-12-19-fase2-corrida-real.md`.

## Cierre de Fase 3 — v0.4.0 (2026-12-20)

| Tarea / hallazgo | Estado | Evidencia |
|---|---|---|
| T3.1 configuración efectiva | CERRADA | N-02, N-03 y N-09 corregidos con pruebas específicas y suite completa verde. |
| N-02 | CLOSED_VERIFIED | `TestCrawlerEnforcesConfiguredContentTypes`: restricción de tipos cambia el fetch; `KnownContentType` sigue siendo la fuente de verdad de la validación. |
| N-03 | CLOSED_VERIFIED | `TestSingleUserAgentAcrossCrawlerAndProviders`: un solo `UserAgent()` compartido por crawler y proveedores. |
| N-09 | CLOSED_VERIFIED | `TestProjectChannelsBoundsConcurrency` y `...CancellationAndTimeout`: `catalog project` con `--timeout`/`--concurrency`, contexto cancelable y concurrencia acotada sin escrituras SQLite simultáneas. |

Sin Fase 4, commits, tags ni push. La revisión nativa falló con `lens_context_budget_exceeded` sin crear autoridad;
se aplicaron assess, Codegraph, documentación y suite completa como controles alternativos.

## Cierre de Fase 4 — v0.4.0 (2026-12-20)

| Tarea / defecto | Estado | Evidencia |
|---|---|---|
| T4.1 / DEF-15 | CLOSED_VERIFIED | `TestExtractionKeepsReferencesWithoutChannels`: H3 y H4 separados con motivo tipado; estados `classify` intactos. |
| T4.2 / DEF-17 | CLOSED_VERIFIED | `TestExtractionDiagnosticHasPhasePositionAndRedactedSample`, `TestFormatDetectionUsesContentNotExtension` y `TestW3UStaysExplicitlyUnsupported`: fase/código/posición/muestra redactada, detección por contenido y W3U no soportado con motivo. |
| T4.3 / DEF-16 | CLOSED_VERIFIED | `TestReferenceLimitIsVisibleInReport` (100 de 600 referencias omitidas) y `TestDiscoverReportsReferenceLimit`: `reasons.reference_limit` visible en reporte, journal y CLI. |

Sin Fase 5, commits, tags ni push. `review assess` marcó high risk por el proceso acumulado; `review start` falló con
`lens_context_budget_exceeded` sin crear autoridad. Se aplicaron Codegraph, documentación y suite completa como
controles alternativos.

## Cierre de Fase 5 — v0.4.0 (2026-12-20)

| Tarea / defecto | Estado | Evidencia |
|---|---|---|
| T5.1 / DEF-25 | CLOSED_VERIFIED | `TestChannelObjectsNeverDisappear` y corrida real controlada: 2.202 canales extraídos → 2.202 objetos (1 `emitted`, 1.221 `limited`, 980 `discarded`), todos con motivo; ninguno desaparece. |
| T5.2 / DEF-26, N-08 | CLOSED_VERIFIED | `TestProvenanceGraphUsesEdgesInProduction` y `TestProvenanceReplayPreservesHistoricNodes`; corrida real: 2.211 aristas con `AddEdge`, una sola raíz `provider`, cero secretos y nodos históricos conservados al reabrir. |

Residual: los sujetos `endpoint`, `validation` y `export` están declarados en el vocabulario de procedencia, pero
sus nodos se emiten en las fases de exportación/catálogo, no en el descubrimiento. La revisión nativa de Gentle AI
quedó bloqueada por `lens_context_budget_exceeded` sin crear autoridad; se aplicaron Codegraph y la suite completa.

## Cierre de Fase 6 — v0.4.0 (2026-12-20)

| Tarea / defecto | Estado | Evidencia |
|---|---|---|
| T6.1 / DEF-19…22, D1…D6 | CLOSED_VERIFIED | Pruebas de Fase 1 ratificadas y suite completa verde: `ts_observed`/`ts_written`, `dur_ms`, evidencia e intentos en timeout, `environment`/`finished`/`duration_ms`, `Detail` redactado y nivel textual+numérico. |
| T6.2 / DEF-20, DEF-21, N-08 | CLOSED_VERIFIED | `TestJournalExportEventAfterCommit` (seq 1/2 sin duplicados, `export` solo tras commit) y `TestProvenanceTailCompletesGraph` (endpoint/validation/export conectados, una sola raíz, sin secretos). |
| DEF-26 (global) | CLOSED_VERIFIED | Recorrido completo demostrado: provider→query→candidate→document→extraction→channel en descubrimiento y endpoint→validation→export tras la validación, con aristas persistidas y D6 intacto. |

Sin Fase 7, commits, tags ni push. La revisión nativa quedó bloqueada por `lens_context_budget_exceeded`
sin crear autoridad; se aplicaron Codegraph, evaluación de riesgo y suite completa como controles alternativos.

## Cierre de Fase 7 — v0.4.0 (2026-12-20)

| Tarea / hallazgo | Estado | Evidencia |
|---|---|---|
| T7.1 / DEF-28 | CLOSED_VERIFIED | `TestResumePreservesReportsCountersAndIdentities`: contadores y dedupe desde `run-counters.json`, informe previo conservado como `report-prev-1.json`, IDs estables y journal de reanudación. |
| T7.2 / N-01 | CLOSED_VERIFIED | `TestEffectiveConcurrencyRespectsPerHost`: `concurrency=4` produce paralelismo medido >1; `per_host=1` lo limita a 1; resultados aplicados en orden determinista. |
| T7.2 / N-04 | PENDING_CONFIRMATION | `CGO_ENABLED=1 go test -race ./internal/jobs/...` devolvió `-race is not supported on android/arm64`; el toolchain es `go1.27.4 android/arm64`. Context7 confirmó que el detector exige GOOS=linux. No se declara descartado. |
| N-08 | PARTIAL | `AddEdge`, `run_started`/`run_finished` y `provider_page` son productivos; `Compact` sigue siendo una utilidad probada pero no invocada en producción. |

Residual: las tareas hijas de documentos completados no pueden reencolarse desde URLs canónicas porque D6 prohíbe persistirlas; la reanudación recupera candidatos de los proveedores con motivo `resume_state_recovery`. La revisión nativa quedó bloqueada por `lens_context_budget_exceeded` sin crear autoridad; se aplicaron Codegraph, Context7, stress controlado y suite completa.

## Cierre de Fase 8 — v0.4.0 (2026-12-21)

| Tarea / defecto | Estado | Evidencia |
|---|---|---|
| T8.1 / DEF-23 | CLOSED_VERIFIED | `TestJournalToCatalogToExportIntegralFlow`: recorrido journal→catálogo→exportación con metadatos, endpoint completo bajo D-A4 y reimportación no destructiva. |
| T8.1 / N-06 | CLOSED_VERIFIED | `TestExportCandidatesOneRowPerChannelAndD5Prefilter`: `ROW_NUMBER()` colapsa endpoints, filtro D5 en la CTE y `LIMIT` sobre canales únicos. |
| T8.1 / P-MIG-01 | CLOSED_VERIFIED | `TestCatalogOpenMigrationPermissionsAndIntegrity`: backup `VACUUM INTO` 0600, `integrity_check` antes/después, `user_version` e idempotencia. |
| T8.2 / N-05 | CLOSED_VERIFIED | `TestPublishKeepsPublishedStateOnManifestFailure`, `TestExitCodeForPublishedIncomplete`: artefacto publicado nunca se reporta como no publicado; salida 4 para registro posterior incompleto. |
| T8.3 / regresión | CLOSED_VERIFIED | Suite completa verde; D5/L5/SSRF/D6 sin regresiones; N-11 sigue conforme. |

N-04 permanece PENDING_CONFIRMATION y N-08 PARTIAL. La revisión nativa de Gentle AI quedó bloqueada por
`lens_context_budget_exceeded` sin crear autoridad; se aplicaron Codegraph, Context7 (SQLite `VACUUM INTO`/`ROW_NUMBER`)
y la suite completa como controles alternativos. No hubo commits, tags ni push.

## Cierre de Fase 9 — v0.4.0 (2026-12-21)

| Tarea / hallazgo | Estado | Evidencia |
|---|---|---|
| T9.1 | CERRADA | `TestHelpFormsAreCoherent`: una sola tabla de comandos, sin duplicados, formas de ayuda coherentes; referencias `Test…` resueltas en README y docs/correction-plan. |
| T9.2 | CERRADA | `TestExitCodeMatrix`: matriz única de cinco condiciones aplicada desde los comandos. |
| DEF-05, DEF-08, DEF-09, DEF-10, N-07, N-10 | CLOSED_VERIFIED | Ayuda y documentación derivadas del contrato; códigos de salida uniformes. |
| N-08 | CLOSED_VERIFIED | `TestFrontierCompactIsProductive`: `Compact` invocado desde `iptvscan frontier compact`, con snapshot previo y tareas conservadas. |
| N-04 | PENDING_CONFIRMATION | Existe `.github/workflows/race.yml` en `ubuntu-latest` con `CGO_ENABLED=1 go test -race ./...`, pero la rama candidata `fix/v0.4.1-watchdog-channels` no está publicada y no se autorizó push; no hay ejecución CI válida de ese candidato exacto. El toolchain local es android/arm64 y `-race` no es soportado. |

Estado de publicación: `v0.4.0` existe como tag anotado y fue publicado en Git (`e420c283…`), con N-04
`PENDING_CONFIRMATION — DIFERIDO` aceptado como no bloqueante (`RISK_REGISTER.md`). La rama
`fix/v0.4.1-watchdog-channels` tiene el commit local `72bde68775be6229834dabe70eacf4a48d48a944`
(`release: prepare ScannerIPTV v0.4.1`), sin push ni tag propio; N-04 sigue PENDING porque no
existe ejecución válida de `go test -race` sobre ese candidato exacto (toolchain `android/arm64` y VMA de
39 bits bajo Android/PRoot frente a los 48 bits que exige ThreadSanitizer). Las pruebas convencionales no
sustituyen al detector de carreras y no se inventa ningún resultado de CI.
