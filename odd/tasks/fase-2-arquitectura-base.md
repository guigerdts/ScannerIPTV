# Fase 2 — Arquitectura base y contratos ejecutables

> **ESTADO VIGENTE (2026-12-16):** fase implementada y probada localmente; `-race` verificado en CI Linux
> (runs 49724028944 y 49759992119); W3U es formato no soportado con motivo explícito (sin adaptador, no
> bloquea el cierre). Las menciones históricas de este ticket se conservan como registro.

Objetivo: implementar la base ejecutable del scanner en Go 1.27 (stdlib, sin CGO), con contratos de Fase 1,
pruebas y evidencia reproducible.
Rama: `main` (repo publicado 2026-12-14; ver `README.md` §14). Runner: `go test ./...`.

## Specs

- S1. `SPEC.md` permanece inmutable (sha256 `6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790`).
- S2. Implementar exactamente los contratos aprobados de `docs/fase-1/01-contratos.md`, sin una segunda versión.
- S3. Detección por contenido: M3U/M3U8, HLS master/media, DASH MPD, MPEG-TS, XMLTV, DirectStream, Xtream.
- S4. Parser M3U: `#EXTM3U`, `#EXTINF`, atributos ordenados, directivas preservadas, `RawEXTINF`, `RawURL`
  vs `URL`, relativas resueltas, entradas incompletas contadas, `Channel.Seq` determinista.
- S5. Detección HLS master/media y parsing de manifiestos HLS y DASH.
- S6. Transporte `net/http` con timeouts, límites, redirecciones controladas, reintentos, semáforo por host,
  cancelación, SSRF y `transport.allow_loopback`.
- S7. Validación L0–L5 sin saltos; ffprobe solo en L4 y nunca repetido; L5 con lector propio.
- S8. Estados: los nueve aprobados; `functional*` exige L5; `metadata` nunca degrada; D5 exacta.
- S9. Exportación M3U UTF-8, orden determinista, URL íntegra, escritura temporal, verificación
  independiente y publicación atómica.
- S10. Journal `run.json` / `events.jsonl` / `summary.json` (+ `state.jsonl` opcional) con redacción por
  denegación.
- S11. Pruebas unitarias e integración con servidores locales; comandos `gofmt`, `go vet`, `go test`,
  `-race`, `-cover`.
- S12. Informe final con hallazgos y correcciones, sin declarar capacidades no demostradas.

## Tasks

- T1 contratos (`internal/contract`) — inline — ✅ hecho — S2
- T2 detección (`internal/detect`) — inline — ✅ hecho — S3
- T3 parser/escritor M3U (`internal/m3u`) — inline — ✅ hecho — S4, S9
- T4 transporte y SSRF (`internal/transport`, `internal/urlutil`) — inline — ✅ hecho — S6
- T5 media L4/L5 (`internal/media`) — inline — ✅ hecho — S7
- T6 validación (implementada en `internal/app`, no en `internal/validate`) — inline — ✅ hecho — S7
- T7 clasificación (`internal/classify`) — inline — ✅ hecho — S8
- T8 configuración (`internal/config`) — inline — ✅ hecho — S6, S10
- T9 journal (`internal/journal`) y publicación atómica (`internal/atomicfile`) — inline — ✅ hecho — S10, S9
- T10 jobs y orden (`internal/jobs`) — inline — ✅ hecho — S8, S9
- T11 adaptadores HLS/DASH/Xtream/W3U/XMLTV (`internal/adapters/...`, `internal/epg`) — inline — ✅ hecho
  (W3U: adaptador de detección/nombre; **formato no soportado** con motivo explícito, sin adaptador real) — S3, S5
- T12 app + CLI + `cmd/iptvscan` — inline — ✅ hecho — S1–S11
- T13 pruebas globales, revisión crítica y correcciones — inline — ✅ hecho — S11, S12
- T14 cierre Fase 2: `.gitignore`, `ffprobe` sin red (barrera SSRF) y relación L4/L5 — inline — ✅ hecho — S6, S7

Evidencia de T1–T13: `make test` verde (20 paquetes `ok`), `go vet ./...` limpio, `gofmt -l .` vacío,
`make build` produce `bin/iptvscan` (ELF aarch64, `CGO_ENABLED=0`). `make race` bloqueado por entorno
(`-race` no soportado en `android/arm64`). Cobertura por paquete en el informe final de Fase 2.

## Log

L1 (2026-12-13, usuario): "ORDEN MAESTRA — FASE 2: CONSTRUCCIÓN DE LA ARQUITECTURA BASE DE SCANNER IPTV".
Fase 1 aprobada; autorización para implementar, probar, revisar, corregir e informar sin aprobaciones
intermedias; sin git init; sin tocar SPEC.md; sin dependencias externas.

L2 (2026-12-13): entorno medido. `go version go1.27.4 android/arm64`, CGO disponible (se construye con
`CGO_ENABLED=0`), `ffprobe 9.0.2`, 8.4 GB libres, 12 documentos y 0 archivos de código.

L3 (2026-12-13): revisión crítica read-only en dos frentes (seguridad/redacción y lógica/clasificación).
Resultado: 3 CRÍTICO, 3 ALTO, 12 MEDIO, 14 BAJO. Corregidos CRÍTICO-1..3 y ALTO-1..3; MEDIO en alcance
también corregidos. Un MEDIO del revisor (ClassLimit→indeterminate) fue **rechazado** por contradecir
`fase-1/03` §3 (límite de bytes = `format_error`).

L4 (2026-12-13, correcciones aplicadas):
- `contract.Advance.Satisfies` exige `Gaps == 0`; un salto de timestamps **no explicado** nunca alcanza L5.
  Un salto **declarado** (`EXT-X-DISCONTINUITY`) mide solo el segmento posterior y emite
  `play.timestamp_discontinuity` (advertencia de reproducción, doc 02 §1.1).
- Sniff acotado (`sniffBytes = 32 KiB`): un stream en vivo infinito ya no bloquea la detección.
- DRM declarado (HLS `#EXT-X-KEY`/`#EXT-X-SESSION-KEY` con `METHOD != NONE`, DASH `<ContentProtection>`)
  → `incompatible`.
- `revalidate` elimina la evidencia L5 de la primera ventana (ALTO-1) y distingue cancelación, timeout,
  fallo de red (`unstable`) y falta de evidencia (`indeterminate`) (ALTO-2).
- DASH mide L5 sobre `MediaSegments()` (sin init) y L4 sobre init+media concatenados (ALTO-3).
- Duplicados exactos: se emite `meta.duplicate_url` y se cuenta en el resumen; nunca se descartan en silencio.
- Watchdog de `jobs` devuelve `timeout` reintentable (no `cancelled`) aunque la tarea devuelva un valor
  parcial.
- SSRF: además de loopback/privadas/link-local/multicast, se rechazan CGNAT, `0.0.0.0/8`, `240/4`,
  TEST-NET 1–3, benchmarking y NAT64.
- `transport.max_redirects` se respeta exacto y `0` significa no seguir redirecciones (antes se coercionaba
  a 10).
- `RetryPolicy.backoff` protege `rand.Rand` con mutex (se comparte entre workers).
- Cuerpo HTTP con vigilante de inactividad (`net.read_timeout`): un servidor que gotea o se detiene ya no
  retiene la corrida; `ResponseHeaderTimeout` solo cubría cabeceras.
- Regresiones añadidas: DRM HLS/DASH, `MediaSegments`, sniff acotado, revalidate (3 estados), discontinuidad
  declarada, límite de redirecciones exacto, duplicado contado, watchdog con valor parcial, cuerpo inactivo.

L5 (2026-12-13, validación final): `gofmt -l .` vacío; `go vet ./...` sin hallazgos; `go test ./... -count=1`
20 paquetes `ok`; `make test` y `make build` EXIT=0 (`bin/iptvscan`, ELF aarch64, `CGO_ENABLED=0`);
`make race` BLOQUEADA POR ENTORNO. `SPEC.md` re-verificado con sha256
`6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790`. Sin `git init`, sin commit, sin
publicación. Fase 2 queda **pendiente de revisión del usuario**.

L6 (2026-12-13, usuario): "AJUSTE FINAL DE FASE 2 — GITIGNORE Y CIERRE DEL RIESGO FFPROBE/SSRF". Sin nueva
auditoría ni ampliación de alcance.

- `.gitignore` nuevo: `/bin/`, `/runs/`, `/ListaIPTV.m3u`, `/config.local.json`, `*.test`, `*.prof`, `*.out`,
  `coverage.txt`, `coverage.html`. No excluye código, docs, `odd/` ni fixtures.
- **ffprobe sin red (resuelve el riesgo SSRF).** `contract.ProbeRequest` pasa a `{File string}`; el prober
  rechaza cualquier entrada con `://` (`probe.remote_input_rejected`) y exige un archivo local existente
  (`probe.no_input`). El validador escribe con nuestro transporte un archivo temporal con los bytes ya
  filtrados por guarda SSRF, redirecciones y límites: `l4File`, `l4Media` (primer segmento + `#EXT-X-MAP`),
  `l4Bytes` (init+media, prefijo directo). ffprobe ya no recibe URL ni cabeceras, así que no puede alcanzar
  destinos internos, seguir redirecciones ni pedir recursos secundarios. D3 intacto: solo L4, una invocación.
- **Regresión evitada en el camino:** la muestra de L4 para streams directos usa `getPrefix` (lectura
  acotada tolerante a truncamiento). Con `ReadLimited`, todo canal en vivo >256 KiB habría caído en
  `probe.no_input` → `indeterminate`.
- **L4/L5 aclarado** en README §8 y `fase-1/02` §1.2: L4 aporta ≥`min_tracks` pistas decodificables; L5
  aporta avance real medido por parser propio; L4 es puerta de L5; ffprobe ausente ⇒ `indeterminate`;
  el veredicto funcional no se apoya en la evidencia de ffprobe pero sí exige que L4 se ejecute.
- Pruebas nuevas: `TestProbeRejectsRemoteInput`, `TestProbeRejectsMissingInput`,
  `TestL4ReceivesLocalFileOnly`, `TestL4ToleratesLongLiveStream`, `TestParseMediaReadsInitMap`,
  `TestParseMediaWithoutInitMap`. Validación: `gofmt -l .` vacío, `go vet ./...` limpio, `go test ./...`
  20 paquetes `ok`, `make test` EXIT=0, `make build` EXIT=0. `SPEC.md` sin cambios (sha256 re-verificado).
- **Riesgo residual que permanece:** el archivo temporal de L4 vive en `$TMPDIR` mientras dura la
  invocación; contiene bytes de media, no credenciales (las URLs y cabeceras ya no se pasan al proceso).
