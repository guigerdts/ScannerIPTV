# 02 — Contrato de proveedores de descubrimiento

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** No existe ningún proveedor implementado. Ningún
proveedor de este documento está declarado operativo.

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

### 2.1 Tres ejes de estado de un proveedor (nunca se fusionan)

Un proveedor tiene **tres ejes independientes**. Un valor de un eje no implica otro.

| Eje | Enum | Pregunta que responde | Dónde vive |
|---|---|---|---|
| **Registro** | `registered` \| `absent` | ¿Está declarado y listo para instanciarse en este run? | configuración (`discovery.providers`) |
| **Operativo (runtime)** | `ProviderStatus` = `enabled` \| `disabled` \| `degraded` \| `unavailable` | ¿Puede emitir consultas **en este run**? | estado del run |
| **Capacidad** | `CapabilitySet` (bitset) | ¿Qué interfaces implementa **de hecho**? | configuración, contrastada con la implementación |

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

### 5.1 GitHub (repositorios públicos) — **candidato principal, no operativo**

Evidencia **medida en este entorno** (GET público a `api.github.com/rate_limit`, sin credenciales,
2026-12-14):

| Recurso | Límite sin autenticar |
|---|---|
| `core` | 60 por hora |
| `search` | 10 por minuto |
| `code_search` | 60 por hora |
| `graphql` | 0 (requiere autenticación) |

Consecuencias contractuales:

- Es viable **sin credenciales** para búsqueda de repositorios y lectura de archivos públicos dentro del
  presupuesto del run.
- `code_search` (buscar dentro del código) tiene 60/hora: **no** sirve como mecanismo primario. Se usa
  `search/repositories` + lectura de árbol/archivos.
- El proveedor **debe** respetar `X-RateLimit-Reset` y no reintentar antes del reset.
- ToS: se opera dentro de la API pública y sus límites; no se hace scraping de HTML de GitHub.
- Estado contractual: **contrato listo y sin implementación** (`maturity=specified`, eje de madurez §2.1).
  No es operativo. Declararlo `operational` exige implementación + prueba real (A-D1). `candidate` **no** es
  un estado de runtime.

### 5.2 Otros mecanismos evaluados

| Mecanismo | Requisito | Estado |
|---|---|---|
| API de búsqueda web genérica | Credencial (key) + ToS por proveedor | **Pendiente no bloqueante**: sin credencial no hay evidencia |
| Índices públicos de listas IPTV | Sin API estable; disponibilidad variable | **Pendiente**: no se declara soporte |
| Directorios públicos de páginas | Solo `robots.txt` + ToS | **Contrato listo**, sin proveedor concreto elegido |
| Repositorios públicos no-GitHub | API propia o HTML público | **Pendiente**: requiere evaluación por proveedor |

Regla de cierre de PR-04: **resuelto como no bloqueante**. Hay al menos un mecanismo con contrato
completo y límites verificados (GitHub); los demás quedan como evaluación pendiente y **no** se declaran
operativos.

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
