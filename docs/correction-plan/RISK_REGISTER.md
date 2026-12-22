# Registro de riesgos — plan de correcciones posteriores a v0.3.0

Documento de planificación. Ningún riesgo se marca mitigado antes de ejecutar su prueba de mitigación.
Las tareas `T*` existen en `IMPLEMENTATION_PLAN.md`; las pruebas `P-*` son propuestas y se definen en
`ACCEPTANCE_TESTS.md`. Las cifras de la corrida observada están en `MASTER_DEFECT_REGISTER.md` §0 y no se
generalizan a todas las corridas.

| ID | Riesgo | Prob. | Impacto | Prioridad | Defectos | Tareas | Mitigación | Prueba de mitigación | Condición residual aceptable |
|---|---|---|---|---|---|---|---|---|---|
| R-01 | Descubrimiento web sin precisión | Alta | Medio | P1 | DEF-07, DEF-18 | T2.1, T2.2, T2.3 | Ranking explicable, corpus, fuentes autorizadas | P-WEB-01, P-PREC-01, P-DEF18 | Precisión documentada; dominio limitado por owner |
| R-02 | Paginación incompleta y pérdida de candidatos | Alta | Alto | P0 | DEF-07, DEF-18 | T2.2 | `next_token` persistido, `exhausted` y evento por página | P-PAGE-01, P-DEF07 | Página no consumida solo con `budget_exhausted` u otro motivo tipado |
| R-03 | Presupuesto inconsistente entre fases | Alta | Alto | P0 | DEF-11, DEF-12, DEF-16, DEF-27 | T1.2 | Modelo `budget` único y razones tipadas | P-BUD-01, P-REAS-01 | Sin mezcla de `rejected`/`budget_exhausted`; suma cuadra |
| R-04 | Pérdida de canales por límite de 50 | Alta | Crítico | P0 | DEF-25 | T5.1 | Objeto por canal y motivo `limited` | P-CH-01, P-CH-02, P-DEF25 | 7.226 objetos y 49 documentos con 7.152 canales explicados |
| R-05 | Corrupción de procedencia | Media | Crítico | P0 | DEF-26, N-08 | T5.2, T7.1 | Aristas obligatorias, `AddEdge` productivo, D6 intacto | P-PROV-01, P-DEF26 | Nodos `legacy_unknown` solo como deuda explícita; cero aristas huérfanas |
| R-06 | Reanudación con colisiones de ID | Media | Crítico | P0 | DEF-28 | T7.1 | `task_id` estable, lease, contadores restaurados | P-FRN-01, P-DEF28 | Sin duplicados ni sobrescritura tras interrupción |
| R-07 | Duplicación de canales por JOIN de endpoints | Alta | Alto | P0 | N-06 | T8.1 | `DISTINCT`/agrupación por `channel_id`, filtro D5 previo | P-N06, P-EXP-02 | Un canal por fila y límite sobre entidades |
| R-08 | Errores de concurrencia / watchdog | Media | Alto | P0 | N-01, N-04, D3 | T7.2, T6.1 | Workers reales, límites, evidencia parcial preservada, `-race` Linux | P-CONC-01, P-CONC-02, P-WD-01 | N-04 confirmado o descartado con evidencia; sin carreras observadas |
| R-09 | Pérdida de evidencia por watchdog | Media | Crítico | P0 | D3, DEF-19 | T6.1 | No sustituir veredicto parcial; conservar intentos | P-WD-01, P-D03 | Timeout con intentos y evidencia parcial |
| R-10 | Migraciones SQLite destructivas | Media | Crítico | P0 | DEF-23, DEF-28 | T8.1 | `user_version`, backup 0600, `integrity_check`, idempotencia, recuperación | P-MIG-01 | Sin borrado y recuperación verificada |
| R-11 | Redacción de URLs insuficiente | Media | Crítico | P0 | DEF-26, N-05 | T5.2, T8.1 | D6 por denegación; D-A4 solo en endpoint 0600 | P-D6-01, P-D05, P-EXP-04 | Sin secretos en evidencia/manifiesto; D-A4 aislado |
| R-12 | Exportación inválida o incompleta | Media | Crítico | P0 | DEF-23, N-05, N-06 | T8.1, T8.2 | `m3u` verificado, D5, decisión por canal, commit cohesionado | P-EXP-01, P-EXP-02, P-EXP-03, P-EXP-04 | Artefacto publicado coherente con manifiesto |
| R-13 | Endpoints incompletos en catálogo | Alta | Alto | P0 | DEF-23 | T8.1 | Importar resultados reales con endpoint bajo D-A4; no solo `catalog project` | P-DEF23, P-CAT-01 | Flujo real journal→catálogo→exportación |
| R-14 | Regresión D5/L5 | Baja | Crítico | P0 | Protección de contrato | Todas (verificación T8.3) | No tocar `classify.Policy`/`m3u.Writer`; regresión | P-L5-01, P-REG-01, P-DEF01…P-DEF04 | Cero cambios de política |
| R-15 | Regresión SSRF/D6 | Baja | Crítico | P0 | Protección de seguridad | T2.1, T8.1, T8.3 | Guarda, redirecciones, `ffprobe` local, redacción | P-SEC-01, P-D6-01, P-N11 | Cero violaciones |
| R-16 | Códigos de salida inconsistentes | Alta | Medio | P1 | N-10, N-05 | T9.2, T8.2 | Matriz única de exit codes | P-CLI-04, P-N10 | Código uniforme por condición |
| R-17 | Compatibilidad ARM64/PRoot | Media | Alto | P1 | N-01, N-04, DEF-27 (entorno) | Todas (verificación T7.2, T1.2) | `CGO_ENABLED=0`, medición RSS/tiempo, sin CGO salvo autorización | P-PERF-01, P-CONC-01 | Suite verde en entorno objetivo y RSS acotado |
| R-18 | Dependencias externas nuevas | Baja | Medio | P2 | Arquitectura | T2.1 | Justificación y coste; evitar dependencias innecesarias | Revisión de `go.mod` | Solo dependencias aprobadas |
| R-19 | Consumo de memoria y almacenamiento | Alta | Alto | P0 | DEF-16, DEF-27, DEF-25 | T1.2, T5.1 | Streaming, lotes, retención, temporales fuera del worktree | P-PERF-01, P-CH-01 | Sin OOM ni disco lleno; RSS medido |
| R-20 | Falta de evidencia real | Alta | Alto | P0 | DEF-07, DEF-18, A-D1/A-D7/A-D8 | T2.3, P-WEB-01 | Corridas autorizadas, no mocks como evidencia | P-WEB-01, P-L5-01 | Informe fechado con hashes |
| R-21 | Documentación divergente | Alta | Medio | P2 | DEF-08, DEF-09, DEF-10, N-07 | T9.1 | Tabla única de comandos; docs derivadas; verificar checkboxes y pruebas | P-CLI-01, P-CLI-02, P-DOC-01, P-N07 | Cero contradicciones y referencias resueltas |
| R-22 | Definiciones históricas ausentes o mal atribuidas | Media | Medio | P1 | DEF-19…DEF-22, DEF-07…DEF-28, N-01…N-10 | Transversal (registro maestro) | No cerrar sin formulación; owner confirma; tabla §5 para discrepancias A–G | Revisión cruzada del registro (sin P-* ejecutada) | IDs históricos conservados; correspondencias pendientes explícitas |
| R-23 | Reactivación de retractados / reasignación de IDs | Baja | Medio | P1 | DEF-14, DEF-24, N-11 | Todas (validación T9.1/T8.3) | Registro maestro como fuente de verdad; validación cruzada | Auditoría de IDs (sin P-* ejecutada) | Cero reactivaciones; N-11 no es defecto |
| R-24 | Journal sin tiempo/detalle real | Alta | Alto | P0 | DEF-19…DEF-22, D1…D6 | T6.1, T6.2 | Observación vs escritura, `dur_ms`, detalle redactado, secuencias únicas | P-D01…P-D06, P-JRN-01…P-JRN-06 | Artefactos reproducibles y reconstruibles |
| R-25 | Pérdida semántica entre referencias y canales | Media | Alto | P1 | DEF-15, DEF-17 | T4.1, T4.2 | Conservar H3/H4 y diagnóstico con fase/posición/muestra redactada | P-EXT-01, P-DIAG-01, P-DEF15, P-DEF17 | Cada documento con refs sin canales explicado; parsing sin secretos |
| R-26 | Configuración validada no efectiva / proyección sin cancelación | Media | Alto | P1 | N-02, N-03, N-09 | T3.1 | Consumo efectivo de `allowed_content_types`, UA único, contexto cancelable y concurrencia acotada | P-CFG-01, P-N02, P-N03, P-N09, P-CLI-03 | Comportamiento observable coincide con la config |

## Condiciones de cierre de riesgo

Un riesgo pasa a `MITIGATED` solo cuando: prueba de mitigación PASS, resultado registrado con comando/hash/fecha,
regresión ejecutada y GGA verificó el candidato si aplica. Si la mitigación es parcial, se mantiene `OPEN` y se
documenta la condición residual aceptada. Una prueba simulada no mitiga un riesgo que exige nivel Real o de
recuperación.

## Apéndice — convención canónica de IDs

- DEF-14 y DEF-24: `RETRACTED`; no reactivar ni reasignar.
- N-11: `CONFORMING`; no registrarlo como defecto.
- DEF-23: `PARTIAL`; el cierre exige flujo integral descubrimiento real → journal → catálogo → exportación, no
  solo `catalog project`.
- D1: timestamps de escritura frente a observación. D2: `Evidence.Dur` no producido (0/50). D3: watchdog pierde
  evidencia e intentos (4 `network_error` con intentos 0). D4: `run.json` sin entorno exigido. D5: `Detail` de
  `net.fail` descartado (5 eventos). D6: nivel numérico documental frente a nivel textual real y sin `dur_ms`.
- N-01…N-10: formulaciones en el registro maestro; N-04: PENDING_CONFIRMATION — DIFERIDO. Limitación conocida y aceptada temporalmente; no bloquea la liberación v0.4.0. La CI Linux puede conservarse como verificación futura opcional.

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
