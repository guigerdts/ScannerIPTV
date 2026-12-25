# 02 — Contrato de proveedores de descubrimiento

**FASE 1 BIS — CONTRATO IMPLEMENTADO.** El contrato de proveedores está implementado en
`internal/discovery/` y ejecutado por `iptvscan discover`. El estado operativo de cada mecanismo se
declara solo con evidencia real (§5.3). Los apartados de diseño se conservan como contrato normativo; las
precisiones de implementación están marcadas.

## 1. Forma del contrato

Capacidades como interfaces pequeñas y componibles: un proveedor implementa solo lo que posee.

```go
type Provider interface {
    ID() ProviderID
    Capabilities() CapabilitySet        // bitset cerrado
    Status() ProviderStatus             // enabled|disabled|degraded|unavailable
    Close() error
}

type Searcher interface {
    Search(ctx context.Context, q Query, page Page) (ResultPage, error)
}
type RepositorySearcher interface {
    SearchRepositories(ctx context.Context, q Query, page Page) (ResultPage, error)
}
type DirectorySearcher interface {
    SearchDirectory(ctx context.Context, q Query, page Page) (ResultPage, error)
}
type DocumentSearcher interface {
    SearchDocuments(ctx context.Context, q Query, page Page) (ResultPage, error)
}
type PublicIndexSearcher interface {
    SearchPublicIndex(ctx context.Context, q Query, page Page) (ResultPage, error)
}
```

`Provider` es obligatorio. Las cinco capacidades son opcionales. Un proveedor que no implementa
`Searcher` **no** es inválido: es un proveedor de directorio o de repositorio.

### 1.1 Tipos de valor

```go
type ProviderID string                     // estable, declarado en configuración
type ProviderStatus string                 // enabled|disabled|degraded|unavailable
type CapabilitySet uint8                   // bits: search|repository|directory|document|public_index

type Query struct {
    ID         QueryID        // consulta efectiva canónica, `01` §4.0 (prefijo q1)
    Text       string         // consulta; puede ser vacía en proveedores de directorio
    Params     map[string]string // schema por proveedor, declarado
    MaxResults int
    Budget     QueryBudget    // páginas y bytes
}

type Page struct { Cursor string; Number int }   // `pagination: none|page|cursor`

type ResultPage struct {
    Candidates []Candidate    // orden estable
    Next       *Page          // nil = fin
    Partial    bool           // true si el proveedor truncó
    Quota      QuotaState
}

type Candidate struct {
    URL       string          // byte a byte, sin normalizar
    Title     string          // opcional, informativo
    Snippet   string          // opcional, informativo
    KindHint  ContentKind     // pista, nunca decisión
    Provider  ProviderID
    QueryID   QueryID
    Rank      int             // índice dentro de la página, para determinismo
}
```

`ResultPage` **no** contiene canales. Un proveedor entrega referencias, nunca canales ni estados.

## 2. Campos obligatorios de la configuración de proveedor

Fase 0 dejó seis campos con nombre pero sin tipo (`F0A/03:60-72`). Quedan fijados:

| Campo | Tipo | Regla |
|---|---|---|
| `type` | enum `search\|repository\|api\|directory\|file\|reference` | Declara el mecanismo, no la capacidad |
| `pagination` | enum `none\|page\|cursor` | Determina la forma de `Page` |
| `auth` | enum `none\|env-var\|token-file` | **Nunca** credencial en claro en configuración |
| `error_policy` | enum `abort-provider\|continue\|retry` | `retry` solo para errores transitorios |
| `status` | enum `enabled\|disabled\|degraded\|unavailable` | `degraded` ⇒ se usa con presupuesto reducido |
| `capabilities` | `CapabilitySet` | Debe coincidir con las interfaces implementadas |
| `query_params` | esquema declarado por proveedor | Claves cerradas; desconocida ⇒ error de configuración |
| `backoff` | `{base, factor, jitter, cap}` | Default 1 s, 2, ±20 %, 30 s |
| `provenance_fields` | subconjunto de `{provider_id,query_id,url_raw,rank,page}` | Lo mínimo para reconstruir la cadena |

### 2.1 Cuatro ejes de estado de un proveedor (nunca se fusionan)

Un proveedor tiene **cuatro ejes independientes**. Un valor de un eje no implica otro.

| Eje | Enum | Pregunta que responde | Dónde vive |
|---|---|---|---|
| **Registro** | `registered` \| `absent` | ¿Está registrado en el registro de capacidades y listo para instanciarse en este run? | registro (`internal/discovery/registry.go`) |
| **Disponibilidad** | `ready` \| `ready_with_configuration` \| `configuration_required` \| `credentials_required` \| `temporarily_unavailable` \| `unsupported` | ¿Puede operar en este run y, si no, qué requisito falta? | `Availability()` / `RequirementReporter` del proveedor |
| **Operativo (runtime)** | `ProviderStatus` = `enabled` \| `disabled` \| `degraded` \| `unavailable` | ¿Puede emitir consultas **en este run**? | estado del run |
| **Capacidad** | `CapabilitySet` (bitset) | ¿Qué interfaces implementa **de hecho**? | registro, contrastado con la implementación |

**Precisión de implementación (v0.5.0):** el registro es la autoridad del universo de proveedores
(`BuildAll` enumera todo adaptador registrado). `discovery.providers` ya no contiene una lista fija de
proveedores por defecto: vacío significa «todos los registrados» y una lista explícita solo acota la
selección. `AvailabilityState` es la taxonomía de disponibilidad declarada; solo `ready` y
`ready_with_configuration` son operativos (`Operational()`). Un proveedor no operativo permanece visible en
el inventario del run (`RunReport.Providers`) con sus requisitos exactos y sin consultas. Un requisito
satisfecho se sigue reportando (p. ej. `webindex` con `discovery.web_indexes` declarado queda
`ready_with_configuration`).

**`candidate` no es un estado de ningún eje.** Era un uso coloquial de Fase 0. Un proveedor con contrato pero
sin código está `absent` en el eje de registro (no se instancia) y su **madurez** se declara aparte:

| Madurez (documental) | Significado |
|---|---|
| `specified` | Existe contrato escrito; **no** existe código |
| `implemented` | Existe código con pruebas de Nivel 1–4 |
| `operational` | Implementado **y** probado con una fuente real autorizada (Nivel 5) |

La madurez no se deriva de `ProviderStatus`: un proveedor `implemented` puede estar `disabled` por
configuración y seguir siendo `implemented`. Declarar `operational` exige evidencia de Nivel 5 (A-D1).

## 3. Aislamiento entre proveedores

Reglas obligatorias (derivadas de `F0A/03:86-96` y de §7.1 de la orden):

1. **Fallo aislado.** Un proveedor que falla se marca `degraded` y el run continúa. No se propaga su error
   al resultado global salvo que **todos** fallen.
2. **Cuota agotada no reintenta.** `QuotaState.Exhausted` ⇒ no se emite otra consulta a ese proveedor en
   ese run; no hay bucle de reintentos. `ErrorClass=limit`, `Retryable=false`.
3. **Duplicado no duplica trabajo.** Un candidato con la misma huella canónica que otro ya admitido se
   registra como duplicado en procedencia y no genera `task_id` nuevo.
4. **Parciales se conservan.** Si `Partial=true`, los candidatos de la página se admiten y se registra
   `ProvenanceRecord.verdict=kept` con `reason=other` y evidencia `provider.partial`.
5. **Determinismo.** El orden de candidatos dentro de un run es `(provider_id, query_id, page, rank)`.
   Nunca se itera un mapa.

## 4. Errores tipados

Se reutiliza `contract.ErrorClass` (`fase-1/01:405-417`). Mapeo obligatorio:

| Situación del proveedor | Clase | Reintentable |
|---|---|---|
| DNS/connect/TLS/timeout | `dns`/`connect`/`tls`/`timeout` | Sí, con backoff |
| 401/403 | `auth` | No |
| 429 | `limit` | No antes del reset; ver §4.1.3 |
| 5xx | `http_status` | Sí, con backoff y tope |
| Respuesta no interpretable | `format` | No |
| Capacidad no soportada | `unsupported` | No |
| Página repetida (paginación circular) | `limit` | No; se corta y se registra `partial` |

### 4.1 Política de reintentos única (crawler y proveedores)

Una sola política gobierna **ambas** capas. Configuración: `discovery.retry_max_attempts` y
`discovery.retry_backoff` (`08` §1.4). `MaxAttempts` **incluye** el primer intento.

1. **Capa única.** El reintento lo ejecuta la capa que hizo la solicitud: el crawler reintenta su fetch; el
   proveedor reintenta su HTTP de búsqueda. El orquestador **nunca** reintenta una operación que su capa ya
   reintentó: se evita el doble reintento y el trabajo duplicado.
2. **Transitorios reintentables.** `dns`, `connect`, `tls`, `timeout`, `5xx` y corte de red a mitad de
   cuerpo. Se reintentan con backoff hasta `MaxAttempts`.
3. **429 y cuotas.** Un `429` respeta `Retry-After` (o `X-RateLimit-Reset` del proveedor) y **no** se
   reintenta antes del reset. Si `QuotaState.Exhausted` es verdadero, **no** se emite ninguna consulta nueva
   —ni reintento— a ese proveedor en ese run; el proveedor pasa a `degraded` y el run continúa. Un `429` de
   un origen del crawler se trata igual: se espera al reset (si cabe en el presupuesto) o se corta con
   `limit`.
4. **No reintentables.** `auth` (401/403), `format`, `unsupported`, `limit` duro (tamaño/presupuesto),
   `cancelled`, y `400`/`404`/`410`.
5. **Tope y ausencia de bucle.** Al agotar `MaxAttempts`, el resultado es terminal: `permanent_failure` en G
   para el crawler; error devuelto para el proveedor. Nunca hay bucle infinito ni reintento indefinido.
6. **Backoff.** `Base·Factorⁿ` con jitter `±Jitter` y tope `Cap`; la semilla del jitter se registra en
   `run.json` (`05` §5) para reproducibilidad.
7. **Idempotencia del reintento.** Reintentar la misma `task_id`/`query_id` **no** crea trabajo nuevo;
   reutiliza la identidad (§4.0 de `01`).

## 5. PR-04 — Proveedores concretos: estado honesto

**Estado vigente (v0.5.0, publicado 2026-12-24):** el registro de capacidades contiene seis adaptadores
implementados. Al iniciar un run, todos se descubren, se evalúa su disponibilidad y se inicializan y
ejecutan los operativos. Los no operativos quedan en el inventario con el requisito exacto que falta.

| Adaptador | Capacidades | Disponibilidad sin configuración | Requisito exacto | Evidencia real |
|---|---|---|---|---|
| `github` | `repository` | `ready` | — | Sí (`IPTVSCAN_REAL_NETWORK=1`, 2026-12-23) |
| `gitlab` | `repository` | `ready` | — | Sí (2026-12-23) |
| `hn` | `search` | `ready` | — | Sí (2026-12-23) |
| `iptvindex` | `directory\|document\|public_index` | `ready` | — | Sí (índice público canónico, 2026-12-23) |
| `webindex` | `directory\|document\|public_index` | `configuration_required` | `discovery.web_indexes` (lista de URLs http(s) declaradas) | Configuración local probada; sin endpoint inventado |
| `websearch` | `directory\|document\|public_index` | `configuration_required` | `discovery.web_search_url` (URL http(s) con `{q}` y opcional `{page}`) | Contrato y pruebas locales; endpoint debe declararlo el operador |

### 5.1 GitHub (repositorios públicos) — **implementado y verificado con red real**

Evidencia **medida en este entorno** (GET público a `api.github.com/rate_limit`, sin credenciales,
2026-12-14):

| Recurso | Límite sin autenticar |
|---|---|
| `core` | 60 por hora |
| `search` | 10 por minuto |
| `code_search` | 60 por hora |
| `graphql` | 0 (requiere autenticación) |

Consecuencias contractuales, vigentes en el adaptador:

- Opera **sin credenciales** para búsqueda de repositorios y lectura de archivos públicos dentro del
  presupuesto del run.
- `code_search` (buscar dentro del código) tiene 60/hora: **no** se usa como mecanismo primario. Se usa
  `search/repositories` + lectura de árbol/archivos.
- El proveedor respeta `X-RateLimit-Reset` y no reintenta antes del reset; al agotar cuota corta solo sus
  consultas restantes (`quota_exhausted`) y el resto de proveedores continúa.
- ToS: se opera dentro de la API pública y sus límites; no se hace scraping de HTML de GitHub.
- Evidencia real 2026-12-23: 5 candidatos, cuota `limit=10 remaining=8`; descargas y documentos
  contabilizados (`Downloads()`/`DocsParsed()`).

### 5.2 GitLab, Hacker News e índice público IPTV — implementados

- **`gitlab`**: API pública de GitLab sin token; búsqueda de proyectos y expansión de árbol público.
  Evidencia real 2026-12-23: 5 candidatos, cuota `limit=500 remaining=499`.
- **`hn`**: API pública de búsqueda de Algolia (`hn.algolia.com/api/v1/search`) sin credenciales ni
  scraping HTML. Evidencia real 2026-12-23: 5 candidatos, `downloads=1 docs=1`.
- **`iptvindex`**: índice público canónico `https://iptv-org.github.io/iptv/index.m3u` (constante
  `discovery.PublicIPTVIndexURL`) a través del mismo motor de índice que `webindex`. No requiere
  configuración; es el único endpoint público canónico integrado y está identificado en el código. Evidencia
  real 2026-12-23: 1 descarga física, 1 documento procesado, 11 454 canales extraídos (11 453 únicos).

### 5.3 `webindex` y `websearch`: activación por configuración

- **`webindex`** cubre índices, directorios, catálogos, webs, blogs, foros, documentos públicos y archivos
  publicados mediante una lista declarada `discovery.web_indexes`. Respeta `robots.txt` y `Retry-After`
  (un `5xx`, `429`, fallo de red o cuerpo ilegible de `robots.txt` se interpreta como «todo prohibido»,
  RFC 9309 §2.3.1),
  aplica el transporte con guarda SSRF y los tipos de contenido permitidos, y alimenta el crawler compartido
  con referencias y canales. Sin `discovery.web_indexes` queda `configuration_required`: no se inventan URLs
  ni se presenta operativo. Con la lista declarada queda `ready_with_configuration` y se ejecuta.
- **`websearch`** requiere una plantilla de endpoint de búsqueda autorizado (`discovery.web_search_url`) con
  `{q}` y opcionalmente `{page}`. Sin ella queda `configuration_required`. No se incrusta un motor de
  búsqueda no probado ni se afirma funcionamiento sin endpoint declarado.
- Ambos se registran siempre: un mecanismo que exige configuración sigue visible y declara exactamente qué
  falta.

### 5.4 Métricas explícitas y deduplicación del índice

`RunReport.Metrics` separa ocho magnitudes: `queries_executed`, `physical_downloads`,
`processed_documents`, `unique_sources`, `extracted_channels`, `unique_channels`, `validated_channels` y
`exported_channels`. Cada `ProviderReport` conserva `downloads` y `processed_documents` (JSON) junto con su
disponibilidad, requisitos, capacidades y error de inicialización si lo hubo.

**Enmienda v0.5.1 (F-03/F-09, 2026-12-25).** La serialización es aditiva y precisa la semántica:

- `MetricsReport` añade `queries_effective` (consultas que descargan/procesan), `queries_cached`
  (reutilización de una extracción ya cacheada), `extracted_unique_channels`, `duplicate_channels`,
  `limited_channels` y `emitted_channels`.
- `TotalsReport` añade `channels_extracted_unique`, `channels_duplicate` y `channels_limited`;
  `channels_extracted` conserva el conteo bruto documentado.
- `ProviderReport` añade `effective_queries`, `cached_queries`, `channels` y `unique_channels`, poblados en
  `fillProviderMetrics` a partir de los `ChannelReport` del proveedor.
- `unique_channels` se define como huellas únicas entre todos los registros `ChannelReport` del informe
  (incluidos `discarded` y `limited`) y coincide con `extracted_unique_channels`; no es el número de
  exportables.
- Una extracción de índice se contabiliza **una sola vez por huella** (`runState.indexSeen`), no una vez por
  consulta/página; solo entonces se acumula `indexExtracted` y se emiten canales. Los duplicados exactos de
  validación (URL efectiva + headers + `tvg-id`) se validan una vez y reutilizan el veredicto (F-04).

Defecto corregido: consultas generadas que apuntaban al mismo índice descargaban y procesaban el documento
varias veces. `WebIndex` mantiene caché por URL de índice (documento y extracción) durante el run, de modo
que una URL de índice produce una descarga física y un documento procesado aunque varias consultas la
reutilicen; la procedencia y la consulta que lo originaron se conservan.

### 5.5 Mecanismos públicos sin configuración: alcance declarado

Los mecanismos públicos operativos sin configuración son los cuatro registrados como `ready` (`github`,
`gitlab`, `hn`, `iptvindex`). No se afirma que motores de búsqueda genéricos, directorios adicionales ni
índices no evaluados funcionen: requieren endpoint declarado o evidencia real propia. `webindex` y
`websearch` quedan disponibles para que el operador declare esas fuentes sin cambiar el código.

Regla de cierre de PR-04: los mecanismos implementados y verificados se declaran operativos solo con
evidencia real (§5); los que exigen configuración se reportan como tales y no se presentan operativos.

## 6. Cuotas y presupuesto

```go
type QuotaState struct {
    Limit     int
    Remaining int
    ResetAt   time.Time
    Exhausted bool
}
type QueryBudget struct { MaxPages int; MaxBytes int64; Deadline time.Time }
```

- El presupuesto de consulta es **por consulta**, no por proveedor: un proveedor con dos consultas tiene
  dos presupuestos.
- Al agotarse: `ProviderStatus=degraded`, evento de run, y ninguna consulta nueva a ese proveedor.
- El presupuesto global del run manda sobre el de consulta: `min(consulta, run)`.

## 7. Cancelación y cierre

- `ctx` cancelado ⇒ el proveedor devuelve `context.Canceled` envuelto en `ErrorClass=cancelled`.
- `Close()` es idempotente y se llama siempre al terminar el run, incluso con error.
- Un proveedor que no cierra recursos no puede pasar las pruebas de Nivel 3 (fuga de descriptores).

## 8. Pruebas contractuales (Nivel 1 y 2)

| ID | Caso | Esperado |
|---|---|---|
| T-PRV-01 | Proveedor sin resultados | `ResultPage` vacía, `Next=nil`, sin error |
| T-PRV-02 | Proveedor caído (DNS) | `degraded`, run continúa |
| T-PRV-03 | Cuota agotada | `Exhausted=true`, 0 reintentos |
| T-PRV-04 | Timeout | `timeout`, reintento con backoff hasta el tope |
| T-PRV-05 | Respuesta malformada | `format`, no reintenta |
| T-PRV-06 | Paginación circular (misma página) | Se corta, `partial`, `limit` |
| T-PRV-07 | Dos proveedores, uno falla | El otro completa; resultado del run es parcial, no error |
| T-PRV-08 | Mismo candidato en dos proveedores | Una admisión, dos procedencias |
| T-PRV-09 | Orden estable con resultados mezclados | `(provider, query, page, rank)` idéntico entre corridas |
| T-PRV-10 | `Close()` dos veces | Sin pánico, sin fuga |
