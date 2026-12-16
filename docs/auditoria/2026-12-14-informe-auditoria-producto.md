# Auditoría adversarial del producto — 2026-12-14

> **Nota de vigencia (2026-12-16).** Se conserva como auditoría histórica. W3U es hoy un formato no
> soportado con motivo explícito (no bloquea el cierre) y A16 se retiró como criterio. Cierre vigente:
> `README.md` y `docs/operatividad/2026-12-15-matriz-maestra-cierre.md`.

Documento de **auditoría y análisis**, no normativo. No modifica `SPEC.md`, no modifica código y no
declara ninguna capacidad no demostrada. Toda afirmación se apoya en una cita de archivo:línea, en una
prueba reproducible o en una ausencia verificada explícitamente.

Línea base de inmutabilidad verificada en esta intervención:

```
sha256(SPEC.md) = 6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790
```

Estado del repositorio: `master`, 0 commits, sin historial. Esta auditoría no ejecutó operaciones git.

---

## 1. Diagnóstico ejecutivo

El proyecto **no está construyendo** el producto que la nueva orden describe (un "sabueso digital" que
descubre fuentes IPTV por Internet de forma autónoma). Está construyendo, y en buena medida ya construyó,
un producto **distinto y legítimo**: un **validador/depurador de fuentes que el usuario aporta**.

La conclusión central, y la más importante de todo este informe:

> El proyecto **no se desvió de su especificación**. `SPEC.md` define, en términos inequívocos, un
> producto que **recibe** fuentes IPTV del usuario. La nueva definición del producto **amplía y reemplaza**
> ese alcance. Por lo tanto no estamos ante un defecto de ejecución: estamos ante un **cambio de alcance
> del producto** que exige una **enmienda aprobada de `SPEC.md`** antes de poder llamarse "el producto".

Evidencia de que `SPEC.md` no pide descubrimiento:

- `SPEC.md:11` (§1): *"recibir fuentes IPTV, analizarlas y producir automáticamente un archivo M3U nuevo"*.
- `SPEC.md:52` (§3): la única mención a Internet es *"acceso a Internet para consultar los servidores de
  origen"* — es decir, para **validar** fuentes ya aportadas, no para buscarlas.
- `SPEC.md:486` (§17): *"El usuario proporciona una o varias fuentes IPTV y ejecuta el scanner."*
- `SPEC.md:514` (§18): acepta *"URLs remotas y fuentes Xtream Codes"* — como entrada aportada.

Ningún documento del proyecto (README, AGENTS, Fase 0, Fase 1, tracking F2/F3) declara descubrimiento
autónomo. La palabra *"autónomo"* en el proyecto significa otra cosa (ver §2). El mapeo de código confirma
la ausencia total de descubrimiento (§12). En consecuencia:

- Lo construido es **correcto para el producto anterior**.
- Lo construido es **insuficiente para el producto nuevo**, y esa insuficiencia es de **alcance**, no de
  calidad.

## 2. Desviación conceptual: el hallazgo central

Hay un choque semántico con la palabra **"autónomo"** que conviene desarmar, porque oculta el problema
real.

`README.md:72` define "Autonomía" así:

> *"Se ejecuta sin backend propio ni servicio cloud obligatorio; solo requiere red hacia las fuentes."*

Es decir, en el vocabulario del proyecto "autónomo" = **se ejecuta localmente sin infraestructura
nuestra**. Nunca significó "encuentra las fuentes solo". Bajo la nueva definición, "autónomo" significa lo
contrario: el sistema **descubre**; el usuario no aporta nada. Son dos productos bajo la misma palabra.

Por eso la formulación honesta es:

| Pregunta | Respuesta con evidencia |
|---|---|
| ¿El proyecto se desvió de `SPEC.md`? | **No.** Lo implementado coincide con `SPEC.md:11/486/514`. |
| ¿El proyecto cumple la nueva definición? | **No.** La nueva definición no está en `SPEC.md` y el código no la implementa. |
| ¿Es un fracaso del proyecto? | **No.** Es un producto incompleto *respecto de un alcance nuevo*, no respecto de su spec. |
| ¿Qué falta para que "el producto" sea la nueva definición? | Enmendar `SPEC.md` con aprobación explícita y luego construir la capa de descubrimiento. |

No se debe reportar "el proyecto se desvió". Se debe reportar: **"la orden redefine el producto; el
proyecto implementó fielmente la definición anterior; falta una enmienda de spec y una nueva capa."**

## 3. Definición final del producto (nueva, propuesta)

Producto: **sabueso digital autónomo de fuentes IPTV**. A partir de cero fuentes aportadas, descubre en
Internet listas M3U/M3U8, manifiestos HLS/DASH, endpoints/catálogos y publicaciones; explora referencias de
forma recursiva; extrae canales y metadatos; detecta formato; valida disponibilidad; valida multimedia
real; clasifica; deduplica; consolida; genera un M3U; y conserva registros de descubrimiento, procedencia y
descarte.

La entrada manual deja de ser requisito y pasa a ser **complementaria**: sirve para sembrar, corregir o
ampliar, nunca como sustituto del descubrimiento.

La definición exige separar rigurosamente **seis hechos distintos** que el sistema actual no distingue a
nivel de descubrimiento (sí distingue los últimos a nivel de validación):

| # | Hecho | Qué prueba | Quién lo prueba hoy |
|---|---|---|---|
| H1 | Se **descubrió una URL** | Existe una referencia localizada por un proveedor de descubrimiento | **Ausente** |
| H2 | Se **encontró una lista** | El recurso parsea como lista M3U/catálogo | Parcial (solo si el usuario la aportó) |
| H3 | Se **extrajo un canal** | La lista produjo ≥ 1 entrada con URL | Parcial (solo fuente aportada) |
| H4 | El **servidor responde** | L0/L1 (TCP/TLS/HTTP) | **Sí** (`docs/fase-1/02` §1) |
| H5 | Hay **media válida** | L4 (ffprobe) | **Sí** |
| H6 | Hay **evidencia funcional** | L5 (avance real de media) | **Sí** (`fase-1/02` §1.1) |

El sistema actual cubre **H2–H6** para fuentes aportadas. **H1** —el corazón del nuevo producto— no existe.
La novedad no es validar mejor: es **descubrir sin que el usuario aporte**.

## 4. Inventario documental

| Documento | Rol | ¿Asume fuente aportada? | Evidencia |
|---|---|---|---|
| `SPEC.md` | Norma original, verbatim | **Sí** (explícito) | L11, L486, L514 |
| `README.md` | Fuente de verdad operativa | **Sí** | L3 "recibe fuentes"; L72 autonomía=sin backend; L74 "de fuente a M3U" |
| `AGENTS.md` | Reglas de operación para agentes | **Sí** | L11 "ingest playlists / remote URLs / Xtream" |
| `docs/fase-0/01` | Diagnóstico de entorno | N/A | — |
| `docs/fase-0/02` | Comparativa tecnológica | N/A | (no incide en descubrimiento) |
| `docs/fase-0/03` | Decisiones D1–D8 | **Sí** | Ninguna decisión toca descubrimiento |
| `docs/fase-0/04` | Arquitectura | **Sí** | Pipeline arranca en "entrada(s)"; `source` resuelve archivo/URL/Xtream |
| `docs/fase-0/05` | Trazabilidad | **Sí** | R1–R17 todos de validación/exportación |
| `docs/fase-0/06` | Pruebas y riesgos | **Sí** | Aceptación = "corrida real con fuentes autorizadas" |
| `docs/fase-1/01` | Contratos | **Sí, a nivel de tipo** | L65 `SourceKind` enum cerrado `file\|http\|xtream\|direct`; L73–77 |
| `docs/fase-1/02` | Estados y advertencias | **Sí** | Todo es "por canal" post-fetch (L63) |
| `docs/fase-1/03` | Reglas de funcionamiento | **Sí, a nivel de CLI** | L103 `scan --input`; L108 `xtream --host`; sin verbo de descubrimiento |
| `odd/tasks/fase-2-...` | Tracking F2 | **Sí, por ausencia** | T1–T14: solo ingesta/validación de entradas |
| `odd/tasks/fase-3-...` | Tracking F3 | **Sí, explícito** | L3–4 "sin fuentes externas no autorizadas"; L79–81 bloqueo por falta de fuente |
| `odd/tasks/fase-3-cierre-tecnico.md` | Cierre técnico F3 | N/A | Plumbing indiferente a la entrada |

**Conclusión del inventario:** 0 de 16 documentos contiene un requisito, estado, clave de configuración,
verbo de CLI o tarea de descubrimiento. El descubrimiento no está "sin implementar": está **excluido por
contrato** (`SourceKind` cerrado y gramática de CLI).

## 5. Hallazgos por severidad

Severidad relativa a la **nueva definición**. La calificación "CRÍTICO" no significa defecto de calidad del
código actual, sino **carencia respecto del nuevo alcance**.

### CRÍTICO

- **C-1 — No existe descubrimiento autónomo (H1 ausente).** Sin proveedores de descubrimiento, sin
  buscadores, sin crawl, sin cola de URLs a explorar. Evidencia: barrido de identificadores
  (`discover|crawl|search|seed|scrape|spider|…`) solo devuelve el `retry.seed` del jitter y `player_api.php`
  en tests; no hay `http.Client` fuera de `transport.go:69`; todos los fetch salen de una entrada aportada o
  de un recurso referenciado por un manifiesto ya obtenido de esa entrada.
- **C-2 — El producto no arranca sin fuente suministrada.** `scan` sin `--input` → salida 2
  (`cli.go:97-100`); `xtream` sin `--host`/`--user` → salida 2 (`cli.go:142-145`); la configuración no
  tiene campo de fuentes (`config.go:41-114`); corrida sin canales → salida 1 (`app.go:116-121`). Es
  estructural: el diseño impide operar "desde cero".
- **C-3 — No hay modelo de procedencia ni registro de descarte de descubrimiento.** Existe `SourceID`
  (tipo+etiqueta redactada+digest, `fase-1/01` L63–68) para la fuente aportada, y dedupe por
  `(URL, headers, tvg-id)` (`app.go:164-199`). No hay grafo de procedencia (qué página llevó a qué lista),
  ni registro de "candidatos descartados y por qué" a nivel de descubrimiento.

### ALTO

- **A-1 — No hay arquitectura de "discovery providers" extensible.** No existe registro de proveedores
  (buscadores, repos, APIs públicas, directorios), ni contrato para añadir uno sin tocar el núcleo. El
  principio de diseño "ampliación sin tocar el núcleo" existe para formatos (`fase-0/04` §1.5) pero no para
  descubrimiento.
- **A-2 — No hay límites de crawling.** Existen límites de **validación** por canal (bytes, tiempo, reintentos,
  `per_host`) pero no límites de **descubrimiento**: profundidad, presupuesto de peticiones, tope por dominio,
  detección de ciclos, backoff de crawl, `robots.txt`. Sin esto, "descubrir en Internet" degeneraría en
  crawling sin cota, algo prohibido por la propia orden.
- **A-3 — No hay persistencia/reanudación de tareas de descubrimiento.** `state.jsonl` y `journal` son de
  validación por corrida (huella+resultado). No hay una "frontera" (frontier) persistente de URLs
  pendientes/vistas para reanudar un descubrimiento interrumpido.
- **A-4 — La política de acceso no está modelada para descubrimiento.** Hay guarda SSRF y control de
  redirecciones (correctos), pero no una política de **respeto de acceso** para crawl (robots, términos,
  no-evasión de CAPTCHA/rate-limit/geobloqueo) expresada como regla de descubrimiento.

### MEDIO

- **M-1 — "Autónomo" es ambiguo y engañoso bajo la nueva definición.** `README.md:1` ("Scanner IPTV
  autónomo") y `README.md:48` ("completa, autónoma e independiente") usan "autónomo" en el sentido de
  `README.md:72` (sin backend). Un lector nuevo puede creer que ya descubre. Requiere aclaración explícita.
- **M-2 — `AllowLocalDir` declarado y nunca leído.** `source.go:56` declara `Settings.AllowLocalDir`, pero no
  se lee en ninguna parte: la ingestión de **directorios locales** (un posible complemento de siembra) no está
  implementada aunque el campo exista. No es descubrimiento, pero es una promesa de código muerta.
- **M-3 — Falta la jerarquía H1–H6 como modelo explícito.** La escalera L0–L5 cubre H4–H6 con rigor, pero no
  hay estados/tipos para H1–H3 (descubierto / lista encontrada / canal extraído). La nueva definición exige
  separarlos.
- **M-4 — Dedupe de canales sí, dedupe de fuentes/candidatos no.** Se deduplica el canal exacto
  (`fase-1/02` L164), pero no hay dedupe de URLs de descubrimiento (misma lista hallada por dos caminos) ni
  de candidatos a explorar (evitar re-crawlear).
- **M-5 — Contradicción documental sobre el estado de Fase 1.** `README.md:456` y
  `odd/tasks/fase-2-arquitectura-base.md:52` afirman "Fase 1 aprobada"; `README.md:11` dice "Fase 1
  corregida, pendiente de aprobación"; `AGENTS.md:94` dice "delivered and corrected …, but not approved".
  No puedo resolverlo sin decisión del usuario (ver §9 y §17).

### BAJO

- **B-1 — Uso de "fuente" sin calificar.** En F0–F3, "fuente" siempre significa "fuente aportada", pero no se
  dice. Bajo la nueva definición conviene distinguir "fuente suministrada" de "fuente descubierta".

## 6. Evaluación D1–D8 (¿sirven para el producto nuevo?)

| Decisión | Contenido | ¿Reutilizable para descubrimiento? | Veredicto |
|---|---|---|---|
| **D1** Go 1.27, stdlib, sin CGO | Runtime y base | **Sí** para concurrencia/cancelación. **Pero**: extraer enlaces de HTML requiere un parser; stdlib no lo trae. Habría que evaluar `golang.org/x/net/html` (cuasi-estándar) o un extractor propio. **Riesgo de dependencia nueva.** | Reutilizable con matiz |
| **D2** `net/http` + concurrencia + semáforo por host | Transporte | **Sí** como base del transporte de descubrimiento; el tope por host ya existe (`jobs.per_host`). Falta presupuesto/cola de crawl encima. | Reutilizable |
| **D3** ffprobe solo L4, L5 con parser propio | Decodificación | **No afectada.** Sigue siendo la etapa de validación H5/H6. | Reutilizable, intacta |
| **D4** DASH solo validación | Alcance de formatos | **No afectada.** | Reutilizable, intacta |
| **D5** Exportación: por defecto solo FUNCIONAL | Política de salida | **No afectada.** Debe preservarse. | Preservar |
| **D6** JSONL por corrida + hash+URL redactada | Persistencia/historial | **Parcial.** Sirve para el registro de validación; **no** alcanza como frontier de descubrimiento ni grafo de procedencia. Requiere esquema nuevo (no reemplazo). | Extender |
| **D7** Binario estático + Makefile | Empaquetado | **No afectada.** | Reutilizable |
| **D8** W3U no soportado | Formato | **No afectada**, pero el descubrimiento puede toparse con W3U/JSON catálogo; siguen pendientes. | Preservar |

Ninguna D1–D8 contradice la nueva definición. Ninguna la habilita por sí sola. La capa de descubrimiento es
**adicional**, no sustitutiva.

## 7. Matriz de impacto F0–F3 bajo la nueva definición

| Fase | Qué entregó | ¿Sirve para el producto nuevo? | Impacto |
|---|---|---|---|
| **F0** | Entorno, comparativa, D1–D8, arquitectura, trazabilidad, plan de pruebas | **Base válida.** La arquitectura no tiene proveedor de descubrimiento; la trazabilidad (R1–R17) no incluye R de descubrimiento | **Reutilizable como cimiento**; requiere una Fase 0 ampliada que añada la arquitectura de descubrimiento |
| **F1** | Contratos, estados, reglas | **Núcleo reutilizable.** `SourceKind` es un enum **cerrado** que excluye "descubierta"; la CLI no tiene verbo de descubrimiento | **Extender, no descartar.** Enmienda de contrato necesaria (nuevo `SourceKind`/`DiscoveryProvider`, no romper lo existente) |
| **F2** | Implementación del validador | **Totalmente reutilizable** para H2–H6. Cero descubrimiento | **Mitad del producto.** Falta por completo la mitad H1–H3 |
| **F3** | Validación funcional E2E | **Válida para su alcance** (validación de entradas conocidas). **No valida descubrimiento** porque no existe; y su frase "bloqueada por falta de fuente autorizada" deja de tener sentido en un producto autónomo | **Válida pero insuficiente** para aceptar el producto nuevo |

Regla de re-evaluación de aceptación: **validación de entrada conocida ≠ descubrimiento autónomo**. Las
criterios de aceptación A5/A16/A17 (validación externa) y A4 (W3U) siguen abiertos; bajo la nueva
definición se suman criterios de descubrimiento (ver §14) que hoy no existen. La historia de F0–F3 se
**conserva**; se re-evalúa su suficiencia, no se borra.

## 8. Documentos corregidos en esta intervención

Cambios **solamente documentales y factuales**, sin tocar `SPEC.md` ni código:

1. `README.md` — se añade una sección de **alcance** que declara explícitamente: el producto actual valida
   fuentes suministradas; el descubrimiento autónomo **no** está implementado ni figura en `SPEC.md`; su
   incorporación exige enmienda aprobada. Se aclara que "autónomo" = ejecución local sin backend.
2. `AGENTS.md` — se añade una **regla dura** que prohíbe declarar descubrimiento implementado y que remite a
   la enmienda de `SPEC.md` como condición para cambiar el alcance.
3. `docs/auditoria/2026-12-14-propuesta-cambio-spec.md` — documento **separado** con la propuesta de
   enmienda (no se editó `SPEC.md`).

No se modificó ninguna afirmación histórica de F0–F3 ni de los trackings. Las contradicciones detectadas
(M-5) se documentan, no se "arreglan" por conveniencia.

## 9. Documentos pendientes (bloqueados por decisión del usuario)

1. **Enmienda de `SPEC.md`** — requiere aprobación explícita antes de alterar el documento normativo.
2. **`docs/fase-1/01-contratos.md`** — necesita un contrato de descubrimiento (`DiscoveryProvider`,
   `SourceKind` extendido, tipos de procedencia) **solo después** de aprobar la enmienda de `SPEC.md`.
3. **`docs/fase-1/02`** — necesita estados/hechos H1–H3 (descubierto/lista/canal) además de los 9 estados de
   canal, sin reinterpretarlos.
4. **`docs/fase-1/03`** — necesita gramática de CLI y presupuestos de descubrimiento (profundidad, límites,
   backoff, robots), una vez definido el alcance.
5. **Resolución de M-5** (estado de Fase 1) — decisión del usuario: ¿se aprobó Fase 1 el 2026-12-13 o no?

## 10. Propuesta de cambio de SPEC (resumen)

Detalle completo en `docs/auditoria/2026-12-14-propuesta-cambio-spec.md`. En síntesis, la enmienda propuesta:

- **Reescribe §1** para declarar que el producto **descubre** fuentes, no solo las recibe.
- **Añade un § de descubrimiento** (proveedores, límites, no-evasión, separación
  descubrimiento/acceso/análisis/redistribución, procedencia y descarte).
- **Reinterpreta §17** ("el usuario proporciona fuentes") como **modo complementario de siembra**, no como
  requisito único.
- **Conserva** §18 en lo referido a formatos, y **añade** criterios de aceptación de descubrimiento.
- **No borra** ningún requisito histórico; los reubica.

`SPEC.md` **no se modificó** en esta intervención. La propuesta queda a la espera de aprobación.

## 11. Capacidades reutilizables (lo que ya sirve)

Demostradas por tests y código:

- **Escalera L0–L5** con L5 por parser propio (`fase-1/02` §1; `internal/app`, `internal/media`).
- **Detección por contenido** (M3U, HLS master/media, MPD, TS, XMLTV, DirectStream, Xtream)
  (`internal/detect`, `fase-2` S3).
- **Parsers** M3U con directivas y `RawURL`/`URL`, HLS, DASH, XMLTV, Xtream (`internal/m3u`,
  `internal/adapters/*`, `internal/epg`).
- **Transporte** con timeouts por fase, límites, redirecciones controladas, reintentos, SSRF, semáforo por
  host (`internal/transport`, `internal/urlutil`).
- **ffprobe sin red** (solo bytes locales) como barrera SSRF (T14 de Fase 2, `probe.go`).
- **Clasificación** de 9 estados con precedencia congelada y D5 (`internal/classify`, `fase-1/02` §2–§3).
- **Dedupe exacto** de canales y advertencias `metadata`/`playback` (`app.go:164-199`, `fase-1/02` §4).
- **Journal con redacción por denegación** y publicación atómica temp→re-parse→rename (`internal/journal`,
  `internal/atomicfile`, `fase-1/03` §6).
- **Política de no-evasión** ya declarada (sin DRM/geobloqueo/auth/rate-limit; `README.md:79`,
  `docs/fase-1/03` §8).

Estas capacidades son **exactamente** la mitad "analizar/validar/clasificar/consolidar/exportar/registrar"
del producto nuevo. No hay que reescribirlas.

## 12. Capacidades insuficientes o ausentes (la mitad faltante)

Confirmadas como **ausentes** por mapeo de código (no por suposición):

- Proveedores de descubrimiento (buscadores, repos, APIs públicas, directorios, publicaciones) — **AUSENTE**.
- Crawl/expansión recursiva de referencias con cola y detección de ciclos — **AUSENTE**.
- Extracción de enlaces/URLs desde HTML/documentos — **AUSENTE** (y sin parser HTML en stdlib).
- Arquitectura de *discovery providers* extensible (registro) — **AUSENTE**.
- Presupuestos de descubrimiento (profundidad, peticiones, por dominio, tiempo, backoff, robots) — **AUSENTE**.
- Frontier persistente / reanudación de descubrimiento — **AUSENTE** (`state.jsonl` es de validación).
- Grafo de procedencia y registro de descartes de descubrimiento — **AUSENTE**.
- Dedupe de fuentes/candidatos (no solo de canales) — **AUSENTE**.
- Modelo de hechos H1–H3 (descubierto/lista/canal) — **AUSENTE** como tipo/estado.
- Siembra desde directorio local (`AllowLocalDir`) — **declarada y nunca implementada** (`source.go:56`).

## 13. Riesgos técnicos

- **RT-1 — Dependencia de parser HTML.** D1 fija "stdlib, sin CGO". Extraer enlaces de HTML con stdlib exige
  regex (frágil) o `golang.org/x/net/html` (dependencia cuasi-estándar). Es una decisión con tradeoff que
  exige evaluación y Context7 antes de adoptar.
- **RT-2 — Volumen y coste de crawl en el entorno.** Fase 0 midió 8 núcleos, ~7.4 GB con swap en uso, `/` al
  97 %. Un descubrimiento real puede saturar memoria y disco si no se acota. Los límites (A-2) no son
  opcionales: son supervivencia del entorno.
- **RT-3 — Ruido y falsos positivos de descubrimiento.** Un buscador devuelve muchísimas páginas que no son
  listas. Sin H1–H3 rigurosos, el sistema inundará la validación con basura y gastará ffprobe (el recurso más
  caro: ~240 ms/30 MB por invocación).
- **RT-4 — Legalidad/ética del descubrimiento.** Disponibilidad pública ≠ autorización de redistribución. El
  diseño debe separar descubrimiento / acceso / análisis / redistribución (la orden lo exige) y respetar
  robots/CAPTCHA/rate-limit sin evadirlos.
- **RT-5 — Contaminación de la salida.** Si el descubrimiento trae canales de dudosa procedencia, la política
  D5 (solo FUNCIONAL) protege la calidad, pero hay que garantizar que un canal descubierto no se exporte por
  el mero hecho de existir.
- **RT-6 — Persistencia del frontier.** Reanudar un crawl exige un esquema duradero distinto del journal de
  validación; D6 hoy no lo cubre.

## 14. Requerimientos de implementación pendientes (C1–C9, propuesta de Fase 0 ampliada)

Solo a nivel de **especificación**, no de implementación en esta intervención:

- **C1 — Arquitectura de discovery providers.** Interfaz registrable; cada proveedor declara su tipo, sus
  límites y su trazabilidad. Añadir uno no toca el núcleo.
- **C2 — Modelo de hechos H1–H6.** Tipos/estados que separan descubrir URL / encontrar lista / extraer canal /
  responder / media válida / evidencia funcional. Nunca se colapsan.
- **C3 — Crawl acotado.** Profundidad máxima, presupuesto de peticiones, tope por dominio, tiempo total,
  detección de ciclos, backoff con jitter, dedupe de URLs visitadas.
- **C4 — Política de acceso.** Respeto de `robots.txt`, términos y no-evasión de CAPTCHA/auth/DRM/geobloqueo/
  rate-limit, expresada como regla de descubrimiento (no solo como guarda SSRF).
- **C5 — Procedencia y descarte.** Grafo "de dónde salió qué"; registro de candidatos descartados con causa
  (redactado, sin secretos).
- **C6 — Frontier persistente y reanudación.** Estado durable de descubrimiento, separado del journal de
  validación.
- **C7 — Dedupe en dos niveles.** Canales (ya existe) y fuentes/candidatos (falta).
- **C8 — Separación descubrimiento/acceso/análisis/redistribución.** Sin evasión; la autorización de
  redistribución se trata aparte de la disponibilidad pública.
- **C9 — Criterios de aceptación de descubrimiento.** Pruebas reproducibles que demuestren, sin fuente
  aportada, hallazgo de ≥ 1 lista real y ≥ 1 canal funcional por descubrimiento — con fuentes **autorizadas**
  o entornos de prueba controlados. Sin esto, el descubrimiento no se declara soportado.

## 15. Resultado de la segunda auditoría (coherencia)

Revisión de coherencia posterior a las correcciones documentales (ver §8), sobre los mismos hechos:

- El informe, la propuesta de cambio y las correcciones de README/AGENTS **coinciden** en el hecho central:
  el producto actual valida fuentes suministradas; el descubrimiento no existe y no está en `SPEC.md`.
- `SPEC.md` permanece intacto: `sha256 = 6da42f65…3790` (re-verificado).
- Ninguna corrección introdujo una capacidad no demostrada ni "cerró" una fase por conveniencia.
- Queda una **contradicción documental abierta** (M-5: estado de Fase 1) que **no se resuelve por inferencia**:
  se escala al usuario. No afecta el veredicto central de este informe.
- El mapeo de código y el inventario documental, obtenidos por caminos independientes, **convergen** en la
  misma conclusión (ausencia total de descubrimiento), lo que refuerza la validez del hallazgo.

Resultado: **coherente**, con una contradicción menor y acotada pendiente de decisión humana.

## 16. Estado real del proyecto

- **Producto actual:** validador/depurador de fuentes IPTV suministradas. **Funciona localmente** para
  entradas conocidas: 21 paquetes de prueba en verde, L0–L5, 9 estados, D5, SSRF, journal redactado,
  publicación atómica. `make race` **bloqueado por entorno** (`android/arm64`).
- **Validación externa (A5/A16/A17):** `BLOQUEADA POR FALTA DE FUENTE AUTORIZADA` — **NO DEMOSTRADO** con
  fuentes reales. Xtream real: no demostrado. W3U real: no soportado (A4 abierto). Compatibilidad con
  reproductor externo: **NO DEMOSTRADO**.
- **Producto nuevo (sabueso digital):** **no implementado**; H1–H3 ausentes; `SourceKind` cerrado y CLI sin
  descubrimiento.
- **Estado documental:** `SPEC.md` intacto; la nueva definición **no** está en la norma; existe una propuesta
  de enmienda separada pendiente de aprobación.
- **Integridad:** 0 commits; sin operaciones git en esta intervención; sin cambios de código.

## 17. Próxima intervención recomendada

1. **Decisión del usuario (bloqueante):** aprobar o rechazar la **enmienda de `SPEC.md`** propuesta en
   `docs/auditoria/2026-12-14-propuesta-cambio-spec.md`. Sin esto, el descubrimiento no puede ser "el
   producto".
2. **Resolver M-5:** aclarar si Fase 1 está aprobada o no, para alinear README/AGENTS/tracking.
3. **Nueva Fase 0 ampliada** (diseño, sin código): arquitectura de discovery providers, hechos H1–H6,
   presupuestos de crawl, política de acceso, procedencia/frontier, criterios de aceptación C1–C9. Incluye la
   evaluación de dependencias (parser HTML) con Context7.
4. **Fase 1 ampliada** (contratos): `DiscoveryProvider`, `SourceKind` extendido, tipos de procedencia,
   gramática de CLI de descubrimiento — **solo tras** aprobar la enmienda.
5. **No escribir código de descubrimiento** hasta cerrar (1)–(4). La capa de validación existente se conserva
   intacta y se reutiliza tal cual.

> Regla de honestidad para la próxima intervención: no declarar el producto "completo" mientras A4/A5/A16/A17
> sigan abiertos **y** mientras el descubrimiento no tenga criterios de aceptación demostrados (C9).

---

## Addendum 2026-12-14 — cierre del ciclo de auditoría

Este addendum **no modifica** el informe anterior; lo actualiza. El cuerpo del documento describe el estado
del repositorio **antes** de la enmienda y conserva esa validez como evidencia histórica.

### A1. Decisión del propietario

El propietario **aprobó expresamente** la modificación de `SPEC.md` y de la documentación asociada. La
aprobación cubre exclusivamente trabajo documental. **No** autoriza implementar descubrimiento, escribir
código Go, añadir dependencias, cambiar interfaces ejecutables ni ejecutar operaciones Git.

### A2. Estado de los hallazgos del informe

| Hallazgo | Estado al 2026-12-14 (cierre) |
|---|---|
| M-1..M-4 (alcance no normativo del descubrimiento) | **Resuelto** por enmienda: `SPEC.md` v2 define el descubrimiento como núcleo |
| M-5 (contradicción sobre aprobación de Fase 1) | **Documentado, no resuelto**: se registra `APROBACIÓN FORMAL DE FASE 1: NO DEMOSTRADA` (PR-01); no se inventa fecha |
| M-6.. (ausencia de diseño de descubrimiento) | **Resuelto documentalmente**: `docs/fase-0-ampliada/` (17 documentos) con los 25 contenidos requeridos |
| D1–D8 bajo el producto ampliado | **Evaluadas** individualmente en `docs/fase-0-ampliada/10-evaluacion-d1-d8.md` |

### A3. Integridad de la prueba

```
sha256(SPEC.md v1) = 6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790
  → docs/historico/SPEC-v1-original-2026-12-13.md (idéntico)
sha256(SPEC.md v2) = 00c1ca3c58436a62ebff349574e5a500b6187e4a53fb45de2d38c2d1ef464f2c
```

> Nota: la primera redacción de v2 tenía hash `83566de9…a6b1`. Se corrigió una cita de líneas volátiles en
> §24 (que apuntaban a `README.md:456`/`:11`, ya desfasadas) sustituyéndola por referencias de sección. El
> hash anterior queda como evidencia de esa revisión, no como estado vigente.

### A4. Lo que este addendum NO afirma

- No afirma que el descubrimiento esté implementado. Sigue `[DISEÑADO / NO IMPLEMENTADO]`.
- No cierra A4 (W3U), A5, A16, A17 ni la compatibilidad con reproductor externo: siguen `[BLOQUEADO]`.
- No altera el historial previo ni el cuerpo original del informe.
- No convierte los mocks en evidencia de aceptación. Los criterios de descubrimiento (A-D1..A-D6) exigen
  fuente autorizada real.

### A5. Próxima intervención

Confirmar PR-01 (Fase 1) y las decisiones abiertas PR-02..PR-08, y luego ejecutar la Fase 1 bis de contratos
de descubrimiento. Ver `docs/fase-0-ampliada/16-plan-fases-y-pendientes.md`.

---

## Addendum B — Resolución de M-5 y corrección de A-D1 (2026-12-14)

> Este addendum es posterior al "Addendum A" de integridad. El cuerpo original y el Addendum A se conservan
> sin reescritura; lo que sigue es la lectura vigente de los puntos que corrige.

### B1. M-5 resuelto: la aprobación de Fase 1 está demostrada

El cuerpo de este informe registraba M-5 como "documentado, no resuelto", con `APROBACIÓN FORMAL DE FASE 1: NO
DEMOSTRADA`. **Queda resuelto:** aprobación formal **DEMOSTRADA el 2026-12-13**.

Evidencia primaria: mensaje del propietario registrado por Engram el 2026-12-13 a las 21:21:27, que abre la
Fase 2 y declara literalmente: *"La Fase 1 está formalmente APROBADA por el usuario"*, autorizando implementar
*"exactamente los contratos aprobados de `docs/fase-1/01-contratos.md`"*.

- Aprobados: `docs/fase-1/01`, `02` y `03` en revisión 2 (B1–B12), sobre D1–D8.
- La aprobación es definitiva; las condiciones del mensaje rigen Fase 2, no la aprobación.
- La afirmación previa "NO DEMOSTRADA" reflejaba el estado de las 21:13, antes del acto de las 21:21.
- Aprobación de Fase 1 v1 ≠ aprobación de Fase 1 bis (contratos de descubrimiento, pendiente).

### B2. A-D1 y la agrupación A5/A16/A17 (corrige §§5, 8 y 9 de este informe)

- **A-D1** exige un **proveedor de descubrimiento real** (repositorios/páginas públicas, directorios,
  mecanismos de búsqueda permitidos), sin lista ni URL de entrada y sin mock. No exige fuente "autorizada" en
  el sentido de permiso de redistribución, ni L5, ni reproductor. El registro debe incluir proveedor, consulta,
  fecha, referencia pública, URL extraída, evidencia de mecanismo real y resultado de detección (y extracción
  cuando proceda).
- **A5/A17** dependen de una fuente autorizada; **A16** depende de un reproductor independiente. No comparten
  dependencia. La agrupación "A5/A16/A17" del cuerpo queda corregida en `SPEC.md` §31 y en
  `docs/fase-0-ampliada/13` §5.1/§6.

### B3. Integridad de esta corrección

```
sha256(SPEC.md v2, revisión 3 — vigente) = 91ee8423ac095460def264674968afa73c1c5733db06e45642dca98fd24bc57b
sha256(SPEC.md v2, revisión 2)           = 00c1ca3c58436a62ebff349574e5a500b6187e4a53fb45de2d38c2d1ef464f2c
```

La revisión 2 queda como evidencia histórica, no como estado vigente.

### B4. Lo que este addendum NO afirma

- No cierra A-D1..A-D9, A4, A5, A16 ni A17.
- No implementa descubrimiento ni modifica código, `go.mod` o dependencias.
- No ejecuta Git ni crea commits.
