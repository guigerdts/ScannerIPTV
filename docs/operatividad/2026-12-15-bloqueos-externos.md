# Bloqueos externos y limitaciones documentadas — cierre definitivo

Fecha: 2026-12-16. Este documento registra solo las limitaciones **reales subsistentes**
que no pueden cerrarse dentro de este entorno con evidencia reproducible. Ninguna se
declara soportada, verificada ni cerrada por compilación o suite verde.

## Detección de carreras (`-race`) en el entorno local

- **Estado:** limitación de entorno; no es bloqueo de producto.
- **Evidencia:** `docs/operatividad/bloqueo-race-arm64.md`; el toolchain nativo
  `android/arm64` rechaza `-race` y el cross `linux/arm64` bajo PRoot falla al iniciar
  TSAN por `unsupported VMA range`.
- **Causa:** el toolchain no soporta `-race` sobre `android/arm64` y PRoot expone VMAs
  incompatibles con ThreadSanitizer.
- **Impacto:** no hay detector automático de carreras en esta máquina; las pruebas de
  concurrencia, estrés, interleaving, cancelación e idempotencia **no** se presentan como
  equivalentes a TSAN.
- **Vía:** CI Linux con `CGO_ENABLED=1 go test -race ./... -count=1`
  (`.github/workflows/race.yml`).
- **Resultado real (2026-12-16):** la primera ejecución
  ([run 49723293081](https://github.com/guigerdts/ScannerIPTV/actions/runs/49723293081), commit `ba4be27`)
  falló con dos `WARNING: DATA RACE` en `internal/discovery`: contadores compartidos escritos por handlers
  de `httptest` y leídos sin sincronización (`TestSlowServerTimeoutRetries`,
  `TestRunResumeSkipsTerminalTasks`, más los de cuota de GitHub/GitLab). Eran defectos del código de prueba,
  no del motor. Se sustituyeron por `atomic.Int64` y la ejecución posterior
  ([run 49724028944](https://github.com/guigerdts/ScannerIPTV/actions/runs/49724028944), commit `44561e9`)
  terminó en **`success`**, y la ejecución final sobre `c6d914c` (run
  [49759992119](https://github.com/guigerdts/ScannerIPTV/actions/runs/49759992119)) también. La limitación
  local subsiste; la medición de carreras existe y está limpia.
- **Responsable:** CI.

## Variabilidad de fuentes públicas

- **Estado:** limitación operativa documentada, no bloqueo.
- **Evidencia:** `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`:
  la disponibilidad multimedia medida cambió entre corridas (canales `advance.ok` en la
  corrida B y en la C), aunque la extracción y la validación real quedaron demostradas.
- **Causa:** las fuentes públicas cambian de disponibilidad, resolución y liveness sin
  aviso; un canal válido en una corrida puede dejar de responder en otra.
- **Impacto:** un resultado `FUNCIONAL` es una observación de la corrida, no una garantía
  permanente del canal. El producto no promete estabilidad de terceros.
- **Condición de resolución:** no aplica; es una propiedad del dominio. La corrida real
  reproducible por el operador es la evidencia válida.

## W3U (formato no soportado, no bloqueo)

- **Estado:** UNSUPPORTED, con motivo explícito. No condiciona el cierre del producto.
- **Evidencia:** `internal/adapters/w3u/w3u.go` (`Current().Format == "unsupported"`),
  `internal/source/source.go` (`w3u.unsupported`), `internal/discovery/extract.go`
  (`unsupported_format`, documento `"w3u"`), `TestExtractW3UUnsupported`,
  `TestCurrentReportsUnsupportedFormat`, `TestFlowW3UUnsupported`.
- **Causa:** no hay especificación pública estable ni adaptador implementado y probado.
- **Impacto:** un documento W3U se reconoce y rechaza con precisión como formato no
  soportado (nunca como canal muerto ni exportable). No se implementa por conjetura. Un
  catálogo JSON IPTV es un requisito distinto y no se confunde con W3U.
- **Condición de resolución:** si en el futuro aparece una especificación estable, se
  evaluará como requisito nuevo; hoy no se exige adaptador, muestras ni documentación
  externa para cerrar.

## Firewall y alcance SSRF

- **Estado:** restricción de diseño permanente (no bloqueo).
- **Evidencia:** `internal/transport` (pin DNS, allowlist de esquemas, headers por
  origen), `internal/app/validator.go` (ffprobe solo sobre archivo local).
- **Impacto:** no se accede a loopback/redes privadas salvo la excepción explícita de
  pruebas locales; no se evaden auth, DRM, CAPTCHA, geobloqueo, rate limits ni
  `robots.txt`. No es una limitación a resolver, sino una garantía.
