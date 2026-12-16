# 15 — Cierre contractual C-01…C-12

> **ESTADO HISTÓRICO (2026-12-14).** Cierre documental de contratos de diseño. **ESTADO VIGENTE
> (2026-12-16):** los contratos fueron aprobados el 2026-12-14 y su implementación (Fases 2 bis y 4) quedó
> validada con corridas reales el 2026-12-15; el estado vigente está en `README.md` y `SPEC.md` §31.

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO (histórico).** Este documento cierra **documentalmente** las
correcciones de consistencia contractual C-01…C-12 sobre `docs/fase-1-bis/`. **No** implementa Fase 2 bis,
**no** modifica código, **no** añade dependencias y **no** toca `SPEC.md`, `go.mod`, `go.sum` ni ningún `.go`.

> **Estado de aprobación.** El propietario **ratificó** las decisiones de §13 el **2026-12-14** mediante la
> «Orden maestra — ratificación ADR y ejecución de Fase 2 bis». El cierre documental queda **APROBADO POR EL
> PROPIETARIO** y habilita la implementación de F2 bis desde `F2B-00`. Las decisiones «aceptadas técnicamente»
> no se convierten en ratificadas por este acto; su tratamiento sigue su propio régimen (§13).

---

## 0. Precondiciones de integridad verificadas al cerrar

| Requisito | Verificación | Estado |
|---|---|---|
| `sha256(SPEC.md)` | `sha256sum SPEC.md` | **OK** — `91ee8423ac095460def264674968afa73c1c5733db06e45642dca98fd24bc57b` |
| `.go` sin cambios | `git diff --stat -- '*.go'` | **OK** — vacío |
| `go.mod`/`go.sum` sin cambios | `git diff --stat -- go.mod go.sum` | **OK** — vacío |
| Sin dependencias nuevas | `go.mod` sin `require` de descubrimiento | **OK** |
| Sin operaciones Git | no se ejecutó `add`/`commit`/`push`/`reset`/`clean`/`checkout`/`rebase` | **OK** |
| Históricos no reescritos | solo se editó/creó documentación en `docs/fase-1-bis/` y se actualiza el rector ODD | **OK** |

El repositorio conserva un staging previo (`A`) de archivos `.go`/`go.mod` **preexistente a esta orden**; este
cierre no lo altera.

---

## 1. Resultado del cierre

Las doce correcciones C-01…C-12 quedaron aplicadas sobre los documentos afectados, con estos efectos:

- **C-01**: la proyección `B ← (G, C)` es ahora una **función total** con precedencia explícita y tabla
  `G × C` sin huecos ni dobles valores; las combinaciones imposibles son error de integridad, no un valor por
  defecto.
- **C-02/C-03**: `run_id` (único, no determinista) se separa de `query_id`/`task_id` (deterministas);
  `query_id` se define sobre la **consulta efectiva** con serialización canónica versionada (`q1`).
- **C-04**: las identidades de URL/cuerpo y su correspondencia con `contract.Fingerprint`,
  `SourceID.Digest` y `Channel.Fingerprint()` quedan fijadas con preimagen explícita; la equivalencia
  universal falsa `SourceID.Digest == url_fingerprint` se reemplaza por un **join según `Kind`**.
- **C-05**: los estados de proveedor se separan en **tres ejes** (registro, operativo, capacidad) más una
  madurez documental; `candidate` deja de usarse como estado.
- **C-06**: una **sola política de reintentos** gobierna crawler y proveedores (transitorios, 429/cuotas,
  tope, capa única, idempotencia).
- **C-07**: se separan **cuatro medidas de bytes** (red, comprimido, descomprimido, memoria del parser) con
  límites independientes y pruebas de bomba.
- **C-08**: la recuperación de frontier queda explícita (último snapshot válido, replay por `seq`, JSONL
  truncado, compactación atómica, idempotencia).
- **C-09**: `G-2` (y `G-6`) siguen siendo **riesgos abiertos**; el contrato los rodea, no los resuelve.
- **C-10**: la matriz TDD cubre I-D1…I-D13, incluye trazabilidad ticket↔prueba y exige Nivel 3 en seguridad;
  nada se declara ejecutado.
- **C-11**: el inventario de tickets queda cerrado en **9** (`F2B-00`…`F2B-08`); no existen `F2B-09`/`F2B-10`.
- **C-12**: el pin-DNS tiene criterio verificable (IP validada == IP conectada, por salto, destino efectivo
  observado) en `03` y en ticket.

Ninguna corrección cambió el comportamiento declarado de la capa de validación existente, D5 ni el journal D6.

---

## 2. Precedencia y alcance normativo respetado

Se respetó el orden normativo (`SPEC.md` v2 > decisiones ratificadas > Fase 0 ampliada > Fase 1 v1 >
ADR > histórico). En particular:

- `SPEC.md` no se modificó (hash §0).
- D5 (default exporta solo `FUNCIONAL`; `--include-warnings`; `--strict`) no se reabre.
- El journal D6 no se modifica ni se le añaden campos.
- Los contratos congelados de Fase 1 v1 (`contract.State`, `SourceKind`, redacción) se respetan; la única
  ampliación autorizada (`SourceDiscovered`) sigue siendo una **propuesta** (ADR-007 pendiente).
- Se distinguen siempre **propuesta / aceptación técnica / ratificación del propietario**. Ninguna se
  convierte en otra por conveniencia.

---

## 3. C-01 — Tabla total `B ← (G, C)` (`01-dominio` §4.B)

`B` (`SourceProcessingState`) es una **proyección derivada** de `G` (`CrawlState`, persistido) y `C`
(`CatalogExtractionState`), más la marca de truncamiento. No se persiste.

- **Precedencia inequívoca** (primera regla que aplica gana): `skipped/budget_exhausted → policy_rejected`;
  `permanent_failure → por ErrorClass`; `done → por C terminal`; `extracting → extracting`; `fetched →
  fetched`; `leased/fetching → fetching`; `pending/retry_wait → pending`.
- **`G=done`**: `extracted→ready`, `empty→empty`, `unsupported_format→unsupported_format`,
  `parse_error→format_error`; con truncamiento, `extracted`/`empty` pasan a `truncated`.
- **`G=permanent_failure`**: se mapea por `ErrorClass` (10 clases producen B; `cancelled` es imposible).
- **Combinaciones imposibles**: toda extracción exige documento obtenido; `G=done` exige C terminal; etc.
  Producen **error de integridad**, nunca un valor por defecto.
- **Prueba `T-DOM-01`**: producto cartesiano `G × C` (10 × 6 = 60), cada celda con exactamente un B o un
  error; `projectB` pura e idempotente; búsqueda estática prohíbe persistir `SourceProcessingState`.

Estado: **corregido**.

---

## 4. C-02 / C-03 — Identidades de ejecución, consulta y tarea (`01` §4.0, `02` §1.1)

| Identidad | Determinista | Preimagen | Persistida |
|---|---|---|---|
| `run_id` | **No** | `crypto/rand` (128 bits, ULID-like) | Sí |
| `query_id` | **Sí** | consulta efectiva canónica (`q1`) | Sí |
| `task_id` | **Sí** | URL canónica + `depth` + `config_digest` | Sí |

- `run_id` es **único por ejecución**; dos runs con misma entrada y configuración **no** lo comparten. Su
  fallo de entropía se propaga como error explícito (nunca `math/rand` ni constante).
- `query_id = "q1:" + hex(sha256("q1\n" + canonical_json))`, con `text` incluido byte a byte y `params`
  efectivos; quedan fuera `deadline`, paginación, `run_id` y transporte. Cambiar la serialización exige `q2`.
- `task_id` **no** incluye `run_id`, para que replay e idempotencia sean testeables.
- `I-D10` reescrito: `query_id`/`task_id` deterministas; `run_id` único; prueba de ambos.

Estado: **corregido**.

---

## 5. C-04 — Identidades de URL/cuerpo y correspondencia con `contract` (`06` §7.1/§8, `07` §4.2)

Todas usan `sha256`, pero sobre **preimágenes distintas**:

| Identidad | Preimagen | Uso |
|---|---|---|
| `raw_fingerprint` | URL raw byte-exacta | Join con `SourceID.Digest` (URL) |
| `url_fingerprint` | URL canónica | Dedupe de **fuente** |
| `body_fingerprint` | cuerpo | Dedupe de **documento** |
| `SourceID.Digest` (URL/file/xtream) | `In.Ref` / `absPath` / `scheme://host` | Identidad del validador |
| `Channel.Fingerprint()` | **URL efectiva** (`c.URL`, no `RawURL`) | Identidad de canal |

**Corrección clave:** `SourceID.Digest == url_fingerprint` **no** es universal. El join correcto es por
`Kind`:

- `http`/`discovered`: `SourceID.Digest == raw_fingerprint` de la URL raw.
- `file`: `sha256(absPath)`.
- `xtream`: `sha256(scheme://host)`.

Además, `Channel.Fingerprint()` huella la URL **efectiva**, distinta de la raw cuando hay redirección. Se
actualizaron `I-D4`, `I-D13`, `06` §2/§7.1/§8, `07` §4.2 y `ADR-004`. `raw_fingerprint` es una huella
**derivada** (no un campo nuevo del esquema congelado).

Estado: **corregido**.

---

## 6. C-05 / C-06 — Estados de proveedor y política única de reintentos (`02` §2.1, §4.1)

**Estados de proveedor (C-05).** Tres ejes independientes:

| Eje | Enum | Responde |
|---|---|---|
| Registro | `registered` \| `absent` | ¿Está declarado/instanciado? |
| Operativo | `enabled` \| `disabled` \| `degraded` \| `unavailable` | ¿Puede consultar en este run? |
| Capacidad | `CapabilitySet` | ¿Qué interfaces implementa? |

`candidate` **no** es estado. La madurez documental es aparte: `specified` < `implemented` < `operational`
(esta última exige prueba real, Nivel 5). GitHub queda `specified`, no operativo.

**Reintentos (C-06).** Una sola política semántica para crawler y proveedores:

1. Una sola capa reintenta; el orquestador no duplica el reintento.
2. Transitorios: `dns`/`connect`/`tls`/`timeout`/`5xx`/corte de cuerpo.
3. `429` respeta `Retry-After`/reset; cuota `Exhausted` ⇒ **ninguna** consulta nueva en el run, proveedor
   `degraded`.
4. No reintentables: `auth`, `format`, `unsupported`, `limit` duro, `cancelled`, `400/404/410`.
5. Tope `MaxAttempts`, backoff con jitter (semilla en `run.json`), sin bucle.
6. Reintentar la misma `task_id`/`query_id` es idempotente.

Estado: **corregido**.

---

## 7. C-07 / C-12 — Límites de bytes y pin-DNS (`03` §4.2, §5)

**C-07 — cuatro medidas independientes:**

| Medida | Límite |
|---|---|
| Bytes de red (*wire*) | `discovery.max_wire_bytes` |
| Bytes comprimidos | `discovery.max_wire_bytes` |
| Bytes descomprimidos | `discovery.max_document_bytes` |
| Memoria del parser | `discovery.max_parser_nodes` |

Cada lectura descomprimida se acota por separado; no se confía en `Content-Length`/`Content-Encoding`; una
bomba de descompresión se corta y produce `size_exceeded` con truncamiento; el parser nunca recibe más que su
techo y tiene su propio contador de nodos. Pruebas `T-CRW-14/16`.

**C-12 — pin-DNS verificable:** la IP validada es **exactamente** la IP conectada (dial a IP fijada,
conservando `Host` para SNI/TLS); el pin es **por salto** (cada redirección y recurso secundario re-resuelve,
re-valida y fija); la prueba **observa el destino efectivo** (`RemoteAddr`/`DialContext` instrumentado), no
solo que el guard fue invocado. Pruebas `T-CRW-15/16`. No se modifica `transport`; si F2 bis necesita la
primitiva, será aditiva y con no-regresión de `app.Run`.

Estado: **corregido**.

---

## 8. C-08 — Recuperación de frontier (`05` §4/§5)

- **Último snapshot válido**: se valida por integridad; uno truncado/corrupto se descarta y se usa el
  anterior válido.
- **Replay por `seq`**: snapshot válido + eventos con `seq > snapshot.seq`, en orden estrictamente creciente;
  `seq` duplicado/salteado/fuera de orden = error de integridad.
- **JSONL truncado**: se descarta **solo** la última línea incompleta; una línea corrupta intermedia es
  corrupción, no se ignora.
- **`leased`/`fetching` sin cierre**: `lease_expired → pending`; no se inventa `fetched`; el temp se borra.
- **Compactación atómica**: `temp → fsync → rename`; el JSONL previo sigue siendo la verdad hasta el
  `rename`; un fallo no deja estado mezclado.
- **Idempotencia**: replay doble produce el mismo conjunto de tareas y los mismos `task_id`.
- Se conservan `0600`/`0700` y el formato JSONL (`05` §7). Pruebas `T-FRN-11/12/13`.

Estado: **corregido**.

---

## 9. C-09 / C-10 / C-11 — GGA, matriz TDD y tickets (`13`, `09`, `11`)

**C-09 — GGA honesto.** `G-2` (exit `3` puede contradecir el `rename` confirmado) y `G-6` (evidencia L3
contradictoria) siguen siendo **riesgos abiertos** del código de validación existente. El contrato de
descubrimiento los **rodea por diseño** (commit point `atomicfile.Publish`, no construye sobre `dispatch`),
pero **no los resuelve**. `G-1/G-3/G-4/G-5/G-7` son deuda existente no bloqueante. Cero bloqueantes para los
contratos.

**C-10 — matriz TDD.** `I-D1…I-D13` cubiertas; `I-D11` (presupuesto = fin de alcance) y `I-D12` (sin
secretos) incluidas; `I-D13` (identidades no equivalentes sin regla) añadida. Trazabilidad `Spec → pruebas` y
`ticket ↔ prueba` (`09` §4.1). Seguridad = **Nivel 3** mínimo (SSRF/pin-DNS, cabeceras, redacción, límites,
bombas). Ninguna prueba se declara ejecutada o superada.

**C-11 — tickets.** Inventario **cerrado en 9**: `F2B-00`…`F2B-08`. No existen `F2B-09`/`F2B-10`; cualquier
referencia a «once tickets» era un error de conteo. `11-tickets` es la única fuente; `09` §4.1 lo referencia.

Estado: **corregido**.

---

## 10. Integridad, estado de aprobación y próximo paso

- **Integridad**: ver §0 y §12. `SPEC.md`, `.go`, `go.mod`, `go.sum` intactos; sin dependencias; sin Git.
- **Estado de aprobación**: **APROBADO POR EL PROPIETARIO** el 2026-12-14 (orden maestra de ratificación ADR y
  ejecución de Fase 2 bis). Las decisiones de §13 quedaron ratizadas; las «aceptadas técnicamente» siguen su
  propio régimen.
- **Próximo paso**: implementar F2 bis por TDD desde `F2B-00`, ticket por ticket según `11-tickets`, sin tocar la
  capa de validación ni D5 salvo las ampliaciones explícitamente autorizadas.

---

## 11. Informe breve

**Resultado.** Contratos de descubrimiento coherentes y verificables; 14 documentos + este cierre; código de
producción intacto.

**Hallazgos corregidos.** C-01…C-12 según §3–§9; además, corrección de la enumeración de `ErrorClass` en
`T-DOM-01` (10 clases, no 8) y del join de `ADR-004`.

**Decisiones ratificadas el 2026-12-14.** ADR-001, ADR-003, ADR-007 y ADR-008 (§13). DEP-01/DEP-02 se tratan
durante la implementación cuando sean necesarias.

**Archivos modificados** (todos en `docs/fase-1-bis/` y el rector ODD):
`01-dominio.md`, `02-proveedores.md`, `03-crawler.md`, `05-frontier-persistencia.md`,
`06-procedencia-dedupe.md`, `07-integracion-validador.md`, `08-cli-config.md`, `09-matriz-tdd.md`,
`10-matrices.md`, `11-tickets.md`, `12-adr.md`, `13-gga.md`, `14-informe.md`, `README.md`,
`15-cierre-contractual.md` (nuevo), `odd/tasks/fase-1-bis-contratos-descubrimiento.md`.

**Integridad `SPEC.md`.** Hash conservado: `91ee8423ac095460def264674968afa73c1c5733db06e45642dca98fd24bc57b`.

**Código no modificado.** Ningún `.go`, `go.mod` ni `go.sum`; sin dependencias; sin operaciones Git.

**Recomendación.** Aprobar o rechazar las decisiones de §13 con evidencia, sin reabrir lo ya ratificado
(ADR-005) ni los contratos congelados de Fase 1 v1. No iniciar implementación hasta la aprobación.

---

## 12. Control de calidad

| Control | Verificación | Estado |
|---|---|---|
| Enlaces internos resolubles | referencias a `docs/fase-0-ampliada/*`, `docs/fase-1/*`, `internal/*` y entre docs de `fase-1-bis` | **OK** |
| Tipos/estados coincidentes | `CrawlState`, `CatalogExtractionState`, `SourceProcessingState`, `ProviderStatus`, `ExportState` alineados entre `01`, `02`, `05`, `10` | **OK** |
| Transiciones sin ambigüedad | G, C, D, F con origen→destino→condición; imposibles = error de integridad | **OK** |
| Tickets existentes | solo `F2B-00`…`F2B-08` (9); sin `F2B-09/10` | **OK** |
| `sha256(SPEC.md)` | §0 | **OK** |
| Sin cambios `.go`/`go.mod`/`go.sum` | §0 | **OK** |
| Sin operaciones Git | §0 | **OK** |

**Verificación de convergencia.** Se intentó delegar un verificador independiente en contexto fresco; el
runtime denegó el subagente (`Permission denied`). Por tanto esta comprobación es **inline** (autoauditoría +
`grep`/`test -e`), no una revisión por agente independiente. Se declara para no leerse como revisión externa.

---

## 13. Decisiones pendientes de aprobación del propietario

| Decisión | Estado al 2026-12-14 | Resolución |
|---|---|---|
| ADR-001 | **RATIFICADO** | JSONL append-only de frontier |
| ADR-003 | **RATIFICADO** | B derivado de G (con ADR-008) |
| ADR-007 | **RATIFICADO** | `SourceDiscovered="discovered"` |
| ADR-008 | **RATIFICADO** | Seis máquinas de dominio + una operativa |
| DEP-01 / DEP-02 | Aceptado técnicamente | `golang.org/x/net` y `golang.org/x/text` se tratan durante la implementación cuando sean necesarios |

**ADR-005** ya estaba ratificado (S20); no se reabre. ADR-002, ADR-004, ADR-006, ADR-009 y ADR-010 quedan
**aceptadas técnicamente**; ADR-002 se resuelve como DEP-01/DEP-02 durante F2 bis si la implementación lo
exige. ADR-004 se corrigió en su redacción de join, no en su decisión de fondo.

**Autoridad y fecha de ratificación.** Propietario del proyecto, 2026-12-14, «Orden maestra — ratificación ADR
y ejecución de Fase 2 bis». Trazabilidad: `12-adr.md` §Registro de ratificación y sesión ODD del 2026-12-14.
