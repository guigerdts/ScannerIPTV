# 11 — Tickets de implementación (Fase 2 bis)

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** Estos tickets **no** se implementan en esta fase.
Son la entrada por TDD de F2 bis: cada uno tiene criterio de aceptación verificable derivado de `09`.

## 1. Regla de unidad

Una unidad por contrato (`S8`): identificador, objetivo, entradas, salidas, interfaces, errores,
invariantes, pruebas de aceptación, dependencias, riesgos y criterio de finalización. Orden por dependencia:
dominio → proveedores → crawler/extractor → frontier/procedencia → integración → CLI.

**Inventario: 9 tickets ratificados (`F2B-00`…`F2B-08`) más `F2B-09`, añadido por la orden maestra del
propietario del 2026-12-15.** Hasta esa orden no existían `F2B-09` ni posteriores; cualquier referencia a
«once tickets» u otro conteo anterior era un error. Este listado es la única fuente de tickets.

## 2. Tabla resumen

| Ticket | Unidad | Depende de | Cubre |
|---|---|---|---|
| F2B-00 | Esqueleto de paquete `discovery` (constantes, enums, errores) | — | I-D4, I-D6 |
| F2B-01 | Dominio: estados y proyección B←(G,C) | F2B-00 | I-D5, I-D7, `01` §4 |
| F2B-02 | Proveedores: interfaces + 1 proveedor GitHub | F2B-00 | T-PRV-01…10 |
| F2B-03 | Crawler: canonicalización, IDN, acceso, límites | F2B-00 | T-CRW-01…16 |
| F2B-04 | Extractor: charset + html + delegación + W3U | F2B-00 | T-EXT-01…12 |
| F2B-05 | Frontier JSONL + snapshot + lease | F2B-00 | T-FRN-01…13 |
| F2B-06 | Procedencia + dedupe por eje | F2B-01, F2B-05 | T-PRV-PROV-01…12 |
| F2B-07 | Integración: `Ingest` + `SourceDiscovered` | F2B-04, F2B-06 | T-INT-01…08 |
| F2B-08 | CLI `discover` + config `discovery.*` | F2B-02…07 | T-CLI-01…10 |
| F2B-09 | Motor autónomo real: consultas, GitLab, BFS, `--resume`/`--report`/`--provider`, validación y export | F2B-02…08 | T-QRY-01…03, T-PRV-01b…06b, T-BFS-01, T-RES-01/02, T-REAL-01/02, T-AUTO-01 |

## 3. Tickets detallados

### F2B-00 — Esqueleto del paquete `discovery`

- **Objetivo**: declarar enums (`DiscoveryState`, `CrawlState`, `CatalogExtractionState`,
  `ChannelIdentificationState`, `ExportState`), `ProviderID`, `CapabilitySet`, y el error tipado reusando
  `contract.ErrorClass`.
- **Entradas**: `contract` (solo lectura), `urlutil`, `transport` (solo lectura).
- **Salidas**: tipos compilables, sin lógica.
- **Errores**: ninguno propio; envuelve `*contract.Error`.
- **Invariantes**: I-D6 (un enum por eje), I-D4 (claves por eje).
- **Pruebas de aceptación**: I-D6 por búsqueda estática; enums deterministas.
- **Dependencias**: ninguna.
- **Riesgos**: duplicar enums de `contract` (prohibido: `contract.State` no se re-declara).
- **Finalización**: `go build` y test de enums verdes; `TestDependencyDirection` sigue verde (`contract`
  hoja).

### F2B-01 — Dominio: máquinas y proyección B

- **Objetivo**: transiciones A–G y función pura `projectB(G,C) → SourceProcessingState`.
- **Entradas**: eventos de estado.
- **Salidas**: transiciones válidas/rechazadas; B calculado.
- **Errores**: transición inválida ⇒ error de integridad (I-D5).
- **Invariantes**: I-D5, I-D7, B nunca asignado a mano, toda combinación (G,C) tiene un B.
- **Pruebas**: tabla completa (G,C)→B sin huecos; I-D5; I-D7.
- **Dependencias**: F2B-00.
- **Riesgos**: reintroducir el tercer vocabulario; mitigado por prueba de proyección exhaustiva.
- **Finalización**: pruebas de la matriz (G,C) verdes.

### F2B-02 — Proveedores

- **Objetivo**: `Provider` + 5 capacidades como interfaces; un proveedor GitHub (repositorios) conforme a
  §5.1 de `02`.
- **Entradas**: `Query`, `Page`, cuota.
- **Salidas**: `ResultPage` de `Candidate`.
- **Errores**: mapeo §4 de `02`.
- **Invariantes**: aislamiento (fallo de uno no detiene), cuota sin reintento, orden determinista.
- **Pruebas**: T-PRV-01…10.
- **Dependencias**: F2B-00.
- **Riesgos**: dependencia de un solo proveedor; mitigado con contrato multi-proveedor.
- **Finalización**: T-PRV verdes con servidor mock; GitHub marcado `candidate`, no operativo.

### F2B-03 — Crawler

- **Objetivo**: canonicalización + IDN + acceso + límites + ciclos.
- **Entradas**: `Candidate`.
- **Salidas**: `CrawlResult{Document,…}` + transiciones G.
- **Errores**: §1 de `10`.
- **Invariantes**: canonicalización estable, SSRF bloqueado, determinismo.
- **Pruebas**: T-CRW-01…16 (Nivel 1–3; pin-DNS y bombas incluidas).
- **Dependencias**: F2B-00.
- **Riesgos**: pin-DNS requiere añadir primitiva a `transport` (aditiva, con no-regresión de `app.Run`).
- **Finalización**: T-CRW verdes con dos orígenes locales (cabeceras efectivas observadas).

### F2B-04 — Extractor

- **Objetivo**: `charset.NewReader` → `html.Parse` → referencias; delegar M3U/HLS/DASH/TS/XMLTV; W3U
  reconocido-sin-extraer.
- **Entradas**: `[]byte`, content-type, URL base.
- **Salidas**: `ExtractionResult`.
- **Errores**: §6 de `04`.
- **Invariantes**: W3U → `unsupported_format` (0 canales); URL byte a byte. (Actualización 2026-12-16: W3U
  es formato no soportado con motivo explícito, sin bloqueo de cierre.)
- **Pruebas**: T-EXT-01…12.
- **Dependencias**: F2B-00; añadir `x/net` (`html`,`charset`,`idna`) y `x/text` a `go.mod` (ticket de
  dependencia aparte, ratificado).
- **Riesgos**: `html.Parse` sin límite propio; mitigado por `io.LimitReader` en crawler.
- **Finalización**: T-EXT verdes; `go mod tidy` sin dependencias inesperadas.

### F2B-05 — Frontier y persistencia

- **Objetivo**: JSONL append-only + snapshot + compactación + lease + replay.
- **Entradas**: eventos.
- **Salidas**: `frontier.jsonl`, `run.json`, snapshot.
- **Errores**: integridad de snapshot, lease vencido.
- **Invariantes**: `task_id` determinista, replay idempotente.
- **Pruebas**: T-FRN-01…13.
- **Dependencias**: F2B-00.
- **Riesgos**: corrupción de snapshot; mitigado por temp+rename.
- **Finalización**: T-FRN verdes; permisos `0600`/`0700` probados.

### F2B-06 — Procedencia y dedupe

- **Objetivo**: `ProvenanceRecord` + `ReferenceEdge` + dedupe por eje + redacción.
- **Entradas**: observaciones de candidato/documento/canal.
- **Salidas**: registros append-only.
- **Errores**: canal sin arista ⇒ rechazo.
- **Invariantes**: I-D2, I-D3, I-D4, D6 redacción.
- **Pruebas**: T-PRV-PROV-01…12.
- **Dependencias**: F2B-01, F2B-05.
- **Riesgos**: fuga de URL completa; mitigado por prueba de redacción.
- **Finalización**: T-PRV-PROV verdes; join `SourceID.Digest`↔`url_fingerprint` probado.

### F2B-07 — Integración con el validador

- **Objetivo**: `Ingest` productor de `source.Input` con `SourceKind=discovered`; sin escribir
  `contract.State`.
- **Entradas**: `DiscoveredSource` + canales `ready_for_validation`.
- **Salidas**: `[]source.Input`.
- **Errores**: `SourceID` sin digest ⇒ error de contrato.
- **Invariantes**: no asigna estado, no reordena, cancelación limpia, idempotencia.
- **Pruebas**: T-INT-01…08; incluye prueba de precedencia `--strict` (D5) cuando se conecte a `classify`.
- **Dependencias**: F2B-04, F2B-06.
- **Riesgos**: leer `source.Result.State` como salud; prohibido por contrato.
- **Finalización**: T-INT verdes; journal byte-compatible (D6).

### F2B-08 — CLI `discover` y configuración

- **Objetivo**: subcomando `discover`, grupo `discovery.*`, precedencia 4 niveles, `--dry-run`.
- **Entradas**: flags/env/config.
- **Salidas**: run de descubrimiento + informe.
- **Errores**: exit codes §3 de `08`.
- **Invariantes**: `export.policy`/`respect_robots` rechazadas; secreto fuera de flags.
- **Pruebas**: T-CLI-01…10 (+03b/03c).
- **Dependencias**: F2B-02…07.
- **Riesgos**: cambiar el CLI de validación; prohibido.
- **Finalización**: T-CLI verdes; `scan`/`xtream`/`version` sin cambios.

### F2B-09 — Motor autónomo real (orden maestra 2026-12-15)

- **Objetivo**: que `discover` funcione sin `--input`, sin lista y sin URL inicial, con proveedores
  múltiples reales, BFS efectivo sobre la frontier, reanudación, informe y exportación validada.
- **Entradas**: semillas opcionales (`discovery.seeds`), configuración `discovery.*`, proveedores
  declarados (`github`, `gitlab`).
- **Salidas**: candidatos, documentos, fuentes, canales; `report.json`; `ListaIPTV.m3u` vía el validador.
- **Invariantes**: ningún veredicto nace en el descubrimiento (L0–L5 solo en `internal/app`); D5 y D6
  intactos; `contract.State` sin cambios; frontier URL-blind; robots incondicional; SSRF con pin-DNS.
- **Pruebas**: T-QRY-01…03, T-PRV-01b…06b, T-BFS-01, T-RES-01/02, T-REAL-01/02 (gated por
  `IPTVSCAN_REAL_NETWORK=1`), T-AUTO-01 (`internal/e2e/autonomous_test.go`).
- **Dependencias**: F2B-02…08.
- **Riesgos**: confundir «proveedor responde» con «fuente operativa»; perseguir URLs completas en disco
  (prohibido por D6); degradar la autonomía a un solo proveedor.
- **Finalización**: suite verde, proveedor real ejecutado con evidencia, `--resume` verificado. A-D1 parcial
  y A-D7 abierto no bloquean el cierre del ticket: bloquean la declaración de capacidad operativa.

### F2B-10 — Descubrimiento operativo por árbol de repositorio (Fase 4, 2026-12-15)

- **Objetivo**: que `discover` sin `--input` llegue a listas reales expandiendo el árbol de
  un repositorio descubierto, no su página HTML, y acote la validación.
- **Entradas**: candidatos-repositorio de GitHub/GitLab; `discovery.max_repositories`,
  `discovery.max_repository_files`, `discovery.max_channels`.
- **Salidas**: candidatos raw `.m3u`/`.m3u8`, `candidates[].tree`,
  `totals.repositories`, `totals.channels_extracted`.
- **Invariantes**: fallo de árbol ⇒ fallback HTML (nunca se pierde el candidato); orden
  determinista; `contract.State` sin cambios; D5/D6 intactos; sin credenciales ni scraping.
- **Pruebas**: `TestGitHubListRepository`, `TestGitHubListRepositoryCapsFiles`,
  `TestGitLabListRepositoryPaginates`, `TestGitHubListRepositoryError`,
  `TestRunExpandsRepositoryTree`, `TestRunFallsBackWhenTreeFails`,
  `TestRunCapsDiscoveredChannels`; corrida autónoma real y reproducibilidad.
- **Dependencias**: F2B-02…09.
- **Riesgos**: confundir HTTP 200 con L5; tope first-come; cuota de proveedor.
- **Finalización**: suite verde y corridas reales con L5. Evidencia:
  `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`. **A-D1, A-D7 y
  A-D8 cumplidos con evidencia real (2026-12-15)**. Actualización 2026-12-16: A-D9 se adaptó a la política de
  responsabilidad del usuario (sin gate de derechos) y A16 se retiró como criterio; el contrato de salida M3U
  es propio y su verificación es sintáctica.

## 4. Tickets de dependencia (requieren ratificación del propietario)
| Ticket | Acción | Justificación |
|---|---|---|
| DEP-01 | Añadir `golang.org/x/net` a `go.mod` | `html`, `charset`, `idna` (PR-02,03,08) |
| DEP-02 | Añadir `golang.org/x/text` a `go.mod` | Transitiva de `charset` |

Ambos son oficiales del proyecto Go, BSD-3, sin CGO; cubiertos por D1 (`F0A/10:19-20`). **No** se añaden en
Fase 1 bis.

## 5. Criterio de cierre de F2 bis

- Todos los tickets F2B con sus pruebas de Nivel 1–4 verdes (Nivel 5 con fuentes reales cuando el
  propietario las autorice).
- `go.mod` solo con `x/net` + `x/text` como dependencias externas, ratificadas.
- `scan`/`xtream`/`version` sin regresión.
- Ningún proveedor declarado operativo sin prueba real.
