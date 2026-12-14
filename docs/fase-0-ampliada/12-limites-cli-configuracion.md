# 12 — Límites operativos, CLI y configuración

**Estado: DISEÑADO / NO IMPLEMENTADO.** Ningún verbo, clave ni default está implementado. Los nombres son
conceptuales y se ratifican en Fase 1 bis.

## 1. Límites operativos

Todo límite es configuración con default documentado, nunca constante oculta. Los defaults del crawler están
en §`04` §4; aquí se consolidan los globales.

| Ámbito | Límite | Default propuesto | Justificación |
|---|---|---|---|
| Profundidad | Niveles de referencia | 3 | Evita cadenas infinitas |
| Documentos | Por corrida | 500 | Techo de coste |
| Documentos | Por proveedor | 200 | Evita monopolio |
| Documentos | Por dominio | 50 | Cortesía |
| Hosts | Distintos por corrida | 100 | Contención |
| Concurrencia | Global | 8 | 8 núcleos medidos |
| Concurrencia | Por host | 2 | Cortesía; más no escala |
| Tiempo | Por solicitud | 10 s | Evita cuelgues |
| Tiempo | Por proveedor | 300 s | Acota corrida |
| Tiempo | Por corrida | 30 min | Cancelación predecible |
| Tamaño | Documento | 10 MiB | Memoria |
| Tamaño | Descomprimido | 10 MiB | Bombas |
| Referencias | Por documento | 500 | Explosión |
| Redirecciones | Por solicitud | 5 | Bucles |
| Reintentos | Por tarea | 3 | Transitorios |
| Backoff | Base/factor/jitter/tope | 1 s / 2 / ±20 % / 30 s | Sincronización |
| `robots.txt` | Caché | 1 h | Refetch |
| ffprobe | Procesos simultáneos | Semáforo global | ~240 ms/30 MB |
| Memoria | Objetivo de proceso | Acotada por streaming | Swap en uso |
| Disco | Caché temporal | Cuota + limpieza | `/` al 97 % |
| Cobertura | Proveedores caídos | Se reportan | Transparencia |

El entorno medido (8 núcleos, ~7.4 GB con swap, `/` al 97 %) exige que estos límites existan desde el
primer diseño. No son opcionales.

## 2. Presupuestos

- **Global:** suma de documentos y tiempo de la corrida.
- **Por proveedor:** cuota propia; el sobrante puede redistribuirse.
- **Por dominio:** cortesía y contención.
- **Por canal:** validación heredada (bytes, tiempo, reintentos, `per_host`).
- **Por ejecución:** techo temporal y de memoria.

Un presupuesto agotado **no** es un error fatal: es un resultado (`budget_exhausted`) visible en cobertura.

## 3. CLI conceptual

La CLI debe **distinguir** conceptos, no necesariamente con estos nombres:

| Concepto | Función | Estado |
|---|---|---|
| Descubrimiento autónomo | Iniciar corrida desde proveedores, sin `--input` | Nuevo |
| Reanudación | Continuar desde frontier existente | Nuevo |
| Estado | Consultar progreso/resumen de una corrida | Nuevo |
| Proveedores | Listar/validar/configurar proveedores | Nuevo |
| Estadísticas | Cobertura, descartes, hallazgos | Nuevo |
| Exportación | Regenerar M3U desde resultados | Parcial (existente) |
| Análisis manual | `--input` archivo/URL/Xtream | **Existente** (`scan`, `xtream`) |
| Versión | `version` | **Existente** |

Reglas:

- `--input` sigue funcionando y **no** es requisito para descubrir.
- Una corrida sin proveedores habilitados y sin `--input` falla con diagnóstico claro, no con silencio.
- La cancelación (`SIGINT`/`SIGTERM`) deja estado consistente y reanudable.
- Los códigos de salida distinguen éxito, error de configuración, error de red y bloqueo externo.
- Ningún nombre de comando se impone antes de justificar coherencia (Fase 1 bis).

### 3.1 Progreso real

El operador debe ver, sin adornos:

- proveedores activos y su estado;
- consultas ejecutadas y en curso;
- documentos encolados, en curso, completados, descartados;
- motivos de descarte agregados;
- canales extraídos y validados por estado;
- presupuesto consumido y restante;
- motivo de finalización.

No se admiten barras de progreso artificiales ni porcentajes sin base contable.

## 4. Configuración

### 4.1 Principios

- Declarativa y validada antes de ejecutar.
- Precedencia: CLI > entorno > archivo > defaults.
- Ninguna clave secreta se acepta en CLI visible.
- Los defaults son los de §1.
- La configuración inválida falla antes de tocar la red.

El proyecto ya dispone de un mecanismo de configuración (`internal/config`); el esquema de descubrimiento se
integra en él conservando su formato vigente y su validación. No se introduce un formato nuevo sin
justificación.

### 4.2 Claves conceptuales

| Clave | Tipo | Ejemplo conceptual |
|---|---|---|
| `discovery.enabled` | bool | `true` |
| `discovery.queries` | lista | `["m3u iptv", "lista m3u8"]` (configurable) |
| `discovery.providers.enabled` | lista | `["repo_search", "web"]` |
| `discovery.providers.<id>.auth_env` | string | Nombre de variable de entorno, nunca el valor |
| `discovery.limits.depth` | int | `3` |
| `discovery.limits.max_documents` | int | `500` |
| `discovery.limits.per_domain` | int | `50` |
| `discovery.limits.max_duration` | duration | `30m` |
| `discovery.limits.max_document_bytes` | int | `10485760` |
| `discovery.user_agent` | string | Identidad honesta del crawler |
| `discovery.respect_robots` | bool | `true` (no configurable a `false` sin advertencia) |
| `discovery.storage.dir` | path | Directorio de frontier/procedencia |
| `validation.*` | existente | Sin cambios |
| `export.policy` | enum | `functional` (D5) |

### 4.3 Validación

- Rangos: profundidad ≥ 0, presupuestos > 0, tamaños > 0, tiempos > 0.
- Relaciones: `per_domain ≤ max_documents`; `max_duration ≥ per_provider`.
- Seguridad: `respect_robots=false` exige advertencia explícita y queda registrado.
- Proveedor habilitado sin auth requerida ⇒ error de configuración, no fallo en ejecución.
- Configuración inválida ⇒ salida distinta de 0 y mensaje accionable.

## 5. Experiencia operativa

- El operador puede responder: qué buscó, qué encontró, qué analizó, qué descartó y por qué.
- El informe de descubrimiento y el de cobertura son ciudadanos de primera clase, no logs de depuración.
- El M3U final no se mezcla con el registro interno (§`13`).

## 6. Criterios de aceptación asociados

| Requisito | Verificación |
|---|---|
| RF-D03 Límites | P: corte y motivo |
| RF-D17 Repetición | E: corridas sucesivas |
| RNF-08 Observabilidad | R: progreso y estadísticas |
| RNF-02 Recursos | P: límites efectivos |
| RNF-06 Redacción | P: config sin secretos en logs |
