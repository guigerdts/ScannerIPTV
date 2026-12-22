# 03 — Contrato del crawler

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** No existe crawler. No se ha medido ningún
rendimiento de crawl. Los valores numéricos de §3 son **propuestas**, no resultados.

## 1. Responsabilidad

Transformar candidatos (referencias de proveedores) en documentos acotados y validados, respetando
política de acceso, presupuesto y determinismo. **No** extrae canales, **no** valida media, **no** exporta.

Entrada: `Candidate` (de un proveedor) + `CrawlTask` (de la frontier). Salida: `CrawlResult{Document, Reason,
Quota, State}`.

Cada descarga es una transición de la máquina **G** (`CrawlState`, `01-dominio.md` §4.G). El crawler
ejecuta transiciones; no inventa estados.

## 2. PR-08 — Normalización de URL canónica e IDN: **RESUELTO**

### 2.1 Clave canónica

La clave de dedupe de una fuente es:

```
canonical = scheme://host[:port]/path?query
```

- `scheme`: en minúsculas, solo `http` o `https`.
- `host`: en minúsculas; **IDN convertido a punycode ASCII** (§2.2); sin punto final.
- `port`: omitido si es el default del esquema (`80`/`443`); presente si es no-default, tal cual.
- `path`: **byte a byte**, sin decodificar, sin colapsar segmentos, sin quitar `/` final más allá de lo que
  la resolución RFC 3986 del paso relativo exija.
- `query`: **byte a byte**, sin reordenar ni re-codificar.
- `fragment`: **eliminado** de la clave (nunca se envía al servidor). La URL **raw** lo conserva.

Esta clave está congelada por `F0A/04:92-93` y no se reinterpreta. La URL **raw** se preserva siempre por
separado (I1 de Fase 1 v1): la canonicalización solo produce la clave de dedupe, nunca sustituye al dato.

### 2.2 Decisión IDN

Se adopta **`golang.org/x/net/idna`** con `idna.Lookup.ToASCII(host)` (IDNA2008 + UTS46, mapeo de lookup).

Justificación:

| Criterio | Evidencia |
|---|---|
| Módulo | `golang.org/x/net` — **el mismo módulo ya adoptado** para `html` y `charset`; no añade familia nueva |
| Licencia | BSD-3-Clause (heredada del módulo) |
| CGO | Paquete Go puro |
| Efecto | Un único host canónico (punycode ASCII) para todos los proveedores del mundo |

Alternativa rechazada: **rechazar todo host no-ASCII**. Se rechaza porque obligaría a cada proveedor a
normalizar antes de entregar, y un proveedor que devolviera un IDN crudo sería descartado como inválido
aunque la URL fuese perfectamente válida.

Regla de error: `idna.ToASCII` que falla ⇒ `scheme_not_allowed` **no** aplica; se usa el código propio
`reason=unreachable` con evidencia `url.idn_invalid`, y el candidato se rechaza en la máquina A. No aborta
el run.

Consecuencia de dependencias: el módulo `golang.org/x/net` cubre `html`, `charset` **e** `idna`. Son tres
paquetes, un módulo, una entrada en `go.mod`. Ninguna se añade a `go.mod` en esta fase.

## 3. Presupuestos (propuestas a ratificar, nunca mediciones)

| Límite | Default propuesto | Clave de configuración |
|---|---|---|
| Profundidad máxima | 3 | `discovery.max_depth` |
| Documentos por corrida | 500 | `discovery.max_documents` |
| Documentos por proveedor | 200 | `discovery.max_documents_per_provider` |
| Documentos por dominio | 50 | `discovery.max_documents_per_domain` |
| Hosts distintos por corrida | 100 | `discovery.max_hosts` |
| Concurrencia global | 8 | `discovery.concurrency` |
| Concurrencia por host | 2 | `discovery.per_host` |
| Timeout por solicitud | 10 s | `discovery.request_timeout` |
| Inactividad máxima entre latidos (watchdog) | 30 s | `discovery.stall_timeout` (`0` = 30s; rango `20ms–5m`; latido = `stall_timeout/4`, tope 200ms) |
| Tiempo por proveedor | 300 s | `discovery.provider_timeout` |
| Tiempo por corrida | 30 min | `discovery.run_timeout` |
| Tamaño máximo de documento (descomprimido) | 10 MiB | `discovery.max_document_bytes` |
| Tamaño máximo de red/comprimido | 10 MiB | `discovery.max_wire_bytes` |
| Nodos máximos del parser | 100000 | `discovery.max_parser_nodes` |
| Referencias por documento | 500 | `discovery.max_references` |
| Redirecciones máximas | 5 | `discovery.max_redirects` |
| Reintentos | 3 | `discovery.retry_max_attempts` |
| Backoff | 1 s × 2ⁿ ± 20 %, tope 30 s | `discovery.retry_backoff` |
| Caché `robots.txt` | 1 h | `discovery.robots_cache_ttl` |

**Declaración explícita de estado.** `F0A/04:60` dice: «Ningún valor de esta tabla es un resultado de
rendimiento demostrado para el crawler.» La única medición real del entorno es: 8 núcleos, un ffprobe
cuesta ~240 ms y ~30 MB, y 8× paralelismo rindió 1,85× (`F0A/04:60-63`). El valor `concurrency=8` es un
punto de partida, no una medición de crawl: se ratifica en Fase 1 bis y se ajusta solo con medición de
F2 bis. Ningún documento de Fase 1 bis afirma un benchmark del crawler.

La **semántica** de reintentos no se define aquí: qué errores son transitorios, cómo se tratan `429`/cuotas,
el tope y la regla de «una sola capa reintenta» están en `02` §4.1. Esta tabla solo fija los valores por
defecto (`retry_max_attempts`, `retry_backoff`).

## 4. Política de acceso

### 4.1 robots.txt — **incondicional**

Se consulta `robots.txt` por origen antes de rastrear **cualquier** ruta (RFC 9309, `F0A/04:67`), se
cachea por origen con TTL, y se parsea con un lector de texto simple y acotado (`User-agent`, `Allow`,
`Disallow`, `Crawl-delay`), **sin** `x/net/html` (`F0A/05:93-94`).

**Resolución de la contradicción `respect_robots` configurable.** `F0A/12:113` proponía un bool
`discovery.respect_robots` que podía valer `false` con advertencia, lo que contradice la regla
incondicional. Se resuelve así: **no existe la clave `respect_robots`.** Respetar `robots.txt` es una
propiedad del contrato, no una opción. Un operador que necesite rastrear un sitio que prohíbe el crawl en
sus términos **desactiva el proveedor**, no el respeto de robots (`F0A/04:71-72`).

`robots.txt` **no** sustituye los términos de servicio: si el sitio lo prohíbe, el proveedor se desactiva.
Los proveedores que son APIs se rigen por sus términos y cuotas, no por `robots.txt` (`F0A/04:75`).

`robots.txt` es consulta de **texto**, no de HTML; su parseo no requiere ni usa el parser de documentos.

### 4.2 Esquemas y destinos

- Solo `http`/`https`. Cualquier otro esquema: rechazo en A con `scheme_not_allowed`.
- Rangos privados/loopback/link-local/especiales IPv4 e IPv6 bloqueados; `169.254.169.254` y equivalentes
  IPv6 bloqueados (`F0A/11:31-36`).
- Resolver DNS y conectar **al destino validado**; no aceptar un segundo DNS no verificado. La resolución
  y la conexión usan la misma dirección verificada (pin), nunca una resolución separada para el dial.
- `userinfo` se rechaza cuando no se puede asegurar que las credenciales fueron autorizadas.
- **Pin DNS (criterio verificable, C-12).** La dirección IP que se valida contra la política de rangos/SSRF
  es **exactamente** la que se usa para el dial. Se resuelve una vez a una lista, se elige una IP, se valida
  esa IP y el dial se hace a **esa misma IP fijada** (por ejemplo `DialContext` con
  `net.JoinHostPort(ip, port)`, conservando el `Host` original para SNI/TLS). Nunca se resuelve de nuevo para
  conectar. Si la resolución devuelve otra IP entre validación y conexión, se aborta con
  `unreachable`/`connect`; no se reintenta con otra IP sin revalidarla.
- **Pin por salto.** Se revalida **cada** salto de redirección y cada recurso secundario de manifiesto: cada
  URL nueva re-resuelve, re-valida su IP y vuelve a fijarla. El pin es por petición, no por run.
- La prueba de aceptación debe **observar la IP efectivamente conectada** (servidor local que registra
  `RemoteAddr`, o `DialContext` instrumentado), no limitarse a comprobar que se invocó el guard.

La implementación reutiliza `urlutil.Guard.Check` (`internal/urlutil/urlutil.go`) y
`transport.Fetcher.Get`/`ReadLimited` (`internal/transport/transport.go`) como base — pero el crawler de
documentos **no** es una llamada nueva al validador: es una capa propia que reutiliza el guard. Ver §7.

### 4.3 Redirecciones

- Máximo `discovery.max_redirects` (5). Al exceder: `reason=unreachable`, `ErrorClass=http_status`.
- Cada salto revalida esquema, host y destino (§4.2). Un salto a un origen distinto **no** hereda
  cabeceras arbitrarias: se aplica la misma regla de cabeceras que el validador (`07-integracion` §8).
- La URL **efectiva tras redirecciones** es la base para resolver relativas del documento (`04-extractor`
  §5.1).

### 4.4 Cabeceras

Allowlist mínima (`User-Agent`, `Accept`, `Accept-Language`). Al cambiar de origen se descartan
`Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `Referer` y toda cabecera custom
(`F0A/11:17`). Las cabeceras declaradas por un manifiesto remoto **no** se confían entre orígenes
(`F0A/04:101`). La prueba de aceptación exige observar las cabeceras efectivamente recibidas en dos
orígenes locales, no solo que un *sanitizer* fue invocado.

## 5. Límites de contenido

- `Content-Type` permitido: lista cerrada (texto, playlists, manifiestos, HTML, XML, TS). No permitido ⇒
  `content_type_not_allowed` (rechazo, no error de run).
- La detección de formato es por **contenido y estructura**, con `Content-Type` y extensión como pistas
  (`04-extractor` §4).

### 5.1 Cuatro medidas de bytes con límites independientes (C-07)

Un mismo documento consume cuatro recursos distintos. Se miden y acotan por separado; confundirlos permite
una bomba de descompresión que pasa el control de tamaño.

| Medida | Qué cuenta | Límite | Dónde se aplica |
|---|---|---|---|
| **Bytes de red** (*wire*) | bytes leídos del socket (incluye *chunked* y payload TLS) | `discovery.max_wire_bytes` | `io.LimitReader` sobre el body HTTP |
| **Bytes comprimidos** | bytes del cuerpo comprimido (`gzip`/`deflate`/`br`) tal cual llegan | `discovery.max_wire_bytes` | antes de descomprimir |
| **Bytes descomprimidos** | bytes tras descompresión (factor de expansión) | `discovery.max_document_bytes` (techo de expansión) | `io.LimitReader` sobre el reader descomprimido |
| **Memoria del parser** | estructura en memoria (DOM/AST/árbol M3U) | `discovery.max_parser_nodes` (`04` §2.1 profundidad 512 + nodos) | contador del parser |

Reglas:

1. Cada lectura **descomprimida** se acota de forma independiente; nunca se confía en `Content-Length` ni en
   el `Content-Encoding` declarado (pueden faltar o mentir). El formato de compresión se detecta por contenido.
2. Si la expansión supera el techo, se corta y se registra `size_exceeded` con marca de truncamiento; el
   documento puede seguir procesándose solo hasta el límite, nunca completo.
3. El parser **nunca** recibe más bytes descomprimidos que el techo; su propio contador de nodos evita que una
   estructura profunda agote memoria aunque los bytes estén dentro del límite.
4. Los límites de las cuatro medidas son configurables y documentados (`03` §3, `08` §1.4); sus defaults no
   son mediciones.

## 6. Ciclos y duplicados

- **Ciclo de URL**: una URL canónica ya vista en el run no genera nuevo `task_id`; se registra
  `reason=cycle_url` y el candidato queda `discovered` sin reencolar.
- **Ciclo de contenido**: dos URLs distintas con el mismo `sha256(body)` se detectan por huella de
  contenido; el segundo documento se registra con `reason=cycle_content` y **no** se reprocesa. La
  detección de contenido ocurre **después** de descargar (requiere el cuerpo); la de URL es previa al
  fetch.
- Duplicado entre proveedores: ver `02-proveedores` §3.3.

## 7. Relación con el validador y el transporte

El crawler de descubrimiento **no** reutiliza `app.Run` ni `source.Load`: esos son la superficie de
**validación de canales**. El crawler tiene su propio ciclo G (frontier, leases, reintentos). Lo que sí
reutiliza:

| Componente | Reutilización |
|---|---|
| `urlutil.CheckScheme`, `urlutil.Guard.Check` | Validación de esquema/SSRF |
| `urlutil.Resolve`, `urlutil.Origin` | Resolución de relativas y origen |
| `transport` (lectura acotada) | Patrón `ReadLimited`, no la instancia del validador |
| `contract.Fingerprint` | Huella de URL/body |

Si `transport.Fetcher` no expone la primitiva pin-DNS necesaria, F2 bis la añade al paquete
`transport` como función compartida **sin cambiar** su comportamiento actual hacia el validador. Ese
cambio de `transport` será aditivo y cubierto por prueba de no-regresión de `app.Run`.

## 8. Determinismo

- Orden de procesamiento por `task_id`; reordenar es cambio de contrato.
- Sin iteración de mapas en la ruta de decisión.
- Semilla de jitter de backoff registrada en `run.json` (ver `05-frontier-persistencia` §5).
- Marca de tiempo desde un `Clock` inyectable; nunca `time.Now()` directo en lógica de estado.

## 9. Pruebas contractuales (Niveles 1–3)

| ID | Caso | Esperado |
|---|---|---|
| T-CRW-01 | URL con query en orden no estándar | Clave canónica con query byte a byte |
| T-CRW-02 | Host `EXAMPLE.COM` y `example.com` | Misma clave |
| T-CRW-03 | Host IDN no-ASCII | Punycode ASCII estable |
| T-CRW-04 | `robots.txt` prohíbe la ruta | No se descarga; `robots_disallowed` |
| T-CRW-05 | Redirección a IP privada | Bloqueada en el salto; `unreachable` |
| T-CRW-06 | Redirección a otro origen con `Authorization` | Cabecera eliminada en el salto |
| T-CRW-07 | Documento de 12 MiB | `size_exceeded`, no se lee entero |
| T-CRW-08 | `Content-Type` no permitido | `content_type_not_allowed` |
| T-CRW-09 | Misma URL dos veces | Un solo `task_id`; segundo `cycle_url` |
| T-CRW-10 | Dos URLs, mismo body | Segundo `cycle_content` |
| T-CRW-11 | 6 redirecciones | `unreachable` al superar 5 |
| T-CRW-12 | Servidor lento | `timeout` tras `request_timeout`, reintento con backoff |
| T-CRW-13 | Cortex `ctx` cancelado | `cancelled`; estado coherente |
| T-CRW-14 | Cuerpo gzip bomb / deflate bomb | Los bytes **descomprimidos** nunca exceden el techo; el parser recibe ≤ techo; `size_exceeded` con truncamiento |
| T-CRW-15 | Pin DNS observado | La IP efectivamente conectada (`RemoteAddr`/`DialContext` instrumentado) **es** la IP validada; si el DNS cambia entre validación y dial, se aborta |
| T-CRW-16 | Redirección a otro host | Cada salto re-resuelve, re-valida su IP y la fija; se observa el destino efectivo del salto, no solo que el guard fue invocado |
