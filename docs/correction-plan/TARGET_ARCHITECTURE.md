# Arquitectura objetivo — ScannerIPTV autónomo

Documento de planificación. Describe el producto objetivo; no afirma que esté implementado en v0.3.0.
ScannerIPTV es independiente de CoperNicoTV y de cualquier reproductor externo; el M3U debe ser importable por
un reproductor externo sin integrarlo. No es un reproductor ni un simple comprobador HTTP de disponibilidad.
La ejecución es local sin backend propio en la nube; el descubrimiento es autónomo desde fuentes públicas
autorizadas y la validación conserva la regla L5.

## 1. Alcance funcional obligatorio

El producto objetivo debe:

1. Descubrir fuentes IPTV públicas y autorizadas por sí mismo, sin exigir lista inicial al usuario
   (entrada manual de archivo/URL/Xtream solo como semilla complementaria).
2. Buscar en superficies web amplias: repositorios, directorios, páginas web, blogs, foros, catálogos y
   motores de búsqueda permitidos; no limitarse a GitHub/GitLab.
3. Identificar recursos candidatos con evidencia de origen y ranking explicable.
4. Consumir paginación real de proveedores con tokens de continuación persistidos y estado `exhausted`.
5. Extraer recursos y canales en multiformato preservando URLs y metadatos.
6. Clasificar formatos por contenido, estructura y headers, usando la extensión solo como pista.
7. Validar mediante L0–L5 con parser propio y avance real medido.
8. Mantener procedencia completa y evidencia verificable con redacción D6.
9. Consolidar resultados individuales por entidad: canal, documento, extracción, endpoint, observación,
   decisión de exportación.
10. Hacer visibles presupuestos, límites, rechazos y cortes en CLI, reporte y journal.
11. Ejecutar concurrencia efectiva con límites reales y presupuestos acotados.
12. Reescribir/reanudar frontier de forma consistente y persistente.
13. Producir un journal íntegro de la ejecución real.
14. Mantener un catálogo reconstruible desde resultados reales, con migraciones seguras.
15. Generar M3U verificables que respeten D5 y el contrato de salida.

## 2. Límites legales y de seguridad

- No implementar evasión de DRM, CAPTCHA, autenticación, geobloqueos, controles de acceso, restricciones de
  servicios ni de cuotas/rate limiting. Solo fuentes y credenciales que el usuario está autorizado a usar.
- Respetar `robots.txt`, ToS, cuotas y políticas de proveedores; registrar motivos tipados de bloqueo o cuota.
- Mantener SSRF guard, validación de redirecciones, control DNS/IP, `ffprobe` sobre archivo local escrito por
  nuestro transporte y redacción D6.
- No exportar directivas DRM/decryption (`#KODIPROP` claves de licencia); esa entrada es `NO COMPATIBLE`.
- La responsabilidad legal es del usuario; el `notice` oficial debe permanecer en ayuda y documentación, sin
  exigir declaraciones de derechos por fuente para exportar (D5 decide).

## 3. Descubrimiento y proveedores

### 3.1 Puerto extensible

```text
Provider {
  ID, Capabilities,
  Search(ctx, Query, Page) -> ResultPage,
  FetchDocument(ctx, Candidate) -> Document,
  Close()
}
ResultPage {
  candidates, next_token, exhausted, used_budget, source_evidence
}
```

Un nuevo proveedor se registra sin modificar el bucle `run.go`. Los proveedores actuales (`github`, `gitlab`)
migran al puerto y se añaden proveedores web autorizados. Tareas: T2.1, T2.2, T2.3.

### 3.2 Superficies

Repositorios públicos, directorios, páginas, blogs, foros, catálogos y búsqueda web permitida. Cada superficie
declara capacidades, política y presupuesto. La evidencia de origen incluye proveedor, consulta, fecha,
referencia pública, URL extraída redactada y fingerprint. Tarea: T2.3.

### 3.3 Paginación efectiva

- `next_token`: opaco, devuelto por el proveedor, persistido en frontier.
- `exhausted`: estado terminal verdadero cuando el proveedor agota páginas.
- `max_pages`: límite configurable por proveedor y por corrida.
- `budget_per_provider`: consultas, páginas, bytes y tiempo.
- Recuperación: al reanudar se conservan token y número de página.
- Evidencia: cada página procesada produce evento con `provider_id`, `query_id`, `page_index`,
  `next_token_hash` y `count`.
- Cuotas/errores: `quota_exhausted` o `provider_error` con motivo tipado; nunca reintento infinito.

Tareas: T2.1, T2.2; persistencia en T7.1.

## 4. Extracción y clasificación por contenido

Formatos: M3U básico y extendido; M3U8 como lista IPTV; M3U8 como manifiesto HLS; DASH/MPD; MPEG-TS; XMLTV/EPG;
JSON catalog; W3U con estado explícito de no soporte; Xtream Codes con acceso legítimo e información
suficiente.

Detección por contenido, estructura y headers de respuesta; la extensión es solo una pista. Una M3U8 de lista
no es un manifiesto HLS. Un manifiesto master/media no es una lista de canales. Un MPD válido solo habilita L3;
nunca autoriza un veredicto funcional por sí solo. Un stream directo no es inválido por no tener manifiesto.

Se preservan metadatos, atributos `#EXTINF`, directivas `#EXTVLCOPT`/`#EXTHTTP`/`#EXTGRP` y URLs byte a byte
(tokens, query, paths, headers, credenciales embebidas), resolviendo solo URLs relativas contra la base correcta
y sujeto a D6 en artefactos de evidencia. Tareas: T4.1, T4.2, T4.3, T5.1.

## 5. Validación L0–L5

| Nivel | Definición contractual | Evidencia |
|---|---|---|
| L0 | Transporte DNS/connect/TLS | `net.ok`, error tipado |
| L1 | HTTP status y redirecciones seguras | `http.ok`, status |
| L2 | Estructura detectada por contenido | `structure.*` |
| L3 | Recursos referenciados accesibles | `resources.*` |
| L4 | `ffprobe` local sobre archivo escrito por nuestro transporte | `probe.ok` / `probe.*` |
| L5 | Avance real de media medido por parser propio | `advance.ok` / `advance.*` |

No se redefinen niveles para facilitar la arquitectura. Se conservan nueve estados, precedencia congelada y
`classify.Policy`. `FUNCIONAL` y `FUNCIONAL CON ADVERTENCIAS` requieren L5; L4 solo es `INDETERMINADO`. `ffprobe`
nunca actúa como sonda de red ni recibe URL/headers; se ejecuta solo a L4. `net.fail` conserva detalle
redactado; el watchdog conserva intentos y evidencia parcial. D5: solo `FUNCIONAL` por defecto;
`--include-warnings` añade advertencias; `--strict` anula configuración que habilite advertencias. Tareas:
T4.2, T6.1, T8.3.

## 6. Modelo de resultados

Entidades individuales con identidad, estado y relaciones:

| Entidad | Campos mínimos |
|---|---|
| Provider | `provider_id`, kind, capability, policy, budget |
| Query | `query_id`, provider_id, text, seed, created_at |
| Candidate | `candidate_id`, query_id, fingerprint, redacted_url, relevance, state, reason |
| Document | `document_id`, candidate_id, content_type, bytes, fetch_state, truncated |
| Extraction | `extraction_id`, document_id, format, refs_count, channels_count, reason |
| Channel | `channel_id`, extraction_id, raw_url, metadata, state, reason |
| Endpoint | `endpoint_id`, channel_id, url (D-A4), fingerprint, headers_hash |
| ValidationObservation | `obs_id`, channel_id, run_id, verdict, level, evidence_summary |
| ExportDecision | `export_id`, channel_id, included, reason, obs_id, provenance_id |

Totales separados: extraídos, validados, funcionales, con advertencias, no funcionales, pendientes, descartados,
limitados, exportados. Un canal extraído nunca desaparece por un límite de emisión: queda `limited` con motivo.
Tarea: T1.1; cobertura individual en T5.1.

## 7. Presupuesto unificado

Presupuesto por fase con `limit`, `used`, `reason`, `evidence`: consultas, páginas, candidatos, documentos,
referencias, canales, bytes, tiempo, recursos multimedia y concurrencia. `budget_exhausted` nunca se suma a
`rejected`; `truncated` se mantiene separado. Cada corte genera contador, evento de journal y motivo visible en
CLI. Tarea: T1.2.

## 8. Procedencia

Grafo obligatorio:

```text
Provider → Query → Candidate → Document → Extraction → Channel → Endpoint → Validation → Export
```

Cada nodo guarda ID estable, timestamps y relación. `AddEdge` debe usarse en producción, no solo en pruebas.
D6 prohíbe URLs completas en artefactos de evidencia; el endpoint operativo sigue D-A4 (`channel_endpoints.url`
0600). La ausencia de arista es un defecto, no una opción. Tareas: T5.2, T1.1.

## 9. Frontier y reanudación

- Estados persistentes y transiciones válidas; IDs estables; lease; backoff; reintento ejecutable.
- Tareas hijas de documentos completados se reencolan si faltan.
- Contadores y dedupe se restauran desde disco, no desde memoria.
- Reportes anteriores se versionan; nunca se sobrescriben.
- Proveedores no se reconsultan sin motivo; ramas de reintento (`CrawlRetryWait`) son alcanzables.
- Continuidad verificable entre frontier, procedencia, journal y resultados.
- Reanudación correcta no se demuestra solo saltando tareas terminales.

Tarea: T7.1; concurrencia efectiva en T7.2.

## 10. Journal

Debe registrar ejecución real: inicio/fin, entorno, proveedor y consulta, candidatos, documentos, extracciones,
canales, validaciones, errores detallados redactados, duración, motivos de descarte, presupuestos y exportación.
`ts_observed` y `ts_written` separados; `Evidence.Dur` producido y serializado; watchdog conserva evidencia e
intentos; detalle de `net.fail` redactado; representación única de nivel/duración entre contrato y artefacto;
secuencias únicas y monótonas por corrida. Tareas: T6.1, T6.2, T1.3.

## 11. Catálogo reconstruible, SQLite y exportación

- El catálogo SQLite es una proyección reconstruible, no autoridad de evidencia; D6 rige journal, procedencia,
  consultas y manifiestos, con la excepción ratificada de `channel_endpoints.url` (0600, D-A4).
- `catalog import` desde resultados reales preserva metadatos, endpoints utilizables, estados, observaciones,
  procedencia, historial y decisiones. No confundir con `catalog project` (fuente viva).
- Migraciones SQLite transaccionales con `user_version`, `schema_migrations`, backup lógico 0600,
  `PRAGMA integrity_check` antes/después, idempotencia, recuperación y datos antiguos conservados como
  `legacy_unknown`; nunca recreación destructiva.
- `ExportCandidates` filtra por estado D5 antes de seleccionar, usa `DISTINCT`/agrupación por `channel_id` y
  aplica el límite a canales únicos, no a filas de JOIN.
- Un canal incluido o excluido tiene motivo verificable en el manifiesto; publicación atómica y manifiesto
  cohesionados: un error posterior al rename no contradice el artefacto publicado; permisos consistentes.
- Sin modificar `m3u.Writer` ni `classify.Policy` salvo hallazgo reproducible autorizado.
- El M3U cumple el contrato de salida (publicación atómica, re-parseo independiente, verificación de pares
  `#EXTINF`/URL, re-emisión de directivas, exclusiones D5).

Tareas: T8.1, T8.2, T8.3; CLI en T9.1/T9.2.

## 12. Concurrencia y recursos

Workers reales, límites globales y `per_host`, `media_procs`, memoria acotada, watchdog, cancelación y reintentos
persistentes. En ARM64/PRoot, `ffprobe` cuesta ~240 ms y ~30 MB por llamada; el paralelismo nominal no es prueba
de efectividad. La concurrencia debe demostrarse con `-race` en Linux y medición real en el entorno objetivo;
N-04 queda pendiente hasta esa verificación. Tarea: T7.2; presupuesto en T1.2.

## 13. CLI y documentación

Una tabla única de comandos genera ayuda global, ayuda por subcomando y documentación. Ruta del binario derivada
de `make build`. Matriz única de códigos de salida. `-h`, `--help`, `help` y `cmd --help` coherentes. Sin comandos
duplicados; `resume`, `dry-run` y ayuda coinciden con el comportamiento real. Tareas: T9.1, T9.2.

## 14. Trazabilidad de arquitectura

| Capacidad | Defectos | Tareas | Riesgos | Contrato |
|---|---|---|---|---|
| Puerto de proveedores + paginación + búsqueda web | DEF-07, DEF-18, N-02 | T2.1, T2.2, T2.3 | R-01, R-02, R-20 | A-D1, A-D7 |
| Modelo de resultados y presupuesto | DEF-11…13, DEF-16, DEF-25, DEF-27 | T1.1, T1.2, T1.3, T5.1 | R-03, R-04, R-19 | H1–H9, R9 |
| Extracción multiformato y diagnóstico | DEF-15, DEF-17 | T4.1, T4.2, T4.3 | R-11, R-25 | D5, L5, D6 |
| Procedencia con aristas | DEF-26, N-08 | T5.2, T1.1 | R-05, R-11 | A-D5, D6 |
| Journal de ejecución y hallazgos D | DEF-19…22, D1…D6 | T6.1, T6.2, T1.3 | R-09, R-24 | docs 02/03 |
| Frontier transaccional y concurrencia | DEF-28, N-01, N-04, N-08 | T7.1, T7.2 | R-06, R-08, R-17 | fase 1-bis |
| Configuración efectiva | N-02, N-03, N-09 | T3.1 | R-26 | contrato de configuración |
| Catálogo/exportación + SQLite | DEF-23, N-05, N-06 | T8.1, T8.2, T8.3 | R-07, R-10, R-12, R-13 | A-D4, D5, D6 |
| CLI/documentación | DEF-05, DEF-06, DEF-08…10, N-07, N-10 | T9.1, T9.2 | R-16, R-21 | contrato CLI |
| Protección de seguridad | N-11 (conforme) | T8.3 | R-14, R-15 | SSRF, D6, D5, L5 |

## Apéndice — convención canónica de IDs

- DEF-14 y DEF-24: `RETRACTED`; no reactivar ni reasignar.
- N-11: `CONFORMING`; no registrarlo como defecto.
- DEF-23: `PARTIAL`; el cierre exige flujo integral descubrimiento real → journal → catálogo → exportación, no
  solo `catalog project`.
- D1: timestamps de escritura frente a observación. D2: `Evidence.Dur` no producido (0/50). D3: watchdog pierde
  evidencia e intentos (4 `network_error` con intentos 0). D4: `run.json` sin entorno exigido. D5: `Detail` de
  `net.fail` descartado (5 eventos). D6: nivel numérico documental frente a nivel textual real y sin `dur_ms`.
- N-01…N-10: formulaciones en el registro maestro; N-04 pendiente de confirmación con `-race` en Linux.
- Datos cuantitativos: ver `MASTER_DEFECT_REGISTER.md` §0; describen la corrida observada, no todas las corridas.
- Correspondencias tentativas con auditoría A–G: pendientes en `MASTER_DEFECT_REGISTER.md` §5.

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
