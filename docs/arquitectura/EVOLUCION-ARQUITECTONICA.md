# Evolución arquitectónica de ScannerIPTV

- **Estado:** **ratificada e implementada** (F1–F4). El propietario aprobó D-A1…D-A10 el 2026-12-18 y autorizó la ejecución de las fases; F5 de documentación se entrega con el manual de usuario. El texto histórico de análisis se conserva como baseline de diseño; los estados finales están en `docs/auditoria/2026-12-18-decisiones-arquitectonicas.md`.
- **Fecha:** 2026-12-17; ratificación e implementación 2026-12-18.
- **Ámbito:** análisis de solo lectura del repositorio en `/root/ScannerIPTV` (cabecera `1090fd3`) y propuesta de evolución.
- **Convenciones de evidencia:** `[VERIFICADO]` afirma un hecho observable en el código o la documentación del repositorio, con archivo/símbolo y, cuando aplica, línea. `[PROPUESTA]` describe un diseño a decidir o implementar. `[DECISIÓN PENDIENTE]` identifica una elección que requiere aprobación del propietario. Ninguna propuesta de este documento se presenta como implementada.
- **Línea base observada:** `go.mod` declara `module scanneriptv`, `go 1.27.0`, `golang.org/x/net v0.65.0` y `golang.org/x/text v0.45.0` (indirecto). El árbol de trabajo contiene cambios locales preexistentes ajenos a este documento (`git status --short`). Durante esta tarea solo se creó `docs/arquitectura/EVOLUCION-ARQUITECTONICA.md`.
- **Fuera de alcance de este documento:** implementar persistencia SQLite, Health Monitor, EPG persistente o exportación inteligente; modificar contratos, código, configuración, dependencias o pruebas; definir una UI web, API pública o integración con reproductores.

---

## 1. Resumen ejecutivo

ScannerIPTV es un sistema autónomo de descubrimiento y validación técnica de fuentes IPTV. El núcleo actual ya está implementado y verificado en el repositorio:

- Validación multimedia escalonada **L0–L5**, con L5 medido por parser propio (`internal/contract/contract.go`, `internal/app/validator.go`, `internal/media/advance.go`).
- **Nueve estados** de canal y política de exportación **D5** (por defecto solo `FUNCIONAL`; `--include-warnings` admite `FUNCIONAL CON ADVERTENCIAS`; `--strict` lo excluye) (`internal/contract/contract.go`, `internal/classify/classify.go`).
- **Motor de descubrimiento autónomo** con registro de capacidades de seis adaptadores (`github`, `gitlab`,
  `hn`, `iptvindex`, `webindex`, `websearch`), consultas deterministas, crawler acotado con `robots.txt`,
  BFS, *frontier* persistente y procedencia redactada (`internal/discovery/`). La lista fija de proveedores
  dejó de ser fuente de verdad: el registro y la disponibilidad declarada definen el universo y la
  ejecución (v0.5.0, publicada el 2026-12-24).
- **Transporte con guarda SSRF** en el dial y por redirección, cabeceras entre orígenes saneadas, límites de bytes y publicación M3U atómica (`internal/transport/`, `internal/urlutil/`, `internal/atomicfile/`, `internal/app/app.go`).
- **EPG auxiliar XMLTV** implementado como parser en flujo, usado únicamente para la advertencia de metadatos `meta.no_epg_match` (`internal/epg/epg.go`, `internal/app/app.go`).

También es verificable lo que **no existe**:

- No hay base de datos, catálogo persistente de canales ni índice consultable entre corridas (`go.mod` no declara SQLite; `internal/` y `cmd/` no contienen referencias a SQLite).
- La deduplicación de canales es **por corrida** y por clave exacta URL + cabeceras + `tvg-id`; no hay identidad estable entre corridas (`internal/app/app.go:201-227`).
- No hay **Health Monitor** longitudinal: la validación es una corrida puntual y la revalidación de estabilidad dura solo la ventana de la misma corrida (`internal/app/validator.go:896` `revalidate`).
- La **guía XMLTV** no se persiste ni modela programas; solo se cuenta por canal (`internal/epg/epg.go:16-23`).
- La **exportación** es binaria según D5/L5 y ordena por `Seq`; no hay selección, priorización ni trazabilidad desde un catálogo consultable (`internal/classify/classify.go:99`, `internal/m3u/m3u.go:335`, `internal/app/app.go:235`).

**Recomendación:** evolucionar de forma aditiva sin reescribir los motores existentes. Mantener `contract.State`, el validador L0–L5, el motor de descubrimiento y el escritor M3U como fuentes de autoridad, y añadir cuatro capacidades en dominios separados:

1. Índice persistente opcional en SQLite como capa de consulta y consolidación, reconstruible desde los artefactos JSONL existentes; **no** como reemplazo del journal ni de la evidencia.
2. Health Monitor que reutilice el validador existente para observaciones longitudinales acotadas.
3. Enriquecimiento EPG/XMLTV sobre el parser actual, con almacenamiento y coincidencia de canales.
4. Exportación inteligente como planificador que consume catálogo, salud y EPG, preservando intactos D5/L5, el contrato M3U y la publicación atómica.

**Orden propuesto:** Fase 0 cierre de auditoría y decisiones → Fase 1 catálogo SQLite → Fase 2 Health Monitor → Fase 3 EPG/XMLTV → Fase 4 exportación inteligente → Fase 5 aceptación integral y documentación de usuario. La justificación detallada está en §16.

---

## 2. Arquitectura actual verificada

### 2.1 Entradas, detección y formatos

- La CLI expone `scan`, `xtream`, `discover` y `version` (`internal/cli/cli.go:43` `Run`, `internal/cli/discover.go:31-33`). `scan` admite `--input` repetible, `--epg`, `--output`, `--include-warnings`, `--strict`, `--strict-sources`, `--jobs`, `--per-host`, `--timeout` y `--config` (`internal/cli/cli.go:70-83`). `xtream` toma credenciales por variable de entorno o stdin (`--password-env`, `--password-stdin`) (`internal/cli/cli.go:117-159`).
- La carga de fuentes usa `internal/source/source.go:67` `Load` y `source.Settings` con límites de bytes y entradas. El estado de la fuente es propio (`source.State`, `internal/source/source.go:22`) y las fuentes con error de autenticación, formato o red se marcan como fallidas.
- La detección es **por contenido** con `internal/detect/detect.go:44` `Detect` (firma, cabeceras y nombre como pista) y distingue lista M3U, manifiesto HLS maestro/media, MPD DASH, TS contenedor, XMLTV, catálogo Xtream y stream directo (`contract.Kind`, `internal/contract/contract.go:40-56`).
- **XMLTV nunca es lista de canales:** `detect.isXMLTVRoot` lo clasifica como `KindXMLTV` (`internal/detect/detect.go:196`), `source.decode` lo rechaza como lista (`internal/source/source.go:164-165`) y el validador devuelve `structure.xmltv` como error de formato (`internal/app/validator.go:190-193`).
- **W3U es formato no soportado** con firma explícita (`internal/detect/detect.go:166` `HasW3USignature`) y el paquete `internal/adapters/w3u`, que solo lo reconoce para rechazarlo con `w3u.unsupported` y evidencia `FormatUnsupported`, consistente con D8 y con el README §14–§15.
- Los adaptadores de formato viven en `internal/adapters/{hls,dash,xtream,w3u}` y los parsers base en `internal/m3u/m3u.go`.

### 2.2 Transporte y seguridad de red

- `internal/transport/transport.go` implementa `contract.Fetcher` con una petición por llamada, sin proxies ambientales (`Proxy: nil`), con `DialContext` guardado por `urlutil.Guard`. Cada destino, incluidos saltos de redirección, se resuelve y valida antes de conectar y se fija la IP validada (`guardedDial`).
- Las redirecciones se limitan con `MaxRedirects` (default 10; `0` no sigue ninguna) y cada salto compara su destino con el **origen inicial**, no con el salto anterior; al cambiar de origen se aplica `sanitizeAcrossOrigin` con allowlist mínima `User-Agent`, `Accept`, `Accept-Language`, eliminando `Authorization`, `Proxy-Authorization`, `Cookie`, `Referer` y cabeceras personalizadas (`internal/transport/transport.go`, `crossOriginSafeHeaders`).
- `internal/app/validator.go` aplica `headersFor` para entregar cabeceras propias del canal solo a su origen (`internal/app/validator.go:1178`). Las pruebas entre orígenes están en `internal/e2e/crossorigin_test.go` (`TestCrossOriginHLSVariantAndSegmentsStripCredentials`, `TestCrossOriginExtXMapStripsCredentials`, `TestCrossOriginDASHInitAndSegmentsStripCredentials`, `TestCrossOriginRedirectStripsCredentials`).
- Los límites de bytes son configurables (`config.Limits`: `manifest_bytes`, `segment_bytes`, `channel_bytes`, `max_entries`, `sniff_bytes`, `probe_output_bytes`, `probe_prefix_bytes`, `direct_min_sample_bytes`, `max_manifest_segments`, `internal/config/config.go:86-106`).
- `internal/transport` expone además `GetDetailed`, ampliación aditiva para que los proveedores respeten `Retry-After`/`X-RateLimit` sin reinterpretar errores.

### 2.3 Validación L0–L5 y clasificación

- El contrato define niveles `LevelNone`…`LevelAdvance` (`none, transport, http, structure, resources, probe, advance`; `internal/contract/contract.go:18-30`) y nueve estados `State` (`functional`, `functional_with_warnings`, `unstable`, `unavailable`, `auth_error`, `format_error`, `network_error`, `incompatible`, `indeterminate`; `internal/contract/contract.go:268-280`).
- `internal/app/validator.go:116` `validate` ejecuta la escalera; `inspect` (línea 145) decide el tipo de recurso; `inspectMaster` (224), `inspectMedia` (280), `inspectDASH` (327) e `inspectDirect` (409) recorren manifiestos y streams.
- **L4** usa `ffprobe` únicamente sobre un archivo local escrito por nuestro transporte: `internal/media/probe.go` rechaza cualquier entrada con esquema (`probe.remote_input_rejected`, líneas 170 y 184) y el archivo se inspecciona por contenido antes del proceso, con `-protocol_whitelist file` (README §19.3). `ProbeRequest` solo admite archivo local (`internal/contract/contract.go:356`).
- **L5** mide avance real de tiempo de media con el lector propio (`internal/media/advance.go:21` `NewAdvanceReader`, `internal/app/validator.go:792` `l5Segments`, `843` `l5Bytes`, `855` `measureBytes`). La revalidación de estabilidad de la misma corrida re-pide manifiesto y segmentos y vuelve a medir L5; un fallo de recursos en la segunda ventana deriva en `unstable` (`internal/app/validator.go:896` `revalidate`, `943` `revalidateManifest`).
- La clasificación es responsabilidad única de `internal/classify/classify.go:36` `Policy.Classify` (precedencia de estados, reglas 1–9) y la exportación de `Policy.Export` (línea 99). Las advertencias de clase `playback` degradan; las de clase `metadata` no cambian el estado (`HasPlaybackWarning`, línea 131; `WarningClass`, `internal/contract/contract.go:216`).

### 2.4 Orquestación, journal y salida

- `internal/app/app.go:66` `Run` construye el transporte, carga cada fuente, incorpora canales ya descubiertos (`Options.Channels`), crea el journal, carga opcionalmente una guía EPG, ejecuta la validación concurrente con `internal/jobs` y clasifica cada veredicto.
- La concurrencia y contención viven en `internal/jobs`: `workers` (default 8), `per_host` (default 2), `media_procs` (default 2), cola 32 y `stall_timeout` 15 s (`internal/config/config.go:147-181`; `internal/jobs/jobs.go`).
- **Deduplicación actual:** dentro de la corrida se construye la clave `URL + "\x00" + headersKey + "\x00" + tvgID`; un duplicado exacto recibe `meta.duplicate_url` y se omite de la exportación, y un nombre repetido recibe `meta.duplicate_name` sin cambiar su estado (`internal/app/app.go:201-227`; `internal/app/app.go:388` `addMetadataWarnings`).
- **EPG actual:** `findEPG` localiza el argumento `--epg` (`internal/app/app.go:153,345`); `epg.Parse` carga un índice (`Guide`) y `addMetadataWarnings` agrega `meta.no_epg_match` solo cuando la guía se leyó y parseó correctamente (`internal/app/app.go:152-164,396`). Un error de guía se informa y no se propaga como advertencia engañosa.
- **Journal:** `internal/journal/journal.go:55` `New` crea `run-<UTC>-<hex>` bajo `journal.dir` (default `runs`) con permisos 0700/0600, escribe `run.json`, `events.jsonl` y, si `journal.state` está activo, `state.jsonl`; `Close` (línea 181) escribe `summary.json` y rota corridas con `journal.keep_runs` (default 5). Los datos son redactados (`redactedConfig`, `redactURLText`, `redactArgs`; líneas 273-340). El identificador de corrida usa `atomicfile.RandomHex`, que propaga errores de `crypto/rand` (`internal/atomicfile/atomicfile.go:117`).
- **Salida:** `internal/m3u/m3u.go:335` `Writer.Write` preserva `#EXTINF` y directivas de la entrada (`#EXTVLCOPT`, `#EXTHTTP`, `#EXTGRP`), omite entradas no exportables (`HasUnsupported`, línea 298), mantiene la URL efectiva de la entrada y ordena por `Seq`. `internal/app/app.go:286` `publish` usa `atomicfile.PublishContext` con escritura temporal, verificación independiente con `m3u.Verify` (línea 291) y `rename` atómico. `Report.Published`/`Cancelled` distinguen la cancelación antes o después del rename (README §19.3).

### 2.5 Motor de descubrimiento

- El paquete `internal/discovery` declara siete ejes de estado independientes (`AxisCandidateAdmission`, `AxisCrawlTask`, `AxisCatalogExtraction`, `AxisChannelIdentify`, `AxisExport`, `AxisSourceProcessing`; `internal/discovery/discovery.go:8-16`) y no redeclara `contract.State`. `SourceProcessingState` es derivado (`ProjectB`) y no se persiste.
- `Run` (`internal/discovery/run.go:224`) orquesta la corrida: proveedores ordenados, alta de directorio `<state_dir>/<run_id>`, `run.json` con `RunConfig` y semilla de backoff, apertura de frontier y procedencia, crawler acotado, consultas y BFS.
- **Proveedores:** el registro de capacidades (`internal/discovery/registry.go`, `BuildAll`/`Build`) es la
  única autoridad del universo de adaptadores. En v0.5.0 se registran seis: `github`, `gitlab`
  y `hn` (búsqueda/API pública), `iptvindex` (índice público canónico `iptv-org`) y `webindex`/`websearch`
  (requieren `discovery.web_indexes` o `discovery.web_search_url` y quedan `configuration_required` si
  faltan). `discovery.providers` es solo una acotación opcional; no hay lista fija por defecto. Cada
  adaptador declara disponibilidad (`ready`, `ready_with_configuration`, `configuration_required`,
  `credentials_required`, `temporarily_unavailable`, `unsupported`), requisitos, capacidades y métricas
  físicas (`downloads`, `processed_documents`). El run publica ocho métricas separadas y `WebIndex` deduplica
  descarga/extracción por URL de índice. El motor de consultas es determinista y configurable por
  `discovery.seeds` (`internal/config/discovery.go`, `internal/discovery/queries.go`, `webindex.go`,
  `capability_test.go`).
- **Frontier:** `internal/discovery/frontier.go` implementa un almacén append-only en `frontier.jsonl` con snapshot `frontier.snapshot.json`, snapshot previo y compactación, `ConfigDigest` (línea 75), `TaskID` determinista (línea 113), `OpenFrontier` (190), `Enqueue` (544), `Compact` (429), `replayLog` (452) y recuperación (516). Persiste `task_id`, estado G (`CrawlState`), profundidad, intentos, motivo, huella y forma redactada de la URL; no escribe URLs completas en los artefactos de discovery (D6).
- **Procedencia:** `internal/discovery/provenance.go` mantiene `provenance.jsonl` (línea 18) con `ProvenanceRecord` (123), `ReferenceEdge` (236), `CheckLineage` (269), `ChannelKey` (283), `BodyFingerprint` (288), apertura/replay (341, 380), `MarkExported` con requisito de rename confirmado (502, `ErrExportBeforeCommit`). Los límites de evidencia acotada están en las líneas 21-24.
- **Ingesta y extracción:** `internal/discovery/crawler.go` (518 líneas), `robots.go` (179), `extract.go`, `ingest.go` (86), `repository.go` (expansión de árbol de repositorio) y `provider.go`/`providerretry.go`. Los documentos extraen referencias y canales; las fuentes se proyectan al mismo validador (`app.Run`, `Options.Channels`).
- **Reanudación:** `--resume <run_id>` reabre la corrida, valida el `ConfigDigest` contra la configuración relevante y reutiliza la semilla de backoff; como no se persisten URLs completas, recomputa `task_id` a partir de las semillas reconsultadas (`internal/discovery/run.go`, `internal/discovery/frontier.go:264-337`; README §14 Fase 2 bis).
- **Informes:** `writeReport` publica `report.json` de forma atómica (`internal/discovery/run.go:1296-1316`); `RunReport` incluye proveedores, consultas, candidatos, documentos, fuentes, presupuesto y totales (`internal/discovery/run.go:96-209`). `--dry-run` no toca red ni disco (`planDryRun`, `internal/discovery/run.go:548`).
- **Persistencia de discovery:** `<state_dir>/<run_id>/` con `run.json`, `frontier.jsonl`, `frontier.snapshot.json`, `frontier.snapshot.prev.json`, `provenance.jsonl` y `report.json`; `state_dir` por defecto `discovery-runs` (`internal/config/discovery.go:16`).

### 2.6 EPG actual

- `internal/epg/epg.go:16` `Guide` tiene `ChannelIDs` y `Programmes map[string]int` (contadores por id de canal). `epg.Parse` (línea 23) es un decodificador XML en flujo que exige raíz `<tv>`, cuenta canales y programas y aplica `maxEntries`; rechaza guía vacía o truncada con clases de formato (`xml.empty`, `xml.root`, `xml.truncated`).
- No hay modelo de programas, horarios, títulos, iconos ni persistencia. La única integración es la advertencia `meta.no_epg_match` en `addMetadataWarnings` (`internal/app/app.go:388-414`).
- XMLTV está clasificado como guía auxiliar separada y nunca como lista de canales (`SPEC.md` §15; README §11).

### 2.7 Configuración y CLI

- `internal/config/config.go:41` `Config` agrupa `detect`, `transport`, `retry`, `jobs`, `limits`, `validate`, `export`, `journal`, `ffprobe` y `discovery`. Es un esquema JSON cerrado con defaults (`Default()`, línea 147) y validación (`Validate()`, línea 248) que reporta secciones, clave, valor y rango (`ConfigError`, línea 202). Precedencia declarada: CLI > archivo > defaults (`internal/cli/cli.go` encabezado).
- `discovery.*` se valida aparte (`internal/config/discovery.go:113`) y puede superponerse por entorno con `ApplyDiscoveryEnv` (`internal/config/discovery.go:235`).
- Códigos de salida del contrato: `ExitOK=0`, `ExitNoArtifact=1`, `ExitUsage=2`, `ExitCancelled=3` (`internal/cli/cli.go:24-29`).
- La advertencia oficial de responsabilidad del usuario está en `internal/cli/notice.go` (`NoticeResponsibility`) y en la ayuda de la CLI y el README; la exportación no requiere declaración manual de derechos (README §14 Fase 5).

### 2.8 Persistencia actual (inventario)

| Almacén | Ubicación | Formato | Autoridad | Retención |
|---|---|---|---|---|
| Journal de validación | `journal.dir` (default `runs/run-.../`) | `run.json`, `events.jsonl`, `state.jsonl` opcional, `summary.json` | `internal/journal` | `journal.keep_runs` (default 5) |
| Salida M3U | `export.output` / `--output` | M3U extendido UTF-8, publicación atómica | `internal/m3u` + `internal/atomicfile` | Última publicación por ruta |
| Estado de descubrimiento | `discovery.state_dir/<run_id>/` (default `discovery-runs`) | `run.json`, `frontier.jsonl`, snapshots, `provenance.jsonl` | `internal/discovery` | Sin rotación automática observada |
| Informe de descubrimiento | mismo directorio | `report.json` atómico | `internal/discovery` | Sin rotación automática observada |

No se encontró ningún uso de SQLite ni de otro motor de base de datos en `go.mod`, `internal/` o `cmd/` (verificado por búsqueda). Todo el estado persistente es JSON/JSONL versionado por campo `version` en cada artefacto (`frontierVersion=1`, `runFileVersion=1`, `reportVersion=1`).

### 2.9 Pruebas y CI observados

- `go list ./...` enumera 23 paquetes; 22 tienen pruebas y `cmd/iptvscan` no tiene archivos de prueba. Se contaron 435 funciones `Test` en 56 archivos `*_test.go` (`internal/app` 35, `internal/discovery` 144, `internal/e2e` 30, `internal/transport` 26, `internal/cli` 23, `internal/atomicfile` 21, `internal/m3u` 16, `internal/adapters/dash` 15, `internal/urlutil` 14, `internal/adapters/hls` 13, `internal/media` 12, `internal/config`/`internal/detect`/`internal/source` 11 cada uno, `internal/contract` 10, `internal/classify` 9, `internal/apperr` 8, `internal/epg`/`internal/jobs` 6, `internal/journal` 5, `internal/adapters/xtream` 5, `internal/adapters/w3u` 4).
- Los E2E usan `httptest` propios y medios generados con `ffmpeg` en `t.TempDir()` (`internal/e2e/`), incluyendo flujos A/B/C/D/E/F/G, escalera de fallos, seguridad, cancelación, atomicidad y matriz D5 (`d5_test.go`).
- El CI de carreras está en `.github/workflows/race.yml` con `CGO_ENABLED=1 go test -race ./... -count=1`; localmente `make race` está bloqueado en `android/arm64` según README §19.3 y `docs/operatividad/bloqueo-race-arm64.md`.
- Comandos documentados (`README.md` §19.1): `make build`, `make test`, `make lint`, `make cover`, `make race`; compilación con `CGO_ENABLED=0`.

---

## 3. Inventario de módulos

| Paquete / artefacto | Responsabilidad verificada | Símbolos clave | Estado |
|---|---|---|---|
| `cmd/iptvscan` | Punto de entrada del binario | `main` delega en `cli.Run` | Implementado; sin tests propios |
| `internal/cli` | Parseo de subcomandos, flags, precedencia, aviso legal | `Run`, `runScan`, `runXtream`, `runDiscoverWith`, `NoticeResponsibility` | Implementado |
| `internal/config` | Esquema cerrado, defaults, validación, entorno de discovery | `Config`, `Default`, `Validate`, `Discovery`, `ApplyDiscoveryEnv` | Implementado |
| `internal/contract` | Niveles, tipos, estados, advertencias, errores, interfaces, redacción, huellas | `State`, `Level`, `Warning`, `Verdict`, `Advance`, `Redact`, `Fingerprint` | Implementado; autoridad de estado de validación |
| `internal/source` | Carga local/URL/Xtream, límites y estado de fuente | `Load`, `decode`, `loadXtream`, `source.State` | Implementado |
| `internal/detect` | Detección por contenido y cabeceras | `Detect`, `HasW3USignature`, `isXMLTVRoot` | Implementado |
| `internal/transport` | HTTP/TLS con guarda SSRF y redirecciones controladas | `Fetcher`, `Get`, `GetDetailed`, `guardedDial`, `sanitizeAcrossOrigin` | Implementado |
| `internal/urlutil` | Esquema, origen, guarda de IPs | `CheckScheme`, `SameOrigin`, `Guard` | Implementado |
| `internal/adapters/hls` | Parseo de manifiestos HLS y segmentos | parseo maestro/media, variantes, `EXT-X-MAP` | Implementado |
| `internal/adapters/dash` | Parseo de MPD DASH | manifiestos e init/media | Implementado |
| `internal/adapters/xtream` | Catálogo Xtream autenticado | cliente de portal | Implementado |
| `internal/adapters/w3u` | Rechazo explícito de W3U | firma y motivo no soportado | Implementado como rechazo; sin adaptador de extracción |
| `internal/m3u` | Parser/escritor/verificador M3U extendido | `Parse`, `Writer.Write`, `Verify`, `HasUnsupported` | Implementado |
| `internal/media` | L4 (`ffprobe` local) y L5 (avance propio) | `ProbeRequest`, `NewAdvanceReader`, lectura de timestamps | Implementado |
| `internal/app` | Orquestación de validación, dedupe de corrida, journal, publicación | `Run`, `publish`, `validator`, `findEPG`, `addMetadataWarnings` | Implementado |
| `internal/classify` | Precedencia única de estados y matriz D5 | `Policy.Classify`, `Policy.Export`, `HasPlaybackWarning` | Implementado |
| `internal/jobs` | Workers, límite por host, watchdog de estancamiento, semáforo de media | `New`, `Run` | Implementado |
| `internal/journal` | Journal de corrida redactado y rotación | `New`, `Verdict`, `Close`, `redact*` | Implementado |
| `internal/atomicfile` | Publicación atómica temp → verificación → rename; azar criptográfico | `Publish`, `PublishContext`, `RandomHex` | Implementado |
| `internal/apperr` | Mapeo a errores tipados del contrato | `New`, `FromNet`, `FromStatus`, `Wrap` | Implementado |
| `internal/discovery` | Motor de descubrimiento: proveedores, consultas, crawler, BFS, frontier, procedencia, extracción, informes | `Run`, `OpenFrontier`, `OpenProvenance`, `Crawl`, `ProjectB` | Implementado y validado con corridas reales (README §14 Fase 4) |
| `internal/epg` | Parser XMLTV en flujo y conteo de canales/programas | `Guide`, `Parse` | Implementado como índice mínimo; sin almacenamiento |
| `internal/e2e` | Pruebas de extremo a extremo locales | `flows_test.go`, `flows2_test.go`, `crossorigin_test.go`, `d5_test.go`, `autonomous_test.go` | Implementado |
| **Persistencia SQLite / catálogo** | **Inexistente** | — | **Falta** |
| **Health Monitor** | **Inexistente** | — | **Falta** |
| **EPG con programas y almacenamiento** | **Inexistente** (solo índice en memoria por corrida) | — | **Falta** |
| **Planificador de exportación** | **Inexistente** (solo política D5 + orden `Seq`) | — | **Falta** |

---

## 4. Diagrama actual

```text
                         +-------------------------------+
  --input / --epg  --->  | internal/cli (scan/xtream)    |
  --host/user/pass --->  | internal/cli (discover)        |
                         +---------------+---------------+
                                         |
              +--------------------------+---------------------------+
              |                                                      |
              v                                                      v
   +---------------------+                              +-----------------------------+
   | internal/source     |  URLs, M3U, Xtream           | internal/discovery          |
   | + detect + parsers  |                              | providers github/gitlab     |
   +----------+----------+                              | queries, crawler+robots     |
              |                                         | BFS + frontier + provenance |
              | my channels                              | extract + ingest            |
              |                                         +--------------+--------------+
              |                                                        |
              |                         discovery state dir            |
              |                         <state_dir>/<run_id>/           |
              |                           run.json, frontier.jsonl,    |
              |                           frontier.snapshot*.json,      |
              |                           provenance.jsonl, report.json |
              |                                                        |
              +-------------------------+------------------------------+
                                        |
                                        v  (channels discovered enter as Options.Channels)
                         +-------------------------------+
                         | internal/app.Run              |
   --epg ---------------> | findEPG -> epg.Parse(Guide)   |
   (metadata only)       | metadata warnings             |
                         +---------------+---------------+
                                         |
                                         v
                         +-------------------------------+
                         | internal/app/validator        |
                         | L0 transport -> L1 HTTP       |
                         | L2 structure -> L3 resources  |
                         | L4 ffprobe(local file)        |
                         | L5 own advance parser         |
                         | internal/transport SSRF       |
                         | internal/media / adapters     |
                         +---------------+---------------+
                                         |
                                         v
                         +-------------------------------+
                         | internal/classify.Policy      |
                         | 9 states + warning classes    |
                         | D5 export matrix              |
                         +-------+---------------+-------+
                                 |               |
               journal (JSONL)   v               v   exportable channels
        runs/run-.../run.json  +--------+      +-----------------------+
        events.jsonl           |journal |      | internal/m3u.Writer   |
        state.jsonl (opt)      +--------+      | + m3u.Verify          |
        summary.json                           +-----------+-----------+
                                                           v
                                               atomicfile.PublishContext
                                               temp -> verify -> rename
                                               ListaIPTV.m3u (D5 only)
```

**Observaciones verificables del diagrama:**

- La salida M3U es el único artefacto con URL completas; journal, frontier y procedencia guardan huellas y formas redactadas (D6).
- El flujo de descubrimiento y el flujo de validación comparten el validador, pero sus estados y almacenes son independientes (`internal/discovery` usa ejes propios; `contract.State` sigue siendo la autoridad de validación).
- La guía XMLTV es una entrada auxiliar sin persistencia.
- No existe un nodo de consulta histórica, ni de monitoreo entre corridas, ni de planificación de exportación.

---

## 5. Problemas y limitaciones verificados

1. **Ausencia de catálogo persistente consultable.** El resultado validado de un canal solo vive en el journal de la corrida (`events.jsonl`/`state.jsonl`) y en resúmenes; no hay una entidad de canal consultable entre corridas (`internal/journal/journal.go`, `internal/app/app.go`). El README §17 menciona un catálogo consolidado/informe de validación como salida auxiliar evaluada, pero no hay implementación verificada de catálogo persistente.
2. **La persistencia de discovery no es un catálogo de canales.** `frontier.jsonl` y `provenance.jsonl` modelan tareas de rastreo y linaje (`internal/discovery/frontier.go`, `internal/discovery/provenance.go`); no almacenan el catálogo completo de canales ni su último estado de validación. La procedencia está orientada a linaje y exportación (`MarkExported`), no a consulta histórica por canal.
3. **Deduplicación solo intrarun y exacta.** La clave `URL + headers + tvg-id` se calcula en `app.Run` (`internal/app/app.go:201-227`). Un mismo canal con URL distinta, una variante de cabeceras o una referencia entre corridas no se reconoce como el mismo canal; tampoco hay jerarquía de identidad (por ejemplo, fingerprint de URL normalizada, `tvg-id`, nombre) fuera de lo que provee `discovery.ChannelKey` para discovery (`internal/discovery/provenance.go:283`).
4. **Sin historial longitudinal de salud.** La revalidación de estabilidad existe solo dentro de la ventana de la misma corrida (`internal/app/validator.go:896-1060`, `stability_window` 10 s por defecto. `internal/config/config.go:115-127`). No hay registro de disponibilidad por franja, caídas consecutivas, latencia ni cambios de estado a lo largo del tiempo.
5. **EPG limitado a advertencia de metadatos.** `epg.Guide` solo guarda ids y conteos (`internal/epg/epg.go:16-20`); no hay títulos, horarios, categorías, programas ni persistencia. Un canal con `tvg-id` ausente en la guía recibe `meta.no_epg_match`; no se puede consultar ni exportar programación.
6. **La exportación no es selectiva ni trazable más allá de D5.** `Policy.Export` es una matriz booleana por estado (`internal/classify/classify.go:99-108`) y el escritor emite en orden de `Seq` (`internal/m3u/m3u.go:335`). No hay priorización por salud, frescura, completitud de metadatos ni generación de un manifiesto de exportación que explique por qué se incluyó o excluyó cada canal.
7. **Los almacenes JSONL crecen sin compactación global.** El frontier tiene snapshot y compactación (`internal/discovery/frontier.go:429`); la procedencia es append-only con replay completo (`internal/discovery/provenance.go:380`), y el journal por corrida no tiene índice. Repetir corridas deja directorios `run-*` y `<run_id>/` con crecimiento no acotado más allá de `keep_runs` del journal y sin rotación visible en discovery.
8. **Consultas históricas costosas o imposibles.** Responder “¿qué canales funcionales vimos ayer y siguen activos hoy?” exigiría escanear todos los `events.jsonl`/`state.jsonl` y `report.json`; no hay índice por canal, estado ni tiempo (`internal/journal/journal.go`, `internal/discovery/run.go`).
9. **Tensión D6 con una exportación basada en catálogo.** D6 prohíbe persistir URLs completas en el historial de corridas; el journal y la procedencia guardan huellas y formas redactadas (`internal/journal/journal.go:273-340`, `internal/discovery/frontier.go:143-151`, `internal/discovery/provenance.go:123-145`). Un catálogo que luego genere M3U necesita la URL completa de reproducción. Cualquier diseño debe decidir si la URL completa vive solo en un almacén de trabajo con política propia (por ejemplo, equivalente a la salida M3U) o si la exportación siempre se recalcula desde fuentes; esta es la decisión pendiente más importante (§20).
10. **Acoplamiento de la importación a formatos de archivo.** El único camino de lectura de resultados es el journal/`report.json`; no existen versiones de esquema de catálogo ni migraciones. Los artefactos tienen `version` local, pero no un contrato de datos de consulta.
11. **Memoria acotada pero creciente por corrida.** `app.Run` acumula `all []contract.Channel` y `verdicts []contract.Verdict` antes de clasificar (`internal/app/app.go:66-280`), y discovery acumula slices en `RunReport` (`internal/discovery/run.go:186-207`). Es proporcional al tamaño de la corrida y aceptable con los topes actuales (`limits.max_entries` 200000; `discovery.max_channels` 50), pero limita corridas masivas y debe considerarse en el diseño de lotes.
12. **Ausencia de observabilidad estructurada de consulta.** Solo hay `report.json` de discovery y `summary.json`/`run.json` de journal; no hay estadísticas agregadas por canal/estado/tiempo ni un comando de consulta (`internal/cli`, `internal/journal`).

---

## 6. Arquitectura objetivo

### 6.1 Principios rectores

1. **Preservar lo que funciona.** L0–L5, los nueve estados, la precedencia de `classify`, los adaptadores, la guarda SSRF, el motor de descubrimiento, la publicación atómica y el contrato M3U se mantienen sin regresiones. Toda capacidad nueva se construye como capa aditiva.
2. **Independencia del proyecto.** Sin dependencias de CoperNicoTV, reproductores o servicios externos; sin API pública ni UI web. La CLI es la única interfaz operativa (`SPEC.md` §16, §25; `AGENTS.md`).
3. **Separación de dominios.** Validación (`contract.State`), salud (`HealthState` propio), EPG (guía y programas) y exportación (política y planificación) son dominios distintos con contratos explícitos. La salud y el EPG nunca redefinen el estado de validación.
4. **SQLite como índice consultable, no como fuente de verdad.** Los JSONL existentes (journal, frontier, provenance, report) siguen siendo el registro de evidencia; la base SQLite es una proyección reconstruible. Su pérdida no debe perder evidencia.
5. **Seguridad por defecto.** La guarda SSRF, la sanitización entre orígenes, el `ffprobe` local sin red, las rutas locales permitidas, los permisos restrictivos y la redacción D6 se conservan en todas las rutas nuevas. Ninguna capacidad nueva abre acceso de red no previsto.
6. **Bajo consumo.** Diseño compatible con Ubuntu/aarch64 en Termux/PRoot, 8 núcleos, memoria con swap y almacenamiento reducido: lecturas en flujo, escrituras por lotes, índices acotados, retención configurable y verificaciones de salud de costo acotado.
7. **Trazabilidad.** Cada canal exportado debe poder rastrearse a observaciones de validación, procedencia y decisión de política; las decisiones explicables preceden a cualquier ranking.

### 6.2 Dominios y flujo objetivo

- **Dominio de ingesta/descubrimiento (existente):** produce fuentes, documentos y canales con procedencia (`internal/source`, `internal/discovery`).
- **Dominio de validación (existente):** produce `contract.Verdict` con evidencia y estado (`internal/app/validator`, `internal/classify`).
- **Dominio de catálogo (nuevo):** `internal/catalog` proyecta canales y veredictos a un índice SQLite reconstruible; ofrece consultas de solo lectura y un importador idempotente de artefactos JSONL.
- **Dominio de salud (nuevo):** `internal/health` ejecuta revalidaciones acotadas usando el validador existente y registra observaciones longitudinales en SQLite. No introduce un bucle residente obligatorio: se invoca desde CLI (`iptvscan health ...`) o por el programador del sistema operativo.
- **Dominio EPG (extensión de `internal/epg`):** amplía el parser XMLTV a un modelo de programas y añade un almacén SQLite (`internal/epg/store` o equivalente) con coincidencia por `tvg-id`/metadatos.
- **Dominio de exportación (extensión de `internal/classify` y `internal/m3u`):** un planificador (`internal/exportplan` o equivalente) consulta catálogo, salud y EPG, aplica D5/L5 y produce una lista ordenada con manifiesto de trazabilidad; la escritura y la publicación atómica siguen en `internal/m3u` y `internal/atomicfile`.

### 6.3 Decisiones de diseño propuestas

- **Almacén único de consulta:** una base SQLite en un directorio de estado configurable (por ejemplo `storage.path`, default propuesto `catalog/scanneriptv.db` o equivalente; nombre a decidir). Debe poder reconstruirse por completo desde los JSONL y otras fuentes.
- **Escritura transaccional por lotes:** la proyección de una corrida se aplica en una transacción; la importación de artefactos existentes es idempotente por identificadores estables (run id, task id, fingerprint, channel key).
- **Repositorio de acceso encapsulado:** las consultas SQL viven en `internal/catalog` y no se filtran a `contract`, validador, CLI ni M3U. Los paquetes nuevos dependen de `contract`/`config`, no de detalles de SQL.
- **Motor SQLite:** [DECISIÓN PENDIENTE] elegir el driver. La restricción verificable es que la compilación del proyecto usa `CGO_ENABLED=0` (README §19.1; `.github/workflows/race.yml` usa `CGO_ENABLED=1` solo para pruebas de carrera). Un driver puro Go (por ejemplo `modernc.org/sqlite`) evita CGO pero introduce una dependencia nueva; un driver con CGO exigiría revisar el modo de compilación. Cualquiera de las dos opciones requiere aprobación explícita por la política de dependencias.
- **Sin servidor ni daemon:** el índice se abre en modo archivo por cada invocación de CLI. La concurrencia se resuelve con una única escritura por proceso, `busy_timeout` y transacciones cortas.
- **Puerto de dominio para la salud:** el Health Monitor invoca la interfaz de validación existente (o una fachada delgada sobre `app`/`validator`) y no reimplementa L0–L5 ni la clasificación.

---

## 7. Diagrama propuesto

```text
        +-------------------------------------------------------------+
        |                     CLI (única interfaz)                    |
        |  scan | xtream | discover | catalog | health | epg | export  |
        +------+----------+----------+--------+---------+-----+-------+
               |          |          |        |         |     |
               |          |          |        |         |     |
  (existentes) v          v          |        |         |     |
  +----------------+  +--------------+     |         |     |
  | source /       |  | discovery    |     |         |     |
  | detect /       |  | providers,   |     |         |     |
  | adapters       |  | frontier,    |     |         |     |
  +-------+--------+  | provenance   |     |         |     |
          |           +------+-------+     |         |     |
          | channels         | channels    |         |     |
          +--------+---------+             |         |     |
                   v                       |         |     |
          +------------------+             |         |     |
          | validator L0-L5  |<------------+---------+     |
          | (existente)      |   revalidación acotada        |
          | transport SSRF   |                               |
          +--------+---------+                               |
                   | Verdict                                 |
                   v                                         |
          +---------------------------+                      |
          | classify.Policy (D5)      |                      |
          +--------+------------------+                      |
                   |                                         |
                   v                                         |
          +---------------------------+                      |
          | catalog projection        |  (SQLite índice      |
          | internal/catalog (nuevo)  |   reconstruible)     |
          +----+------+------+--------+                      |
               ^      ^      ^                               |
               |      |      +----------------+              |
               |      |                       |              |
               |      |        +--------------+--------------+
               |      |        | EPG/XMLTV store (nuevo)      |
               |      |        | internal/epg + store         |
               |      |        +--------------+--------------+
               |      |                       |
               |      +-------------+         |
               |                    |         |
               |            +-------v---------v-------+
               |            | Health Monitor (nuevo)   |
               |            | observaciones en SQLite   |
               |            | reusa validador y límites |
               |            +-------------+-------------+
               |                          |
               |                          v
               |            +-------------------------------+
               +----------->| export planner (nuevo)       |
                            | catálogo + salud + EPG + D5   |
                            | manifiesto de trazabilidad    |
                            +---------------+---------------+
                                            v
                            +-------------------------------+
                            | m3u.Writer + m3u.Verify       |
                            | atomicfile.PublishContext     |
                            +---------------+---------------+
                                            v
                                   ListaIPTV.m3u + manifiesto

  Evidencia primaria (sin cambios):
    journal/run-.../{run.json,events.jsonl,state.jsonl,summary.json}
    <state_dir>/<run_id>/{run.json,frontier*.json*,provenance.jsonl,report.json}
```

**Notas del diagrama propuesto:**

- Las flechas de lectura del planificador hacia catálogo, salud y EPG son de solo lectura; la escritura de la exportación sigue siendo atómica y separada del índice.
- La base SQLite es un nodo de proyección, no el origen de la evidencia. Si se elimina o corrompe, se reconstruye desde los JSONL y las fuentes.
- El Health Monitor no es un servicio residente: se ejecuta como comando acotado o desde el planificador externo del sistema operativo.

---

## 8. Modelo de datos conceptual

### 8.1 Entidades propuestas

| Entidad | Campos mínimos propuestos | Clave / identidad | Notas de origen |
|---|---|---|---|
| `Source` | id, kind, etiqueta, origen (URL redactada/ruta), estado de carga | `source_id` | Deriva de `source.Result` y `contract.SourceID` (`internal/contract/contract.go:92`, `internal/source/source.go:45`) |
| `DiscoveryRun` | run_id, timestamps, configuración relevante, digests, totales | `run_id` | Deriva de `discovery.RunReport` y `run.json` (`internal/discovery/run.go:186`, `frontier.go:272`) |
| `CrawlTask` | task_id, estado G, profundidad, intentos, motivo, fingerprint, redacted | `task_id` | Deriva de `frontier.jsonl`; no copia URLs completas (`frontier.go:124-151`) |
| `ProvenanceRecord` | id, sujeto, fingerprint, evidencia acotada, veredicto, timestamps | id / sujeto+clave | Deriva de `provenance.jsonl` (`provenance.go:123-165`) |
| `ReferenceEdge` | parent_id, child_url/redacted/fingerprint, regla | parent+child+regla | Deriva de `provenance.go:236`; `CheckLineage` debe seguir validando importación |
| `Channel` | channel_id estable, nombre, `tvg-id`, grupo, logo, metadatos, `seq` de origen, directivas | fingerprint/clave de identidad (ver §8.2) | Proyección de `contract.Channel` (`internal/contract/contract.go:157`) |
| `ChannelEndpoint` | channel_id, URL de reproducción o referencia, cabeceras redactadas/hash, formato detectado, origen | channel_id + variante | Tensión D6 si se persiste URL completa; ver §10.4 y §20 |
| `ValidationObservation` | id, channel_id, run_id, timestamp, estado, nivel máximo, advertencias, evidencia resumida, error | id; índice por channel+timestamp | Deriva de `contract.Verdict` (`internal/contract/contract.go:298`) |
| `HealthCheck` | id, channel_id, timestamp, resultado, estado observado, latencia, avance, intentos, causa | id; índice por channel+timestamp | Nuevo; no reemplaza `ValidationObservation` |
| `EPGChannel` | epg_channel_id, display_name, icon | id | Nuevo, derivado de XMLTV |
| `EPGProgramme` | epg_channel_id, start, stop, título, categoría, descripción acotada | id + start | Nuevo |
| `EPGMatch` | channel_id, epg_channel_id, método, confianza, timestamp | channel_id + epg_channel_id | Nuevo |
| `ExportManifest` | export_id, timestamp, filtros, política, lista de channel_id incluidos/excluidos y motivo | export_id | Nuevo; trazabilidad de la exportación |

### 8.2 Identidad y deduplicación conceptual

[PROPUESTA]

- **Huella criptográfica de URL cruda:** `contract.Fingerprint(raw)` (`internal/contract/contract.go:578`) como identificador estable de la URL exacta. Ya se usa en el journal y en discovery.
- **Clave de canal de discovery:** `discovery.ChannelKey(rawURL, headers, tvgID)` (`internal/discovery/provenance.go:283`) como candidata a clave de identidad entre capas, porque ya combina URL, cabeceras y `tvg-id`.
- **Jerarquía de identidad propuesta:** (1) misma clave de canal exacta; (2) misma huella de URL con distinto `tvg-id`/metadatos → candidato a duplicado metadato; (3) mismo `tvg-id` con distinta URL → candidato a variante (no fusionar automáticamente sin evidencia). La fusión automática entre corridas debe ser conservadora y explícita; el detalle fino queda como decisión pendiente (§20).
- **No borrar procedencia:** la consolidación o deduplicación nunca elimina registros de procedencia (`SPEC.md` §14).

### 8.3 Invariantes del modelo

- Todas las tablas tienen `created_at`/`updated_at` en UTC y `schema_version`/`user_version` controlada por migraciones.
- Los identificadores derivados de entradas no confiables se validan y acotan; la evidencia textual se limita a los mismos topes de `provenance` (16 entradas, clave 64, valor 512; `internal/discovery/provenance.go:21-24`).
- Las URLs completas no se persisten en el historial de validación ni en la procedencia; si se persisten en el catálogo operativo, deberá hacerse bajo una política explícita, permisos 0600 y fuera de los artefactos D6 (§20).
- Toda importación de procedencia verifica `CheckLineage` para canales con linaje antes de marcarlos como exportables (`internal/discovery/provenance.go:269`).
- Los estados de validación almacenados son `contract.State`; los estados de salud son un enum nuevo (`HealthState`) que nunca se escribe en la columna de estado de validación.

---

## 9. Fronteras de dominio y contratos

| Dominio | Dueño del estado | Qué puede escribir | Qué no puede hacer | Dependencias permitidas |
|---|---|---|---|---|
| Ingesta / discovery | `internal/discovery` (ejes propios) | frontier, provenance, report | no asignar `contract.State` | `contract`, `source`, `detect`, `transport`, `config` |
| Validación | `contract.State` + `classify.Policy` | veredicto en memoria/journal | no abrir red fuera de `transport`; no usar `ffprobe` remoto | `transport`, `media`, adaptadores, `m3u` parser |
| Catálogo | `internal/catalog` (nuevo) | tablas de índice y proyecciones | no convertirse en autoridad de evidencia; no reescribir estado de validación | `contract`, `config`, driver SQLite |
| Salud | `internal/health` (nuevo; `HealthState`) | observaciones de salud | no redefinir D5; no exportar por sí solo; no ejecutar red fuera del validador/transporte | validador existente, `catalog`, `config` |
| EPG | `internal/epg` (extensión; estado propio) | guías, programas, coincidencias | no tratar XMLTV como lista de canales; no alterar estado de validación | `contract`, `catalog`, `config` |
| Exportación | `internal/classify` + `internal/exportplan` (nuevo) | manifiesto y M3U final | no duplicar el escritor M3U; no publicar fuera de `atomicfile`; no ignorar D5/L5 | `catalog`, `health`, `epg`, `m3u`, `atomicfile` |

**Contratos propuestos (mínimos, sin romper los existentes):**

- `Catalog` (lectura/escritura): proyección idempotente de `ValidationObservation`/`Channel`; consultas paginadas por estado, identidad, tiempo.
- `HealthRunner`: ejecuta un lote de verificaciones sobre `channel_id` con presupuesto explícito y devuelve resultados; internamente construye/llama al validador existente.
- `GuideStore`: importa XMLTV en flujo, consulta programas por ventana de tiempo y resuelve coincidencias.
- `ExportPlanner`: recibe una consulta de catálogo y una política, devuelve `[]contract.Channel` ordenados + explicación por canal; el escritor existente sigue siendo la única salida M3U.
- **Regla de dependencia:** `contract` no importa `catalog`, `health` ni `epg`; el validador y el motor de descubrimiento no importan SQLite. La CLI compone las piezas. Esto mantiene testeabilidad y reconstruibilidad.

---

## 10. Estrategia de persistencia / SQLite

### 10.1 Rol de SQLite

[PROPUESTA] SQLite es una **capa de índice y consulta reconstruible**:

- No reemplaza `events.jsonl`, `state.jsonl`, `summary.json`, `report.json`, `frontier.jsonl` ni `provenance.jsonl`.
- No reemplaza al M3U publicado ni a la fuente de evidencia.
- Se puede eliminar y reconstruir importando los JSONL y, para datos que solo viven en fuentes, re-ejecutando discovery/validación según corresponda.
- Su ausencia no rompe `scan`/`xtream`/`discover` existentes.

### 10.2 Esquema propuesto (nivel conceptual)

Tablas principales: `channels`, `channel_endpoints`, `validation_observations`, `health_checks`, `epg_channels`, `epg_programmes`, `epg_matches`, `export_manifests`, `provenance_records`, `provenance_edges`, `crawl_tasks`, `discovery_runs`, `sources`, `schema_migrations`.

- `channels`: `channel_id TEXT PRIMARY KEY`, `name`, `tvg_id`, `group_title`, `logo`, `first_seen`, `last_seen`.
- `channel_endpoints`: `endpoint_id`, `channel_id`, `url` (sujeto a §10.4/§20), `url_fingerprint`, `redacted_url`, `headers_hash`, `format`, `source_id`, `provenance_id`.
- `validation_observations`: `obs_id`, `channel_id`, `run_id`, `observed_at`, `state`, `max_level`, `warning_count`, `error_code`, `evidence_json` acotado.
- `health_checks`: `check_id`, `channel_id`, `checked_at`, `health_state`, `validation_state`, `evidence_summary`, `latency_ms`, `advance_ok`.
- `epg_channels`, `epg_programmes`, `epg_matches`: descritos en §8 y §12.
- `export_manifests`: `export_id`, `created_at`, `policy`, `filters_json`, `output_path`, `entries_json` (channel_id, motivo, estado, observación de referencia).
- Índices: `(state, observed_at)`, `(channel_id, observed_at)`, `(url_fingerprint)`, `(epg_channel_id, start)`, `(tvg_id)`, `(export_id)`.

### 10.3 Configuración, apertura y migraciones

[PROPUESTA]

- Nueva sección de configuración `storage` (nombre pendiente) con `path`, `mode`/`enabled`, `busy_timeout`, `retention`, `page_size`/cuota opcional; defaults documentados y validados por el mismo mecanismo de `config.Validate` (esquema cerrado; no se agregan claves fuera de la sección validada).
- Apertura por invocación con permisos de archivo 0600 y directorio 0700, siguiendo el criterio de `journal` (`internal/journal/journal.go:55-65`).
- Migraciones con `PRAGMA user_version` o tabla `schema_migrations`, transaccionales y probadas sobre base vacía, base en versión previa y base corrupta. La proyección a un esquema desconocido falla de forma explícita.
- Modo de journal de SQLite: a decidir (WAL frente a DELETE) considerando almacenamiento y recuperación en Termux/PRoot. En cualquier caso, `busy_timeout` configurable y transacciones cortas; no se asume concurrencia multiusuario.
- Escrituras por lotes al final de una corrida o durante hitos controlados; nunca se abre una transacción larga durante la validación de red.
- Integridad: `PRAGMA integrity_check` bajo comando o al abrir bajo opción; si falla, se informa y se ofrece reconstrucción desde los JSONL sin bloquear el flujo existente.
- Copia de seguridad: copia del archivo o exportación lógica; la fuente de verdad reconstruible son los JSONL.

### 10.4 Importación de artefactos existentes e idempotencia

[PROPUESTA]

- Importador `catalog import` (nombre a decidir) que lea:
  - journal `run.json`, `events.jsonl`, `state.jsonl` (si existe), `summary.json`;
  - discovery `report.json`, `run.json`, `frontier.jsonl`, `provenance.jsonl`;
  - eventuales manifiestos de exportación.
- Idempotencia por claves naturales: `run_id` + índice/secuencia de evento, `task_id`, id de procedencia, `channel_id` derivado de la clave de identidad. Reprocesar el mismo directorio no duplica filas.
- Validación de versión: los artefactos con `version` desconocida se rechazan de forma explícita y no se importan a medias.
- Línea de integración: al cerrar una corrida (journal/discovery report) se puede invocar la proyección si el almacén está habilitado; si falla, la corrida existente ya publicó su M3U/journal y se informa el error sin corromper la evidencia.

### 10.5 Tensión con D6 (decisión crítica)

La regla verificable actual es que journal, frontier y procedencia **no persisten URLs completas**; solo el M3U exportado y el manifiesto de procedencia usan la URL íntegra en el artefacto de salida (`internal/journal/journal.go:273-340`, `internal/discovery/frontier.go:143-151`, `internal/discovery/provenance.go:123-145`; `README.md` §12). Para que un catálogo pueda exportar M3U sin volver a contactar las fuentes, hay tres opciones:

- **Opción A — Catálogo redactado, exportación por recolección:** el catálogo guarda solo huella y forma redactada; exportar exige re-resolver las URLs desde fuentes o desde el M3U vigente. Máxima compatibilidad con D6, menor autonomía de consulta/exportación.
- **Opción B — Almacén de trabajo con URL completa:** el catálogo operativo guarda la URL completa en una tabla separada, con permisos 0600, fuera de los artefactos de evidencia, tratada como equivalente al artefacto M3U. Requiere una enmienda o interpretación explícita de D6 aprobada por el propietario.
- **Opción C — Híbrida:** store redactado más un archivo/índice local de URLs completas separado y/o cifrado, con política de retención propia.

La elección condiciona el diseño de `channel_endpoints` y la capacidad de la exportación inteligente; se registra como decisión pendiente D-A4 en §20.

---

## 11. Estrategia del Health Monitor

### 11.1 Objetivo

[PROPUESTA] Mantener un historial longitudinal y acotado de disponibilidad y calidad técnica por canal, reutilizando la validación L0–L5 existente, sin cambiar la semántica de los nueve estados ni de D5.

### 11.2 Separación de dominios

- **Validación puntual:** `contract.State` resultante de una corrida (`internal/app/validator.go`, `internal/classify`). No cambia.
- **Salud:** enum nuevo, por ejemplo `HealthState` con valores propuestos `healthy`, `degraded`, `unreachable`, `changed`, `unknown` [DECISIÓN PENDIENTE de nombres/semántica], derivado de observaciones repetidas y de la comparación con el estado previo. La salud nunca se escribe en `contract.State`.
- **Estabilidad intrarun:** `validator.revalidate` y `stability_window` permanecen como están; no sustituyen al monitor.

### 11.3 Ejecución

- El monitor se invoca como comando CLI acotado (por ejemplo `iptvscan health run --limit N --timeout ...`; nombre exacto pendiente) o desde el programador del sistema operativo (cron/systemd de usuario en el entorno del operador). No se propone un daemon residente por las restricciones de Termux/PRoot y consumo.
- Toma canales desde el catálogo SQLite (o, si SQLite está deshabilitado, no aplica) y los valida con el mismo pipeline L0–L5, respetando `jobs.workers`, `jobs.per_host`, `jobs.media_procs`, `stalls`, `transport.*`, límites de bytes y la guarda SSRF.
- Cada lote escribe `health_checks` en una transacción y, opcionalmente, un journal de la corrida con el mismo formato redactado existente. Si el catálogo no está disponible, el comando falla de forma clara (`health: catálogo no disponible`).
- Presupuesto: `--limit`, ventana temporal, máximo de intentos y timeout total; no hay reintentos infinitos. El costo de `ffprobe` (~240 ms, ~30 MB según `AGENTS.md`) exige lotes pequeños y medición previa.

### 11.4 Modelo de evolución y lectura

[PROPUESTA]

- Cada `health_check` guarda timestamp, estado de validación observado, estado de salud derivado, nivel máximo, resumen de evidencia (códigos), latencia y `advance_ok` de L5.
- Derivación propuesta: `healthy` si la última observación supera la política de umbral; `degraded` si hay advertencias de reproducción o fallos intermitentes; `unreachable` si hay N fallos consecutivos de red; `changed` si el estado observado difiere del estado base validado; `unknown` si no hay datos suficientes. Los umbrales (`N` fallos, ventana) son configuración con defaults documentados [DECISIÓN PENDIENTE].
- Consultas: último estado por canal, historial por rango, canales caídos o intermitentes, cambios respecto a la última validación.

### 11.5 Relación con la exportación

- En esta fase la salud **no** modifica el conjunto exportado por defecto. El planificador de Fase 4 podrá usar la salud como criterio solo si el propietario lo aprueba y mediante flags explícitos. La matriz D5/L5 se conserva como condición mínima.

---

## 12. Estrategia de EPG/XMLTV

### 12.1 Base existente

- Se conserva `internal/epg` como parser en flujo (sin cargar la guía completa en memoria) y sus requisitos: raíz `<tv>`, límites `maxEntries`, errores de formato explícitos (`internal/epg/epg.go:23`).
- Se conserva la clasificación de XMLTV como guía auxiliar y la advertencia `meta.no_epg_match` (`internal/app/app.go:388-414`, `internal/app/validator.go:190-193`, `internal/source/source.go:164-165`).
- La guía sigue siendo un archivo separado; nunca se mezcla en el M3U (`SPEC.md` §15, README §11).

### 12.2 Extensión propuesta

1. **Modelo de dominio:** ampliar `epg` con estructuras de guía (`Channel` con id, display-name, icon; `Programme` con channel, start, stop, título, categoría, descripción acotada) y un parser en flujo con topes por programa y por guía (`max_channels`, `max_programmes`, `max_field_bytes`). Los campos de texto se acotan y se escapan al persistir.
2. **Almacén:** tablas `epg_channels`, `epg_programmes`, `epg_matches` en SQLite (§8), con índices por tiempo y por `epg_channel_id`.
3. **Coincidencia:** primero por `tvg-id` exacto; fallback propuesto por nombre normalizado con reglas conservadoras (normalización de mayúsculas/espacios, sin fusiones agresivas), registrando método y confianza en `epg_matches` [DECISIÓN PENDIENTE de reglas].
4. **Integración con advertencias:** mantener `meta.no_epg_match` con la misma semántica; una coincidencia resuelta evita la advertencia. La guía faltante o corrupta se informa sin propagar advertencias falsas (comportamiento actual de `app.Run`).
5. **CLI:** comando propuesto `iptvscan epg import --file <guia.xmltv>` y consultas asociadas (nombre a decidir); también se admite `--epg` en `scan`/`discover` como hoy.
6. **Retención:** purga de programas fuera de la ventana configurada (por ejemplo pasada + N días) y eliminación por guía obsoleta; nunca se infiere disponibilidad de canal desde una ausencia de EPG.

**Restricciones:**

- No añadir dependencias XML: `encoding/xml` de la biblioteca estándar ya se usa (`internal/epg/epg.go`); Go no resuelve entidades externas por defecto y el parser debe seguir rechazando documentos truncados.
- El EPG nunca es fuente de estado de validación ni de exportación por sí solo; solo aporta metadatos y programación.

---

## 13. Estrategia de exportación inteligente

### 13.1 Lo que se conserva

- **Contrato M3U:** `internal/m3u.Writer.Write` y `m3u.Verify` se mantienen; el resultado conserva `#EXTM3U`, `#EXTINF` y directivas por entrada, la URL íntegra byte a byte, orden determinista y publicación atómica (temp → verificación → rename) (`internal/app/app.go:286-300`).
- **D5/L5:** por defecto solo `FUNCIONAL`; `--include-warnings` añade `FUNCIONAL CON ADVERTENCIAS`; `--strict` lo cancela (`internal/classify/classify.go:99-108`). Ninguna capa nueva puede exportar `INDETERMINADO`, `UNSTABLE`, `UNAVAILABLE`, `AUTH_ERROR`, `FORMAT_ERROR`, `NETWORK_ERROR` ni `INCOMPATIBLE`.
- **Seguridad y redacción:** el M3U mantiene URLs completas porque es el artefacto de reproducción; los manifiestos y logs de exportación no deben filtrar tokens ni credenciales (D6).
- **Responsabilidad legal:** se conserva `NoticeResponsibility` en la ayuda y la documentación.

### 13.2 Capa de planificación propuesta

[PROPUESTA] Añadir un planificador `internal/exportplan` (o nombre equivalente) que:

1. Consulta el catálogo SQLite con filtros explícitos: estados admitidos, rango temporal de salud, grupo, formato, disponibilidad de EPG, `limit`.
2. Aplica primero la política D5/L5 existente sobre el estado de validación; la salud solo puede actuar como filtro adicional si se activa explícitamente (decisión pendiente).
3. Ordena de forma determinista estable (por ejemplo: salud preferente, frescura de validación, `Seq`/identidad) y elimina duplicados usando la identidad canónica aprobada (§8.2). El orden final se documenta.
4. Produce un **manifiesto de exportación** (`export_manifests` / archivo JSON opcional) con: fecha, política, filtros, `export_id`, por cada canal incluido su `channel_id`, estado de validación, observación de referencia y procedencia; por cada canal excluido, motivo (estado D5, duplicado, salud, límite).
5. Entrega `[]contract.Channel` al escritor M3U existente; la publicación sigue siendo atómica y el código de salida respeta el contrato actual (`ExitOK`, `ExitNoArtifact`, `ExitUsage`, `ExitCancelled`).

### 13.3 Comportamiento por defecto y opt-in

- Sin flags nuevos, el comportamiento de exportación debe ser equivalente al actual (D5 + orden actual). Las capacidades de salud/EPG/ranking se exponen mediante flags o subcomando explícitos (por ejemplo `iptvscan export --from-catalog ...`; nombres pendientes) para no romper corridas existentes ni expectativas de la suite E2E.
- Un canal sin observación de validación válida nunca entra por salud, EPG ni ranking.
- Si el catálogo no está disponible o está incompleto, el comando debe informar el error y no publicar un M3U parcial silencioso; la ruta clásica (`scan`/`discover`) sigue funcionando sin SQLite.

---

## 14. Seguridad y tolerancia a fallos

### 14.1 Controles a preservar (verificados)

- **SSRF:** `urlutil.Guard` en el dial (`internal/transport/transport.go`, `guardedDial`), validación de cada salto de redirección contra el origen inicial, bloqueo de esquemas no permitidos (`urlutil.CheckScheme`), `AllowLoopback` desactivado por defecto (`config.Default()`).
- **Cabeceras:** allowlist mínima entre orígenes y `headersFor` en el validador (`internal/transport/transport.go`, `internal/app/validator.go:1178`).
- **`ffprobe` sin red:** archivo local, verificación por contenido y `-protocol_whitelist file`; `probe.remote_input_rejected` (`internal/media/probe.go:170,184`; README §19.3).
- **Límites:** bytes de manifiesto/segmento/canal, entradas máximas, salida de sonda, sniff y prefijos (`internal/config/config.go:86-106`); límites de discovery (`internal/config/discovery.go:32-76` y validación).
- **Azar:** identificadores con `crypto/rand` y error explícito (`internal/atomicfile/atomicfile.go:117`); sin fallback constante.
- **Permisos y redacción:** directorios 0700 y archivos 0600 en journal/discovery (`internal/journal/journal.go:55-95`, `internal/discovery/run.go:1296`); redacción por denegación en journal/config y procedencia (D6).
- **Cancelación y publicación:** punto de commit `rename` atómico; cancelación previa sin artefacto y salida 3; posterior reporta publicación (`internal/atomicfile/atomicfile.go:36`, `internal/app/app.go:286`, `TestPublishedResultSurvivesCancellationAfterRename`).

### 14.2 Controles nuevos propuestos

- **SQLite:** archivo local con permisos 0600; consultas parametrizadas; sin interpolación de SQL desde CLI; límites de tamaño y retención; apertura en modo lectura para consultas; validación de rutas y rechazo de rutas en directorios no configurados; no exponer el archivo por red.
- **Importador:** validación estricta de versión y esquema de los JSONL; rechazo de archivos que excedan límites; ninguna ejecución de contenido; tolerancia a líneas truncadas con error informado (sin importar parcialmente un artefacto inválido).
- **Health Monitor:** reutiliza transporte y validador; presupuesto de tiempo y cantidad; sin reintentos infinitos; sin bypass de `robots.txt` ni de cuotas de proveedores (el monitor valida canales, no consulta proveedores de descubrimiento); no persiste credenciales.
- **EPG:** parser XML en flujo con topes y rechazo de raíz inválida; sin expansión de entidades externas; almacenamiento de texto acotado y escapado por la capa SQL.
- **Exportación:** el manifiesto no incluye secretos ni URLs completas si el propietario decide mantener D6 estricto; el M3U sí conserva la URL completa como hoy.
- **Fallo del índice:** si SQLite falla o está corrupto, los comandos existentes siguen funcionando; los comandos nuevos fallan de forma explícita con código de salida no cero y mensaje redactado, sin publicar artefactos parciales.

### 14.3 Tolerancia a fallos y recuperación

| Fallo | Comportamiento propuesto |
|---|---|
| Proyección a SQLite falla al cerrar corrida | journal/M3U ya escritos; se informa error; reintento con `catalog import` idempotente |
| Base SQLite corrupta | `integrity_check` falla; se informa; reconstrucción desde JSONL en un archivo nuevo |
| Esquema de base desconocido | se rechaza la apertura/migración; no se escriben datos |
| Importación con artefacto inválido | se rechaza el archivo completo o la línea según contrato; no se marca como importado |
| Cancelación durante health/import/export | transacción SQLite no confirmada se revierte; M3U sigue la regla atómica de `rename` |
| EPG ausente o corrupta | se informa; no se generan advertencias `meta.no_epg_match` falsas; exportación no depende de EPG |
| Disco lleno | error explícito; no se corrompen archivos existentes; los temporales se eliminan |

---

## 15. Restricciones de rendimiento y entorno

- **Entorno medido (documentado en `AGENTS.md` y README §19.3):** Ubuntu 25.10 PRoot sobre Termux, aarch64, 8 núcleos, ~7.4 GB de RAM con swap en uso y `/` casi lleno (~8 GB libres en la medición). `ffprobe` 9.0.2 cuesta ~240 ms y ~30 MB por invocación; 8× paralelismo rinde ~1.85×. El diseño no debe asumir memoria, CPU ni almacenamiento ilimitados ni conectividad permanente.
- **Compilación:** `CGO_ENABLED=0` es el modo de compilación documentado (`README.md` §19.1); el driver SQLite debe respetarlo o justificar un cambio aprobado. Las pruebas `-race` se ejecutan en CI Linux (`CGO_ENABLED=1`), no localmente en `android/arm64`.
- **Benchmarks existentes:** `BenchmarkParseLargePlaylist` (5000 entradas) ~90 ms/op con ~8.2 MB y ~30k allocs; `BenchmarkVerifyOutput` ~84 ms/op (README §19.3, valores de referencia locales con alta varianza). Cualquier cambio en parsing/escritura debe compararse contra esas cifras.
- **Cotas de diseño propuestas:** lecturas en flujo; proyección SQLite por lotes con transacciones breves; tamaño de página/caché de SQLite configurable y moderado; retención de `health_checks` y `epg_programmes` configurable; límites de `--limit` y de exportación; no se almacenan cuerpos de documentos ni respuestas HTTP; no se duplican evidencias completas en SQLite (solo resúmenes acotados).
- **Regla de evaluación:** antes de poner en marcha el Health Monitor se debe medir costo de lote (canales, tiempo, memoria, tamaño de base) en el entorno objetivo; sin medición no se fija concurrencia mayor que la actual (`jobs.workers` 8, `jobs.media_procs` 2, `jobs.per_host` 2).

---

## 16. Plan de implementación por fases

La secuencia propuesta es **Fase 0 → Fase 1 → Fase 2 → Fase 3 → Fase 4 → Fase 5**. Cada fase debe cerrar con evidencia observable y sin regresiones en la suite existente. Las fases 2 y 3 dependen de la Fase 1; se ordenan 2 antes de 3 porque la salud aporta datos longitudinales que la exportación necesita para priorizar, mientras que el EPG es enriquecimiento de metadatos y puede coexistir sin bloquear la validación.

| Fase | Objetivo | Entregables | Depende de | Criterio de salida |
|---|---|---|---|---|
| **F0 — Cierre de auditoría y decisiones** | Cerrar hallazgos pendientes y aprobar el marco | Cierre/ratificación de **DEF-03** (propuestas existentes en `docs/auditoria/DEF-03-propuesta-contractual.md` y `DEF-03-revision-tecnica.md`, no versionadas al escribir este documento); ratificación de este documento; decisiones D-A1…D-A10 de §20; acuerdos de driver SQLite, política D6/URL y nombres CLI | — | Decisiones registradas; contrato de datos y alcance congelados; sin implementación nueva aún |
| **F1 — Persistencia e índice SQLite** | Añadir catálogo reconstruible y consulta histórica | Paquete `internal/catalog`; esquema, migraciones, permisos; importador idempotente de journal/discovery; comandos CLI de consulta (solo lectura); proyección al cerrar corrida; pruebas de reconstrucción/corrupción/migración | F0 (driver y política de URL) | Base reconstruible; importar dos veces no duplica; consultas por estado/tiempo/canal; suite existente sin cambios; `CGO_ENABLED=0` verde |
| **F2 — Health Monitor** | Historial longitudinal de salud con reutilización del validador | `internal/health`; `health_checks`; comando CLI de lote acotado; integración con `jobs`/`transport`/validador; consultas de último estado/historial; configuración y defaults | F1 | Lote medido y acotado; `contract.State` y D5 intactos; sin daemon; pruebas de umbrales, cancelación, fallo de catálogo y redacción |
| **F3 — EPG/XMLTV** | Guía XMLTV persistente y consultable | Extensión de `internal/epg` a programas; tablas EPG; coincidencia `tvg-id`/nombre; `epg import` y consultas; retención; conservación de `meta.no_epg_match` | F1 | Guía importada en flujo; coincidencias trazables; XMLTV sigue sin ser lista de canales; exportación clásica sin cambios |
| **F4 — Exportación inteligente** | Planificador y manifiesto de exportación | `internal/exportplan`; consulta catálogo+salud+EPG; manifiesto de trazabilidad; flags opt-in; pruebas de equivalencia por defecto con D5 | F1, F2, F3 | Mismo M3U por defecto; plan explícito explicable por canal; publicación atómica verificada; sin estados no permitidos |
| **F5 — Aceptación integral y documentación** | Cierre verificable y uso operativo | Corridas de aceptación (locales E2E y, cuando el operador lo autorice, fuentes reales); actualización de README/guías de usuario y configuración de ejemplo; matriz de evidencia; riesgos residuales | F0–F4 | Matriz de aceptación en verde; docs actualizadas; solo queda deuda documentada y aprobada |

**Justificación del orden:**

1. **F0 primero** porque las decisiones sobre driver, URL completa vs. D6, nombres de CLI y cierre de DEF-03 condicionan el esquema y evitan retrabajo con migraciones posteriores.
2. **F1 antes que salud/EPG** porque ambos dominios escriben y leen el catálogo; construir el índice y su reconstruibilidad primero reduce el riesgo de pérdida de datos en las fases siguientes.
3. **F2 antes que F3** porque la salud valida la utilidad del catálogo con datos que ya existen (veredictos) y alimenta la priorización de F4; el EPG es independiente de la salud y puede desarrollarse en paralelo si hay capacidad, pero su integración en exportación es posterior.
4. **F3 antes que F4** porque la exportación inteligente propuesta puede usar EPG y salud como criterios opcionales; ambas fuentes deben estar disponibles y estables antes del planificador.
5. **F4 después de F1–F3** para no contaminar D5/L5 con lógica de selección antes de tener catálogo, salud y EPG confiables.
6. **F5 al final** porque la aceptación integral requiere todas las capacidades y porque las pruebas reales con fuentes externas son costosas y variables (README §19.4); los mocks solo prueban mecánica.

---

## 17. Dependencias y riesgos

### 17.1 Dependencias técnicas

- **Existentes:** Go 1.27, `golang.org/x/net v0.65.0`, `golang.org/x/text v0.45.0` (indirecta), `ffprobe` 9.0.2 en el entorno objetivo, `ffmpeg` para fixtures locales de pruebas. No hay dependencia de reproductores externos ni de servicios cloud.
- **Nuevas propuestas:** driver SQLite (a decidir; `modernc.org/sqlite` u otro puro Go si se mantiene `CGO_ENABLED=0`). Toda dependencia nueva requiere aprobación explícita (regla de `AGENTS.md`).
- **Dependencias organizativas:** aprobación del propietario de este documento, cierre de DEF-03, definición de la política de URLs bajo D6 y de los nombres de CLI/config.

### 17.2 Riesgos

| Riesgo | Probabilidad | Impacto | Mitigación propuesta |
|---|---|---|---|
| Conflicto entre almacenar URL completa y D6 | Alta si no se decide en F0 | Bloquea exportación desde catálogo | Decidir opción A/B/C antes de F1; aislar en `channel_endpoints`; permisos y pruebas de redacción |
| Elección de driver SQLite incompatible con `CGO_ENABLED=0` o Termux | Media | Bloquea F1 | Prueba de compilación/ejecución en entorno objetivo antes de fijar dependencia; opción pura Go |
| Corrupción o pérdida de la base | Baja/Media | Pérdida de comodidad, no de evidencia | Reconstrucción desde JSONL; `integrity_check`; backups; no usar la base como fuente de verdad |
| Crecimiento de disco (health/EPG/índice) en `/` con poco espacio | Media | Fallos de escritura | Retención configurable; lotes acotados; monitoreo de tamaño; archivos temporales en `TMPDIR` y limpieza |
| Costo de `ffprobe` y memoria en PRoot | Media | Lotes lentos o presión de swap | Lotes pequeños; respetar `media_procs`/`workers`/`per_host`; medir antes de escalar |
| Regresión en D5/L5 o contrato M3U | Baja si se preserva `classify`/`m3u` | Alto (producto) | No tocar la matriz; pruebas de equivalencia por defecto; suite E2E y `d5_test.go` |
| Variabilidad de fuentes públicas | Alta (dominio) | Resultados de salud/validación cambian | Documentar como límite del dominio; no prometer disponibilidad permanente; separar aceptación local de corridas reales autorizadas |
| Crecimiento de `provenance.jsonl` por append-only | Media | Replay lento | Importación incremental por offset/último registro; eventual compactación aprobada; índices SQLite |
| Ambigüedad de identidad de canal (mismo canal, URL distinta) | Alta | Duplicados o fusiones erróneas | Política conservadora; mostrar método/confianza; no fusionar sin evidencia; decisión D-A8 |
| Nombres de CLI/config no acordados | Media | Retrabajo y compatibilidad | Definir en F0 y versionar la configuración |
| Pruebas reales no disponibles o costosas | Media | Retraso de F5 | Aceptación local primero; corridas reales solo autorizadas y acotadas; matriz de evidencia explícita |
| Confusión entre discovery y catálogo | Media | Duplicación de almacenes | Frontera de dominio §9; catálogo no reescribe frontier/provenance; documentación |

---

## 18. Estrategia de pruebas y aceptación

### 18.1 Principios de prueba

- **Test-first cuando aplique:** cada regla nueva con prueba determinista que primero falla (RED) y luego pasa (GREEN), sin borrar pruebas existentes ni relajar la suite.
- **Aislamiento:** estado SQLite y archivos de prueba bajo `t.TempDir()`; nunca en el árbol de trabajo; servidores `httptest` y medios `ffmpeg` locales para mecánica; los mocks no sustituyen evidencia de fuentes reales.
- **Sin red en pruebas unitarias:** la red solo en pruebas reales explícitamente autorizadas (`IPTVSCAN_REAL_NETWORK=1` como en el repositorio para discovery) y fuera de la suite por defecto.
- **Compatibilidad:** mantener `CGO_ENABLED=0 go test ./... -count=1`, `go vet ./...`, `gofmt -l .` y el job `-race` del CI; no introducir dependencias de red para ejecutar pruebas.

### 18.2 Matriz de pruebas por fase

| Fase | Pruebas propuestas | Evidencia de aceptación |
|---|---|---|
| F0 | Revisión de decisiones; sin código nuevo | Documento de decisiones ratificado; alcance de F1 congelado |
| F1 | Esquema/migraciones (base vacía, versión previa, versión desconocida); importador idempotente (importar dos veces); reconstrucción desde journal/discovery; round-trip de tipos `contract.State`/`Level`; redacción de URLs; permisos 0600/0700; fallo de disco; consultas por estado/tiempo/canal | Base reconstruida y consultable; duplicados evitados; suite existente intacta; corrupto → error explícito y reconstrucción |
| F2 | Umbrales de `HealthState`; lote acotado; reutilización de L0–L5; respeto de límites de workers/per-host/media; cancelación antes/después de transacción; catálogo ausente; redacción de evidencia; medición de costo | Lote ejecutado con presupuesto; `contract.State` sin cambios; D5 intacto; informe de salud consultable |
| F3 | Parseo XMLTV en flujo con guía grande; truncado/raíz inválida/vacía; importación; coincidencia por `tvg-id` y fallback; `meta.no_epg_match` conservado; retención; XMLTV nunca lista | Guía importada y consultable; advertencias con semántica previa; fixture XMLTV en E2E |
| F4 | Equivalencia de salida por defecto con `d5_test.go`; filtros de salud/EPG opt-in; manifiesto con motivos por canal; determinismo; duplicados; publicación atómica y cancelación; seguridad de manifiesto | M3U por defecto idéntico en los flujos existentes; exportación planificada trazable; sin estados no permitidos |
| F5 | Suite completa `CGO_ENABLED=0 go test ./... -count=1`; `go vet`; `gofmt`; `-race` en CI; corridas de aceptación documentadas; revisión de README/guía de usuario | Matriz de aceptación completa y evidencia reproducible; riesgos residuales separados de defectos |

### 18.3 Criterios transversales

- Toda prueba que verifique seguridad debe comprobar el efecto observable (cabeceras efectivamente recibidas en dos orígenes, archivo local sin red en `ffprobe`, bloqueo SSRF), no solo que se llamó a una función.
- Toda prueba de persistencia debe ejecutarse contra una base temporal real del driver elegido, no contra un mock de SQL.
- Las pruebas de reanudación/importación deben verificar que no se duplican filas y que el estado reconstruido coincide con el original.
- No se marcan tareas como completas sin evidencia ejecutada en el entorno (comandos y resultados).

---

## 19. Criterios de finalización

### Por fase

- **F0:** este documento y el cierre de DEF-03 aprobados; decisiones D-A1…D-A10 registradas; alcance de F1 sin ambigüedades; sin cambios de código.
- **F1:** catálogo SQLite reconstruible y probado; importador idempotente; consultas CLI; `CGO_ENABLED=0` y suite existente en verde; sin modificar el comportamiento de `scan`/`xtream`/`discover`/M3U.
- **F2:** Health Monitor acotado, invocable por CLI y opcional; registra observaciones longitudinales sin redefinir `contract.State` ni D5; costo medido.
- **F3:** EPG XMLTV persistente con programas y coincidencias; `meta.no_epg_match` conservado; XMLTV no es lista; retención probada.
- **F4:** planificador de exportación con manifiesto trazable; comportamiento por defecto equivalente; D5/L5 y contrato M3U intactos; publicación atómica verificada.
- **F5:** documentación de usuario actualizada (README, configuración de ejemplo sin secretos, guía de uso y límites); matriz de aceptación con evidencia; riesgos residuales documentados; repositorio sin artefactos temporales ni secretos.

### Criterios globales

1. No se reduce el alcance ni se reintroduce una Fase 0/1; no se agrega UI web, API pública, reproductor ni integración con CoperNicoTV.
2. L0–L5, los nueve estados, D5, la guarda SSRF, el `ffprobe` local y la redacción D6 siguen demostrados por la suite y por pruebas nuevas.
3. La base SQLite es reconstruible; su pérdida no pierde evidencia primaria.
4. Cada capacidad nueva tiene pruebas reproducibles y evidencia observada; los mocks no se presentan como validación de fuentes reales.
5. Las decisiones pendientes están resueltas o explícitamente aceptadas como deuda con impacto acotado.

---

## 20. Decisiones pendientes de aprobación

| ID | Decisión | Opciones / propuesta | Bloquea |
|---|---|---|---|
| **D-A1** | Aprobar esta arquitectura objetivo y el orden de fases | Aprobar como está / ajustar alcance antes de F1 | Todo el plan |
| **D-A2** | Cierre de **DEF-03** y de los hallazgos de auditoría asociados | Ratificar la propuesta existente en `docs/auditoria/` con los ajustes ya revisados / solicitar cambios | F1 (contratos congelados) |
| **D-A3** | Driver SQLite y modo de compilación | Driver puro Go compatible con `CGO_ENABLED=0` (p. ej. `modernc.org/sqlite`) / driver con CGO revisando el modo de compilación / no adoptar SQLite | F1 |
| **D-A4** | Política de URL completa en el catálogo frente a D6 | A: catálogo redactado, exportación por recolección; B: tabla de trabajo con URL completa 0600 y enmienda explícita de D6; C: híbrida con archivo separado | Esquema de `channel_endpoints`, F1 y F4 |
| **D-A5** | Superficie CLI y nombres de configuración | Subcomandos `catalog`/`health`/`epg`/`export` o anidados; secciones `storage.*`, `health.*`, `epg.*`, `export.*`; alias y compatibilidad | F1–F4 y documentación de F5 |
| **D-A6** | Ubicación, retención y respaldo del almacén | Ruta por defecto y `state_dir`; retención de `health_checks`, `epg_programmes`, manifiestos; política de backup | F1–F3 |
| **D-A7** | Semántica y umbrales de `HealthState` | Nombres de estados; umbral de fallos consecutivos; ventana de evaluación; si la salud puede afectar la exportación solo con flag | F2 y F4 |
| **D-A8** | Reglas de identidad y dedupe entre corridas | Basarse en `ChannelKey`/`Fingerprint`; fusión conservadora por `tvg-id`/URL; política de colisiones y visibilidad | F1 y F4 |
| **D-A9** | Coincidencia EPG y retención de programas | Prioridad `tvg-id` exacto; reglas de normalización de nombres; ventana temporal de retención | F3 |
| **D-A10** | Alcance de la exportación inteligente por defecto | Mantener salida actual por defecto y capacidades opt-in / otra política; criterios de ranking y orden | F4 y compatibilidad E2E |

**Nota final (estado actual):** las decisiones D-A1…D-A10 quedaron ratificadas en
`docs/auditoria/2026-12-18-decisiones-arquitectonicas.md`: D-A3 = `modernc.org/sqlite` v1.46.2 puro Go;
D-A4 = Opción B (URL completa solo en `channel_endpoints` 0600, D6 documentado); D-A5 = subcomandos
`catalog`/`health`/`epg`/`export`; D-A6 = `catalog/scanneriptv.db`, modo DELETE, 30 días de retención;
D-A7 = cinco estados de salud con umbral 3 y ventana 24 h, exportación solo con flag; D-A8 = identidad por
`ChannelKey`/`Fingerprint` sin fusión automática; D-A9 = `tvg-id` exacto y fallback de nombre con
confianza 0.8; D-A10 = salida por defecto equivalente y planificador opt-in. F1–F4 están implementados y
verificados por la suite; F5 se documenta en README §20 y `docs/usuario/manual.md`.

## 21. Trazabilidad formal de A-D2…A-D5 (v0.3.0)

| Criterio | Formulación original | Solución implementada | Evidencia | Clasificación |
|---|---|---|---|---|
| A-D2 | Expansión recursiva acotada, sin crawl ilimitado | BFS con `max_depth`, `max_candidates`, presupuesto de documentos y `discardByLimit` con motivos tipados | `internal/discovery/run.go`, `TestRunMaxDepthRecordsOmittedReferences`, `TestRunMaxCandidatesRecordsRemainingCandidates`, `TestRunRepositoryExpansionTruncationReported` | `ACCEPTED_AND_IMPLEMENTED` |
| A-D3 | Distinción de H1–H9 sin colapsarlos | `SPEC.md` §3.1 define los nueve hechos; `state_machine.go` proyecta G/C en estados de proceso y la procedencia conserva el linaje | `TestProjectBExhaustive`, `TestMachinesA_C_D_F`, `TestCrawlTransitions`, `docs/fase-1-bis/01-dominio.md` §8 | `ACCEPTED_WITH_DOCUMENTED_LIMITATION` (hechos derivados, no enum literal) |
| A-D4 | Respeto de política de acceso y no evasión | Parser RFC 9309 de `robots.txt`, `Crawl-delay`, backoff y cuotas sin credenciales ni evasión | `internal/discovery/robots.go`, `TestRobotsDisallowed`, `TestRobotsLongestMatchAllowWins`, corrida real 2026-12-15 | `ACCEPTED_WITH_DOCUMENTED_LIMITATION` (ToS no interpretado automáticamente) |
| A-D5 | Procedencia y descartes redactados y trazables | `provenance.go` + `ingest.go` + `discardByLimit`; D6 por denegación; sin borrado de linaje | `TestProvenanceRedactsPersistedURL`, `TestProvenanceRedactionNoSecrets`, `TestIngestRequiresLineage`, `TestRunProvenanceWithoutRightsIsTraceable` | `ACCEPTED_AND_IMPLEMENTED` |

Referencias cruzadas: `SPEC.md` §22.2, `README.md` §15.1, `docs/auditoria/2026-12-19-cierre-trazabilidad-final-v0.3.0.md`.
CA-04 permanece `PARTIAL JUSTIFICADO` y A20 `ACCEPTED_WITH_DOCUMENTED_LIMITATION`; ninguno se reabre aquí.
