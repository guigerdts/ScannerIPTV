# 14 — Informe final de Fase 1 bis

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** No existe motor de descubrimiento, proveedor,
crawler, frontier ni extractor. Este informe cierra la fase documental; no declara implementación.

## 1. Resultado

Fase 1 bis entrega **contratos técnicos completos y verificables** para que Fase 2 bis se implemente por
TDD sin inventar interfaces, estados ni reglas. Cero código de producción modificado, cero dependencias
añadidas, `SPEC.md` intacto.

## 2. Entregables (13 exigidos por la orden)

| # | Entregable | Documento |
|---|---|---|
| 1 | Contratos técnicos definitivos | `01`–`08` |
| 2 | Modelos de dominio | `01-dominio.md` |
| 3 | Interfaces y responsabilidades | `02`, `07`, `11` |
| 4 | Esquemas de persistencia | `05-frontier-persistencia.md` |
| 5 | Gramática CLI | `08-cli-config.md` |
| 6 | Configuración | `08-cli-config.md` |
| 7 | Política de errores | `10-matrices.md` §1 |
| 8 | Contratos de seguridad | `03` §4, `10` §2 |
| 9 | Pruebas contractuales especificadas | `09-matriz-tdd.md` |
| 10 | Matriz de trazabilidad | `09` §4, `10` §3 |
| 11 | Revisión GGA (código existente) | `13-gga.md` |
| 12 | Revisión final independiente | §6 de este informe |
| 13 | Listo para aprobación del propietario | §7 |

## 3. PR-02 … PR-08 (resueltas o justificadas)

| Incógnita | Estado | Resolución |
|---|---|---|
| PR-02 `x/net/html` | **Resuelto** | Adoptado; BSD-3, v0.65.0, sin CGO (`04` §2) |
| PR-03 charset | **Resuelto** | `charset`+`x/text`; transitiva declarada (`04` §3) |
| PR-04 proveedores | **Resuelto no bloqueante** | GitHub con contrato y límites medidos, no operativo; resto pendiente (`02` §5) |
| PR-05 persistencia | **Resuelto** | JSONL stdlib; SQLite rechazado sin medición (`05` §2) |
| PR-06 nombres/keys | **Resuelto** | `discover`; `discovery.*`; precedencia 4 niveles (`08`) |
| PR-07 cifrado frontier | **Resuelto** | `0600` documentado; AES-GCM opt-in no adoptado (`05` §7) |
| PR-08 IDN | **Resuelto** | `x/net/idna` `ToASCII` (`03` §2) |
| PR-13 `AllowLocalDir` | **Resuelto no bloqueante** | Fuera de alcance descubrimiento (`08` §5) |

## 4. Decisiones por estado (S22)

| Clase | ADR |
|---|---|
| Aceptada (orden S20) | 005 |
| Aceptada técnicamente | 001, 002, 004, 006, 009, 010 |
| Pendiente de aprobación del propietario | 003, 007, 008 + ratificación de dependencias (DEP-01/02) |

Ninguna recomendación se convierte en «aprobada por el propietario».

## 5. Límites y honestidad

- **Ningún benchmark de crawler** se afirma. Los valores de `03` §3 son propuestas; lo único medido son 8
  núcleos, ~240 ms/30 MB por ffprobe y 1,85× a 8× (`F0A/04:60-63`).
- **W3U** se reconoce como formato detectado y no soportado; `unsupported_format` es estado de C; no se
  declara extracción. (Actualización 2026-12-16: W3U es formato no soportado con motivo explícito, sin
  bloqueo de cierre.)
- **Hallazgo ≠ validación**: ningún canal se declara funcional por descubierto; `functional` exige L5 (I-D8,
  I-D9).
- **Mocks ≠ aceptación**: las pruebas documentadas prueban mecánica; el Nivel 5 exige fuentes reales de F4
  bis.

## 6. Revisión final independiente (puntos de control)

**Aviso de honestidad:** se intentó lanzar un verificador de solo lectura en contexto fresco; el runtime
denegó la delegación de subagente. Por tanto esta es una **verificación de convergencia inline** (autoauditoría
+ comprobación cruzada por `grep`/`test -e`), no una revisión por agente independiente. Se deja constancia
para que no se lea como revisión humana externa.

Autoauditoría de coherencia sobre los propios contratos:

| Control | Resultado |
|---|---|
| Toda `S#` con contrato tiene prueba | Sí (`09` §4) |
| Motivos ↔ clases ↔ estados sin colisión | Sí (`10` §1.3) |
| Enums de un eje no reutilizados | Sí (I-D6, ADR-003) |
| `contract.State`/D5 intactos | Sí (`07` §3, §9) |
| Frontera descubrimiento/validación | Sí (`07` §1) |
| `task_id` determinista y testeable | Sí (`05` §3) |
| Redacción D6 en todos los artefactos | Sí (`05` §8, `06` §5) |
| Contradicciones de F0A resueltas o registradas | Sí (`10` §5) |
| Sin cambios de código/`go.mod`/dependencias | Sí (§8) |

Correcciones aplicadas durante esta verificación (no reescrituras de estilo):

- Unificación del prefijo de claves `crawl.*` → `discovery.*` en `03` (17 ocurrencias), coherente con `08`.
- Declaración de `discovery.allowed_schemes` y `discovery.allowed_content_types` en `08`, ya referenciadas
  por el `config_digest` de `01`/`05` (hueco de trazabilidad cerrado).

Esta autocorrección queda dentro de las dos rondas permitidas por `S25` (revisión inicial + verificación).

## 7. Aprobación del propietario

**Aprobado y ratificado el 2026-12-14** por el propietario mediante la «Orden maestra — ratificación ADR y
ejecución de Fase 2 bis»:

1. ADR-003 (B derivado de G), ADR-007 (`SourceDiscovered`) y ADR-008 (6+1 máquinas): **RATIFICADOS**.
2. ADR-001 (JSONL frontier): **RATIFICADO**.
3. DEP-01 (`x/net`) y DEP-02 (`x/text`): aceptadas técnicamente; se tratan durante la implementación cuando
   sean necesarias.
4. ADR-005: ya ratificado por S20; se informa por trazabilidad, no se reabre.

La implementación de F2 bis comienza por `F2B-00`. El detalle de decisiones y correcciones C-01…C-12 sigue en
`15-cierre-contractual.md`.

## 8. Control de integridad (S28)

Verificado en el cierre:

| Requisito | Estado |
|---|---|
| `.go` sin cambios | **OK** — `git diff --name-only '*.go'` vacío |
| `go.mod` intacto | **OK** — `module scanneriptv` + `go 1.27.0`, cero dependencias |
| `sha256(SPEC.md)` conservado | **OK** — `91ee8423…bc57b` |
| Sin dependencias nuevas | **OK** — `go.mod` sin `require` |
| Sin binarios nuevos | **OK** — único binario `bin/iptvscan` (2026-12-14 03:46, previo a esta fase, en `/bin/` ignorado) |
| Históricos no reescritos | **OK** — solo se crearon archivos en `docs/fase-1-bis/` y `odd/tasks/` |
| Enlaces internos resolubles | **OK** — verificado contra `docs/fase-1/*`, `docs/fase-0-ampliada/*`, `internal/*` |
| Matriz de trazabilidad y tickets con criterios | **OK** — `09`, `11` |

## 9. Próximo paso

Con aprobación del propietario de las decisiones de §7, Fase 2 bis implementa `11-tickets` por TDD, en rojo-
verde, empezando por F2B-00 → F2B-01, sin tocar la capa de validación ni D5.

## 10. GGA — nota de alcance

GGA revisó **código Go existente** (no los contratos, que no son código) y devolvió **7 hallazgos**
(G-1…G-7), clasificados en `13-gga.md`. **Cero bloqueantes para los contratos**; todos son deuda/riesgo del
código de validación, no corregidos en esta fase (S7/S24). En particular, **G-2 y G-6 permanecen riesgos
abiertos**: el contrato de descubrimiento los rodea por diseño, pero no los corrige. El resultado `FAILED` de
GGA es del código previo, no de esta entrega.

## 11. Cierre contractual C-01…C-12

Las correcciones de consistencia contractual (C-01…C-12) se documentan en `15-cierre-contractual.md`, que
recoge los 10 puntos exigidos por la orden de cierre, el estado de cada corrección, las ratificaciones
pendientes y el control de integridad. El inventario de tickets queda cerrado en **9** (`F2B-00`…`F2B-08`):
no existen `F2B-09` ni posteriores. Este informe y `15` son complementarios: `15` manda para el estado de
las correcciones; este informe resume la entrega documental.
