# 09 — Modelo de datos, estados y deduplicación

**Estado: DISEÑADO / NO IMPLEMENTADO** para las entidades nuevas. Los nueve estados de canal y el dedupe de
canales existentes están `[IMPLEMENTADO]` y no se reinterpretan.

## 1. Entidades conceptuales

Nombres no definitivos (`SPEC.md` §18); se ratifican en Fase 1 bis.

| Entidad | Propósito | Estado |
|---|---|---|
| `DiscoveryProvider` | Proveedor registrado | Nuevo |
| `DiscoveryQuery` | Consulta con parámetros y presupuesto | Nuevo |
| `DiscoveryRun` | Corrida con configuración y resumen | Nuevo |
| `DiscoveredDocument` | Documento descargado (huella, tipo, tamaño) | Nuevo |
| `DiscoveredSource` | Fuente candidata/aceptada (lista, catálogo, manifiesto) | Nuevo |
| `CrawlTask` | Unidad de trabajo de la frontier | Nuevo |
| `CrawlResult` | Resultado de fetch/extracción | Nuevo |
| `SourceReference` | Arista padre→hijo | Nuevo |
| `IPTVChannel` | Canal extraído | **Existente** (`internal/m3u`, `internal/app`) |
| `MediaEndpoint` | URL de reproducción y recursos | **Existente** (parcial) |
| `ValidationResult` | Resultado L0–L5 | **Existente** |
| `ProvenanceRecord` | Traza de hallazgo | Nuevo |
| `ExportResult` | Resultado de exportación | **Existente** (parcial) |

## 2. Relaciones

```
DiscoveryProvider 1──n DiscoveryQuery 1──n DiscoveryRun
DiscoveryRun 1──n CrawlTask 1──n DiscoveredDocument
DiscoveredDocument 1──n SourceReference n──1 DiscoveredSource
DiscoveredSource n──m IPTVChannel          (una fuente, muchos canales; un canal, muchas fuentes)
IPTVChannel 1──n MediaEndpoint
IPTVChannel 1──n ValidationResult
* 1──n ProvenanceRecord
```

Regla: **fuente ≠ canal**. Una fuente puede contener muchos canales; un canal puede aparecer en muchas
fuentes. No se colapsa esa relación.

## 3. Modelo de fuente

Campos mínimos (orden de la orden maestra §3.3):

| Campo | Descripción |
|---|---|
| `id` | Identificador determinista |
| `origin` | Fuente de origen (proveedor/consulta/padre) |
| `url_raw` | URL original tal como se halló |
| `url_normalized` | URL para dedupe, sin destruir parámetros funcionales |
| `resource_type` | lista, catálogo, manifiesto, endpoint, desconocido |
| `discovery_provider` | Proveedor que la halló |
| `discovery_query` | Consulta que la halló |
| `discovered_at` | Fecha de descubrimiento |
| `last_seen_at` | Última observación |
| `references_in` | Referencias que condujeron a ella |
| `depth` | Profundidad de rastreo |
| `process_state` | Estado de procesamiento (máquina B) |
| `analysis_result` | Resultado del análisis |
| `rejection_reason` | Motivo de rechazo, si aplica |
| `fingerprint` | Huella de contenido (SHA-256) |
| `relations` | Otras fuentes relacionadas |
| `channels` | Canales extraídos (referencia, no copia) |

## 4. Modelo de canal

Se conserva el modelo existente: URL efectiva y `RawURL`, cabeceras permitidas, `tvg-id`, `tvg-name`, grupo,
logo, directivas M3U preservadas, `SourceID`. Se añade:

- `provenance_refs`: lista de procedencias (no se pierde al consolidar).
- `source_refs`: fuentes donde apareció.
- `validation`: resultado L0–L5 y estado de los nueve.

No se duplica el canal por cada fuente; se referencia.

## 5. Modelo de estados (seis máquinas independientes)

### 5.1 A — Descubrimiento de fuente

`candidate` → `discovered` → (`rejected` | `accepted_for_processing`)

Motivos de rechazo en §`08` §4.

### 5.2 B — Procesamiento de fuente

`pending` → `fetching` → `fetched` → `parsed` → (`ready` | `empty` | `format_error` | `network_error` |
`auth_error` | `truncated` | `policy_rejected`)

Estos tokens son de **fuente** y no reutilizan los de canal. La auditoría previa detectó que los estados de
fuente nunca se declararon como enum y reutilizaban tres tokens de canal; esta máquina corrige ese defecto
de diseño. Debe declararse como enum cerrado en Fase 1 bis (regla C3 de contratos).

### 5.3 C — Extracción de catálogo

`not_attempted` → `extracting` → (`extracted(n)` | `empty` | `unsupported_format` | `parse_error`)

### 5.4 D — Identificación de canal

`identified` → `normalized` → (`duplicate` | `ready_for_validation`)

### 5.5 E — Validación de canal (existente, sin cambios)

Los nueve estados: `functional`, `functional_with_warnings`, `unstable`, `unavailable`, `auth_error`,
`format_error`, `network_error`, `incompatible`, `indeterminate`, con la precedencia congelada de
`docs/fase-1/02` §3 y la escalera L0–L5.

### 5.6 F — Exportación

`eligible` | `excluded(policy_d5)` | `excluded(no_evidence)` | `excluded(duplicate_resolved)`

### 5.7 Independencia

- El estado de la fuente **no** determina el de sus canales.
- El fallo de un canal **no** invalida la fuente.
- La exportación depende solo del estado del canal y de D5.

Prueba obligatoria: fuente `network_error` con canales ya validados no altera esos canales (SM-06).

## 6. Deduplicación

### 6.1 Fuentes

| Regla | Decisión |
|---|---|
| Minúsculas en esquema/host | Sí |
| Puerto por defecto | Se elimina |
| Fragmento | Se elimina |
| Normalización de ruta | Sí, segura |
| Reordenar query | **No** |
| Quitar parámetros desconocidos | **No** (pueden ser funcionales) |
| Quitar tracking explícito | Solo lista auditada |
| Redirecciones | Se canonicaliza al destino final cuando se conoce |
| Huella de contenido | Sí, para detectar mismo documento en URLs distintas |
| Colapsar endpoints distintos | **Prohibido** sin evidencia de equivalencia |

### 6.2 Canales (existente + extensión de procedencia)

Clave exacta existente: `URL\0headers\0tvg-id` (`internal/app`). Se conserva.

Reglas adicionales:

- No fusionar dos canales distintos solo por nombre.
- El nombre normalizado sirve para agrupar/advertir, nunca para eliminar.
- Un canal consolidado conserva todas sus procedencias.
- La huella de contenido solo se usa cuando aporta evidencia, no para borrar canales.

### 6.3 Orden de deduplicación

1. Dedupe de URLs antes de encolar (barato).
2. Dedupe de documentos por huella tras fetch (evita reparseo).
3. Dedupe de fuentes por clave canónica.
4. Dedupe de canales en consolidación (existente).

## 7. Criterios de aceptación asociados

| Requisito | Verificación |
|---|---|
| RF-D09 Estados independientes | P: fallo de fuente no altera canales |
| RF-D10 H1–H9 separados | P: 200 no produce `functional` |
| RF-D13 Dedupe de fuentes sin destruir parámetros | P: dos endpoints distintos no se fusionan |
| RF-D14 Dedupe de canales con procedencia | P: dos fuentes conservadas |
| RNF-09 Extensibilidad | R: nueva entidad sin tocar núcleo |
