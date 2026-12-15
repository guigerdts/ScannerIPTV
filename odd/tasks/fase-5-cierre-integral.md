# Fase 5 — Cierre integral de pendientes y consolidación

Objetivo: auditar requisitos de punta a punta y cerrar los pendientes verificables de
alcance (A-D9, A16, selección por contenido, G-2/G-5/G-6 y deudas G-1/G-3/G-4/G-7),
documentando con evidencia real los bloqueos externos (W3U, `-race`, interoperabilidad
externa). Rama `main`; runner `CGO_ENABLED=0 go test ./... -count=1`; entregas por
unidades de trabajo locales con TDD.

## Specs

- **S1.** G-6: `inspectDirect` debe emitir una sola decisión L3 coherente por canal
  (nunca `resources.read` verdadero junto a `resources.short_read` falso en el mismo
  canal local corto), sin eliminar evidencia legítima de otros niveles.
- **S2.** G-2: la cancelación antes del `rename` publica nada y devuelve `ExitCancelled`;
  una vez confirmado el `rename`, el resultado es éxito/publicado y nunca
  `ExitCancelled`. Re-ejecución idempotente. El temporizador de señal no puede
  reescribir un resultado ya confirmado.
- **S3.** G-5: el resumen final refleja el código de salida real (`exit`).
- **S4.** Selección de archivos de repositorio por contenido y estructura, no solo por
  extensión: blobs sin extensión o con extensión incorrecta dentro de las cotas
  existentes deben poder seleccionarse; los descartes por contenido (HLS como lista,
  JSON no W3U, HTML, binario, truncado, grande, MIME incorrecto) quedan nombrados y
  acotados (`max_repository_files`, `max_wire_bytes`, `max_document_bytes`).
- **S5.** A-D9: registrar condiciones de uso de la fuente (estado de derechos,
  evidencia, licencia, fecha, alcance, restricciones) y no exportar contenido cuya
  redistribución no esté permitida al operador. Nunca inferir autorización desde HTTP
  200, repositorio público o ausencia de autenticación; nunca inventar permisos.
  Estados: `authorized`, `license_declared`, `permission_unknown`, `restricted`,
  `prohibited`, `not_applicable`. La política de exportación distingue capacidad
  técnica de permiso de redistribución.
- **S6.** A16: preservar la separación ScannerIPTV ≠ reproductor; contrato de salida M3U
  con fixtures de compatibilidad (`#EXTVLCOPT`, `#EXTHTTP`, `#EXTGRP`, UTF-8, sin
  `#KODIPROP`); la prueba de interoperabilidad con CoperNicoTV se documenta como
  pendiente externa si no puede ejecutarse, sin inventar resultado.
- **S7.** W3U: sin especificación verificable no se implementa ni se marca soportado;
  limitación exacta documentada y `unsupported_format` identificado con precisión.
- **S8.** `-race` no ejecutable en este entorno (android/arm64 nativo; cross linux/arm64
  falla por VMA de ThreadSanitizer): documentar causa y añadir pruebas alternativas de
  concurrencia/estrés/interleaving/cancelación/idempotencia, sin presentarlas como
  equivalentes a `-race`.
- **S9.** Deudas existentes: G-1 (caps hardcodeados de lectura), G-3 (`var _ =
  filepath.Base`), G-4 (`passwordStdin` sin uso), G-7 (temporal de L4 fuera de TMPDIR
  controlado) se eliminan o se convierten en límites configurables documentados.
- **S10.** Conservar C-01…C-12, ADR, D5 (solo `FUNCIONAL` por defecto), D6 (redacción),
  journal, pin-DNS, robots.txt, SSRF, límites, atómicos, L0–L5 (ffprobe solo L4 sobre
  archivo local), discovery sin veredictos, sin evasión.

## Tasks

- **T1** (S1) — G-6: decisión L3 única en `inspectDirect`; pruebas local/remoto corto y
  largo, evidencia L3 única. Estado: completada (`TestInspectDirectSingleL3DecisionLocalShort`,
  `TestInspectDirectSingleL3DecisionRemoteShort`; `go test ./internal/app -count=1`).
- **T2** (S2, S3) — G-2/G-5: `app.Report` con `Published`/`Cancelled`; `app.Run`
  distingue cancelación antes/después del rename; `dispatch`/`runDiscoverWith` dejan de
  sobrescribir un resultado publicado; `writeSummary` usa `exit`. Estado: completada
  (`TestPublishedResultSurvivesCancellationAfterRename`,
  `TestCancelledBeforePublishReturnsCancelled`, `TestRunRepublishIsIdempotent`).
- **T3** (S4) — Selección por contenido en `internal/discovery/repository.go` con cotas,
  metadatos de blob y pruebas con servidor local y fixtures variados. Estado: completada
  (`TestRunRepositoryContentSelectionDiscardsFalsePositives`; `go test ./internal/discovery`).
- **T4** (S5) — A-D9: modelo de derechos, procedencia y política de exportación con
  pruebas de no exportación por defecto y exportación permitida. Estado: completada
  (`internal/contract/rights.go`, `rights_test.go`, `discovery/rights.go`,
  `TestRunRightsAreFailClosedAndTraceable`, `TestLoadResolvesRightsBySourceKind`,
  `TestExportWithRightsIsIndependentAxis`, `TestRunJSONRightsAreRedactedAndOptional`,
  `TestLoadSourceRightsValidatesDeclarations`, `TestAutonomousDiscoveryToExport`).
- **T5** (S6) — A16: fixtures de contrato M3U y documento de interoperabilidad con
  estado verificado/pendiente. Estado: completada
  (`internal/m3u/testdata/a16-compat.m3u`, `TestA16CompatibilityFixtureRoundTrip`,
  `docs/operatividad/a16-contrato-salida-m3u.md`).
- **T6** (S8) — Pruebas alternativas a `-race` y documento de bloqueo. Estado:
  completada (`internal/atomicfile/concurrency_alt_test.go`,
  `TestPublishAtomicUnderConcurrentWritersAndReaders`,
  `TestPublishRepeatedIsIdempotentNoTempResidue`,
  `docs/operatividad/bloqueo-race-arm64.md`).
- **T7** (S9) — Deudas G-1/G-3/G-4/G-7. Estado: completada (`limits.sniff_bytes` y
  `limits.probe_prefix_bytes` configurables con defaults documentados; `localGet` falla
  `limit.missing` sin tope; `TestLocalGetRejectsMissingLimit`,
  `TestL4BytesTempRespectsTMPDIRAndCleans`; `var _ = filepath.Base` y `passwordStdin`
  eliminados; `go test ./internal/config ./internal/app`).
- **T8** (S7) — W3U y bloqueos externos documentados con evidencia, causa, impacto,
  condición de resolución, responsable y prueba pendiente. Estado: completada
  (`docs/operatividad/2026-12-15-bloqueos-externos.md`; W3U permanece
  `pending`/`unsupported_format`, sin implementar por conjetura).
- **T9** (S10) — Verificación completa, GGA sin caché, documentación, commits por unidad,
  push normal y verificación de SHA remoto. Estado: completada
  (`gofmt -l .` y `CGO_ENABLED=0 go vet ./...` limpios; suite completa
  `CGO_ENABLED=0 go test ./... -count=1` verde en los 22 paquetes; GGA `--no-cache`
  `STATUS: PASSED` sobre los 13 archivos de producción por lotes; commits
  `72e32af`, `fcf89f8`, `f3c6d1a`, `d679620`, `06e5e9f`, `0cb9850` y commit de
  documentos).

## Log

- **L1.** Orden del owner (resumida): ejecutar la ORDEN MAESTRA «CIERRE INTEGRAL DE
  PENDIENTES Y CONSOLIDACIÓN» con auditoría SPEC→ADR→contratos→aceptación→tickets→
  código→pruebas→ejecución real, matriz maestra, TDD, GGA, commits y push a `main`.
- **L2.** Base git verificada: `main` = `origin/main` = `5e40d21ecded6d2d54c465e13944cdb893149ed1`,
  árbol limpio. Proyecto Engram `scanneriptv`.
- **L3.** Sonda `-race`: `CGO_ENABLED=1 go test -race ./internal/atomicfile` →
  `-race is not supported on android/arm64`; cross `GOOS=linux GOARCH=arm64
  CC=/bin/aarch64-linux-gnu-gcc go test -race` compila y falla en ejecución
  (`FATAL: ThreadSanitizer: unsupported VMA range`, Found 38/39, Supported 48).
- **L4.** W3U sin especificación verificable; `websearch` respondió HTTP 402. Se
  mantiene bloqueado sin inventar formato.
- **L5.** T1–T4 y T7 implementados y con pruebas verdes por paquete. A-D9 resuelve
  derechos por fuente: manual sin declaración → `not_applicable`; descubierta sin
  declaración → `permission_unknown` (falla cerrado); declaración inválida →
  `permission_unknown` con restricción; `not_applicable` no autoriza descubiertas.
  Filtro adicional a D5: `classify.Policy.ExportWithRights`; `app.Run` cuenta
  `RightsExcluded` y no publica si no hay exportables. `--source-rights` valida cada
  declaración y rechaza JSON inválido/incompleto. Trazabilidad redactada en
  `SourceReport`/`report.json`, `provenance.jsonl` y `run.json` (clave opcional).
  Base `contract.SourceID` intacta (3 campos). `limits.sniff_bytes`/
  `limits.probe_prefix_bytes` quedan libres de acoplamiento a `manifest_bytes` para
  no romper configuraciones existentes que reduzcan el manifiesto.
- **L6.** T5, T6 y T8 completadas: fixture A16 + documento; pruebas alternativas de
  concurrencia/interleaving/idempotencia y documento de bloqueo `-race`; documento de
  bloqueos externos (W3U, `-race`, A16, descubrimiento real, declaraciones A-D9).
- **L7.** Primera corrida GGA `--no-cache` (13 archivos) devolvió `STATUS: FAILED`
  con 6 violaciones y 1 nota: precedencia `export.include_warnings` en `discover`;
  mensaje ambiguo entre informe publicado y `ExitNoArtifact`; `KindDASHManifest`
  rechazado en `source.decode`; `RawURL` no preservaba la referencia original en
  fuente única; `redactURLIn` redactaba solo la primera URL con orden incorrecto;
  hardcodes de muestra mínima L3, margen de medición y máximo de segmentos en
  `validator.go`; y `Config.Clone` superficial. Todas corregidas con pruebas
  (`TestDiscoverIncludeWarningsConfigPrecedence`, `TestDiscoverAllProvidersFailed`,
  `TestDASHManifestSourcePreservesRawAndEffectiveURL`,
  `TestSingleStreamKeepsRawInputPath`,
  `TestRedactURLInRedactsAllURLsRegardlessOfOrder`,
  `TestInspectDirectUsesConfiguredMinSampleBytes`, `TestCloneCopiesDiscoverySlices`).
  Configuración nueva documentada en `docs/fase-1/03-reglas-de-funcionamiento.md`:
  `limits.direct_min_sample_bytes`, `limits.max_manifest_segments`,
  `validate.measure_slack` (defaults 2048, 10, 1s).
- **L8.** Segunda pasada GGA `--no-cache` por lotes (el proveedor free del runtime
  agotó el timeout de 600s con el conjunto completo): `STATUS: PASSED` en los 13
  archivos de producción — lote classify/cli/config/contract/source, lote
  app/validator/journal, y `repository.go`, `rights.go`, `run.go`, `ingest.go` por
  separado. `gofmt -l .` y `CGO_ENABLED=0 go vet ./...` limpios. Suite completa
  `CGO_ENABLED=0 go test ./... -count=1` verde en una corrida posterior; una corrida
  previa mostró un fallo transitorio por carga en `TestProgressPreventsStall`
  (jobs, sin cambios en el diff), que pasó 5/5 aislado y en la corrida completa final.
  Commits por unidad: `72e32af` (T1,T7), `fcf89f8` (T3), `f3c6d1a` (T4),
  `d679620` (T2,T4), `06e5e9f` (T5), `0cb9850` (T6), más el commit de
  documentación T8/T9.
