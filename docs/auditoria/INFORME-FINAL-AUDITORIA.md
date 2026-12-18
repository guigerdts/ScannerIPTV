# Informe final de auditoría técnica — ScannerIPTV

## 1. Portada, fecha, HEAD y estado del working tree

| Campo | Valor |
|---|---|
| Fecha de auditoría | 2026-12-16 |
| Alcance | Auditoría técnica final de solo lectura (código, pruebas, documentación y contratos) |
| Repositorio | `/root/ScannerIPTV` (`guigerdts/ScannerIPTV`) |
| Rama | `main` |
| HEAD | `1090fd3c84abdc401b00ca0837896a154f26214f` |
| Estado del working tree al inicio | Limpio (`git status --short` vacío) |
| Único cambio permitido y realizado | Creación de `docs/auditoria/INFORME-FINAL-AUDITORIA.md` |
| Entorno | Ubuntu 25.10 PRoot sobre Termux, `aarch64`, 8 núcleos, 7.4 GB RAM con swap, `/` al 97 % |
| Toolchain | `go version go1.27.4 android/arm64`; `ffmpeg`/`ffprobe` 9.0.2 (Termux) |
| Modo | Solo lectura: sin correcciones, sin instalación de dependencias, sin descubrimiento externo, sin commit ni push |

No se sobrescribió ninguno de los informes previos existentes en `docs/auditoria/`
(`2026-12-14-informe-auditoria-producto.md`, `2026-12-14-informe-final-fase-0-ampliada.md`,
`2026-12-14-propuesta-cambio-spec.md`).

## 2. Resumen ejecutivo

**Veredicto: APROBADO CON OBSERVACIONES.**

La base implementada es sustancialmente conforme a `SPEC.md` v2, a los contratos de Fase 1
(`docs/fase-1/`) y a los contratos de descubrimiento de Fase 1 bis (`docs/fase-1-bis/`):

- La suite local completa pasa: `CGO_ENABLED=0 go test ./... -count=1` → **exit 0**, 22 paquetes `ok`,
  413 pruebas `PASS`, 0 `FAIL`, 2 `SKIP` (pruebas de red real deshabilitadas por variable de entorno).
- `CGO_ENABLED=0 go vet ./...` → **exit 0**, sin salida.
- `go test -race ./... -count=1` **no es ejecutable en este entorno** (`-race is not supported on
  android/arm64`, exit 2); es una limitación de entorno documentada (`docs/operatividad/bloqueo-race-arm64.md`,
  `docs/operatividad/2026-12-15-bloqueos-externos.md`), con CI Linux `.github/workflows/race.yml` reportado
  en verde sobre `c6d914c` y sin diferencias de código entre `c6d914c` y `HEAD`.
- El descubrimiento autónomo está implementado (`internal/discovery`, `iptvscan discover`) y cuenta con
  evidencia real documentada el 2026-12-15 (`docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`):
  A-D1, A-D7 y A-D8 verificados; A-D6 observado; A-D9 aplicado (exportación regida solo por D5/L5).

Observaciones relevantes (detalladas en §11–§12):

1. **DEF-01 (ALTO)** — La ruta L5 con discontinuidad declarada mide **un solo segmento** (`segs[1]`),
   contradiciendo la regla normativa de "≥ 2 segmentos distintos" y "un solo segmento no demuestra avance"
   (`docs/fase-1/02-estados-y-advertencias.md:40,51,65`). La prueba `TestL5SegmentsDeclaredDiscontinuity`
   consolida esa conducta con un fixture sintético de un segmento.
2. **DEF-02 (MEDIO)** — En la ventana de revalidación, `fetchManifestSegments` solo reconoce
   `Discontinuity` en `segs[1]`; una discontinuidad declarada en `segs[2+]` se concatena y su salto de
   timestamps cuenta como gap, lo que puede producir un falso `INESTABLE` (`advance.discontinuity`) y no
   emite `play.timestamp_discontinuity`.
3. **DEF-03 (MEDIO)** — 6 de los 8 códigos `play.*` declarados en `contract.go` no se emiten en ninguna
   ruta ni tienen prueba productora; el documento 02 §7 exige "sin prueba que lo produzca, el código no existe".
4. **DEF-04 (MEDIO)** — Existen cotas (`MaxDepth` en `consumeDocument`, `MaxCandidates` en
   `expandRepository` y en el bucle de proveedores) que cortan sin registrar rechazo/omisión, contradiciendo
   el principio de "ningún descarte silencioso" (`run.go:727-729`, `README.md:586-589`) y A-D5 (no marcado).
5. **DEF-05 / DEF-06 (BAJO, documental)** — Checkboxes de aceptación en `README.md` §15 desactualizados y
   nombres de pruebas obligatorias del documento 02 que no coinciden con los tests reales.

No se identificó ningún defecto que invalide la barrera SSRF (`ffprobe` solo con bytes locales), la
propagación de cabeceras cross-origin, la matriz D5 de exportación, la escritura atómica ni la
clasificación de estados. El veredicto es **APROBADO CON OBSERVACIONES** porque las desviaciones
normativas de L5/discontinuidad (DEF-01, DEF-02) y la cobertura parcial de advertencias (DEF-03) deben
corregirse o documentarse explícitamente antes de declarar el contrato L5 "cerrado sin matices"; no son
bloqueantes para el estado funcional actual dado que la suite y las corridas reales existen y no hay
regresión crítica confirmada en el flujo principal.

## 3. Alcance y metodología

**Alcance:**

- Código de producción bajo `cmd/` e `internal/` (23 paquetes listados por `go list ./...`; 22 con pruebas).
- Documentación normativa mínima: `README.md`, `SPEC.md`, `AGENTS.md`,
  `docs/fase-1/{01-contratos,02-estados-y-advertencias,03-reglas-de-funcionamiento}.md`,
  `docs/fase-0/`, `docs/fase-1-bis/`, `docs/operatividad/` e informes previos de `docs/auditoria/`.
- Verificación específica de la discrepancia `EXT-X-DISCONTINUITY` en L5:
  `internal/app/validator.go`, `internal/app/validator_test.go`, `internal/e2e/d5_test.go`,
  `internal/media/advance.go`, `internal/adapters/hls/{hls.go,hls_test.go}` y la documentación L5.

**Metodología (solo lectura):**

1. Lectura de estado del repositorio (`git rev-parse HEAD`, `git branch --show-current`,
   `git status --short`, `git diff --stat`) y de la documentación normativa.
2. Inspección directa de código con `nl -ba`/`sed -n` y grep acotado (caudal de evidencia controlado),
   sin modificar archivos.
3. Ejecución de las verificaciones permitidas con `CGO_ENABLED=0`:
   - `go vet ./...` → exit 0, salida vacía (log `/tmp/opencode/audit_go_vet.log`, 0 líneas).
   - `go test ./... -count=1` → exit 0, 22 `ok`, 1 paquete sin tests (log `/tmp/opencode/audit_go_test.log`).
   - `go test ./... -count=1 -v` → exit 0, 413 `PASS`, 0 `FAIL`, 2 `SKIP`
     (log `/tmp/opencode/audit_go_test_v.log`).
   - `go test -race ./... -count=1` con `CGO_ENABLED=1` → exit 2, no soportado en `android/arm64`.
   - Pruebas focalizadas: `TestL5SegmentsDeclaredDiscontinuity` (PASS) y `TestD5ExportMatrix` (PASS).
4. Lectura de evidencia operativa real fechada el 2026-12-15 y de los bloqueos externos documentados.
5. Registro de hallazgos con severidad, archivo/líneas, evidencia, conducta actual/esperada, impacto,
   prueba, recomendación y criterio verificable de cierre. No se corrigió nada.

**Limitaciones de la auditoría:** no se ejecutó `go test -race` local (entorno), no se re-ejecutó
descubrimiento real contra Internet ni pruebas de red real (`IPTVSCAN_REAL_NETWORK=1`), no se hizo
cambio de código ni de configuración, y no se midió cobertura (`make cover`) ni latencia/consumo reales
distintos de los datos documentados.

## 4. Estado arquitectónico

El proyecto es un monolito modular Go sin backend propio, ejecutable localmente en Termux/aarch64:

- `cmd/iptvscan`: CLI (`scan`, `discover`, `playlist`/auxiliares según `--help`) y aviso oficial de
  responsabilidad (`internal/cli/notice.go`).
- `internal/cli`: parsing de flags, `--config`, `--input`, `--include-warnings`, `--strict`,
  subcomando `discover` (`--providers`, `--dry-run`, `--resume`, `--export`, `--report`).
- `internal/config`: configuración JSON validada antes de abrir red o crear directorio de corrida.
- `internal/source`, `internal/detect`, `internal/adapters/{hls,dash,m3u,xtream,w3u}`: detección por
  contenido (no por extensión), parsing de listas M3U, manifiestos HLS/DASH/XMLTV, Xtream y rechazo
  explícito de W3U como formato no soportado (`w3u.unsupported`).
- `internal/transport`: cliente HTTP/TLS con `guardedDial` (validación de cada IP resuelta y fijación de
  IP), redirecciones acotadas, saneado de cabeceras cross-origin y clasificación de errores.
- `internal/app`: pipeline `validate` → `inspect` (L0–L5) → `Classify` → revalidación de estabilidad
  (`revalidate`/`revalidateManifest`) → journal; `validator.go` concentra `l5Segments`, `l5Bytes`,
  `measureBytes`, `fetchManifestSegments`, `applyRevalidation`.
- `internal/media`: `AdvanceReader` (parser propio de avance de media para L5, sin `ffprobe`) y `probe`
  (`ffprobe` solo para L4 con archivo local).
- `internal/classify`: mapeo evidencia→estado (9 estados, precedencia congelada) y matriz D5 `Export`.
- `internal/m3u`, `internal/atomicfile`, `internal/epg`, `internal/journal`, `internal/jobs`,
  `internal/contract`, `internal/apperr`: contrato, serialización M3U extendida + verificación
  independiente, publicación atómica con `rename` como punto de confirmación, XMLTV auxiliar, journal
  redactado y semáforo global de procesos multimedia (`jobs.media_procs`).
- `internal/discovery`: motor de descubrimiento autónomo — proveedores (`github`, `gitlab`), motor de
  consultas (`qr`), BFS con frontier persistente, política de acceso (robots/ToS), extractor HTML/M3U,
  ingesta/procedencia redactada, integración aditiva con `app` (`Options.Channels`) y `--resume`.
- `internal/e2e`: pruebas de integración locales con servidores HTTP de loopback y fixtures generados con
  `ffmpeg` (sin red externa).

Separación de capas observada: transporte/seguridad, adaptadores de formato, motor de avance/medición,
clasificación y exportación están desacoplados por `internal/contract`; el principio "`ffprobe` nunca
recibe URL" se mantiene (`internal/media/probe.go:170,184` `probe.remote_input_rejected`, con pruebas en
`internal/media/media_test.go:296,335`).

## 5. Matriz de cumplimiento de SPEC.md

### 5.1 Criterios de modalidad A — descubrimiento (`SPEC.md` §22.2)

| Criterio | Estado en `SPEC.md` | Verificación en esta auditoría | Resultado |
|---|---|---|---|
| A-D1 Descubrimiento real | `[x]` verificado (2026-12-15) | Evidencia documentada: 24 consultas reales con `github` y `gitlab` sin `--input`/mock; código de proveedores y motor de consultas presente y probado localmente | **Cumple (evidencia documental real)** |
| A-D2 Expansión recurrente acotada | `[ ]` | BFS con límites (`max_depth`, `max_candidates`, `max_documents`, etc.) implementado y probado; sin embargo hay cortes silenciosos en cotas (DEF-04) y el checkbox permanece abierto | **Parcial (implementado, trazabilidad de cortes incompleta; A-D2 abierto)** |
| A-D3 H1–H9 distinguidos y registrados | `[ ]` | Motivos/estados de fronteira y tipos de extracción existen en `internal/discovery`; el criterio sigue sin marcar en SPEC | **No demostrado como cierre formal** |
| A-D4 Política de acceso (robots/ToS) | `[ ]` | Módulos de política de acceso y pruebas locales existen; sin re-ejecución real en esta auditoría | **No demostrado como cierre formal** |
| A-D5 Procedencia y descartes redactados/trazables | `[ ]` | Procedencia per-canal y fuente verificado (`ingest.go`, `run.go:1019-1061`, docs 06/07); redacción D6 aplicada; pero DEF-04 deja cortes sin registrar y el checkbox está abierto | **Parcial (DEF-04)** |
| A-D6 Solo exporta descubiertos con L5 bajo D5 | `[x]` observado | Matriz D5 verificada por `TestD5ExportMatrix` y `classify.Export`; observado en corrida real solo `functional` exportado | **Cumple (observado)** |
| A-D7 Extracción real | `[x]` verificado (2026-12-15) | 2291 canales extraídos con URL íntegra en corrida real documentada; extractor y pruebas locales | **Cumple (evidencia documental real)** |
| A-D8 Validación multimedia real | `[x]` verificado (2026-12-15) | `advance.ok` (L5) sobre fuentes descubiertas en dos corridas reales documentadas; `AdvanceReader` propio | **Cumple (evidencia documental real)** |
| A-D9 Responsabilidad del usuario | `[x]` | Aviso oficial en CLI y README (`internal/cli/notice.go`); exportación regida solo por D5/L5, sin compuerta de derechos | **Cumple** |

### 5.2 Criterios conservados de v1 (`SPEC.md` §22.1 / README §15)

| Bloque de criterios | Evidencia de implementación/pruebas | Estado auditoría |
|---|---|---|
| Ejecución local Termux/aarch64; independencia sin backend | `cmd/iptvscan`, sin dependencias de servicios propios; suite local pasa | Cumple (A1 implícito; checkbox README sin marcar, DEF-05) |
| Detección por contenido (no extensión) | `internal/detect` + pruebas; `TestFlowD2`/detección por sniff | Cumple funcionalmente (A2 sin marcar en README) |
| M3U/M3U8/extendidas y distinción lista/manifiesto/TS/XMLTV | `internal/adapters/hls`, `dash`, `m3u`, `internal/detect`; e2e flows | Cumple funcionalmente (A3, A6 sin marcar) |
| W3U formato no soportado con motivo explícito | `internal/adapters/w3u` (`w3u.unsupported`), pruebas que exigen el motivo y que no se presente como pendiente | Cumple (A4 marcado) |
| URLs remotas HTTP/S y Xtream | `internal/source`, `internal/adapters/xtream`, servidores locales de prueba; `TestFlowF_XtreamLocal` | Cumple localmente (A5 marcado) |
| Validación multimedia real (L5 con parser propio) | `internal/media/advance.go`, `validator.go`; e2e con `ffmpeg`/`ffprobe`; observaciones DEF-01/02 | Cumple en flujo general con observaciones en discontinuidad (A8 sin marcar) |
| Normalización de metadatos y XMLTV auxiliar | `internal/app/app.go` meta warnings, `internal/epg`; `TestFlowG_XMLTVMetadataWarnings` | Cumple (A7, A14 sin marcar) |
| Reintentos, límites, fallos temporales vs permanentes | `internal/transport`, `internal/app`, `internal/discovery`; pruebas de retry/backoff | Cumple funcionalmente (A9, A10 sin marcar) |
| Listas grandes con consumo controlado | Límites configurables (`limits`, `discovery`), streaming/parsers acotados; sin prueba de carga real en esta auditoría | Parcial/no re-demostrado en escala (A11 sin marcar) |
| M3U extendido UTF-8 atómico + verificación sintáctica propia | `internal/m3u` (`Write`/`Verify`), `internal/atomicfile` (`rename` commit point, verify); pruebas de concurrencia y fallo | Cumple (A12, A13 sin marcar) |
| Exportación solo de canales que superaron validación (D5) | `classify.Export` + `TestD5ExportMatrix` + `m3u.HasUnsupported` | Cumple (A15 sin marcar) |
| Pruebas automatizadas y documentadas | `go test ./...`, `go vet`, CI race Linux documentado; 2 skip de red real | Cumple (A18 sin marcar) |
| Sin dependencia/modificación de terceros | `go.mod` sin paquetes de reproductores; solo `golang.org/x/net` y stdlib | Cumple (A19 sin marcar) |
| Sin defectos críticos ocultos ni capacidades sin evidencia | Los hallazgos DEF-01..04 son observaciones con evidencia; no se halló defecto crítico de seguridad/exportación | Cumple con observaciones (A20 sin marcar) |

## 6. Matriz de cumplimiento L0–L5

Según `docs/fase-1/02-estados-y-advertencias.md` §1 y checklist §1.1:

| Nivel | Qué debe probar | Implementación observada | Pruebas | Veredicto |
|---|---|---|---|---|
| L0 Transporte | DNS resuelto + TCP/TLS establecido en timeout | `internal/transport` (`guardedDial`, TLS), evidencia `net.*` | `transport_test.go`, `origin_test.go`, e2e de red local | Cumple |
| L1 HTTP | Status interpretable; 2xx o redirección seguida hasta límite | `transport.GetDetailed`, `CheckRedirect` hasta `max_redirects`, clasificación de status | `TestGetStatusClassification`, `TestRedirectLimit`, `TestGetRespectsRetryAfter` | Cumple |
| L2 Estructura | El cuerpo parsea como lista, master/media HLS, MPD, TS o XMLTV según detección | `internal/detect` + adaptadores; sniff acotado y relectura de manifiestos truncados | `internal/detect/*_test.go`, `adapters/hls/hls_test.go`, `adapters/dash`, `m3u` | Cumple |
| L3 Recursos | Recursos referenciados accesibles (segmentos/variantes/init) sin fetch no acotado | `validator.inspect` + `fetchInit`/`fetchManifestSegments` con límites `limits.*`; redirecciones y cabeceras seguras | e2e `flows`, `crossorigin_test.go` | Cumple |
| L4 Probe (ffprobe local) | `ffprobe` sobre bytes locales ya descargados (nunca URL), sin red | `internal/media/probe.go` con `probe.remote_input_rejected`; `l5Bytes` no re-invoca `ffprobe` | `media_test.go:296,335`, `validator_test.go` | Cumple |
| L5 Avance real | Avance de media medido por parser propio (`AdvanceReader`), ≥ `advance_min_units`, delta ≥ `advance_min_media`, `Gaps == 0`; ventana `max(advance_window, 2×target)` | `validator.l5Segments`/`l5Bytes`/`measureBytes`, `media/advance.go`; `contract.Advance.Satisfies` | `TestL5SegmentsDeclaredDiscontinuity`, e2e `TestFlowA_M3UFunctionalHLS`, `TestD5ExportMatrix`, pruebas `internal/media` | Cumple con observaciones (DEF-01, DEF-02) |

Reglas de medición de §1.1 contrastadas:

- Ventana efectiva `max(advance_window, 2 × EXT-X-TARGETDURATION)` acotada por `advance_window_max`
  (default 20 s): presente en `validator.window` y configuración (`config.go`), verificado por lectura.
- "Un solo segmento no demuestra avance" (`doc 02:51`): **incumplido** en la rama `segs[1].Discontinuity`
  de `l5Segments` (`validator.go:627-635`), que mide un único segmento posterior (DEF-01).
- Discontinuidad declarada no cuenta como gap: implementado solo en el caso `segs[1]`, no en `segs[2+]`
  (DEF-02).
- Un `200` con bytes que no parsean no aporta evidencia L5: `measureBytes`/`AdvanceReader` falla con
  `advance.measure_failed`/insuficiente (`validator.go:668-677`).
- L4 solo no autoriza funcional: `Classify` exige `CodeAdvanceOK` (`classify.go:87-90`).

## 7. Auditoría multimedia (HLS, MPEG-TS, fMP4/DASH, stream directo)

**HLS maestro/media:**

- Parser en `internal/adapters/hls/hls.go`; manejo de CRLF/BOM (`TestParseMediaLiveCRLFAndBOM`),
  `#EXT-X-MAP` init, `#EXT-X-DISCONTINUITY`, `#EXT-X-TARGETDURATION`, directivas de transporte.
- Ruta L5 de media: `l5Segments` exige `len(segs) >= 2` (`validator.go:616-619`), pero cuando
  `segs[1].Discontinuity` descarga y mide **solo** `segs[1]` (+ init) (`:627-635`). Hallazgo DEF-01.
- La ventana de estabilidad (`revalidateManifest` → `fetchManifestSegments` → `applyRevalidation`)
  reutiliza el mismo fixture de segmentos; solo contempla discontinuidad en `segs[1]` (`:890-897`).
  Hallazgo DEF-02.
- Evidencia de avance: `measureBytes` usa `media.NewAdvanceReader` con `prefetchedFetcher` sobre bytes
  locales y `AdvanceReader.Measure`; `l5Bytes` fija `adv.Continuous = false` y `recordAdvance` aplica
  `Satisfies` (`contract.go:324-330`).

**MPEG-TS:**

- Lectura de PES/PTS en `internal/media/advance.go` (`measureTS`), detección de gap con `MaxGap`
  (default 2 s, `probe.go:37,56-57`). El avance se mide entre primer y último timestamp observados.
- En revalidación con concatenación de segmentos separados por `#EXT-X-DISCONTINUITY` no declarada al
  inicio, el salto temporal excede `MaxGap` y se contabiliza `Gaps > 0` → `Satisfies` falso (DEF-02).

**fMP4/DASH:**

- Adaptador DASH y fMP4 con `tfdt` (`measureMP4`), init `#EXT-X-MAP`/DASH init; pruebas e2e
  (`TestFlowC2_HLSfMP4`, `TestFlowE_DASH`, `TestCrossOriginDASHInitAndSegmentsStripCredentials`).
- `fetchInit` antepone init antes de medir (`validator.go:623-626,655-665`); sin init no hay L5.

**Stream directo:**

- `inspectDirect`/sniff de contenedor (`0x47` TS, `ftyp`), lectura sostenida con `AdvanceReader` y
  `revalidate` para streams continuos (`validator.go:129-137`); `TestFlowD3_InfiniteLiveStream` cubre
  stream en vivo infinito con corte por presupuesto.

**Conclusión multimedia:** el flujo principal HLS/TS/fMP4/DASH/directo está implementado y probado con
fixtures reales locales (`ffmpeg`); las debilidades se concentran en la semántica de discontinuidad
declarada (DEF-01/DEF-02), no en la capacidad general del medidor de avance.

## 8. Auditoría de seguridad

| Control | Evidencia de código/prueba | Resultado |
|---|---|---|
| `ffprobe` sin red (SSRF) | `internal/media/probe.go:170,184` (`probe.remote_input_rejected`); `validator` entrega archivo local; `media_test.go:296,335` | **Conforme** |
| Redirecciones cross-origin y cabeceras | `transport.CheckRedirect` compara cada salto contra origen inicial y saneado con allowlist `User-Agent`, `Accept`, `Accept-Language` (`transport.go:74-117`); pruebas `origin_test.go` (multi-hop, cambio de puerto, vuelta al origen) y e2e `crossorigin_test.go` (4 pruebas: variantes/segmentos, EXT-X-MAP, DASH init/segmentos, redirecciones) | **Conforme** |
| Fijación de IP / DNS rebinding | `guardedDial` valida cada IP con `urlutil.Guard.Check` y marca la IP validada para el dial (`transport.go:121-141`) | **Conforme por lectura y pruebas de transporte** |
| Redacción D6 | `contract.Redact`, journal y `Label` en `discover`; el M3U exportado conserva URLs completas (requisito del reproductor) | **Conforme** |
| Credenciales Xtream / cabeceras | Redacción de contraseñas y valores de cabecera; no se persisten URLs completas en run history; `sanitizeAcrossOrigin` elimina `Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `Referer` y personalizados | **Conforme** |
| DRM / directivas no exportables | `#KODIPROP` clasificado no soportado; `m3u.HasUnsupported` omite canal (`m3u.go:297-305`); `ShouldExport` limita directivas re-emitidas (`m3u.go:307-326`) | **Conforme** |
| Límites de bytes, tiempo y concurrencia | Configuración validada; `limits.sniff_bytes`, `segment_bytes`, `max_manifest_segments`, `jobs.media_procs`; tests `atomicfile` concurrencia/cancelación | **Conforme** |
| Política de acceso en descubrimiento | Módulos de robots/ToS y pruebas locales; A-D4 sin cierre formal en SPEC | **Parcial/no re-demostrado contra fuentes reales en esta auditoría** |
| Ausencia de dependencias de reproductores externos | `go.mod` limitado a stdlib + `golang.org/x/net` | **Conforme** |

No se detectaron hallazgos críticos o altos de seguridad en el código auditado.

## 9. Auditoría de descubrimiento autónomo

- **Motor de consultas y proveedores:** `internal/discovery` genera consultas acotadas y deterministas;
  proveedores `github` y `gitlab` sin credenciales, con degradación explícita; pruebas locales de
  proveedores/motor.
- **BFS y frontier persistente:** `run.go` (`admit` → `enqueue` → `drain` → `consumeDocument`),
  profundidad y presupuestos por proveedor/dominio/host; journal de desenlaces con motivos tipados
  (`docs/fase-1-bis/03-crawler.md:62-83`, `06-procedencia-dedupe.md:62-67`).
- **Procedencia per-canal vs. fuente (verificado sin defecto):**
  - `emitSource` asigna `chans[i].Source = DiscoveredSourceID(ref)` con `ref = ch.URL` o `RawURL`
    (`run.go:1019-1028`) y `DiscoveredSource.SourceID = contract.Fingerprint(item.canonical)`
    (`run.go:1041`).
  - `DiscoveredSourceID` produce `{Kind: SourceDiscovered, Label: Redact(ref), Digest: Fingerprint(ref)}`
    (`ingest.go:32-38`); `Ingest` asigna `Channel.Source` por canal (`ingest.go:69-85`).
  - Contratos: `docs/fase-1-bis/07-integracion-validador.md:61-76` (`SourceID.Digest = raw_fingerprint`
    y `Channel.Source` por canal) y `06-procedencia-dedupe.md:142-146` ("La procedencia per-canal vive en
    el almacén; el canal conserva su Channel.Source único"). **Conforme; no es defecto.**
- **`--resume`:** `run.go:207-209,273-290` reabre `run.json`, exige `ConfigDigest`, reutiliza `RetrySeed`;
  `run.go:790-810` salta tareas terminales; reevalúa proveedores y recomputa `task_id` sin leer URLs del
  disco (D6), conforme a `docs/fase-1-bis/08-cli-config.md:191-193` y `README.md:590-592`. Limitación
  documentada: tareas `pending` que no vuelven a aparecer quedan huérfanas (R-02).
- **Descartes silenciosos (DEF-04):** `consumeDocument` corta el bucle de referencias al alcanzar
  `MaxDepth` sin registrar rechazo (`run.go:985-988`); `expandRepository` corta al alcanzar
  `MaxCandidates` sin registrar (`run.go:715-718`); el bucle de candidatos del proveedor también corta
  en `MaxCandidates` (`run.go:408-412`). En contraste, `drain` sí marca `depth_exceeded`/presupuesto para
  lo ya encolado (`run.go:844-870`). Impacto: la trazabilidad prometida ("cada desenlace se persiste",
  `README.md:586-589`; "ningún descarte silencioso", `run.go:727-729`) no se cumple en esos dos cortes.
- **Integración con validador:** canales descubiertos entran como `Options.Channels` al mismo pipeline
  L0–L5/D5 (`docs/fase-1-bis/07-integracion-validador.md`), sin atajos de exportación.
- **W3U:** reconocido como `unsupported_format` con motivo explícito; no se declara extraíble ni funcional.

## 10. Resultados de pruebas

| Comando | Entorno | Exit | Resultado |
|---|---|---|---|
| `CGO_ENABLED=0 go vet ./...` | local | 0 | Sin salida (log `/tmp/opencode/audit_go_vet.log`, 0 líneas) |
| `CGO_ENABLED=0 go test ./... -count=1` | local | 0 | 22 paquetes `ok`; `scanneriptv/cmd/iptvscan [no test files]` (log `/tmp/opencode/audit_go_test.log`) |
| `CGO_ENABLED=0 go test ./... -count=1 -v` | local | 0 | 413 `PASS`, 0 `FAIL`, 2 `SKIP` (log `/tmp/opencode/audit_go_test_v.log`) |
| `CGO_ENABLED=1 go test -race ./... -count=1` | local `android/arm64` | 2 | `-race is not supported on android/arm64` — limitación de entorno, no fallo funcional |
| `CGO_ENABLED=0 go test ./internal/app -run TestL5SegmentsDeclaredDiscontinuity -count=1 -v` | local | 0 | PASS |
| `CGO_ENABLED=0 go test ./internal/e2e -run TestD5ExportMatrix -count=1 -v` | local | 0 | PASS |

Paquetes con pruebas y duración observada en la suite (`go test ./...`): `adapters/dash` 0.610s,
`adapters/hls` 0.353s, `adapters/w3u` 0.350s, `adapters/xtream` 0.248s, `app` 31.110s, `apperr` 0.239s,
`atomicfile` 5.494s, `classify` 0.610s, `cli` 2.664s, `config` 0.639s, `contract` 0.469s, `detect`
0.218s, `discovery` 9.074s, `e2e` 87.507s, `epg` 0.294s, `jobs` 0.692s, `journal` 0.823s, `m3u` 0.256s,
`media` 4.145s, `source` 0.301s, `transport` 3.429s, `urlutil` 0.231s.

**Pruebas omitidas (2):** `TestRealNetworkGitHubProvider` y `TestRealNetworkGitLabProvider`
(`internal/discovery/real_network_test.go:18-19`), que se omiten salvo `IPTVSCAN_REAL_NETWORK=1`. No
otras omisiones en la corrida local (las pruebas con `ffprobe`/`ffmpeg` no se omitieron porque el entorno
dispone de ambos). No se ejecutó `make cover` en esta auditoría.

**CI `-race`:** `.github/workflows/race.yml` ejecuta `CGO_ENABLED=1 go test -race ./... -count=1` en
`ubuntu-latest`; según `docs/operatividad/2026-12-15-bloqueos-externos.md` y
`bloqueo-race-arm64.md`, los runs asociados a `c6d914c`/`44561e9` fueron `success`. En esta auditoría no
se re-ejecutó CI; se registra como evidencia documental y `git diff --stat c6d914c HEAD -- internal cmd
go.mod go.sum Makefile .github` resultó vacío, por lo que no hay deriva de código desde ese commit.

## 11. Hallazgos clasificados por severidad

### 11.1 Defectos confirmados

#### DEF-01 — L5 con discontinuidad declarada mide un solo segmento (ALTO)

- **Archivo/líneas:** `internal/app/validator.go:611-651` (rama `:627-635`), `internal/app/validator_test.go:173-198`,
  `internal/e2e/d5_test.go:16-35`.
- **Evidencia:** cuando `segs[1].Discontinuity`, `l5Segments` descarga únicamente `segs[1]` (+ init),
  emite `play.timestamp_discontinuity` y llama `l5Bytes` con ese único segmento. `measureBytes` usa
  `AdvanceReader` sobre el buffer local con ventana `window` y `l5Bytes` fija `Continuous=false`;
  `Satisfies` exige `Units >= advance_min_units` (default 2) y `span >= advance_min_media` (default 1 s)
  con `Gaps == 0` (`contract.go:324-330`). Un único segmento de 6 s satisface sobradamente.
  `TestL5SegmentsDeclaredDiscontinuity` construye un fixture sintético de **un** segmento posterior con
  un salto de 90 000 ticks (1 s) y exige L5. `makeDiscontinuousHLS` usa dos segmentos TS reales de 6 s
  con `TARGETDURATION:2` (ventana `max(2 s, 2×2 s)=4 s`), por lo que el segmento posterior de 6 s
  satisface la ventana por sí solo.
- **Comportamiento actual:** L5 puede concederse con un único segmento posterior a la discontinuidad.
- **Comportamiento esperado:** `docs/fase-1/02-estados-y-advertencias.md:40` ("Playlist HLS de medios: ≥ 2
  segmentos distintos en orden…"), `:51` ("Un solo segmento no demuestra avance: prueba que hay
  contenido, no que el tiempo avance") y `:65` ("HLS medios: ≥ 2 segmentos con timestamps monótonos");
  `:138` exige "avance medible después del salto" como condición de la advertencia, no una excepción a
  la evidencia mínima.
- **Impacto:** debilita el umbral normativo de L5 en el caso de discontinuidad declarada: un solo
  segmento (incluso con 1 s de avance interno) basta para `FUNCIONAL CON ADVERTENCIAS` cuando el contrato
  exige dos segmentos distintos. La prueba actual consolida la desviación en lugar de detectarla.
- **Prueba que lo demuestra:** inspección de `validator.go:627-635` + PASS de
  `TestL5SegmentsDeclaredDiscontinuity` (exit 0) con fixture de un segmento; lectura de `d5_test.go:16-35`.
- **Recomendación:** tras la discontinuidad, descargar y medir **dos** segmentos contiguos posteriores
  (o dos segmentos cualesquiera después del salto, procurando que el salto no se cuente como gap dentro
  de la medición); eliminar el atajo de un solo segmento; ajustar el fixture e2e para que la ventana no
  se sature con un segmento si la intención es medir avance real; añadir caso e2e con playlist
  discontinua real de 2+ segmentos posteriores. Alternativa solo si el propietario lo decide: enmendar
  explícitamente el documento 02 para admitir un segmento posterior como excepción documentada, sin
  dejar la contradicción actual.

#### DEF-02 — Discontinuidad declarada en `segs[2+]` produce falso `INESTABLE` en revalidación (MEDIO)

- **Archivo/líneas:** `internal/app/validator.go:876-923` (bucle `:905-917`, caso especial solo `:890-897`),
  `internal/app/validator.go:926-945` (`applyRevalidation`), `internal/media/advance.go` (detección de gap
  por `MaxGap`), `internal/contract/contract.go:324-330`.
- **Evidencia:** `fetchManifestSegments` solo comprueba `segs[1].Discontinuity`; para cualquier otro
  índice el bucle concatena los segmentos sin consultar `s.Discontinuity`. El salto de timestamps entre
  el segmento anterior y el posterior se detecta como gap (`AdvanceReader`), `Satisfies` devuelve falso
  (`Gaps > 0`), `applyRevalidation` ejecuta `v.addStabilityFailed(ev, "advance.discontinuity")`
  (`:944`) y `Classify` marca `INESTABLE` (regla 6, `classify.go:81-86`). Además no se emite
  `play.timestamp_discontinuity` en esa ventana.
- **Comportamiento actual:** una playlist HLS con `#EXT-X-DISCONTINUITY` declarada antes del tercer
  segmento (o posterior), que pasó L5 en la primera pasada, puede convertirse en `INESTABLE` en la
  revalidación por un salto explicado por el manifiesto.
- **Comportamiento esperado:** la discontinuidad declarada por el manifiesto no cuenta como gap en
  ninguna ventana (`doc 02:53-54`); la revalidación debe medir un tramo continuo (p. ej. desde el último
  salto) o excluir el salto, y conservar/emitir `play.timestamp_discontinuity` según corresponda.
- **Impacto:** falso `INESTABLE` (no exportable, estado incorrecto) en canales HLS con discontinuidades no
  inmediatamente posteriores al primer segmento; además, la advertencia de discontinuidad no se refleja
  en la segunda ventana. No hay prueba existente que cubra `Discontinuity` en índice ≥ 2.
- **Prueba que lo demuestra:** lectura de `validator.go:890-917,926-945` y `classify.go:81-86`;
  `TestD5ExportMatrix`/`makeDiscontinuousHLS` solo ejercitan discontinuidad en `segs[1]`, por lo que el
  caso no está cubierto.
- **Recomendación:** modelar la ventana como tramos contiguos separados por `Discontinuity`: reiniciar la
  medición en cada salto declarado o seleccionar una secuencia contigua de ≥ 2 segmentos sin cruzar un
  salto no excluido, y emitir `play.timestamp_discontinuity` si la ventana atravesó un salto declarado.
  Añadir prueba unitaria/e2e con 3 segmentos y `#EXT-X-DISCONTINUITY` antes del tercero, esperando
  `FUNCIONAL CON ADVERTENCIAS` (o `FUNCIONAL` si la ventana no lo cruza) y nunca `INESTABLE`.

#### DEF-03 — 6 de 8 códigos `play.*` sin productor ni prueba (MEDIO)

- **Archivo/líneas:** `internal/contract/contract.go:236-245` (definición), `internal/app/validator.go:264`
  (`PlayTrackMissing`), `:633` (`PlayTimestampDiscont`), `docs/fase-1/02-estados-y-advertencias.md:129-142,211-225`.
- **Evidencia:** grep en `internal` (sin `_test.go`) muestra que `PlayVariantDegraded`,
  `PlaySegmentRetryRecover`, `PlayLiveEdgeShort`, `PlaySlowStart`, `PlayBitrateDeviation` y
  `PlayDecodeErrorsLow` solo aparecen en `contract.go` (constantes) y no se emiten en ningún punto de
  producción. `PlayTrackMissing` se emite en `validator.go:264` y `PlayTimestampDiscont` en `:633`.
  Tampoco existen pruebas productoras para los seis códigos; la única referencia a `play.slow_start` en
  tests es `classify_test.go:90`, que construye la advertencia artificialmente para probar la matriz.
- **Comportamiento actual:** el catálogo de advertencias `playback` es más amplio que la implementación;
  canales que según el contrato deberían ser `FUNCIONAL CON ADVERTENCIAS` (p. ej. variante degradada,
  bitrate desviado, live edge corto, slow start, retry recuperado, errores de decodificación bajos) se
  clasifican sin esa advertencia.
- **Comportamiento esperado:** `doc 02` §4.1 define los 8 códigos con condición medible y umbrales, y
  §7 ("Criterio de prueba por advertencia") exige: "Cada código necesita una prueba que lo produzca de
  forma determinista. Sin eso, el código no existe."
- **Impacto:** capacidades documentadas parcialmente implementadas; el estado `FUNCIONAL CON
  ADVERTENCIAS` no cubre todas las condiciones contractuales. Riesgo de divergencia entre docs y
  comportamiento observable.
- **Prueba que lo demuestra:** grep de símbolos (`PlayVariantDegraded` etc. solo en `contract.go`) y
  ausencia de tests productores; `git grep` de códigos en `internal --include="*_test.go"` sin
  resultados.
- **Recomendación:** para cada código, implementar la detección en la fase correspondiente con umbral
  configurable y prueba determinista según la tabla §7 (variante 404, retry de segmento, live edge,
  threshold de primer byte, desviación de bitrate, ratio de errores de decodificación); o bien retirar
  del contrato los códigos no implementados y actualizar `docs/fase-1/02` con una decisión explícita.
  No dejar constantes sin productor mientras el documento exige prueba por código.

#### DEF-04 — Cortes por `MaxDepth`/`MaxCandidates` sin registro de descarte (MEDIO)

- **Archivo/líneas:** `internal/discovery/run.go:985-988` (`consumeDocument`, `MaxDepth`),
  `:715-718` (`expandRepository`, `MaxCandidates`), `:408-412` (bucle de candidatos del proveedor),
  contraste con `:858-870` (`drain` marca `depth_exceeded`/presupuesto) y `:727-729` ("Un descarte nunca
  es silencioso").
- **Evidencia:** al procesar referencias de un documento, si `item.depth >= MaxDepth` se ejecuta `break`
  sin llamar a `reject` ni registrar motivo; las referencias restantes no se encolan ni se anotan. En
  `expandRepository` y en el bucle de proveedores, al alcanzar `MaxCandidates` se hace `break` sin marcar
  los elementos restantes con `budget_exhausted`/`limit`. `drain` sí marca los que ya están en cola.
- **Comportamiento actual:** los cortes por profundidad y por tope de candidatos son silenciosos para los
  elementos no procesados en ese punto.
- **Comportamiento esperado:** `README.md:586-589` promete que cada desenlace se persiste en la frontier;
  `run.go:727-729` documenta que un descarte nunca es silencioso y conserva URL redactada y motivo;
  A-D5 (`SPEC.md:421`) exige procedencia y descartes redactados y trazables; `docs/fase-1-bis/06-procedencia-dedupe.md:62-67`
  define motivos cerrados (`depth_exceeded`, `budget_exhausted`, etc.).
- **Impacto:** la auditoría de procedencia puede subestimar el número de descartes y no explicar por qué
  no se expandieron referencias; contradice A-D5 (aún no marcado) y la promesa del README.
- **Prueba que lo demuestra:** lectura de las líneas citadas; no existe prueba que verifique registro de
  descartes en `MaxDepth`/`MaxCandidates` (las pruebas de `discovery` cubren frontier/replay/cortes de
  otro tipo).
- **Recomendación:** al cortar por `MaxDepth`, registrar cada referencia restante con motivo
  `depth_exceeded` (o marcar el documento como truncado por profundidad y contabilizar referencias
  omitidas); al cortar por `MaxCandidates`, registrar los candidatos/elementos restantes como
  `budget_exhausted` o añadir un contador tipado `candidates_truncated` en el informe y journal. Añadir
  pruebas con `MaxDepth=1` y `MaxCandidates` pequeño que verifiquen los registros.

#### DEF-05 — Checkboxes de aceptación en `README.md` §15 desactualizados (BAJO, documental)

- **Archivo/líneas:** `README.md:720-740` (A1–A20), `README.md:586-596`.
- **Evidencia:** solo A4 y A5 están marcados; A1–A3, A6–A15, A18–A20 permanecen `[ ]` pese a que el
  código, las pruebas y las secciones §14/§19 documentan implementación y ejecución (p. ej. detección,
  M3U/HLS/DASH/XMLTV, L5, atomicidad, matriz D5, XMLTV, suite local y vet). `README.md` es la fuente de
  estado del producto según `AGENTS.md` ("Product status lives only in `README.md`").
- **Comportamiento actual:** el roadmap/checklist no refleja el estado implementado y probado.
- **Comportamiento esperado:** marcar cada criterio con evidencia reproducible cuando una fase o hito se
  cierra, citando la prueba/evidencia (regla de `AGENTS.md`).
- **Impacto:** documental; puede inducir a error sobre el estado de aceptación. No cambia la conducta del
  producto.
- **Prueba que lo demuestra:** lectura directa de `README.md:720-740` y de la suite/estructura de
  paquetes (ver §10).
- **Recomendación:** actualizar los checkboxes con evidencia concreta (prueba o corrida) o mantener
  abiertos solo los que realmente no tengan evidencia de cierre (p. ej. A11 escala, A20 cerrado tras
  corregir hallazgos).

#### DEF-06 — Nombres de pruebas obligatorias en `docs/fase-1/02` no coinciden con la suite (BAJO, documental)

- **Archivo/líneas:** `docs/fase-1/02-estados-y-advertencias.md:227-233`; `internal/classify/classify_test.go:66-107`,
  `internal/classify/classify_test.go:120-129`.
- **Evidencia:** el documento exige `TestMetadataWarningsDoNotAffectState`,
  `TestFunctionalRequiresAdvance` y `TestWindowShortRemoved`; ninguno existe con ese nombre en
  `internal/`. Los equivalentes reales son `TestMetadataWarningsNeverDegrade` (recorre los 8 códigos
  `meta.*` y comprueba `functional` + export), `TestAdvanceFailureIsIndeterminate` (L4/L5 fallido →
  `indeterminate`) y la ausencia total de `play.window_short` en código/docs (grep sin coincidencias).
- **Comportamiento actual:** la conducta exigida está cubierta de facto, pero los nombres de prueba del
  contrato no existen y podrían hacer fallar una búsqueda mecánica de cumplimiento.
- **Comportamiento esperado:** bien los nombres exactos del documento, bien el documento refiriendo los
  nombres reales.
- **Impacto:** documental/metodológico; debilita la trazabilidad contractual.
- **Prueba que lo demuestra:** `grep -rn` de los tres nombres → sin resultados; lectura de
  `classify_test.go:66-107,120-129`.
- **Recomendación:** renombrar los tests o actualizar la lista del documento; verificar además que los
  `play.*` implementados tengan su prueba productora (DEF-03).

### 11.2 Verificaciones conformes (INFORMATIVO)

- **INF-01 — Redirecciones cross-origin seguras.** `CheckRedirect` (`transport.go:74-95`) compara cada
  destino contra `via[0]` y aplica `crossOriginSafeHeaders` (`:104-108`: solo `User-Agent`, `Accept`,
  `Accept-Language`), eliminando credenciales/cookies/referer y cabeceras personalizadas en cualquier
  salto; cubierto por `origin_test.go` (multihop, cambio de puerto, retorno al origen) y 4 pruebas e2e
  `crossorigin_test.go`. Conforme.
- **INF-02 — Fijación de IP en `guardedDial`.** `transport.go:121-141` valida cada IP resuelta con
  `urlutil.Guard.Check` y fija la IP validada para el dial; conforme.
- **INF-03 — Procedencia per-canal vs fuente.** `emitSource` (`run.go:1019-1061`), `DiscoveredSourceID`
  (`ingest.go:32-38`) y `Ingest` (`ingest.go:69-85`) asignan `Channel.Source` por canal (digest de la
  URL del canal) y `DiscoveredSource.SourceID` con fingerprint del documento; alineado con
  `docs/fase-1-bis/07-integracion-validador.md:61-76` y `06-procedencia-dedupe.md:142-146`. Conforme; no
  es defecto.
- **INF-04 — Publicación atómica y verificación independiente.** `internal/atomicfile` usa temp file +
  `rename` como punto de confirmación y verificación; pruebas de fallo y concurrencia
  (`TestPublishWritesAndVerifies`, `TestPublishVerifyFailureKeepsDestination`,
  `TestPublishAtomicUnderConcurrentWritersAndReaders`, cancelaciones). `m3u.Writer.Write` omite
  entrada con directiva no soportada (`HasUnsupported`) y re-emite solo directivas seguras
  (`ShouldExport`). Conforme.
- **INF-05 — Clasificación y matriz D5.** `classify.Classify` implementa la precedencia documentada
  (reglas 1–9, `classify.go:36-96`) y `Export` aplica D5 (`:98-107`); `TestD5ExportMatrix` y
  `classify_test.go` cubren la matriz. Conforme.
- **INF-06 — `--resume` sin persistir URLs.** Reabre `run.json`, exige `ConfigDigest`, reutiliza
  `RetrySeed`, salta tareas terminales y recomputa `task_id` reconsultando proveedores
  (`run.go:207-209,273-290,790-810`; `docs/fase-1-bis/08-cli-config.md:191-193`; `README.md:590-592`).
  Conforme con la limitación documentada R-02.
- **INF-07 — `ffprobe` sin red.** `probe.remote_input_rejected` (`probe.go:170,184`) y pruebas
  `media_test.go:296,335`; el validador entrega datos locales de nuestro transporte. Conforme.
- **INF-08 — W3U no soportado de forma explícita.** `internal/adapters/w3u` devuelve motivo
  `w3u.unsupported` y sus pruebas exigen el motivo y que no se presente como requisito pendiente.
  Conforme.

### 11.3 Sospechas y riesgos no demostrados

- **S-01 (sospecha, no defecto demostrado):** la conducta de discontinuidad declarada solo está probada
  con fixtures sintéticos (un segmento) y un fixture local de 6 s; no hay evidencia con una playlist
  real de fuente externa que contenga `#EXT-X-DISCONTINUITY` en posiciones distintas de `segs[1]`. La
  inferencia de DEF-02 se basa en lectura de código y del medidor de gaps, no en una corrida real
  reproducible.
- **R-01 (riesgo de entorno):** no hay detector local de carreras (`-race`) en `android/arm64`; la
  cobertura de concurrencia se apoya en CI Linux documentado como verde sobre `c6d914c` y en pruebas de
  concurrencia no `-race`. Véase §15.
- **R-02 (limitación documentada):** `--resume` puede dejar tareas `pending` huérfanas si los
  proveedores no las re-descubren (documentado en `docs/fase-1-bis/08-cli-config.md:191-193`); no
  invalida el flujo nuevo de una corrida.
- **R-03 (evidencia no re-ejecutada):** los criterios reales A-D1/A-D7/A-D8 se sustentan en el informe
  operativo del 2026-12-15; esta auditoría, de solo lectura y sin red externa, no los re-ejecutó. Se
  registran como evidencia documental, no como medición nueva.

## 12. Discrepancias entre código, pruebas y documentación

| ID | Discrepancia | Código/prueba | Documento | Clasificación |
|---|---|---|---|---|
| D1 | L5 discontinuidad mide 1 segmento pese a "≥ 2 segmentos distintos" y "un solo segmento no demuestra avance" | `validator.go:627-635`; `validator_test.go:176-198`; `d5_test.go:16-35` | `docs/fase-1/02:40,51,65,138` | DEF-01 (ALTO) |
| D2 | Discontinuidad declarada no tratada en `segs[2+]` en revalidación y sin advertencia asociada | `validator.go:890-917,926-945`; `classify.go:81-86` | `docs/fase-1/02:53-54,138` | DEF-02 (MEDIO) |
| D3 | 6 códigos `play.*` definidos pero sin productor ni prueba determinista | `contract.go:236-245`; solo emisiones en `validator.go:264,633` | `docs/fase-1/02:129-142,211-225` ("Sin eso, el código no existe") | DEF-03 (MEDIO) |
| D4 | Cortes por `MaxDepth`/`MaxCandidates` sin registro de descarte | `discovery/run.go:985-988,715-718,408-412` vs `:727-729,858-870` | `README.md:586-589`; `docs/fase-1-bis/06:62-67`; `SPEC.md:421` (A-D5) | DEF-04 (MEDIO) |
| D5 | Checkboxes de aceptación README sin actualizar | suite verde (22 ok), implementación existente | `README.md:720-740`; `AGENTS.md` (estado solo en README) | DEF-05 (BAJO) |
| D6 | Nombres de pruebas obligatorias inexistentes | `classify_test.go:66-107,120-129` | `docs/fase-1/02:227-233` | DEF-06 (BAJO) |
| D7 | `SPEC.md` A-D2–A-D5 abiertos aunque hay implementación parcial/observada | `internal/discovery` con pruebas locales; DEF-04 | `SPEC.md:418-421` | Observación de estado (no defecto funcional directo) |
| D8 | Docs 02 y código coinciden en "≥ 2 segmentos" para revalidación DASH/HLS, pero el caso discontinuidad los separa | ver D1/D2 | `docs/fase-1/02:40,65-66` | Cubierto por DEF-01/02 |
| D9 | `README.md` §15 A-D1/A-D7/A-D8 marcados con informe real; §15.1 separado y coherente | `README.md:744-755`; `SPEC.md:406-410,412-434` | — | Conforme (informativo) |
| D10 | Procedencia per-canal vs. fuente: sin contradicción | `run.go:1019-1061`; `ingest.go:32-38,69-85` | `docs/fase-1-bis/07:61-76`; `06:142-146` | Conforme (INF-03) |

No se encontraron discrepancias de seguridad (cabeceras, SSRF, redacción) ni de la matriz D5 entre
código, pruebas y documentación.

## 13. Capacidades implementadas y demostradas

- **Validación escalonada L0–L5** con `ffprobe` solo para L4 sobre archivo local y medidor propio
  `AdvanceReader` para L5, con pruebas e2e locales sobre HLS, HLS fMP4, DASH, stream directo, XMLTV,
  Xtream y listas M3U (`internal/e2e`).
- **Clasificación de 9 estados** con precedencia congelada y matriz D5 (`functional` por defecto;
  `functional_with_warnings` solo con `--include-warnings`; `--strict` anula; combinación prohibida
  exit 2), verificado por `TestD5ExportMatrix`, `classify_test.go` y `cli` tests.
- **Detección por contenido y adaptadores**: M3U/M3U8/extendidas, HLS maestro/media, DASH, TS/fMP4,
  XMLTV, Xtream; W3U rechazado explícitamente como no soportado.
- **Transporte seguro**: redirecciones acotadas con saneado de cabeceras cross-origin en todos los
  saltos, validación/fijación de IP, reintentos con backoff y clasificación de errores temporales vs.
  permanentes.
- **Salida M3U extendida UTF-8 atómica** con verificación independiente (re-parseo, emparejamiento
  `#EXTINF`/URL) y publicación por `rename`; omisión de entradas con directivas no soportadas
  (`#KODIPROP`) y re-emisión controlada de directivas de transporte/metadatos.
- **Journal y operación**: redacción D6, resumen por estados/warnings, `discover` con proveedores
  GitHub/GitLab, frontier persistente, `--dry-run`, `--resume`, `--export`/`--report`, integración con
  el mismo validador y aviso oficial de responsabilidad en CLI y README.
- **Suite local y evidencia real**: `go test ./...` completa (413 PASS), `go vet` limpio; evidencia
  operativa real 2026-12-15 con 2291 canales extraídos y `advance.ok` sobre fuentes descubiertas
  (A-D1, A-D7, A-D8 verificados; A-D6 observado).
- **Control de procesos multimedia**: semáforo global `jobs.media_procs`, presupuestos configurables,
  `advance_window`, `stability_window`.

## 14. Capacidades parciales o no demostradas

- **L5 en discontinuidad declarada:** parcial/incorrecta según contrato (DEF-01, DEF-02); existe
  implementación, pero mide un único segmento y no cubre discontinuidades en posiciones posteriores.
- **Advertencias `playback`:** parcial (DEF-03): solo `play.track_missing` y
  `play.timestamp_discontinuity` se emiten; los otros 6 códigos no tienen productor ni prueba.
- **Trazabilidad de descartes:** parcial (DEF-04): cortes por `MaxDepth` y `MaxCandidates` sin registro
  tipado; A-D2 y A-D5 siguen abiertos en `SPEC.md`.
- **Cierre formal de A-D2, A-D3, A-D4, A-D5:** no demostrado como cierre en `SPEC.md`; hay código y
  pruebas locales, pero sin la evidencia de cierre requerida por el propio `SPEC.md`.
- **Pruebas de red real:** `TestRealNetworkGitHubProvider` y `TestRealNetworkGitLabProvider` omitidas
  sin `IPTVSCAN_REAL_NETWORK=1`; no re-ejecutadas en esta auditoría.
- **Detección de carreras (`-race`) local:** no ejecutable en `android/arm64`; solo evidencia
  documental de CI Linux.
- **Pruebas de carga/lista grande:** no se ejecutó medición nueva de escala/consumo (A11 sin marcar);
  solo límites y pruebas acotadas existentes.
- **Compatibilidad con reproductor externo:** retirada como criterio (A16); no aplica demostración.
- **W3U:** correctamente declarado no soportado; no es capacidad pendiente ni defecto.

## 15. Riesgos pendientes

1. **Riesgo normativo L5 (DEF-01):** el atajo de un segmento posterior puede aprobar como funcionales
   canales con evidencia menor a la exigida por el contrato; ante cambios futuros del fixture/ventana,
   el umbral puede degradarse más sin que ninguna prueba falle.
2. **Riesgo de falso `INESTABLE` (DEF-02):** playlists HLS con discontinuidades en posiciones no
   iniciales pueden quedar no exportables por un salto declarado; impacta canales legítimos con cortes
   de programa.
3. **Riesgo de cobertura de advertencias (DEF-03):** el estado `FUNCIONAL CON ADVERTENCIAS` no refleja
   6 condiciones documentadas; los operadores podrían asumir ausencia de advertencia cuando en realidad
   no se evalúa.
4. **Riesgo de trazabilidad de descubrimiento (DEF-04):** los cortes silenciosos dificultan auditar por
   qué no se expandió una referencia/candidato; choca con A-D5 y con el objetivo de procedencia
   trazable.
5. **Riesgo de estado documental (DEF-05/DEF-06):** checkboxes desactualizados y nombres de prueba
   divergentes pueden inducir a declarar un cierre de fase sin evidencia, o a que verificaciones
   mecánicas reporten incumplimientos falsos.
6. **Riesgo de concurrencia no verificado localmente (R-01):** ausencia de `-race` en el entorno; se
   mitiga con CI Linux documentado en verde sobre `c6d914c` (sin deriva de código a `HEAD`), pero no
   re-ejecutado en esta auditoría.
7. **Riesgo de reanudación (R-02):** tareas `pending` no re-descubiertas quedan huérfanas; limitación
   conocida y documentada; no bloquea corridas nuevas.
8. **Riesgo de evidencia real no reproducida en esta sesión (R-03):** A-D1/A-D7/A-D8 dependen de la
   corrida real del 2026-12-15; la variabilidad de disponibilidad pública es una limitación del dominio
   ya reconocida.

## 16. Correcciones recomendadas, ordenadas por prioridad

1. **[DEF-01 — ALTO] Corregir la medición L5 con discontinuidad declarada.** Eliminar el atajo de un
   solo segmento en `validator.go:627-635`: descargar y medir ≥ 2 segmentos distintos en orden (los dos
   posteriores al salto, o dos contiguos sin cruzar el salto), preservando la exclusión de la
   discontinuidad declarada como gap. Actualizar `TestL5SegmentsDeclaredDiscontinuity` a un fixture de
   dos segmentos (el actual pasa a convertirse en regresión negativa: un segmento no debe bastar) y
   ajustar `makeDiscontinuousHLS` para que el fixture e2e no dependa de un único segmento de 6 s.
   Criterio de cierre en §17.
2. **[DEF-02 — MEDIO] Tratar `Discontinuity` en cualquier índice durante la revalidación.** En
   `fetchManifestSegments`/`applyRevalidation`, dividir la ventana en tramos contiguos separados por
   `Discontinuity`, medir un tramo continuo de ≥ 2 segmentos y no contar el salto como gap; emitir
   `play.timestamp_discontinuity` cuando la ventana cruce un salto declarado. Añadir prueba e2e con
   playlist de 3 segmentos y `#EXT-X-DISCONTINUITY` antes del tercero; resultado esperado
   `FUNCIONAL CON ADVERTENCIAS` (nunca `INESTABLE`).
3. **[DEF-03 — MEDIO] Alinear advertencias `playback` con el contrato.** Para cada código de
   `doc 02` §4.1 sin productor (`variant_degraded`, `segment_retry_recovered`, `live_edge_short`,
   `slow_start`, `bitrate_deviation`, `decode_errors_low`), implementar la medición y su prueba
   determinista según §7, o bien retirar los códigos del contrato y del enum con actualización
   documental aprobada. Cada prueba debe producir el código de forma determinista y verificar
   `functional_with_warnings`.
4. **[DEF-04 — MEDIO] Registrar los cortes por límites en descubrimiento.** En `consumeDocument`, al
   alcanzar `MaxDepth`, registrar las referencias no encoladas con `depth_exceeded` o un contador
   tipado de truncamiento; en `expandRepository` y el bucle de proveedores, al alcanzar `MaxCandidates`,
   registrar `budget_exhausted`/truncamiento. Añadir pruebas con topes pequeños que verifiquen el
   registro en frontier/journal/informe.
5. **[DEF-02/DEF-03 relación] Revisar pruebas sintéticas vs. reales de discontinuidad.** Añadir al
   conjunto e2e un caso de playlist discontinua real con ≥ 2 segmentos posteriores y validar la
   secuencia completa `L5 → revalidación → D5`.
6. **[DEF-05 — BAJO] Actualizar `README.md` §15** con el estado real y la evidencia por criterio
   (prueba o corrida), manteniendo abiertos solo los que carezcan de evidencia de cierre.
7. **[DEF-06 — BAJO] Sincronizar nombres de pruebas obligatorias** en `docs/fase-1/02` §7 con la suite
   real (renombrar tests o actualizar el documento).
8. **[R-01 — informativo] Mantener CI `-race` Linux como evidencia de carreras** y referenciar en
   `bloqueo-race-arm64.md` el commit/run vigente tras correcciones; no presentar tests sin `-race` como
   equivalente a TSAN.
9. **[R-02 — informativo] Documentar/aceptar la limitación de `--resume`** para tareas `pending`
   huérfanas o añadir un contador en el informe de reanudación (sin ampliar alcance no autorizado).
10. **[A-D2–A-D5] Cuando se corrijan DEF-04 y se cuente con evidencia**, evaluar el cierre formal de los
    criterios abiertos en `SPEC.md` §22.2 con evidencia reproducible.

## 17. Criterios verificables para cerrar cada hallazgo

| Hallazgo | Criterio verificable de cierre |
|---|---|
| DEF-01 | Prueba unitaria nueva/actualizada: playlist con `#EXT-X-DISCONTINUITY` donde el segmento posterior 1 tiene contenido pero el segmento posterior 2 falta o no avanza ⇒ L5 **no** se concede (`indeterminate` con `advance.insufficient`/`advance.fetch_failed`); con dos segmentos posteriores contiguos válidos ⇒ L5 concedido y `play.timestamp_discontinuity` presente. Leer el archivo y verificar que `l5Segments` ya no retorna midiendo un solo segmento. `makeDiscontinuousHLS` y `TestD5ExportMatrix` actualizados y en verde. |
| DEF-02 | Prueba e2e con 3 segmentos y `#EXT-X-DISCONTINUITY` antes del tercero (o entre 2.º y 3.º): canal resulta `functional_with_warnings` (no `unstable`), `play.timestamp_discontinuity` en warnings, `advance.discontinuity` ausente como fallo de estabilidad. Ejecutar `go test ./internal/app ./internal/e2e -run 'Discontinu|D5' -count=1` en verde. |
| DEF-03 | Por cada código `play.*` del contrato: existe prueba determinista que produce la condición y afirma `StateFunctionalWithWarnings` con el código en `Warnings`; grep en `internal` muestra al menos un punto de emisión por código; o bien el código no existe en `contract.go`/`doc 02` §4.1 (decisión documentada). Suite completa en verde. |
| DEF-04 | Prueba con `MaxDepth=1` y un documento con referencias: informe/journal registran motivo `depth_exceeded`/truncamiento y conteo consistente; prueba con `MaxCandidates` pequeño: candidatos restantes registrados como `budget_exhausted`/truncados. Ejecutar `go test ./internal/discovery -count=1` en verde. |
| DEF-05 | `README.md` §15 revisado: cada `[x]` cita prueba/evidencia reproducible; los `[ ]` restantes tienen justificación verificable. Revisión de diff únicamente documental. |
| DEF-06 | `docs/fase-1/02` §7 referencia nombres de pruebas existentes o los tests fueron renombrados; `grep -rn` de cada nombre del documento devuelve al menos un `func Test...` o el documento no los exige; suite en verde. |
| R-01 | Evidencia local de `go test -race` no disponible; cierre documental: run de CI Linux `-race` exitoso en el commit vigente tras correcciones, registrado en `docs/operatividad/bloqueo-race-arm64.md`. No es necesario para el veredicto local. |
| R-02 | Documentación explícita del comportamiento (ya presente) o contador de tareas `pending` huérfanas en el informe de `--resume`, con prueba que lo verifique. Opcional y no bloqueante. |

## 18. Veredicto final

**APROBADO CON OBSERVACIONES.**

Fundamentos:

- La suite local completa pasa sin fallos (`go test ./...`: 22 paquetes `ok`, 413 `PASS`, 0 `FAIL`, 2
  `SKIP` justificados por red real deshabilitada) y `go vet` está limpio.
- La arquitectura de validación L0–L5, el medidor propio de avance, la barrera SSRF de `ffprobe`, el
  saneado cross-origin, la matriz D5, la escritura atómica y el descubrimiento autónomo cuentan con
  implementación y pruebas/intención contractual verificadas; la evidencia operativa real del
  2026-12-15 respalda A-D1, A-D7, A-D8 y el estado observado de A-D6/A-D9.
- No se confirmó ningún defecto CRÍTICO ni de seguridad, pero sí observaciones relevantes que deben
  atenderse antes de considerar el contrato L5 y el catálogo de advertencias "cerrados sin matices":
  **DEF-01 (ALTO)** — L5 con discontinuidad declarada mide un solo segmento contra la regla de ≥ 2
  segmentos; **DEF-02 (MEDIO)** — discontinuidad declarada en `segs[2+]` no se trata en revalidación y
  puede producir falso `INESTABLE`; **DEF-03 (MEDIO)** — 6 de 8 códigos `play.*` sin productor ni
  prueba; **DEF-04 (MEDIO)** — cortes por `MaxDepth`/`MaxCandidates` sin registro de descarte;
  **DEF-05/DEF-06 (BAJO)** — desactualización documental de checkboxes y nombres de pruebas.
- La limitación de `-race` local (`android/arm64`, exit 2) está documentada como limitación de entorno
  (`docs/operatividad/bloqueo-race-arm64.md`, `docs/operatividad/2026-12-15-bloqueos-externos.md`), con
  CI Linux reportado en verde sobre `c6d914c` y sin deriva de código a `HEAD`; no constituye un fallo
  funcional, pero no se reclama equivalencia con TSAN para pruebas de concurrencia locales.
- No se modificó ningún archivo fuera de este informe; `HEAD` es
  `1090fd3c84abdc401b00ca0837896a154f26214f` en rama `main`; no hubo commit ni push.
