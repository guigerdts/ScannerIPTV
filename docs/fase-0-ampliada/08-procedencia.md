# 08 — Procedencia

**Estado: DISEÑADO / NO IMPLEMENTADO.** No existe registro de procedencia de descubrimiento.

## 1. Principio

Cada hallazgo debe poder rastrearse hasta su origen, y la deduplicación o consolidación **no** puede borrar
esa traza. La procedencia es un requisito de producto, no un log opcional.

## 2. Preguntas que el modelo debe responder

1. ¿Dónde se encontró?
2. ¿Qué proveedor lo encontró?
3. ¿Qué consulta se utilizó?
4. ¿Qué documento o página contenía la referencia?
5. ¿Qué URL se extrajo?
6. ¿Qué referencias adicionales generó?
7. ¿Cuándo se encontró?
8. ¿Cuándo se verificó?
9. ¿Qué resultado obtuvo?
10. ¿Por qué se descartó o conservó?

## 3. Modelo de datos

Se usa un modelo **relacional de aristas** (listas de adyacencia), no una base de datos de grafos. Razón: el
volumen es acotado por presupuesto, las consultas son directas y el entorno no justifica una dependencia de
grafo. Decisión FD-08.

### 3.1 Entidad `ProvenanceRecord`

| Campo | Tipo | Descripción |
|---|---|---|
| `id` | string | Identificador determinista |
| `subject_kind` | enum | `candidate`, `source`, `channel`, `document` |
| `subject_id` | string | Referencia al sujeto |
| `provider_id` | string | Proveedor que originó la cadena |
| `query_id` | string | Consulta que la inició |
| `parent_id` | string? | Documento/origen inmediato (nulo si es raíz) |
| `depth` | int | Profundidad de la cadena |
| `url_raw` | string | URL extraída, forma operativa (redactada al exponer) |
| `url_canonical` | string | Clave normalizada para dedupe |
| `url_fingerprint` | string | SHA-256 de la URL canónica |
| `discovered_at` | timestamp | Cuándo se vio por primera vez |
| `last_seen_at` | timestamp | Última observación |
| `run_id` | string | Corrida |
| `verdict` | enum | `followed`, `kept`, `discarded`, `rejected`, `exported` |
| `reason` | string | Código de motivo, no prosa libre |
| `evidence` | string? | Referencia a evidencia (huella, estado de validación) |

### 3.2 Entidad `ReferenceEdge`

| Campo | Descripción |
|---|---|
| `parent_id` | Documento de origen |
| `child_url` | URL extraída |
| `child_fingerprint` | Huella canónica |
| `extraction_rule` | Regla/tipo que la produjo |
| `created_at` | Timestamp |

## 4. Códigos de motivo

Motivos de descarte normalizados (no prosa): `depth_exceeded`, `budget_exhausted`, `cycle_url`,
`cycle_content`, `scheme_not_allowed`, `content_type_not_allowed`, `size_exceeded`,
`access_forbidden`, `robots_disallowed`, `tos_disallowed`, `auth_required`, `not_a_list`,
`parse_error`, `duplicate`, `unreachable`, `invalid_media`, `policy_d5_excluded`.

Un motivo desconocido se registra como `other` con detalle acotado. Nunca se descarta en silencio.

## 5. Retención a través de deduplicación y consolidación

- Un canal consolidado conserva **todas** sus procedencias (varias fuentes pueden aportar el mismo canal).
- Una fuente duplicada conserva las aristas que la descubrieron; el dedupe fusiona el sujeto, no borra el
  origen.
- El M3U exportado no incluye la procedencia completa (compatibilidad); los informes auxiliares sí.
- Borrar procedencia para "ahorrar espacio" está prohibido; la compactación conserva el resumen fiel.

## 6. Redacción

- El journal y los informes muestran URL redactada por denegación (userinfo, query, fragmento y segmentos de
  ruta salvo el último inocuo), coherente con D6.
- La URL operativa completa vive solo donde hace falta para operar (frontier con `0600`), nunca en el
  journal.
- La huella permite correlacionar sin exponer el secreto.

## 7. Consultas de auditoría

| Pregunta | Consulta conceptual |
|---|---|
| ¿De dónde salió este canal? | Procedencias con `subject_id = canal` |
| ¿Qué produjo este documento? | Aristas con `parent_id = documento` |
| ¿Qué descartamos y por qué? | Registros con `verdict = discarded` agrupados por `reason` |
| ¿Cobertura por proveedor? | Conteo por `provider_id` y `verdict` |
| ¿Qué fuentes nuevas aparecieron hoy? | `discovered_at` en rango |

## 8. Informe de procedencia

Salida auxiliar (no M3U) con: fuente, cadena de descubrimiento, estado, resultado, motivo. Debe permitir
reconstruir la decisión sin leer el código.

## 9. Criterios de aceptación asociados

| Requisito | Verificación |
|---|---|
| RF-D08 Procedencia completa | P: cada hallazgo responde las 10 preguntas |
| RF-D14 Dedupe conserva procedencia | P: canal con dos fuentes conserva ambas |
| RF-D18 Descartes con motivo | P: 100 % de descartes con código |
| RNF-06 Redacción | P: sin secretos en informes |
