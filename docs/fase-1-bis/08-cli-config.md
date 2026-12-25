# 08 — CLI y configuración

**FASE 1 BIS — CONTRATO IMPLEMENTADO (v0.5.0, publicada 2026-12-24).** `discover` está implementado en
`internal/cli/discover.go`; `scan`, `xtream` y `version` conservan su contrato. Las claves `discovery.*`
descritas abajo están implementadas y validadas en `internal/config/discovery.go`; la sección §7 registra
la superficie vigente.

## 1. PR-06 — Nombres de comandos y claves: **RESUELTO**

### 1.1 Superficie existente (congelada)

`iptvscan scan --input <ruta|URL> [...]`, `iptvscan xtream --host --user --password-env|--password-stdin`,
`iptvscan version`; flags de `scan`: `--epg --output --config --include-warnings/--strict --strict-sources
--jobs --per-host --timeout` (`F1/03:102-114`). Nada de esto se toca.

### 1.2 Subcomando nuevo propuesto: `discover`

```
iptvscan discover [--config <archivo>] [--providers <id,id>] [--out <archivo>] [--dry-run]
```

Decisión: **`discover` es un subcomando separado, no una bandera de `scan`.**

Justificación de coherencia:

| Razón | Detalle |
|---|---|
| Responsabilidad distinta | `scan` valida fuentes aportadas; `discover` busca fuentes. Mezclarlas confundiría el contrato D5. |
| Salida distinta | `discover` produce candidatos y un run de descubrimiento; `scan` produce un M3U validado. |
| Estado distinto | `discover` opera sobre frontier/procedencia; `scan` sobre el journal de validación. |
| Reutiliza lo común | `discover` puede terminar alimentando `scan` con `SourceKind=discovered` al integrar. |

`discover` **no** valida canales por sí mismo en F2 bis: descubre y encola para validación. Su salida es
un informe de descubrimiento + candidatos listos para ingesta (`07-integracion` §6).

### 1.3 Precedencia de configuración (resuelve contradicción F0A vs F1)

Fase 0 ampliada decía «CLI > entorno > archivo > defaults» (`F0A/12:90`); Fase 1 v1 decía «flag de CLI >
`--config` > default», sin entorno (`F1/03:21`). Contradicción directa.

Decisión: **manda la orden del propietario (S20), que ratifica la precedencia de cuatro niveles.** El
contrato de descubrimiento adopta:

| Nivel | Aplica a | Orden |
|---|---|---|
| Flag de CLI | Comportamiento | 1 (gana) |
| Variable de entorno | Comportamiento y secretos | 2 |
| `--config` archivo | Comportamiento | 3 |
| Default documentado | Comportamiento | 4 (pierde) |

Variables de entorno de comportamiento del descubrimiento: `IPTVSCAN_DISCOVERY_*` (p. ej.
`IPTVSCAN_DISCOVERY_MAX_DOCUMENTS`), coherentes con el prefijo del producto. Los secretos (`auth=env-var`)
usan su propia variable declarada por el proveedor y **nunca** van en flag de CLI (aparecería en `ps`) ni
en archivo de config.

Razón de la jerarquía: la orden del propietario (`S20`) es autoridad vigente y fija explícitamente «CLI >
entorno > archivo > defaults»; prevalece sobre el contrato histórico de Fase 1 v1, que era más restrictivo
porque no contemplaba descubrimiento. Se documenta el cambio de precedencia respecto de F1 v1 como
**ratificado por el propietario**, no como reinterpretación.

Nota de alcance: esta precedencia aplica al subcomando `discover`. El CLI de validación existente
(`scan`, `xtream`) mantiene su comportamiento; no se le impone la nueva jerarquía en esta fase («No cambies
el CLI actual», S20).

### 1.4 Claves de configuración del descubrimiento

Grupo nuevo `discovery.*` (separado de los grupos de validación de F1):

| Clave | Tipo | Default | Estado |
|---|---|---|---|
| `discovery.providers` | lista opcional de ids | vacío = todos los adaptadores registrados | implementado |
| `discovery.max_candidates` | int | 1000 | propuesta |
| `discovery.max_depth` | int | 3 | propuesta (`03` §3) |
| `discovery.max_documents` | int | 500 | propuesta |
| `discovery.max_documents_per_provider` | int | 200 | propuesta |
| `discovery.max_documents_per_domain` | int | 50 | propuesta |
| `discovery.max_hosts` | int | 100 | propuesta |
| `discovery.max_repositories` | int | 8 | **Fase 4 (aditivo)**: repositorios expandidos por árbol; ver `docs/operatividad/extension-contrato-fase-4.md` |
| `discovery.max_repository_files` | int | 50 | **Fase 4 (aditivo)**: listas tomadas de cada árbol |
| `discovery.max_channels` | int | 50 | **Fase 4 (aditivo)**: canales entregados al validador; `totals.channels_extracted` conserva el total |
| `discovery.concurrency` | int | 8 | propuesta |
| `discovery.per_host` | int | 2 | propuesta |
| `discovery.request_timeout` | duración | 10s | propuesta; timeout de una solicitud individual |
| `discovery.stall_timeout` | duración | 30s | **v0.4.1 (aditivo)**: inactividad máxima entre latidos del watchdog del crawler; `0` usa 30s, si se especifica debe estar en `20ms–5m`. El latido se deriva como `stall_timeout/4` (tope 200ms), siempre menor que el watchdog efectivo; distinto de `request_timeout` |
| `discovery.provider_timeout` | duración | 300s | propuesta |
| `discovery.run_timeout` | duración | 30m | propuesta |
| `discovery.max_document_bytes` | int64 | 10485760 | propuesta; techo de **descompresión** |
| `discovery.max_wire_bytes` | int64 | 10485760 | propuesta; techo de red/**comprimido** |
| `discovery.max_parser_nodes` | int | 100000 | propuesta; techo de **memoria del parser** |
| `discovery.max_references` | int | 500 | propuesta |
| `discovery.max_redirects` | int | 5 | propuesta |
| `discovery.retry_max_attempts` | int | 3 | propuesta |
| `discovery.retry_backoff` | objeto | `{base:1s,factor:2,jitter:0.2,cap:30s}` | propuesta |
| `discovery.robots_cache_ttl` | duración | 1h | propuesta |
| `discovery.allowed_schemes` | lista | `["http","https"]` | propuesta; **solo restrictivo** (no puede incluir otros esquemas) |
| `discovery.allowed_content_types` | lista | lista cerrada (§`03` §5) | propuesta; **solo restrictivo** |
| `discovery.web_indexes` | lista de URLs http(s) | vacío | **implementado (v0.5.0)**: activa `webindex` (índices, directorios, catálogos, blogs, foros, documentos públicos) |
| `discovery.web_search_url` | URL http(s) plantilla | vacío | **implementado (v0.5.0)**: activa `websearch`; admite `{q}` y opcional `{page}` |

**Claves deliberadamente ausentes**:

- **`discovery.respect_robots`** — eliminada. Respetar `robots.txt` es propiedad del contrato, no opción
  (`03-crawler` §4.1).
- **`export.policy`** — **rechazada**. F0A la inventó (`F0A/12:116`) pero es redundante con
  `export.include_warnings` (F1) y arriesga un segundo control de exportación junto a D5. El único control
  de exportación es D5: `export.include_warnings` + `--include-warnings`/`--strict` (`F1/02:207-209`). El
  descubrimiento **no** añade otra política.

### 1.5 Coherencia de nombres

- Prefijo `discovery.` para todo lo del motor de descubrimiento; no se mezcla con grupos de validación
  (`transport`, `retry`, `jobs`, `limits`, `validate`, `export`, `journal`).
- Nombres en `snake_case` como el resto de F1.
- El contraste con F1 (`transport.max_redirects`=10 vs `discovery.max_redirects`=5) es **intencional y
  documentado**: son dos objetos distintos (fetch de validación vs. crawl de descubrimiento). No se
  reconcilian a un solo valor; cada capa tiene su ceiling (contradicción #16 resuelta por separación, no por
  unificación).

## 2. Validación de configuración

- Clave desconocida ⇒ error de configuración, exit `2` (igual que el validador, `internal/config`).
- `discovery.providers` con id vacío o duplicado ⇒ error de configuración. Los ids desconocidos se rechazan
  al construir el registro (el registro es la fuente del universo de adaptadores).
- `discovery.web_indexes` y `discovery.web_search_url` exigen URL http(s) absolutas; un valor inválido ⇒
  error de configuración.
- `auth=env-var` sin la variable presente ⇒ el proveedor arranca `unavailable`, no aborta el run.
- `auth=token-file` inexistente ⇒ `unavailable` con `reason=auth_required`.
- Un proveedor `disabled` en config no se instancia.

## 3. Salidas y exit codes de `discover`

Reutiliza la convención del validador (`F1/03:128-133`):

| Código | Significado |
|---|---|
| `0` | Run completado (aunque no haya hallado candidatos) |
| `1` | Fallo operativo: todos los proveedores fallaron |
| `2` | Error de uso o de configuración |
| `3` | Cancelado por señal |

Un run que descubre cero candidatos es **éxito** (código `0`), no error: es un resultado, no un fallo
(I-D11 análogo para descubrimiento).

## 4. `--dry-run`

`discover --dry-run` recorre proveedores y muestra **qué consultas ejecutaría** y con qué presupuesto, sin
descargar documentos ni escribir frontier. Útil para verificar credenciales y cuotas antes de un run real.

## 5. PR-13 — `AllowLocalDir`: **RESUELTO como decisión de alcance**

`AllowLocalDir` existe declarado y nunca se lee (`F0A/16:43`). Decisión: **pertenece a la siembra por
directorio del modo manual, no al descubrimiento.** En Fase 1 bis se resuelve declarándolo fuera del
alcance del descubrimiento: el descubrimiento no lee directorios locales (su dominio es Internet). Se deja
como promesa del modo manual a implementar o eliminar en su propia fase; **no** se "arregla" agregándole un
productor ficticio en el descubrimiento, que sería una interfaz engañosa más (como `SourceDirect` y
`Exportable` ya son).

## 6. Pruebas contractuales (Nivel 1–2)

| ID | Caso | Esperado |
|---|---|---|
| T-CLI-01 | `discover` sin `discovery.providers` explícito | Usa todos los adaptadores registrados (`BuildAll`: `github`, `gitlab`, `hn`, `iptvindex`, `webindex`, `websearch`), no un array vacío fijo; exit `0` con inventario y requisitos |
| T-CLI-02 | Clave desconocida | Exit `2`, mensaje claro |
| T-CLI-03 | `--config` + flag | Flag gana |
| T-CLI-03b | Entorno + `--config` | Entorno gana sobre archivo |
| T-CLI-03c | Flag + entorno | Flag gana sobre entorno |
| T-CLI-04 | Secreto por flag | Rechazado (solo env-var/token-file) |
| T-CLI-05 | `auth=env-var` sin variable | Proveedor `unavailable`, run sigue |
| T-CLI-06 | Todos los proveedores caídos | Exit `1` |
| T-CLI-07 | Cero candidatos | Exit `0`, run válido |
| T-CLI-08 | `--dry-run` | No descarga, no escribe frontier |
| T-CLI-09 | `export.policy` en config | Error: clave desconocida |
| T-CLI-10 | `discovery.respect_robots` en config | Error: clave desconocida (robots incondicional) |

## 7. Superficie implementada en F2B-09 (2026-12-15)

Esta sección registra lo que el binario **ejecuta hoy**, no una intención. No cambia los contratos de
arriba: los completa.

```
iptvscan discover [--config <json>]
                  [--providers github,gitlab,hn,iptvindex | --provider github ...]
                  [--out <json> | --report <json>]
                  [--export <m3u>]
                  [--dry-run]
                  [--resume <run_id>]
                  [--include-warnings | --strict]
```

- **Sin `--input`, sin lista y sin URL inicial.** Si `discovery.seeds` está vacío, el motor de consultas
  genera variantes deterministas desde los términos por defecto (`iptv`, `m3u`, `lista iptv`,
  `iptv playlist`, `xtream codes`, `iptv-org`) y sus formatos (`m3u`, `m3u8`, `playlist`), deduplicadas y
  acotadas. Con semillas explícitas se usan literalmente, en orden, sin expansión.
- **Registro de capacidades, no lista fija**: al arrancar, `discover` registra los seis adaptadores
  (`github`, `gitlab`, `hn`, `iptvindex`, `webindex`, `websearch`); sin `discovery.providers` se enumeran y
  evalúan todos. Cada proveedor reporta su disponibilidad y requisitos:
  - `ready` (operativos sin configuración): `github`, `gitlab`, `hn`, `iptvindex`.
  - `configuration_required`: `webindex` sin `discovery.web_indexes` y `websearch` sin
    `discovery.web_search_url`. Se reportan con el requisito exacto y no se ejecutan.
  - `ready_with_configuration`: `webindex`/`websearch` con su requisito declarado; se ejecutan.
  - Un proveedor `disabled`/`degraded`/`unavailable` o con error de inicialización permanece visible en el
    inventario. Una cuota agotada (`quota_exhausted`) corta solo las consultas restantes de ese proveedor;
    el resto continúa.
- **Métricas explícitas**: `report.json` publica `metrics` con `queries_executed`, `physical_downloads`,
  `processed_documents`, `unique_sources`, `extracted_channels`, `unique_channels`, `validated_channels` y
  `exported_channels`; desde v0.5.1 añade `queries_effective`, `queries_cached`, `extracted_unique_channels`,
  `duplicate_channels`, `limited_channels` y `emitted_channels`. Cada proveedor reporta además `downloads`,
  `processed_documents`, `effective_queries`, `cached_queries`, `channels`, `unique_channels`, capacidades,
  disponibilidad, requisitos y error de inicialización. El índice `iptvindex` descarga y procesa su URL una
  vez por run aunque varias consultas generadas la reutilicen; la extracción cacheada se contabiliza una
  sola vez (`queries_effective` frente a `queries_cached`). `unique_channels` cuenta huellas únicas en
  todos los `ChannelReport` (incluidos descartados/limitados), no exportables.
- **Deduplicación exacta (F-04, v0.5.1):** las entradas repetidas con la misma URL efectiva, headers y
  `tvg-id` se validan una sola vez; cada aparición conserva procedencia en el journal
  (`meta.duplicate_url`) y el resumen separa apariciones, únicas y validadas. El CLI de descubrimiento
  informa `duplicados exactos reutilizaron veredicto: N (entradas N, únicas N)`.
- **W3U y `--strict-sources` (F-07, v0.5.1):** una fuente W3U se reporta con estado de fuente `unsupported`
  y aviso `w3u.unsupported` («no soportada»), no suma a `sources_failed`, no marca `partial` y no bloquea
  `--strict-sources`; un fallo real junto a W3U sí bloquea. Una fuente truncada por `MaxBytes` siempre se
  marca `truncated` aunque no se extraigan canales (F-10).
- **Variables de entorno**: `IPTVSCAN_DISCOVERY_WEB_INDEXES` (lista separada por comas) e
  `IPTVSCAN_DISCOVERY_WEB_SEARCH_URL` siguen la misma precedencia CLI > entorno > archivo > defaults que
  el resto de claves `IPTVSCAN_DISCOVERY_*`.
- **BFS real**: un candidato y una referencia extraída siguen el mismo camino (`admit` → `enqueue` →
  `drain` → `fetch` → `consumeDocument`). La frontier es la cola persistente; cada desenlace se registra.
- **`--resume <run_id>`**: reabre `run.json`, exige que el `config_digest` coincida y reutiliza la semilla de
  backoff. D6 prohíbe persistir URLs completas, así que se **reconsultan los proveedores** y se saltan las
  tareas ya terminales por `task_id` recomputado. No se leen URLs del disco.
- **`--report`** es alias de `--out`: la ruta del informe JSON. Por defecto
  `<state_dir>/<run_id>/report.json`.
- **Validación y exportación**: los canales descubiertos se añaden (`app.Options.Channels`) al mismo
  pipeline L0–L5, clasificación, journal y exportación del validador. `--export` fija el M3U; por defecto
  `export.output` (`ListaIPTV.m3u`). Rige D5 sin excepciones: `FUNCIONAL` por defecto,
  `--include-warnings` añade `FUNCIONAL CON ADVERTENCIAS`, `--strict` incompatible (exit `2`).
- **Cero canales no es error**: el descubrimiento informa y termina en `0`; sin canales no hay nada que
  validar ni exportar.

**Limitación verificada del detector de carreras (`-race`):** en este entorno Ubuntu ARM64 bajo PRoot/Termux
el toolchain es `go1.27.4 android/arm64` y rechaza `-race`; el cruce a `linux/arm64` con `gcc` compila pero
ThreadSanitizer aborta porque Android/PRoot expone VMA de 39 bits y el detector exige 48 bits. No se ha
ejecutado `-race` sobre el candidato local `fix/v0.4.1-watchdog-channels`, N-04 permanece PENDING y las
pruebas deterministas de concurrencia **no sustituyen** a TSAN. Detalle en
`docs/operatividad/bloqueo-race-arm64.md`.

Pruebas: `internal/discovery/queries_test.go`, `gitlab_test.go`, `run_test.go` (BFS y reanudación),
`capability_test.go` (registro, disponibilidad, requisitos, reanudación por cuota, deduplicación del índice,
crawler alimentado por mecanismos distintos), `real_network_test.go` (gated por `IPTVSCAN_REAL_NETWORK=1`;
GitHub, GitLab, Hacker News e índice público), `internal/e2e/autonomous_test.go`
(sin entrada → proveedor → BFS → L5 → M3U exportado), `internal/e2e/phase041_test.go` (ocho métricas) e
`internal/cli/discover_test.go`.
