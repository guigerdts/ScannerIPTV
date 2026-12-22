# Análisis de causas raíz — ScannerIPTV v0.3.0

Documento de planificación. Se apoya en la auditoría v0.3.0 (informe complementario A–G), el registro maestro
y la inspección del código. Separa **causas demostradas** de **hipótesis pendientes**. No afirma implementada
una solución propuesta. Las tareas citadas (`T*`) existen en `IMPLEMENTATION_PLAN.md`.

## 0. Evidencia observada y estatus de las hipótesis

### 0.1 Cifras de la corrida observada

Los siguientes valores provienen de los artefactos de la corrida auditada (checkout de evidencia
`/data/data/com.termux/files/home/ScannerIPTV`, `discovery-runs/cb92079184dbe1e13caa55247f42f354/` y
`runs/run-20261219T123914Z-04a8b7/`). **Describen esa corrida observada; no se generalizan a todas las
corridas.** El baseline `/root/ScannerIPTV` no contiene `runs/`, `catalog/` ni `discovery-runs/`.

| Hecho observado | Valor en la corrida | Fuente |
|---|---|---|
| Canales extraídos / entregados | 7.226 extraídos; 50 entregados | `report.json` |
| Documentos con canales adicionales no emitidos | 49 documentos con 7.152 canales | `report.json` |
| Documentos procesados / candidatos / rechazos | 250 / 785 / 5.130 | `report.json` |
| Proveedores / consultas | 2 (`github`, `gitlab`) / 24 | `report.json` |
| Frontier | 20.546 eventos, 9.170 `enqueue`, 8.153 `budget_exhausted` invisibles en reporte | `frontier.jsonl` |
| Procedencia | 6.167 registros, todos `parent_id: null`, 0 aristas | `provenance.jsonl` |
| Journal de validación | 50 eventos; 0/50 con `dur_ms`; 4 `network_error` con `attempts=0` y evidencia nula; 5 `net.fail`; todos los `ts`=`2026-12-19T12:40:24Z`; 49 secuencias únicas (seq 1 duplicado, rango 1–49) | `events.jsonl` |
| Artefactos de corrida | `run.json` sin `environment`, `finished` ni `duration_ms`; `summary.json` con `started`/`finished` | `run.json`, `summary.json` |
| Exportación desde catálogo | copia aislada con 50 canales, 49/50 URLs redactadas, 1 URL completa, 0 nombres; `export --from-catalog` falla con `no exportable channels` | copia aislada `copy.db` + auditoría A–G |
| Concurrencia | `concurrency: 8` reportada; `drain` secuencial en `run.go` | `report.json`/`run.json` + código |

Las propiedades generales del código (por ejemplo `MaxPages: 1`, `drain` secuencial, `evidenceLine` sin
`Detail`, `ExportCandidates` sin `DISTINCT`) se citan por ubicación de código y no dependen de esta corrida.
Las correspondencias tentativas con la auditoría A–G y sus discrepancias (por ejemplo DEF-13 histórico frente
a N-02/`allowed_content_types`; DEF-18 abierto frente a “conforme” en cuotas) están pendientes en
`MASTER_DEFECT_REGISTER.md` §5 y no se usan como equivalencias definitivas.

### 0.2 Causas demostradas frente a hipótesis

| Clase | Afirmaciones |
|---|---|
| **Demostrado por inspección o artefactos** | Proveedores limitados a `github`/`gitlab` sin búsqueda web general (DEF-07); `MaxPages: 1` y `Page{}` con `ResultPage.Next` descartado (paginación ignorada); contadores y motivos repartidos entre capas (DEF-11/12/27); `MaxChannels=50` aplicado a la entrega sin objeto por canal (DEF-25); 6.167 nodos de procedencia sin aristas y `AddEdge` solo en pruebas (DEF-26/N-08); journal escrito al persistir, sin `dur_ms`, sin eventos de descubrimiento y con secuencia duplicada (DEF-19…22/D1…D6); `allowed_content_types` validado pero ignorado (N-02); User-Agent duplicado (N-03); `catalog project` con `context.Background()` (N-09); `ExportCandidates` sin filtro/DISTINCT y `LIMIT` sobre filas (N-06); exportación que falla por endpoints/metadatos y redacción (DEF-23); CLI/ayudas/docs divergentes (DEF-08/09/10/N-07/N-10); bucle secuencial pese a concurrencia configurada (N-01); código/ramas muertas (N-08). |
| **Hipótesis pendiente de verificación** | N-04: posible carrera de watchdog; no reproducida localmente por la limitación de `-race` en android/arm64; requiere `go test -race` en Linux (T7.2). DEF-18: el hecho demostrado es que no existe métrica de precisión; que un ranking concreto de relevancia mejore la precisión es una hipótesis a medir con corpus en T2.3. DEF-07: que los tokens `Next` reales de GitHub/GitLab se pierdan hoy requiere corrida instrumentada (T2.2). |
| **No es defecto** | N-11: controles de seguridad y redacción conformes; no registrarlo como defecto (regresión en T8.3). DEF-14 y DEF-24: `RETRACTED`; no reactivar. |

## 1. Descubrimiento limitado y sin búsqueda web amplia (DEF-07)

Observado: `internal/discovery` registra proveedores `github` y `gitlab`; no existe proveedor de búsqueda web
general. La corrida observada confirma 2 proveedores y 24 consultas. Causa: el contrato de proveedor y el bucle
de `run.go` están acoplados a repositorios. Consecuencias: cobertura limitada, candidatos irrelevantes (DEF-18)
y presupuesto no representativo (DEF-27). Depende de: contrato de proveedor extensible (T2.1) y de la búsqueda
web/precisión (T2.2, T2.3).

## 2. Contrato de proveedores insuficiente y paginación incompleta (DEF-07, DEF-18)

Observado: `MaxPages: 1` y `Page{}` fijo; `ResultPage.Next` se descarta. Causa: `ResultPage` no modela
`next_token`, `exhausted`, `used_budget` y `source_evidence` como primera clase. La pérdida de tokens reales es
una hipótesis a instrumentar en corrida autorizada. Depende de T2.1 antes de T2.2/T2.3.

## 3. Falta de modelo unificado de resultados (DEF-11, DEF-13, DEF-25, DEF-26)

Observado: `RunReport` contiene agregados y `Candidates`, pero no un objeto individual por canal extraído,
validado, limitado, descartado o exportado. Causa: cada fase construye su propia proyección. Consecuencias:
no se puede cuadrar proveedores/candidatos (DEF-11), falta resumen de validación (DEF-13), se pierde cobertura de
7.226 canales (DEF-25) y la procedencia no enlaza identidades (DEF-26). Depende de T1.1.

## 4. Contadores y motivos distribuidos entre capas (DEF-12, DEF-16, DEF-27)

Observado: `Rejected`, `BudgetExhausted`, `Truncated`, `ChannelsExtracted` y `Channels` viven en puntos
distintos; el límite de 500 referencias no aparece en el resumen operativo; 8.153 eventos `budget_exhausted`
quedan invisibles en el reporte. Causa: no existe un presupuesto único con fases y razones tipadas. Depende de
T1.2 y T4.3.

## 5. Candidatos irrelevantes sin evaluación de precisión (DEF-18)

Observado: no hay métrica de precisión ni evidencia de relevancia por candidato; en la corrida observada hay
785 candidatos y 5.130 rechazos. Causa demostrada: las consultas se generan desde semillas sin señal de ranking
medible. Hipótesis pendiente: un ranking simple de proximidad a M3U y dominio mejoraría la precisión; debe
medirse con corpus etiquetado. Depende de T2.3.

## 6. Extracción que pierde trazabilidad entre documentos y canales (DEF-15, DEF-17)

Observado: estados `ExtractEmpty`/`ExtractUnsupportedFormat` no conservan “documento con referencias pero sin
canales”; los errores de parsing carecen de fase/posición/muestra redactada consistente. En la corrida observada
hay 9 `parse_error`, 7 `not_a_list`, 4 `size_exceeded` y 2 XMLTV inválido. Causa: la extracción devuelve
resultados agregados y errores tipados sin contexto de observación. Depende de T4.1 y T4.2.

## 7. Pérdida de cobertura por límite de 50 canales (DEF-25)

Observado en la corrida real: 7.226 canales extraídos; solo 50 emitidos; 49 documentos restantes con 7.152
canales no llegaron a validarse ni emitirse. Causa: `MaxChannels=50` se aplica a la entrega sin generar un
registro por canal limitado. No es un problema de falta de límites, sino de ausencia de representación y motivo.
Depende de T5.1 (y T1.1).

## 8. Referencias limitadas sin visibilidad (DEF-16)

Observado: `DefaultMaxReferences=500` y truncamiento registrado en artefacto, pero no se refleja como motivo en
CLI/reporte. Causa: el límite se implementó en el extractor, no en el presupuesto observable. Depende de T1.2 y
T4.3.

## 9. Diagnósticos de parsing incompletos (DEF-17)

Observado: `catalog.parse_error`, `xml.invalid` y códigos similares existen, pero no incluyen ubicación uniforme
ni muestra redactada. Causa: cada adaptador construye su error; tampoco hay detección uniforme por contenido,
estructura y headers. Depende de T4.2.

## 10. Concurrencia configurada pero no ejecutada (N-01, N-04)

Observado: la configuración expone workers, `per_host` y `media_procs` (`concurrency: 8` en la corrida), pero el
bucle de descubrimiento procesa tareas secuencialmente. Causa demostrada: los semáforos no envuelven el
productor/consumidor real de tareas. Consecuencias: rendimiento y presupuesto irreales. Depende de T7.2.
N-04 (posible carrera de watchdog) permanece **hipótesis** hasta `-race` en Linux; no se afirma reproducida.

## 11. Procedencia sin relaciones completas (DEF-26, N-08)

Observado: 6.167 registros de procedencia, todos con `parent_id: null`, cero aristas; proveedor/consulta/
documento no propagados suficientemente. Causa: se persisten nodos aislados; `AddEdge` solo se usa en pruebas
(N-08). No es una relación opcional del catálogo: es una ruptura del grafo. Depende de T5.2 (y T1.1).

## 12. Frontier y resume inconsistentes (DEF-28, N-08)

Causas concretas de la orden de corrección:

- Contadores y estructuras en memoria se reinician al reanudar.
- Pueden producirse colisiones de identificadores por tareas hijas.
- Tareas hijas de documentos completados no se reencolan correctamente.
- Reportes anteriores pueden sobrescribirse.
- Estados y contadores quedan inconsistentes entre frontier y reporte.
- Proveedores pueden volverse a consultar.
- Ramas de reintento aparentemente inalcanzables (`CrawlRetryWait`).
- No hay continuidad garantizada entre frontier, procedencia, journal y resultados.

En la corrida observada, la reanudación reinicia estado, secuencias, IDs y reportes; `run_started`/
`run_finished` están ausentes. Causa raíz: la persistencia es parcial y no hay transacción/identidad que
atraviese los cuatro subsistemas. No se reduce a “falta prueba integral”: la prueba debe verificar las ocho
causas. Depende de T7.1 (y T6.2).

## 13. Journal sin tiempos, duración, detalle y evidencia correctos (DEF-19…DEF-22, D1…D6)

Causas demostradas por auditoría e inspección:

| ID | Causa |
|---|---|
| DEF-19 | Journal no enlaza ejecución real con resultados completos |
| DEF-20 | Journal se escribe desde validación, sin eventos de descubrimiento |
| DEF-21 | Secuencia de eventos no derivada de clave única (observado: seq 1 duplicado) |
| DEF-22 | Duración calculada en CLI y artefactos en puntos distintos |
| D1 | Timestamp se asigna al escribir, no al observar (todos los `ts` iguales en la corrida) |
| D2 | `Evidence.Dur` se lee pero nunca se produce (0/50) |
| D3 | Watchdog sustituye veredicto parcial por `ClassTimeout` y pierde intentos/evidencia (4 casos) |
| D4 | Entorno no propagado a `run.json` |
| D5 | `Detail` de `net.fail` descartado al proyectar (5 eventos genéricos) |
| D6 | Nivel numérico documental frente a nivel textual real y ausencia de `dur_ms` |

Causa común: el journal es un registro de validación, no un registro de ejecución. Depende de T6.1, T6.2 y T1.3.

## 14. Catálogo que pierde información necesaria (DEF-23, N-05, N-06)

Observado: `catalog import` desde JSONL redactado no produce endpoints completos; `catalog project` funciona
solo sobre fuente viva; `ExportCandidates` no filtra por estado, JOIN duplica canales y el límite cuenta filas.
En la copia aislada: 50 canales, 49/50 URLs redactadas (`***`), 1 URL completa, 0 nombres; `export --from-catalog`
falla con `no exportable channels`. Causa: la proyección del journal y la proyección en vivo son caminos
distintos sin contrato común. Depende de T8.1 (y T5.2/T6.2).

## 15. Exportación con selección incorrecta o endpoints incompletos (DEF-23, DEF-25, N-05, N-06)

Observado: manifest ordering, permisos del directorio padre y errores posteriores al rename producen estados y
códigos inconsistentes; `export --from-catalog` con fallo posterior al rename sale 0. Causa: commit point y
manifiesto no están cohesionados; la selección no opera sobre entidades únicas con veredicto. Depende de T8.2
(y T8.1/T8.3). D5 se conserva; no se responsabiliza a la política.

## 16. Configuración validada pero ignorada y proyección sin presupuesto (N-02, N-03, N-09)

Observado: `allowed_content_types` se valida pero el crawler usa mapa fijo; crawler y proveedores usan
User-Agent distintos (`iptvscan/0.2 (autonomous local scanner)` frente a `iptvscan/0.3.0`); `catalog project`
usa `context.Background()` sin timeout/cancelación y valida secuencialmente. Causa: la validación de
configuración no garantiza su consumo efectivo. Depende de T3.1 (y T2.1).

## 17. CLI y documentación divergentes (DEF-05, DEF-06, DEF-08, DEF-09, DEF-10, N-07, N-10)

Observado: ayuda duplicada (`usage()`/`catalogUsage()` repiten `catalog project`/`prune`), rutas distintas del
binario (`bin/iptvscan` frente a `./iptvscan`), `--help` inconsistente, `dry-run` y `resume` documentados
distinto al comportamiento, y códigos de salida dispares. Causa: cada subcomando y cada documento mantienen su
propia copia de la interfaz. Depende de T9.1 y T9.2.

## 18. Código y contratos muertos o desconectados (N-08)

Observado: `Compact` sin llamador productivo, `CrawlRetryWait` inalcanzable, rearmado sin ejecución,
`run_started`/`run_finished` ausentes, `SearchAll` sin uso, consulta duplicada, `AddEdge` solo en pruebas.
Causa: implementación incompleta de transiciones y eventos. Depende de T5.2, T6.2 y T7.1.

## 19. Controles conformes (N-11)

Observado por auditoría A–G: redacción, permisos y SSRF conformes. No es un defecto; se protege con regresión en
T8.3. D1–D6 y amortiguadores de seguridad no se debilitan en ninguna corrección.

## 20. Mapa causal global

```text
Proveedor estrecho (DEF-07) y página única
 → candidatos irrelevantes (DEF-18)
 → presupuesto opaco (DEF-27)
 → contadores inconsistentes (DEF-11/12/13)
 → canal sin objeto (DEF-25)
 → procedencia rota (DEF-26)
 → exportación no explicable (DEF-23/N-06)
 → salida y códigos inconsistentes (N-05/N-10)

Journal como registro de validación (DEF-19…22/D1…D6)
 → tiempo y evidencia no reconstruibles
 → reanudación no continua (DEF-28)
 → catálogo incompleto (DEF-23)

Configuración validada pero no consumida (N-02/N-03/N-09)
 → comportamiento no observable desde config
 → coexistencia con concurrencia secuencial (N-01)
```

La corrección debe atacar los nodos raíz: modelo de resultado, presupuesto unificado, procedencia con aristas,
journal de ejecución, frontier transaccional, configuración efectiva y CLI con una sola fuente de verdad.
Las conclusiones basadas en la corrida observada no se generalizan; las hipótesis (N-04, ranking de DEF-18)
requieren verificación posterior.

## Apéndice — convención canónica de IDs

- DEF-14 y DEF-24: `RETRACTED`; no reactivar ni reasignar.
- N-11: `CONFORMING`; no registrarlo como defecto.
- DEF-23: `PARTIAL`; el cierre exige flujo integral descubrimiento real → journal → catálogo → exportación, no
  solo `catalog project`.
- D1: timestamps de escritura frente a observación. D2: `Evidence.Dur` no producido (0/50). D3: watchdog pierde
  evidencia e intentos (4 `network_error` con intentos 0). D4: `run.json` sin entorno exigido. D5: `Detail` de
  `net.fail` descartado (5 eventos). D6: nivel numérico documental frente a nivel textual real y sin `dur_ms`.
- N-01…N-10: formulaciones en el registro maestro; N-04 pendiente de confirmación con `-race` en Linux.
- Correspondencias tentativas con la auditoría A–G pendientes en `MASTER_DEFECT_REGISTER.md` §5.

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
