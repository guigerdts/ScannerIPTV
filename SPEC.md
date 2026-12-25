# Especificación maestra — Scanner IPTV autónomo (v2)

Documento para ejecución por OpenCode.

**Estado:** especificación normativa vigente. **Sustituye la definición anterior del producto.**

**Versión anterior:** `SPEC-v1-original-2026-12-13.md`, conservada verbatim en
`docs/historico/SPEC-v1-original-2026-12-13.md`
(sha256 `6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790`). La v1 definía un
**validador de fuentes IPTV aportadas por el usuario**; se implementó y se probó localmente (Fases 0–3) sin
ser un fracaso: cumplía su especificación. La v2 **amplía y transforma** el producto por decisión expresa
del propietario (2026-12-14).

**Leyenda de estado de capacidad:**

- `[IMPLEMENTADO]` — existe código y pruebas que lo demuestran.
- `[PARCIAL]` — implementado en parte; lo que falta está identificado.
- `[DISEÑADO / NO IMPLEMENTADO]` — diseñado en esta especificación y en Fase 0 ampliada; **no** existe código.
- `[BLOQUEADO]` — pendiente de un recurso externo (fuente autorizada, especificación verificable).

> **Regla de honestidad:** ninguna capacidad `[DISEÑADO / NO IMPLEMENTADO]`, `[PARCIAL]` o `[BLOQUEADO]` puede
> presentarse como terminada. **Estado vigente (2026-12-25, implementación local v0.5.1):** el descubrimiento autónomo
> está `[IMPLEMENTADO]` y validado con corridas reales (A-D1, A-D7 y A-D8; ver §22.2 y §31). El registro de
> capacidades sin lista fija de proveedores está implementado y verificado en corrida real el 2026-12-23,
> publicado en `v0.5.0` (`docs/operatividad/2026-12-23-registro-autonomo-capacidades.md`). La **v0.5.1**
> corrige los hallazgos forenses F-01–F-10 y amplía el contrato de métricas, límites de transporte, M3U,
> Xtream y estados de fuente (`docs/operatividad/2026-12-25-correcciones-forenses-f01-f10.md`). Las
> limitaciones subsistentes se enumeran en §31 y en `docs/operatividad/2026-12-15-bloqueos-externos.md`.

---

## 1. Objetivo del producto

Construir un **sistema autónomo de descubrimiento, rastreo, extracción, análisis, validación y consolidación
de fuentes IPTV disponibles públicamente en Internet**, capaz de encontrar listas y recursos IPTV por
iniciativa propia, inspeccionar sus canales y generar automáticamente archivos M3U con los resultados que
cumplan los criterios de funcionalidad establecidos.

**El usuario no debe necesitar aportar una lista previamente para que el sistema empiece a descubrir.** La
entrada manual de archivos, URLs y catálogos es una capacidad **complementaria**, no el mecanismo principal
ni un requisito para iniciar una exploración autónoma.

El resultado principal esperado es un archivo `ListaIPTV.m3u` válido conforme al contrato de salida
propio (UTF-8, `#EXTM3U`/`#EXTINF`, directivas preservadas, sin DRM), sin que el usuario revise canales,
corrija URLs ni reconstruya la lista; su importación en un reproductor externo es una comprobación
opcional del operador, no un requisito del producto.

No construir un reproductor IPTV. No integrar el scanner dentro de otra aplicación IPTV. No convertir el
producto en un panel de administración de canales.

## 2. Alcance y exclusiones

### 2.1 Dentro de alcance

- Descubrimiento autónomo de fuentes en Internet mediante proveedores extensibles.
- Rastreo controlado y recursivo de referencias dentro de límites configurables.
- Extracción de canales y metadatos de listas, catálogos y manifiestos.
- Detección de formato por contenido, estructura y cabeceras.
- Validación de disponibilidad y de multimedia real (escalera L0–L5).
- Clasificación por evidencia, deduplicación, consolidación y exportación M3U.
- Registro de procedencia, resultados y motivos de descarte.
- Repetición del proceso en ejecuciones posteriores, con reanudación.

### 2.2 Fuera de alcance (límite duro)

- Reproductor, GUI, panel de administración/curaduría manual.
- Verificador de disponibilidad HTTP presentado como validador multimedia.
- Evasión de DRM, autenticación, CAPTCHA, geobloqueo, cuotas o rate-limit; uso de proxies para ocultar abuso.
- Backend cloud propio obligatorio.
- Importar, modificar o depender de otra aplicación IPTV; la comprobación en un reproductor externo es
  opcional del operador y nunca una dependencia.
- Declarar compatibilidad universal sin la verificación propia del contrato de salida M3U.

## 3. Definiciones y terminología

- **Descubrimiento:** obtener referencias nuevas (páginas, documentos, archivos, listas, endpoints) que no
  fueron aportadas por el usuario.
- **Fuente:** recurso que puede contener canales (lista M3U/M3U8, catálogo, manifiesto, endpoint). Una
  **fuente no equivale a un canal**: una fuente puede contener muchos canales y un canal puede aparecer en
  muchas fuentes.
- **Canal:** entrada de reproducción con una URL y metadatos.
- **Proveedor de descubrimiento:** mecanismo que produce referencias candidatas (buscador, repositorio,
  API pública, directorio, referencia extraída de otra fuente).
- **Frontier:** cola persistente de trabajos de descubrimiento pendientes/en curso.
- **Procedencia:** trazabilidad de dónde y cómo se halló cada cosa.
- **Evidencia:** observación reproducible que respalda un estado.

### 3.1 Distinción fundamental de hechos (no colapsable)

El sistema distingue y registra por separado:

| ID | Hecho | Qué prueba |
|---|---|---|
| H1 | Fuente **descubierta** | Un proveedor localizó la referencia |
| H2 | Documento **accesible** | URL responde y entrega un documento |
| H3 | **Lista parseable** | El contenido parsea como lista/catálogo admitido |
| H4 | **Canal extraído** | Se obtuvo ≥ 1 entrada con URL de reproducción |
| H5 | Endpoint **accesible** | L0/L1 (TCP/TLS/HTTP) |
| H6 | Manifiesto/estructura **válida** | L2 |
| H7 | Recursos **disponibles** | L3 |
| H8 | Media **decodificable** | L4 |
| H9 | **Avance multimedia comprobado** | L5 |

Reglas duras: HTTP 200 no prueba H3–H9. Una lista parseable (H3) no prueba reproducción (H9). Un canal
solo es `functional` con H9. El estado de una fuente **no** determina automáticamente el estado de todos sus
canales.

## 4. Principios obligatorios

- **Completitud:** no reducir el alcance a un comprobador de URLs ni a un parser elemental.
- **Autonomía de descubrimiento:** el sistema inicia búsquedas por iniciativa propia; no exige una lista
  aportada para empezar.
- **Autonomía de ejecución:** corre localmente en Ubuntu/Termux, sin backend propio obligatorio.
- **Independencia:** código y ejecución separados de otra aplicación IPTV.
- **Veracidad:** nada se declara funcional por DNS, TCP o HTTP 200; se exige evidencia multimedia (L5).
- **Trazabilidad:** toda fuente y canal conserva procedencia; la deduplicación no la borra.
- **Tolerancia a fallos:** distinguir fallo permanente, temporal, restricción del proveedor, error de formato
  y limitación del entorno.
- **Preservación:** conservar metadatos útiles y URLs de reproducción byte a byte.
- **Evidencia:** cada capacidad declarada tiene prueba reproducible; sin prueba, figura como no soportada.
- **No evasión:** no eludir DRM, autenticación, CAPTCHA, geobloqueo, cuotas ni rate-limit.
- **Separación de operaciones:** descubrir un recurso público ≠ autorización para acceder, analizar o
  redistribuir. Cada operación tiene su política explícita.
- **Entrega orientada al usuario:** la salida principal es el archivo M3U; logs y diagnósticos son auxiliares.

## 5. Modelo de entradas (dos modalidades)

### 5.1 Modalidad A — Descubrimiento autónomo (núcleo del producto)

El sistema inicia búsquedas por iniciativa propia usando proveedores de descubrimiento configurados. No
requiere ninguna lista aportada.

### 5.2 Modalidad B — Análisis de fuentes aportadas (complementaria)

El usuario puede aportar archivos, URLs, listas, catálogos o endpoints para su análisis. Esta modalidad
**siembra, corrige o amplía** el descubrimiento; **no** lo reemplaza ni es requisito para activarlo.

Ambas modalidades usan la **misma cadena de análisis y validación** cuando es técnicamente apropiado.

## 6. Modelo de fuentes

Cada fuente debe poder representar, como mínimo: identificador determinista; URL original; URL normalizada
para deduplicación (sin destruir parámetros funcionales); tipo de recurso; proveedor de descubrimiento;
consulta que la halló; fecha de descubrimiento; fecha de última observación; referencias que condujeron a
ella; profundidad de rastreo; estado de procesamiento independiente; resultado del análisis; motivo de
rechazo; huella de contenido; relaciones con otras fuentes; canales extraídos.

## 7. Modelo de procedencia

Cada hallazgo debe poder responder: dónde se encontró; qué proveedor lo encontró; qué consulta se usó; qué
documento/página contenía la referencia; qué URL se extrajo; qué referencias adicionales generó; cuándo se
encontró; cuándo se verificó; qué resultado obtuvo; por qué se descartó o conservó. La procedencia **no se
pierde** durante la deduplicación ni la consolidación.

## 8. Arquitectura del sistema

Separación de responsabilidades (detalle en Fase 0 ampliada):

1. **Motor de descubrimiento** (proveedores + crawler + frontier) — `[IMPLEMENTADO Y VALIDADO]`
   (corridas reales 2026-12-15; ver §22.2 y §31).
2. **Ingesta y detección** de recursos (contenido/estructura/cabeceras) — `[IMPLEMENTADO]` para fuentes
   aportadas y descubiertas.
3. **Parsers** M3U/HLS/DASH/XMLTV/Xtream — `[IMPLEMENTADO]`.
4. **Transporte** HTTP/TLS con SSRF, límites, redirecciones — `[IMPLEMENTADO]`.
5. **Validación multimedia** L0–L5, ffprobe sin red — `[IMPLEMENTADO]`.
6. **Clasificación, deduplicación, consolidación y exportación** — `[IMPLEMENTADO]`.
7. **Persistencia, procedencia y journal** — `[IMPLEMENTADO]`: journal de validación, frontier y grafo de
   procedencia de descubrimiento (procedencia redactada, D6).

Regla: añadir un proveedor o un formato no debe exigir modificar el núcleo.

## 9. Motor de descubrimiento

### 9.1 Proveedores

Se contemplan, como mínimo: motores de búsqueda por API/interface permitida; repositorios públicos de
código; APIs públicas de repositorios; páginas web públicas; directorios públicos; archivos publicados;
índices/catálogos accesibles; referencias extraídas de otras fuentes; proveedores adicionales justificables.
**No** se diseña dependiendo de un único motor. Para cada proveedor se evalúan disponibilidad, coste, cuota,
autenticación, paginación, límites, estabilidad, términos, restricciones técnicas, dependencias y
sustituibilidad.

**Enmienda 2026-12-23 (registro de capacidades).** El universo de proveedores es el registro de adaptadores
(`internal/discovery/registry.go`), nunca una lista fija (`DefaultProviders`). Al iniciar el run se
descubren todos los adaptadores registrados, se evalúa su disponibilidad (`ready`,
`ready_with_configuration`, `configuration_required`, `credentials_required`, `temporarily_unavailable`,
`unsupported`), se inicializan y ejecutan los operativos en coordinación y se reporta el requisito exacto de
los no operativos sin presentarlos como activos. Los adaptadores registrados son `github`, `gitlab`, `hn`,
`iptvindex` (`ready`) y `webindex`, `websearch` (`configuration_required` hasta declarar
`discovery.web_indexes` o `discovery.web_search_url`). `iptvindex` usa el índice público canónico
`https://iptv-org.github.io/iptv/index.m3u` y deduplica descarga/extracción por URL de índice; el informe
separa ocho métricas (`queries_executed`, `physical_downloads`, `processed_documents`, `unique_sources`,
`extracted_channels`, `unique_channels`, `validated_channels`, `exported_channels`) y conserva procedencia.
No se inventan endpoints ni se declara operativo un mecanismo sin evidencia real.

**Enmienda 2026-12-25 (v0.5.1, métricas forenses F-03/F-09).** La serialización es aditiva: además de las
ocho magnitudes se publican `queries_effective`, `queries_cached`, `extracted_unique_channels`,
`duplicate_channels`, `limited_channels` y `emitted_channels` en `RunReport.Metrics`;
`TotalsReport` añade `channels_extracted_unique`, `channels_duplicate`, `channels_limited`; y
`ProviderReport` añade `effective_queries`, `cached_queries`, `channels`, `unique_channels`. Una extracción
de índice cacheada se contabiliza una sola vez por huella (`indexSeen`), nunca una vez por consulta; el
desglose separa extraídos en bruto, únicos, duplicados, limitados y emitidos. `unique_channels` designa las
huellas únicas presentes en todos los registros `ChannelReport` del informe (incluidos `discarded` y
`limited`) y coincide con `extracted_unique_channels`; no es el recuento de exportables. Las entradas
exactamente duplicadas en la validación (misma URL, headers y `tvg-id`) se validan una sola vez y reutilizan
el veredicto, conservando cada aparición en la procedencia. Todas las claves anteriores se conservan.

### 9.2 Contrato de proveedor (conceptual)

Cada proveedor declara: identificador, nombre, tipo, capacidades, parámetros de consulta, formato de
resultados, paginación, presupuesto de solicitudes, concurrencia, tiempo máximo, autenticación, política de
errores, reintentos, backoff, evidencia, procedencia, reanudación y estado. Un proveedor fallido **no**
detiene automáticamente al resto; su indisponibilidad se registra y afecta la cobertura de forma
transparente.

El contrato implementado añade disponibilidad y requisitos explícitos (`AvailabilityState`,
`RequirementReporter`, `AvailabilityReporter`, `InitErrorReporter`) y contadores físicos por proveedor
(`Downloads`, `DocsParsed`). Un proveedor no operativo no se ejecuta, conserva su lugar en el inventario del
run y declara el requisito exacto que falta; uno con requisito satisfecho se reporta como
`ready_with_configuration` y se ejecuta. La cuota agotada corta solo las consultas restantes de ese
proveedor.

### 9.3 Crawler controlado

Debe contemplar: cola de URLs pendientes, priorización, profundidad máxima, presupuesto global y por dominio,
concurrencia global y por host, detección de ciclos, normalización de URLs, deduplicación, redirecciones,
tipos de contenido, tamaños máximos, tiempo de descarga, cancelación, reintentos, backoff, persistencia,
reanudación y registro de errores. Se respeta `robots.txt` (RFC 9309) **sin** asumir que sustituye los
términos de servicio. **No** se diseña crawling ilimitado.

### 9.4 Parser de documentos web

La extracción de enlaces requiere analizar HTML. Go stdlib no incluye parser HTML completo; se evaluó
`golang.org/x/net/html` (parser HTML5 con árbol de nodos, tolerante a HTML malformado, mantenido por el
equipo de Go; verificado vía Context7). La dependencia fue adoptada en Fase 1 bis/Fase 2 bis y está
`[IMPLEMENTADO]` en `internal/discovery/extract.go` (con `golang.org/x/net/html/charset`). Se exige además: normalización de
referencias relativas, extracción de texto, detección de documentos, identificación de enlaces
M3U/M3U8/endpoints, prevención de contenido excesivo y seguridad frente a contenido malformado.

### 9.5 Descubrimiento recursivo

Cadena conceptual: página pública → enlace a repositorio → archivo M3U → referencias de canales → recursos
multimedia. Se define qué tipos de referencia se siguen y cuáles no, profundidad, presupuestos, prioridades,
detección de ciclos, prevención de explosión de referencias, procedencia y reanudación. El rastreo es
controlado y reproducible.

### 9.6 Frontier persistente

Cola persistente que guarda trabajos pendientes, registra los en curso, recupera interrumpidos, evita
duplicados, controla reintentos, registra errores permanentes, evita reprocesar indefinidamente una URL
defectuosa, reanuda exploraciones y registra cuándo se agotó un presupuesto. La persistencia debe ser
compatible con Termux/PRoot, ARM64 y ejecución local; no se introduce base de datos ni dependencia sin
justificación (D6, revisada en Fase 0).

### 9.7 Grafo de procedencia

Se modelan relaciones proveedor → consulta → página/documento/archivo → lista/fuente → canales → recursos.
No es obligatorio un grafo complejo si una estructura relacional o de referencias satisface los requisitos;
la decisión se justifica en Fase 0.

## 10. Validación multimedia (conservar y reutilizar)

La escalera L0–L5 y su semántica se conservan. Detalle normativo en `docs/fase-1/02-estados-y-advertencias.md`
y `docs/fase-1/03-reglas-de-funcionamiento.md`.

| Nivel | Qué prueba |
|---|---|
| L0 | DNS + TCP/TLS |
| L1 | HTTP interpretable |
| L2 | Estructura (lista / HLS master/media / MPD / TS / XMLTV) |
| L3 | Recursos referenciados accesibles |
| L4 | ffprobe: ≥ 1 pista decodificable (solo bytes locales, sin red) |
| L5 | Avance real de media medido con parser propio |

Reglas conservadas: L5 exige L4; `functional` y `functional_with_warnings` exigen L5; L4 solo es
`indeterminate`; ffprobe nunca hace red; la escalera se detiene por presupuesto (`indeterminate`), nunca se
salta.

## 11. Estados y clasificación

### 11.1 Separación de estados (obligatoria)

Estados independientes para: (A) descubrimiento de la fuente; (B) procesamiento de la fuente; (C)
extracción de catálogo; (D) identificación de canales; (E) validación por canal; (F) resultado de
exportación. El estado de la fuente no determina el de sus canales.

### 11.2 Estados de canal (se conservan los nueve)

`functional`, `functional_with_warnings`, `unstable`, `unavailable`, `auth_error`, `format_error`,
`network_error`, `incompatible`, `indeterminate`. Se conserva su semántica y la precedencia congelada de
`docs/fase-1/02` §3. **D5 no se cambia por conveniencia.**

### 11.3 Política de exportación (D5, conservada)

Por defecto solo `functional`. `--include-warnings` añade `functional_with_warnings`. `--strict` fuerza solo
`functional`. `indeterminate` nunca se exporta, ni siquiera con flags.

## 12. Seguridad

- **SSRF:** bloquear privadas, loopback, link-local; validar DNS (rebinding); revalidar redirecciones y todos
  los destinos secundarios; cubrir IPv4 e IPv6; restringir esquemas.
- **Límites de recursos:** tamaño de documentos y listas, número de referencias extraídas, profundidad,
  memoria, descargas simultáneas, tiempo por solicitud/proveedor/ejecución, control de procesos externos.
- **Credenciales:** no registrar contraseñas/tokens; no exponer URLs Xtream con credenciales; no compartir
  cabeceras sensibles entre orígenes; no persistir secretos en claro.
- **Restricciones:** no evadir DRM, autenticación, CAPTCHA, geobloqueo, cuotas; no vulnerar servidores; no
  acceder a recursos privados sin autorización; no usar proxies para ocultar abuso.
- **Separación operativa:** descubrimiento, acceso, validación y redistribución tienen políticas
  independientes. Un recurso público no es automáticamente redistribuible.

## 13. Límites operativos y rendimiento

- Todo límite es configuración con default documentado, no constante oculta.
- Profundidad, presupuesto global, presupuesto por dominio, concurrencia global y por host, tiempo por
  solicitud/proveedor/ejecución: acotados y conservadores por defecto.
- Procesamiento por streaming o lotes; memoria acotada; cola con límites; sin duplicación de tareas.
- El entorno objetivo mide 8 núcleos, ~7.4 GB con swap en uso y `/` al 97 %: el descubrimiento debe acotarse
  para no saturar memoria ni disco.
- ffprobe es la operación más cara (~240 ms, ~30 MB); se invoca solo en L4 y con tope global.

## 14. Persistencia, journal y reanudación

- **Journal de validación:** `run.json`, `events.jsonl`, `summary.json`, `state.jsonl` opcional, con redacción
  por denegación (D6). `[IMPLEMENTADO]`.
- **Frontier de descubrimiento:** estado durable de trabajos pendientes/en curso/hechos, separado del journal
  de validación, que permite reanudar y evitar reprocesos. `[IMPLEMENTADO]` (`internal/discovery/frontier.go`).
- **Procedencia:** registro consultable de proveedor/consulta/documento/URL/relaciones, redactado (D6).
  `[IMPLEMENTADO]` (`internal/discovery/provenance.go`).
- La deduplicación y consolidación **no** borran procedencia.
- **Índice SQLite (`internal/catalog`, decisión D-A3/D-A4):** proyección reconstruible y consultable de
  fuentes, canales, veredictos y procedencia; no sustituye los JSONL ni el M3U. La URL completa solo se
  persiste en `channel_endpoints` con permisos 0600 y según la excepción operativa ratificada; el resto de
  artefactos permanece redactado (D6). Migraciones por `user_version` e importación idempotente.

## 15. Entradas y formatos admitidos (conservado de v1)

Detección por contenido, no por extensión. Se admiten: M3U básicas/extendidas; M3U8 como lista UTF-8,
diferenciada de manifiesto HLS; W3U reconocido y clasificado como **formato no soportado** con motivo explícito (D8: sin adaptador ni
especificación verificable; no condiciona el cierre);
JSON de catálogo IPTV mediante adaptador documentado; URLs HTTP/HTTPS con redirecciones; listas sin
extensión; URLs directas de streams (modalidad B); Xtream Codes (catálogo Live/categorías/metadatos,
credenciales aportadas); XMLTV como EPG auxiliar separada. Distinguir lista vs. manifiesto HLS master/media,
MPD, TS y XMLTV. Formatos no soportados se identifican con precisión, no como canales caídos.

## 16. CLI y configuración

La CLI debe distinguir conceptualmente: descubrimiento autónomo; análisis de fuentes manuales; reanudación
de descubrimiento; consulta de resultados; exportación; configuración de proveedores; inspección de
estadísticas. Configuración: proveedores activos, consultas, profundidad, presupuestos, concurrencia,
límites por dominio, tiempo máximo, formatos aceptados, política de validación, exportación y directorios de
trabajo.

Debe existir progreso real (descubierto / analizando / descartado / validado) y explicación del descarte. Los
nombres definitivos de comandos se justifican en Fase 0; esta especificación no los impone.

La CLI existente (`scan`, `xtream`, `version`) se conserva para la modalidad B (`[IMPLEMENTADO]`). La
ampliación ratificada añade `catalog` (índice SQLite reconstruible), `health` (monitor acotado por lotes),
`epg` (importación y consulta XMLTV) y `export --from-catalog` (planificador opt-in con manifiesto
redactado). Ninguna de estas capacidades modifica D5/L5 ni la ruta clásica (`[IMPLEMENTADO]`; detalle en
README §20 y `docs/usuario/manual.md`).

## 17. Salidas y generación

- Salida principal: `ListaIPTV.m3u` (M3U extendido UTF-8, publicación atómica temp→re-parse→rename).
- Solo canales que alcanzaron el estado permitido por la política de exportación.
- Orden determinista; metadatos preservados; URL íntegra byte a byte.
- Salidas auxiliares evaluadas: informe de descubrimiento, registro de fuentes, catálogo consolidado,
  informe de validación, XMLTV cuando exista, informe de errores, estadísticas de cobertura.
- No mezclar el registro interno completo con el M3U exportado.
- No declarar compatibilidad universal; la validez se demuestra con la verificación propia del contrato de
  salida M3U y, si el operador lo desea, con una comprobación opcional en un reproductor externo.

## 18. Modelo de datos conceptual

Entidades evaluadas (nombres no definitivos): `DiscoveryProvider`, `DiscoveryQuery`, `DiscoveryRun`,
`DiscoveredDocument`, `DiscoveredSource`, `CrawlTask`, `CrawlResult`, `SourceReference`, `IPTVChannel`,
`MediaEndpoint`, `ValidationResult`, `ProvenanceRecord`, `ExportResult`. Se definen relaciones e
identificadores; los nombres se ratifican en Fase 0.

## 19. Deduplicación

### 19.1 Fuentes

Considera: URLs equivalentes, parámetros irrelevantes, redirecciones, fragmentos, normalización de host,
puertos, esquemas, diferencias de ruta y huellas de contenido. **No** elimina parámetros que puedan ser
funcionales para una fuente IPTV; **no** colapsa dos endpoints distintos por normalización agresiva.

### 19.2 Canales

Considera: URL de reproducción, nombre normalizado, `tvg-id`, metadatos, grupo, huella de contenido cuando
proceda y procedencia. **No** confunde dos canales distintos solo por compartir nombre. Conserva las
distintas procedencias de un canal consolidado.

## 20. Requisitos funcionales

Cada requisito es medible. Prioridad: **C** (crítico), **A** (alto), **M** (medio). Método de verificación:
**P** (prueba automatizada), **R** (revisión/inspección reproducible), **E** (evidencia de ejecución real
autorizada).

| ID | Requisito | Justif. | Prio | Depende | Criterio de aceptación | Verif. |
|---|---|---|---|---|---|---|
| RF-D01 | Iniciar descubrimiento sin fuente aportada | Núcleo del producto | C | — | Una ejecución en modo autónomo produce ≥ 1 fuente descubierta sin `--input` | P/E |
| RF-D02 | Proveedores extensibles por registro | No depender de un motor | C | RF-D01 | Añadir un proveedor no modifica el núcleo; un proveedor caído no detiene a los demás | R/P |
| RF-D03 | Crawl con profundidad y presupuesto | No crawling ilimitado | C | RF-D01 | Se detiene al alcanzar profundidad/presupuesto; registra el motivo | P |
| RF-D04 | Detección de ciclos y dedupe de URLs | Evitar bucles | C | RF-D03 | Una URL ya visitada no se reprocesa; ciclos detectados | P |
| RF-D05 | Respeto de `robots.txt` y política de acceso | Legalidad/ética | C | RF-D03 | Se respetan reglas de acceso; no se evade CAPTCHA/rate-limit | P/R |
| RF-D06 | Extracción de referencias desde documentos | Cadena de descubrimiento | C | RF-D03 | Se extraen enlaces y se normalizan relativas; contenido malformado no rompe | P |
| RF-D07 | Frontier persistente y reanudación | Reanudar exploración | C | RF-D03 | Tras interrupción, reanuda sin reprocesar lo hecho | P/E |
| RF-D08 | Procedencia completa | Trazabilidad | C | RF-D01 | Cada hallazgo responde proveedor/consulta/documento/URL/fecha/resultado/motivo | P |
| RF-D09 | Independencia de estados fuente/canal | Evitar contaminación | C | — | Un fallo de fuente no marca sus canales como fallidos | P |
| RF-D10 | H1–H9 distinguidos | Veracidad | C | — | Un 200 no produce `functional`; una lista parseable no produce `functional` | P |
| RF-D11 | Reutilizar validación L0–L5 | Aprovechar inversión | C | — | Un canal descubierto se valida con la misma escalera | P |
| RF-D12 | D5 conservada | Calidad de salida | C | — | Default solo `functional`; `--include-warnings`/`--strict` como v1 | P |
| RF-D13 | Deduplicación de fuentes sin destruir parámetros | Evitar falsos colapsos | A | — | Dos endpoints distintos no se fusionan; parámetros funcionales se conservan | P |
| RF-D14 | Deduplicación de canales conservando procedencia | Consolidación correcta | A | — | Un canal consolidado conserva todas sus fuentes | P |
| RF-D15 | Exportación M3U atómica | Calidad de entrega | C | — | temp→re-parse→rename; nunca publica lista truncada | P |
| RF-D16 | Modalidad manual complementaria | Entrada sembrada | A | — | `--input` sigue funcionando junto a autónomo | P |
| RF-D17 | Repetición de ejecuciones | Descubrir más con el tiempo | A | RF-D07 | Ejecuciones posteriores pueden hallar fuentes nuevas | E |
| RF-D18 | Registro de descartes | Transparencia | A | RF-D08 | Cada candidato descartado tiene motivo | P |

## 21. Requisitos no funcionales

| ID | Requisito | Criterio | Verif. |
|---|---|---|---|
| RNF-01 | Ejecución local sin backend propio | Corre en Termux/Ubuntu; sin cloud obligatorio | R/E |
| RNF-02 | Memoria y disco acotados | Respeta límites configurados; no satura el entorno medido | P |
| RNF-03 | Determinismo de salida | Mismo input/presupuesto ⇒ misma lista (semilla registrada) | P |
| RNF-04 | Seguridad SSRF robusta | Bloquea privadas/loopback/link-local, revalida redirecciones y secundarios | P |
| RNF-05 | Sin evasión | No DRM/auth/CAPTCHA/geobloqueo/cuotas | R/P |
| RNF-06 | Redacción de secretos | Journal sin credenciales ni URLs sensibles | P |
| RNF-07 | Cancelación segura | SIGINT/SIGTERM sin artefacto parcial ambiguo | P |
| RNF-08 | Observabilidad | Progreso real y estadísticas de cobertura | R |
| RNF-09 | Extensibilidad | Nuevo proveedor/formato sin tocar el núcleo | R |
| RNF-10 | Reproducibilidad de pruebas | Fixtures locales; integración real solo con fuente autorizada | R |

## 22. Criterios de aceptación

### 22.1 Conservados de v1 (modalidad B)

Se mantienen los criterios de `SPEC-v1` §18 en lo relativo a: ejecución local; detección por contenido;
M3U/M3U8/HLS; W3U como formato no soportado con motivo explícito y JSON de catálogo mediante esquema
validado; URLs remotas y Xtream;
distinción lista/manifiesto/TS/XMLTV; normalización de metadatos; validación multimedia real; reintentos;
listas grandes; M3U UTF-8 atómico; XMLTV auxiliar; verificación sintáctica y estructural propia del M3U (la
importación en un reproductor externo es una comprobación opcional del operador, no un criterio); pruebas
documentadas; independencia; sin capacidades sin evidencia.

### 22.2 Nuevos (modalidad A — descubrimiento)

> **Enmienda 2026-12-16.** A-D1, A-D7 y A-D8 se reconcilian con el informe real
> `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md` y quedan verificados. A-D9 se
> adapta a la política de responsabilidad del usuario: se elimina toda compuerta de exportación por falta de
> declaración de derechos y se conserva la procedencia. A16 (compatibilidad con un reproductor externo) se
> retira como criterio. Justificación: la orden del propietario del 2026-12-16.
>
> **Enmienda 2026-12-23.** A-D1 se reconfirma con una corrida real sin lista fija de proveedores: el registro
> ejecutó automáticamente `github`, `gitlab`, `hn` e `iptvindex`, reportó `webindex`/`websearch` como
> `configuration_required` con su requisito exacto y separó las ocho métricas. Evidencia:
> `docs/operatividad/2026-12-23-registro-autonomo-capacidades.md`. Publicado en `v0.5.0` el 2026-12-24.

- [x] **A-D1 (descubrimiento real).** El Scanner descubre autónomamente al menos una fuente IPTV real
      mediante un **proveedor de descubrimiento real**, sin recibir una lista ni una URL como entrada manual
      y **sin sustituir el proveedor por un mock**. Se admiten repositorios públicos, páginas públicas,
      directorios y mecanismos de búsqueda permitidos. La prueba registra: proveedor utilizado, consulta,
      fecha, referencia pública encontrada, URL extraída, evidencia de que el hallazgo procede del mecanismo
      real, resultado de detección IPTV y —cuando proceda— resultado de extracción.
- [x] **A-D2.** Expande referencias recursivamente dentro de límites y **no** entra en crawl ilimitado.
  Evidencia: `internal/discovery/run.go` (`discardByLimit`, cotas `max_depth`/`max_candidates`/documentos) y
  `TestRunMaxDepthRecordsOmittedReferences`, `TestRunMaxCandidatesRecordsRemainingCandidates`,
  `TestRunRepositoryExpansionTruncationReported`, `TestRunTruncationDetailIsBoundedWithSummary`. Clasificación:
  `ACCEPTED_AND_IMPLEMENTED` (`docs/auditoria/2026-12-19-cierre-trazabilidad-final-v0.3.0.md`).
- [x] **A-D3.** Distingue y registra H1–H9 sin colapsarlos. Evidencia: definición contractual en §3.1,
  proyección pura `ProjectB`/máquinas A,C,D,F,G en `internal/discovery/state_machine.go` y pruebas
  `TestProjectBExhaustive`, `TestMachinesA_C_D_F`, `TestCrawlTransitions`. Los H son hechos contractuales
  derivados de frontier/procedencia/veredicto, no un enum literal. Clasificación:
  `ACCEPTED_WITH_DOCUMENTED_LIMITATION`.
- [x] **A-D4.** Respeta la política de acceso; no evade controles. Evidencia: `internal/discovery/robots.go`
  (RFC 9309, Allow/Disallow/Crawl-delay), `TestRobotsDisallowed`, `TestRobotsLongestMatchAllowWins`, límites
  de backoff/cuota y corrida real 2026-12-15. ToS no se interpreta automáticamente: corresponde al operador.
  Clasificación: `ACCEPTED_WITH_DOCUMENTED_LIMITATION`.
- [x] **A-D5.** Conserva procedencia y descartes de forma redactada y trazable. Evidencia:
  `internal/discovery/provenance.go`, `ingest.go`, `discardByLimit` y pruebas
  `TestProvenanceRedactsPersistedURL`, `TestProvenanceRedactionNoSecrets`, `TestIngestRequiresLineage`,
  `TestRunProvenanceWithoutRightsIsTraceable`. Clasificación: `ACCEPTED_AND_IMPLEMENTED`.
- [x] **A-D6.** Un canal descubierto solo se exporta si alcanza L5 bajo D5 — **OBSERVADO** en la corrida
      real 2026-12-15 (solo `functional` exportado; `unstable` no se exporta; alcance observado, no garantía
      universal de disponibilidad).
- [x] **A-D7 (extracción real).** A partir de una fuente descubierta que resulte ser una lista o catálogo
      parseable, extrae canales con URL íntegra y metadatos preservados.
- [x] **A-D8 (validación multimedia real).** Sobre bytes reales de una fuente a la que el operador está
      autorizado a acceder, L5 avanza media con el parser propio; un mock o un manifiesto sintético no cierra
      este criterio. No requiere permiso de redistribución.
- [x] **A-D9 (responsabilidad del usuario).** ScannerIPTV informa y valida técnicamente; **no** certifica
      titularidad, licencias ni autorización legal. La exportación se rige solo por D5/L5 y **no** se bloquea
      por la ausencia de una declaración de derechos: la advertencia oficial de responsabilidad se muestra en
      la CLI y en la documentación, y la procedencia (proveedor, consulta, profundidad, veredicto) se
      conserva de forma redactada.

**A-D1 no exige** que la fuente permita redistribuir su contenido, **no** exige validación multimedia y
**no** exige compatibilidad con reproductor. Son criterios independientes: mezclarlos convierte un fallo de
derechos o de reproducción en un falso fallo de descubrimiento.

### 22.3 Independencia de criterios

| Eje | Criterio | Evidencia que lo cierra | Qué NO demuestra |
|---|---|---|---|
| Descubrimiento real | A-D1 | Ejecución con proveedor real permitido; registro completo del hallazgo | No prueba extracción, reproducción ni derechos |
| Extracción real | A-D7 | Fuente descubierta parseable → canales extraídos con URL íntegra | No prueba que el medio reproduzca |
| Validación multimedia real | A-D8 | L5 con avance de media sobre bytes reales | No prueba compatibilidad de reproductor |
| Responsabilidad del usuario | A-D9 | Advertencia oficial + exportación regida solo por D5/L5 | No certifica titularidad ni licencias |

Ningún eje se cierra por inferencia de otro. Un resultado de un eje no se presenta como evidencia de otro.

**W3U.** El descubrimiento **puede reconocer y registrar** una referencia W3U como fuente candidata con
`unsupported_format`. Eso no la declara extraíble ni funcional: W3U es un **formato no soportado** con motivo
explícito (no hay especificación verificable ni adaptador implementado). No condiciona el cierre del
producto, no exige muestras ni documentación externa, y no se confunde con un catálogo JSON.

**Semántica de fuente no soportada y truncada (enmienda 2026-12-25, v0.5.1).** En `source.Result` existe el
estado propio `unsupported` (clase `unsupported`, código `w3u.unsupported` para W3U): no es un fallo de red
ni un canal muerto, se informa con aviso preciso y no suma a fuentes fallidas, no marca la corrida como
parcial y no bloquea `--strict-sources`. El truncamiento por `MaxBytes` se propaga como `truncated` incluso
cuando no se extrajo ningún canal (conservando el diagnóstico del parser si existe). El `rename` atómico es
el punto de commit de la publicación; los fallos posteriores (p. ej. manifiesto) son diagnósticos
post-commit y no convierten una publicación confirmada en fallo.

## 23. Plan de fases (estado vigente 2026-12-23; historia en Git)

- **Fase 0 (v1) — ratificada.** Entorno, D1–D8, arquitectura, trazabilidad, plan de pruebas.
- **Fase 0 ampliada — entregada** (`docs/fase-0-ampliada/`, estado histórico de diseño en esos documentos).
- **Fase 1 (v1) — aprobada por el propietario el 2026-12-13.** Contratos de validación; evidencia en §24.
- **Fase 1 bis — contratos de descubrimiento aprobados el 2026-12-14** (ver `docs/fase-1-bis/`).
- **Fases 2–3 (v1) — implementadas y probadas** como validador de fuentes aportadas.
- **Fases 2 bis y 4 — implementadas y validadas con corridas reales el 2026-12-15** (A-D1, A-D7 y A-D8;
  ver §22.2 y §31).
- **Registro autónomo de capacidades — implementado, verificado en corrida real el 2026-12-23 y publicado en
  `v0.5.0` el 2026-12-24** (ver §9.1 y `docs/operatividad/2026-12-23-registro-autonomo-capacidades.md`).
- **Fase 5 — cierre integral:** `-race` verificado en CI Linux y limitación local `android/arm64`
  documentada (`docs/operatividad/bloqueo-race-arm64.md`).
- **Correcciones forenses F-01–F-10 — implementadas, verificadas localmente y publicadas como
  `v0.5.1` el 2026-12-25:** integridad M3U, detección M3U, Xtream, métricas/dedup, límite de
  transporte, W3U, post-rename y truncamiento; N-04 cerrado en CI Linux (`go test -race`, run
  [51820480018](https://github.com/guigerdts/ScannerIPTV/actions/runs/51820480018) sobre `1bf9eb6`); evidencia en
  `docs/operatividad/2026-12-25-correcciones-forenses-f01-f10.md`.

## 24. Estado histórico de aprobación de Fase 1

**APROBACIÓN FORMAL DE FASE 1: DEMOSTRADA (2026-12-13).**

Evidencia primaria: el mensaje del propietario registrado por Engram el **2026-12-13 a las 21:21:27**, que
abre la Fase 2, declara literalmente: *"La Fase 1 está formalmente APROBADA por el usuario."* El mismo
mensaje autoriza implementar *"exactamente los contratos aprobados de `docs/fase-1/01-contratos.md`"*.

Cronología verificable:

| Hora (2026-12-13) | Hecho |
|---|---|
| 20:27 | D1–D8 ratificadas por el propietario (D5 invertida) |
| 20:39 | Fase 1 entregada: contratos, estados y reglas |
| 21:13 | Auditoría B1–B12 cerrada; estado documentado: "pendiente de aprobación" |
| 21:21 | El propietario declara la aprobación formal y autoriza abrir Fase 2 |

**Qué se aprobó:** `docs/fase-1/01-contratos.md`, `02-estados-y-advertencias.md` y
`03-reglas-de-funcionamiento.md` en revisión 2 (correcciones B1–B12), sobre D1–D8 ratificadas. La aprobación
fue **definitiva** para la Fase 1 v1. Las condiciones del mensaje (sin `git init`, sin tocar `SPEC.md`, sin
dependencias externas) son condiciones de ejecución de Fase 2, no condiciones suspensivas de la aprobación.

**Limitación de evidencia:** no existe un mensaje aislado del tipo "apruebo la Fase 1"; el acto de aprobación
consta en el mensaje que abre Fase 2. Se acepta como declaración expresa del propietario, con timestamp de
Engram. No se inventa una fecha distinta.

**Registros históricos conservados:** `docs/fase-1/01-contratos.md` y `README.md` decían "pendientes de
aprobación" porque reflejaban el estado de las 21:13, ocho minutos antes de la aprobación. No eran una
denegación; se conservan como historia y se anotan como desactualizados.

**No confundir:** esto es aprobación de **Fase 1 v1** (validación). Fase 1 bis (contratos de descubrimiento)
fue ratificada por el propietario el **2026-12-14** y su implementación (Fases 2 bis y 4) quedó validada por
corridas reales el 2026-12-15.

## 25. Qué NO debe ser el producto

- Reproductor IPTV; panel de curaduría manual; verificador HTTP presentado como multimedia.
- Parser que solo cambia nombre/extensión; generador de URLs no probadas; marcador automático por HTTP 200.
- Proyecto dependiente de cloud obligatorio; prototipo basado solo en mocks.
- Integración obligatoria dentro de otra aplicación IPTV.
- Herramienta que oculte errores, omita formatos o declare compatibilidad universal sin evidencia.
- Herramienta que eluda DRM, autenticación, CAPTCHA, geobloqueo o restricciones del proveedor.

## 26. Qué espera el usuario

El usuario ejecuta el scanner. El sistema **descubre** fuentes IPTV por sí mismo y entrega `ListaIPTV.m3u`
sin exigir una lista previa. Opcionalmente puede aportar fuentes para sembrar/corregir/ampliar.

El usuario recibe como resultado predeterminado un archivo `ListaIPTV.m3u` (o `.m3u8`/exportaciones
verificadas). No debe corregir el M3U, copiar URLs, elegir canales, interpretar códigos HTTP, resolver
errores técnicos ni reconstruir la lista.

## 27. Resolución de inconvenientes

Ante un problema: detener la parte afectada; reproducir; obtener evidencia ocultando secretos; identificar
causa raíz (sin cambios especulativos); evaluar impacto (arquitectura, compatibilidad, seguridad, datos);
aplicar la corrección mínima y sólida; añadir prueba de regresión; ejecutar pruebas afectadas y de regresión;
verificar que no degrada otras capacidades; documentar causa, solución y evidencia.

Un bloqueo externo real (proveedor caído, credenciales inválidas, restricción del entorno) se identifica como
tal; no se simula éxito ni se elimina la capacidad afectada en silencio. No se marca una fase completada con
defectos críticos o pruebas obligatorias fallidas.

## 28. Independencia del proyecto

Proyecto completamente independiente. No importa, reutiliza, modifica ni depende del código, base de datos,
componentes, configuración, build ni infraestructura de otra aplicación IPTV. La verificación del M3U es
propia (sintáctica, estructural y de integridad) y no depende de ningún reproductor concreto: importar la
lista en un reproductor externo es una comprobación opcional del operador, nunca una dependencia ni un
criterio de aceptación.

## 29. Dependencias externas (evaluación, no adopción)

- **Go stdlib / `net/http`:** base actual `[IMPLEMENTADO]`. Suficiente para transporte, no para HTML.
- **`golang.org/x/net/html`:** parser HTML5 con árbol de nodos (verificado vía Context7), tolerante a HTML
  malformado. Fue evaluado en Fase 0 y adoptado en Fase 1 bis/Fase 2 bis; está `[IMPLEMENTADO]` en
  `internal/discovery/extract.go` (junto con `golang.org/x/net/html/charset`).
- **APIs de búsqueda/repositorios:** evaluar disponibilidad, cuotas, autenticación, términos y sustituibilidad
  en Fase 0; no diseñar sobre un único proveedor.
- **`robots.txt` (RFC 9309):** política de acceso del crawler.
- Cualquier dependencia nueva exige justificación de versión, licencia, tamaño, mantenimiento y compatibilidad
  con Termux/PRoot antes de adoptarse.

## 30. Registro de decisiones

Las decisiones D1–D8 siguen vigentes salvo evaluación en contra. Su evaluación individual (CONSERVAR /
CONSERVAR CON AJUSTES / REVISAR EN FASE POSTERIOR / REEMPLAZAR) está en
`docs/fase-0-ampliada/10-evaluacion-d1-d8.md`. La evaluación D1–D8 **no** autoriza a reescribir el código
existente ni a cambiar D5 por conveniencia.

## 31. Estado de implementación (resumen honesto)

| Capacidad | Estado |
|---|---|
| Validación multimedia L0–L5 | `[IMPLEMENTADO]` (local) |
| Parsers M3U/HLS/DASH/XMLTV/Xtream | `[IMPLEMENTADO]` |
| Transporte, SSRF, límites | `[IMPLEMENTADO]` |
| Clasificación 9 estados + D5 | `[IMPLEMENTADO]` |
| Deduplicación de canales | `[IMPLEMENTADO]` |
| Publicación atómica + journal redactado | `[IMPLEMENTADO]` |
| Descubrimiento autónomo (proveedores, crawler, frontier) | `[IMPLEMENTADO Y VALIDADO]` (corridas reales 2026-12-15; registro autónomo de capacidades verificado 2026-12-23 y publicado en v0.5.0) |
| Registro de capacidades y disponibilidad de proveedores | `[IMPLEMENTADO]`: registro como única fuente del universo, seis adaptadores, taxonomía de disponibilidad, requisitos exactos, ocho métricas, deduplicación de índice por URL y evidencia real 2026-12-23 |
| Extracción de enlaces HTML | `[IMPLEMENTADO]` |
| Procedencia de descubrimiento | `[IMPLEMENTADO]` (redactada, D6) |
| Deduplicación de fuentes | `[IMPLEMENTADO]` |
| W3U | `[NO SOPORTADO]` (formato no soportado con motivo explícito; no bloquea) |
| A5 (URLs remotas y Xtream; otros portales solo con soporte verificado) | `[IMPLEMENTADO]` en local con servidores de prueba propios; la ejecución contra fuentes externas autorizadas queda a cargo del operador y no exige reproductor externo |
| Descubrimiento, extracción y validación reales (A-D1/A-D7/A-D8) | `[VERIFICADO]` (informe 2026-12-15: A-D1, A-D7, A-D8) |
| Índice SQLite reconstruible (`storage.*`, `catalog`) | `[IMPLEMENTADO]` (modernc.org/sqlite, migraciones, import idempotente, D6 Opción B) |
| Health Monitor por lotes (`health.*`, `health`) | `[IMPLEMENTADO]` (estado propio, sin daemon, sin cambio de `contract.State`) |
| EPG/XMLTV persistente (`epg.*`, `epg`) | `[IMPLEMENTADO]` (programas en flujo, coincidencia conservadora, retención) |
| Exportación desde catálogo (`export --from-catalog`) | `[IMPLEMENTADO]` (D5 intacto, filtros opt-in, manifiesto redactado, publicación atómica) |
| Correcciones forenses F-01–F-10 (v0.5.1) | `[IMPLEMENTADO]` (M3U saneado/verificado estricto, detección M3U, Xtream con `url.Values`, métricas de índice/dedup, `MaxBytes` en transporte, `StateUnsupported`, post-rename, truncamiento sin canales) |

## 32. Instrucción final para OpenCode

Lee este documento completo antes de actuar. Inspecciona repositorio y entorno. No empieces escribiendo
código de forma impulsiva. Presenta primero diagnóstico, riesgos, decisiones técnicas y un plan trazable.
Después implementa por fases, con pruebas y evidencia. Resuelve los inconvenientes en su causa raíz antes de
avanzar. No reduzcas el alcance, no inventes resultados y no marques como terminado algo que no haya sido
probado.

**Prioridad absoluta:** entregar una lista final funcional en un formato estándar compatible, con M3U
extendido UTF-8 como salida predeterminada. Todo lo demás existe para garantizar ese resultado — y, en la
versión 2, para que el propio sistema **encuentre** las fuentes que ese resultado necesita.
