# 06 — Procedencia y deduplicación

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** No existe almacén de procedencia ni dedupe. La
identidad de fuente existente (`contract.SourceID`) sí existe y se reutiliza sin cambios.

## 1. Principio

La procedencia es la respuesta auditable a «¿de dónde salió este canal?». Es **append-only**: un registro
nunca se reescribe; una nueva observación es un registro nuevo o una actualización de
`last_seen_at`/`verdict`. Nunca se descarta linaje para ahorrar espacio (I-D3).

## 2. `ProvenanceRecord`

Campos congelados (`F0A/08:31-48`):

| Campo | Tipo | Nota |
|---|---|---|
| `id` | string | identidad propia del registro |
| `subject_kind` | enum (§3) | qué describe el registro |
| `subject_id` | string | id del sujeto según su eje |
| `provider_id` | string | proveedor que lo originó (puede ser vacío si no aplica) |
| `query_id` | string | consulta que lo originó (puede ser vacío) |
| `parent_id` | string \| null | arista previa; `null` en una raíz |
| `depth` | int | profundidad de crawl |
| `url_raw` | string | **forma redactada** al persistir (§5) |
| `url_canonical` | string | clave canónica (`03-crawler` §2) |
| `url_fingerprint` | string | `sha256(url_canonical)`; clave de dedupe de **fuente** (F0A congelado) |
| `discovered_at` | timestamp | primera observación |
| `last_seen_at` | timestamp | última observación |
| `run_id` | string | run que lo observó |
| `verdict` | enum (§3) | veredicto de procedencia |
| `reason` | código (§4) | motivo, si aplica |
| `evidence` | objeto | datos acotados de apoyo |

Resolución de la tensión `url_raw` vs. redacción D6: el campo `url_raw` **existe**, pero al persistir en
artefactos de run guarda la **forma redactada**; el valor byte-exacto solo vive en memoria durante el
procesamiento y en la exportación M3U (que sí lo necesita). El dedupe de fuente usa `url_fingerprint`
(`sha256` de la URL canónica); el join con el validador, cuando necesita la referencia **original exacta**,
usa `raw_fingerprint` (`sha256` de la URL raw, §7.1). Así se cumple D6 («nunca persistir URLs completas en
historial») sin perder capacidad de correlación.

`raw_fingerprint` **no** es un campo del esquema congelado: es una huella derivada (§7.1) que se calcula en
memoria y, si se necesita índice, se persiste como columna de apoyo. No sustituye a `url_fingerprint`.

## 3. Enumeraciones

**`subject_kind`** (`F0A/08:34`): `candidate`, `source`, `channel`, `document`.

**`verdict`** (`F0A/08:46`): `followed`, `kept`, `discarded`, `rejected`, `exported`.

| Verdict | Significado | Eje donde nace |
|---|---|---|
| `followed` | La referencia se siguió (se encoló para fetch) | A/G |
| `kept` | El sujeto se conservó (canal listo, fuente aceptada) | A/C/D |
| `discarded` | Se descartó por política o presupuesto | A/F |
| `rejected` | Se rechazó por invalidez | A |
| `exported` | Salió en el M3U publicado | F |

`exported` solo se emite **después** del `rename` atómico exitoso (`01-dominio` §4.F). Es el único punto
donde «exportado» es verdad.

## 4. Motivos

Motivos cerrados (17 + `other`, `F0A/08:62-65`): `depth_exceeded`, `budget_exhausted`, `cycle_url`,
`cycle_content`, `scheme_not_allowed`, `content_type_not_allowed`, `size_exceeded`, `access_forbidden`,
`robots_disallowed`, `tos_disallowed`, `auth_required`, `not_a_list`, `parse_error`, `duplicate`,
`unreachable`, `invalid_media`, `policy_d5_excluded`, `other`.

Regla de no-colisión (`01-dominio` §7): un motivo **no** es un `ErrorClass`. `auth_required` (motivo) ≠
`auth` (clase) ≠ `auth_error` (estado de canal). La conversión motivo → clase ocurre en un único punto y
solo cuando el motivo además impidió una operación (tabla en `10-matrices` §1).

## 5. Redacción al persistir

Toda `url_raw` persistida aplica la regla D6 (`F1/03:269-279`):

- userinfo → `***`
- todos los segmentos de ruta salvo el último → `***`
- todos los valores de query → `***`
- fragmento → `***`
- el último segmento se conserva solo si coincide con `^[A-Za-z0-9._-]{1,64}$` y no contiene una corrida
  hex/base64url ≥16.

El output M3U final **sí** conserva URLs completas para el reproductor: la redacción aplica a procedencia,
frontier, journal y run history, no al artefacto de reproducción.

## 6. `ReferenceEdge`

Campos (`F0A/08:52-58`): `parent_id`, `child_url` (redactada al persistir), `child_fingerprint`,
`extraction_rule`, `created_at`.

Una arista por cada referencia extraída y **seguida**. `extraction_rule` documenta cómo se obtuvo (p. ej.
`html.a.href`, `text.absolute`, `m3u.entry`). `child_fingerprint = sha256(child_url byte-exacta)`.

## 7. Claves de dedupe por eje

| Eje | Clave | Fuente |
|---|---|---|
| Documento | `body_fingerprint` = `sha256(body)` | `F0A/04:92` |
| Fuente | `url_fingerprint` = `sha256(url_canonical)` | `F0A/04:93` |
| Canal | `URL\0headers\0tvg-id` (bytes exactos) | `F0A/09:138`, `F1/02:164` |

Regla: cada eje deduplica con **su** clave; nunca se usa la clave de un eje para otro (I-D4). El canal
descubierto dedupe antes de validar (máquina D); el documento dedupe por contenido al descargar; la fuente
por URL canónica antes del fetch.

### 7.1 Matriz de identidades y huellas (C-04)

Todas usan la misma primitiva `sha256`, pero sobre **preimágenes distintas**; por eso no son intercambiables.

| Identidad | Preimagen | Función real | Eje / uso |
|---|---|---|---|
| `raw_fingerprint` | URL **raw** byte-exacta (query/fragmento/userinfo incluidos) | `contract.Fingerprint(raw)` (`contract.go:573`) | Join con `SourceID.Digest` (URL) |
| `url_fingerprint` | URL **canónica** | `sha256(canonical)` | Dedupe de **fuente** |
| `body_fingerprint` | cuerpo exacto | `sha256(body)` | Dedupe de **documento** |
| `SourceID.Digest` (URL) | `In.Ref` = referencia original | `contract.Fingerprint(In.Ref)` (`source.go:294-303`) | Identidad del validador |
| `SourceID.Digest` (file) | ruta absoluta | `sha256(absPath)` (`source.go:294-303`) | Identidad del validador |
| `SourceID.Digest` (xtream) | `scheme://host` | `sha256(scheme://host)` (`source.go:231-235`) | Identidad del validador |
| `Channel.Fingerprint()` | **URL efectiva** (`c.URL`, no `RawURL`) | `contract.Fingerprint(c.URL)` (`contract.go:175-176`) | Identidad de canal en el validador |

Consecuencias obligatorias:

1. `raw_fingerprint == SourceID.Digest` **solo** cuando la entrada es `SourceKind=http`/`discovered` y
   `In.Ref` es la URL raw. Para `file` y `xtream` **no** hay igualdad: el digest huella otra preimagen.
2. `Channel.Fingerprint()` **no** es `raw_fingerprint` cuando `RawURL ≠ URL` (redirección): el validador
   huella la URL efectiva. El join por canal debe usar el fingerprint del canal, no el de la fuente.
3. `url_fingerprint` (canónica) y `raw_fingerprint` difieren siempre que la canonicalización cambie algo
   (mayúsculas de host, IDN, puerto default, fragmento). Nunca se comparan entre sí.

## 8. Join con `contract.SourceID` (sin cambiar `contract`)

`SourceID{Kind, Label, Digest}` (`internal/contract/contract.go:87-91`), donde `Digest =
sha256(referencia original)` (`F1/01:66-80`). La regla de join **depende del `Kind`** y se fija aquí para no
fingir una equivalencia universal:

| `SourceKind` | `SourceID.Digest` | Clave de join en procedencia |
|---|---|---|
| `http` / `discovered` | `sha256(In.Ref)` = `raw_fingerprint` de la URL raw | `raw_fingerprint` |
| `file` | `sha256(absPath)` | `sha256(absPath)` (no es huella de URL) |
| `xtream` | `sha256(scheme://host)` | `sha256(scheme://host)` |

No se añade `Provider`, `Query` ni `Document` a `SourceID` (`07-integracion` §4.2). Para una fuente URL, el
descubrimiento reconstruye la cadena desde `SourceID.Digest = raw_fingerprint` consultando procedencia. Para
`file`/`xtream` la fuente no proviene del descubrimiento: su clave es la de su propia preimagen y **no** se
intenta unir con huellas de URL. La procedencia per-canal vive en el almacén; el canal conserva su
`Channel.Source` único sin ampliarlo.

## 9. Reconstrucción de linaje

- Todo canal tiene ≥1 camino hasta el documento que lo originó (I-D2). Un canal sin arista es rechazo de
  ingesta, no un registro huérfano permitido.
- La consolidación **agrega** aristas; nunca borra procedencia existente (I-D3).
- Un mismo canal presente en N fuentes produce N caminos conservados y **una** exportación.

## 10. Pruebas contractuales (Niveles 1–2)

| ID | Caso | Esperado |
|---|---|---|
| T-PRV-PROV-01 | Canal sin arista | Rechazo de ingesta (I-D2) |
| T-PRV-PROV-02 | Mismo canal en dos fuentes | Dos caminos, una exportación (I-D3) |
| T-PRV-PROV-03 | Persistencia de `url_raw` | Redactada; `url_fingerprint` permite join |
| T-PRV-PROV-04 | Verdict antes de `rename` | Nunca `exported` |
| T-PRV-PROV-05 | Verdict tras `rename` | `exported` presente |
| T-PRV-PROV-06 | Mismo body, dos URLs | Documento dedup por `sha256(body)` |
| T-PRV-PROV-07 | Motivo `auth_required` no es `ErrorClass` | Clasificación distinta, sin colisión |
| T-PRV-PROV-08 | Redacción de ruta/query/fragmento | Sin secretos en procedencia persistida |
| T-PRV-PROV-09 | Join `SourceID.Digest` ↔ `raw_fingerprint` | Igualdad **solo** para `SourceKind=http`/`discovered`; `file`/`xtream` usan su propia preimagen; sin tocar `contract` |
| T-PRV-PROV-10 | Reanudación de run | Procedencia previa intacta, sin duplicar |
| T-PRV-PROV-11 | Redirección con `RawURL ≠ URL` | `Channel.Fingerprint()` ≠ `raw_fingerprint`; el join del canal usa el fingerprint del canal |
| T-PRV-PROV-12 | Canonicalización cambia la URL | `url_fingerprint` ≠ `raw_fingerprint`; el dedupe de fuente usa el canónico |
