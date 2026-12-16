# Matriz maestra de requisitos — cierre integral (2026-12-15)

Auditoría extremo a extremo SPEC v2 → ADR → contratos Fase 1/bis → aceptación →
tickets → código → pruebas → ejecución real. Cada fila cita la evidencia observada.
Estados: VERIFIED (implementado + prueba/ejecución real reproducible),
IMPLEMENTED_UNVERIFIED (código y tests unitarios, sin ejecución real aplicable),
PARTIAL, FAILED, MISSING, UNSUPPORTED, AMBIGUOUS, SUPERSEDED. No existe un estado
`BLOCKED_EXTERNAL`: W3U es UNSUPPORTED y ninguna otra fila depende de un tercero.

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
| Salida M3U con directivas preservadas | VERIFIED | `internal/m3u/m3u.go`; `TestDirectiveRoundTripAndClasses`; contrato propio en `docs/operatividad/contrato-salida-m3u.md` |
| Rechazo de `#KODIPROP` (DRM) | VERIFIED | `TestDRMDirectiveNeverExported`; `m3u.HasUnsupported` |

## Descubrimiento autónomo (SPEC §22.2)

| Criterio | Estado | Evidencia |
| --- | --- | --- |
| A-D1 descubrimiento real | VERIFIED | Informe real `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`: 24 consultas reales con 2 proveedores (`github`, `gitlab`), sin `--input` ni mock; Fuente: corrida `run-20261215T034900Z-1da7d3` |
| A-D2 expansión acotada | VERIFIED | `internal/discovery/crawler.go`/`run.go` límites y `frontier`; `run_test.go` |
| A-D3 H1–H9 distinguidos | VERIFIED | `contract`/`provenance.go` `SubjectKind`, `Detection.Kind`; `extract.go` |
| A-D4 política de acceso sin evasión | VERIFIED | `internal/discovery/crawler.go` robots; tests robots |
| A-D5 procedencia y descartes redactados | VERIFIED | `internal/discovery/provenance.go`; `run.go` rechazos; `provenance_test.go` |
| A-D6 export solo L5 bajo D5 | VERIFIED (OBSERVADO en corrida real) | Informe real: solo el estado `functional` se exportó; `app.Run` + `classify.Export`; `TestFlowA_M3UFunctionalHLS`; `d5_test.go` |
| A-D7 extracción real | VERIFIED | Informe real: 2291 canales extraídos de fuentes descubiertas; corrida `run-20261215T034900Z-1da7d3`; `run_test.go`/`extract_test.go` cubren el motor local |
| A-D8 validación multimedia real | VERIFIED | Informe real: 3 canales con `advance.ok` (L5) en la corrida B y 2 en C sobre fuentes descubiertas; `ladder_test.go`, `internal/app` |
| Responsabilidad del usuario | VERIFIED | Advertencia oficial en `internal/cli/notice.go` (`TestUsageIncludesResponsibilityNotice`), `README.md`; exportación regida solo por D5/L5; sin gate de declaraciones |
| Contrato de salida M3U propio | VERIFIED | `docs/operatividad/contrato-salida-m3u.md`; `TestOutputContractFixtureRoundTrip`; sin dependencia de reproductores externos |

## Pendientes y defectos auditados

| Ítem | Estado inicial | Resolución en esta fase | Evidencia |
| --- | --- | --- | --- |
| W3U | UNSUPPORTED (no bloquea el cierre) | Formato no soportado con motivo explícito; sin adaptador, no se declara soporte ni se confunde con catálogo JSON | `internal/adapters/w3u/w3u.go`, `extract.go`; `TestExtractW3UUnsupported`, `TestCurrentReportsUnsupportedFormat` |
| G-1 caps hardcodeados (`32<<20`, `256<<10`, `32<<10`) | deuda existente | Límites derivados de configuración documentada | `validator.go`; `config`; tests |
| G-2 cancelación vs. rename | FAILED (riesgo abierto) | `app.Report.Published/Cancelled`; `dispatch`/`runDiscoverWith` no sobrescriben publicación confirmada; pruebas antes/después del rename | `app.go`, `cli.go`, `cli/discover.go`, `flows*_test.go` |
| G-3 `var _ = filepath.Base` | deuda existente | Eliminado | `validator.go` |
| G-4 `passwordStdin` sin uso | deuda existente | Eliminado | `cli.go` |
| G-5 resumen ignora `exit` | deuda existente | Resumen muestra la salida real | `app.go` `writeSummary` |
| G-6 L3 contradictoria en `inspectDirect` | FAILED (riesgo abierto) | Decisión L3 única y coherente | `validator.go`; tests nuevos |
| G-7 temporal L4 fuera de TMPDIR | deuda existente | `os.CreateTemp` respeta `TMPDIR`/scratch documentado; prueba de limpieza | `validator.go`; `TestFlowI_Cancellation` |
| `-race` (TSAN) | Verificado en CI Linux | Workflow `.github/workflows/race.yml` con `CGO_ENABLED=1 go test -race ./... -count=1`; run 49724028944 (`success`) y run 49759992119 (`success`); la limitación local android/arm64 no es bloqueo de producto; ver `docs/operatividad/bloqueo-race-arm64.md` |
| Selección por extensión en repositorios | PARTIAL/limitación | Selección por contenido/estructura con cotas y descartes nombrados | `repository.go`; tests locales |

## Ejecución real de referencia

- Baseline de la orden: `CGO_ENABLED=0 go test ./... -count=1` (ver `Log` del ticket y
  salida final; suite verde de paquetes de la base `5e40d21`).
- Evidencia de descubrimiento real: `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`.
- `-race`: no ejecutable en android/arm64 local; el CI Linux con
  `CGO_ENABLED=1 go test -race ./... -count=1` (`.github/workflows/race.yml`) quedó ejecutado:
  run 49724028944 (`success` sobre `44561e9`) y run 49759992119 (`success` sobre `c6d914c`).
  La limitación local no se presenta como equivalente a TSAN.
