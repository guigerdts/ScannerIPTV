# Fase 3 — Validación funcional real y pruebas end-to-end

> **ESTADO VIGENTE (2026-12-16):** fase implementada y probada localmente; `-race` verificado en CI Linux.
> A5 se verificó en su alcance local (URLs remotas y Xtream con servidores propios) y la ejecución contra
> fuentes externas autorizadas queda a cargo del operador. La comprobación en un reproductor externo es
> opcional y no es criterio de aceptación. Las menciones históricas de este ticket (A5/A16/A17, W3U sin
> soporte, `-race` local) se conservan como registro de la fecha.

Objetivo: demostrar comportamiento funcional verificable con medios reales, servidores de prueba propios y el
CLI real, sin fuentes externas no autorizadas. Rama: `main` (repo publicado 2026-12-14). Runner: `go test ./...`.

## Specs

- S1. `SPEC.md` inmutable (sha256 `6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790`).
- S2. Conservar D1–D8, en particular D3 (ffprobe solo L4, sin red) y D5 (exportación).
- S3. Ninguna prueba externa se ejecuta sin fuente autorizada; se marca `BLOQUEADA POR FALTA DE FUENTE`.
- S4. Medios reales generados con ffmpeg en `t.TempDir()`; nunca mocks para demostrar avance.
- S5. Cubrir M3U, HLS (TS/fMP4/master), MPEG-TS/fMP4 directo, DASH, Xtream local, XMLTV, W3U y DRM.
- S6. Demostrar L0–L5 con casos de fallo: DNS, connect, TLS, timeout, 4xx/5xx, truncado, SSRF, presupuesto.
- S7. Demostrar los nueve estados y las advertencias `metadata`/`playback`.
- S8. Demostrar D5: default, `--include-warnings`, `--strict`, ambos flags → exit 2.
- S9. Flujos A–I de extremo a extremo con relectura independiente del M3U publicado.
- S10. Seguridad: SSRF (incluye recursos secundarios), credenciales, journal redactado, temporales, ffprobe.
- S11. Reauditoría crítica posterior a las pruebas, correcciones y segunda validación completa.
- S12. Informe consolidado A–J con evidencia reproducible; sin declarar lo no demostrado.

## Tasks

- T1 inspección inicial y matriz de formatos — inline — completado — S1, S2
- T2 arnés E2E con medios reales (`internal/e2e`) — inline — completado — S4, S5
- T3 flujos A–I — inline — completado — S5, S9
- T4 L0–L5 y clasificación — inline — completado — S6, S7
- T5 D5 y seguridad — inline — completado — S8, S10
- T6 rendimiento y estabilidad — inline — completado — S11
- T7 reauditoría crítica y correcciones — delegado (2 revisores read-only) — completado — S11
- T8 segunda validación y documentación — inline — completado — S11, S12

## Log

L1 (2026-12-13, usuario): "ORDEN MAESTRA — FASE 3: VALIDACIÓN FUNCIONAL REAL Y PRUEBAS END-TO-END DE
SCANNER IPTV". Fase 2 aceptada; se autoriza la Fase 3 completa sin aprobaciones intermedias.

L2 (2026-12-14): Defecto real corregido — la guarda SSRF envolvía cualquier fallo de
`Guard.Check` como `ClassUnsupported`, de modo que un DNS inexistente se clasificaba
`incompatible` en vez de `network_error`. Se separó con `classifyGuardError`: DNS→red,
destino interno→`ssrf.blocked`. Regresión: `TestClassifyGuardErrorDNS` + subtests E2E
`dns_falla`/`timeout`. `TestLadderTimeout` era un error de configuración de la prueba
(timeouts > `retry.total_timeout`), no del producto.

L3 (2026-12-14): Añadidos `d5_test.go` (matriz D5: default solo FUNCIONAL,
`--include-warnings`, `export.include_warnings`, `--strict` anula, ambas banderas→exit 2),
`security_test.go` (redirect/variante HLS/segmento DASH a IP privada bloqueados; journal
sin userinfo/query/rutas sensibles), `benchmark_test.go` (5000 entradas) y
`unsupported_test.go` (W3U rechazado con `w3u.unsupported`, no como canal muerto; se añadió
el aviso preciso en `app.Run`). Todo verde con `go test ./...`.

L4 (2026-12-14): Reauditoría crítica (dos revisores read-only, seis áreas). Hallazgos
corregidos: **CRÍTICO** barrera ffprobe solo por cadena → ahora es sensible al contenido
(`fileLooksLikeManifest`: `#EXTM3U`, `#EXT-X-`, `<?xml`, `<MPD`, BOM) más
`-protocol_whitelist file`; regresión `TestProbeRejectsManifestContent` +
`TestFileLooksLikeManifestDistinguishesMedia`. **ALTO-1** HLS fMP4 no alcanzaba L5 (el
`#EXT-X-MAP` no se anteponía en L5): `l5Segments` recibe `initURI` y lo antepone en la rama
normal y en la de discontinuidad; regresión `TestFlowC2_HLSfMP4` (RED `indeterminate` →
GREEN). **ALTO-2** HLS/DASH nunca se revalidaban (`continuable=false`): se añadió
`revalidateManifest` por tipo (master/media/DASH) que re-pide manifiesto y segmentos y
re-mide L5 sin ffprobe (D3), mapeando fallo de recurso→`stability.failed`/`unstable`,
`units==0`→`advance.budget_exhausted`/`indeterminate`; regresión
`TestStabilityManifestBecomesUnstable`. **MEDIO-1** DRM declarado solo en la media playlist
de un master no se detectaba: se comprueba `media.DRM` tras `ParseMedia`; regresión
`TestFlowC3_MasterMediaDRM`. **MEDIO-2** `http_status` reintentable (429/5xx) agotado daba
`format_error`: ahora `network_error` (doc 03 §3); subtest `http_500` en la escalera.
**MEDIO-3** la carga de fuentes remotas no tenía plazo total: cada `source.Load` se envuelve
con `retry.total_timeout`. **MEDIO-4** `transport.dns_timeout` no acotaba la resolución: se
envuelve con `context.WithTimeout`; `TestGuardHonorsDNSTimeout`. `limits.probe_output_bytes`
quedó cableado (`media.Settings.OutputBytes`, 256 KiB). Hallazgos BAJOS (reenvío de
`#EXTHTTP` cross-host, rename tras cancelar en Publish, `RandomHex` constante ante fallo de
`rand`) se documentan como deuda técnica, sin cambios tardíos.

L5 (2026-12-14): Segunda validación completa. `gofmt -l internal cmd` vacío; `go vet ./...`
limpio; `CGO_ENABLED=0 go test ./... -count=1` verde en los 21 paquetes con pruebas (incl. `internal/e2e`
68.9 s); `make cover` y `make test` verdes; `make build` regenera `bin/iptvscan`;
`SPEC.md` sha256 `6da42f65…3790` intacto. Benchmarks (`-benchtime=3x`):
`BenchmarkParseLargePlaylist` 38.8 ms/op (15.5 MB/s, 5000 entradas) y
`BenchmarkVerifyOutput` 33.2 ms/op (18.1 MB/s). `make race` sigue no soportado en
`android/arm64` (bloqueado, no aprobado). Sin fuentes externas autorizadas: validación
externa (Xtream real, IPTV real, A5/A16/A17) queda `BLOQUEADA POR FALTA DE FUENTE
AUTORIZADA`; W3U sigue sin soporte real.
