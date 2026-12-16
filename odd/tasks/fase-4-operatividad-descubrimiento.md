# Fase 4 — Operatividad real del descubrimiento

> **ESTADO VIGENTE (2026-12-16):** fase implementada y validada con corridas reales el 2026-12-15; A-D1,
> A-D7 y A-D8 quedaron verificados con evidencia reproducible. A-D9 rige por la política de responsabilidad
> del usuario (sin compuerta de derechos); W3U es formato no soportado con motivo explícito y no bloquea el
> cierre; A16 quedó retirado como criterio y A17 no existe como criterio. Las menciones históricas de este
> ticket se conservan como registro.

Objetivo: que `iptvscan discover` sin `--input`, sin lista y sin URL inicial descubra
listas IPTV reales, extraiga canales, los valide L0–L5 y exporte `ListaIPTV.m3u`, con
evidencia real y reproducibilidad. Rama `main`; entrega por unidades de trabajo locales;
runner `CGO_ENABLED=0 go test ./... -count=1`.

## Specs

- **S1.** `discover` debe funcionar sin `--input`, sin lista y sin URL inicial. Prohibido
  simular llamadas o resultados.
- **S2.** Separar H1–H9: fuente, documento, lista, canal, endpoint, manifiesto, recursos,
  media y avance.
- **S3.** Un HTTP 200 no implica funcionalidad. `FUNCIONAL` y `FUNCIONAL CON
  ADVERTENCIAS` requieren L5 (avance temporal de media real medido por el parser propio).
- **S4.** La extensión es una pista; el formato se detecta por contenido, estructura y
  cabeceras. Una lista M3U real con entradas es `KindPlaylistM3U`.
- **S5.** Conservar URLs de streaming byte a byte; resolver solo relativas contra la base
  correcta.
- **S6.** Conservar contratos C-01…C-12, ADR, D5 (export por defecto `FUNCIONAL`), D6
  (nunca URLs completas persistidas), journal, pin-DNS, robots.txt, SSRF, límites y
  publicación atómica. Todo cambio contractual aditivo debe identificarse y justificarse
  antes de implementarse.
- **S7.** Un fallo al expandir un repositorio nunca pierde el candidato: cae al rastreo
  HTML del candidato.
- **S8.** El trabajo de validación debe estar acotado: un tope documentado de repositorios
  expandidos y de canales entregados al validador. La diferencia entre canales extraídos y
  entregados debe quedar visible en el informe.
- **S9.** No se declara ningún formato, protocolo o portal soportado sin adaptador
  implementado y prueba real. W3U sigue pendiente.
- **S10.** Pruebas: unitarias, integración con servidores locales, proveedores reales sin
  mocks (acotados), corrida autónoma real y regresión completa.
- **S11.** Ninguna publicación a `main` sin push normal verificado por SHA remoto.
- **S12.** Si no se obtiene una lista real autorizada reproducible, `AC-04` no se cumple:
  se informa el bloqueo, no se rebajan criterios.

## Cambios contractuales aditivos (identificados antes de implementar)

- **Configuración** (`discovery.*`, esquema cerrado): se agregan `max_repositories`,
  `max_repository_files` y `max_channels`. Motivo: S8 exige cotas documentadas y
  configurables; sin ellas, un `playlist.m3u8` de 2190 canales haría inviable la
  validación L5 completa. Son claves nuevas, con default y validación; no eliminan ni
  renombran claves existentes. Se documentan en este archivo y en el Log.
- **Informe de corrida** (`RunReport`, misma versión aditiva): se agregan
  `candidates[].tree`, `totals.repositories` y `totals.channels_extracted`. Motivo: dejar
  visible qué repositorios se expandieron y cuántos canales se extrajeron frente a los
  entregados. Campos JSON nuevos y opcionales; no se altera ningún campo existente.

## Tasks

- **T1** (S1, S4, S7) — `RepositoryLister` + `RepositoryRef` + `TreeLimits`; GitHub tree
  API y GitLab tree API paginada; candidatos raw deterministas. Estado: hecho (RED→GREEN,
  7 pruebas verdes).
- **T2** (S7, S8) — Expansión de repositorio en `Run` antes de admitir; fallback HTML;
  tope `max_repositories` y `max_repository_files`; `candidates[].tree` y
  `totals.repositories`. Estado: hecho.
- **T3** (S3, S8) — Tope `max_channels` en la entrega a `OnSource`; `totals.channels` vs
  `totals.channels_extracted`. Estado: hecho.
- **T4** (S6) — Claves `max_repositories`, `max_repository_files`, `max_channels` en
  `config.discovery` con default, validación y env; cableado en `runSettingsFrom`.
  Estado: hecho; esquema cerrado y defaults probados.
- **T5** (S10) — Integración con servidores locales (tree + raw) y fallback. Estado:
  hecho; `TestGitHubListRepository*`, `TestGitLabListRepositoryPaginates` y
  `TestRun*Repository*`/`TestRunCapsDiscoveredChannels` verdes.
- **T6** (S10) — Corrida autónoma real acotada: descubrir una lista real, validar L0–L5,
  exportar y releer. Estado: hecho; 3 canales `FUNCIONAL` con `advance.ok` y M3U de 3
  entradas; reproducido en una tercera corrida.
- **T7** (S10) — `--resume` y reproducibilidad sobre la corrida real. Estado: hecho;
  frontier reabierto con 0 documentos re-descargados y corrida C reproducible.
- **T8** (S10, S11) — GGA/code-review, `go vet`, `gofmt`, suite completa, commits por
  unidad, push y verificación de SHA remoto. Estado: hecho; GGA `PASSED`, tres commits
  (`17262f7` motor de árbol y capa de proveedores, `652c768` orquestación/config/CLI,
  `4944693` documentación), `origin/main` verificado.

## Log

- **L1.** Orden del owner (registrada, no literal byte a byte): ejecutar la FASE DE
  OPERATIVIDAD REAL DEL DESCUBRIMIENTO; demostrar descubrimiento autónomo de listas IPTV
  reales y reproducibles con validación L0–L5 y export `ListaIPTV.m3u`; cerrar `A-D1` y
  `A-D7` con evidencia real; publicar en `main` de `guigerdts/ScannerIPTV`. Prohibido
  `reset --hard`, `git clean`, descartar cambios, `stash` automático, force push,
  reescribir historia publicada. Precedencia normativa AGENTS.md → SPEC.md v2 → ADR →
  contratos Fase 1 bis → tickets → código/pruebas → README. No modificar SPEC.md.
- **L2.** Diagnóstico causal: las búsquedas de GitHub/GitLab devuelven
  repositorios, no listas; el motor rastreaba la página HTML del repositorio, que no
  expone el `.m3u`. Ruta real: listar el árbol del repositorio por API y construir las
  URLs raw de las listas.
- **L3.** Evidencia de árbol/raw registrada en `docs/operatividad/herramientas-verificadas.md`.
- **L4.** Decisión de cotas: `max_repositories` (default 8), `max_repository_files`
  (default 50), `max_channels` (default 50). Justificación: S8 y viabilidad de L5.
- **L5.** Suite completa verde: `CGO_ENABLED=0 go test ./... -count=1` → 22 paquetes
  `ok`; `go vet ./...` limpio; `gofmt` limpio. Pruebas nuevas verdes (7).
- **L6.** Corrida real A (`6dea813b…`): 2 proveedores, 24 consultas, 1000 candidatos,
  3 repositorios, 12 documentos, 2677 canales extraídos, 0 funcionales; L4/L5 fallaron
  por motivos reales (`probe.no_input`, `advance.fetch_failed`, `advance.discontinuity`).
  Salida 1; ningún artefacto útil.
- **L7.** Corrida real B (`6f40d93f…`): 2 repositorios (`Free-TV/IPTV`, `artxia/FreedTV`),
  8 documentos, 2291 extraídos, 48 entregados; 3 `FUNCTIONAL` con `advance.ok`;
  `ListaIPTV.m3u` 688 bytes, 3 `#EXTINF`; salida 0. A-D1/A-D7/A-D8 cumplidos con evidencia.
- **L8.** Corrida C (reproducibilidad): mismas fuentes, 2 `FUNCTIONAL` + 1 `unstable`
  (`advance.stability.failed`), 2 exportados, 472 bytes; `unstable` no se exporta (D5).
- **L9.** `--resume` de B: 114 candidatos recomputados URL-blind, 2 repositorios, 0
  documentos, 0 canales; frontier terminal respetado.
- **L10.** Documentación de la fase creada: informe de operatividad, extensión contractual,
  inventario de herramientas, ticket `F2B-10`, README §14/§15.1/§19.4.
- **L11.** Límite identificado y documentado: `max_channels` es first-come; la diferencia
  extraídos/entregados es visible en el informe. No se oculta ni se rebaja el criterio.
- **L12.** GGA sobre la unidad 1 (`gga run --no-cache`, opencode) devolvió `FAILED`.
  Hallazgos evaluados contra el código: (1) timeouts/redirects hardcodeados en los
  constructores de proveedores — real; (2) sin política de reintentos en la capa del
  proveedor, contra 02 §4.1 (el orquestador tampoco reintenta, así que un 5xx transitorio
  se perdía) — real; (3) `gitlab.go` trataba un 403 como cuota agotada, pero GitLab
  señala throttling con 429 y un 403 es acceso denegado — real; (4) el corte de cuerpo de
  respuesta perdía la clase tipada (`timeout`/`cancelled` se degradaban a `connect`) —
  real; (5) tope de páginas del árbol fijo en 5, contra el tope configurable de archivos
  — real; (6) lista sin extensión no seleccionada dentro de un árbol — limitación
  explícita, documentada en `extension-contrato-fase-4.md` §2.1, no un defecto silencioso.
- **L13.** Correcciones con regresión: `internal/discovery/providerretry.go`
  (`ProviderSettings` desde `discovery.*`, `retryState` con base/factor/jitter/cap,
  `doProviderGet`, `bodyReadError`), `gitlab.go` (403 vs 429), `repository.go` (páginas
  derivadas de `MaxFiles`), `cli/discover.go` (`providerSettingsFrom`). Pruebas nuevas:
  T-PRV-20…26 y T-CLI-20. RED demostrado con `go test -overlay` sobre copias scratch con
  la conducta previa: fallaron 4 de 7 (reintento 5xx, 403 de GitLab, páginas derivadas,
  clase de corte de cuerpo); los otros 3 ya eran correctos. Verde tras el arreglo; suite
  completa, `go vet` y `gofmt` limpios.
- **L14.** Segunda pasada de GGA (`--no-cache`) sobre el conjunto completo: `FAILED` con
  dos bloqueantes y cinco avisos. Bloqueantes reales: (a) un candidato o referencia con
  credenciales embebidas se descartaba sin nombrarlo, contra la regla de preservación y
  de nombrar lo no soportado; (b) las fases DNS/connect/TLS de los proveedores seguían
  hardcodeadas y `transport.*` no llegaba ni a proveedores ni al crawler. Avisos
  atendidos: comentario de jitter falso (±20 % vs. solo positivo), validación débil del
  informe en `--out`, y código muerto en `--resume`. Aviso 3 (fetch con la clave
  canónica) no se cambia: la canonicalización solo normaliza mayúsculas de esquema/host
  y quita el fragmento, que nunca viaja al servidor; es equivalente para el pedido.
  Aviso 7 (selección por extensión) queda como limitación documentada (§2.1).
- **L15.** Correcciones: `RunSettings.DNSTimeout/ConnectTimeout/TLSTimeout` y
  `ProviderSettings` equivalentes, cableados desde `transport.*`; descartes nombrados
  (`RunReport.Rejected`, `Totals.Rejected`, registro `rejected` con motivo);
  `publishReport` valida releyendo el informe; `--resume` valida el `run_id` antes de
  generarlo. Pruebas nuevas: T-RUN-30 y T-CLI-20 extendida.
- **L16.** Tercera pasada de GGA: bloqueante real restante — `discovery.retry_backoff.factor`
  y `.jitter` se validaban y se descartaban para el crawler (backoff con factor 2 y
  jitter fijo). Corregido: `CrawlerOptions.RetryFactor/RetryJitter`, defaults
  `DefaultRetryFactor/DefaultRetryJitter`, backoff `Base·Factorⁿ` con jitter `±Jitter·d`
  (02 §4.1) y jitter simétrico también en proveedores. Avisos atendidos: candidato sin
  URL y tope de hosts ahora quedan como descartes nombrados (`url.empty`,
  `host.budget`/`budget_exhausted`); un fallo o árbol vacío deja evidencia
  (`tree_error`/`tree: empty`) en la procedencia del candidato que sigue el camino
  normal. Pruebas nuevas: T-CRAWL-31 y T-RUN-30; T-PRV-26 actualizada al jitter
  simétrico. Suite completa, `go vet` y `gofmt` limpios.
- **L17.** Cuarta pasada de GGA: dos bloqueantes reales más. (a) Un tope por proveedor o
  por dominio marcaba presupuesto global y vaciaba la cola: un solo proveedor que llegaba
  a su cuota detenía el run entero, contra la distribución entre proveedores. Ahora el
  tope es local (`markBudget` solo sobre esa tarea) y el run continúa. (b) El techo de
  descarga de GitHub/GitLab era un literal de 1 MiB; ahora sale de
  `discovery.max_wire_bytes`, con el fallback documentado solo para construcción directa.
  Avisos atendidos: `robots.txt` (piso RFC 9309, no perilla), estado G paralelo muerto en
  el crawler (la frontier es la única autoridad), rama inalcanzable en `decodeLimited`, y
  candidato con URL inválida como descarte nombrado (`url.invalid`). Pruebas nuevas:
  T-RUN-31 (RED verificado con el defecto restaurado en copia scratch: 1 documento en vez
  de 2) y T-CRAWL-31 para el backoff configurable.
- **L18.** Quinta pasada de GGA (`--no-cache`) sobre el conjunto corregido: `PASSED`, sin
  hallazgos. Cierre de la unidad: `gofmt` limpio, `go vet ./...` limpio, suite completa
  verde; tres commits de trabajo con `assess` por commit (`medium/under_budget`,
  `medium/under_budget`, `passive/passive`, `review_due=false` en los tres, sin revisión
  automática requerida); push normal `62cfd2c..4944693` y `origin/main` = `4944693`
  verificado con `git rev-parse`. `make race` sigue no soportado en `android/arm64`
  (preexistente, riesgos G-2/G-6 abiertos). Estado de criterios sin cambios respecto de
  L7–L9: A-D1/A-D7/A-D8 cumplidos con evidencia real; A-D9, A16 y W3U abiertos.
