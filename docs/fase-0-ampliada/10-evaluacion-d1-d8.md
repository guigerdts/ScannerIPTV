# 10 — Evaluación de D1–D8 bajo el producto ampliado

**Estado: evaluación documental. Ninguna capacidad nueva está implementada (`DISEÑADO / NO IMPLEMENTADO`).
No autoriza a reescribir código ni a cambiar D5 por conveniencia.**

Clasificación permitida: **CONSERVAR**, **CONSERVAR CON AJUSTES**, **REVISAR EN FASE POSTERIOR**,
**REEMPLAZAR**.

---

## D1 — Go 1.27, stdlib, sin CGO

- **Estado actual:** vigente. Todo se compila con `CGO_ENABLED=0`; el binario es estático.
- **Compatibilidad con el producto nuevo:** alta para concurrencia, cancelación, red y filesystem.
- **Ventajas:** despliegue simple en Termux/aarch64; sin toolchain C; binario único.
- **Limitaciones:** la stdlib **no** trae parser HTML5; el descubrimiento necesita extraer enlaces.
- **Riesgos:** adoptar un parser de terceros sin evaluar tamaño/licencia/mantenimiento; romper la promesa
  "stdlib" sin registrarlo.
- **Cambios requeridos:** permitir explícitamente módulos oficiales del proyecto Go (`golang.org/x/...`)
  bajo justificación documentada; no abrir la puerta a dependencias arbitrarias.
- **Recomendación:** **CONSERVAR CON AJUSTES.** Ajuste acotado: `x/net/html` (y `x/net/html/charset` +
  `x/text` si se necesita charset) como excepción oficial, ratificada en Fase 1 bis.
- **Evidencia:** `go.mod` sin dependencias externas; `README.md` §13; Context7 sobre `x/net/html` (§`05`).

## D2 — `net/http`, `context`, `Transport` propio, semáforo por host

- **Estado actual:** implementado en `internal/transport`, `internal/urlutil`, `internal/jobs`.
- **Compatibilidad:** alta. El crawler reutiliza transporte, SSRF, redirecciones y semáforo.
- **Ventajas:** control fino de timeouts, cabeceras, límites y revalidación.
- **Limitaciones:** no incluye política de crawl (robots, presupuestos, frontier); hay que construirla
  encima.
- **Riesgos:** reutilizar el cliente de validación sin separar política de crawl; SSRF en destinos
  secundarios del descubrimiento.
- **Cambios requeridos:** un cliente de crawl con User-Agent propio, política de `robots.txt`, presupuestos y
  registro; reutilizar las primitivas de seguridad existentes.
- **Recomendación:** **CONSERVAR CON AJUSTES** (capa de política encima, sin reescribir el transporte).
- **Evidencia:** `internal/transport/transport.go:69` (único `http.Client`), pruebas de transporte; docs
  `fase-1/03`.

## D3 — ffprobe externo exclusivamente en L4

- **Estado actual:** implementado; ffprobe recibe solo bytes locales, nunca red.
- **Compatibilidad:** total. El descubrimiento solo alimenta candidatos; la validación no cambia.
- **Ventajas:** evidencia real de decodificación; barrera SSRF.
- **Limitaciones:** coste ~240 ms/30 MB por invocación; tope global.
- **Riesgos:** que el descubrimiento envíe demasiados candidatos a L4 y sature el entorno.
- **Cambios requeridos:** ninguno en D3; el embudo debe filtrar en L0–L3 antes de L4.
- **Recomendación:** **CONSERVAR** (sin cambios).
- **Evidencia:** `internal/media`, `internal/app`; `docs/fase-0/03`, D3; AGENTS (ffprobe solo L4).

## D4 — DASH sin cliente completo

- **Estado actual:** validación de MPD, sin reproducción completa.
- **Compatibilidad:** total.
- **Ventajas:** alcance acotado y honesto.
- **Limitaciones:** canales DASH solo alcanzan lo que permita la validación existente.
- **Riesgos:** declarar soporte DASH completo sin serlo.
- **Cambios requeridos:** ninguno.
- **Recomendación:** **CONSERVAR**.
- **Evidencia:** `internal/adapters/dash`, `docs/fase-0/03` D4.

## D5 — Exportación `functional` / `functional_with_warnings` / `strict`

- **Estado actual:** por defecto solo `functional`; `--include-warnings` añade advertencias;
  `--strict` cancela config que habilitó warnings.
- **Compatibilidad:** total. El descubrimiento no cambia la política.
- **Ventajas:** protege la calidad de la salida; evita exportar canales dudosos.
- **Limitaciones:** reduce el volumen exportado (es intencional).
- **Riesgos:** que un canal descubierto se exporte por "existir"; que alguien relaje D5 para "llenar" la
  lista.
- **Cambios requeridos:** ninguno. **D5 no se cambia por conveniencia.**
- **Recomendación:** **CONSERVAR**. Un canal descubierto solo se exporta si alcanza L5 y el estado permitido
  (A-D6).
- **Evidencia:** `internal/classify`, `docs/fase-1/02` §2–§3, `README.md` §9.

## D6 — Journal JSONL con SHA-256 y URL redactada

- **Estado actual:** implementado para validación (`run.json`, `events.jsonl`, `summary.json`).
- **Compatibilidad:** parcial. Sirve como patrón; no alcanza como frontier ni procedencia.
- **Ventajas:** sin dependencias, auditable, redacción por denegación.
- **Limitaciones:** no modela trabajos pendientes/en curso ni leases; no es una cola.
- **Riesgos:** reutilizar el journal de validación como frontier y perder reanudación; mezclar secretos.
- **Cambios requeridos:** esquema nuevo de frontier/procedencia (§`07`, §`08`), reutilizando atomicidad y
  redacción; mantener el journal de validación separado.
- **Recomendación:** **CONSERVAR CON AJUSTES** (extender, no reemplazar).
- **Evidencia:** `internal/journal`, `internal/atomicfile`, `docs/fase-1/03` §6.

## D7 — Binario estático y Makefile

- **Estado actual:** `make build/test/lint/cover`; `make race` bloqueado en `android/arm64`.
- **Compatibilidad:** total.
- **Ventajas:** reproducible en el entorno objetivo.
- **Limitaciones:** `-race` no disponible en este entorno.
- **Riesgos:** declarar pruebas de carrera ejecutadas cuando no lo fueron.
- **Cambios requeridos:** ninguno; documentar el bloqueo donde corresponda.
- **Recomendación:** **CONSERVAR**.
- **Evidencia:** `Makefile`, `README.md` §19, `AGENTS.md` (entorno).

## D8 — W3U no soportado sin evidencia verificable

- **Estado actual (2026-12-16):** W3U es formato no soportado con motivo explícito; no bloquea el cierre.
- **Compatibilidad:** el descubrimiento puede **reconocer y registrar** una referencia W3U como fuente
  candidata con `unsupported_format`; sigue sin extraerla ni soportarla.
- **Ventajas:** no se implementa por conjetura; el hallazgo no se pierde ni se disfraza de error de red.
- **Limitaciones:** un hallazgo W3U se clasifica como no soportado, no como canal caído.
- **Riesgos:** que el descubrimiento lo trate como error de red y ensucie métricas; que "reconocer" se
  confunda con "soportar".
- **Cambios requeridos:** el extractor reconoce W3U y emite `unsupported_format` con precisión, sin parsear
  el contenido ni declararlo funcional.
- **Recomendación:** **CONSERVAR** (D8) y **REVISAR EN FASE POSTERIOR** la incorporación de W3U solo con
  especificación verificable y muestras.
- **Evidencia:** `internal/adapters/w3u/w3u.go`, `docs/fase-1/03` §8.1, `SPEC.md` A4.

---

## Resumen

| Decisión | Veredicto |
|---|---|
| D1 | CONSERVAR CON AJUSTES (módulos oficiales `x/` justificados) |
| D2 | CONSERVAR CON AJUSTES (política de crawl encima) |
| D3 | CONSERVAR |
| D4 | CONSERVAR |
| D5 | CONSERVAR (no se toca) |
| D6 | CONSERVAR CON AJUSTES (extender con frontier/procedencia) |
| D7 | CONSERVAR |
| D8 | CONSERVAR (W3U) + REVISAR EN FASE POSTERIOR su soporte |

Ninguna decisión se reemplaza. Ninguna autoriza a reescribir el código existente.
