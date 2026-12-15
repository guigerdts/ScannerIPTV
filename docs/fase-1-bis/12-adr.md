# 12 — Registro de decisiones arquitectónicas (ADR)

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** Cada decisión se clasifica según `S22`:
**Propuesta** / **Aceptada técnicamente** / **Pendiente de aprobación del propietario** / **Rechazada**.

`Aceptada técnicamente` significa que la evidencia sostiene la decisión; **no** equivale a aprobación del
propietario. Ningún ADR de este documento está aprobado salvo que se indique.

---

## ADR-001 — Persistencia de frontier: JSONL append-only (PR-05)

- **Contexto**: frontier es una cola; D6 no la modela; SQLite figuraba como candidata.
- **Decisión**: JSONL append-only + snapshot + compactación, stdlib, escritura atómica.
- **Alternativas**: SQLite/Bolt (rechazada sin medición); base de datos embebida (rechazada).
- **Consecuencias**: cero dependencias; reevaluación solo con medición de F2 bis.
- **Estado**: **RATIFICADO** por el propietario (2026-12-14).

## ADR-002 — Familia `golang.org/x` para HTML, charset e IDN (PR-02, PR-03, PR-08)

- **Contexto**: parsear HTML, decodificar charset y normalizar IDN; D1 permite módulos oficiales de Go bajo
  justificación.
- **Decisión**: `x/net/html`, `x/net/html/charset`, `x/net/idna` + `x/text` (transitiva). BSD-3, sin CGO.
- **Evidencia**: `x/net v0.65.0` (2026-12-09), BSD-3 redistribuible, sin CGO; `charset` arrastra `x/text`
  por `encoding.Encoding`; `html` importado por 12.900 módulos.
- **Consecuencias**: dos entradas nuevas en `go.mod` (ratificar en DEP-01/02); tres paquetes, un módulo.
- **Estado**: **Aceptada técnicamente**. DEP-01/DEP-02 se tratan durante la implementación de F2 bis cuando sean necesarias (orden maestra 2026-12-14).

## ADR-003 — `SourceProcessingState` derivado de la máquina G

- **Contexto**: tres vocabularios de fetch (B, crawl-task, eventos).
- **Decisión**: G es el único estado persistido; B se calcula con `projectB(G,C)`; eventos mueven G.
- **Alternativas**: persistir B (rechazada: estado duplicado y divergente).
- **Consecuencias**: elimina triple vocabulario; exige prueba exhaustiva (G,C)→B.
- **Estado**: **RATIFICADO** por el propietario (2026-12-14).

## ADR-004 — Procedencia en almacén propio; journal D6 intacto

- **Contexto**: el journal de validación no modela procedencia ni admite un campo nuevo sin romper D6.
- **Decisión**: procedencia en almacén propio; join por huella **según `Kind`**: `SourceID.Digest == raw_fingerprint` (URL raw) para `http`/`discovered`, y la preimagen propia (`sha256(absPath)` / `sha256(scheme://host)`) para `file`/`xtream` (`06` §7.1/§8). `url_fingerprint` es solo el dedupe de fuente canónica, no una equivalencia universal.
- **Consecuencias**: journal byte-compatible; no se toca `contract` ni `journal`.
- **Estado**: **Aceptada técnicamente** (no cambia contratos existentes).

## ADR-005 — Precedencia de configuración de cuatro niveles (PR-06)

- **Contexto**: F0A decía 4 niveles (con entorno); F1 v1 decía 3 (sin entorno).
- **Decisión**: `CLI > entorno > archivo > default`, ratificado por la orden S20; aplica a `discover`.
- **Consecuencias**: `IPTVSCAN_DISCOVERY_*`; secretos por variable/token-file, nunca flag/config.
- **Estado**: **RATIFICADO** previamente (S20); no se reabre.

## ADR-006 — Frontier `0600`; cifrado AES-GCM opt-in no adoptado (PR-07)

- **Contexto**: ¿AES-GCM local o `0600` documentado?
- **Decisión**: `0600`/`0700` es el contrato; cifrado queda como puerta documentada, cerrada por defecto.
- **Consecuencias**: sin gestión de clave en esta fase; reevaluación si un operador lo exige.
- **Estado**: **Aceptada técnicamente** (coincide con `F0A/07:78`).

## ADR-007 — Extensión de `SourceKind` con `discovered`

- **Contexto**: `SourceKind` es un enum cerrado (`file|http|xtream|direct`); F1 bis autoriza ampliarlo.
- **Decisión**: agregar `SourceDiscovered = "discovered"`, semánticamente `http` para transporte/validación,
  distinto solo para el informe. Sin campo nuevo en `SourceID`.
- **Alternativas**: campo `Provider/Query/Document` en `SourceID` (rechazada: rompe `m3u`/`journal`/`app`).
- **Consecuencias**: procedencia por huella; `contract` no gana campos.
- **Estado**: **RATIFICADO** por el propietario (2026-12-14).

## ADR-008 — Seis máquinas de dominio + una operativa

- **Contexto**: F0A dice «seis» pero la de crawl es una séptima constatable.
- **Decisión**: A–F dominio, G operativa; «seis» se mantiene para dominio; G deja de ser huérfana.
- **Consecuencias**: `CrawlState` como enum declarado (`01` §4.G).
- **Estado**: **RATIFICADO** por el propietario (2026-12-14).

## ADR-009 — robots.txt incondicional; sin clave de configuración

- **Contexto**: `respect_robots` bool permitía desactivar robots, contradiciendo RFC 9309.
- **Decisión**: robots incondicional; `discovery.respect_robots` no existe.
- **Consecuencias**: operador que no quiera rastrear un sitio desactiva el proveedor.
- **Estado**: **Aceptada técnicamente**.

## ADR-010 — `exported` como estado terminal de F, solo tras `rename`

- **Contexto**: F no tenía estado de éxito; `ProvenanceRecord.verdict` sí incluía `exported`.
- **Decisión**: `ExportState=exported` se emite solo tras `os.Rename` confirmado.
- **Consecuencias**: punto único de verdad «exportado» = commit point de `atomicfile`.
- **Estado**: **Aceptada técnicamente**.

---

## Registro de ratificación del propietario

**Fecha:** 2026-12-14. **Autoridad:** propietario del proyecto, mediante la «Orden maestra — ratificación ADR y
ejecución de Fase 2 bis» (2026-12-14). **Trazabilidad:** `15-cierre-contractual` §13 y sesión ODD del
2026-12-14.

| ADR | Resolución |
|---|---|
| ADR-001 | RATIFICADO |
| ADR-002 | Aceptado técnicamente; DEP-01/DEP-02 se tratan durante la implementación |
| ADR-003 | RATIFICADO |
| ADR-004 | Aceptado técnicamente |
| ADR-005 | RATIFICADO previamente; no reabrir |
| ADR-006 | Aceptado técnicamente |
| ADR-007 | RATIFICADO |
| ADR-008 | RATIFICADO |
| ADR-009 | Aceptado técnicamente |
| ADR-010 | Aceptado técnicamente |

Las ratificaciones habilitan la implementación de F2 bis desde `F2B-00`. No convierten las decisiones
«aceptadas técnicamente» en ratificadas.

---

## Índice de estados

| ADR | Decisión | Estado |
|---|---|---|
| 001 | JSONL frontier | RATIFICADO (2026-12-14) |
| 002 | x/net + x/text | Aceptada técnicamente; DEP-01/02 durante implementación |
| 003 | B derivado de G | RATIFICADO (2026-12-14) |
| 004 | Procedencia en almacén propio | Aceptada técnicamente |
| 005 | Precedencia 4 niveles | RATIFICADO previamente (S20); no reabrir |
| 006 | Frontier 0600 | Aceptada técnicamente |
| 007 | `SourceDiscovered` | RATIFICADO (2026-12-14) |
| 008 | 6+1 máquinas | RATIFICADO (2026-12-14) |
| 009 | robots incondicional | Aceptada técnicamente |
| 010 | `exported` tras rename | Aceptada técnicamente |
