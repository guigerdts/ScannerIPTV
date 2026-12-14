# 01 — Modelo de dominio del descubrimiento

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.**

Este documento no describe código existente. Define el dominio que Fase 2 bis deberá implementar y
que las pruebas de Fase 2 bis deberán poder escribir antes que el código.

## 1. Método

Orden de trabajo, derivado de §5 de la orden: **comportamiento esperado → ejemplos de entrada/salida →
invariantes → pruebas contractuales → interfaces**. Ninguna interfaz de este documento puede justificarse
solo por comodidad de implementación: cada tipo existe porque una prueba de §09 lo necesita.

Regla de lectura: los nombres de Fase 0 ampliada (`09-modelo-datos-estados-dedupe.md:8`) son **propuestas**.
Aquí se aceptan, se renombran o se reclasifican con justificación explícita.

## 2. Clasificación de los nombres propuestos

| Nombre propuesto | Clase | Identidad | Persistencia | Veredicto |
|---|---|---|---|---|
| `DiscoveryRun` | **Agregado (raíz)** | `run_id` (ULID-like, único por ejecución; §4.0) | Sí, `run.json` propio del descubrimiento | Aceptado |
| `DiscoveryProvider` | **Entidad de configuración** | `provider_id` estable declarado | Sí, configuración, no estado | Aceptado |
| `DiscoveryQuery` | **Entidad** | `query_id` = hash canónico de la consulta efectiva (§4.0) | Sí, dentro del run | Aceptado |
| `DiscoveryResult` | **DTO de salida** | sin identidad propia | No | Aceptado como DTO |
| `DiscoveredDocument` | **Entidad inmutable** | `document_id` = SHA-256 del cuerpo | Sí, content-addressed | Aceptado |
| `DiscoveredSource` | **Entidad** | `source_id` = huella de la URL canónica (`url_fingerprint`, §4.0 y `06`) | Sí | Aceptado |
| `SourceReference` | **Objeto de valor** | sin identidad; igualdad por (`canonical_fingerprint`, `raw_fingerprint`) | Dentro de `ReferenceEdge` | Reclasificado |
| `CrawlTask` | **Entidad operativa** | `task_id` (§4.G) | Sí, frontier | Aceptado |
| `CrawlResult` | **DTO** | sin identidad | En el evento, no entidad | Aceptado como DTO |
| `FrontierEvent` | **Evento** | `seq` monotónico por run | Sí, JSONL append-only | Aceptado |
| `ProvenanceRecord` | **Registro append-only** | `id` propio | Sí, nunca se reescribe | Aceptado |
| `ReferenceEdge` | **Registro append-only** | (`parent_id`,`child_fingerprint`) | Sí | Aceptado |
| `IPTVChannel` | **Entidad existente** | clave de dedupe congelada (`09:138`) | Sí, `internal/m3u` | **No cambia** |
| `MediaEndpoint` | **Objeto de valor existente (parcial)** | URL byte a byte | Sí, dentro del canal | **No cambia** |
| `ValidationResult` | **DTO existente** | sin identidad | Sí, veredicto | **No cambia** |
| `ExportResult` | **DTO existente** | sin identidad | `summary.json` | **No cambia** |

`SourceReference` deja de ser entidad: no tiene ciclo de vida propio ni identidad estable; solo aparece
como arista. Convertirlo en entidad obligaría a persistir una tabla de referencias sueltas sin consulta
que la justifique.

## 3. Ejes de estado: siete, nunca fusionados

Cada eje tiene **un solo enum** y **un solo dueño**. Reutilizar un enum en dos ejes es un defecto de
contrato, no un atajo.

| Eje | Enum canónico | Valores | Dueño |
|---|---|---|---|
| Admisión de candidato | `DiscoveryState` | `candidate`, `discovered`, `rejected`, `accepted_for_processing` | Discovery |
| Procesamiento de fuente | `SourceProcessingState` | **derivado** (§4.B) | Discovery (vista) |
| Extracción de catálogo | `CatalogExtractionState` | `not_attempted`, `extracting`, `extracted`, `empty`, `unsupported_format`, `parse_error` | Discovery |
| Identificación de canal | `ChannelIdentificationState` | `identified`, `normalized`, `duplicate`, `ready_for_validation` | Discovery |
| Validación de canal | `contract.State` (**congelado**) | los nueve de Fase 1 v1 | Validación |
| Exportación | `ExportState` | `eligible`, `excluded_policy_d5`, `excluded_no_evidence`, `excluded_duplicate_resolved`, `exported` | Consolidación |
| Tarea de crawl | `CrawlState` | `pending`, `leased`, `fetching`, `fetched`, `extracting`, `retry_wait`, `done`, `skipped`, `permanent_failure`, `budget_exhausted` | Frontier |

**Resolución de la contradicción «seis máquinas» vs. siete.** Fase 0 ampliada enumera seis máquinas de
dominio (`09:76-115`) y, por separado, la de tarea de crawl (`04:11-27`), que también es una máquina.
La resolución contractual es: **seis máquinas de dominio (A–F) y una máquina operativa (G)**, donde **B es
una proyección de G** y no se persiste de forma independiente. Así «seis» sigue siendo cierto para el
dominio y G deja de ser una máquina huérfana sin enum.

**Resolución de los tres vocabularios de fetch.** `09:86-87` (B), `04:13-24` (G) y `07:32-44` (eventos)
describían el mismo ciclo con tres juegos de tokens. Regla única: **G es el único estado persistido**;
B se calcula; los nombres de evento de `07` son los eventos que mueven G, no un cuarto vocabulario.

## 4. Identidades y máquinas de estado

Convención: `→` transición permitida. Toda transición exige un evento con causa registrada. No existen
transiciones implícitas por tiempo salvo el vencimiento de lease, que es un evento propio.

### 4.0 — Identidades: ejecución, consulta y tarea

Son tres identidades de dominios distintos. **No se comparan entre sí** y ninguna sustituye a otra.

| Identidad | ¿Determinista? | Preimagen | Se persiste |
|---|---|---|---|
| `run_id` | **No** | `crypto/rand` (128 bits, ULID-like) | Sí (`run.json`, frontier) |
| `query_id` | **Sí** | consulta efectiva serializada de forma canónica | Sí (procedencia, run) |
| `task_id` | **Sí** | URL canónica, `depth`, `config_digest` (§4.G) | Sí (frontier) |

**`run_id` — identidad de ejecución (única, no determinista).** Se genera una vez por ejecución con
`crypto/rand`. Dos ejecuciones independientes **nunca** comparten `run_id`, aunque tengan la misma entrada y
la misma configuración. Su fallo de entropía se propaga como error explícito: nunca se cae a `math/rand`, a
una constante ni a un valor derivado de la entrada. `run_id` **no** es clave de reproducibilidad; la
reproducibilidad se ancla en `query_id`, `task_id` y `config_digest`.

**`query_id` — identidad de consulta (determinista).** Se calcula sobre la **consulta efectiva**, después de
resolver defaults del proveedor y antes de paginar:

```
query_id = "q1:" + hex(sha256("q1\n" + canonical_json))
```

```
canonical_json = {
  "provider_id": <string>,
  "text":        <string, UTF-8 byte a byte>,
  "params":      {<clave>: <valor efectivo>}   // claves ordenadas byte a byte
  "max_results": <int efectivo>,
  "max_pages":   <int efectivo>,
  "max_bytes":   <int efectivo>
}
```

Reglas de serialización:

1. `text` se incluye **siempre**, byte a byte. No se recorta, no se cambia mayúsculas ni se aplica
   normalización Unicode: dos textos que difieren en un espacio son consultas distintas (conservador, evita
   colisiones semánticas).
2. `params` incluye **todas** las claves declaradas por el `query_params` del proveedor con su valor
   efectivo (default aplicado si falta). No se omite una clave opcional: ausencia y cadena vacía solo
   colisionan si producen el mismo valor efectivo, que es precisamente la misma consulta.
3. `max_results`, `max_pages` y `max_bytes` son valores efectivos tras defaults. Forman parte de la
   identidad porque cambian el conjunto de resultados.
4. Quedan **fuera**: `deadline` (tiempo, no semántica), `page`/`cursor` (paginación de la misma consulta),
   `run_id` (no debe afectar la reproducibilidad) y cualquier dato de transporte (cabeceras, credenciales).
5. El prefijo `q1` versiona el esquema. Cambiar la serialización exige `q2`; nunca se reutiliza `q1` con otra
   forma.
6. La serialización es inyectiva respecto de los campos efectivos: si dos consultas difieren en algún campo,
   su JSON canónico difiere. La única colisión posible es la de SHA-256.

**`task_id` — identidad de tarea (determinista).** Se define en §4.G y **no** incluye `run_id`: la misma
tarea en dos runs conserva su identidad para que el replay y la idempotencia sean testeables.

**Huellas de URL y cuerpo (dominio distinto de los IDs anteriores).** Las huellas no identifican una
ejecución, consulta ni tarea: identifican **contenido**. Se definen una sola vez en `06-procedencia-dedupe`
§7.1 y son: `raw_fingerprint` = `sha256(bytes exactos de la URL raw)`, `canonical_fingerprint` =
`sha256(URL canónica)` y `body_fingerprint` = `sha256(cuerpo)`. Ninguna se compara con `run_id`/`query_id`/
`task_id`. Su correspondencia exacta con `contract.Fingerprint`, `contract.SourceID.Digest` y
`Channel.Fingerprint()` se fija en `06` §7.1 y `07` §4.2 (`I-D13`).

### A — Admisión de candidato (`DiscoveryState`)

| Desde | Hacia | Condición |
|---|---|---|
| `candidate` | `discovered` | El proveedor devolvió una referencia con URL canónica calculable |
| `candidate` | `rejected` | URL inválida, esquema no permitido, o duplicado exacto ya conocido |
| `discovered` | `accepted_for_processing` | Pasa política de acceso y presupuesto de admisión |
| `discovered` | `rejected` | `robots_disallowed`, `tos_disallowed`, `depth_exceeded`, `budget_exhausted`, `scheme_not_allowed` |

Terminales: `rejected`, `accepted_for_processing`. Reintentos: ninguno en A; un candidato rechazado no
se reabre en el mismo run. Recuperación: A es determinista respecto de la entrada; al reanudar se
recalcula desde el registro de procedencia, nunca se adivina.

### B — Procesamiento de fuente (`SourceProcessingState`, **derivado**)

B no se persiste y **nunca** se asigna a mano. Es una **función total** `projectB(G, C, truncated)` sobre las
combinaciones válidas del contrato: toda combinación válida produce exactamente un valor de B; toda
combinación imposible produce un error de integridad, nunca un valor por defecto.

Valores de B (enum propio de este eje): `pending`, `fetching`, `fetched`, `extracting`, `ready`, `empty`,
`unsupported_format`, `format_error`, `network_error`, `auth_error`, `internal_error`, `truncated`,
`policy_rejected`.

**Precedencia inequívoca** (se evalúa en este orden; la primera regla que aplica gana):

1. `G ∈ {skipped, budget_exhausted}` ⇒ `policy_rejected`.
2. `G = permanent_failure` ⇒ por `ErrorClass` (§4.B.2).
3. `G = done` ⇒ por `C` terminal (§4.B.1).
4. `G = extracting` ⇒ `extracting`.
5. `G = fetched` ⇒ `fetched`.
6. `G ∈ {leased, fetching}` ⇒ `fetching`.
7. `G ∈ {pending, retry_wait}` ⇒ `pending`.

#### 4.B.1 — `G = done`: depende de C y de la marca de truncamiento

| C | Truncamiento | B |
|---|---|---|
| `extracted` | no | `ready` |
| `extracted` | sí | `truncated` |
| `empty` | no | `empty` |
| `empty` | sí | `truncated` |
| `unsupported_format` | cualquiera | `unsupported_format` |
| `parse_error` | cualquiera | `format_error` |
| `not_attempted` | cualquiera | **imposible por contrato** |
| `extracting` | cualquiera | **imposible por contrato** |

Regla: `unsupported_format` y `parse_error` describen el documento y ganan sobre la marca de truncamiento;
`extracted`/`empty` con la marca de truncamiento se presentan como `truncated` porque el documento no se leyó
completo.

#### 4.B.2 — `G = permanent_failure`: depende de `ErrorClass`

| ErrorClass | B | Nota |
|---|---|---|
| `dns`, `connect`, `tls`, `timeout` | `network_error` | `ErrorClass`/`Code` conservan el detalle |
| `http_status` | `network_error` | 4xx/5xx se distinguen en `ErrorClass`/`Code`, no en B |
| `auth` | `auth_error` | |
| `format` | `format_error` | respuesta de fetch no interpretable |
| `unsupported` | `policy_rejected` | esquema/content-type no permitido es política, no formato |
| `limit` | `policy_rejected` | tope duro de tamaño/presupuesto |
| `internal` | `internal_error` | inesperado |
| `cancelled` | **imposible por contrato** | la cancelación no produce `permanent_failure`; la tarea queda `leased`/`fetching` y la recuperación la reencola |

#### 4.B.3 — Tabla total (G × C)

`—` = combinación imposible por contrato (error de integridad). Cualquier otra celda tiene exactamente un B.

| G \ C | `not_attempted` | `extracting` | `extracted` | `empty` | `unsupported_format` | `parse_error` |
|---|---|---|---|---|---|---|
| `pending` | `pending` | — | — | — | — | — |
| `retry_wait` | `pending` | — | — | — | — | — |
| `leased` | `fetching` | — | — | — | — | — |
| `fetching` | `fetching` | — | — | — | — | — |
| `fetched` | `fetched` | — | — | — | — | — |
| `extracting` | `extracting` | `extracting` | — | — | — | — |
| `done` | — | — | `ready`¹ | `empty`¹ | `unsupported_format` | `format_error` |
| `skipped` | `policy_rejected` | — | — | — | — | — |
| `budget_exhausted` | `policy_rejected` | — | — | — | — | — |
| `permanent_failure` | por §4.B.2 | — | — | — | — | — |

¹ Con marca de truncamiento ⇒ `truncated` (§4.B.1).

**Combinaciones imposibles, por contrato:**

- Toda extracción (`C ≠ not_attempted`) exige que el documento se haya obtenido: imposible con
  `pending`/`retry_wait`/`leased`/`fetching`/`fetched`/`skipped`/`budget_exhausted`.
- `G = done` exige C terminal (`extracted`/`empty`/`unsupported_format`/`parse_error`); nunca
  `not_attempted` ni `extracting`.
- `G = permanent_failure` es un fallo de **fetch**; C sigue en `not_attempted`. Un fallo permanente del
  extractor no existe en esta máquina: el extractor transita `extracting → retry_wait → pending` o deja C
  en `parse_error` con `G = done`.
- `G = skipped`/`budget_exhausted` ocurren antes del fetch; C = `not_attempted`.
- `G = extracting` con C = `extracted`/`empty`/`unsupported_format`/`parse_error` es imposible: C terminal
  exige `G = done`.

**Criterios de prueba exhaustivos (T-DOM-01):**

1. Producto cartesiano completo `G × C` (10 × 6 = 60): cada celda produce exactamente un B o un error de
   integridad. Ninguna celda queda sin resultado ni produce dos.
2. Los cuatro casos de `G = done` (`extracted`, `empty`, `unsupported_format`, `parse_error`) y sus dos
   variantes de truncamiento.
3. Las **diez** clases de `permanent_failure` que producen B (`dns`,`connect`,`tls`,`timeout`,`http_status`,
   `auth`,`format`,`unsupported`,`limit`,`internal`), la imposible (`cancelled`, porque la cancelación no
   produce `permanent_failure`) y cualquier `ErrorClass` fuera del enum (error de tipo, no de dominio).
4. `projectB` es pura e idempotente: misma entrada ⇒ mismo B, sin reloj, sin red, sin estado global.
5. B no se persiste: el JSONL de frontier solo contiene G; una búsqueda estática prohíbe
   `SourceProcessingState` en estructuras persistidas.

### C — Extracción de catálogo (`CatalogExtractionState`)

| Desde | Hacia | Condición |
|---|---|---|
| `not_attempted` | `extracting` | Empieza el parseo del documento |
| `extracting` | `extracted` | ≥1 canal válido |
| `extracting` | `empty` | Documento válido sin canales |
| `extracting` | `unsupported_format` | Formato reconocido sin parser (§04, W3U) |
| `extracting` | `parse_error` | Documento no interpretable |

Terminales: los cuatro. `extracted` lleva el conteo `n` como dato, no como estado distinto.

**Resolución de `unsupported_format`.** Fase 0 lo ubicaba a veces en la fuente (`03:131`, `10:103`) y a
veces en la extracción (`09:95`). Es un estado **de C**, no de A ni de E. Una referencia W3U queda:
`DiscoveryState=discovered` → `accepted_for_processing` → `CatalogExtractionState=unsupported_format`.
Nunca se convierte en `incompatible` (eso es un veredicto de canal, eje E) ni en «canal no soportado».

### D — Identificación de canal (`ChannelIdentificationState`)

| Desde | Hacia | Condición |
|---|---|---|
| `identified` | `normalized` | URL y directivas normalizadas sin perder bytes funcionales |
| `normalized` | `duplicate` | Clave de dedupe ya vista en el run |
| `normalized` | `ready_for_validation` | Clave nueva |

Terminales: `duplicate`, `ready_for_validation`. Clave congelada: `URL\0headers\0tvg-id` (`09:138`).

### E — Validación de canal (`contract.State`, **congelado, no se toca**)

Los nueve valores y su precedencia pertenecen a Fase 1 v1 (`fase-1/01:262-274`, `fase-1/02:102-112`).
El descubrimiento **lee** el resultado; no lo asigna, no lo reinterpreta y no lo adelanta. En particular,
`contract.SourceKind` y los nueve estados no se duplican en enums nuevos.

### F — Exportación (`ExportState`)

| Desde | Hacia | Condición |
|---|---|---|
| `eligible` | `excluded_policy_d5` | La política D5 no exporta su estado |
| `eligible` | `excluded_no_evidence` | Falta la evidencia que su estado exige |
| `eligible` | `excluded_duplicate_resolved` | Otra entrada ganó la consolidación |
| `eligible` | `exported` | El `rename` atómico se completó y se confirmó |

Terminales: todos menos `eligible`.

**Resolución de la máquina F sin estado final de publicación.** `09:107-109` no tenía estado de éxito,
pero `ProvenanceRecord.verdict` sí incluía `exported` (`08:46`). Se agrega `exported` con una condición
precisa: **solo después** del éxito del `os.Rename` de `atomicfile.Publish`. Es el único punto del sistema
donde «exportado» es verdad, y coincide con el commit point ya implementado.

### G — Tarea de crawl (`CrawlState`, **persistida**)

| Desde | Hacia | Condición |
|---|---|---|
| `pending` | `leased` | Un worker toma la tarea con TTL |
| `pending` | `skipped` | Política de acceso lo impide |
| `pending` | `budget_exhausted` | Sin presupuesto de documentos/hosts |
| `leased` | `fetching` | Empieza la solicitud |
| `leased` | `pending` | Lease vence antes de empezar |
| `fetching` | `fetched` | Documento obtenido y acotado |
| `fetching` | `retry_wait` | Error transitorio con intentos disponibles |
| `fetching` | `permanent_failure` | Error no reintentable o intentos agotados |
| `fetched` | `extracting` | Se entrega al extractor |
| `extracting` | `done` | Extracción terminada (con o sin canales) |
| `extracting` | `retry_wait` | Error transitorio del extractor |
| `retry_wait` | `pending` | Backoff cumplido |

Terminales: `done`, `skipped`, `permanent_failure`, `budget_exhausted`.

`task_id` (resuelve la ambigüedad de `07:50`, «configuración relevante»): `sha256(canonical_url || 0x00 ||
depth || 0x00 || config_digest)`, donde `config_digest` es el SHA-256 del JSON canónico del subconjunto
explícito `{max_depth, max_documents, max_documents_per_domain, allowed_schemes, allowed_content_types}`.
Cambiar cualquier otro valor de configuración **no** cambia el `task_id`; cambiar uno de esos cinco sí.

## 5. Fuente, documento, canal y recurso

- **Documento**: bytes obtenidos, identificados por contenido. Un documento puede servir a varias fuentes.
- **Fuente**: interpretación de un documento (lista, catálogo, manifiesto, endpoint). Una fuente puede
  contener canales y referencias a otras fuentes.
- **Canal**: unidad extraída. Puede aparecer en varias fuentes; la consolidación no borra ninguna.
- **Recurso multimedia**: URL de reproducción y sus recursos. Pertenece al canal, no a la fuente.

`SourceProcessingState` describe el **documento/fuente**. `contract.State` describe el **canal**.
No existe ninguna función que copie el primero al segundo.

## 6. Invariantes

| ID | Invariante | Prueba exigida |
|---|---|---|
| I-D1 | El estado de una fuente nunca asigna el estado de sus canales | Fuente `empty` con canales `functional` preexistentes |
| I-D2 | Todo canal tiene ≥1 camino de procedencia hasta el documento que lo originó | Canal sin arista ⇒ rechazo de ingesta |
| I-D3 | La consolidación agrega aristas y nunca descarta procedencia | Dos fuentes, mismo canal, dos caminos conservados |
| I-D4 | Claves de dedupe: canal `URL\0headers\0tvg-id`; fuente `canonical_fingerprint = sha256(canonical)`; documento `sha256(body)` | Colisión/duplicado por eje |
| I-D5 | Todo cambio de estado tiene un evento previo con causa | State sin evento ⇒ error de integridad |
| I-D6 | Un enum pertenece a un eje y no se reutiliza en otro | Búsqueda estática de tokens cruzados |
| I-D7 | `unsupported_format` es terminal de C y nunca se traduce a estado de canal | W3U: C=`unsupported_format`, canal inexistente |
| I-D8 | `functional` exige L5; el descubrimiento no crea evidencia L5 | Canal descubierto sin L5 ⇒ `indeterminate` |
| I-D9 | Encontrar no es validar: ningún hallazgo produce `LevelAdvance` | Evidencia de canal descubierto no incluye `advance.ok` |
| I-D10 | `query_id` y `task_id` son deterministas para la misma entrada y configuración efectiva; `run_id` es **único por ejecución** y no determinista | Misma entrada: mismos `query_id`/`task_id`, distinto `run_id`; fallo de `crypto/rand` ⇒ error explícito, nunca ID constante ni `math/rand` |
| I-D11 | Agotar presupuesto es terminal del alcance, no un error del run | Run con `budget_exhausted` termina con código de éxito parcial |
| I-D12 | Ningún secreto entra en journal, procedencia, frontier ni informes | Barrido de userinfo/query/headers en artefactos |
| I-D13 | Toda identidad declara su dominio y su preimagen; identidades de dominios distintos no son equivalentes sin regla explícita | Matriz de identidades (`01` §4.0, `06` §7.1) y pruebas de correspondencia y no colisión |

## 7. Errores de dominio

El dominio **no** inventa una taxonomía paralela a `contract.ErrorClass`
(`dns, connect, tls, timeout, http_status, auth, format, unsupported, limit, cancelled, internal`,
`fase-1/01:405-417`). Regla:

- Un fallo de operación se representa con `*contract.Error` y una clase existente.
- Un **motivo de descarte** se representa con un código cerrado de procedencia (`08:62-65`), que **no es**
  un error y no se propaga como tal.
- La conversión de motivo a clase de error ocurre en un único punto y solo cuando el motivo además
  impidió una operación (tabla en `10-matrices.md` §1).

Motivos cerrados (17 + `other`): `depth_exceeded`, `budget_exhausted`, `cycle_url`, `cycle_content`,
`scheme_not_allowed`, `content_type_not_allowed`, `size_exceeded`, `access_forbidden`,
`robots_disallowed`, `tos_disallowed`, `auth_required`, `not_a_list`, `parse_error`, `duplicate`,
`unreachable`, `invalid_media`, `policy_d5_excluded`, `other`.

## 8. H1–H9: definición única

Los nueve hitos están definidos **solo** en `SPEC.md:85-93` (H1 fuente descubierta, H2 documento
accesible, H3 lista parseable, H4 canal extraído, H5 endpoint accesible L0/L1, H6 manifiesto válido L2,
H7 recursos disponibles L3, H8 media decodificable L4, H9 avance comprobado L5) y `SPEC.md:95` fija que
«HTTP 200 no prueba H3–H9».

Decisión de nomenclatura: **ningún documento de Fase 1 bis reutiliza la letra H para otra cosa**. Los
informes de auditoría que usan H1–H6 con semántica distinta quedan como históricos; el contrato cita
`SPEC.md` y nada más.

## 9. Pendiente de ratificación del propietario

1. Agregar `exported` a `ExportState` (aditivo, no contradice Fase 0; habilita A-D6).
2. Declarar B derivado de G (elimina triple vocabulario; no cambia comportamiento observable).
3. Aceptar `helper` de proyección (G,C)→B como función pura obligatoria y probada.
