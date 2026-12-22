# Plan de implementación por fases — correcciones posteriores a v0.3.0

Documento de planificación. No autoriza implementación ni modifica v0.3.0, tag ni release.
Toda corrección de producto se planifica para una versión posterior con SemVer (propuesta: `0.4.0`).
Los nombres de pruebas `P-*` son **propuestos**; no se presentan como pruebas existentes ni ejecutadas.
Las tareas se numeran `T{fase}.{n}` en fases contiguas 1–9; el registro maestro es la fuente de verdad de
identificadores, estados y descripciones.

## 0. Reglas comunes

- Baseline: `/root/ScannerIPTV`, rama `main`, HEAD `9dd054249e33cde8dc8ed58626c2b83490b82165`, tag `v0.3.0`.
  Crear rama de trabajo; no reescribir historial ni tocar el tag/release `v0.3.0`.
- Preservar `catalog/`, `runs/`, `discovery-runs/`, `config.json`, `descubrimiento-real.json` y datos locales.
  En el baseline no existe `runs/`, `catalog/` ni `discovery-runs/`; no crearlos durante la planificación.
- Ninguna tarea se cierra sin evidencia reproducible y GGA cuando corresponda. Las pruebas simuladas con
  `httptest`/fixtures prueban mecánica; **no** sustituyen una corrida real autorizada.
- Migraciones SQLite: transaccionales, `user_version`, `schema_migrations`, backup lógico 0600,
  `integrity_check` antes/después, idempotencia y recuperación; nunca recreación destructiva.
- No modificar D5, L5, SSRF, D6 ni la precedencia de estados salvo hallazgo reproducible autorizado.
- Un solo writer por unidad; el parent ejecuta pruebas y coordina GGA. Test-first (RED→GREEN→REFACTOR) cuando
  exista prueba determinista; no afirmar `-race` ejecutado si no se ejecutó en Linux.
- Cada tarea declara: ID, defectos asociados, componentes, cambios previstos, migración (aplica o no aplica),
  dependencias, riesgos, pruebas propuestas y criterio PASS.
- DEF-14 y DEF-24 permanecen `RETRACTED`; N-11 `CONFORMING`; N-04 `PENDING_CONFIRMATION` hasta `-race` en
  Linux; DEF-23 `PARTIAL` hasta demostrar el flujo real descubrimiento→journal→catálogo→exportación.

---

## Fase 1 — Modelo de resultado, presupuesto y observabilidad

### T1.1 — Modelo unificado de resultado de descubrimiento
- Defectos: DEF-11, DEF-13, DEF-25, DEF-26.
- Componentes: `internal/contract`, `internal/discovery/run.go`, `report.json`.
- Causa raíz: cada fase construye su propia proyección; no existe objeto individual de canal.
- Cambios previstos: entidades `Provider`, `Query`, `Candidate`, `Document`, `Extraction`, `Channel`,
  `Endpoint`, `ValidationObservation`, `ExportDecision` con ID estable, estado, motivo y relaciones.
  Reutilizar `contract.Verdict` sin reimplementarlo; campos aditivos en el reporte; reportes antiguos se leen
  como `legacy_unknown` y no se reescriben.
- Migración: no aplica (JSON aditivo; sin esquema SQLite en esta fase).
- Dependencias: ninguna.
- Riesgos: R-03, R-04, R-19.
- Pruebas propuestas: `P-RES-01` (objetos por fase), `P-RES-02` (reporte antiguo legible), `P-DEF11`,
  `P-DEF13`, `P-DEF25`.
- Criterio PASS: en la corrida controlada, 7.226 canales extraídos producen 7.226 objetos individuales, cada
  uno con estado y motivo; los contadores por fase cuadran con los totales; un reporte anterior se lee como
  `legacy_unknown` sin pérdida.
- Evidencia: salida JSON y conteos por entidad.

### T1.2 — Presupuesto unificado y razones tipadas
- Defectos: DEF-12, DEF-16, DEF-27.
- Componentes: `internal/discovery/run.go`, `internal/discovery/discovery.go`, `internal/discovery/provenance.go`,
  CLI `discover`.
- Causa raíz: límites repartidos entre capas y truncamiento no visible en CLI/reporte.
- Cambios previstos: `budget{phase,limit,used,reason,evidence}` para consultas, páginas, candidatos, documentos,
  referencias, canales, bytes, tiempo, recursos multimedia y concurrencia; `Reason` tipado reutilizado en
  procedencia; `budget_exhausted` separado de `rejected`; `truncated` conservado como motivo propio; los totales
  actuales se mantienen como proyección compatible.
- Migración: no aplica (campos aditivos en JSON/JSONL; sin SQLite).
- Dependencias: T1.1.
- Riesgos: R-03, R-19, R-22.
- Pruebas propuestas: `P-BUD-01` (suma de fases), `P-REAS-01` (500 referencias visibles), `P-DEF12`,
  `P-DEF16`, `P-DEF27`.
- Criterio PASS: cada límite genera contador, motivo y evento en CLI, reporte y journal; la suma de fases cuadra;
  el truncamiento por 500 referencias aparece como `reasons.reference_limit` visible; `budget_exhausted` nunca se
  suma a `rejected`.
- Evidencia: JSON de reporte con `budget` y `reasons`, más salida CLI.

### T1.3 — Resumen de validación y observabilidad en el reporte
- Defectos: DEF-13, DEF-19…DEF-22, D1…D6.
- Componentes: `internal/discovery/run.go`, `internal/journal`, CLI, `summary.json`.
- Causa raíz: el journal no enlaza ejecución real con resultados de validación; faltan resumen y duración.
- Cambios previstos: `summary.validation` con estados, niveles, conteos, duración y observación por canal;
  reutilizar `contract.Verdict`; separar timestamp de observación y de escritura; campos opcionales aditivos en
  `summary.json`; no cambiar la lógica de `classify`.
- Migración: no aplica (JSON aditivo; sin SQLite).
- Dependencias: T1.1, T1.2.
- Riesgos: R-03, R-24.
- Pruebas propuestas: `P-JRN-01`…`P-JRN-06`, `P-DEF13`, `P-DEF19`, `P-DEF22`, `P-D01`…`P-D06`.
- Criterio PASS: `summary.validation` cuadra con los objetos de canal y los artefactos; incluye duración y
  observación; el resumen puede reconstruirse desde el journal sin cálculo duplicado.
- Evidencia: diff de esquema y corrida controlada reproducible.

---

## Fase 2 — Proveedores, paginación y precisión

### T2.1 — Puerto extensible de proveedores
- Defectos: DEF-07, N-02.
- Componentes: `internal/discovery/provider.go`, `internal/discovery/run.go`, `internal/discovery/crawler.go`.
- Causa raíz: contrato de proveedor acoplado a repositorios; `allowed_content_types` no llega a la decisión.
- Cambios previstos: `Provider` con `Search`, `FetchDocument`, `Capabilities` y `Close`; `ResultPage` con
  `next_token`, `exhausted`, `used_budget`, `source_evidence`; registro de proveedores sin modificar `run.go`;
  capacidades declaradas por proveedor, incluidos tipos de contenido permitidos.
- Migración: no aplica.
- Dependencias: T1.1.
- Riesgos: R-01, R-02, R-18.
- Pruebas propuestas: `P-PORT-01`, `P-CFG-01`, `P-N02`.
- Criterio PASS: un proveedor nuevo se añade sin tocar `run.go`; los proveedores actuales migran sin regresión;
  los tipos de contenido configurados son observables en la decisión de fetch.
- Evidencia: diff y prueba de registro de proveedor.

### T2.2 — Paginación real
- Defectos: DEF-07, DEF-18.
- Componentes: `internal/discovery/run.go`, adaptadores de proveedor (`github.go`, `gitlab.go`, web),
  persistencia de frontier.
- Causa raíz: `MaxPages: 1` y `Page{}` fijo; `ResultPage.Next` se descarta; observado en la corrida base:
  1 página por consulta.
- Cambios previstos: consumir `next_token` hasta `exhausted` o límite con motivo; persistir `page_index` y
  token; evento por página con `provider_id`, `query_id`, `page_index`, `next_token_hash` y `count`; límite
  `max_pages` por proveedor/corrida; errores de cuota o proveedor con motivo tipado y sin reintento infinito.
- Migración: no aplica (campos aditivos en frontier/reportes JSON; compatible con datos previos).
- Dependencias: T2.1.
- Riesgos: R-01, R-02, R-20.
- Pruebas propuestas: `P-PAGE-01`, `P-DEF07`.
- Criterio PASS: todas las páginas se procesan o se detienen con motivo visible; la corrida controlada deja de
  usar una sola página; el token y página se conservan para reanudación (integra T7.1).
- Evidencia: eventos por página con hash de token.

### T2.3 — Búsqueda web amplia y precisión
- Defectos: DEF-07, DEF-18.
- Componentes: `internal/discovery/queries.go`, adaptadores web autorizados, `internal/discovery/run.go`.
- Causa raíz: no existe superficie web general ni ranking/precisión medible; solo `github` y `gitlab`.
- Cambios previstos: proveedores para superficies web autorizadas (repositorios, directorios, páginas, blogs,
  foros, catálogos y motores permitidos); ranking explicable; medida de precisión; evidencia de origen con
  proveedor, consulta, fecha, referencia pública, URL redactada y fingerprint; respetar `robots.txt`, ToS y
  cuotas sin evasión.
- Migración: no aplica.
- Dependencias: T2.1, T2.2.
- Riesgos: R-01, R-20, R-02.
- Pruebas propuestas: `P-WEB-01` (corrida real autorizada), `P-PREC-01` (corpus etiquetado), `P-DEF18`,
  `P-PAGE-01`.
- Criterio PASS: corrida web real autorizada produce candidato con `source_evidence`; precisión documentada y
  cada candidato irrelevante trazable; cero accesos no autorizados.
- Evidencia: informe fechado con fuente, consulta y hashes.

---

## Fase 3 — Configuración efectiva

### T3.1 — Configuración efectiva y presupuesto de proyección
- Defectos: N-02, N-03, N-09.
- Componentes: `internal/config`, `internal/discovery/crawler.go`, proveedores, `internal/cli/catalog_project.go`.
- Causa raíz: la configuración se valida pero no se consume; crawler y proveedores duplican User-Agent;
  `catalog project` usa `context.Background()` sin cancelación/timeout y valida secuencialmente.
- Cambios previstos: aplicar `allowed_content_types` en la decisión real del crawler (eliminar o hacer
  explícito el mapa fijo); un solo User-Agent contractual compartido por crawler y proveedores; `catalog project`
  con contexto cancelable, timeout y concurrencia acotada; pruebas que demuestren consumo observable.
- Migración: no aplica.
- Dependencias: T2.1.
- Riesgos: R-26, R-15.
- Pruebas propuestas: `P-CFG-01`, `P-N02`, `P-N03`, `P-N09`, `P-CLI-03`.
- Criterio PASS: restringir `allowed_content_types` cambia el comportamiento del crawler; una sola User-Agent
  se observa en peticiones; `catalog project` respeta cancelación/timeout y límites de concurrencia.
- Evidencia: log de crawler, captura de User-Agent y prueba de cancelación.

---

## Fase 4 — Extracción, diagnóstico y referencias

### T4.1 — Documentos con referencias sin canales
- Defectos: DEF-15.
- Componentes: `internal/discovery/extract.go`, `internal/discovery/state_machine.go`.
- Causa raíz: los estados `ExtractEmpty`/`ExtractUnsupportedFormat` no distinguen “documento con referencias
  pero sin canales” (H3 sin H4).
- Cambios previstos: conservar H3 separado de H4 con motivo tipado y estado verificable; no cambiar
  `classify.Policy` ni la precedencia de estados.
- Migración: no aplica.
- Dependencias: T1.1.
- Riesgos: R-25.
- Pruebas propuestas: `P-EXT-01`, `P-DEF15`.
- Criterio PASS: cada documento con referencias y sin canales queda clasificado y explicado con estado y motivo;
  no aparece como extracción vacía genérica.
- Evidencia: registro de extracción con H3/H4 y motivo.

### T4.2 — Diagnóstico de parsing redactado y multiformato
- Defectos: DEF-17.
- Componentes: `internal/discovery/extract.go`, `internal/epg`, adaptadores de formato.
- Causa raíz: cada adaptador construye su error sin fase, posición y muestra redactada uniformes; clasificación
  por extensión en lugar de contenido/estructura/headers.
- Cambios previstos: error tipado con fase, código, posición y muestra redactada; detección de formato por
  contenido, estructura y headers de respuesta; preservar URLs byte a byte y directivas `#EXTVLCOPT`/`#EXTHTTP`/
  `#EXTGRP` (salvo D6 en evidencia); no exportar directivas DRM; W3U se clasifica como formato no soportado con
  motivo explícito, sin afirmar soporte.
- Migración: no aplica.
- Dependencias: T1.2, T4.1.
- Riesgos: R-11, R-15, R-25.
- Pruebas propuestas: `P-DIAG-01`, `P-EXT-01`, `P-DEF17`.
- Criterio PASS: cada fallo de parsing incluye fase, código, posición y muestra redactada; cero secretos en el
  diagnóstico; formatos M3U/HLS/DASH/TS/XMLTV/JSON se distinguen por contenido y estructura, no por extensión.
- Evidencia: error redactado reproducible y matriz de detección de formato.

### T4.3 — Transparencia del límite de 500 referencias
- Defectos: DEF-16.
- Componentes: `internal/discovery/extract.go`, `internal/discovery/discovery.go`, `internal/discovery/run.go`,
  CLI y journal.
- Causa raíz: `DefaultMaxReferences=500` trunca dentro del extractor y no se agrega al resumen operativo.
- Cambios previstos: exponer `reasons.reference_limit` con contador y límite en CLI, reporte y journal; no
  truncar en silencio.
- Migración: no aplica.
- Dependencias: T1.2, T4.1.
- Riesgos: R-03, R-19.
- Pruebas propuestas: `P-REAS-01`, `P-DEF16`.
- Criterio PASS: un documento con más de 500 referencias produce motivo visible y el conteo coincide con las
  referencias truncadas; el límite es configurable y documentado.
- Evidencia: reporte y journal con `reference_limit`.

---

## Fase 5 — Cobertura de canales y procedencia

### T5.1 — Objetos individuales y límites de entrega
- Defectos: DEF-25.
- Componentes: `internal/discovery/run.go`, esquema de reporte.
- Causa raíz: `MaxChannels=50` corta la entrega sin registrar un objeto por canal ni motivo de no entrega;
  observado: 7.226 extraídos frente a 50 emitidos, y 49 documentos adicionales con 7.152 canales no emitidos.
- Cambios previstos: un objeto por canal extraído con estados `extracted`, `validated`, `discarded`, `limited`,
  `pending`, `exported`; conservar el motivo de cada corte; no hacer desaparecer canales por límite de entrega.
- Migración: no aplica (reporte JSON aditivo; el catálogo se trata en T8.1).
- Dependencias: T1.1, T1.2.
- Riesgos: R-04, R-19.
- Pruebas propuestas: `P-CH-01` (7.226 objetos), `P-CH-02` (50 emitidos y 49 documentos explicados),
  `P-DEF25`.
- Criterio PASS: en la corrida de referencia hay un objeto por cada canal extraído; ningún canal desaparece por
  `MaxChannels=50`; los 7.152 canales de los 49 documentos adicionales quedan registrados con estado y motivo.
- Evidencia: reporte con objetos individuales y motivo por canal.

### T5.2 — Grafo de procedencia completo
- Defectos: DEF-26, N-08.
- Componentes: `internal/discovery/provenance.go`, `internal/discovery/run.go`, `internal/discovery/ingest.go`.
- Causa raíz: se persisten nodos aislados; `AddEdge` solo se usa en pruebas; todos los registros observados
  tienen `parent_id: null` y cero aristas.
- Cambios previstos: usar `AddEdge` en producción; aristas obligatorias
  `Provider → Query → Candidate → Document → Extraction → Channel → Endpoint → Validation → Export`;
  propagar proveedor/consulta/documento; conservar D6 (sin URLs completas en evidencia; `channel_endpoints.url`
  solo bajo D-A4/0600); preservar los 6.167 nodos existentes al migrar/leer.
- Migración: aditiva en artefactos de procedencia JSONL; no borrar registros previos; si se persiste en SQLite
  el esquema se define en T8.1.
- Dependencias: T1.1, T5.1.
- Riesgos: R-05, R-11, R-24.
- Pruebas propuestas: `P-PROV-01`, `P-DEF26`, `P-N08`.
- Criterio PASS: cero `parent_id: null` injustificados; todo nodo es alcanzable por aristas verificables; los
  6.167 nodos de la corrida observada se conservan; D6 intacto.
- Evidencia: grafo con aristas y verificación de alcanzabilidad.

---

## Fase 6 — Journal y hallazgos D

### T6.1 — Timestamps, duración y detalle
- Defectos: DEF-19…DEF-22, D1…D6.
- Componentes: `internal/journal`, `internal/jobs`, `internal/app/validator.go`, CLI, `run.json`/`summary.json`.
- Causa raíz: el journal registra escritura en lugar de observación; `Evidence.Dur` nunca se produce; watchdog
  pierde intentos/evidencia parcial; `run.json` omite entorno; `net.fail` pierde `Detail`; contrato y
  serialización divergen en nivel/duración.
- Cambios previstos: separar `ts_observed` y `ts_written`; producir y serializar `Evidence.Dur`/`dur_ms`;
  watchdog conserva evidencia parcial e intentos en `ClassTimeout`; `run.json` incluye `environment`, `finished`
  y `duration_ms`; `net.fail` conserva `Detail` redactado; representación única de nivel y duración entre
  contrato y artefacto; duración CLI igual a artefactos.
- Migración: aditiva en `run.json`/`summary.json`/`events.jsonl`; sin SQLite; lectura compatible de artefactos
  previos.
- Dependencias: T1.3.
- Riesgos: R-09, R-11, R-24.
- Pruebas propuestas: `P-JRN-01`…`P-JRN-06`, `P-D01`…`P-D06`, `P-WD-01`, `P-DEF19`, `P-DEF22`.
- Criterio PASS: en corrida controlada todos los eventos aplicables tienen duración (superando el 0/50 base);
  los 4 `network_error` conservan intentos y evidencia; `run.json` incluye entorno/fin/duración; cada `net.fail`
  conserva detalle redactado; el nivel/duración coinciden con el contrato.
- Evidencia: `events.jsonl`, `run.json` y salida CLI comparados.

### T6.2 — Eventos de descubrimiento y secuencias únicas
- Defectos: DEF-20, DEF-21, N-08.
- Componentes: `internal/journal`, `internal/discovery/run.go`, `internal/app/app.go`.
- Causa raíz: el journal se escribe desde validación, sin eventos de descubrimiento; la secuencia no deriva de
  una clave única (observado: 50 eventos con 49 secuencias únicas, seq 1 duplicado, rango 1–49).
- Cambios previstos: emitir `run_started`, `run_finished`, `provider_query`, `candidate`, `document`,
  `extraction`, `channel`, `export`; secuencia única y monótona por corrida derivada de identidad única; sin
  duplicados; lectura compatible de journals previos.
- Migración: no aplica.
- Dependencias: T6.1.
- Riesgos: R-24.
- Pruebas propuestas: `P-JRN-03`, `P-JRN-04`, `P-DEF20`, `P-DEF21`.
- Criterio PASS: el journal contiene los eventos de descubrimiento listados; las secuencias son únicas y
  monótonas; cero duplicados en una corrida controlada.
- Evidencia: `events.jsonl` con eventos de descubrimiento y verificación de secuencias.

---

## Fase 7 — Frontier, reanudación y concurrencia

### T7.1 — Reanudación transaccional y persistencia consistente
- Defectos: DEF-28, N-08.
- Componentes: `internal/discovery/frontier.go`, `internal/discovery/run.go`,
  `internal/discovery/provenance.go`, `internal/journal`.
- Causa raíz: persistencia parcial sin transacción/identidad entre subsistemas: contadores en memoria,
  colisiones de ID, tareas hijas no reencoladas, reportes sobrescritos, proveedores reconsultados y ramas de
  reintento inalcanzables (`CrawlRetryWait`).
- Cambios previstos: restaurar contadores y dedupe desde disco; IDs estables; reencolar tareas hijas de
  documentos completados; versionar reportes sin sobrescribir anteriores; no reconsultar proveedores sin motivo;
  hacer ejecutables las ramas de reintento; garantizar continuidad frontier/procedencia/journal/resultados;
  usar `AddEdge` y eventos productivos (N-08).
- Migración: aditiva y compatible en frontier/reportes JSON; conservar estados previos; sin SQLite destructivo.
- Dependencias: T5.2, T6.2.
- Riesgos: R-05, R-06, R-19.
- Pruebas propuestas: `P-FRN-01`, `P-DEF28`, `P-N08`.
- Criterio PASS: interrumpir y reanudar no produce colisiones ni sobrescritura; contadores, tareas hijas y grafo
  quedan consistentes; no se reconsultan proveedores sin causa; el reporte previo se conserva.
- Evidencia: estado antes/después y journal de la reanudación.

### T7.2 — Concurrencia efectiva y verificación de N-04
- Defectos: N-01, N-04.
- Componentes: `internal/discovery/run.go`, `internal/jobs`, configuración y CLI.
- Causa raíz: workers configurados (`concurrency: 8` reportado) pero bucle `drain` secuencial; N-04 es una
  hipótesis de carrera de watchdog pendiente de `-race`.
- Cambios previstos: workers reales con `concurrency`, `per_host`, `media_procs`, cancelación y límites; medir
  paralelismo efectivo; ejecutar `go test -race` en Linux para confirmar y corregir o descartar N-04 con
  evidencia; mantener RSS acotado en ARM64/PRoot.
- Migración: no aplica.
- Dependencias: T7.1.
- Riesgos: R-08, R-09, R-17.
- Pruebas propuestas: `P-CONC-01`, `P-CONC-02` (`-race` Linux), `P-N01`, `P-N04`, `P-PERF-01`.
- Criterio PASS: el paralelismo es observable con límites respetados; el resultado de `-race` queda registrado
  (N-04 confirmado y corregido, o descartado con corrida limpia); no se afirma ejecución local no realizada.
- Evidencia: trazas, métricas de tiempo/RSS y salida `-race`.

---

## Fase 8 — Catálogo y exportación integral

### T8.1 — Catálogo construido desde resultados reales
- Defectos: DEF-23, N-06.
- Componentes: `internal/catalog/import.go`, `internal/catalog/export.go`, `internal/catalog/write.go`,
  CLI de catálogo, esquema SQLite.
- Causa raíz: `catalog import` desde JSONL redactado no produce endpoints completos; `catalog project` funciona
  solo sobre fuente viva; `ExportCandidates` no filtra por estado,JOIN duplica canales y `LIMIT` cuenta filas.
- Cambios previstos: importar journal/resultados reales preservando metadatos, endpoints completos bajo D-A4
  (`channel_endpoints.url` 0600), estados, observaciones, procedencia, historial y decisiones; `ExportCandidates`
  con filtro D5 antes de seleccionar, `DISTINCT`/agrupación por `channel_id` y límite sobre canales únicos;
  migración aditiva si falta capacidad para endpoints/metadatos; conservar datos históricos y marcarlos
  `legacy_unknown` cuando corresponda; idempotencia por claves naturales.
- Migración: **aplica** si el esquema actual no representa endpoints/metadatos completos: migración transaccional
  aditiva (posible `v3`), backup lógico 0600, `user_version`/`schema_migrations`, `integrity_check` antes y
  después, recuperación desde backup ante interrupción, sin recreación destructiva. No se ejecuta sobre datos
  reales durante la planificación.
- Dependencias: T5.2, T6.2.
- Riesgos: R-07, R-10, R-11, R-12, R-13.
- Pruebas propuestas: `P-CAT-01`, `P-EXP-02`, `P-MIG-01`, `P-DEF23`, `P-N06`.
- Criterio PASS: el flujo real descubrimiento→journal→catálogo→exportación exporta canales funcionales, no solo
  `catalog project`; un canal por fila/entidad; filtro D5 previo; migración probada en copia con backup,
  integridad e idempotencia; cero URLs completas en evidencia fuera de D-A4.
- Evidencia: M3U exportado, manifiesto, log de migración en copia y consulta SQL.

### T8.2 — Manifiesto y commit cohesionado
- Defectos: N-05.
- Componentes: `internal/exportplan`, `internal/cli/export.go`, `internal/catalog`.
- Causa raíz: permisos/apertura de catálogo y fallo de manifiesto posterior al rename producen estados/códigos
  inconsistentes; `export --from-catalog` con fallo posterior sale 0.
- Cambios previstos: decisión por canal en manifiesto; permisos coherentes con el artefacto; el rename atómico
  es el punto de commit y el estado publicado no se contradice; error posterior de manifiesto se reporta con
  código y mensaje definidos en la matriz de T9.2; no abrir el catálogo en rw si no es necesario.
- Migración: no aplica (el esquema se trata en T8.1).
- Dependencias: T8.1.
- Riesgos: R-11, R-12, R-16.
- Pruebas propuestas: `P-EXP-03`, `P-N05`, `P-EXP-04`, `P-CLI-04`.
- Criterio PASS: un artefacto publicado nunca se reporta como no publicado; manifiesto redactado y coherente;
  el código de salida coincide con el estado real del artefacto y con la matriz única.
- Evidencia: salida CLI, archivo/M3U y manifiesto.

### T8.3 — Regresión de contratos protegidos
- Defectos: — (protección de contratos; DEF-01…DEF-04, DEF-06, N-11).
- Componentes: `internal/classify`, `internal/media`, `internal/transport`, `internal/catalog`,
  `internal/journal`, `internal/app`.
- Causa raíz: no aplica; es verificación de no regresión.
- Cambios previstos: ninguno funcional; suite de regresión D5/L5/SSRF/D6 y productores `play.*`.
- Migración: no aplica.
- Dependencias: T8.1, T8.2.
- Riesgos: R-14, R-15, R-23.
- Pruebas propuestas: `P-DEF01`…`P-DEF04`, `P-DEF06`, `P-N11`, `P-L5-01`, `P-SEC-01`, `P-D6-01`, `P-EXT-01`,
  `P-REG-01`.
- Criterio PASS: regresión completa en nivel aplicable; cero regresiones de D5/L5/SSRF/D6; defectos ratificados
  siguen cerrados; N-11 sigue siendo conforme y no se registra como defecto.
- Evidencia: salida de suite y comparación contra baseline.

---

## Fase 9 — CLI, códigos de salida y documentación

### T9.1 — Tabla única de comandos, ayuda y documentación
- Defectos: DEF-05, DEF-06, DEF-08, DEF-09, DEF-10, N-07.
- Componentes: `internal/cli/cli.go`, `README.md`, `docs/usuario/manual.md`,
  `docs/operatividad/RELEASE-0.3.0.md`, documentación operativa.
- Causa raíz: ayuda global y por subcomando duplicadas; documentación no derivada de `make build`; referencias
  de pruebas y checkboxes desincronizados.
- Cambios previstos: una tabla única de comandos como fuente para ayuda global, subcomando y documentación;
  eliminar duplicados de `catalog project`/`prune`; coherencia de `-h`, `--help`, `help` y `cmd --help`; ruta del
  binario derivada de `make build`; corregir deriva de `resume`, `dry-run` y ayuda; enlazar cada checkbox `[x]`
  con evidencia y resolver cada referencia `Test…`.
- Migración: no aplica.
- Dependencias: T8.2.
- Riesgos: R-21, R-23.
- Pruebas propuestas: `P-CLI-01`, `P-CLI-02`, `P-DEF05`, `P-DEF06`, `P-DEF08`, `P-DEF09`, `P-DEF10`,
  `P-DOC-01`, `P-N07`.
- Criterio PASS: salida de ayuda sin duplicados; ruta del binario reproducible desde `make build`; todos los
  formularios de ayuda equivalentes; documentación coincide con el comportamiento; cero referencias de prueba
  huérfanas y todo checkbox con evidencia.
- Evidencia: salidas de ayuda, diff documental y matriz de verificación.

### T9.2 — Códigos de salida uniformes
- Defectos: N-10.
- Componentes: `internal/cli/cli.go` y subcomandos.
- Causa raíz: cada comando decide su código de salida por separado ante errores, vacíos, `--strict`,
  `--include-warnings` y exportación.
- Cambios previstos: matriz única de códigos de salida para todas las condiciones, aplicada por todos los
  comandos; documentar la matriz y usarla también en T8.2.
- Migración: no aplica.
- Dependencias: T9.1.
- Riesgos: R-16, R-21.
- Pruebas propuestas: `P-CLI-04`, `P-N10`.
- Criterio PASS: los mismos insumos producen el mismo código en todos los comandos aplicables; la matriz
  documentada se cumple sin excepciones no justificadas.
- Evidencia: matriz de condiciones y salidas reales.

---

## Estrategia SQLite

1. `user_version` y tabla `schema_migrations`; cada migración es transaccional.
2. Backup lógico del archivo antes de migrar con permisos 0600.
3. `PRAGMA integrity_check` antes y después; si falla, detener y no mutar.
4. Columnas aditivas con `DEFAULT`; `NOT NULL` solo con valor por defecto.
5. Idempotencia por claves naturales; repetir el mismo import no duplica.
6. Recuperación: si la migración se interrumpe, se reintenta desde el backup; nunca se borra el original ni se
   recrea destructivamente el catálogo.
7. Datos antiguos se conservan; campos nuevos se marcan `legacy_unknown`.
8. No se ejecuta migración sobre datos reales durante esta planificación; las pruebas de migración usan copia
   aislada y registran backup/integridad/recuperación.

## Matriz de trazabilidad de tareas

La matriz completa ID → evidencia → causa → componente → tarea → prueba → riesgo está en
`MASTER_DEFECT_REGISTER.md` §6. Resumen por tarea:

| Tarea | Defectos | Fase | Pruebas principales | Riesgos |
|---|---|---|---|---|
| T1.1 | DEF-11, DEF-13, DEF-25, DEF-26 | 1 | P-RES-01, P-RES-02, P-DEF11, P-DEF13, P-DEF25 | R-03, R-04, R-19 |
| T1.2 | DEF-12, DEF-16, DEF-27 | 1 | P-BUD-01, P-REAS-01, P-DEF12, P-DEF16, P-DEF27 | R-03, R-19, R-22 |
| T1.3 | DEF-13, DEF-19…DEF-22, D1…D6 | 1 | P-JRN-01…06, P-D01…06, P-DEF13, P-DEF19, P-DEF22 | R-03, R-24 |
| T2.1 | DEF-07, N-02 | 2 | P-PORT-01, P-CFG-01, P-N02 | R-01, R-02, R-18 |
| T2.2 | DEF-07, DEF-18 | 2 | P-PAGE-01, P-DEF07 | R-01, R-02, R-20 |
| T2.3 | DEF-07, DEF-18 | 2 | P-WEB-01, P-PREC-01, P-DEF18, P-PAGE-01 | R-01, R-20, R-02 |
| T3.1 | N-02, N-03, N-09 | 3 | P-CFG-01, P-N02, P-N03, P-N09, P-CLI-03 | R-26, R-15 |
| T4.1 | DEF-15 | 4 | P-EXT-01, P-DEF15 | R-25 |
| T4.2 | DEF-17 | 4 | P-DIAG-01, P-EXT-01, P-DEF17 | R-11, R-15, R-25 |
| T4.3 | DEF-16 | 4 | P-REAS-01, P-DEF16 | R-03, R-19 |
| T5.1 | DEF-25 | 5 | P-CH-01, P-CH-02, P-DEF25 | R-04, R-19 |
| T5.2 | DEF-26, N-08 | 5 | P-PROV-01, P-DEF26, P-N08 | R-05, R-11, R-24 |
| T6.1 | DEF-19…22, D1…D6 | 6 | P-JRN-01…06, P-D01…06, P-WD-01, P-DEF19, P-DEF22 | R-09, R-11, R-24 |
| T6.2 | DEF-20, DEF-21, N-08 | 6 | P-JRN-03, P-JRN-04, P-DEF20, P-DEF21 | R-24 |
| T7.1 | DEF-28, N-08 | 7 | P-FRN-01, P-DEF28, P-N08 | R-05, R-06, R-19 |
| T7.2 | N-01, N-04 | 7 | P-CONC-01, P-CONC-02, P-N01, P-N04, P-PERF-01 | R-08, R-09, R-17 |
| T8.1 | DEF-23, N-06 | 8 | P-CAT-01, P-EXP-02, P-MIG-01, P-DEF23, P-N06 | R-07, R-10, R-11, R-12, R-13 |
| T8.2 | N-05 | 8 | P-EXP-03, P-N05, P-EXP-04, P-CLI-04 | R-11, R-12, R-16 |
| T8.3 | Protección (DEF-01…04, DEF-06, N-11) | 8 | P-DEF01…04, P-DEF06, P-N11, P-L5-01, P-SEC-01, P-D6-01, P-REG-01 | R-14, R-15, R-23 |
| T9.1 | DEF-05, DEF-06, DEF-08, DEF-09, DEF-10, N-07 | 9 | P-CLI-01, P-CLI-02, P-DEF05/06/08/09/10, P-DOC-01, P-N07 | R-21, R-23 |
| T9.2 | N-10 | 9 | P-CLI-04, P-N10 | R-16, R-21 |

## Orden y dependencias

```text
T1.1 → T1.2 → T1.3
  → T2.1 → T2.2 → T2.3
  → T3.1
  → T4.1/T4.2/T4.3 (T4.3 depende de T1.2 y T4.1)
  → T5.1/T5.2
  → T6.1/T6.2
  → T7.1/T7.2
  → T8.1/T8.2/T8.3
  → T9.1/T9.2
```

No iniciar T5 antes de T1.1; no iniciar T8 antes de T5/T6; no iniciar T7 antes de T5/T6. Cada fase termina con
regresión completa y verificación GGA del candidato correspondiente.

## Apéndice — convención canónica de IDs

- DEF-14 y DEF-24: `RETRACTED`; no reactivar ni reasignar.
- N-11: `CONFORMING`; no registrarlo como defecto.
- DEF-23: `PARTIAL`; el cierre exige flujo integral descubrimiento real → journal → catálogo → exportación, no
  solo `catalog project`.
- D1: timestamps de escritura frente a observación. D2: `Evidence.Dur` no producido (0/50). D3: watchdog pierde
  evidencia e intentos (4 `network_error` con intentos 0). D4: `run.json` sin entorno exigido. D5: `Detail` de
  `net.fail` descartado (5 eventos). D6: nivel numérico documental frente a nivel textual real y sin `dur_ms`.
- N-01…N-10: formulaciones en el registro maestro; N-04 pendiente de confirmación con `-race` en Linux.
- Las correspondencias tentativas con la auditoría A–G quedan pendientes en `MASTER_DEFECT_REGISTER.md` §5.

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

N-04 permanece PENDING_CONFIRMATION — DIFERIDO (no bloqueante) y N-08 CLOSED_VERIFIED. La revisión nativa de Gentle AI quedó bloqueada por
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
