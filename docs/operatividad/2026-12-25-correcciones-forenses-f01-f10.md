# Correcciones forenses F-01–F-10 — v0.5.1 (2026-12-25)

**Estado:** implementado, verificado localmente y validado con `go test -race` en CI Linux; publicado
como `v0.5.1` (rama `fix/v0.5.1-forense-f01-f10`, etiqueta anotada `v0.5.1`, release oficial
`https://github.com/guigerdts/ScannerIPTV/releases/tag/v0.5.1`). Base: `v0.5.0` (`e1a3a1a`, rama `fix/v0.4.2-version-metadata`); rama de
trabajo `fix/v0.5.1-forense-f01-f10`. No se reescribió historial, no se hizo force push y ningún tag
anterior fue movido o reutilizado. Las modificaciones locales preexistentes de `.atl/` se preservaron
fuera de los commits.

## 1. Hallazgos corregidos

| ID | Sev. | Defecto original | Corrección | Pruebas de regresión principales |
|---|---|---|---|---|
| F-01 | HIGH | `#EXTINF`/`RawEXTINF` permitían inyectar CR/LF, comillas sin escapar, entradas, directivas o URLs; verificación no estricta en publicación principal | Política única en `internal/m3u`: `SanitizeMetadata`, `SynthesizeEXTINF`, `serializeDirective`, `validateExportURL`; `Writer.Write` re-serializa en vez de confiar en `RawEXTINF`; parser desescapa `\"` y `\\`; `Verify(r, true)` estricto en `app.publish` y `exportplan`; Xtream y exportplan comparten la política | `TestWriterSanitizesMetadataInjection`, `TestWriterRejectsInvalidAttributeKeyAndUnsafeURL`, `TestWriterSanitizesDirectiveLines`, `TestVerifyStrictRejectsControlCharacters`, `TestFetchCatalogSanitizesExtinfInjection`, `TestPublishSanitizesUnsafeMetadata`, `TestPublishSanitizesMetadataAndRejectsUnsafeURL` |
| F-02 | MEDIUM | `#EXTM3U` sin `#EXTINF` dentro del sniff quedaba como `unknown` (0.6 < 0.8); diagnósticos de M3U indiferenciados | `detect.classifyText` reconoce `#EXTM3U` como candidato (0.85, umbral configurable) y excluye HTML/JSON estructurado; el extractor distingue `not_a_list`, `header_only`, `empty_list`, `incomplete_entry`, `size_exceeded`, `parse_error` | `TestDetectM3UCandidateBeyondSniff`, `TestDetectHTMLOrJSONWithM3UTextIsNotM3U`, `TestDetectConfidenceThreshold`, `TestExtractM3UDiagnostics` |
| F-03 | MEDIUM | `indexExtracted` se sumaba por consulta/página cacheada y antes de deduplicar/limitar | `runState.indexSeen` contabiliza cada huella de índice una sola vez; solo entonces suma `indexExtracted` y emite canales; `QueryReport.Cached`/`PageProgress.Cached` distinguen reutilización | `TestF03CachedIndexQueriesCountExtractionOnce`, `TestF03IndexMaxChannelsSeparatesExtractedEmittedLimited`, `TestF03IndexWithDuplicatesSeparatesCounts` |
| F-04 | MEDIUM | Entradas exactas repetidas se validaban completas antes de deduplicar | Deduplicación exacta en `app.Run` por URL efectiva + cabeceras + `tvg-id` antes de `jobs.Run`; un veredicto por clave; cada aparición queda en journal (`meta.duplicate_url`); resumen separa apariciones, únicas y validadas | `TestF04ExactDuplicateValidatedOnce`, `TestF04DifferencesPreventDeduplication`, `TestRunCountsDuplicateURLCWarning` |
| F-05 | MEDIUM | Query de `player_api.php` concatenada sin escapar credenciales | `endpoint` usa `net/url` + `url.Values.Encode()`; D6 intacto en errores; `StreamURL` mantiene el contrato del portal | `TestFetchCatalogEscapesCredentials` (servidor local, credenciales `a+b&c#d`, contraseña con `%`, espacios y Unicode; error sin fuga) |
| F-06 | LOW | `FetchRequest.MaxBytes` no se aplicaba en `Fetcher.Get/GetDetailed` | `limitBody`/`maxBytesBody` en `internal/transport/maxbytes.go` sobre el cuerpo descomprimido; hasta `MaxBytes` se entrega (EOF exacto válido); un byte más devuelve `*contract.Error{Class: limit, Code: "limit.bytes"}`; llamadores ajustados a `limite+1` | `TestGetEnforcesMaxBytes`, `TestGetMaxBytesBoundary`, `TestGetMaxBytesReadUpToLimitThenStop`, `TestGetDetailedEnforcesMaxBytes`, `TestGetMaxBytesAppliesAfterDecompression`, `TestGetMaxBytesPreservesCancellation` |
| F-07 | LOW | W3U no soportado se contaba como fuente fallida/parcial y bloqueaba `--strict-sources` | Estado de fuente `StateUnsupported` (`unsupported`); W3U y `container.unsupported` lo usan; `app.Run` lo excluye de `failed`/`partial`/`--strict-sources`, conservando el aviso `w3u.unsupported` («no soportada»); un fallo real sí bloquea | `TestW3UHasUnsupportedState`, `TestRunW3UUnsupportedIsNotPartial` |
| F-08 | LOW | `os.Stat` y manifiesto podían reportar fallo tras un rename ya confirmado | Eliminado `os.Stat` posterior al rename en `exportplan.Publish`; el rename es el punto de commit; un fallo de manifiesto devuelve `(plan, "", nil)` con `plan.ManifestError` | `TestPublishManifestFailureConfirmsPublishedFile`, `TestPublishDoesNotStatAfterRename` |
| F-09 | LOW | `ProviderReport` sin canales; `unique_channels` ambiguo; consultas sintéticas y efectivas mezcladas | Serialización aditiva: `TotalsReport` (+`channels_extracted_unique`, `channels_duplicate`, `channels_limited`), `MetricsReport` (+`queries_effective`, `queries_cached`, `extracted_unique_channels`, `duplicate_channels`, `limited_channels`, `emitted_channels`), `ProviderReport` (+`effective_queries`, `cached_queries`, `channels`, `unique_channels`); `unique_channels` = huellas únicas entre todos los `ChannelReport` (incluye limitados) = `extracted_unique_channels` | `TestF09MultipleProvidersSameChannels`, `TestF03CachedIndexQueriesCountExtractionOnce`, `TestF03IndexWithDuplicatesSeparatesCounts` |
| F-10 | LOW | El truncamiento por límite se perdía si la fuente no producía canales | `markTruncated` fija `StateTruncated` siempre que la lectura fue cortada por `MaxBytes` (con o sin canales), conservando diagnóstico del parser si existe y añadiendo `limit.bytes` solo si faltaba | `TestTruncatedLocalPlaylistWithoutEntriesIsTruncated`, `TestTruncatedURLPlaylistWithoutEntriesIsTruncated` |

### 1.1 Correcciones adicionales detectadas por GGA

La revisión final de GGA (`gga run --no-cache`) detectó dos defectos preexistentes en archivos tocados por
la corrección; se corrigieron antes de publicar y quedaron cubiertos con pruebas de regresión:

- **User-Agent obsoleto en validación:** `transport.DefaultUserAgent` conservaba el literal
  `iptvscan/0.2 (autonomous local scanner)` y `app.Run`/`catalog project` construían el transporte sin
  `UserAgent`, por lo que las peticiones de validación no usaban la versión efectiva. Se creó
  `internal/product` como fuente única (`Name`, `UserAgent`), `discovery.Product`/`UserAgent` delegan en
  ella, el transporte usa el nombre del producto sin versión como mínimo y `app.Run`/`catalog project`
  pasan la versión efectiva (`discovery.UserAgent(Version())`). Prueba:
  `TestRunUsesEffectiveVersionUserAgent`.
- **`robots.txt` fail-closed en `WebIndex`:** `robotsAllows` leía el cuerpo vacío de un `5xx`/`429` (o de un
  fallo de red) como política allow-all y descargaba el índice. Ahora `5xx`, `429`, fallo de red o cuerpo
  excesivo/ilegible deniegan todo (RFC 9309 §2.3.1), mientras `4xx` sigue significando «sin
  restricciones»; coincide con el crawler. Pruebas: `TestWebIndexRobotsFailureFailsClosed`,
  `TestWebIndexRobotsNetworkErrorFailsClosed`.

Los banners históricos de `docs/fase-1-bis/04-extractor.md` y `10-matrices.md` también se actualizaron para
no afirmar que el extractor no existe.

## 2. Cambios visibles para el usuario

- El informe JSON de descubrimiento añade campos (nunca elimina los existentes). `unique_channels` significa
  huellas únicas en todos los registros de canal del informe, no exportables.
- `discover` informa en stderr los duplicados exactos reutilizados: `duplicados exactos reutilizaron
  veredicto: N (entradas N, únicas N)`.
- Una fuente W3U ya no convierte la corrida en parcial ni falla con `--strict-sources`; sigue siendo un
  formato no soportado con aviso preciso.
- Una fuente truncada sin canales se reporta `truncated`, no `empty`/`format_error`.
- `transport.Get/GetDetailed` respetan `MaxBytes` y devuelven `limit.bytes` al excederlo.
- La verificación del M3U publicado es estricta (sin caracteres de control ni emparejamientos inválidos).

## 3. Seguridad y contratos preservados

- **SSRF / DNS rebinding / redirecciones / cabeceras cross-origin:** sin cambios en `internal/urlutil` ni
  en la guarda de dial/redirecciones; no se añadieron excepciones ni se redujeron allowlists.
- **D6:** redacción de credenciales y URLs sin cambios; Xtream mantiene redacción en errores y la prueba
  verifica que la contraseña no aparece; los nuevos metadatos de journal/recuentos no guardan URLs nuevas.
- **D5:** exportación sigue decidiéndose solo por clasificación (por defecto `FUNCIONAL`); los duplicados
  exactos reutilizan veredicto, no se exportan dos veces y no cambian la política.
- **L0–L5:** validación multimedia intacta; no se creó ninguna ruta que declare `FUNCIONAL` sin L5.
- **W3U:** sigue siendo formato no soportado explícito, ahora también a nivel de estado de fuente.

## 4. Verificación ejecutada (2026-12-25)

Entorno: Go `1.27.4 linux/arm64` (Termux/PRoot).

```text
$(go env GOROOT)/bin/gofmt -l .     → sin salida (exit 0)
CGO_ENABLED=0 go vet ./...          → sin salida (exit 0)
CGO_ENABLED=0 go test ./... -count=1 → todos los paquetes ok (exit 0)
CGO_ENABLED=0 make build            → ok
CGO_ENABLED=0 make build BUILD_VERSION=0.5.1 → ok; ./bin/iptvscan version → iptvscan 0.5.1
git diff --check                    → sin salida (exit 0)
```

Pruebas de regresión dirigidas verificadas en verde: `go test ./internal/m3u/ ./internal/detect/
./internal/discovery/ ./internal/adapters/xtream/ ./internal/app/ ./internal/exportplan/
./internal/source/ ./internal/transport/ ./internal/cli/ ./internal/e2e/ -count=1`.

**GGA:** se ejecutó `gga run --no-cache`. La primera revisión detectó dos defectos de código en archivos
tocados (User-Agent obsoleto y `robots.txt` fail-open), corregidos en §1.1 con pruebas; la revisión
documental posterior detectó afirmaciones prematuras de publicación y una tabla histórica de cancelación
desalineada, corregidas antes del commit. Cada lote staged se revisó con `gga run --no-cache` y `STRICT_MODE=true` antes de su commit; los hallazgos atribuibles se corrigieron y se repitió la revisión. La revisión final de ambos lotes (implementación/pruebas en `91f19d5` y documentación en `3f49b56`) terminó `STATUS: PASSED` con el perfil sin herramientas `gga-reviewer` (`OPENCODE_AGENT`), manteniendo `PROVIDER="opencode:opencode/hy4-flash-free"`, `RULES_FILE="AGENTS.md"` y `STRICT_MODE=true`, para que la respuesta cumpla el formato estricto de GGA.

**Diferencia pruebas locales vs integración externa:** todas las pruebas anteriores usan servidores HTTP
locales y fixtures deterministas. No se ejecutaron corridas nuevas contra proveedores públicos ni se
comprobó disponibilidad real de streams; las pruebas locales no sustituyen evidencia real de proveedores.

**Race detector (N-04):** el entorno local (`android/arm64` bajo PRoot/Termux) no admite `-race`
(`docs/operatividad/bloqueo-race-arm64.md`); la validación se realizó en CI Linux con el workflow
`.github/workflows/race.yml` (`CGO_ENABLED=1 go test -race ./... -count=1`). Lanzado con
`workflow_dispatch` sobre la rama publicada: run [51820480018](https://github.com/guigerdts/ScannerIPTV/actions/runs/51820480018) con conclusión `success`
sobre el commit de código `1bf9eb6`. El commit final, solo documental, se revalidó con una corrida
adicional de CI sobre el HEAD publicado. **N-04 queda RESUELTO** con esa evidencia de CI Linux.

## 5. Riesgos residuales

- La limitación local de `-race` persiste para desarrollo (`android/arm64`/PRoot); N-04 quedó validado en CI Linux.
- `max_channels` sigue siendo first-come; ahora se distingue explícitamente con `channels_limited`.
- La disponibilidad de fuentes públicas varía entre corridas.
- Un fallo de manifiesto tras el rename deja un M3U publicado sin manifiesto; se informa
  `ManifestError` y no se reintenta automáticamente (política documentada en F-08).
