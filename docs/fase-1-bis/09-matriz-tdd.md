# 09 — Matriz de pruebas contractuales (TDD)

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** Esta matriz **especifica** pruebas; no las
ejecuta. Ningún nivel se declara superado por estar documentado (`S10`).

## 1. Método TDD exigido

Secuencia obligatoria (`S9`): comportamiento → ejemplos entrada/salida → invariantes → pruebas
contractuales → interfaces → casos límite → criterios de aceptación → tickets. La interfaz se deriva de la
prueba, nunca al revés.

Para F2 bis, cada contrato se implementa en rojo-verde: se escribe primero la prueba contractual de este
documento, se observa el fallo (RED), se implementa lo mínimo para pasarla (GREEN), se refactoriza con la
prueba verde. Una prueba por regla solicitada, más una prueba de no-regresión por cada comportamiento
existente que el código toque (opciones, parsers, helpers compartidos).

## 2. Definición de niveles (congelada, `S10`)

| Nivel | Qué prueba | Qué **no** prueba |
|---|---|---|
| 1 — Unitaria contractual | Reglas puras, determinismo, invariantes de tipo | Integración real, red |
| 2 — Integración mecánica | Adaptadores y fronteras con mocks/locales | Fuentes reales |
| 3 — Seguridad | SSRF, cabeceras cruzadas, redacción, límites | Comportamiento de negocio |
| 4 — End-to-end | Flujo completo con servidores mock locales | Evidencia de fuentes reales |
| 5 — Evidencia real | Fuentes autorizadas reales | — |

**Regla dura:** un mock o un servidor local demuestra mecánica, nunca aceptación de producto (`AGENTS.md`:
«Mocks… nunca cuentan como prueba de aceptación»). La evidencia de Nivel 5 es de F2 bis/F4 bis con fuentes
autorizadas; no se simula aquí.

## 3. Catálogo de pruebas por contrato

### 3.1 Dominio (`01-dominio`)

| ID | Regla | Nivel |
|---|---|---|
| I-D1 | Estado de fuente no asigna estado de canal | 1 |
| I-D2 | Todo canal tiene ≥1 camino de procedencia | 1 |
| I-D3 | Consolidación conserva procedencia | 2 |
| I-D4 | Claves de dedupe por eje | 1 |
| I-D5 | Todo cambio de estado tiene evento previo | 2 |
| I-D6 | Un enum por eje, no reutilizado | 1 (estático) |
| I-D7 | `unsupported_format` terminal de C, no de canal | 1 |
| I-D8 | `functional` exige L5; descubrimiento no crea L5 | 4 |
| I-D9 | Hallazgo ≠ `LevelAdvance` | 1 |
| I-D10 | `query_id`/`task_id` deterministas; `run_id` único por ejecución | 1 |
| I-D11 | `budget_exhausted` es fin de alcance, no error | 2 |
| I-D12 | Sin secretos en artefactos | 3 |
| I-D13 | Identidades de dominios distintos no son equivalentes sin regla; join por `Kind` | 1 |

### 3.2 Proveedores (`02-proveedores`)

`T-PRV-01`…`T-PRV-10` — todos Nivel 1–2. Aislamiento ante fallo (`T-PRV-02`, `T-PRV-07`), cuota sin
reintento (`T-PRV-03`), determinismo de orden (`T-PRV-09`), cierre idempotente (`T-PRV-10`).

### 3.3 Crawler (`03-crawler`)

`T-CRW-01`…`T-CRW-14`. Canonicalización/IDN (`T-CRW-01`–`03`, Nivel 1); política de acceso y SSRF
(`T-CRW-04`–`06`, Nivel 3); límites (`T-CRW-07`–`08`, `T-CRW-14`, Nivel 3); ciclos (`T-CRW-09`–`10`,
Nivel 2); redirecciones y timeout/cancelación (`T-CRW-11`–`13`, Nivel 2–3).

### 3.4 Extractor (`04-extractor`)

`T-EXT-01`…`T-EXT-12`. Parseo y atributos (`T-EXT-01`–`03`, Nivel 1); límites del parser y charset
(`T-EXT-04`–`06`, Nivel 1); W3U reconocido-sin-extraer (`T-EXT-07`, Nivel 1); delegación a detectores
existentes (`T-EXT-08`, Nivel 2); truncamiento y descartes (`T-EXT-09`–`12`, Nivel 1–3).

### 3.5 Frontier y persistencia (`05-frontier-persistencia`)

`T-FRN-01`…`T-FRN-10`. Determinismo de `task_id` (`T-FRN-01`–`03`, Nivel 1); recuperación de lease y replay
(`T-FRN-04`, `T-FRN-09`–`10`, Nivel 2); integridad de snapshot (`T-FRN-05`, Nivel 2); compactación
(`T-FRN-06`, Nivel 2); seguridad de almacén (`T-FRN-07`–`08`, Nivel 3).

### 3.6 Procedencia y dedupe (`06-procedencia-dedupe`)

`T-PRV-PROV-01`…`T-PRV-PROV-10`. Linaje (`T-PRV-PROV-01`–`02`, Nivel 1–2); redacción/join
(`T-PRV-PROV-03`, `T-PRV-PROV-08`–`09`, Nivel 3); `exported` solo tras `rename`
(`T-PRV-PROV-04`–`05`, Nivel 2); dedupe por contenido (`T-PRV-PROV-06`, Nivel 2); no-colisión de motivos
(`T-PRV-PROV-07`, Nivel 1); reanudación (`T-PRV-PROV-10`, Nivel 2).

### 3.7 Integración (`07-integracion-validador`)

`T-INT-01`…`T-INT-08`. `indeterminate` sin L5 (`T-INT-01`, Nivel 4); no escritura de `contract.State`
(`T-INT-02`, `T-INT-07`, Nivel 1 estático+runtime); `discovered` aceptado (`T-INT-03`, Nivel 2);
procedencia múltiple y exportación única (`T-INT-04`, Nivel 4); cancelación y idempotencia (`T-INT-05`–`06`,
Nivel 2); journal byte-compatible (`T-INT-08`, Nivel 2).

### 3.8 CLI y configuración (`08-cli-config`)

`T-CLI-01`…`T-CLI-10` (+ `T-CLI-03b/03c`). Exit codes y validación (`T-CLI-01`–`02`, `T-CLI-06`–`07`,
Nivel 1–2); precedencia de cuatro niveles (`T-CLI-03`–`03c`, Nivel 1); secreto fuera de flags (`T-CLI-04`,
Nivel 3); proveedor sin credencial no aborta (`T-CLI-05`, Nivel 2); `--dry-run` sin efectos (`T-CLI-08`,
Nivel 2); claves eliminadas rechazadas (`T-CLI-09`–`10`, Nivel 1).

## 4. Trazabilidad Spec → pruebas

| Spec | Contrato | Pruebas que la cubren |
|---|---|---|
| S11 | Modelo de dominio | I-D1…I-D13 |
| S12 | Fuente/canal/referencias | I-D1, I-D2, I-D3, I-D4 |
| S13 | Seis máquinas + D5 | I-D1, I-D5, I-D7; `01` §4 |
| S14 | Proveedores-capacidades | T-PRV-01…T-PRV-10 |
| S15 | Crawler | T-CRW-01…T-CRW-16 |
| S16 | Extractor / PR-02,03 / W3U | T-EXT-01…T-EXT-12 |
| S17 | Frontier / PR-05,07 | T-FRN-01…T-FRN-13 |
| S18 | Procedencia / PR-08 | T-PRV-PROV-01…12; T-CRW-01/03 |
| S19 | Integración con validador | T-INT-01…T-INT-08 |
| S20 | CLI / PR-06 | T-CLI-01…T-CLI-10 |
| S24 | Revisión GGA (código, no implementación) | `13-gga` |
| S28 | Integridad | `14-informe` §control de integridad |

### 4.1 Trazabilidad ticket ↔ prueba (inventario cerrado: 9 tickets)

| Ticket | Pruebas de aceptación (IDs estables) | Nivel mínimo |
|---|---|---|
| F2B-00 | I-D4, I-D6 (estático) | 1 |
| F2B-01 | I-D5, I-D7, T-DOM-01 (matriz G×C completa) | 1–2 |
| F2B-02 | T-PRV-01…10 | 1–2 |
| F2B-03 | T-CRW-01…16 (incluye pin-DNS `T-CRW-15` y bombas `T-CRW-14/16`) | 1–3 |
| F2B-04 | T-EXT-01…12 | 1–3 |
| F2B-05 | T-FRN-01…13 | 1–3 |
| F2B-06 | T-PRV-PROV-01…12 | 1–3 |
| F2B-07 | T-INT-01…08 | 1–4 |
| F2B-08 | T-CLI-01…10 (+`03b`/`03c`) | 1–3 |

Cada ticket debe reportar, para cada prueba, el resultado **observado** (RED/GREEN), no la mera existencia
del documento. Este es el único inventario: **no hay F2B-09 ni posteriores**.

## 5. Regla de cobertura de aceptación

- Cada `S#` con contrato tiene ≥1 prueba de Nivel 1 como mínimo.
- Toda frontera de seguridad (`03`/`06`/`07`) tiene ≥1 prueba de Nivel 3.
- **Seguridad = Nivel 3 como mínimo**: SSRF/pin-DNS, cabeceras cross-origen, redacción, límites y bombas de
  descompresión se prueban en Nivel 3 (`T-CRW-05/06/14/15/16`, `T-EXT-04/09`, `T-FRN-07/08`,
  `T-PRV-PROV-03/08`). Una prueba de Nivel 1 no satisface una invariante de seguridad.
- Ninguna prueba se declara «superada» en esta fase: solo se especifica. El estado de cada prueba en F2 bis
  es responsabilidad de F2 bis.
- Los identificadores `T-*` son estables y se reutilizan en los tickets (`11-tickets`, `09` §4.1) como
  criterio de aceptación.

## 6. Casos límite globales (presentes en todos los contratos)

| Límite | Comportamiento esperado | Dónde |
|---|---|---|
| Cero resultados | Éxito, resultado vacío | T-PRV-01, T-CLI-07 |
| Uno solo | Sin casos degenerados | T-EXT-01 |
| Cancelación | Estado coherente, sin corrupción | T-CRW-13, T-INT-05 |
| Reintento agotado | Terminal, no bucle | T-PRV-03, T-FRN-04 |
| Reentrada/reanudación | Idempotente | T-FRN-09, T-INT-06, T-PRV-PROV-10 |
| Orden de entradas | Determinista | T-PRV-09, T-FRN-01 |
