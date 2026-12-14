# 02 — Arquitectura conceptual e integración con la validación existente

**Estado: DISEÑADO / NO IMPLEMENTADO** para toda la capa de descubrimiento. La capa de validación descrita
en §5 está `[IMPLEMENTADO]` y no se modifica.

## 1. Principio rector

El descubrimiento **produce candidatos**; la validación existente **decide qué sirve**. El motor nuevo no
reemplaza la cadena probada: la alimenta. Añadir un proveedor o un formato no debe exigir tocar el núcleo.

## 2. Capas

```
┌─────────────────────────────────────────────────────────────────────┐
│ 7. Entrega        M3U atómico · informes auxiliares · procedencia   │
├─────────────────────────────────────────────────────────────────────┤
│ 6. Consolidación  dedupe de canales · clasificación · política D5   │
├─────────────────────────────────────────────────────────────────────┤
│ 5. Validación     L0–L5 · ffprobe solo L4 · estados por canal       │
├─────────────────────────────────────────────────────────────────────┤
│ 4. Ingesta        detección por contenido · parsers · normalización │
├─────────────────────────────────────────────────────────────────────┤
│ 3. Extracción     enlaces · listas · catálogos · endpoints           │
├─────────────────────────────────────────────────────────────────────┤
│ 2. Rastreo        crawler · frontier · procedencia · presupuestos   │
├─────────────────────────────────────────────────────────────────────┤
│ 1. Descubrimiento proveedores · consultas · registro · prioridades  │
├─────────────────────────────────────────────────────────────────────┤
│ 0. Frontera       CLI · configuración · cancelación · journal       │
└─────────────────────────────────────────────────────────────────────┘
```

### 2.1 Responsabilidades por capa

| Capa | Responsabilidad | Estado |
|---|---|---|
| 0 Frontera | Parsear CLI/config, validar, señalar cancelación, emitir eventos | `[PARCIAL]`: CLI v1 existe sin verbos de descubrimiento |
| 1 Descubrimiento | Ejecutar proveedores, normalizar resultados, registrar procedencia | `[DISEÑADO / NO IMPLEMENTADO]` |
| 2 Rastreo | Gestionar frontier, aplicar presupuestos, extraer referencias, detectar ciclos | `[DISEÑADO / NO IMPLEMENTADO]` |
| 3 Extracción | Convertir documentos en referencias y candidatos tipados | `[DISEÑADO / NO IMPLEMENTADO]` |
| 4 Ingesta | Detectar formato por contenido y parsear | `[IMPLEMENTADO]` para fuentes aportadas |
| 5 Validación | Medir evidencia real por canal | `[IMPLEMENTADO]` |
| 6 Consolidación | Clasificar, deduplicar, decidir exportación | `[IMPLEMENTADO]` |
| 7 Entrega | Publicar atómicamente y registrar | `[IMPLEMENTADO]` |

## 3. Flujo de una corrida autónoma

```
config + semilla
      │
      ▼
[proveedores] ──candidatos──► [frontier] ──tareas──► [crawler]
      ▲                          │                      │
      │                          │                      ├─ documento ─► [extractor]
      │                          │                      │                   │
      │                          ▼                      │                   ├─ referencias ─┐
      │                    [procedencia] ◄──────────────┘                   │               │
      │                          ▲                                          ├─ lista ───────┼─► [ingesta]
      │                          │                                          └─ endpoint ────┘        │
      └──────── nuevas consultas ┘                                                                   ▼
                                                                                              [validación L0–L5]
                                                                                                     │
                                                                                              [consolidación + D5]
                                                                                                     │
                                                                                              [M3U + informes]
```

Reglas del flujo:

- Toda arista (`padre → hijo`) deja un registro de procedencia.
- Toda tarea pasa por la frontier; no hay fetch "suelto".
- Toda URL pasa por deduplicación antes de encolarse.
- Todo presupuesto se contabiliza de forma persistente.

## 4. Componentes nuevos propuestos (nombres a ratificar en Fase 1 bis)

| Componente | Responsabilidad | Interfaz conceptual |
|---|---|---|
| `discovery/provider` | Registro y ejecución de proveedores | `Query(ctx, DiscoveryQuery) ([]Candidate, error)` |
| `discovery/crawl` | Fetch acotado de documentos | `Fetch(ctx, CrawlTask) (Document, error)` |
| `discovery/extract` | Extracción de referencias | `Extract(doc) ([]Reference, error)` |
| `discovery/frontier` | Cola durable | `Enqueue/Lease/Complete/Fail` |
| `discovery/provenance` | Registro de aristas y resultados | `Record(ProvenanceRecord)` |
| `discovery/budget` | Contabilidad de presupuestos | `Acquire(scope, n) bool` |

Estos paquetes **no existen**. Los nombres son propuestas de diseño, no una API definitiva (`SPEC.md` §18).

## 5. Integración con la validación existente

| Componente actual | Ruta | Cómo se integra |
|---|---|---|
| Detección por contenido | `internal/detect` | Recibe el cuerpo descargado y decide si es lista, manifiesto, MPD, TS, XMLTV o directo |
| Parser M3U | `internal/m3u` | Conserva `RawURL`/`URL` y directivas |
| Adaptadores HLS/DASH | `internal/adapters/hls`, `.../dash` | Sin cambios; análisis de manifiestos |
| Xtream | `internal/adapters/xtream` | Solo modalidad B (credenciales aportadas) |
| XMLTV | `internal/epg` | Auxiliar, separado del M3U |
| Transporte | `internal/transport` | Base del fetch de crawl, con política propia y SSRF |
| URL util | `internal/urlutil` | Normalización y resolución de relativas |
| Media | `internal/media` | L4/L5 sin cambios |
| Clasificación | `internal/classify` | Sin cambios |
| Pipeline | `internal/app` | Se reutiliza para validar candidatos extraídos |
| Atomic file | `internal/atomicfile` | Publicación del M3U y de snapshots de frontier |
| Journal | `internal/journal` | Registro redactado |

**Contrato de integración:** el descubrimiento entrega al pipeline existente un candidato con URL efectiva,
cabeceras permitidas y procedencia. El pipeline devuelve el resultado de validación por canal. El
descubrimiento **no** decide estados de canal ni exportación.

## 6. Separación de estados (no contaminación)

Hay seis máquinas de estado independientes (§`09`): descubrimiento, procesamiento de fuente, extracción de
catálogo, identificación de canal, validación de canal y exportación. El fallo de una fuente **no** cambia
el estado de sus canales; el fallo de un canal **no** invalida la fuente.

## 7. Separación descubrimiento/acceso/análisis/redistribución

Cada operación tiene política y registro propios (§`01` §2.3, §`11`). El motor no puede usar el
descubrimiento como excusa para saltarse límites de acceso, y no puede usar la disponibilidad pública como
autorización de redistribución.

## 8. Extensibilidad

Puntos de extensión previstos:

- **Proveedor** nuevo: se registra; no toca el núcleo ni los demás proveedores.
- **Tipo de documento** nuevo: se añade extractor; no toca el crawler.
- **Formato** nuevo: adaptador existente o nuevo; no toca la validación.
- **Política de exportación**: D5 sigue siendo el punto único de decisión.

Criterio de verificación: añadir un proveedor de prueba no modifica archivos del núcleo (revisión `R`).

## 9. Persistencia

- **Journal de validación:** existente (D6), `[IMPLEMENTADO]`.
- **Frontier de descubrimiento:** nuevo, separado, `[DISEÑADO / NO IMPLEMENTADO]` (§`07`).
- **Procedencia:** nuevo, consultable, `[DISEÑADO / NO IMPLEMENTADO]` (§`08`).
- La deduplicación y consolidación **no** borran procedencia.

## 10. Lo que esta arquitectura NO hace

- No ejecuta JavaScript ni renderiza páginas.
- No evita CAPTCHA ni autenticación.
- No garantiza cobertura total de Internet.
- No convierte un HTTP 200 en un canal funcional.
- No sustituye el reproductor del usuario.
