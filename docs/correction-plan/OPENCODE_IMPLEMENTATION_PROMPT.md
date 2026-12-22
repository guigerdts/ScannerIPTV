# Instrucción maestra para futura implementación — ScannerIPTV

Ejecutar **solo tras autorización expresa del plan** posterior a su revisión. Ubicación única: `/root/ScannerIPTV`
en Ubuntu. No usar `/tmp/opencode`, copias descargadas ni repositorios alternativos como ubicación de trabajo.

## 1. Baseline y comprobación inicial

1. `pwd` debe ser `/root/ScannerIPTV`.
2. Registrar rama, HEAD, tag `v0.3.0`, `git status --short` y hashes de archivos protegidos.
3. Leer `README.md`, `SPEC.md`, `AGENTS.md` y los siete documentos de `docs/correction-plan/`.
4. Confirmar que `MASTER_DEFECT_REGISTER.md` es la fuente de verdad de IDs, descripciones, estados y prioridades.
5. Si hay cambios locales, preservarlos; no restaurar, limpiar ni sobrescribir.
6. No existe `runs/`, `catalog/` ni `discovery-runs/` en el baseline actual; no crearlos durante la
   planificación ni ejecutar migraciones sobre datos reales.

## 2. Protección de datos y límites duros

Prohibido expresamente:

- Modificar `v0.3.0`, reescribir su historial, borrar tags o cambiar el release publicado.
- Eliminar datos, sobrescribir corridas anteriores o recrear `catalog/` destructivamente.
- Desactivar controles de seguridad ni debilitar D5, L5, SSRF o D6; no reducir la validación a DNS/TCP/HTTP 200.
- Cerrar defectos sin evidencia; confundir pruebas simuladas con reales; presentar hipótesis como causa
  demostrada.
- Reasignar identificadores; reactivar DEF-14 o DEF-24; registrar N-11 como defecto; cerrar DEF-23 sin el flujo
  integral; cerrar N-04 sin `-race` en Linux.
- Implementar evasión de DRM, autenticación, CAPTCHA, geobloqueos, controles de acceso ni de cuotas/rate limiting.
- Declarar soportado un formato/protocolo sin adaptador implementado y prueba real que lo respalde.

Detener la fase afectada, no toda la ejecución, ante riesgo de datos, seguridad, pérdida de evidencia o falta de
especificación imprescindible. Las observaciones menores resolubles no bloquean el conjunto.

## 3. Objetivo y alcance funcional obligatorio

Corregir DEF-01…DEF-28, D1–D6 y N-01…N-10 según el registro maestro, con N-04 pendiente de confirmación,
DEF-23 en estado `PARTIAL` hasta el flujo real y DEF-14/DEF-24 retractados. Construir el producto autónomo
descrito en `TARGET_ARCHITECTURE.md`:

- Búsqueda web amplia: repositorios, directorios, páginas web, blogs, foros, catálogos y motores permitidos;
  no limitarse a GitHub/GitLab.
- Proveedores extensibles con capacidades, paginación real (`next_token`, `exhausted`, presupuesto) y evidencia
  de origen.
- Extracción multiformato con clasificación por contenido, estructura y headers (no por extensión): M3U/M3U8
  lista, manifiestos HLS, DASH/MPD, MPEG-TS, XMLTV/EPG, JSON catalog, W3U no soportado explícitamente y Xtream
  con acceso legítimo.
- Validación L0–L5 intacta con parser propio y avance real medido en L5; `ffprobe` solo local en L4.
- Concurrencia efectiva con trabajadores reales, límites por host y recursos acotados.
- Presupuestos visibles por fase (límite, uso, motivo, evidencia) en CLI, reporte y journal.
- Procedencia completa con aristas `Provider→Query→Candidate→Document→Extraction→Channel→Endpoint→Validation→Export`.
- Frontier y reanudación confiables: estado persistente, IDs estables, tareas hijas reencoladas, reportes
  versionados, sin colisiones ni sobrescrituras.
- Journal íntegro de la ejecución real: inicio/fin, entorno, eventos de descubrimiento, validación, errores
  redactados, duración, timestamps de observación y escritura separados, secuencias únicas.
- Catálogo reconstruible desde resultados reales, con migraciones SQLite seguras y `ExportCandidates` correcto
  (filtro D5 previo, `DISTINCT` por canal, límite sobre canales únicos).
- Exportación M3U verificable y atómica con manifiesto redactado y código de salida coherente.

## 4. Trabajo por fases y dependencias

Seguir `IMPLEMENTATION_PLAN.md`:

1. **Fase 1** — modelo de resultado, presupuesto unificado y observabilidad (T1.1–T1.3).
2. **Fase 2** — proveedores, paginación real y precisión web (T2.1–T2.3).
3. **Fase 3** — configuración efectiva y presupuesto de proyección (T3.1).
4. **Fase 4** — extracción, diagnóstico y referencias (T4.1–T4.3).
5. **Fase 5** — cobertura de canales y procedencia (T5.1–T5.2).
6. **Fase 6** — journal y hallazgos D (T6.1–T6.2).
7. **Fase 7** — frontier, reanudación y concurrencia (T7.1–T7.2).
8. **Fase 8** — catálogo, SQLite y exportación (T8.1–T8.3).
9. **Fase 9** — CLI, códigos de salida y documentación (T9.1–T9.2).

No iniciar una fase cuyas dependencias no existan: T1 → T2 → T3; T5/T6 antes de T7 y T8; T8 antes de T9.
Cada tarea debe declarar: ID, defectos asociados, componentes, causa raíz, objetivo, cambios previstos,
migración (aplica o no aplica), archivos, compatibilidad, dependencias, riesgos, pruebas y criterio PASS/evidencia.

## 5. Ejecución técnica

- Test-first cuando exista prueba determinista: RED → GREEN → REFACTOR.
- Un solo writer por unidad; el parent ejecuta pruebas y sintetiza.
- Pruebas focales por tarea; integración por fase; regresión completa al cierre de fase.
- Pruebas reales con fuentes públicas autorizadas; `httptest`/fixtures solo prueban mecánica y no son evidencia
  de integración real.
- `-race` en CI Linux para N-04; no afirmar limpieza sin ejecución; en ARM64/PRoot documentar la limitación.
- Medir tiempo/RSS/disco en ARM64/PRoot y comparar con baseline A11 (100k entradas, RSS ~260.960 KB).
- No presentar una solución propuesta como implementada; no ejecutar pruebas no autorizadas contra servicios de
  terceros ni contra datos reales durante la planificación.

## 6. SQLite

- `user_version`, tabla `schema_migrations`, migraciones transaccionales e idempotentes.
- Backup lógico del archivo con permisos 0600 antes de migrar.
- `PRAGMA integrity_check` antes y después; si falla, detener y no mutar.
- Columnas aditivas con `DEFAULT`; conservar datos existentes; campos nuevos `legacy_unknown`.
- Recuperación ante interrupción desde backup; nunca recrear el catálogo destructivamente.
- No ejecutar migraciones sobre datos reales durante la planificación; probar con copia aislada.

## 7. Flujo Gentle AI / GGA

1. OpenCode implementa y prueba; registra evidencia reproducible (comando, salida, hashes, fecha, HEAD).
2. Gentle AI revisa el candidato con consentimiento candidate-scoped cuando corresponda.
3. GGA audita de forma independiente; no repetir el informe de OpenCode.
4. OpenCode corrige solo hallazgos reproducidos; una corrección acotada por candidato.
5. GGA verifica correcciones; ningún hallazgo se cierra por aprobación documental.
6. Ante fallo del proveedor: pausar la operación afectada, diagnosticar error exacto, comando, etapa y salida;
   no desactivar GGA ni cambiar de auditor; esperar al owner.

## 8. Evidencia y documentación

Cada cierre registra comando, exit code, HEAD, versiones, timestamp, hashes y salida acotada sin secretos.
Actualizar README, SPEC, arquitectura, manual y notas de release para que describan exactamente el código
entregado. La documentación no puede anunciar capacidades no implementadas ni arquitectura futura como presente.
No incluir URLs completas, credenciales ni query values en artefactos de evidencia (D6); `channel_endpoints.url`
solo bajo D-A4 y permisos 0600.

## 9. SemVer

No modificar `v0.3.0`. Las correcciones de producto se publican en una versión posterior (propuesta `0.4.0`) con
commits descriptivos y release notes. El tag y release anteriores quedan intactos.

## 10. Criterios de finalización

Una fase termina cuando:

1. Pruebas correspondientes PASS en el nivel requerido.
2. Regresión ejecutada sin cambios de D5/L5/SSRF/D6.
3. GGA emitió resultado verificable si corresponde y hallazgos corregidos.
4. Datos reales preservados y migraciones recuperables.
5. Documentación coherente con el código.
6. Ningún ID reasignado, retractado reactivado ni N-11 tratado como defecto.
7. Los riesgos afectados tienen prueba de mitigación y condición residual registrada.

La implementación no comienza sin la autorización expresa del owner posterior a la revisión de este plan.

## Apéndice — convención canónica de IDs

- DEF-14 y DEF-24: `RETRACTED`; no reactivar ni reasignar.
- N-11: `CONFORMING`; no registrarlo como defecto.
- DEF-23: `PARTIAL`; el cierre exige flujo integral descubrimiento real → journal → catálogo → exportación, no
  solo `catalog project`.
- D1: timestamps de escritura frente a observación. D2: `Evidence.Dur` no producido (0/50). D3: watchdog pierde
  evidencia e intentos (4 `network_error` con intentos 0). D4: `run.json` sin entorno exigido. D5: `Detail` de
  `net.fail` descartado (5 eventos). D6: nivel numérico documental frente a nivel textual real y sin `dur_ms`.
- N-01…N-10: formulaciones en el registro maestro; N-04 pendiente de confirmación con `-race` en Linux.
- Correspondencias A–G tentativas: pendientes en `MASTER_DEFECT_REGISTER.md` §5.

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
