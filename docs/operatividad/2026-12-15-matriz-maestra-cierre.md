# Matriz maestra de requisitos — cierre integral (2026-12-15)

Auditoría extremo a extremo SPEC v2 → ADR → contratos Fase 1/bis → aceptación →
tickets → código → pruebas → ejecución real. Cada fila cita la evidencia observada.
Estados: VERIFIED (implementado + prueba/ejecución real reproducible),
IMPLEMENTED_UNVERIFIED (código y tests unitarios, sin ejecución real aplicable),
PARTIAL, FAILED, MISSING, BLOCKED_EXTERNAL, UNSUPPORTED, AMBIGUOUS, SUPERSEDED.

## Núcleo y contratos

| Requisito | Estado | Evidencia |
| --- | --- | --- |
| C-01…C-12 (contratos congelados) | VERIFIED | `docs/fase-1/01-contratos.md`, `internal/contract/contract.go`; suite completa histórica |
| D1 configuración cerrada | VERIFIED | `internal/config/config.go` `DisallowUnknownFields`, `Validate()`, tests de config |
| D2 detección por contenido | VERIFIED | `internal/detect/detect.go`; `detect_test.go`; extensión solo pista |
| D3 ffprobe solo L4 sobre archivo local | VERIFIED | `internal/app/validator.go` `l4File`/`l4Bytes`/`l4Direct`; `TestL4ReceivesLocalFileOnly` |
| D4 canal necesita L5 para funcional | VERIFIED | `internal/classify/classify.go` regla 7; `TestL4AloneIsIndeterminate` |
| D5 export por defecto solo `FUNCIONAL` | VERIFIED | `classify.Policy.Export`; `TestPlaybackWarningAndExportMatrix`; `internal/e2e/d5_test.go` |
| D6 redacción de URLs en journal/procedencia | VERIFIED | `contract.Redact`; `journal`; `TestRunPublishesFunctionalAndClassifiesFailures` (sin URL en claro) |
| D7 fases 0–4 aprobadas por el owner | VERIFIED | `README.md` §14/§19, `SPEC.md` §24; `odd/tasks/fase-*.md` |
| D8 publicación atómica (rename = commit) | VERIFIED | `internal/atomicfile/atomicfile.go` `PublishContext`; tests de atomicfile |
| L0–L5 escalera | VERIFIED | `internal/app/validator.go`; `internal/e2e/ladder_test.go` |
| 9 estados de clasificación | VERIFIED | `contract.State*`, `classify.Classify`; tests classify |
| Salida M3U con directivas preservadas | VERIFIED | `internal/m3u/m3u.go`; `TestDirectiveRoundTripAndClasses`; A16 ampliado en esta fase |
| Rechazo de `#KODIPROP` (DRM) | VERIFIED | `TestDRMDirectiveNeverExported`; `m3u.HasUnsupported` |

## Descubrimiento autónomo (SPEC §22.2)

| Criterio | Estado | Evidencia |
| --- | --- | --- |
| A-D1 descubrimiento real | PARTIAL / BLOCKED_EXTERNAL | `AGENTS.md`: APIs públicas respondieron consultas reales pero el descubrimiento no se declara operativo ni validado contra Internet; `docs/operatividad/2026-12-15-bloqueos-externos.md` |
| A-D2 expansión acotada | VERIFIED | `internal/discovery/crawler.go`/`run.go` límites y `frontier`; `run_test.go` |
| A-D3 H1–H9 distinguidos | VERIFIED | `contract`/`provenance.go` `SubjectKind`, `Detection.Kind`; `extract.go` |
| A-D4 política de acceso sin evasión | VERIFIED | `internal/discovery/crawler.go` robots; tests robots |
| A-D5 procedencia y descartes redactados | VERIFIED | `internal/discovery/provenance.go`; `run.go` rechazos; `provenance_test.go` |
| A-D6 export solo L5 bajo D5 | VERIFIED | `app.Run` + `classify.Export`; `TestFlowA_M3UFunctionalHLS`; `d5_test.go` |
| A-D7 extracción real | BLOCKED_EXTERNAL (motor local probado) | `AGENTS.md`: ninguna fuente descubierta produjo aún un canal reproducible validado; `run_test.go`/`extract_test.go` cubren el motor local |
| A-D8 validación multimedia real | PARTIAL | L5 local verificado (`ladder_test.go`, `internal/app`); reproducibilidad sobre fuente descubierta real depende de A-D7 |
| A-D9 derechos y redistribución | VERIFIED (local; declaraciones reales pendientes del operador) | `SPEC.md` §22.2 línea 412; `internal/contract/rights.go`, `classify.ExportWithRights`, `app.RightsExcluded`, `--source-rights`; `TestRunRightsAreFailClosedAndTraceable`, `TestAutonomousDiscoveryToExport` |
| A16 contrato de salida e interoperabilidad | PARTIAL (fixtures locales; interoperabilidad externa bloqueada) | `docs/operatividad/a16-contrato-salida-m3u.md`; CoperNicoTV en `/root/CoperNicoTV` sin ejecución de player local |

## Pendientes y defectos auditados

| Ítem | Estado inicial | Resolución en esta fase | Evidencia |
| --- | --- | --- | --- |
| W3U | BLOCKED_EXTERNAL | Se mantiene sin spec; `unsupported_format` nombrado; limitación documentada | `internal/adapters/w3u/w3u.go`; `extract.go`; `TestExtractW3UUnsupported` |
| G-1 caps hardcodeados (`32<<20`, `256<<10`, `32<<10`) | deuda existente | Límites derivados de configuración documentada | `validator.go`; `config`; tests |
| G-2 cancelación vs. rename | FAILED (riesgo abierto) | `app.Report.Published/Cancelled`; `dispatch`/`runDiscoverWith` no sobrescriben publicación confirmada; pruebas antes/después del rename | `app.go`, `cli.go`, `cli/discover.go`, `flows*_test.go` |
| G-3 `var _ = filepath.Base` | deuda existente | Eliminado | `validator.go` |
| G-4 `passwordStdin` sin uso | deuda existente | Eliminado | `cli.go` |
| G-5 resumen ignora `exit` | deuda existente | Resumen muestra la salida real | `app.go` `writeSummary` |
| G-6 L3 contradictoria en `inspectDirect` | FAILED (riesgo abierto) | Decisión L3 única y coherente | `validator.go`; tests nuevos |
| G-7 temporal L4 fuera de TMPDIR | deuda existente | `os.CreateTemp` respeta `TMPDIR`/scratch documentado; prueba de limpieza | `validator.go`; `TestFlowI_Cancellation` |
| `-race` en ARM64/Termux | BLOCKED_EXTERNAL | Causa documentada; pruebas de estrés/interleaving/cancelación alternativas | `docs/operatividad/bloqueo-race-arm64.md` |
| Selección por extensión en repositorios | PARTIAL/limitación | Selección por contenido/estructura con cotas y descartes nombrados | `repository.go`; tests locales |
| Interoperabilidad CoperNicoTV | BLOCKED_EXTERNAL | Contrato M3U + fixtures; prueba externa documentada pendiente | `docs/operatividad/a16-contrato-salida-m3u.md` |

## Ejecución real de referencia

- Baseline de la orden: `CGO_ENABLED=0 go test ./... -count=1` (ver `Log` del ticket y
  salida final; suite verde de paquetes de la base `5e40d21`).
- Evidencia de descubrimiento real: `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`.
- `-race`: no ejecutable (ver bloqueo documentado). Las pruebas alternativas no son
  equivalentes a ThreadSanitizer.
