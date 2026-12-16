# Extensión aditiva de contrato — Fase 4 (2026-12-15)

Cambios de contrato introducidos por la fase de operatividad real del descubrimiento.
Son **aditivos**: no eliminan, renombran ni cambian el significado de ninguna clave,
campo, estado ni regla existente. Se identifican y justifican antes de su implementación,
conforme a la precedencia normativa (AGENTS.md → SPEC.md v2 → ADR → contratos Fase 1 bis
→ tickets → código/pruebas → README). `SPEC.md` no se modifica.

## 1. Configuración `discovery.*` (esquema cerrado)

El esquema cerrado de `docs/fase-1-bis/08-cli-config.md` §1.4 gana tres claves. El
esquema sigue siendo cerrado: una clave desconocida sigue siendo un error.

| Clave | Tipo | Default | Rango | Variable de entorno |
|---|---|---|---|---|
| `discovery.max_repositories` | int | 8 | 1–10000 | `IPTVSCAN_DISCOVERY_MAX_REPOSITORIES` |
| `discovery.max_repository_files` | int | 50 | 1–10000 | `IPTVSCAN_DISCOVERY_MAX_REPOSITORY_FILES` |
| `discovery.max_channels` | int | 50 | 1–1000000 | `IPTVSCAN_DISCOVERY_MAX_CHANNELS` |

Motivación:

- `max_repositories` acota cuántos candidatos-repositorio se expanden por árbol. Sin él,
  una búsqueda que devuelve cientos de repositorios multiplica el trabajo de red.
- `max_repository_files` acota cuántas listas se toman de cada árbol. Un repositorio como
  `iptv-org/iptv` tiene 441 `.m3u`; sin tope, la corrida se vuelve inmanejable.
- `max_channels` acota cuántos canales se entregan al validador. La validación L5 es la
  operación más costosa; una sola lista de 2190 canales excede cualquier ventana razonable.
  El tope no oculta trabajo: `totals.channels_extracted` conserva lo extraído y
  `totals.channels` lo entregado.

Precedencia: la misma de `discover` (CLI > entorno > archivo > defaults), sin cambios.

## 2. Informe de corrida (`gentle-ai`-style JSON estable)

`reportVersion` permanece en `1`. Se agregan campos opcionales; un consumidor anterior
los ignora y ningún campo previo cambia de tipo ni de significado.

| Campo | Tipo | Significado |
|---|---|---|
| `candidates[].tree` | int, omitempty | listas expandidas de ese candidato-repositorio; ausente en candidatos no expandidos. |
| `totals.repositories` | int | candidatos-repositorio expandidos por árbol. |
| `totals.channels_extracted` | int | canales extraídos de los documentos, antes del tope de entrega. |
| `rejected` / `totals.rejected` | int, omitempty | referencias descartadas con causa nombrada. Cada una deja un registro de procedencia `rejected` con motivo del vocabulario cerrado de 06 §4 (`auth_required` para credenciales embebidas, `scheme_not_allowed` para esquema no permitido, `other` con el código estable en `evidence.code`). |

Motivación: hacer visible qué repositorios se expandieron y cuánto trabajo se acotó. Sin
`channels_extracted`, un tope de 48 sobre 2291 canales parecería una pérdida silenciosa.

## 2.1 Límite explícito de la selección por árbol

Dentro de un repositorio, la selección de candidatos usa la extensión `.m3u`/`.m3u8`
como pista. Una lista sin esa extensión no se selecciona por esta vía, porque
distinguirla por contenido exigiría descargar todos los blobs del árbol, multiplicando
documentos y bytes para un beneficio marginal. El tipo real del documento descargado se
sigue decidiendo por contenido y cabeceras, y una URL directa a una lista sin extensión
sí se valida con normalidad cuando se ingiere por otra vía.

## 2.2 Límites de red de los proveedores

Los timeouts, la cadena de redirecciones y la política de reintentos de GitHub/GitLab
salen de `discovery.request_timeout`, `discovery.max_redirects` y
`discovery.retry_max_attempts`/`discovery.retry_backoff`; las fases DNS, connect y TLS
salen de `transport.dns_timeout`, `transport.connect_timeout` y `transport.tls_timeout`.
El motor de rastreo usa las mismas fases y el mismo `retry_backoff` completo
(base, factor, jitter, cap); `factor` y `jitter` dejan de ser constantes del crawler. Los proveedores reintentan
solo errores reintentables (dns, connect, tls, timeout, 5xx) en su propia capa, una
sola vez por operación lógica (02 §4.1); auth, cuota agotada y errores de formato no
se reintentan. No hay literales en la ruta de producción.

El techo de descarga de una respuesta de proveedor sale de `discovery.max_wire_bytes`
(el mismo que el crawler); una respuesta mayor se trunca con el mismo criterio, nunca se
lee sin límite. Los topes de documentos por proveedor y por dominio son **locales**: al
agotarse, se marca esa tarea y siguen las de los demás proveedores y dominios. Solo los
topes globales (documentos totales, hosts) detienen el drenaje.

## 3. Lo que NO cambia
- `contract.State` y los nueve estados; el descubrimiento sigue sin emitir veredictos.
- D5 (exportación por defecto `FUNCIONAL`; `--include-warnings`; `--strict`) y D6 (nunca
  persistir URLs completas; journal e informes redactados).
- C-01…C-12, ADR ratificados, `robots.txt` incondicional, SSRF con pin-DNS, límites,
  journal redactado y publicación atómica.
- El CLI de validación (`scan`, `xtream`, `version`) y sus contratos.
- W3U es formato no soportado con motivo explícito; no se declara soportado y no bloquea el cierre.

## 4. Evidencia de cumplimiento

Ver [`2026-12-15-informe-operatividad-descubrimiento.md`](./2026-12-15-informe-operatividad-descubrimiento.md):
corridas reales con `max_channels` efectivo, `totals.channels` vs
`totals.channels_extracted` visibles y exportación D5 verificada.
