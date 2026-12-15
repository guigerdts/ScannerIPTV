# Fase 2 bis — Motor de descubrimiento IPTV

Objetivo: implementar los nueve tickets `F2B-00`…`F2B-08` de `docs/fase-1-bis/11-tickets.md` con ODD + TDD,
integrando el motor con el validador existente. Rama `main` (repo público `guigerdts/ScannerIPTV`). Estrategia
de entrega: `ask-on-risk`, con **sin commits ni push** mientras el propietario no los pida (orden maestra §9).
Runner: `CGO_ENABLED=0 go test ./...`.

## Specs

- **S1 — Ratificación documental.** Ratificar ADR-001, ADR-003, ADR-007 y ADR-008; ADR-002 queda «Aceptada
  técnicamente» y DEP-01/DEP-02 se tratan durante la implementación. Registrar «la fecha real de
  ratificación, la autoridad de aprobación y la trazabilidad correspondiente» y actualizar el cierre de Fase
  1 bis a **APROBADO POR EL PROPIETARIO**. «No inventar fechas ni evidencias.»
- **S2 — Inventario cerrado.** Implementar los nueve tickets `F2B-00`…`F2B-08` en el orden de dependencias de
  `11-tickets`. «No inventar F2B-09 ni F2B-10.»
- **S3 — Contratos congelados.** «`SPEC.md` es la especificación normativa. No modificarlo sin autorización
  específica.» «Mantener intacto el contrato congelado `contract.State`.» «No modificar el formato del journal
  D6.» «No cambiar el comportamiento de D5.»
- **S4 — B derivado.** «`SourceProcessingState` se deriva mediante `projectB(G,C,truncated)`; no persistirlo.»
  «G es el único estado operativo persistido para la tarea de crawl.»
- **S5 — Procedencia.** «Incorporar `SourceDiscovered` según ADR-007, sin agregar campos a `SourceID`.»
  «Mantener procedencia en su propio almacén.» «Aplicar el join de huellas según `Kind`, nunca asumir
  equivalencias universales.»
- **S6 — Seguridad de red.** «Respetar robots.txt de manera incondicional.» «Aplicar protección SSRF, pin-DNS
  efectivo y revalidación por salto.» «Respetar límites de red, contenido descomprimido y memoria del parser.»
- **S7 — Persistencia.** «Mantener JSONL append-only, snapshots, replay y compactación atómica.» «Respetar
  permisos 0600 para archivos y 0700 para directorios sensibles.» «No almacenar credenciales en logs, eventos
  ni archivos de configuración inseguros.»
- **S8 — No regresión del validador.** «No alterar el validador existente más allá de las ampliaciones
  explícitamente autorizadas.» «Los riesgos G-2 y G-6 del GGA existente deben permanecer identificados.»
- **S9 — Dependencias.** Añadir solo `golang.org/x/net` y `golang.org/x/text` cuando la implementación los
  requiera, verificando versión, licencia, ARM64 y ausencia de CGO; registrar en `go.mod`/`go.sum` y ejecutar
  compilación y regresión.
- **S10 — Validación real.** Cubrir por ticket unitarias, integración, seguridad, recuperación, persistencia,
  idempotencia y E2E según corresponda, con fixtures pequeños y sin descargas innecesarias. «No confundir HTTP
  200 con funcionalidad IPTV.» No usar `ffprobe` como comprobación de disponibilidad.
- **S11 — Git.** No ejecutar operaciones destructivas ni `reset`, `clean`, `checkout`, `rebase`, force push,
  borrado de ramas o sobrescritura de trabajo previo. «Los commits y pushes se realizarán únicamente cuando el
  propietario los solicite expresamente.»
- **S12 — Control de avance.** Al cerrar cada ticket reportar: identificador y objetivo, archivos, decisiones,
  pruebas ejecutadas y su resultado real, riesgos, criterios cumplidos y pendientes, evidencia de regresión,
  estado ODD y próximo ticket. «No marcar un ticket como terminado si sus criterios de aceptación no están
  demostrados.»
- **S13 — Criterio de éxito de la fase.** Nueve tickets trazables; motor integrado con el validador;
  proveedores demostrados con pruebas reales (o declarados implementados, no operativos, cuando la prueba real
  autorizada no esté disponible); crawler con controles efectivos; extractor funcional; frontier recuperable;
  procedencia y dedupe verificables; CLI operativa; listas M3U a partir de fuentes descubiertas y validadas;
  suite aprobada; evidencias reproducibles; documentación actualizada.
- **S14 — Herramientas.** Consultar Context7 para APIs nuevas, CodeGraph para estructura/impacto, Engram para
  decisiones y resultados verificables, y GGA sobre los cambios reales. No simular resultados de herramientas.

## Tasks

- T1 — `F2B-00` esqueleto del paquete `discovery` (enums, `ProviderID`, `CapabilitySet`, error tipado). Specs:
  S2, S3, S4. Ruta: inline. Estado: **hecho** — `internal/discovery/discovery.go` + `discovery_test.go`; 6
  pruebas verdes; `go build ./...` OK. Evidencia: `go test ./internal/discovery/ -count=1` → ok.
- T2 — `F2B-01` máquinas A–G y `projectB` exhaustivo. Specs: S3, S4. Ruta: inline. Estado: **hecho** —
  `internal/discovery/state_machine.go` + `state_machine_test.go`; 120 celdas G×C resueltas, 10 clases de
  `permanent_failure`, transiciones A/C/D/F/G; `go test ./... -count=1` verde (suite completa).
- T3 — `F2B-02` contrato de proveedores + proveedor GitHub (implementado, no operativo). Specs: S5, S10, S13.
  Ruta: inline. Estado: **hecho** — `internal/discovery/provider.go` (Provider + 5 interfaces de capacidad,
  `Query`/`Page`/`QuotaState`/`Candidate`/`ResultPage`, `QueryID` canónico q1, `SearchAll` aislado y
  determinista) y `github.go`; `github_test.go` con T-PRV-01…10 verdes sobre `httptest`; ampliación aditiva
  `transport.GetDetailed` con `detailed_test.go` (status/cabeceras en no-2xx, `Get` sin cambios). GitHub
  queda **implementado con pruebas mock, no operativo** (A-D1 exige Nivel 5 real).
- T4 — `F2B-03` crawler: canonicalización, IDN, robots, SSRF/pin-DNS, límites, ciclos. Specs: S6, S10. Ruta:
  inline. Estado: **hecho** — `canonical.go` (clave congelada, IDN punycode), `robots.go` (RFC 9309 texto
  simple, Allow/Disallow/Crawl-delay, comodines), `crawler.go` (máquina G real, robots incondicional con
  caché TTL, reintentos con backoff+jitter y seed, cuatro límites de bytes, gzip/zlib por contenido, ciclos
  URL/contenido); `crawler_test.go` con T-CRW-01…16 verdes. `transport` ampliado de forma aditiva con
  `DialObserver` y error tipado de redirecciones.
- T5 — `F2B-04` extractor: charset, HTML, delegación M3U/HLS/DASH/TS/XMLTV, W3U reconocido sin extraer.
  Specs: S3, S6, S10. Ruta: inline. Estado: **hecho** — `extract.go` (charset BOM/Content-Type/meta/UTF-8 con
  reemplazo, `html.Parse` tras `charset.NewReader`, recorrido iterativo con pila explícita, `<base href>`,
  lista cerrada de atributos, dedupe por huella, 500 refs / 8192 bytes / 100 000 nodos / 512 de anidamiento,
  W3U y catálogo Xtream como `unsupported_format` sin canales); `extract_test.go` con T-EXT-01…12 verdes.
  `go.mod` normalizado: `x/net` directa (html+charset), `x/text` indirecta.
- T6 — `F2B-05` frontier JSONL + snapshot + lease + replay + compactación, permisos. Specs: S7, S10. Ruta:
  inline. Estado: **hecho** — `frontier.go` (JSONL append-only con fsync por evento, `task_id`
  determinista con `config_digest` del subconjunto de cinco campos, snapshot con hash+parse verificado y
  respaldo previo, replay con continuidad estricta de `seq`, recorte de cola incompleta, compactación con
  `atomicfile.Publish` y truncado del log solo tras el rename, recuperación de `leased`/`fetching`,
  permisos 0600/0700, `run.json` con semilla de backoff y config/digest consistentes, redacción D6);
  `frontier_test.go` con T-FRN-01…13 más idempotencia de enqueue, hueco de `seq` y `run.json`.
- T7 — `F2B-06` procedencia + dedupe por eje + redacción. Specs: S5, S7, S10. Ruta: inline. Estado:
  **hecho** — `provenance.go` (almacén JSONL append-only con fsync por línea y replay que descarta una
  cola truncada, `ProvenanceRecord` con `url_raw` redactada por D6 y `raw_fingerprint` de apoyo,
  `ReferenceEdge` con huella pre-redacción, dedupe por eje con claves distintas —canal `URL\0headers\0tvg-id`,
  documento `sha256(body)`, fuente `sha256(url_canónica)`—, motivo cerrado de 17+`other` separado de
  `contract.ErrorClass`, `SourceJoinDigest` dependiente de `Kind`, `MarkExported` que exige rename
  confirmado, y `contract.SourceDiscovered` como única ampliación de enum); `provenance_test.go` con
  T-PRV-PROV-01…12 más evidencia acotada.
- T8 — `F2B-07` `Ingest` con `SourceDiscovered` y `source.Input`, sin tocar `contract.State`. Specs: S3, S4,
  S8, S10. Ruta: inline. Estado: **hecho** — `ingest.go` (`Ingest` por fuente atómico, orden y cabeceras
  preservados, `SourceID` con `SourceKind=discovered` por canal, error de contrato `ingest.source_id`, rechazo
  por linaje I-D2, cancelación limpia, idempotente; `IPTVChannel` por alias de `contract.Channel` para no
  re-declarar la entidad); `ingest_test.go` con T-INT-01…07 (01/04 en el lado del descubrimiento, la mitad
  de validación queda en la suite existente) y `internal/journal/discovered_test.go` con T-INT-08.
- T9 — `F2B-08` CLI `discover` + configuración `discovery.*` con precedencia de cuatro niveles. Specs: S3, S8,
  S10, S13. Ruta: inline. Estado: **hecho** — `internal/config/discovery.go` (22 claves del grupo con defaults
  de 08 §1.4, dos extensiones documentadas `seeds` y `state_dir`, validación de ids declarados, subconjunto
  restrictivo de esquemas y content types contra la lista cerrada 03 §5, rangos y relaciones, rechazo de
  claves desconocidas por `DisallowUnknownFields`, `ApplyDiscoveryEnv` con `IPTVSCAN_DISCOVERY_*`);
  `internal/cli/discover.go` (`discover` con `--config/--providers/--out/--dry-run`, precedencia
  flag > entorno > archivo > default solo en este subcomando, sin flags de secretos, exit 0/1/2/3);
  `internal/discovery/run.go` (`Run` con proveedores y crawler inyectables, consultas por semilla y
  proveedor habilitado, frontier + procedencia + `run.json`, extracción, presupuestos y hosts, informe
  determinista redactado, dry-run sin red ni disco); `discovery_test.go`, `discover_test.go` y `run_test.go`
  con T-CLI-01…10 (+03b/03c) y pruebas de orquestación.

- T10 — `F2B-09` motor autónomo real (orden maestra 2026-12-15). Specs: S3, S5, S6, S7, S8, S10, S13.
  Ruta: inline. Estado: **hecho** — `internal/discovery/queries.go` (motor determinista, términos por
  defecto y variantes acotadas, semillas literales); `internal/discovery/gitlab.go` (`/api/v4/projects`,
  cuota por cabeceras, degradación); `internal/discovery/run.go` (BFS real `admit`→`enqueue`→`drain`→
  `fetch`→`consumeDocument`, `--resume` con `run.json`/`config_digest`, `OnSource`, contadores de canales);
  `internal/config/discovery.go` (proveedores por defecto `github`,`gitlab`); `internal/app/app.go`
  (`Options.Channels` en el mismo pipeline L0–L5); `internal/cli/discover.go` (`--resume`, `--report`,
  `--provider`, `--export`, validación y exportación M3U). Pruebas: `queries_test.go`, `gitlab_test.go`,
  `run_test.go` (BFS HTML→M3U, reanudación, deriva de configuración), `real_network_test.go` (gated),
  `internal/e2e/autonomous_test.go` (sin entrada → proveedor → BFS → L5 → M3U).

## Log
L1 (orden del propietario, 2026-12-14) — texto íntegro:

«ORDEN MAESTRA — RATIFICACIÓN ADR Y EJECUCIÓN DE FASE 2 BISProyecto: ScannerIPTVRepositorio:
"https://github.com/guigerdts/ScannerIPTV"Directorio de trabajo: "~/ScannerIPTV"1. AUTORIZACIÓN Y
ALCANCEEl propietario autoriza expresamente:1. Ratificar formalmente ADR-001, ADR-003, ADR-007 y
ADR-008.2. Mantener ADR-002 como decisión técnica aceptada, tratando DEP-01 y DEP-02 durante la
implementación cuando sean necesarias.3. Iniciar Fase 2 bis desde F2B-00.4. Implementar los nueve tickets
definidos en "docs/fase-1-bis/11-tickets.md", siguiendo sus dependencias y criterios de aceptación.5.
Ejecutar pruebas reales en el entorno disponible.Esta orden constituye autorización expresa para comenzar la
implementación.2. PRIMERA ETAPA — RATIFICACIÓN DOCUMENTALAntes de programar:- Leer
"docs/fase-1-bis/12-adr.md".- Leer "docs/fase-1-bis/15-cierre-contractual.md".- Leer
"docs/fase-1-bis/11-tickets.md".- Leer "docs/fase-1-bis/09-matriz-tdd.md".- Leer
"docs/fase-1-bis/01-dominio.md".- Consultar el rector ODD de Fase 1 bis.Actualizar el registro ADR:ADR|
ResoluciónADR-001| RATIFICADOADR-002| Aceptado técnicamente; dependencias por tratar durante
implementaciónADR-003| RATIFICADOADR-004| Aceptado técnicamenteADR-005| RATIFICADO previamente; no
reabrirADR-006| Aceptado técnicamenteADR-007| RATIFICADOADR-008| RATIFICADOADR-009| Aceptado
técnicamenteADR-010| Aceptado técnicamenteRegistrar la fecha real de ratificación, la autoridad de
aprobación y la trazabilidad correspondiente.No inventar fechas ni evidencias.Actualizar el estado de cierre
documental de Fase 1 bis a APROBADO POR EL PROPIETARIO.3. SEGUNDA ETAPA — PREPARACIÓN DE
IMPLEMENTACIÓNAntes de modificar código:1. Inspeccionar la estructura real del repositorio.2. Identificar
los paquetes existentes y sus responsabilidades.3. Revisar los contratos congelados y sus consumidores.4.
Revisar "AGENTS.md", "README.md", "SPEC.md" y documentación normativa.5. Consultar Context7 para
documentación oficial de Go y bibliotecas que realmente se necesiten.6. Utilizar CodeGraph para identificar
dependencias y relaciones del código existente.7. Consultar Engram para registrar las decisiones y recuperar
contexto relevante.8. Utilizar Gentle-AI como orquestador del flujo cuando corresponda.9. Revisar las skills
instaladas de Matt Pocock cuando sean pertinentes.No asumir que la estructura descrita en los documentos
coincide necesariamente con el código actual. Verificar antes de implementar.4. CUARTA ETAPA —
IMPLEMENTACIÓN F2BFuente normativa única de tickets:"docs/fase-1-bis/11-tickets.md"Inventario cerrado:- F2B-00:
Esqueleto.- F2B-01: Dominio y proyección B.- F2B-02: Proveedores y GitHub.- F2B-03: Crawler.- F2B-04:
Extractor.- F2B-05: Frontier y persistencia.- F2B-06: Procedencia y deduplicación.- F2B-07: Integración con
validador.- F2B-08: CLI y configuración.No inventar F2B-09 ni F2B-10.Respetar el orden de dependencias
definido en los tickets. No implementar componentes posteriores antes de satisfacer sus prerrequisitos.F2B-00
— InicioComenzar por el esqueleto del motor de descubrimiento.Debe establecer:- Estructura de paquetes.-
Fronteras arquitectónicas.- Interfaces principales.- Dependencias internas.- Puntos de integración.-
Configuración inicial.- Pruebas estructurales.No crear una arquitectura paralela que duplique paquetes
existentes.5. METODOLOGÍA OBLIGATORIAAplicar estrictamente:ODD- Requisitos.- Decisiones.- Tickets.-
Trazabilidad.- Evidencias.- Criterios de aceptación.TDD- RED: escribir primero la prueba.- GREEN: implementar
el mínimo necesario.- REFACTOR: mejorar sin romper pruebas.- Ejecutar regresión después de cada unidad
funcional.GGA- Revisar los cambios reales.- Identificar errores, riesgos y deuda.- No declarar aprobaciones
sin evidencia.Context7- Consultar documentación oficial cuando se introduzcan APIs o dependencias.CodeGraph-
Verificar relaciones, impactos y acoplamientos.Engram- Registrar decisiones arquitectónicas y resultados
verificables.No simular pruebas, no sustituir pruebas reales por explicaciones y no declarar funcionalidad
que no haya sido comprobada.6. RESTRICCIONES ARQUITECTÓNICASSon obligatorias:1. "SPEC.md" es la
especificación normativa. No modificarlo sin autorización específica.2. Mantener intacto el contrato
congelado "contract.State".3. No modificar el formato del journal D6.4. No cambiar el comportamiento de D5.5.
"SourceProcessingState" se deriva mediante "projectB(G,C,truncated)"; no persistirlo.6. G es el único estado
operativo persistido para la tarea de crawl.7. Incorporar "SourceDiscovered" según ADR-007, sin agregar
campos a "SourceID".8. Mantener procedencia en su propio almacén.9. Aplicar el join de huellas según "Kind",
nunca asumir equivalencias universales.10. Respetar robots.txt de manera incondicional.11. Aplicar
protección SSRF, pin-DNS efectivo y revalidación por salto.12. Respetar límites de red, contenido
descomprimido y memoria del parser.13. Mantener JSONL append-only, snapshots, replay y compactación
atómica.14. Respetar permisos 0600 para archivos y 0700 para directorios sensibles.15. No almacenar
credenciales en logs, eventos ni archivos de configuración inseguros.16. No alterar el validador existente
más allá de las ampliaciones explícitamente autorizadas.Los riesgos G-2 y G-6 del GGA existente deben
permanecer identificados. No declarar que están resueltos por el nuevo motor.7. DEPENDENCIASADR-002 queda
aceptado técnicamente.Cuando la implementación requiera "golang.org/x/net" o "golang.org/x/text":- Consultar
versiones compatibles.- Verificar licencias y compatibilidad con ARM64.- Verificar ausencia de CGO cuando
corresponda.- Añadir únicamente dependencias justificadas.- Registrar los cambios en "go.mod" y "go.sum".-
Ejecutar pruebas de compilación y regresión.No detener el trabajo por solicitudes documentales repetitivas
sobre dependencias. Resolverlas como parte de la implementación cuando sean necesarias.8. VALIDACIÓN
REALEl entorno objetivo es Ubuntu 25.10 bajo PRoot/Termux, arquitectura ARM64.Respetar las restricciones
conocidas:- Memoria limitada.- Espacio de almacenamiento limitado.- Evitar descargas multimedia
innecesarias.- No acumular segmentos ni archivos temporales.- No ejecutar ffprobe como comprobación de
disponibilidad HTTP.- Utilizar pruebas reales controladas y fixtures pequeños.Las pruebas deben cubrir, según
el ticket:- Unitarias.- Integración.- Seguridad.- Recuperación.- Persistencia.- Idempotencia.- E2E.- Evidencia
real de proveedores y fuentes públicas.No confundir HTTP 200 con funcionalidad IPTV.9. REGLAS DE GITNo
ejecutar operaciones Git destructivas.No ejecutar:- reset- clean- checkout- rebase- force push- eliminación
de ramas- sobrescritura de trabajo previoPreservar cualquier staging o modificación preexistente.Los commits
y pushes se realizarán únicamente cuando el propietario los solicite expresamente.10. CONTROL DE
AVANCETrabajar ticket por ticket.Al finalizar cada ticket presentar:1. Identificador y objetivo.2. Archivos
creados o modificados.3. Decisiones técnicas.4. Pruebas ejecutadas.5. Resultado real de las pruebas.6.
Riesgos detectados.7. Criterios de aceptación cumplidos y pendientes.8. Evidencia de regresión.9. Estado ODD
actualizado.10. Próximo ticket habilitado.No marcar un ticket como terminado si sus criterios de aceptación
no están demostrados.No solicitar aprobaciones intermedias para decisiones ya ratificadas, salvo que
aparezca una contradicción real con la especificación o una decisión irreversible fuera de esta
autorización.11. CRITERIO DE ÉXITO DE FASE 2 BISLa fase debe terminar con:- Nueve tickets implementados y
trazables.- Motor de descubrimiento integrado con el validador existente.- Proveedores operativos
demostrados mediante pruebas reales.- Crawler con controles de seguridad efectivos.- Extractor funcional.-
Frontier recuperable y persistente.- Procedencia y deduplicación verificables.- CLI operativa.- Listas M3U
generadas a partir de fuentes descubiertas y validadas.- Suite de pruebas aprobada.- Evidencias
reproducibles.- Documentación actualizada.No declarar terminada la fase por tener código compilable o
pruebas simuladas.12. INSTRUCCIÓN DE EJECUCIÓNComienza ahora.Primero formaliza las cuatro ratificaciones y
actualiza su trazabilidad documental.Después inspecciona el estado real del repositorio y ejecuta F2B-00
siguiendo ODD + TDD.Continúa con los tickets siguientes respetando dependencias, contratos y criterios de
aceptación.No te detengas a producir auditorías generales repetitivas. No inventes tareas adicionales. No
retrases la implementación por cuestiones secundarias.La prioridad es construir el motor completo de
descubrimiento IPTV, con comportamiento real, seguro, verificable y compatible con el validador existente.»

L2 (2026-12-14) — Ratificación aplicada: `12-adr.md` (registro nuevo), `15-cierre-contractual.md` §10/§11/§13,
`14-informe.md` §7, esta ficha. Sin evidencia inventada: fecha = fecha de la orden (2026-12-14), autoridad =
propietario, trazabilidad = orden maestra + registro ADR.

L3 (2026-12-14) — Inspección real: 20 paquetes, 60 archivos `.go`, `go.mod` sin dependencias, rama `main` limpia
salvo cambios documentales de esta orden. Rutas de integración confirmadas: `contract` (hoja), `source.Input`,
`transport.Fetcher`, `urlutil.Guard`, `config`, `cli`.

L4 (2026-12-14) — T3/F2B-02 cerrado. Decisiones: `transport.GetDetailed` es aditivo (expone status y
cabeceras en no-2xx para respetar X-RateLimit sin reinterpretar errores; `Get` conserva clase y
comportamiento); `GitHub` respeta `X-RateLimit-*`, no reintenta con cuota agotada y se degrada en el run.
Evidencia: `CGO_ENABLED=0 go test ./internal/discovery/ ./internal/transport/ -count=1` → ok.

L5 (2026-12-14) — T4/F2B-03 cerrado. Dependencias ratificadas añadidas: `golang.org/x/net v0.65.0` y
`golang.org/x/text v0.45.0` (transitiva de `idna`, DEP-01/DEP-02), ambas puras Go sin CGO. Cambios aditivos
en `transport`: `Settings.DialObserver` (observa la IP validada; nil en producción) y el límite de
redirecciones devuelve `contract.Error{ClassConnect, redirect.too_many}`. Evidencia: 19 pruebas verdes en
`internal/discovery` (T-CRW-01…16 con dos orígenes locales, pin observado por RemoteAddr) y suite completa
verde; `TestProgressPreventsStall` (jobs) falló una vez bajo carga paralela y pasa 3/3 en aislamiento:
flaky preexistente por temporización, ajeno a este cambio.

L6 (2026-12-14) — T5/F2B-04 cerrado. Decisiones: (a) el límite de anidamiento de 512 lo impone el propio
`x/net/html` con el error «open stack of elements exceeds 512 nodes», que se mapea a `doc.depth_exceeded`
en vez de `parse_error`, y se conserva además la comprobación propia `depthExceeded` como defensa en
profundidad; (b) `size_exceeded` se trata como truncamiento, no como fallo, porque el crawler ya recortó el
cuerpo al techo (10 §1.1); (c) un manifiesto HLS/DASH/TS/XMLTV válido deja C=`empty`, no `parse_error`: es un
documento correcto que no es lista de canales; (d) `not_a_list` → C=`parse_error`, clase `format`; (e) el
catálogo JSON Xtream y W3U se declaran `unsupported_format` con su advertencia, sin canales y sin
«incompatible». Recorridos iterativos con pila explícita (documento hostil no agota la pila). Desviación
declarada: el borrador de `extract.go` se escribió antes que `extract_test.go`; el RED observado fue real en
`TestExtractDepthExceeded` (el parser devolvía `parse_error` en lugar de `doc.depth_exceeded`) y se corrigió.
Evidencia: `CGO_ENABLED=0 go test ./internal/discovery/ -count=1 -v` (T-EXT-01…12 verdes) y
`CGO_ENABLED=0 go test ./... -count=1` → 22 paquetes ok, incluido `e2e` (86 s). `go mod tidy` deja `x/net`
directa y `x/text` indirecta.

L7 (2026-12-14) — T6/F2B-05 cerrado. Decisiones: (a) dos eventos de log adicionales a los doce de
F0A/07:32-44, `fetch_start` y `retry_ready`, son la extensión mínima para que la máquina G ratificada sea
expresable sin inventar estados: sin `fetch_start` el estado `fetching` nunca se persistiría y sin
`retry_ready` no hay nombre para «backoff cumplido»; (b) la recuperación tras reinicio de `leased` usa
`lease_expired` y la de `fetching` usa el camino que G sí define, `deferred → retry_wait → retry_ready →
pending`, sin inventar `lease_expired` desde `fetching`; (c) la última línea sin salto de línea se descarta
**y** se recorta el archivo, porque un append posterior concatenaría el fragmento; (d) los eventos se
validan contra G y se calcula el registro resultante **antes** de escribir, de modo que un evento que la
máquina no permite nunca llega al disco; (e) el snapshot con hash+parse inválido se descarta entero y se cae
al respaldo previo; (f) `run.json` persiste la semilla de jitter y el `config_digest`, que también cubre el
presupuesto de la corrida (los límites son parte del subconjunto de §3), y se rechaza si el digest no
corresponde. Desviación declarada: el borrador de `frontier.go` se escribió antes que `frontier_test.go`;
el RED fue real y encontró tres defectos — concatenación de la cola truncada, `Enqueue` devolvía un
registro vacío y el replay aceptaba un salto de `seq` sin snapshot — más una aserción de test incorrecta
(D6 conserva el nombre del parámetro de query y redacta el valor). Evidencia:
`CGO_ENABLED=0 go test ./internal/discovery/ -count=1 -v` → 39 pruebas verdes (T-FRN-01…13, T-EXT, T-CRW,
T-PRV, máquina de estados); `CGO_ENABLED=0 go test ./... -count=1` → 22 paquetes ok, `e2e` incluido (71 s);
`go vet ./internal/discovery/` sin hallazgos.

L8 (2026-12-14) — T7/F2B-06 cerrado. Decisiones: (a) la única ampliación de `contract` es el valor de enum
`SourceDiscovered`; `SourceID` conserva sus tres campos y el join depende del `Kind` (06 §8), por lo que no
se finge equivalencia universal; (b) `url_raw` se persiste redactada y la URL canónica vive solo en memoria
(`json:"-"`), de modo que el almacén nunca contiene lo que D6 prohíbe; (c) como la URL raw completa no se
guarda, `raw_fingerprint` se persiste como columna de apoyo —lo autoriza §7.1— y sin ella el join con
`SourceID.Digest` sería irrecuperable tras reabrir; (d) el dedupe usa una clave por eje (canal, documento,
fuente) y jamás la clave de un eje para otro (I-D4); (e) la canonicalización rechaza userinfo, así que se
elimina antes de calcularla: la credencial no es identidad de fuente y el resto de la URL debe conservarse
byte a byte; (f) `MarkExported` devuelve `ErrExportBeforeCommit` si el rename no está confirmado, que es el
único modo de que `exported` sea verdad; (g) un canal sin arista es rechazo de ingesta (`ErrNoLineage`), no
huérfano tolerado. Desviación declarada: igual que T5/T6, `provenance.go` se escribió después de
`provenance_test.go` (aquí sí hubo RED primero: el paquete no compilaba por identificadores inexistentes) y
el primer GREEN falló solo por dos llamadas del test con aridad previa. Evidencia:
`CGO_ENABLED=0 go test ./internal/discovery/ -run 'TestProvenance|TestDocumentDedupe|TestReasonIsNot|TestSourceIDJoin|TestChannelJoin|TestCanonicalizationSplits' -count=1 -v` → 13 pruebas verdes;
`CGO_ENABLED=0 go test ./... -count=1` → 22 paquetes ok (`e2e` 76 s); `go vet ./internal/discovery/` limpio.

L9 (2026-12-14) — T8/F2B-07 cerrado. Orden TDD respetada (pruebas primero, RED de compilación observado).
Decisiones: (a) `IPTVChannel` es un alias de `contract.Channel`: la entidad existente «no cambia» (01 §2), así
que re-declarar sus campos habría sido inventar una segunda entidad; (b) `Ingest` muta `chans[i].Source` al
`SourceID` con `SourceKind=discovered` porque el postcondición del contrato exige que el SourceID use
discovered, y `source.Input` no lleva identidad; el `Label` se redacta y el `Digest` es sha256 de la
referencia efectiva; (c) sin `SourceID` o sin `RawURL` es error de contrato (`ingest.source_id` /
`ingest.source_url`), nunca ingesta parcial; (d) el linaje se verifica contra `Fingerprint(src.RawURL)`
porque las aristas huellan la URL byte-exacta antes de redactar; (e) cancelación: por fuente la ingesta es
atómica (devuelve nil+error) y lo ya devuelto a llamadas previas queda en el llamador; (f) T-INT-01 y T-INT-04
son Nivel 4 (evidencia real L0–L5 y consolidación): aquí se prueba la mitad del descubrimiento —no produce
veredicto ni deduplica canales— y la mitad de validación/exportación sigue cubierta por la suite existente,
sin simular media ni fabricar L5; (g) T-INT-02/07 son verificación estática real con `go/parser`: el paquete
no importa `classify` ni `journal` y no referencia `contract.State`, `source.State` ni `source.Result`.
T-INT-03 se prueba también conductualmente: el mismo canal con `http` o `discovered` exporta bytes idénticos.
Evidencia: `CGO_ENABLED=0 go test ./internal/discovery/ ./internal/journal/ -run 'TestIngest|TestDiscoveryNeverTouches|TestDiscoveredKind|TestRunJSONAccepts' -count=1 -v` → 11 verdes; suite completa 22 paquetes ok; `go vet` limpio.

L10 (2026-12-15) — T9/F2B-08 cerrado. Orden TDD respetada: primero `internal/config/discovery_test.go`,
`internal/cli/discover_test.go` e `internal/discovery/run_test.go`, con RED de compilación observado
(`undefined: Discovery`, `discoverDeps`, `runDiscoverWith`, `Run`); después implementación y GREEN.
Decisiones: (a) dos extensiones mínimas del grupo 08 §1.4, ninguna prohibida: `discovery.seeds` (lista de
strings, default `[]`) porque F0A/03 §6 exige «consultas semilla configurables … nunca hardcodeados», y
`discovery.state_dir` (default `discovery-runs`) porque la frontier vive en su propio directorio de corrida,
fuera del journal del validador (05 §6); cero semillas ⇒ cero consultas ⇒ cero candidatos ⇒ exit 0, sin un
código de salida nuevo; (b) `discovery.respect_robots` y `export.policy` siguen siendo claves inexistentes:
robots es incondicional y el esquema cerrado las rechaza con exit 2; (c) el factory de proveedores es
inyectable y la fábrica real solo construye `github` (API pública, sin credenciales ni scraping), de modo que
no existe ningún secreto que pueda viajar por flag o por entorno de autenticación; un proveedor en estado
`unavailable`/`disabled` no se consulta y el run sigue; (d) el informe conserva solo URLs redactadas por D6
en candidatos, documentos y fuentes, y se publica con `atomicfile` (0600) dentro de `<state_dir>/<run_id>/
report.json`, junto a `frontier.jsonl`, `provenance.jsonl` y `run.json`; `--out` republica el mismo informe;
(e) `--dry-run` describe las consultas previstas y las imprime como único JSON en stderr, sin consultar
proveedores, sin descargar, sin crear el directorio de estado y sin escribir `--out`; (f) la ejecución es
secuencial y determinista, respetando `concurrency`/`per_host` como cotas superiores; los presupuestos de
documentos, por proveedor, por dominio y de hosts cortan antes de descargar; (g) `Run` devuelve el informe
incluso cuando todos los proveedores consultados fallan, y solo entonces devuelve `ErrAllProvidersFailed`
(exit 1); un proveedor caído entre varios no aborta el run. Evidencia:
`CGO_ENABLED=0 go test ./internal/config/ ./internal/cli/ ./internal/discovery/ -count=1` → 3 paquetes ok;
`CGO_ENABLED=0 go test ./... -count=1` → 22 paquetes ok (`e2e` 22.9 s); `go vet ./internal/config/
./internal/cli/ ./internal/discovery/` limpio; `go run ./cmd/iptvscan discover --providers github --dry-run`
imprime un informe JSON válido y no toca red ni disco. Limitación declarada: los tres proveedores siguen sin
prueba real autorizada (A-D1); GitHub queda «implementado, no operativo» hasta esa evidencia.

L11 (orden del propietario, 2026-12-15) — registrada aquí en forma resumida, no como cita literal: el texto
íntegro es el mensaje del propietario de esta sesión. La orden autoriza y exige: (1) convertir el motor en
descubrimiento **autónomo real** (`discover` sin `--input`, sin lista y sin URL inicial), sin degradarlo a
solo-GitHub, solo-parser o solo-validador de URLs; (2) motor de consultas separado del proveedor, con
términos IPTV configurables y variantes acotadas, nunca hardcodeadas ni infinitas; (3) proveedores múltiples
e independientes, credenciales solo por variables de entorno, proveedor sin credencial `unavailable`;
(4) crawler real con detección por contenido, canonicalización, dedupe, profundidad, presupuestos, retries,
recuperación y `robots.txt` incondicional; (5) SSRF con pin-DNS efectivo revalidado en cada salto; (6)
extractor completo; (7) frontier persistente como cola, con journal/lease/replay/compactación y escritura
atómica; (8) procedencia reconstruible; (9) integración **aditiva** con el validador existente, sin
reconstruirlo ni tocar `contract.State`/D5/D6; (10) exportación `ListaIPTV.m3u` con la política D5;
(11) CLI `discover --dry-run|--provider|--config|--resume|--report` sin romper `scan`/`xtream`/`version`;
(12) pruebas unitarias, de integración con servidores locales, al menos un proveedor **real** sin mocks, la
prueba autónoma integral, reanudación y regresión; (13) documentación actualizada; y (14) **commit y push
normal a `main`** (sin force), verificando el SHA remoto antes de declarar publicado. Se mantienen las
prohibiciones: `reset --hard`, `clean`, checkout destructivo, force push, sobrescribir el local con el remoto
y borrar/recrear el repositorio. Precedencia normativa sin cambios: AGENTS.md → SPEC.md v2 → ADR ratificados
→ contratos Fase 1 bis → tickets → código/pruebas → README.

L12 (2026-12-15) — T10/F2B-09 cerrado con evidencia observada y dos límites declarados. Decisiones: (a) el
motor de consultas es puro y determinista; con semillas se usan literalmente y sin expansión (la
configuración manda), sin semillas se generan 12 variantes desde 6 términos por defecto y 3 formatos,
deduplicadas; (b) GitLab se modela sobre GitHub con su API oficial `/api/v4/projects`, cuota por
`RateLimit-*` y degradación explícita, sin token ni scraping; `declaredProviders` pasa a `{github, gitlab}` y
`defaultDiscovery().Providers` a `["github","gitlab"]` para que `discover` sea autónomo sin configuración;
(c) el BFS usa la frontier como cola persistente y un solo camino (`admit`/`enqueue`/`drain`/`fetch`/
`consumeDocument`) para candidatos de proveedor y referencias extraídas; los desenlaces se eligen después de
conocer el resultado del crawler para no emitir transiciones que G prohíbe; (d) la reanudación no puede
leer URLs del disco porque D6 prohíbe persistirlas: reabre `run.json`, exige `config_digest` coincidente,
reutiliza la semilla de backoff, **reconsulta proveedores** y salta tareas terminales por `task_id`
recomputado; la deriva de configuración es error explícito, no una corrida nueva silenciosa; (e) la
integración con el validador es aditiva: `app.Options.Channels` se añade a `all` antes de validar, de modo
que los canales descubiertos pasan por el mismo L0–L5, clasificación, journal y exportación, y ningún
veredicto nace en el descubrimiento; (f) el export respeta D5 sin excepciones y `--include-warnings` con
`--strict` es exit 2; (g) `--report` es alias de `--out`; `--provider` es alias repetible de `--providers`.
Evidencia: `CGO_ENABLED=0 go test ./... -count=1` → 22 paquetes `ok`; `go vet ./...` limpio; `gofmt -l .`
vacío. Prueba real gated ejecutada aquí con `IPTVSCAN_REAL_NETWORK=1`: GitHub 5 candidatos (cuota 10/9),
GitLab 5 candidatos (cuota 500/499, primero `iptv-org/iptv`). Corrida autónoma real acotada (sin `--input`):
2 proveedores, 16 consultas, 8 candidatos, 4 documentos HTML de github.com rastreados (uno truncado en 500
referencias por límite), **0 canales**: las páginas de repositorio no son listas. Reanudación real sobre esa
corrida: 0 documentos re-descargados. Límites declarados y abiertos: A-D1 queda **parcial** (los proveedores
responden de verdad, pero no hay fuente autorizada con canal reproducible) y A-D7 **sigue abierto**; no se
declara autonomía validada ni producto operativo.
