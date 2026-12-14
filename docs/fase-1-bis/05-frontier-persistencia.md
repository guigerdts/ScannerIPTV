# 05 — Frontier y persistencia

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** No existe frontier, ni almacén, ni esquema de
persistencia en el código. La persistencia de **validación** (`runs/`, D6) sí existe y no se modifica.

## 1. Separación de almacenes

Hay tres almacenes distintos, con esquemas distintos, y **nunca** se mezclan:

| Almacén | Dueño | Contenido | Esquema |
|---|---|---|---|
| Journal de validación | Validador (existente) | Eventos de canal, evidencia L0–L5 | D6, `fase-1/03:246-261` — **congelado** |
| Frontier de descubrimiento | Frontier (nuevo) | Tareas de crawl y sus transiciones G | §3 |
| Procedencia | Procedencia (nuevo) | Linaje de fuentes y canales | `06-procedencia-dedupe` |

Razón de la separación: D6 dice explícitamente que el journal «no modela trabajos pendientes/en curso ni
leases; no es una cola» (`F0A/10:81`). La frontier **es** una cola; no puede vivir en el journal. El
journal de validación **no se toca** (§6).

## 2. PR-05 — Formato de persistencia: **RESUELTO (JSONL, stdlib)**

Decisión: **JSONL append-only + snapshot periódico + compactación**, escritura atómica, **solo stdlib**.

| Criterio | JSONL (elegido) | SQLite (rechazado en esta fase) |
|---|---|---|
| Dependencia | Ninguna (stdlib) | Driver puro Go (nueva dependencia) |
| D1 | Cubierto sin justificar dependencia | Exigiría justificación de versión/licencia/tamaño |
| Ajuste a la carga | Cola de eventos acotada por run; replay determinista | Sobredimensionado sin medición |
| Recuperación | Replay del log + snapshot | Transaccional, pero innecesario aquí |
| Estado de la decisión | — | `F0A/07:19-20` la marca «candidata (solo si JSONL no alcanza)» |

**Regla de reevaluación.** SQLite se reconsidera **solo** si F2 bis mide que JSONL no alcanza (replay >
presupuesto de tiempo de run, o tamaño de log inmanejable). Sin esa medición, adoptar SQLite violaría
«cualquier dependencia nueva exige justificación… antes de adoptarse» (`SPEC.md:523-524`). En Fase 1 bis
la respuesta es JSONL y no se añade dependencia.

Formato del archivo de eventos (una línea JSON por evento, append-only):

```json
{"seq":42,"ts":"2026-12-14T12:00:00.000Z","run_id":"01J...","task_id":"a1b2...","type":"fetched","data":{...}}
```

Campos congelados (`F0A/07:30`): `seq` (monotónico por run), `ts`, `run_id`, `task_id`, `type`, `data`.
Tipos de evento (`F0A/07:32-44`): `run_started`, `enqueue`, `lease`, `lease_expired`, `fetched`,
`extracted`, `deferred`, `failed_permanent`, `done`, `skipped`, `budget_exhausted`, `run_finished`.
Estos nombres son los **eventos que mueven G**; no son un cuarto vocabulario de estado
(`01-dominio` §3, resolución de vocabularios).

## 3. `task_id` determinista (resuelve `F0A/07:50`)

`task_id = sha256(canonical_url || 0x00 || depth || 0x00 || config_digest)` donde `config_digest` es el
SHA-256 del JSON canónico del subconjunto explícito:

```
{max_depth, max_documents, max_documents_per_domain, allowed_schemes, allowed_content_types}
```

Cambiar cualquier **otro** valor de configuración (concurrencia, timeouts, backoff) **no** cambia el
`task_id`; cambiar uno de esos cinco **sí**. Esto hace la idempotencia testeable: la «configuración
relevante» de Fase 0 deja de ser una expresión vaga.

## 4. Lease y recuperación tras reinicio (regla explícita)

### 4.1 Invariantes de recuperación

1. **Último snapshot válido.** Solo se usa el snapshot que pasó verificación de integridad (hash del
   contenido + parse completo). Un snapshot truncado o corrupto se descarta y se cae al anterior válido;
   nunca se «repara» a medias ni se usa parcialmente.
2. **Replay desde `seq`.** Estado = último snapshot válido **+** replay de los eventos con
   `seq > snapshot.seq`, en orden estrictamente creciente. Un `seq` duplicado, salteado o fuera de orden es
   error de integridad y no se aplica.
3. **JSONL truncado.** Si la **última** línea del JSONL quedó incompleta por un corte de escritura, se
   descarta **solo esa línea** y se reanuda desde el último `seq` íntegro; las líneas anteriores se
   conservan. Un evento inválido que **no** sea la última línea se trata como corrupción (error de
   integridad), nunca se ignora en silencio.
4. **`leased`/`fetching` sin cierre.** Tras reinicio, una tarea en `leased` o `fetching` sin evento terminal
   se trata como `lease_expired` → `pending` (transición `01-dominio` §4.G). No se inventa `fetched`. El
   cuerpo a medio descargar se descarta y su archivo temporal se elimina.
5. **Idempotencia.** Reanudar dos veces con el mismo log produce el mismo conjunto de tareas pendientes y
   los mismos `task_id` (I-D10). Aplicar dos veces el mismo evento es no-op.
6. **No se adivina estado.** Toda transición tiene un evento previo (I-D5); sin evento no hay estado.

### 4.2 Compactación atómica

- Se escribe un snapshot nuevo con los estados terminales actuales y se publica con el mismo commit point
  que `atomicfile.Publish` (`temp → fsync → rename`, `internal/atomicfile/atomicfile.go:98`).
- Solo **tras** el `rename` exitoso se puede truncar el JSONL hasta el `seq` del snapshot. Antes del
  `rename`, el JSONL previo sigue siendo la verdad.
- Un fallo en cualquier paso deja el JSONL previo intacto y el snapshot nuevo sin publicar: nunca queda un
  estado mezclado ni un snapshot truncado reemplazando al válido.
- La compactación es idempotente: repetirla con el mismo estado produce el mismo snapshot lógico.
- Los eventos de procedencia **nunca** se descartan por compactación de frontier (viven en su propio almacén).

## 5. Snapshot y reproducibilidad

- Snapshot cada N eventos (N configurable) o al cerrar el run.
- La semilla de jitter de backoff se persiste en `run.json` del descubrimiento para que el replay sea
  reproducible; sin ella, dos replays con el mismo log podrían diferir en los tiempos de espera.
- El snapshot se valida por hash de contenido antes de usarse (§4.1); un snapshot viejo se conserva hasta que
  el nuevo esté confirmado por `rename`.

## 6. Relación con el journal D6 (sin cambios)

- El journal de validación conserva su esquema byte-compatible (`fase-1/03:246-261`).
- La frontier **no** escribe en `runs/` del validador.
- El descubrimiento puede escribir su propio `runs/<run_id>/` con `run.json` (semilla, config, presupuesto)
  y su propio log de frontier `frontier.jsonl`, **fuera** del journal de validación y de los informes
  publicados (`F0A/07:76` FD-07.1).

## 7. PR-07 — Cifrado de frontier: **RESUELTO (0600 documentado; cifrado opt-in no adoptado por defecto)**

Decisión:

1. **Baseline contractual: el archivo de frontier es operativo, `0600`, en un directorio `0700`, y se
   documenta como tal.** No es un artefacto publicable; nunca entra en informes ni en la exportación.
2. **Cifrado AES-GCM local (stdlib) queda documentado como opción opt-in** para operadores que lo exijan,
   con clave leída de variable de entorno, nunca persistida junto al archivo. **No se implementa ni se
   activa por defecto en esta fase**, porque no hay requerimiento de operador y añadirlo sin ese
   requerimiento sería superficie de fallo (gestión de clave) sin necesidad medida.
3. Reevaluación: si un operador exige cifrado, se activa el camino §7.2 en F2 bis con prueba de rotación de
   clave y de fallo de `crypto/rand` propagado como error.

Estado honesto: **0600 es el contrato; AES-GCM es una puerta documentada, cerrada por defecto.** Esto
coincide con `F0A/07:78` («No se adopta por defecto en esta fase») y con `F0A/11:103` (decisión abierta).

## 8. Seguridad del almacén

- Redacción por negación: las URLs de frontier/procedencia se guardan con la regla D6 (`F1/03:269-279`):
  userinfo, query, fragmento y todos los segmentos de ruta salvo el último inocuo, en `***`. La URL raw
  completa **no** se persiste en artefactos de run; solo la huella + forma redactada (D6,
  `AGENTS.md` / `fase-1/03` §6).
- Sin credenciales, cookies ni valores de cabecera en ningún artefacto.
- `0600`/`0700` verificados por prueba de permisos.
- Nombres de archivo por hash, nunca por URL (`F0A/11:22`).

## 9. Pruebas contractuales (Niveles 1–2)

| ID | Caso | Esperado |
|---|---|---|
| T-FRN-01 | Misma entrada, mismo `config_digest` | Mismo `task_id` |
| T-FRN-02 | Cambia `concurrency` | Mismo `task_id` |
| T-FRN-03 | Cambia `max_depth` | `task_id` distinto |
| T-FRN-04 | Reinicio con `leased` sin cierre | `lease_expired` → `pending` |
| T-FRN-05 | Snapshot truncado | No reemplaza al válido |
| T-FRN-06 | Compactación tras terminales | Estado actual idéntico, log reducido |
| T-FRN-07 | Permisos del archivo | `0600`; directorio `0700` |
| T-FRN-08 | Verificación de redacción | Sin userinfo/query/fragmento/segmentos en artefactos |
| T-FRN-09 | Replay doble | Mismo conjunto de tareas, sin duplicar trabajo |
| T-FRN-10 | Reinicio tras `fetching` | Se reencola, no se pierde ni duplica |
| T-FRN-11 | JSONL con última línea truncada | Se descarta solo esa línea; se reanuda desde el último `seq` íntegro |
| T-FRN-12 | JSONL con línea corrupta intermedia | Error de integridad; no se ignora en silencio |
| T-FRN-13 | Fallo durante compactación | JSONL previo intacto; snapshot nuevo sin publicar; sin estado mezclado |
