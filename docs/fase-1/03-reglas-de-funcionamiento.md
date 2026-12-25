# Fase 1 — Reglas de funcionamiento

> **ESTADO HISTÓRICO (Fase 1, 2026-12-13).** Documento aprobado como contrato de validación; las
> referencias a A16/A17 y a pendientes externos reflejan la fecha. **ESTADO VIGENTE (2026-12-16):** A16
> se retiró como criterio y A17 no es criterio; la compatibilidad se verifica con el contrato M3U propio y
> la importación en un reproductor externo es opcional del operador. Ver `README.md` y `SPEC.md` §31.

Todo parámetro mencionado aquí es **configuración con default documentado**, no constante oculta (R8, R9).
Ningún valor se considera validado con fuentes reales: los defaults son puntos de partida medibles.

Revisión 2 (auditoría de Fase 1): esquema de configuración completo con validación previa, política de
reintentos unificada, tope global de procesos multimedia, redacción por denegación, orden determinista con
`Seq`, política de fuentes múltiples y estado explícito de W3U.

## 1. Configuración

Formato JSON, carga opcional con `--config`. Se valida **antes de escanear**: si algo falla, no se crea
directorio de corrida, no se abre red y no se publica artefacto.

Reglas generales:

- Clave desconocida en cualquier sección → error de configuración, salida `2`, con el nombre exacto.
- Tipo incorrecto (p. ej. `"workers": "8"`) → error, sin coerción implícita.
- Valor fuera de rango → error con sección, clave, valor recibido y rango admitido.
- Relación inválida entre parámetros → error nombrando ambos campos.
- Precedencia: flag de CLI > `--config` > default.
- El journal guarda la configuración **efectiva** redactada, nunca el archivo crudo ni valores secretos.

### 1.1 Esquema completo

| Clave | Tipo | Default | Rango / relación | Si es inválido |
|---|---|---|---|---|
| `detect.min_confidence` | float | `0.8` | `0 < x ≤ 1` | error de configuración |
| `transport.dns_timeout` | duración | `5s` | `> 0` y `≤ retry.total_timeout` | error |
| `transport.connect_timeout` | duración | `5s` | `> 0` y `≤ retry.total_timeout` | error |
| `transport.read_timeout` | duración | `10s` | `> 0` y `≤ retry.total_timeout` | error |
| `transport.tls_timeout` | duración | `5s` | `> 0` y `≤ retry.total_timeout` | error |
| `transport.max_redirects` | int | `10` | `0–20` | error |
| `transport.keep_alive` | bool | `true` | — | error de tipo |
| `transport.allow_loopback` | bool | `false` | solo pruebas locales; nunca por flag de CLI | error de tipo |
| `retry.max_attempts` | int | `3` | `1–10` (1 = sin reintentos) | error |
| `retry.base` | duración | `500ms` | `> 0` y `≤ retry.cap` | error |
| `retry.cap` | duración | `8s` | `> 0` | error |
| `retry.total_timeout` | duración | `60s` | `> 0` | error |
| `retry.seed` | int64 | `0` | cualquier entero | error de tipo |
| `jobs.workers` | int | `8` | `1–64` | error |
| `jobs.per_host` | int | `2` | `≥ 1` y `≤ jobs.workers` | error |
| `jobs.queue` | int | `32` | `1–4096` | error |
| `jobs.stall_timeout` | duración | `15s` | `> 0` | error |
| `jobs.media_procs` | int | `2` | `≥ 1` y `≤ jobs.workers` | error |
| `limits.manifest_bytes` | int64 | `8388608` (8 MiB) | `> 0` | error |
| `limits.segment_bytes` | int64 | `4194304` (4 MiB) | `> 0` y `≤ limits.channel_bytes` | error |
| `limits.channel_bytes` | int64 | `25165824` (24 MiB) | `≥ limits.manifest_bytes` | error |
| `limits.max_entries` | int | `200000` | `> 0` | error |
| `limits.probe_output_bytes` | int64 | `262144` (256 KiB) | `> 0` | error |
| `limits.sniff_bytes` | int64 | `32768` (32 KiB) | `> 0` | error |
| `limits.probe_prefix_bytes` | int64 | `262144` (256 KiB) | `> 0` | error |
| `limits.direct_min_sample_bytes` | int64 | `2048` (2 KiB) | `> 0` | error |
| `limits.max_manifest_segments` | int | `10` | `> 0` | error |
| `validate.advance_window` | duración | `2s` | `1s–15s` | error |
| `validate.advance_window_max` | duración | `20s` | `≥ validate.advance_window` | error |
| `validate.advance_min_media` | duración | `1s` | `> 0` y `≤ validate.advance_window` | error |
| `validate.advance_min_units` | int | `2` | `2–10` | error |
| `validate.stability_window` | duración | `10s` | `≥ validate.advance_window` | error |
| `validate.min_tracks` | int | `1` | `1–8` | error |
| `validate.decode_error_ratio` | float | `0.05` | `0 ≤ x ≤ 1`; umbral máximo de `E_t / U_t` **por pista**, no de un ratio global | error |
| `validate.decode_sample_packets` | int | `200` | `50–300` y `limits.probe_output_bytes ≥ 1024 × validate.decode_sample_packets` | error |
| `validate.decode_min_packets` | int | `10` | `5–validate.decode_sample_packets` | error |
| `validate.slow_start_threshold` | duración | `5s` | `> 0` y `< min(transport.read_timeout, retry.total_timeout)` | error |
| `validate.measure_slack` | duración | `1s` | `> 0` | error |
| `storage.path` | string | `"catalog/scanneriptv.db"` | no vacío; archivo 0600 y directorio 0700 | error |
| `storage.busy_timeout` | duración | `5s` | `> 0` y `≤ 60s` | error |
| `storage.retention_days` | int | `30` | `1–3650` | error |
| `health.failure_threshold` | int | `3` | `1–100` | error |
| `health.window` | duración | `24h` | `> 0` y `≤ 720h` | error |
| `health.limit` | int | `10` | `1–10000` | error |
| `health.timeout` | duración | `30s` | `> 0` y `≤ 10m` | error |
| `epg.max_channels` | int | `10000` | `1–1000000` | error |
| `epg.max_programmes` | int | `100000` | `1–10000000` | error |
| `epg.max_field_bytes` | int | `512` | `16–4096` | error |
| `epg.retention_days` | int | `7` | `1–365` | error |
| `epg.match_by_name` | bool | `true` | — | error de tipo |
| `epg.match_confidence` | float | `0.8` | `0 ≤ x ≤ 1` | error |
| `export.include_warnings` | bool | `false` | `--strict` lo fuerza a `false` | error de tipo |
| `export.output` | string | `"ListaIPTV.m3u"` | no vacío; ruta escribible | error |
| `journal.dir` | string | `"runs"` | no vacío; ruta escribible | error |
| `journal.keep_runs` | int | `5` | `1–100` | error |
| `journal.state` | bool | `false` | — | error de tipo |
| `ffprobe.path` | string | `"ffprobe"` | no vacío; se verifica ejecutable si se necesita L4 | error en L4, `indeterminate` por canal |

`validate.min_tracks` es el mínimo de pistas decodificables para que L4 cuente: por debajo, el canal queda
`indeterminate`. No se confunde con `play.track_missing`, que aplica cuando el manifiesto declara más pistas
de las que decodifican pero se alcanza ese mínimo.

`transport.allow_loopback` existe por una razón concreta: las pruebas de integración usan servidores mock en
`127.0.0.1`. Con el default `false`, la guarda SSRF rechaza loopback, RFC1918, link-local, multicast y
`169.254.169.254` antes de conectar y revalida en cada redirección. Solo un archivo de configuración de
prueba lo activa; no hay flag de CLI que lo haga, para que un usuario no pueda desactivar la guarda por
error.

`jobs.media_procs` es el **tope global de procesos multimedia**: acota cuántos `ffprobe` pueden estar vivos
a la vez en todo el proceso. No se confunde con `jobs.workers` (tareas), ni con `jobs.per_host` (HTTP por
proveedor). Valor inicial `2` por ser conservador, **pendiente de benchmark**: la medición de Fase 0 da
1,85× de aceleración con 8 procesos, lo que no permite afirmar un óptimo. Se documenta como propuesta, no
como valor medido.

```json
{
  "detect":   { "min_confidence": 0.8 },
  "transport": { "dns_timeout": "5s", "connect_timeout": "5s", "read_timeout": "10s",
                 "tls_timeout": "5s", "max_redirects": 10, "keep_alive": true,
                 "allow_loopback": false },
  "retry":    { "max_attempts": 3, "base": "500ms", "cap": "8s", "total_timeout": "60s", "seed": 0 },
  "jobs":     { "workers": 8, "per_host": 2, "queue": 32, "stall_timeout": "15s", "media_procs": 2 },
  "limits":   { "manifest_bytes": 8388608, "segment_bytes": 4194304,
                 "channel_bytes": 25165824, "max_entries": 200000, "probe_output_bytes": 262144,
                 "sniff_bytes": 32768, "probe_prefix_bytes": 262144,
                 "direct_min_sample_bytes": 2048, "max_manifest_segments": 10 },
  "validate": { "advance_window": "2s", "advance_window_max": "20s", "advance_min_media": "1s",
                 "advance_min_units": 2, "stability_window": "10s",
                 "min_tracks": 1, "decode_error_ratio": 0.05,
                 "decode_sample_packets": 200, "decode_min_packets": 10,
                 "slow_start_threshold": "5s", "measure_slack": "1s" },
  "storage":  { "path": "catalog/scanneriptv.db", "busy_timeout": "5s", "retention_days": 30 },
  "health":   { "failure_threshold": 3, "window": "24h", "limit": 10, "timeout": "30s" },
  "epg":      { "max_channels": 10000, "max_programmes": 100000, "max_field_bytes": 512,
                "retention_days": 7, "match_by_name": true, "match_confidence": 0.8 },
  "export":   { "include_warnings": false, "output": "ListaIPTV.m3u" },
  "journal":  { "dir": "runs", "keep_runs": 5, "state": false },
  "ffprobe":  { "path": "ffprobe" }
}
```

`validate.slow_start_threshold` se mide por intento según doc 02 §4.1: desde el inicio del intento
HTTP(S) exitoso, antes de DNS/conexión/TLS, hasta el primer byte del cuerpo de la respuesta 2xx final,
incluidas sus redirecciones internas. El presupuesto de la secuencia de sniff es compartido por
reintentos y backoff (`min(transport.read_timeout, retry.total_timeout)`); la relectura completa de un
manifiesto no actualiza el TTFB. Un timeout, un error de red o un intento agotado conserva su estado y
no emite `play.slow_start`; la advertencia solo se incorpora si el canal alcanza L5.

La medición de errores de decodificación usa una única invocación de ffprobe por canal sobre un archivo
local (`-protocol_whitelist file`) y lee `streams` junto con `packets_and_frames` o, en su defecto,
`packets` y `frames` de la salida JSON. `stderr` se acota a 4 KiB y se descarta sin interpretarse; un
exceso de `stdout` produce un resultado tipado (`ProbeResult.OutputTruncated`) sin `format_error`. El
ratio `E_t / U_t` es por pista con `U_t ≥ validate.decode_min_packets`, no global. `play.track_unobserved`
es un código nuevo de nivel L4 para una pista A/V presente en `streams` con `F_t = 0`, distinto de
`play.track_missing` (pista declarada en un maestro HLS ausente de la evidencia L4).

## 2. Interfaz de línea de comandos

```text
iptvscan scan --input <ruta|URL> [--input ...] [--epg <xml>]
              [--output <archivo>] [--config <json>]
              [--include-warnings | --strict] [--strict-sources]
              [--jobs N] [--per-host N] [--timeout <dur>]

iptvscan xtream --host <host> --user <usuario>
                --password-env <VAR>   # o --password-stdin
                [--output <archivo>] [--config <json>]
                [--include-warnings | --strict] [--strict-sources]

iptvscan catalog init [--config <json>]
iptvscan catalog import --dir <corrida> [--config <json>]
iptvscan catalog query (channels|observations|counts|integrity) [flags] [--config <json>]
iptvscan health run [--limit N] [--config <json>]
iptvscan health query [--channel <id>] [--limit N] [--config <json>]
iptvscan epg import --file <guia.xmltv> [--config <json>]
iptvscan epg match [--limit N] [--config <json>]
iptvscan epg query [--channel <id>] [--from <RFC3339>] [--to <RFC3339>] [--limit N] [--config <json>]
iptvscan export --from-catalog [--output <m3u>] [--include-warnings | --strict]
                 [--use-health] [--epg-required] [--group <nombre>] [--limit N] [--config <json>]
iptvscan version
```

Reglas:

- La contraseña Xtream nunca es un argumento posicional ni un flag con valor: se lee de una variable de
  entorno o de stdin. No se imprime, no se registra, no aparece en `run.json`.
- `--input` es repetible; cada entrada se detecta por contenido y se procesa en el orden dado.
- `--include-warnings` y `--strict` juntos → salida `2`, sin escanear.
- `--strict-sources`: cualquier fuente que falle a nivel de fuente aborta la corrida (salida `1`, sin
  artefacto). Sin este flag, una fuente fallida no impide publicar los canales de las fuentes sanas (§2.2).
- Sin `--output`, se usa `export.output` (`ListaIPTV.m3u`).

Códigos de salida:

| Código | Significado |
|---|---|
| `0` | Artefacto publicado con ≥ 1 canal exportable. Puede ser una corrida **parcial**; se marca como tal |
| `1` | Sin artefacto: cero canales exportables, fallo operativo, o una fuente fallida con `--strict-sources` |
| `2` | Error de uso o de configuración; no se escaneó nada |
| `3` | Cancelado antes del rename (SIGINT/SIGTERM): sin artefacto publicado. Si la señal llega después del rename, el artefacto queda publicado y no se revierte (G-2, política vigente en `README.md` §11) |

Nunca se publica una lista vacía como éxito. Cero canales es `1`, con el resumen por estado en stderr. Si
el motivo es que todos los canales quedaron en `functional_with_warnings`, el mensaje indica cuántos y
sugiere `--include-warnings`; no se cambia la política por decisión propia del programa.

### 2.1 Fuentes múltiples: contrato de resultado

Cada fuente produce un `SourceResult` independiente:

| Campo | Significado |
|---|---|
| `SourceID` | tipo, etiqueta redactada y digest; nunca la URL en claro |
| `Entries` | entradas leídas |
| `Exportable` | canales que superaron la política |
| `State` | estado de la fuente: `ok`, `truncated`, `auth_error`, `format_error`, `network_error`, `empty` |
| `Err` | error tipado si la fuente falló como unidad |

Reglas:

- Las fuentes se procesan en el orden de la línea de comandos; dentro de cada fuente, se respeta el orden
  de entrada.
- Un fallo de fuente **no** cancela las demás. La cancelación por señal sí cancela todo (salida `3`).
- Una fuente con autenticación rechazada no se reintenta; se registra como `auth_error` y se continúa.
- Una fuente malformada o inaccesible se registra como `format_error`/`network_error` y se continúa.
- Una fuente que produce cero canales exportables no es un error por sí misma: se registra `empty`.
- Una fuente que falla **a mitad de lectura** (conexión cortada, límite alcanzado, manifiesto truncado) se
  registra como `truncated`. Las entradas ya leídas se validan y pueden exportarse, pero la corrida queda
  marcada como parcial: una lista incompleta nunca se presenta como completa.

### 2.2 Publicación parcial

- Se publica un artefacto parcial cuando ≥ 1 canal es exportable y ≥ 1 fuente falló como unidad o quedó
  `truncated`.
- Se identifica **siempre** en tres lugares: línea `PARTIAL` en stderr con fuentes fallidas o truncadas,
  campo `"partial": true` en `summary.json`, y `"sources_failed"`/`"sources_truncated"` con sus `SourceID`.
- Un resultado parcial nunca se describe como corrida completa. El `run.json` conserva el detalle.
- Con `--strict-sources`, una fuente fallida o truncada impide publicar: salida `1`, sin artefacto.
- **Formato no soportado (v0.5.1, F-07):** una fuente W3U se reporta con estado `unsupported` y aviso
  preciso (`w3u.unsupported`, «no soportada»); no es un fallo de red, no suma a `sources_failed`, no marca la
  corrida como parcial y no bloquea `--strict-sources`. Un fallo real de otra fuente sí lo hace.
- **Truncamiento sin canales (v0.5.1, F-10):** una fuente cortada por `MaxBytes` conserva estado
  `truncated` y error/diagnóstico asociado aunque no se haya podido extraer ningún canal; no se presenta
  como vacía ni completa.
- Si cero canales son exportables, no hay artefacto aunque la corrida haya procesado fuentes sanas: `1`.

## 3. Reintentos

La política es una sola, compartida por estados y funcionamiento. `404` y `410` **no** se reintentan.

| Respuesta / causa | `ErrorClass` | ¿Reintenta? | Nota |
|---|---|---|---|
| DNS `NXDOMAIN` | `dns` | No | Nombre inexistente es permanente |
| DNS `SERVFAIL` / timeout | `dns` | Sí | Hasta `retry.max_attempts` |
| Connect rechazado / reset | `connect` | Sí | Transitorio |
| TLS: certificado inválido o hostname | `tls` | No | No hay bypass automático (R11) |
| TLS: handshake interrumpido | `tls` | Sí | Transitorio |
| `400` | `http_status` | No | Petición inválida |
| `401`, `403` | `auth` | No | Credenciales o autorización |
| `404`, `410` | `http_status` | No | Persistente → `unavailable` |
| `408`, `425` | `timeout` | Sí | Transitorio explícito |
| `429` | `http_status` | Sí | Respeta `Retry-After` si cabe en `retry.total_timeout` |
| `451` | `unsupported` | No | Restricción legal → `incompatible` |
| `500`, `502`, `503`, `504` | `http_status` | Sí | Error del proveedor |
| Otro `4xx` | `http_status` | No | No se adivina |
| `3xx` en bucle | `http_status` | No | `network_error` tras `transport.max_redirects` |
| Desconexión antes de recibir bytes | `connect` | Sí | Reintento completo |
| Desconexión con cuerpo incompleto | `network_error` | Sí | Se repite la petición completa, no se reanuda |
| Límite de bytes excedido | `limit` | No | `format_error` |
| Formato inválido / DRM / esquema prohibido | `format` / `unsupported` | No | Termina el canal |

Reglas:

- Backoff con jitter completo: `sleep = rand(0, min(cap, base × 2^(n-1)))`, con `rand` sembrado por
  `retry.seed` para reproducibilidad.
- `Retry-After` admite segundos y fecha HTTP. Si el valor excede `retry.total_timeout`, no se espera: el
  canal termina como `network_error`.
- `retry.total_timeout` acota la suma de intentos por canal, no cada intento.
- Un fallo no reintentable no consume intentos.
- Un reintento posterior a obtener L4 **no** vuelve a invocar ffprobe: reanuda la medición en L5 con la
  evidencia ya obtenida. D3 se mantiene: una invocación de ffprobe por canal y corrida.

## 4. Concurrencia y cancelación

Tres límites distintos, que no se sustituyen entre sí:

| Límite | Parámetro | Default | Qué acota |
|---|---|---|---|
| Tareas en vuelo | `jobs.workers` | 8 | Canales procesados simultáneamente |
| Conexiones por host | `jobs.per_host` | 2 | Carga sobre un mismo proveedor |
| Procesos multimedia | `jobs.media_procs` | 2 | Invocaciones `ffprobe` vivas a la vez |

- Pool global de trabajadores; nunca una goroutine por canal.
- Semáforo por host independiente del pool: dos canales del mismo proveedor no saturan su servidor aunque
  haya workers libres.
- Semáforo global de `ffprobe`, independiente de los dos anteriores: un worker que espera turno de proceso
  no retiene una conexión HTTP abierta si puede evitarlo.
- Cola acotada (`jobs.queue`); el parser emite por streaming y aplica backpressure.
- `context` raíz ligado a SIGINT/SIGTERM. Primer SIGINT cancela ordenadamente; segundo aborta de inmediato.
- Watchdog: una tarea sin progreso (bytes leídos, nivel alcanzado) durante `jobs.stall_timeout` se cancela y
  se clasifica como timeout reintentable, no como caída definitiva.
- Progreso: contadores atómicos y una línea periódica con canales procesados, pendientes y por estado. El
  silencio prolongado no es aceptable.

## 5. Límites

| Límite | Default | Qué evita |
|---|---|---|
| `manifest_bytes` | 8 MiB | Manifiesto gigante o respuesta disfrazada |
| `segment_bytes` | 4 MiB | Segmento anómalo |
| `channel_bytes` | 24 MiB | Consumo desmedido por canal |
| `max_entries` | 200 000 | Lista patológica |
| `max_redirects` | 10 | Cadenas de redirección infinitas |
| `probe_output_bytes` | 256 KiB | Salida de ffprobe descontrolada |

Todo se aplica con `io.LimitReader`. Superar un límite es `ClassLimit`, no un timeout.

## 6. Journal y redacción

```text
runs/<run-id>/
├── run.json       # configuración efectiva redactada, versión, entorno, semilla, fuentes
├── events.jsonl   # una línea por veredicto
├── summary.json   # agregados por estado, nivel, advertencia, fuente y `partial`
└── state.jsonl    # opcional (journal.state): huella + resultado, para reanudar
```

Línea de `events.jsonl`:

```json
{"seq":1,"ts":"2026-12-13T20:00:00Z","ts_observed":"2026-12-13T20:00:00Z",
 "ts_written":"2026-12-13T20:00:01Z","fingerprint":"<sha256hex>","url":"<redactada>",
 "state":"functional","level":"advance","level_num":5,"channel_seq":1,"attempts":1,
 "evidence":[{"level":"advance","level_num":5,"ok":true,"code":"advance.ok",
              "dur_ms":6120,"detail":""}],
 "warnings":[{"code":"meta.no_logo","class":"metadata"}]}
```

**Representación canónica (D6).** `level` es textual (`advance`, `probe`, …) y
`level_num` es su numeración L0–L5 documental: `advance` = 5, `probe` = 4, sin
cambiar el significado de los niveles. `dur_ms` se serializa siempre, con el
tiempo real medido en `Evidence.Dur`; `detail` conserva el detalle redactado.
`seq` es la secuencia única y monótona del journal, no la posición del canal
(que se conserva aparte como `channel_seq`). `ts_observed` y `ts_written`
separan el instante de la observación del de escritura.

### 6.1 Política de redacción: denegar por defecto

Antes de esta revisión, la política conservaba valores de query de una lista blanca (`id`, `channel`,
`stream`, …). Eso es inseguro: un parámetro llamado `id` puede contener un token. La política revisada
**redacta por defecto** y solo conserva lo que tiene una razón explícita.

| Parte de la URL | Journal | Artefacto de salida |
|---|---|---|
| `scheme` | se conserva | íntegro |
| `userinfo` | `***` (el usuario también se oculta) | íntegro |
| `host`, `port` | se conservan | íntegro |
| segmentos de `path` salvo el último | `***` | íntegro |
| último segmento | se conserva solo si cumple `^[A-Za-z0-9._-]{1,64}$` y no contiene una secuencia de ≥ 16 caracteres hex/base64url; si no, `***` | íntegro |
| claves de `query` | se conservan | íntegro |
| valores de `query` | **todos** `***` | íntegro |
| `fragment` | `***` | íntegro |
| `fingerprint` | `sha256` de los bytes exactos de la URL efectiva | no aplica |

Otras superficies:

- **Cabeceras**: se registran solo los nombres; ningún valor. `Authorization`, `Cookie` y claves de API
  nunca se escriben, ni siquiera truncadas.
- **Mensajes de error**: se redactan con el mismo algoritmo antes de escribir; no se propaga
  `err.Error()` con URL cruda.
- **Configuración efectiva**: las variables de entorno secretas se registran por **nombre**, nunca por valor.
- **Nombres de archivo**: `run-<timestamp>-<6 hex>`; nunca contienen host, canal ni credencial.
- **Artefacto de salida**: conserva la URL íntegra con sus cabeceras, porque sin eso el reproductor no
  puede acceder al recurso. La redacción no se aplica al M3U publicado.

Rotación: `journal.keep_runs` corridas; las más antiguas se eliminan al cerrar la nueva.

## 7. Determinismo

- La salida preserva el orden de entrada. Cada canal lleva `Seq` asignado por el parser.
- La validación es concurrente, pero la publicación usa un **buffer de reordenamiento**: se escribe el
  prefijo contiguo de `Seq` completados. El orden de finalización de las goroutines no influye.
- Ningún camino de salida itera mapas. Los atributos desconocidos se serializan en orden de aparición.
- El jitter usa una semilla registrada en `run.json`; con la misma semilla, la misma lista de sleeps.
- `Clock` se inyecta: un test puede fijar el tiempo y comparar golden files.
- Las pruebas con red usan servidores locales; las de tiempo usan reloj falso.

## 8. Capacidades declaradas y limitaciones reales

| Capacidad | Estado | Evidencia exigida para declararla |
|---|---|---|
| Lista M3U/M3U8 extendida | Se implementará en Fase 2 | Fixtures de parseo y round-trip |
| Preservación de directivas M3U | Se implementará en Fase 2 | `#EXTVLCOPT`, `#EXTHTTP`, `#EXTGRP` ida y vuelta |
| Detección por contenido | Se implementará en Fase 2 | Suite de extensión incorrecta |
| HLS master y media | Se implementará en Fase 2 | Manifiestos + segmentos locales y un host real autorizado |
| MPEG-TS / fMP4 en HLS | Se implementará en Fase 2 | ffprobe sobre fixtures generados |
| L5 con parser propio | Se implementará en Fase 2 | ≥ 2 segmentos con timestamps monótonos |
| DASH | Validación de manifiesto + L3 + ffprobe + L5 por representación | MPD local y un host autorizado |
| Stream directo | Sniff de contenedor + L4 + L5 continuo | TS/fMP4 servido por host local y autorizado |
| Xtream | Catálogo + URLs | Host autorizado del usuario |
| XMLTV | Parseo y exportación separada | Guía de muestra propia |
| W3U | **Formato no soportado con motivo explícito** (D8) | Ver §8.1; no bloquea el cierre |
| JSON de catálogo IPTV | Adaptador documentado, no implementado | Esquema documentado y muestras |
| Stalker / MAG | **No soportado** | Sin documentación ni muestras |
| DRM | **No soportado** → `incompatible` | No se intenta descifrar |
| SRT / RTMP / UDP | **No declarado** | ffmpeg los tiene, pero no se declaran soportados sin prueba con fuente real |
| Reproductor, GUI, panel | **Fuera de alcance** | Límite duro del producto |

Una fila sin evidencia es una fila sin soporte, aunque el binario de ffmpeg tenga el demuxer.

### 8.1 W3U: formato no soportado (decisión 2026-12-16)

W3U se clasifica como **formato no soportado con motivo explícito**. No condiciona el cierre del producto y
no exige adaptador, muestras ni documentación externa para cerrar.

| Aspecto | Estado |
|---|---|
| Decisión | W3U se reconoce y se rechaza con `w3u.unsupported` / `unsupported_format`; nunca como canal muerto |
| Soporte actual | **No soportado** (D8 ratificada) |
| Motivo | No hay especificación verificable ni adaptador implementado y probado; implementar por conjetura violaría R2 (veracidad) |
| Impacto en aceptación | **Ninguno**: no se declara soportado y no bloquea el cierre |
| Si en el futuro aparece una especificación estable | Se evalúa como requisito nuevo con su propio adaptador y pruebas |
| Relación con JSON de catálogo | Son requisitos distintos: JSON de catálogo IPTV se admite con adaptador documentado; W3U no se confunde con él |

## 9. Limitaciones pendientes (no se ocultan)

1. **Sin fuentes IPTV autorizadas** del usuario: A5 y A17 no se pueden cerrar. Fase 3 y 4 dependen de ellas.
2. **Sin reproductor local** (mpv/vlc/mediainfo ausentes): la importación en un reproductor externo es una
   comprobación opcional del operador; la verificación del M3U es propia y sintáctica.
3. **W3U** es un formato no soportado con motivo explícito (§8.1); no bloquea el cierre.
4. **DASH es validación, no cliente de reproducción**: L5 sobre una representación no garantiza que un
   reproductor cualquiera lo reproduzca.
5. **L0/L3 no están medidos** contra hosts reales; sus presupuestos son estimaciones.
6. **`jobs.media_procs = 2` es conservador, no medido**: no hay benchmark que justifique un valor mayor.
7. **La revalidación de estabilidad** es una ventana corta (default 10 s), no una garantía de continuidad
   durante horas.

## 10. Puerta de Fase 1

La Fase 1 se cierra cuando el usuario aprueba este conjunto de contratos y reglas. Hasta entonces:

- No se escribe código del motor.
- Un contrato que cambie exige entrada en `README.md` §13.1 y fila nueva en `05-trazabilidad.md`.
- Fase 2 no empieza sin presentar sus entregables y pedir revisión.
