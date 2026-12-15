# Bloqueos externos y limitaciones documentadas — cierre Fase 5

Fecha: 2026-12-15. Este documento registra los pendientes que **no** pueden cerrarse
dentro de este entorno con evidencia reproducible, con causa, impacto, condición de
resolución, responsable y prueba pendiente. Ninguno se declara soportado, verificado
ni cerrado por compilación o suite verde.

## W3U (A4, D8)

- **Estado:** BLOCKED_EXTERNAL (`unsupported_format` / `w3u.unsupported`).
- **Evidencia:** `internal/adapters/w3u/w3u.go` (`Current().Requirement == "pending"`,
  `ClosesA4 == false`), `internal/source/source.go` (rechazo `w3u.unsupported`),
  `internal/discovery/extract.go` (`unsupported_format`, documento `"w3u"`),
  `internal/e2e/unsupported_test.go` (`TestFlowW3UUnsupported`),
  `internal/discovery/extract_test.go` (`TestExtractW3UUnsupported`),
  `docs/fase-1/03-reglas-de-funcionamiento.md` §8.1.
- **Causa:** no existe especificación pública estable ni muestras verificables de W3U;
  la búsqueda web de referencia devolvió HTTP 402 (registrado en el ticket, L4).
- **Impacto:** un documento W3U se reconoce y rechaza con precisión como formato no
  soportado (nunca como canal muerto ni exportable). No se implementa adaptador ni se
  marca soportado por conjetura. JSON de catálogo IPTV es un requisito distinto y no se
  confunde con W3U.
- **Condición de resolución:** especificación oficial estable o muestras reales
  acompañadas de esquema y origen autorizado que permitan prueba reproducible.
- **Responsable:** owner/operador que aporte la especificación o muestras verificables.
- **Prueba pendiente:** adaptador W3U con esquema validado, fixtures reales, detección
  y flujo integral que deje de emitir `unsupported_format` para un W3U válido.

## Detección de carreras (`-race`) en el entorno

- **Estado:** BLOCKED_EXTERNAL (herramienta).
- **Evidencia:** `docs/operatividad/bloqueo-race-arm64.md`; sonda L3 del ticket:
  nativo `android/arm64` rechaza `-race`; cross `linux/arm64` falla al iniciar TSAN por
  `unsupported VMA range`.
- **Causa:** el toolchain no soporta `-race` sobre `android/arm64` y PRoot expone VMAs
  incompatibles con ThreadSanitizer.
- **Impacto:** no hay detector automático de carreras; se ejecutan pruebas alternativas
  de concurrencia, estrés, interleaving, cancelación e idempotencia, sin presentarlas
  como equivalentes.
- **Condición de resolución:** Linux nativo (amd64/arm64, sin PRoot) o CI con TSAN.
- **Responsable:** entorno/CI.
- **Prueba pendiente:** `CGO_ENABLED=1 go test -race ./... -count=1`.

## Interoperabilidad A16 con reproductor independiente

- **Estado:** BLOCKED_EXTERNAL (reproductor).
- **Evidencia:** `docs/operatividad/a16-contrato-salida-m3u.md`; fixture
  `internal/m3u/testdata/a16-compat.m3u` y `TestA16CompatibilityFixtureRoundTrip`;
  ausencia local de `mpv`, `vlc`, `mediainfo`, `ffplay`; `/root/CoperNicoTV` es app
  Android/Kotlin y no se modifica ni se ejecuta en este entorno.
- **Causa:** no hay reproductor independiente real instalado ni runtime Android.
- **Impacto:** el contrato de salida M3U está verificado localmente; la importación y
  reproducción en un reproductor real no se observó.
- **Condición de resolución:** dispositivo/emulador Android con CoperNicoTV o un
  reproductor independiente instalado y una fuente autorizada para la prueba.
- **Responsable:** owner/operador con el dispositivo y la fuente.
- **Prueba pendiente:** importar `ListaIPTV.m3u` generado por `iptvscan` con al menos un
  canal `FUNCIONAL`, reproducir y registrar evidencia observable.

## Descubrimiento real (A-D1 parcial / A-D7 abierto)

- **Estado:** BLOCKED_EXTERNAL para la fuente real; el motor está implementado y
  probado localmente, no operativo como capacidad de producto validada.
- **Evidencia:** `README.md` §14 y §19; `AGENTS.md` (A-D1 parcial, A-D7 abierto);
  pruebas de descubrimiento con proveedores y servidores locales.
- **Causa:** las APIs públicas de proveedores responden consultas reales, pero ninguna
  fuente descubierta produjo todavía un canal reproducible validado de punta a punta.
- **Impacto:** el descubrimiento no se presenta como capacidad terminada ni sus
  contratos como congelados; se mantiene el alcance sin ampliar dependencias.
- **Condición de resolución:** ejecución autorizada contra proveedores/servidores
  reales con evidencia reproducible de extracción y validación de un canal.
- **Responsable:** owner/operador con autorización de fuentes.
- **Prueba pendiente:** corrida real documentada con fuente autorizada, trazabilidad de
  procedencia y resultado L0–L5 verificable.

## Derechos de redistribución reales (A-D9)

- **Estado:** mecanismo IMPLEMENTED con pruebas locales; declaraciones reales de
  fuentes externas pendientes del operador.
- **Evidencia:** `internal/contract/rights.go`, `rights_test.go`,
  `internal/classify/classify.go` (`ExportWithRights`), `internal/app/app.go`
  (`RightsExcluded`), `internal/cli/discover.go` (`--source-rights`).
- **Causa:** el sistema nunca infiere autorización; cada fuente descubierta real
  necesita una declaración revisada por el operador con evidencia, licencia/fecha/alcance.
- **Impacto:** sin declaración, una fuente descubierta queda en `permission_unknown` y
  no se exporta (falla cerrado). No es un bloqueo de implementación sino una entrada
  operativa necesaria.
- **Condición de resolución:** el operador aporta y revisa las declaraciones de
  derechos de las fuentes que desea redistribuir.
- **Responsable:** owner/operador.
- **Prueba pendiente:** corrida real con declaración válida y resultado de exportación
  conforme a la política.
