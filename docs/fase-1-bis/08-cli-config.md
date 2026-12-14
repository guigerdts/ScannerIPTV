# 08 — CLI y configuración

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** Los subcomandos y claves de este documento
**no existen** todavía. `scan`, `xtream` y `version` sí existen (`internal/cli/cli.go:47-70`) y **no
cambian**.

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
| `discovery.providers` | lista de ids habilitados | vacío | propuesta |
| `discovery.max_candidates` | int | 1000 | propuesta |
| `discovery.max_depth` | int | 3 | propuesta (`03` §3) |
| `discovery.max_documents` | int | 500 | propuesta |
| `discovery.max_documents_per_provider` | int | 200 | propuesta |
| `discovery.max_documents_per_domain` | int | 50 | propuesta |
| `discovery.max_hosts` | int | 100 | propuesta |
| `discovery.concurrency` | int | 8 | propuesta |
| `discovery.per_host` | int | 2 | propuesta |
| `discovery.request_timeout` | duración | 10s | propuesta |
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
- `discovery.providers` con un id no declarado ⇒ error de configuración.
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
| T-CLI-01 | `discover` sin providers | Array vacío, exit `0` |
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
