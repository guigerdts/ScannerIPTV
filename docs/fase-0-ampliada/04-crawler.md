# 04 — Crawler controlado y política de acceso

**Estado: DISEÑADO / NO IMPLEMENTADO.** No existe crawler. Los límites numéricos son propuestas
conservadoras a ratificar en Fase 1 bis; no son constantes ocultas.

## 1. Responsabilidad

Descargar documentos y entregarlos al extractor, respetando presupuestos, política de acceso y seguridad.
El crawler **no** extrae enlaces, **no** valida canales y **no** decide exportación.

## 2. Máquina de estados de una tarea de crawl

| Estado | Significado | Transiciones |
|---|---|---|
| `pending` | Encolada, sin tomar | `leased`, `skipped`, `budget_exhausted` |
| `leased` | Tomada por un worker con TTL | `fetching`, `pending` (lease vencido) |
| `fetching` | Solicitud en curso | `fetched`, `retry_wait`, `permanent_failure` |
| `fetched` | Documento obtenido y acotado | `extracting` |
| `extracting` | Extractor en curso | `done`, `retry_wait` (error transitorio) |
| `retry_wait` | Espera backoff | `pending` |
| `done` | Procesada | — |
| `skipped` | No se sigue por política | — |
| `permanent_failure` | Error no reintentable | — |
| `budget_exhausted` | Corte por presupuesto | — |

Estos tokens son de **diseño** y no reutilizan los nueve estados de canal. Deben declararse como enum en
Fase 1 bis (la ausencia de enum de estados de fuente fue un hallazgo de la auditoría previa).

## 3. Cola y priorización

- Cola en memoria alimentada por la frontier persistente (§`07`).
- Prioridad = profundidad ascendente, luego puntuación heurística, luego hash estable (determinismo).
- Una tarea solo se encola si pasa dedupe y presupuesto.
- No hay promesas de orden de finalización; sí de orden de admisión determinista.

## 4. Límites (propuesta conservadora)

| Límite | Default propuesto | Motivo |
|---|---|---|
| Profundidad máxima | 3 | Evita cadenas infinitas de referencias |
| Documentos por corrida | 500 | Techo de coste |
| Documentos por proveedor | 200 | Evita monopolio de un proveedor |
| Documentos por dominio | 50 | Cortesía y contención |
| Hosts distintos por corrida | 100 | Evita dispersión incontrolada |
| Concurrencia global | 8 | Propuesto; el entorno reporta 8 núcleos, pero el valor no está validado para crawl |
| Concurrencia por host | 2 | Propuesto por cortesía; no medido |
| Timeout por solicitud | 10 s | Evita cuelgues |
| Tiempo por proveedor | 300 s | Acota corrida |
| Tiempo por corrida | 30 min | Cancelación predecible |
| Tamaño máximo de documento | 10 MiB | Contención de memoria |
| Referencias por documento | 500 | Evita explosión |
| Redirecciones máximas | 5 | Evita bucles; cada salto revalidado |
| Reintentos | 3 | Transitorios solamente |
| Backoff | 1 s × 2ⁿ ± 20 % jitter, tope 30 s | Evita sincronización |
| Caché de `robots.txt` | 1 h | Evita refetch constante |

Todos configurables y con default documentado. El entorno objetivo (8 núcleos, ~7.4 GB con swap, `/` al
97 %) obliga a que estos límites existan desde el diseño, no a que estos números sean los definitivos.

**Ningún valor de esta tabla es un resultado de rendimiento demostrado para el crawler.** Son defaults
propuestos, sujetos a ratificación en Fase 1 bis y a medición durante Fase 2 bis/F4 bis. El único dato medido
es el hardware (8 núcleos); no se extrapola a throughput de crawl, porque 8× paralelismo rindió 1,85× en
ffprobe y el crawler tiene otro perfil de carga.

## 5. `robots.txt` y política de acceso

- Se consulta `robots.txt` por origen antes de rastrear rutas (RFC 9309).
- Se respeta `Disallow`, `Allow` y `Crawl-delay` cuando aplica; el `Crawl-delay` se capea por el límite de
  concurrencia.
- Se identifica un `User-Agent` propio y honesto.
- **`robots.txt` no sustituye los términos de servicio**: si el sitio prohíbe crawl en sus términos, el
  proveedor se desactiva.
- No se evade CAPTCHA, autenticación, geobloqueo ni rate-limit. Un recurso protegido se registra como no
  accesible, no se fuerza.
- Los proveedores que son APIs se rigen por sus términos y cuotas, no por `robots.txt`.

## 6. Normalización de URLs y deduplicación

Regla de oro: **normalizar para comparar, nunca para destruir funcionalidad**.

| Transformación | ¿Se aplica? |
|---|---|
| Minúsculas en esquema y host | Sí |
| Puerto por defecto eliminado | Sí |
| Fragmento eliminado | Sí (no se envía al servidor) |
| Ruta normalizada (`..`, `.`) | Sí, con `net/url` |
| Orden de parámetros reescrito | **No** (puede importar) |
| Parámetros de tracking eliminados | Solo lista explícita y auditada; nunca parámetros IPTV |
| Credenciales embebidas | Se conservan para operar; se redactan al registrar |
| IDN | Requiere `x/net/idna` si se acepta; a decidir en Fase 1 bis |

Clave canónica = esquema + host + puerto + ruta + query **byte a byte** (tras las transformaciones
seguras). Huella de contenido = SHA-256 del cuerpo, para detectar el mismo documento en URLs distintas.

## 7. Redirecciones y cabeceras

- Máximo 5 saltos; cada destino se revalida contra SSRF.
- Cambio de origen ⇒ se eliminan `Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `Referer` y
  cabeceras personalizadas; solo se conserva la allowlist mínima (regla ya implementada y probada en la
  capa de transporte existente).
- Cabeceras declaradas por un manifiesto remoto **no** se confían entre orígenes.

## 8. Tipos de contenido y tamaños

- Se aceptan documentos textuales (HTML, texto, M3U/M3U8, JSON, XML, MPD) y se tratan como datos, nunca como
  código.
- Tipo declarado es una pista; se verifica por contenido (§`02` §5).
- Se corta la lectura al superar el tamaño máximo, incluso si `Content-Length` miente.
- Compresión: se limita el tamaño **descomprimido**; una bomba de descompresión se aborta.

## 9. Cancelación, reintentos y errores

- `SIGINT`/`SIGTERM` cancelan la corrida; las tareas en curso vuelven a `pending` al vencer el lease.
- Solo se reintentan errores transitorios (timeout, 5xx, conexión). 4xx permanentes no se reintentan.
- Cada error se registra con causa y se refleja en cobertura.
- Una URL defectuosa no se procesa indefinidamente: tras `retries` pasa a `permanent_failure`.

## 10. Persistencia y reanudación

- La frontier es la fuente de verdad del progreso (§`07`).
- Al reanudar se reconstruye el conjunto abierto desde el log y se reencolan leases vencidos.
- El presupuesto consumido se conserva: reanudar no "regala" un presupuesto nuevo.

## 11. Determinismo

Misma configuración, misma semilla y mismo estado inicial ⇒ misma secuencia de admisión y mismo conjunto de
decisiones. El orden de finalización puede variar por red; el resultado lógico no.

## 12. Criterios de aceptación asociados

| Requisito | Verificación |
|---|---|
| RF-D03 Profundidad y presupuesto | P: se detiene y registra motivo |
| RF-D04 Ciclos y dedupe | P: URL repetida no se reprocesa |
| RF-D05 `robots.txt` y acceso | P con servidor local + R de política |
| RF-D07 Frontier/reanudación | P: matar y reanudar sin reprocesar |
| RNF-02 Recursos acotados | P: memoria/disco bajo límites |
| RNF-07 Cancelación segura | P: señal sin estado ambiguo |

Los mocks locales prueban mecánica; la aceptación de descubrimiento real exige evidencia `E`.
