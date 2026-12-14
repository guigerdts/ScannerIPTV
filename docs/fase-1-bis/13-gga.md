# 13 — Revisión GGA (baseline del código existente)

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** GGA revisó **código Go existente** (capa de
validación), no los contratos (que no son código). No se modificó código de producción.

## 1. Qué revisó GGA y qué no

- **Revisó**: los paquetes Go existentes staged (`internal/app`, `source`, `transport`, `jobs`, `journal`,
  `config`, `cli`, `atomicfile`, `contract`, `urlutil`, `go.mod`) contra las reglas duras de `AGENTS.md`.
- **No revisó**: los contratos de descubrimiento, porque no existe implementación que revisar. GGA no se
  presenta como validación de un motor inexistente (`S24`).

## 2. Resolución del proveedor (bloqueo previo superado)

La orden `S6` exige GGA operativo al principio. Estado del entorno:

| Proveedor | Resultado |
|---|---|
| `claude` | CLI ausente |
| `gemini` 0.45.2 | Sin método de auth (`GEMINI_API_KEY`/settings vacío); exit 41 |
| `ollama` | Sin servidor |
| **`opencode` + modelo free** | **Operativo** — `opencode/deepseek-v4.1-flash-free` |

Decisión: se configuró `.gga` con `PROVIDER="opencode:opencode/deepseek-v4.1-flash-free"`, Go
(`*.go,*.mod`), exclusiones `*_test.go,testdata/**,bin/**,runs/**,go.sum`, `RULES_FILE="AGENTS.md"`,
`TIMEOUT=600`. Prueba de humo (`gga run --no-cache` sobre `go.mod`+`urlutil.go`): `STATUS: PASSED`.
Baseline completo de frontera ejecutado con resultado `STATUS: FAILED` (EXIT=1) con hallazgos sobre código
existente.

## 3. Hallazgos y clasificación (S7)

Clasificación permitida: **Bloqueante para contratos / Riesgo que requiere contrato explícito / Deuda
existente no bloqueante / Falso positivo.** Ninguno se corrige en esta fase (`S7`,`S24`).

| # | Archivo / símbolo | Hallazgo | Requisito afectado | Clasificación |
|---|---|---|---|---|
| G-1 | `internal/app/validator.go` — `sniffBytes`, `probePrefixBytes`, fallbacks `32<<20`/`8<<20` | Caps de bytes/cortes de clasificación hardcodeados, no en `config.Limits` | «download limits y classification thresholds son configuración con default documentado, no hardcode» | **Deuda existente no bloqueante** (capa de validación, no de descubrimiento) |
| G-2 | `internal/cli/cli.go` — `dispatch`, `if ctx.Err() != nil { return ExitCancelled }` | Exit code `3` puede contradecir el `rename` ya confirmado → ambigüedad retorno/archivo final | «Never leave an ambiguous state between return value, final file, and journal» | **Riesgo que requiere contrato explícito** |
| G-3 | `internal/app/validator.go` — `var _ = filepath.Base` | Código muerto para forzar compilación de un import | limpieza, no dejar andamiaje | **Deuda existente no bloqueante** |
| G-4 | `internal/cli/cli.go` — `type passwordStdin` | Tipo declarado y nunca usado | código muerto | **Deuda existente no bloqueante** |
| G-5 | `internal/app/app.go` — `writeSummary(..., exit int)` → `_ = exit` | Parámetro aceptado y descartado | parámetros muertos | **Deuda existente no bloqueante** |
| G-6 | `internal/app/validator.go` — `inspectDirect` | Emite `resources.read` OK **y** `resources.short_read` para el mismo nivel (evidencia L3 contradictoria) | evidencia por nivel única y coherente | **Riesgo que requiere contrato explícito** |
| G-7 | `internal/app/validator.go` — `l4Bytes` usa `os.CreateTemp("", ...)` | Temp en dir del sistema, no en `/tmp/opencode` (convención de entorno) | convención de scratch | **Deuda existente no bloqueante** |

## 4. No verificable por GGA (fuera de alcance de los archivos enviados)

- La precedencia `--strict` vs. `export.include_warnings` depende de `classify.Policy.Classify`, no
  incluido. **Acción diferida**: cuando F2 bis integre, una prueba (`T-INT`) debe demostrar que `--strict`
  mantiene precedencia (D5). No se asume.
- Las pruebas de cabeceras cross-origen y el comportamiento DRM/`#KODIPROP` viven en paquetes no enviados
  (`m3u`, `classify`). Nuestro contrato de descubrimiento **no depende** de esos detalles; se reutilizan sin
  reimplementarlos.

## 5. Resultado sobre los contratos (lo que importa a Fase 1 bis)

- **Cero hallazgos bloqueantes para los contratos.** Los hallazgos son deuda/riesgo del **código de
  validación preexistente**; el contrato de descubrimiento los **rodea por diseño**, pero eso **no** los
  resuelve en el código existente:
  - **G-2 (ambigüedad exit/commit) sigue siendo un riesgo abierto.** El contrato de descubrimiento **no lo
    hereda** porque `01-dominio` §4.F emite `ExportState=exported` **solo** tras el `rename` confirmado, y
    reutiliza `atomicfile.Publish` como commit point en lugar de construir encima de `dispatch`. Pero el
    defecto original (un exit `3` que puede contradecir el `rename` ya confirmado) **permanece** en
    `internal/cli`. Neutralizarlo por diseño **no** equivale a corregirlo: se registra como **riesgo
    existente**, no como resuelto.
  - **G-6 (evidencia L3 contradictoria) sigue siendo un riesgo abierto** en `internal/app/validator.go`; el
    contrato de descubrimiento no lo toca ni lo corrige.
  - G-1/G-3/G-4/G-5/G-7 son deuda de la capa de validación; los contratos fijan sus propios límites en
    `discovery.*` (`08-cli-config` §1.4) y no dependen de esos constantes.
- **Ningún contrato se apoya en el comportamiento defectuoso.** Donde el código existente es ambiguo, el
  contrato lo rodea; **rodear un defecto no lo cierra**.

## 6. Decisión honesta de cierre

- GGA validó **código existente** y falló por deudas/riesgos preexistentes. No se presentan como
  aprobación, y no se corrigen en esta fase (`S7`,`S24`).
- El baseline queda **ejecutado y documentado**; su resultado `FAILED` es del código existente, no de los
  contratos.
- Los hallazgos G-1…G-7 quedan como **entrada para la fase de mantenimiento de código** (posterior), no como
  pendientes de Fase 1 bis. **G-2 y G-6 permanecen riesgos abiertos** hasta que esa fase los corrija; el
  contrato los rodea, no los resuelve.
