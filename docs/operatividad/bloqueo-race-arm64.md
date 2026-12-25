# Bloqueo de `-race` en android/arm64 y pruebas alternativas

Fecha: 2026-12-15. Requisito: S8 (cierre integral). Documenta la sonda real y las
alternativas aplicadas, sin presentarlas como equivalentes al detector de carreras.

## Sonda ejecutada

Comando nativo en el entorno (Go sobre Termux/PRoot `android/arm64`):

```text
CGO_ENABLED=1 go test -race ./internal/atomicfile -count=1
```

Resultado: el toolchain rechaza la combinación antes de compilar:

```text
go: -race requires cgo; enable cgo by setting CGO_ENABLED=1
```

Con cgo habilitado el error real observado es:

```text
-race is not supported on android/arm64
```

Sonda de compilación cruzada hacia Linux arm64:

```text
CGO_ENABLED=1 GOOS=linux GOARCH=arm64 CC=/bin/aarch64-linux-gnu-gcc \
  go test -race ./internal/atomicfile -count=1
```

Compila, pero falla al iniciar el proceso bajo ThreadSanitizer:

```text
FATAL: ThreadSanitizer: unsupported VMA range
FATAL: ThreadSanitizer: Found 38/39 mappings at 0x...
FATAL: ThreadSanitizer: Supported 48
```

Comando equivalente de la herramienta: la sonda está registrada en
`odd/tasks/fase-5-cierre-integral.md` (L3).

## Causa e impacto

- **Causa:** el runtime del entorno (`android/arm64` bajo PRoot) no es un soporte
  válido para Go `-race` (restricción del toolchain) y el binario linux/arm64 bajo
  emulación PRoot expone un mapa de memoria (VMA) que ThreadSanitizer no admite.
- **Impacto:** no hay detección automática de carreras de datos en este entorno. Las
  pruebas funcionales, de concurrencia observable, cancelación e idempotencia siguen
  ejecutándose, pero no sustituyen a `-race`.
- **Condición de resolución:** ejecutar `CGO_ENABLED=1 go test -race ./... -count=1`
  en Linux amd64/arm64 nativo (no PRoot) o en un entorno CI con soporte TSAN.
- **Responsable:** entorno/CI del proyecto.
- **Resultado vigente (2026-12-16):** cumplido en CI Linux (`.github/workflows/race.yml`):
  run 49724028944 (`success` sobre `44561e9`) y run 49759992119 (`success` sobre
  `c6d914c`). La primera corrida (49723293081) falló por dos carreras en código de prueba,
  ya corregidas con `atomic`. La limitación local `android/arm64`/PRoot subsiste y no es
  bloqueo de producto; esas corridas cubren únicamente esos commits anteriores a v0.4.0.
- **Candidato v0.4.1 (2026-12-22):** `fix/v0.4.1-watchdog-channels` permanece local sin push
  y N-04 sigue **PENDING**: no existe ejecución válida de `go test -race` sobre ese candidato
  exacto. Las pruebas deterministas de watchdog, heartbeat y sincronización añadidas en
  `internal/jobs/phase041*_test.go` e `internal/discovery/phase041*_test.go` son complementarias
  y **no sustituyen** al detector de carreras. No se inventa ningún resultado de CI.
- **Candidato v0.5.1 (2026-12-25):** CI Linux `workflow_dispatch` sobre
  `fix/v0.5.1-forense-f01-f10`, run [51820480018](https://github.com/guigerdts/ScannerIPTV/actions/runs/51820480018) (`success`) sobre
  `1bf9eb6`; cierra N-04 para v0.5.1. La limitación local `android/arm64`/PRoot
  persiste y no invalida esa evidencia de CI.

## Alternativas aplicadas (no equivalentes)

| Área | Pruebas | Qué cubren |
| --- | --- | --- |
| Publicación atómica/cancelación | `internal/atomicfile/publish_context_test.go` (`TestPublishContextConcurrentCancelConsistency`, `TestPublishContextPublishCompletedBeforeCancel`, `TestPublishContextRetryAfterCancellation`) | Punto de commit del rename, ausencia de temporales, reintento idempotente |
| Estrés/interleaving de publicación | `internal/atomicfile/concurrency_alt_test.go` (`TestPublishAtomicUnderConcurrentWritersAndReaders`, `TestPublishRepeatedIsIdempotentNoTempResidue`) | Escritores y lectores concurrentes nunca observan contenido parcial; sin temporales huérfanos |
| Cancelación/orden | `internal/jobs/jobs_test.go` (`TestStallWatchdogCancels`, `TestCancelStopsEverything`) | Parada ordenada de workers y watchdog |
| Descubrimiento | `internal/discovery/crawler_test.go` (`TestCancelledContext`), `frontier_test.go` (`TestFrontierEnqueueIdempotent`), `ingest_test.go` (`TestIngestIdempotent`, `TestIngestCancellationBetweenSources`) | Cancelación, dedupe idempotente de frontera e ingesta |
| Aplicación | `internal/app/app_test.go` (`TestPublishedResultSurvivesCancellationAfterRename`, `TestCancelledBeforePublishReturnsCancelled`, `TestRunRepublishIsIdempotent`) | G-2/G-5 y re-ejecución idempotente |
| Flujo integral | `internal/e2e/flows_test.go` (`TestFlowI_Cancellation`) | Señal real durante corrida: exit 3, sin artefacto, journal consistente |

Comando de las alternativas locales:

```text
CGO_ENABLED=0 go test ./internal/atomicfile ./internal/jobs ./internal/discovery ./internal/app -count=1
```

Ninguna de estas pruebas detecta carreras de memoria en el sentido de TSAN: son
evidencia funcional complementaria, no un reemplazo.
