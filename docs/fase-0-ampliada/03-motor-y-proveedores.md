# 03 — Motor de descubrimiento y contrato de proveedores

**Estado: DISEÑADO / NO IMPLEMENTADO.** No existe registro de proveedores, ni ejecución de consultas, ni
normalización de resultados.

## 1. Objetivo

Producir **candidatos** de forma coordinada y trazable, sin depender de un único mecanismo y sin que el
fallo de un proveedor detenga al resto. El motor no decide si un canal funciona: eso lo hace la validación
existente.

## 2. Componentes del motor

| Componente | Función |
|---|---|
| Registro | Declara proveedores disponibles, su tipo y capacidades |
| Planificador | Asigna consultas y presupuestos según prioridad y cobertura |
| Ejecutor | Ejecuta proveedores con concurrencia y tiempo acotados |
| Normalizador | Convierte resultados heterogéneos en `Candidate` homogéneos |
| Deduplicador | Descarta candidatos ya vistos antes de encolar |
| Registrador | Emite procedencia, métricas y estado de cobertura |
| Supervisor | Aísla fallos, aplica backoff y reporta indisponibilidad |

## 3. Mecanismos de descubrimiento evaluados

La orden exige evaluar disponibilidad, coste, cuotas, autenticación, paginación, límites, estabilidad,
términos, restricciones técnicas, dependencias y sustituibilidad. Ninguno se asume gratuito ni permanente.

| Mecanismo | Viabilidad | Coste/cuota | Auth | Paginación | ToS/límites | Sustituible | Estado de diseño |
|---|---|---|---|---|---|---|---|
| Motores de búsqueda por API/interfaz permitida | Alta si existe API oficial | A verificar por proveedor | Normalmente sí (clave) | A verificar | Revisar ToS y cuotas oficiales | Sí, entre motores | `[DISEÑADO]` |
| Repositorios públicos de código | Alta | Límites de API | Opcional (token sube cuota) | Sí (cursor/página) | Revisar ToS del repositorio | Sí | `[DISEÑADO]` |
| APIs públicas de repositorios | Alta | Cuota por hora | Frecuente | Sí | Revisar ToS | Parcial | `[DISEÑADO]` |
| Páginas web públicas | Media (ruido alto) | Coste de crawl | No | N/A | `robots.txt` + ToS del sitio | Sí | `[DISEÑADO]` |
| Directorios públicos | Media | Bajo | A veces | Sí | Revisar ToS | Sí | `[DISEÑADO]` |
| Archivos publicados | Media | Bajo | No | N/A | Licencia del archivo | Sí | `[DISEÑADO]` |
| Índices y catálogos accesibles | Media | Bajo | A veces | Variable | Revisar ToS | Parcial | `[DISEÑADO]` |
| Referencias extraídas de otras fuentes | Alta | Sin coste extra | No | N/A | Hereda política del padre | No aplica | `[DISEÑADO]` |
| Proveedores adicionales justificables | Variable | Variable | Variable | Variable | Revisar | Sí | `[DISEÑADO]` |

**Regla:** toda celda "A verificar" debe resolverse con documentación oficial y Context7 en Fase 1 bis
antes de adoptar el proveedor. Una API no verificada no se diseña como dependencia.

### 3.1 Advertencias de diseño

- No se asume que exista una API de búsqueda gratuita y estable.
- No se asume que un repositorio permita búsqueda de código sin autenticación.
- Los términos de servicio pueden prohibir el crawl automatizado: el proveedor se desactiva, no se evade.
- La ausencia de un proveedor reduce cobertura; se registra, no se oculta.

## 4. Contrato conceptual de proveedor

Cada proveedor declara, como mínimo:

| Campo | Tipo conceptual | Obligatorio | Nota |
|---|---|---|---|
| `id` | string estable | Sí | Único en el registro |
| `name` | string | Sí | Legible |
| `type` | enum | Sí | search, repository, api, directory, file, reference |
| `capabilities` | set | Sí | Qué consultas admite |
| `query_params` | schema | Sí | Parámetros válidos y defaults |
| `result_format` | enum | Sí | Cómo se normalizan sus resultados |
| `pagination` | enum | Sí | none, page, cursor |
| `request_budget` | int | Sí | Máximo por corrida |
| `max_concurrency` | int | Sí | Paralelismo propio |
| `max_duration` | duration | Sí | Tiempo total |
| `auth` | enum | Sí | none, env-var, token-file (nunca en claro) |
| `error_policy` | enum | Sí | abort-provider, continue, retry |
| `retries` | int | Sí | Reintentos por solicitud |
| `backoff` | policy | Sí | Base, factor, jitter, tope |
| `evidence` | bool | Sí | Si aporta evidencia suficiente para procedencia |
| `provenance_fields` | set | Sí | Qué guarda de cada hallazgo |
| `resumable` | bool | Sí | Si soporta reanudación por cursor |
| `status` | enum | Sí | enabled, disabled, degraded, unavailable |

### 4.1 Interfaz conceptual

```
Query(ctx, DiscoveryQuery) ([]Candidate, Coverage, error)
```

- `Candidate`: URL cruda, URL normalizada, tipo inferido, título/contexto, proveedor, consulta, timestamp.
- `Coverage`: consultas ejecutadas, páginas recorridas, resultados, errores, motivo de corte.
- Un proveedor **no** devuelve canales ni estados de canal.
- Un proveedor **no** escribe en la frontier: devuelve candidatos al motor.

### 4.2 Fallo y degradación

- Timeout, error de red, cuota agotada o respuesta inválida ⇒ el proveedor pasa a `degraded` o
  `unavailable` y se registra.
- El resto de proveedores continúa.
- La corrida informa cobertura real: "proveedor X no disponible por cuota" es un resultado válido y
  visible, no un fallo silencioso.

## 5. Registro y ciclo de vida

1. **Alta:** el proveedor se declara (código futuro o configuración).
2. **Validación:** parámetros, auth y capacidades.
3. **Activación:** habilitado por configuración.
4. **Ejecución:** presupuesto asignado por el planificador.
5. **Degradación:** fallo repetido ⇒ backoff y estado degradado.
6. **Desactivación:** manual o por política (ToS, cuota).

Añadir un proveedor no debe modificar el núcleo (criterio RF-D02).

## 6. Planificación y prioridades

- Cada proveedor recibe un presupuesto inicial; el sobrante puede redistribuirse.
- Prioridad por tipo de hallazgo esperado, no por "reputación" inventada.
- Consultas semilla configurables; ejemplos solo ilustrativos, nunca hardcodeados:
  `"m3u" IPTV`, `"m3u8" lista`, `"#EXTINF"`, `"xtream"` — el operador decide.
- Dedupe entre proveedores antes de encolar (misma URL hallada dos veces = un candidato con dos
  procedencias).
- Determinismo: orden de ejecución estable para misma configuración y semilla (SM-09).

## 7. Cobertura y transparencia

El informe de descubrimiento debe responder: qué proveedores se usaron, qué consultas, cuántas páginas, qué
se halló, qué se descartó y por qué, qué presupuesto se agotó. Sin esto, el operador no puede distinguir
"no hay fuentes" de "no buscamos".

## 8. Autenticación y secretos

- Claves por variable de entorno o archivo con permisos restringidos; nunca en CLI visible ni en journal.
- Un proveedor sin credenciales válidas se marca `unavailable`; no se reintenta en bucle.
- No se comparten cabeceras sensibles entre orígenes (regla existente).

### 8.1 Referencias W3U

El motor **puede reconocer y registrar** una referencia W3U como fuente candidata con estado
`unsupported_format`. Registrarla no la extrae, no la valida y no la declara funcional: el parser W3U sigue
`[BLOQUEADO]` (D8) hasta contar con especificación verificable y muestras.

Esto evita dos errores opuestos: perder el hallazgo como si no existiera, y confundirlo con un canal caído.
Una referencia W3U descubierta es un dato de cobertura, no un resultado de extracción.

## 9. Criterios de aceptación asociados

| Requisito | Cómo se verifica |
|---|---|
| RF-D01 Descubrir sin fuente aportada | P con proveedor simulado local + E con proveedor real permitido |
| RF-D02 Extensibilidad por registro | R: añadir proveedor de prueba sin tocar núcleo; P: fallo aislado |
| RF-D08 Procedencia | P: cada candidato registra proveedor/consulta/documento |
| RF-D17 Repetición | E: segunda corrida halla fuentes nuevas |
| RNF-05 Sin evasión | R/P: proveedor que exige CAPTCHA se marca no disponible |

Los mocks prueban mecánica, **no** aceptación real (regla del proyecto). El proveedor simulado no cierra
A-D1; solo un proveedor de descubrimiento real permitido lo hace.
