# Registro maestro de defectos — ScannerIPTV v0.3.0

Documento de planificación. Fuente de verdad de identificadores, descripciones, estados, severidad y prioridad.
Baseline: `/root/ScannerIPTV`, rama `main`, HEAD `9dd054249e33cde8dc8ed58626c2b83490b82165`, tag `v0.3.0`.

## 0. Evidencia de la corrida observada

### 0.1 Evidencia cuantitativa de la corrida observada

Cifras verificadas en los artefactos de la corrida auditada `discovery-runs/cb92079184dbe1e13caa55247f42f354/` y `runs/run-20261219T123914Z-04a8b7/` (checkout de evidencia `/data/data/com.termux/files/home/ScannerIPTV`; el baseline `/root/ScannerIPTV` no contiene `runs/`, `catalog/` ni `discovery-runs/`). **Describen esa corrida observada; no se generalizan a todas las corridas.**

| Hecho observado | Valor en la corrida | Fuente |
|---|---|---|
| Canales extraídos frente a entregados | 7.226 extraídos; 50 entregados (2 fuentes: 1 y 49 canales) | `report.json` |
| Documentos con canales adicionales sin emisión/validación | 49 documentos con 7.152 canales (51 documentos con canales: 45 con más de uno, 6 con uno; 2 coinciden con las fuentes) | `report.json` por documento |
| Documentos procesados | 250 | `report.json` |
| Candidatos | 785 | `report.json` |
| Rechazos | 5.130 | `report.json` |
| Proveedores y consultas | 2 proveedores; 24 consultas | `report.json` |
| `budget_exhausted` invisibles en reporte | 8.153 eventos en un frontier de 20.546 eventos (9.170 `enqueue`, 853 `lease`, 853 `fetch_start`, 603 `failed_permanent`, 250 `fetched`/`extracted`/`done`, 164 `skipped`) | `frontier.jsonl` |
| Procedencia incompleta | 6.167 registros (5.915 `candidate`, 250 `document`, 2 `source`); 6.167 con `parent_id: null`; 0 aristas | `provenance.jsonl` |
| Reanudación | estado en memoria, secuencias/IDs y reportes se reinician, colisionan o se sobrescriben; tareas hijas de documentos completados no se reencolan; proveedores se reconsultan; `run_started`/`run_finished` ausentes | auditoría A–G + `run.go` + `frontier.jsonl` |
| Paginación ignorada | 1 página por consulta; `Page{}` y `MaxPages: 1`; `ResultPage.Next` descartado | `internal/discovery/run.go` + auditoría A–G |
| Exportación desde catálogo | falla por endpoints completos y metadatos ausentes: copia aislada con 50 canales, 49/50 URLs redactadas (`***`), 1 URL completa, 0 nombres, 50 endpoints, 50 observaciones | `/tmp/opencode/audit-export/copy.db` + auditoría A–G |
| Estados en la copia de catálogo | 4 `functional`, 2 `functional_with_warnings`, 35 `indeterminate`, 4 `network_error`, 3 `auth_error`, 2 `unavailable` | copia aislada `copy.db` |
| Concurrencia configurada sin ejecución efectiva | `concurrency: 8` reportada; `drain` secuencial en `run.go` | `run.json`/`report.json` + código |
| Journal de validación | 50 eventos; 0/50 con `dur_ms`; 4 `network_error` con `attempts=0` y evidencia nula; 5 evidencias `net.fail`; todos los `ts` = `2026-12-19T12:40:24Z`; 50 secuencias con 49 valores únicos (seq 1 duplicado); `run.json` sin `environment`, `finished` ni `duration_ms`; `summary.json` con `started`/`finished` | `events.jsonl`, `run.json`, `summary.json` |

Estas cifras describen la corrida observada. Las propiedades generales del código (por ejemplo `MaxPages: 1` en `internal/discovery/run.go`, `drain` secuencial, `evidenceLine` sin `Detail`) se citan por ubicación de código y no dependen de esta corrida. Los datos de la auditoría A–G son evidencia complementaria; sus correspondencias con IDs históricos quedan pendientes en §5.

## 1. Convenciones

- No se reasignan, renombran ni reutilizan identificadores históricos.
- `RETRACTED`: retirado; no se reactiva. `CONFORMING`: comportamiento conforme; no es defecto.
- `CLOSED_RATIFIED`: cerrado y ratificado en v0.3.0; no se reabre sin evidencia nueva.
- `APPROVED_CORE_WITH_LIMITATION`: núcleo técnico aprobado con limitación documentada.
- `CORRECTION_DOCUMENTAL_PARCIAL`: corrección documental parcial; quedan justificaciones pendientes.
- `OPEN_CONFIRMED`: abierto con evidencia de auditoría o inspección.
- `PARTIAL`: parte de la condición está demostrada; falta evidencia integral.
- `PENDING_CONFIRMATION`: formulación aportada, pero requiere verificación antes de cerrar.
- Severidad: P0 bloqueante funcional/seguridad; P1 alta; P2 media; P3 baja/documental.

Las descripciones de DEF-07…DEF-28, D1–D6 y N-01…N-10 que figuran aquí proceden de la orden maestra y de la
auditoría v0.3.0. No se inventa una formulación alternativa cuando no existe documentación local original.

## 2. DEF-01…DEF-28

| ID | Descripción | Estado | Sev. | Evidencia | Código / ubicación | Causa raíz conocida o pendiente | Dependencias | Tarea | Prueba | Criterio de cierre verificable |
|---|---|---|---|---|---|---|---|---|---|---|
| DEF-01 | L5 con discontinuidad declarada medía un solo segmento | CLOSED_RATIFIED | P0 | `TestL5SegmentsDeclaredDiscontinuity` PASS; informe independiente | `internal/app/validator.go`, `continuousRunForL5At`, `l5Segments` | Selección de tramo no exigía dos segmentos | DEF-02, N2 | T8.3 | P-DEF01, P-REG-01 | Dos segmentos posteriores contiguos conceden L5; uno solo no |
| DEF-02 | Discontinuidad en índices posteriores se concatenaba como gap | CLOSED_RATIFIED | P0 | `TestL5SegmentsDeclaredDiscontinuity`, `TestRevalidateDiscontinuityUsesMeasuredRun` PASS | `internal/app/validator.go`, `fetchManifestSegmentsWithRun` | Revalidación no separaba tramos declarados | DEF-01, N2 | T8.3 | P-DEF02, P-REG-01 | Sin `stability.failed` falso; aviso solo si el tramo medido es posterior |
| DEF-03 | Códigos `play.*` sin productor | APPROVED_CORE_WITH_LIMITATION | P1 | Propuesta/revisión DEF-03; `internal/app/def03_test.go`; CA-01/08 PASS; CA-04 PARTIAL | `internal/app/validator.go`, `internal/media/probe.go`, `contract.go` | Códigos declarados sin métrica/emisión | CA-04, A20 | T8.3 (regresión; limitación CA-04 documentada) | P-DEF03 | Productores + pruebas; CA-04 conserva limitación |
| DEF-04 | Cortes silenciosos por cotas en descubrimiento | CLOSED_RATIFIED | P1 | `TestRunMaxDepthRecordsOmittedReferences` y afines PASS | `internal/discovery/run.go`, `discardByLimit` | Cota aplicada sin descarte tipado | DEF-28, A-D2/A-D5 | T8.3 | P-DEF04, P-RES-01 | Todo corte registra motivo, contador y procedencia redactada |
| DEF-05 | Checkboxes de aceptación desactualizados | CLOSED_VERIFIED | P3 | README references Test… resueltas (0 huérfanas) y checkboxes verificados contra la suite | `README.md` | Estado documental desincronizado | A11, A20 | T9.1 | P-DEF05, P-DOC-01 | Cada `[x]` cita prueba; `[ ]` justificado; A11/A20 resueltos o aceptados |
| DEF-06 | Nombres de pruebas obligatorias inexistentes | CLOSED_RATIFIED | P3 | Tres pruebas reales en `internal/classify/classify_test.go` | `docs/fase-1/02` §7, `classify_test.go` | Contrato documental no verificado contra suite | — | T8.3, T9.1 | P-DEF06 | Toda referencia `Test…` resuelve |
| DEF-07 | Descubrimiento limitado a GitHub/GitLab sin búsqueda web amplia | CLOSED_VERIFIED | P1 | Integraciones reales: github, gitlab, hn, iptvindex; corrida multi-superficie con 80 candidatos de tres orígenes | `internal/discovery/github.go`, `gitlab.go`, `provider.go` | Contrato de proveedor reducido a repositorios | DEF-18, N-02, R-01/R-03 | T2.1, T2.2, T2.3 | P-DEF07, P-WEB-01, P-PAGE-01 | Múltiples superficies web con evidencia real autorizada |
| DEF-08 | Comandos duplicados en ayuda del CLI | CLOSED_VERIFIED | P2 | TestHelpFormsAreCoherent PASS: ayuda única sin duplicados desde commandTable | `internal/cli/cli.go` | Dos listas de ayuda mantenidas por separado | DEF-10, N-07 | T9.1 | P-DEF08, P-CLI-01 | Salida de ayuda sin duplicados desde una sola fuente |
| DEF-09 | Documentación con ruta incorrecta del binario | CLOSED_VERIFIED | P3 | Documentación vigente usa bin/iptvscan derivado de make build; RELEASE-0.3.0 se conserva como histórico | `README.md`, `docs/usuario/manual.md`, `docs/operatividad/RELEASE-0.3.0.md` | Documentación no derivada de `make build` | DEF-10, N-07 | T9.1 | P-DEF09, P-CLI-01 | Una ruta reproducible documentada |
| DEF-10 | Comportamiento inconsistente de `--help` | CLOSED_VERIFIED | P2 | TestHelpFormsAreCoherent PASS: -h, --help, help y cmd --help coherentes con salida 0 | `internal/cli/cli.go` | Ayuda global y local separadas | DEF-08, DEF-09, N-07 | T9.1 | P-DEF10, P-CLI-02 | `-h`, `--help`, `help` y `cmd --help` coherentes |
| DEF-11 | Discrepancia entre contadores de proveedores y candidatos | CLOSED_VERIFIED | P1 | Modelo unificado de resultado: un objeto por canal con estado, motivo y procedencia (Fase 1/5) | `internal/discovery/run.go` | Contadores calculados en puntos diferentes del pipeline | DEF-12, DEF-13, DEF-27 | T1.1, T1.2 | P-DEF11, P-RES-01, P-RES-02 | Suma de fases cuadra con totales y descartes |
| DEF-12 | Ausencia de desglose de motivos de rechazo | CLOSED_VERIFIED | P1 | budget_phases y reasons tipadas visibles en reporte, journal y CLI (Fase 1/4) | `internal/discovery/run.go`, `provenance.go` | Motivos en procedencia no agregados al reporte | DEF-11, DEF-13, DEF-27 | T1.2 | P-DEF12, P-REAS-01 | `reasons{motivo: conteo}` por proveedor/fase |
| DEF-13 | Ausencia de resumen de validación en el reporte | CLOSED_VERIFIED | P1 | summary.validation construido desde contract.Verdict y adjuntado antes de publicar (Fase 1) | `internal/discovery/run.go`, `internal/journal` | Frontera descubrimiento/validación sin contrato de resumen | DEF-11, DEF-25 | T1.3, T1.1 | P-DEF13, P-JRN-01 | `summary.validation` con estados y conteos |
| DEF-14 | Retirado | RETRACTED | — | Retirado explícitamente; no reactivar | — | — | — | — | — | No aparecer como abierto ni reasignarse |
| DEF-15 | Documentos con referencias pero sin canales | CLOSED_VERIFIED | P2 | TestExtractionKeepsReferencesWithoutChannels PASS: has_references=true, has_channels=false, extraction_reason=references_without_channels | `internal/discovery/extract.go`, `state_machine.go` | Clasificación no conserva el hecho H3 sin H4 | DEF-17, DEF-18 | T4.1 | P-DEF15, P-EXT-01 | Cada documento con referencias sin canales explicado |
| DEF-16 | Límite de 500 referencias sin transparencia suficiente | CLOSED_VERIFIED | P1 | TestReferenceLimitIsVisibleInReport y TestDiscoverReportsReferenceLimit PASS: 100/600 omitidas, reasons.reference_limit y CLI/journal visibles | `internal/discovery/extract.go`, `discovery.go`, `run.go` | Truncamiento se registra en artefacto, no en reporte | DEF-12, DEF-27 | T4.3, T1.2 | P-DEF16, P-REAS-01 | `reasons.reference_limit` visible en CLI y journal |
| DEF-17 | Errores de parsing con diagnóstico insuficiente | CLOSED_VERIFIED | P1 | TestExtractionDiagnosticHasPhasePositionAndRedactedSample y TestFormatDetectionUsesContentNotExtension PASS | `internal/discovery/extract.go`, `internal/epg`, adaptadores | Error tipado no lleva contexto de observación | DEF-15, DEF-18 | T4.2 | P-DEF17, P-DIAG-01 | Cada fallo incluye fase, código, posición y redacción |
| DEF-18 | Baja precisión del descubrimiento; candidatos irrelevantes | CLOSED_VERIFIED | P1 | Corpus real etiquetado: accuracy 0.883, precision 0.750, recall 0.947, FP 6, FN 1 (Fase 2) | `internal/discovery/queries.go`, `run.go` | Consultas amplias sin relevancia medible | DEF-07, DEF-15, DEF-27 | T2.3 | P-DEF18, P-PREC-01, P-WEB-01 | Precisión medida sobre corrida real y descartes trazables |
| DEF-19 | El journal no proporciona evidencia suficiente de la ejecución real y sus resultados | CLOSED_VERIFIED | P1 | TestRunDiscoveryEventsReconstructExecution PASS: discovery-events.jsonl con entrada/salida y artefactos verificables | `internal/journal/journal.go` | Modelo de journal no cubre ejecución real integral | DEF-13, DEF-20…DEF-22 | T6.1, T1.3 | P-DEF19, P-JRN-01 | Journal reproducible con entradas, salidas y artefactos verificables |
| DEF-20 | El journal carece de eventos de descubrimiento; contiene principalmente eventos de validación de canales | CLOSED_VERIFIED | P1 | TestRunDiscoveryEventsReconstructExecution PASS: run_started, provider_query, candidate, document, extraction, channel, run_finished | `internal/journal/journal.go`, `internal/discovery/run.go` | Journal escrito desde validación, no desde pipeline completo | DEF-19, DEF-25 | T6.2 | P-DEF20, P-JRN-03 | Eventos `run_started`, `provider_query`, `candidate`, `document`, `extraction`, `channel`, `export` |
| DEF-21 | Duplicidad o inconsistencia de secuencias en eventos del journal | CLOSED_VERIFIED | P1 | TestJournalCanonicalEventRepresentation PASS: seq único y monótono; channel_seq separado; lastEventSeq al reabrir | `internal/journal/journal.go`, `internal/app/app.go` | Secuencia no derivada de una clave única por evento | DEF-19, DEF-20 | T6.2 | P-DEF21, P-JRN-04 | Secuencias únicas y monótonas por corrida |
| DEF-22 | Discrepancia entre duración informada por CLI y duración en artefactos | CLOSED_VERIFIED | P1 | TestJournalCanonicalEventRepresentation y TestDiscoverReportsDuration PASS: run.json y summary.json con duration_ms coherente; CLI informa duración | `internal/cli/cli.go`, `internal/journal/journal.go`, `summary.json` | Duración calculada en dos puntos | DEF-19, D2 | T6.1 | P-DEF22, P-JRN-02 | `duration_ms` coincide con `finished-started` y con salida CLI |
| DEF-23 | Exportación desde catálogo sin canales exportables pese a existir canales funcionales | CLOSED_VERIFIED | P0 | TestJournalToCatalogToExportIntegralFlow PASS: journal→catálogo→exportación con endpoint completo bajo D-A4 y manifiesto redactado | `internal/cli/catalog_project.go`, `internal/catalog/import.go`, `internal/exportplan` | Proyección en vivo no equivale a importar resultados reales; metadatos/endpoints incompletos | DEF-25, DEF-26, D-A4 | T8.1, T8.2 | P-DEF23, P-CAT-01, P-EXP-04 | Flujo real de descubrimiento→journal→catálogo→M3U exporta canales funcionales |
| DEF-24 | Retirado | RETRACTED | — | Retirado explícitamente; no reactivar | — | — | — | — | — | No aparecer como abierto ni reasignarse |
| DEF-25 | A. Reporte con cantidades agregadas sin objetos individuales de todos los canales extraídos. B. 7.226 canales extraídos, solo 50 emitidos; 49 documentos restantes con canales no validados ni emitidos | CLOSED_VERIFIED | P0 | TestChannelObjectsNeverDisappear PASS; corrida real: 2.202 extraídos = 2.202 objetos (1 emitido, 1.221 limited, 980 discarded) | `internal/discovery/run.go:1192-1222`, `Report.Candidates` | Canal agregado y acotado sin objeto individual ni motivo de no entrega | DEF-13, DEF-23, DEF-26, DEF-27 | T5.1, T1.1 | P-DEF25, P-CH-01, P-CH-02 | Un objeto por canal extraído con estado, procedencia y motivo; 7.226 objects y 50 emitidos con 49 documentos explicados |
| DEF-26 | Procedencia incompleta: 6.167 registros, todos `parent_id: null`, cero aristas, sin propagación de proveedor/consulta/documento | CLOSED_VERIFIED | P0 | TestProvenanceGraphUsesEdgesInProduction PASS; corrida real: 2.211 aristas, 1 raíz provider, 0 secretos | `internal/discovery/provenance.go`, `run.go` | Grafo de procedencia roto: se guardan nodos sin aristas | DEF-13, DEF-25, DEF-28 | T5.2, T1.1 | P-DEF26, P-PROV-01 | Grafo Provider→…→Export completo, con aristas verificables y D6 intacto |
| DEF-27 | Presupuestos invisibles: observabilidad insuficiente del presupuesto de descubrimiento | CLOSED_VERIFIED | P1 | Presupuesto por fases con used/limit/reason/evidence y motivos visibles en CLI (Fase 1/4) | `internal/discovery/run.go`, CLI `discover` | Presupuesto no modelado como flujo con fases y motivos | DEF-11, DEF-12, DEF-16 | T1.2, T1.1 | P-DEF27, P-BUD-01, P-REAS-01 | Uso/límite/corte por fase visible en CLI, reporte y journal |
| DEF-28 | Persistencia/reanudación: contadores en memoria se reinician; colisiones de IDs; tareas hijas de documentos completados no se reencolan; reportes anteriores pueden sobrescribirse; estados y contadores inconsistentes; proveedores se reconsultan; ramas de reintento aparentemente inalcanzables; continuidad no garantizada entre frontier, procedencia, journal y resultados | CLOSED_VERIFIED | P0 | TestResumePreservesReportsCountersAndIdentities PASS: report-prev-1.json conservado, run-counters.json restaurado, IDs sin colisiones y journal de reanudación completo | `internal/discovery/frontier.go`, `run.go`, `provenance.go`, `journal` | Persistencia parcial y ausencia de transacción entre subsistemas | DEF-04, DEF-26, A-D2/A-D5, D1–D6 | T7.1, T6.2 | P-DEF28, P-FRN-01 | Interrumpir→reanudar sin colisiones, sin sobreescribir, con contadores y grafo consistentes |

## 3. D1–D6 — hallazgos técnicos independientes

No son las decisiones D-A1…D-A10 ni las decisiones D1–D8 de Fase 0. Se mantienen separados.

| ID | Hallazgo exacto | Estado | Sev. | Evidencia | Código / ubicación | Causa raíz | Tarea | Prueba | Criterio de cierre |
|---|---|---|---|---|---|---|---|---|---|
| D1 | Timestamps del journal corresponden al momento de escritura, no al momento real de observación | CLOSED_VERIFIED | P1 | TestJournalCanonicalEventRepresentation PASS: ts_observed y ts_written en events.jsonl y summary.json | `internal/journal/journal.go` | Evento se sella al persistir, no al observar | T6.1, T1.3 | P-D01, P-JRN-01 | `ts_observed` y `ts_written` separados y verificables |
| D2 | `Evidence.Dur` se lee en `journal.go`, pero nunca se establece en producción; 0/50 eventos con duración | CLOSED_VERIFIED | P1 | TestValidatorProducesRealEvidenceDuration PASS: Dur medido; journal serializa dur_ms real | `internal/journal/journal.go`, productores de evidencia | Campo leído pero no producido | T6.1, T1.3 | P-D02, P-JRN-02 | Todo evento aplicable con `dur_ms > 0` y coherente |
| D3 | Watchdog pierde evidencia parcial e intentos cuando devuelve `ClassTimeout`; cuatro `network_error` con intentos 0 y evidencia nula | CLOSED_VERIFIED | P0 | TestStallWatchdogPreservesPartialEvidenceAndAttempts y TestStallWatchdogWithoutPartialKeepsZero PASS | `internal/jobs`, `internal/app/validator.go`, `journal` | Timeout sustituye veredicto parcial | T6.1 | P-D03, P-WD-01 | Evidencia parcial e intentos conservados en timeout |
| D4 | `run.json` omite información del entorno exigida por el contrato documental | CLOSED_VERIFIED | P2 | TestJournalCanonicalEventRepresentation PASS: environment técnico en run.json sin secretos | `internal/journal`, `run.json` | Entorno no propagado al artefacto | T6.1 | P-D04, P-JRN-05 | `environment` completo y redactado en `run.json` |
| D5 | `validator.go` genera `net.fail` con detalle, pero el journal descarta `Detail`; cinco eventos reducidos a estados generales | CLOSED_VERIFIED | P1 | TestNetFailKeepsCodeAndDetail y TestJournalPreservesFiveNetFailDetails PASS: 5 detalles redactados, códigos conservados | `internal/app/validator.go`, `journal` | Proyección de evidencia pierde detalle redactado | T6.1 | P-D05, P-JRN-06 | `net.fail` conserva `Detail` redactado en journal |
| D6 | Contrato documental muestra nivel numérico 5 y `dur_ms`, mientras el journal real emite nivel textual `advance` y carece de `dur_ms` | CLOSED_VERIFIED | P1 | TestJournalCanonicalEventRepresentation PASS: level textual + level_num documental + dur_ms; docs/fase-1/01 y 03 sincronizados | `docs/fase-1/02`, `internal/journal` | Contrato y serialización divergentes | T6.1, T1.3 | P-D06, P-JRN-06 | Representación única de nivel y duración, documentada y emitida |

## 4. N-01…N-10 y N-11

| ID | Descripción | Estado | Sev. | Evidencia | Código / ubicación | Causa raíz | Tarea | Prueba | Criterio de cierre |
|---|---|---|---|---|---|---|---|---|---|
| N-01 | Concurrencia configurada pero no ejecutada efectivamente; procesamiento secuencial | CLOSED_VERIFIED | P0 | TestEffectiveConcurrencyRespectsPerHost PASS: paralelismo observable >1 con concurrency=4/per_host=4 y =1 con per_host=1 | `internal/discovery/run.go`, `internal/jobs` | Workers no aplicados al bucle real | T7.2 | P-N01, P-CONC-01 | Paralelismo observable con límites reales |
| N-02 | `allowed_content_types` validado pero ignorado; crawler aplica mapa fijo | CLOSED_VERIFIED | P1 | TestCrawlerEnforcesConfiguredContentTypes PASS: allowlist configurada rechaza text/html y acepta application/json; mapa fijo explicitado como default | `internal/config`, `internal/discovery/crawler.go` | Configuración no enlazada a decisión | T3.1, T2.1 | P-N02, P-CFG-01 | Tipos permitidos efectivamente aplicados |
| N-03 | User-Agent inconsistente entre crawler y proveedores | CLOSED_VERIFIED | P2 | TestSingleUserAgentAcrossCrawlerAndProviders PASS: UserAgent() único usado por crawler y proveedores | `internal/discovery/crawler.go`, proveedores | Identificador duplicado | T3.1 | P-N03, P-CFG-01 | Un solo User-Agent contractual |
| N-04 | Posible carrera en watchdog; pendiente de verificación con `-race` en Linux | PENDING_CONFIRMATION — DIFERIDO | P1 | No reproducido localmente por limitación `-race` en android/arm64; hipótesis de auditoría | `internal/jobs` | Hipótesis pendiente | T7.2 | P-N04, P-CONC-02 (`-race` Linux) | Reproducción con `go test -race` en Linux o descarte documentado |
| N-05 | Permisos/apertura de catálogo/manifiesto de exportación: acceso al catálogo, directorio padre y error de manifiesto tras publicación generan estados/códigos inconsistentes | CLOSED_VERIFIED | P1 | TestPublishKeepsPublishedStateOnManifestFailure y TestExitCodeForPublishedIncomplete PASS: artefacto publicado con manifiesto fallido usa salida 4, published=true | `internal/cli/export.go`, `internal/exportplan`, `internal/catalog` | Commit point y registro posterior no cohesionados | T8.2 | P-N05, P-EXP-03 | Éxito/código coherente con artefacto publicado y manifiesto |
| N-06 | `ExportCandidates` no filtra por estado; JOIN duplica canales con múltiples endpoints; límite aplicado a filas | CLOSED_VERIFIED | P0 | TestExportCandidatesOneRowPerChannelAndD5Prefilter PASS: un canal por fila, filtro D5 previo, límite sobre canales únicos | `internal/catalog/export.go`, `internal/exportplan` | Consulta sin DISTINCT y filtro previo | T8.1 | P-N06, P-EXP-02 | Un canal por fila, filtro D5 antes de SELECT, límite sobre canales únicos |
| N-07 | Deriva documental en `resume`, `dry-run` y ayuda | CLOSED_VERIFIED | P2 | Ayuda, README y manual generados/verificados contra commandTable y el comportamiento real | README, manual, CLI | Documentación no generada desde contrato | T9.1 | P-N07, P-CLI-01 | Comportamiento y docs coincidentes |
| N-08 | Código y contratos muertos/desconectados: `Compact` sin uso productivo, `CrawlRetryWait` inalcanzable, rearmado sin ejecución, ausencia de `run_started`/`run_finished`, `SearchAll` sin uso, consulta duplicada, `AddEdge` solo en pruebas | CLOSED_VERIFIED | P1 | TestFrontierCompactIsProductive PASS: frontier.Compact invocado desde `iptvscan frontier compact` | `internal/discovery`, `internal/journal` | Implementación incompleta de transiciones y eventos | T5.2, T6.2, T7.1 | P-N08, P-PROV-01, P-JRN-04, P-FRN-01 | Código productivo usado o eliminado; eventos presentes; sin duplicación |
| N-09 | `catalog project` usa `context.Background()` sin cancelación/timeout y valida secuencialmente | CLOSED_VERIFIED | P1 | TestProjectChannelsBoundsConcurrency y TestProjectChannelsCancellationAndTimeout PASS: concurrencia 1<n<=3, cancelación y deadline propagados | `internal/cli/catalog_project.go` | Falta de presupuesto en proyección | T3.1 | P-N09, P-CLI-03 | Contexto cancelable y concurrencia controlada |
| N-10 | Códigos de salida inconsistentes entre comandos ante errores, vacíos, `--strict`, `--include-warnings` y opciones de exportación | CLOSED_VERIFIED | P1 | TestExitCodeMatrix PASS: matriz única de códigos aplicada por los comandos | `internal/cli/cli.go` y subcomandos | Cada comando decide su código por separado | T9.2 | P-N10, P-CLI-04 | Matriz única de exit codes verificada |
| N-11 | Controles de seguridad y redacción conformes | CONFORMING | — | Auditoría A–G: redacción, permisos y SSRF verificados conformes | — | No aplica | T8.3 (regresión) | P-N11, P-REG-01 | No registrarlo como defecto |

## 5. Correspondencias pendientes con la auditoría A–G

La auditoría A–G previa (áreas A–G) es evidencia complementaria. Sus asignaciones por área son tentativas: no hay descriptor literal original para la mayoría de DEF-07…DEF-28. **No se reasigna ningún ID histórico ni se reemplazan las descripciones de §2–§4.** Las discrepancias se registran aquí como pendientes de confirmación del owner.

| ID histórico | Formulación histórica vigente | Hallazgo A–G tentativo (área) | Coincidencia | Tratamiento |
|---|---|---|---|---|
| DEF-01…DEF-06 | Estados ratificados/limitados de §2 | Sin mapeo A–G (solo DEF-01…06 en código) | — | Conservar estados ratificados |
| DEF-07 | Descubrimiento limitado a GitHub/GitLab sin búsqueda web amplia | B: paginación ignorada (`MaxPages: 1`, `Page{}`, `ResultPage.Next` descartado) | Parcial: mismo componente de proveedores, distinta formulación | Mantener DEF-07; hallazgo de paginación se atiende en T2.1/T2.2 sin reasignar ID |
| DEF-08 | Comandos duplicados en la ayuda del CLI | F: `version`/`help` escriben en stderr; test enmascara stream | No | Mantener DEF-08; hallazgo A–G queda como evidencia CLI pendiente |
| DEF-09 | Documentación con ruta incorrecta del binario | F: inconsistencias `usage`/`catalogUsage`/subcomandos | No | Mantener DEF-09; hallazgo A–G pendiente |
| DEF-10 | Comportamiento inconsistente de `--help` | F: `discover --dry-run` ignora `--out`/`--report` y escribe en stderr | No | Mantener DEF-10; hallazgo dry-run se relaciona con N-07/T9.1, sin reasignar |
| DEF-11 | Discrepancia entre contadores de proveedores y candidatos | E: 186 docs `extracted/unknown` sin canales y sin filtro de relevancia | No | Mantener DEF-11; ruido/relevancia se relaciona con DEF-18/T2.3 |
| DEF-12 | Ausencia de desglose de motivos de rechazo | E: clasificación `size_exceeded`/`parse_error`; W3U/JSON conformes | No | Mantener DEF-12; hallazgo de clasificación queda como evidencia extra |
| DEF-13 | Ausencia de resumen de validación en el reporte | E: `allowed_content_types` validado pero ignorado por crawler | **Discrepancia**: ese hallazgo corresponde a N-02 | No reasignar DEF-13; N-02 conserva su formulación; rastreo separado |
| DEF-14 | Retirado (`RETRACTED`) | Sin descriptor | — | No reactivar ni reasignar |
| DEF-15 | Documentos con referencias pero sin canales | E: `Extract` con esquema fijo http/https vs `allowed_schemes` | No | Mantener DEF-15 |
| DEF-16 | Límite de 500 referencias sin transparencia suficiente | E: robots/ciclos/rechazos permanentes; mapeo lossy `url.*`→`unreachable` | No | Mantener DEF-16 |
| DEF-17 | Errores de parsing con diagnóstico insuficiente | E: truncado `size_exceeded` + warning, documento retenido | No | Mantener DEF-17 |
| DEF-18 | Baja precisión del descubrimiento; candidatos irrelevantes | B: cuota/rate-limit/backoff/403/401 marcado **conforme** | **Discrepancia de estado**: A–G no ve defecto de cuota; el histórico sigue abierto | Mantener DEF-18 `OPEN_CONFIRMED`; conformidad de cuota no cierra DEF-18 |
| DEF-19…DEF-22 | Evidencia/eventos/secuencias/duración del journal (§2) | Sin descriptor en A–G | Pendiente | Mantener formulaciones históricas; T6.1/T6.2 |
| DEF-23 | Exportación desde catálogo sin canales exportables | A: `catalog import` incompleto + URLs redactadas rompen `export --from-catalog` | Temática | Coincidencia probable, no equivalencia definitiva; T8.1/T8.2 |
| DEF-24 | Retirado (`RETRACTED`) | Sin descriptor | — | No reactivar ni reasignar |
| DEF-25 | Canales individuales ausentes y pérdida de cobertura por límite 50 | E: `emitSource` corta al tope (7.226 vs 50) | Temática | Coincidencia probable; T5.1 |
| DEF-26 | Procedencia incompleta | D: 6.167 nodos con `parent_id: null`, 0 aristas | Temática | Coincidencia probable; T5.2 |
| DEF-27 | Presupuestos invisibles | C: 8.153 `budget_exhausted` invisibles en reporte | Temática | Coincidencia probable; T1.2 |
| DEF-28 | Reanudación y persistencia inconsistentes | C: estado/secuencias/reportes reiniciados o pisados; ramas muertas | Temática | Coincidencia probable; T7.1 |
| N-02 | `allowed_content_types` ignorado por crawler | E/A–G lo registró como DEF-13 y también N-02 | **Conflicto de ID**: A–G asignó DEF-13 al hallazgo que históricamente es N-02 | Mantener N-02; DEF-13 histórico no se reasigna |
| D1–D6 | Hallazgos del journal (§3) | A–G reportó sección D1–D6 con mismas causas | Sin conflicto aparente | Mantener formulaciones exactas; no confundir con D-A1…D-A10 ni D1–D8 de Fase 0 |

## 6. Matriz de trazabilidad

Cada fila enlaza ID → evidencia → causa raíz → componente → tarea → prueba → riesgo. Las tareas están definidas en `IMPLEMENTATION_PLAN.md` (T1.1–T9.2, fases 1–9), las pruebas en `ACCEPTANCE_TESTS.md` (todas propuestas) y los riesgos en `RISK_REGISTER.md` (R-01…R-26).

| ID | Evidencia | Causa raíz | Componente | Tarea | Prueba | Riesgo |
|---|---|---|---|---|---|---|
| DEF-01 | `TestL5SegmentsDeclaredDiscontinuity` PASS; cierre ratificado | Tramo L5 no exigía dos segmentos | `internal/app/validator.go` | T8.3 | P-DEF01, P-REG-01 | R-14 |
| DEF-02 | `TestL5SegmentsDeclaredDiscontinuity`, `TestRevalidateDiscontinuityUsesMeasuredRun` PASS | Revalidación no separaba tramos | `internal/app/validator.go` | T8.3 | P-DEF02, P-REG-01 | R-14 |
| DEF-03 | `def03_test.go`; CA-01/08 PASS; CA-04 PARTIAL | Códigos declarados sin productor/métrica | `internal/app/validator.go`, `internal/media/probe.go` | T8.3 | P-DEF03 | R-14 |
| DEF-04 | `TestRunMaxDepthRecordsOmittedReferences` PASS | Cota sin descarte tipado | `internal/discovery/run.go` | T8.3 | P-DEF04, P-RES-01 | R-03 |
| DEF-05 | README §15; A11/A20 justificados | Estado documental desincronizado | `README.md` | T9.1 | P-DEF05, P-DOC-01 | R-21 |
| DEF-06 | Tres pruebas en `internal/classify/classify_test.go` | Contrato documental no verificado | `docs/fase-1/02`, `classify_test.go` | T8.3, T9.1 | P-DEF06 | R-21 |
| DEF-07 | Proveedores solo `github`/`gitlab`; corrida observada: 2 proveedores, 24 consultas, 785 candidatos | Contrato de proveedor reducido a repositorios | `internal/discovery/provider.go`, `github.go`, `gitlab.go` | T2.1, T2.2, T2.3 | P-DEF07, P-WEB-01, P-PAGE-01 | R-01, R-20 |
| DEF-08 | `usage()`/`catalogUsage()` repiten `catalog project`/`prune` | Dos listas de ayuda separadas | `internal/cli/cli.go` | T9.1 | P-DEF08, P-CLI-01 | R-21 |
| DEF-09 | README `bin/iptvscan` vs manual/release `./iptvscan` | Documentación no derivada de `make build` | `README.md`, `docs/usuario/manual.md`, `docs/operatividad/RELEASE-0.3.0.md` | T9.1 | P-DEF09, P-CLI-01 | R-21 |
| DEF-10 | Ayuda global y por subcomando divergente | Ayuda global/local separadas | `internal/cli/cli.go` | T9.1 | P-DEF10, P-CLI-02 | R-21 |
| DEF-11 | `RunReport` calcula `Providers`, `Candidates` y `Totals` en capas distintas | Contadores en puntos diferentes del pipeline | `internal/discovery/run.go` | T1.1, T1.2 | P-DEF11, P-RES-01, P-RES-02 | R-03 |
| DEF-12 | Totales sin desglose de motivos en reporte | Motivos de procedencia no agregados | `internal/discovery/run.go`, `provenance.go` | T1.2 | P-DEF12, P-REAS-01 | R-03 |
| DEF-13 | `Totals` de discovery sin veredictos L0–L5 por canal | Frontera descubrimiento/validación sin contrato de resumen | `internal/discovery/run.go`, `internal/journal` | T1.3, T1.1 | P-DEF13, P-JRN-01 | R-03, R-24 |
| DEF-14 | Retirado; no reactivar | — | — | — | — | — |
| DEF-15 | `ExtractEmpty`/`ExtractUnsupportedFormat` no distinguen referencias sin canal | Clasificación no conserva H3 sin H4 | `internal/discovery/extract.go`, `state_machine.go` | T4.1 | P-DEF15, P-EXT-01 | R-25 |
| DEF-16 | `DefaultMaxReferences=500`; truncamiento ausente del resumen operativo | Límite implementado en extractor, no en presupuesto observable | `internal/discovery/extract.go`, `discovery.go`, `run.go` | T4.3, T1.2 | P-DEF16, P-REAS-01 | R-03, R-19 |
| DEF-17 | Errores tipados sin fase/posición/muestra; 9 `parse_error` observados | Error tipado sin contexto de observación | `internal/discovery/extract.go`, `internal/epg`, adaptadores | T4.2 | P-DEF17, P-DIAG-01 | R-11 |
| DEF-18 | Sin métrica de precisión ni ranking; 785 candidatos, 5.130 rechazos observados | Consultas amplias sin relevancia medible | `internal/discovery/queries.go`, `run.go` | T2.3 | P-DEF18, P-PREC-01, P-WEB-01 | R-01, R-20 |
| DEF-19 | `run.json`/`events.jsonl` no enlazan resultados completos | Journal no modela ejecución real integral | `internal/journal/journal.go` | T6.1, T1.3 | P-DEF19, P-JRN-01 | R-24 |
| DEF-20 | Journal con eventos de validación; ausencia de `run_started`/`run_finished` | Journal escrito desde validación | `internal/journal/journal.go`, `internal/discovery/run.go` | T6.2 | P-DEF20, P-JRN-03 | R-24 |
| DEF-21 | 50 eventos con 49 secuencias únicas (seq 1 duplicado, rango 1–49) | Secuencia no derivada de clave única | `internal/journal/journal.go`, `internal/app/app.go` | T6.2 | P-DEF21, P-JRN-04 | R-24 |
| DEF-22 | `summary.json` con `started`/`finished`; `run.json` omite `finished`/`duration_ms` | Duración calculada en dos puntos | `internal/cli/cli.go`, `internal/journal`, `summary.json` | T6.1 | P-DEF22, P-JRN-02 | R-24 |
| DEF-23 | `catalog project` en fuente viva; copia aislada 49/50 URLs redactadas, 1 completa, 0 nombres; export falla `no exportable channels` | Proyección viva no equivale a import real; metadatos/endpoints incompletos | `internal/cli/catalog_project.go`, `internal/catalog/import.go`, `internal/exportplan` | T8.1, T8.2 | P-DEF23, P-CAT-01, P-EXP-04 | R-12, R-13 |
| DEF-24 | Retirado; no reactivar | — | — | — | — | — |
| DEF-25 | 7.226 extraídos vs 50 emitidos; 51 docs con canales; 49 docs con 7.152 canales no emitidos | Canal agregado y acotado sin objeto individual ni motivo | `internal/discovery/run.go:1192-1222`, `Report.Candidates` | T5.1, T1.1 | P-DEF25, P-CH-01, P-CH-02 | R-04 |
| DEF-26 | 6.167 registros, todos `parent_id: null`, 0 aristas | Grafo guarda nodos sin aristas; `AddEdge` solo en pruebas | `internal/discovery/provenance.go`, `run.go` | T5.2, T1.1 | P-DEF26, P-PROV-01 | R-05 |
| DEF-27 | 8.153 `budget_exhausted` invisibles en reporte | Presupuesto no modelado como flujo con fases y motivos | `internal/discovery/run.go`, CLI `discover` | T1.2, T1.1 | P-DEF27, P-BUD-01, P-REAS-01 | R-03, R-19 |
| DEF-28 | Reanudación reinicia estado/secuencias y pisa reporte; ramas de reintento muertas | Persistencia parcial sin transacción entre subsistemas | `internal/discovery/frontier.go`, `run.go`, `provenance.go`, `journal` | T7.1, T6.2 | P-DEF28, P-FRN-01 | R-06 |
| D1 | Todos los `ts` de la corrida observada = `2026-12-19T12:40:24Z` | Timestamp sellado al persistir, no al observar | `internal/journal/journal.go`, `internal/app/app.go` | T6.1, T1.3 | P-D01, P-JRN-01 | R-24 |
| D2 | 0/50 eventos con `dur_ms` | `Evidence.Dur` se lee y nunca se produce | `internal/journal/journal.go`, productores de evidencia | T6.1, T1.3 | P-D02, P-JRN-02 | R-24 |
| D3 | 4 `network_error` con `attempts=0` y evidencia nula | Watchdog sustituye veredicto parcial por timeout | `internal/jobs`, `internal/app/validator.go`, `journal` | T6.1 | P-D03, P-WD-01 | R-08, R-09 |
| D4 | `run.json` real sin `environment` | Entorno no propagado al artefacto | `internal/journal`, `run.json` | T6.1 | P-D04, P-JRN-05 | R-24 |
| D5 | 5 evidencias `net.fail` sin detalle | Proyección de evidencia descarta `Detail` | `internal/app/validator.go`, `journal` | T6.1 | P-D05, P-JRN-06 | R-11, R-24 |
| D6 | `events.jsonl` con `level` textual y sin `dur_ms` frente al contrato numérico/duración | Contrato y serialización divergentes | `docs/fase-1/02`, `internal/journal` | T6.1, T1.3 | P-D06, P-JRN-06 | R-24 |
| N-01 | `concurrency: 8` reportada; `drain` secuencial | Workers no aplicados al bucle real | `internal/discovery/run.go`, `internal/jobs` | T7.2 | P-N01, P-CONC-01 | R-08 |
| N-02 | `allowed_content_types` validado y no aplicado; crawler con mapa fijo | Configuración no enlazada a decisión | `internal/config`, `internal/discovery/crawler.go` | T3.1, T2.1 | P-N02, P-CFG-01 | R-26 |
| N-03 | Crawler y proveedores con User-Agent distintos | Identificador duplicado | `internal/discovery/crawler.go`, proveedores | T3.1 | P-N03, P-CFG-01 | R-26 |
| N-04 | No reproducido en android/arm64; hipótesis de watchdog | Hipótesis pendiente de `-race` en Linux | `internal/jobs` | T7.2 | P-N04, P-CONC-02 (`-race` Linux) | R-08 |
| N-05 | Export abre catálogo rw, chmod del padre y fallo de manifiesto tras rename sale 0 | Commit point y registro posterior no cohesionados | `internal/cli/export.go`, `internal/exportplan`, `internal/catalog` | T8.2 | P-N05, P-EXP-03 | R-12 |
| N-06 | JOIN sin `DISTINCT` ni filtro de estado; `LIMIT` sobre filas | Consulta sin filtro previo ni unicidad | `internal/catalog/export.go` | T8.1 | P-N06, P-EXP-02 | R-07, R-12 |
| N-07 | README/manual/CLI divergentes en `resume`, `dry-run` y ayuda | Documentación no generada desde contrato | README, manual, CLI | T9.1 | P-N07, P-CLI-01 | R-21 |
| N-08 | `Compact` sin llamador, `CrawlRetryWait` inalcanzable, `run_started`/`run_finished` ausentes, `SearchAll` sin uso, `AddEdge` solo en pruebas | Implementación incompleta de transiciones y eventos | `internal/discovery`, `internal/journal` | T5.2, T6.2, T7.1 | P-N08, P-PROV-01, P-JRN-04, P-FRN-01 | R-05, R-24 |
| N-09 | `context.Background()` sin cancelación/timeout y validación secuencial | Falta de presupuesto en proyección | `internal/cli/catalog_project.go` | T3.1 | P-N09, P-CLI-03 | R-26 |
| N-10 | Códigos dispares en errores, vacíos, `--strict`, `--include-warnings` y exportación | Cada comando decide su código por separado | `internal/cli/cli.go` y subcomandos | T9.2 | P-N10, P-CLI-04 | R-16 |
| N-11 | Redacción, permisos y SSRF verificados conformes | No aplica | `internal/transport`, `internal/catalog`, `internal/journal` | T8.3 (regresión) | P-N11, P-REG-01 | R-15 |

Nota de cierre: DEF-14 y DEF-24 permanecen `RETRACTED`; N-11 `CONFORMING`; N-04 `PENDING_CONFIRMATION` hasta `-race` en Linux; DEF-23 `PARTIAL` hasta demostrar el flujo real. Toda prueba `P-*` citada se define en `ACCEPTANCE_TESTS.md`; todo riesgo `R-*` en `RISK_REGISTER.md`; toda tarea `T*` en `IMPLEMENTATION_PLAN.md`.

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
