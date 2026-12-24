# Registro autónomo de capacidades — corrida real y verificación (2026-12-23)

**Estado:** implementado y verificado en corrida real el 2026-12-23; **publicado oficialmente en
`v0.5.0` el 2026-12-24** (tag anotado y GitHub Release
`https://github.com/guigerdts/ScannerIPTV/releases/tag/v0.5.0`). Base `v0.4.2` (`8580471`). No modifica
`v0.4.1` ni `v0.4.2` ni sus releases.

## Defectos previos corregidos

1. **Lista fija de proveedores como fuente de verdad.** `discovery.providers` tenía una lista por defecto
   (`github`, `gitlab`, `hn`, `iptvindex`). Ahora el registro de capacidades
   (`internal/discovery/registry.go`, `BuildAll`) es la única fuente del universo: sin lista explícita se
   enumeran, evalúan e inicializan todos los adaptadores registrados; una lista explícita solo acota.
2. **Mecanismos no operativos indistinguibles de fallos.** `webindex` y `websearch` se presentaban como
   `unavailable` sin explicar requisitos. Ahora declaran `Availability()` y `Requirements()`; sin
   configuración quedan `configuration_required` con la clave exacta faltante y siguen visibles en el
   inventario del run sin ejecutarse; con requisito declarado quedan `ready_with_configuration` y se ejecutan.
3. **Descargas repetidas del índice IPTVIndex.** Varias consultas generadas apuntaban al mismo índice y lo
   descargaban/procesaban de nuevo. `WebIndex` cachea documento y extracción por URL de índice dentro del
   run: una descarga física y un documento procesado por URL, preservando procedencia.
4. **Métricas agregadas sin separación.** El informe no distinguía consultas, descargas, documentos, fuentes,
   canales extraídos/únicos y validados/exportados. `RunReport.Metrics` publica ahora las ocho magnitudes y
   cada `ProviderReport` conserva `downloads`, `processed_documents`, capacidades, disponibilidad,
   requisitos y error de inicialización.

## Implementación

- `internal/discovery/discovery.go`: `AvailabilityState` (`ready`, `ready_with_configuration`,
  `configuration_required`, `credentials_required`, `temporarily_unavailable`, `unsupported`),
  `Operational()`, `Requirement`, `RequirementReporter`, `AvailabilityReporter`, `ProviderMetrics`,
  `InitErrorReporter`, `ProviderAvailability`, `ProviderRequirements`.
- `internal/discovery/registry.go`: `BuildAll`, `Build`, `IDs`, `Has`, aislamiento de fallos por adaptador.
- `internal/discovery/webindex.go`: requisitos/actividad de `webindex`/`websearch`, caché por URL,
  `PublicIPTVIndexURL = "https://iptv-org.github.io/iptv/index.m3u"`, `{q}` y `{page}`, robots,
  `Retry-After` y transporte con guarda SSRF.
- `internal/discovery/run.go`: inventario de proveedores no operativos, ocho métricas, continuación tras
  `quota_exhausted` solo para el proveedor afectado.
- `internal/cli/discover.go`: registro de seis adaptadores, `BuildAll` por defecto, reporte de
  disponibilidad/requisitos en stderr, métricas de validación/exportación.
- `internal/config/discovery.go`: `providers` sin default fijo; `web_indexes` y `web_search_url` con
  validación http(s) y variables `IPTVSCAN_DISCOVERY_WEB_INDEXES` / `IPTVSCAN_DISCOVERY_WEB_SEARCH_URL`.

## Inventario y disponibilidad (corrida real 2026-12-23)

Corrida real sin lista de proveedores (`discovery.seeds=["iptv"]`, `max_documents=4`,
`max_documents_per_provider=1`, `max_channels=4`, `max_depth=1`, `provider_timeout=45s`), run
`ddc04a2a6998c4e41e249e6b4cba2dca`. Todos los adaptadores registrados aparecen en `report.json`:

| Adaptador | Capacidades | Disponibilidad | Requisito | Ejecutado | Consultas | Descargas | Documentos |
|---|---|---|---|---|---|---|---|
| `github` | `repository` | `ready` | — | sí | 1 | 2 | 2 |
| `gitlab` | `repository` | `ready` | — | sí | 1 | 2 | 2 |
| `hn` | `search` | `ready` | — | sí | 1 | 1 | 1 |
| `iptvindex` | `directory\|document\|public_index` | `ready` | — | sí | 1 | 1 | 1 |
| `webindex` | `directory\|document\|public_index` | `configuration_required` | `discovery.web_indexes` | no | 0 | 0 | 0 |
| `websearch` | `directory\|document\|public_index` | `configuration_required` | `discovery.web_search_url` | no | 0 | 0 | 0 |

Requisitos reportados literalmente al operador:

- `webindex`: `discovery.web_indexes` — «lista de URLs http(s) de índices, directorios, catálogos, blogs,
  foros o documentos públicos autorizados».
- `websearch`: `discovery.web_search_url` — «URL http(s) de un endpoint de búsqueda autorizado con
  marcadores {q} y opcionalmente {page}».

Mecanismos ejecutados automáticamente: `github`, `gitlab`, `hn`, `iptvindex`. Configuración pendiente:
`discovery.web_indexes` y `discovery.web_search_url`. No se inventó ningún endpoint ni se declaró operativo
un mecanismo no probado.

## Métricas del informe

```json
{
  "queries_executed": 4,
  "physical_downloads": 9,
  "processed_documents": 9,
  "unique_sources": 1,
  "extracted_channels": 11454,
  "unique_channels": 11453,
  "validated_channels": 4,
  "exported_channels": 0
}
```

- `physical_downloads` (9) = descargas de proveedores (2+2+1+1) + descargas del crawler (3);
  `processed_documents` (9) igual al total procesado.
- `iptvindex` produjo una **única descarga física y un único documento procesado** para su índice pese a la
  consulta generada, y aportó 11 454 canales extraídos (11 453 únicos tras deduplicar).
- Validación: 4 canales leídos, 0 exportables (`incompatible` 1, `unstable` 1, `indeterminate` 1,
  `unavailable` 1). El código de salida 1 corresponde a `app.Run` sin M3U exportable bajo D5/L5; el informe
  sí se publicó. La variabilidad de liveness de fuentes públicas explica estos estados y no se presenta como
  fallo del producto.
- Motivos registrados: `truncated=174`, `budget_exhausted=174`, `reference_limit=8`, `channel_limit=5476`,
  `channel_duplicate=5974`.

## Pruebas reales de red

Comando: `IPTVSCAN_REAL_NETWORK=1 CGO_ENABLED=0 go test ./internal/discovery -run TestRealNetwork -count=1 -v`.

| Test | Resultado observado |
|---|---|
| `TestRealNetworkGitHubProvider` | PASS: 5 candidatos, cuota `limit=10 remaining=8` |
| `TestRealNetworkGitLabProvider` | PASS: 5 candidatos, cuota `limit=500 remaining=499` |
| `TestRealNetworkHackerNewsProvider` | PASS: 5 candidatos, `downloads=1 docs=1` |
| `TestRealNetworkPublicIPTVIndexProvider` | PASS: 11 451 canales, `downloads=1 docs=1` |

Comprobaciones manuales previas de este ciclo: endpoint de Algolia para Hacker News respondió HTTP 200 JSON;
`https://iptv-org.github.io/iptv/index.m3u` respondió HTTP 200, `Content-Type: audio/x-mpegurl`, 2 612 988
bytes.

## Pruebas locales (no sustituyen evidencia real)

Cubren: registro automático y ausencia de lista fija, disponibilidad `ready`/`ready_with_configuration`/
`configuration_required`, requisitos exactos, inicialización automática de `ready`, ejecución independiente y
continuidad tras cuota agotada, deduplicación de descarga/documento del índice, trazabilidad de fuente,
crawler alimentado por mecanismos distintos con referencias recursivas HTML → M3U, pipeline L0–L5, métricas
de extremo a extremo y exportación compatible.

- `internal/discovery/capability_test.go`
- `internal/config/discovery_test.go`, `internal/config/config_test.go`
- `internal/cli/discover_test.go`
- `internal/e2e/phase041_test.go`

## Limitaciones y pendientes

- N-04 sigue **PENDING**: `go test -race` no corre en este entorno `android/arm64`/PRoot (ver
  `docs/operatividad/bloqueo-race-arm64.md`).
- `webindex` y `websearch` permanecen `configuration_required` en esta corrida; su operación con endpoints
  declarados está probada localmente, no con una fuente externa configurada en este ciclo.
- Los mecanismos públicos operativos sin configuración son los cuatro `ready`; no se afirma soporte de
  motores de búsqueda genéricos ni índices adicionales no evaluados.
- La liveness de fuentes públicas varía entre corridas; los estados observados no son disponibilidad
  permanente.
## Verificación final de la publicación v0.5.0 (2026-12-24)

- `gofmt -l .` vacío; `go vet ./...` sin hallazgos; `git diff --check` limpio.
- `CGO_ENABLED=0 go test ./... -count=1` verde en todas las paqueterías; pruebas dirigidas de registro,
  disponibilidad/requisitos, continuidad por cuota, deduplicación de índice, crawler alimentado por varios
  mecanismos y exportación e2e (`phase041`) en PASS.
- Build de producción con `CGO_ENABLED=0` y `-trimpath`; `iptvscan version` del binario del tag responde
  `iptvscan 0.5.0`; `make build` sin tag inyecta `0.5.0-dev` y con `BUILD_VERSION=0.5.0` responde
  `iptvscan 0.5.0`.
- `gga run --no-cache` sobre el cambio completo: `STATUS: PASSED`.
- `go test -race` continúa **PENDING (N-04)** por la limitación del entorno `android/arm64`/PRoot; no se
  declara aprobado.
