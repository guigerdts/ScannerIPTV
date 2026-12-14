# Fase 1 — Niveles, estados y advertencias

Documento normativo. Define qué prueba cada nivel, qué significa cada estado y qué advertencia puede o no
alterar el veredicto. Si algo aquí contradice `SPEC.md`, gana la especificación.

Revisión 2 (auditoría de Fase 1): `functional` y `functional_with_warnings` exigen **L5**; se elimina
`play.window_short`; se define cómo se mide el avance sin ffprobe; se añade la ruta de evidencia por tipo de
recurso (manifiesto vs. stream directo).

## 1. Escalera de evidencia L0–L5

Cada nivel prueba algo distinto. Alcanzar L1 no dice nada sobre la reproducción.

| Nivel | Qué prueba | Condición de éxito | Qué **no** prueba | Coste típico |
|---|---|---|---|---|
| L0 | Transporte | DNS resuelto y conexión TCP/TLS establecida dentro del timeout | Nada del contenido | 0,1–1 s |
| L1 | HTTP | Status interpretable; 2xx o redirección seguida hasta límite | Que el cuerpo sea un medio | 0,1–1 s |
| L2 | Estructura | El cuerpo parsea como lista, master HLS, media HLS, MPD, TS o XMLTV según detección | Que los recursos existan | < 50 ms |
| L3 | Recursos | Los recursos referenciados responden y tienen tamaño coherente | Que decodifiquen | 0,5–3 s |
| L4 | Decodificación | `ffprobe` reporta ≥ 1 pista de audio o video con códec reconocido | Que el contenido avance | ~0,24 s |
| L5 | Avance | El tiempo de media avanza sobre bytes reales, medido con parser propio durante la ventana | Que el canal sea estable durante horas | 3–12 s |

Reglas duras:

- **L4 exige L2/L3** cuando la fuente es un manifiesto. Si el manifiesto no se entiende, no se invoca
  ffprobe: se ahorra el coste y se evita un falso positivo por contenido cacheado.
- **L5 exige L4.** Sin pistas reconocidas no hay nada cuyo avance medir.
- **`functional` y `functional_with_warnings` exigen L5.** L4 solo, por sí solo, nunca autoriza exportar.
  Esta es la corrección de B1: detección de pistas no es reproducción sostenida.
- **La escalera se puede *detener* por presupuesto (→ `indeterminate`), nunca *saltar*.** No existe un
  atajo a L5.

### 1.1 Cómo se mide L5 (sin convertir ffprobe en sonda de red)

L5 no vuelve a invocar ffprobe: D3 lo reserva a L4. L5 mide avance sobre **bytes de media ya obtenidos**,
con el mismo parser de contenedor que usa L2/L3:

| Tipo de fuente | Evidencia de L5 |
|---|---|
| Playlist HLS de medios | ≥ 2 segmentos distintos en orden, timestamps (PTS/DTS o `tfdt`) monótonos, delta de media ≥ `advance_min_media`, sin huecos |
| Manifiesto HLS maestro | Se selecciona una variante y se aplica la regla anterior a su media playlist |
| Manifiesto DASH | ≥ 2 segmentos consecutivos de la `Representation` elegida; tiempo de `SegmentTimeline`/`tfdt` monótono |
| Stream directo MPEG-TS / fMP4 | Lectura continua durante `advance_window`; PTS/DTS de PES o `tfdt` con delta ≥ `advance_min_media` |
| XMLTV | No aplica: no es un canal y nunca llega a L4/L5 |

Reglas de medición:

- La ventana efectiva es `max(advance_window, 2 × EXT-X-TARGETDURATION)`, acotada por
  `advance_window_max` (default 20 s). Si el tope impide observar la evidencia mínima, el resultado es
  `indeterminate` con código `advance.insufficient_window`, **no** una advertencia.
- Un solo segmento no demuestra avance: prueba que hay contenido, no que el tiempo avance.
- El delta de media se mide entre el primer y el último timestamp observados, no por el tamaño descargado.
- Una discontinuidad **declarada** por el manifiesto (`EXT-X-DISCONTINUITY`) o por el contenedor no cuenta
  como gap; una discontinuidad no explicada sí cuenta y, por sí sola, impide el éxito de L5.
- Un `200` con bytes que no parsean no aporta evidencia de L5.

### 1.2 Ruta de evidencia por tipo de recurso

La dependencia L2/L3 → L4 no es rígida para todos los tipos. Se particulariza así:

| Recurso | L2 | L3 | L4 | L5 |
|---|---|---|---|---|
| Lista M3U | Parseo de la lista | No aplica (cada canal sigue su propia ruta) | Por canal | Por canal |
| HLS maestro | Variantes listadas | Media playlist de la variante elegida accesible | ffprobe sobre el primer segmento de la variante (+`#EXT-X-MAP` si se declara) | Segmentos de esa variante |
| HLS medios | Segmentos listados | ≥ 2 segmentos accesibles | ffprobe sobre el primer segmento ya descargado (+`#EXT-X-MAP` si se declara) | ≥ 2 segmentos con timestamps monótonos |
| DASH | MPD válido, `Representation` elegida | Segmento inicial accesible | ffprobe sobre init+primer segmento ya descargados | ≥ 2 segmentos con timeline monótona |
| Stream directo | Sniff de contenedor por bytes (TS `0x47`, `ftyp`, etc.) | Lectura sostenida con tamaño coherente | ffprobe sobre un prefijo local acotado (256 KiB) | Lectura continua con PTS/tfdt avanzando |

**Refinamiento de Fase 2 (ffprobe sin red).** `ffprobe` recibe siempre **bytes locales** obtenidos por
nuestro propio transporte, nunca una URL. Es la barrera que impide que un manifiesto dirija al proceso
externo hacia un destino interno, siga redirecciones por su cuenta o pida recursos secundarios: la guarda
SSRF, el tope de redirecciones y los límites de bytes se aplican una sola vez, en nuestro cliente. Un
contenedor mayor que el prefijo y sin pistas dentro de él queda `indeterminate`, nunca `format_error`: leer
poco no demuestra que el formato sea inválido.
| XMLTV | Parseo de guía | No aplica | No aplica | No aplica |

Un stream directo **no se clasifica inválido por carecer de manifiesto**: su L2 es el reconocimiento de
contenedor, no la ausencia de un `.m3u8`. Un MPD válido, en cambio, **no autoriza** estado funcional: solo
habilita L3.

## 2. Los nueve estados

| Token | Etiqueta | Definición operativa | ¿Se exporta por defecto? |
|---|---|---|---|
| `functional` | FUNCIONAL | Alcanzó **L5** con multimedia válido y sin advertencias de clase `playback` | Sí |
| `functional_with_warnings` | FUNCIONAL CON ADVERTENCIAS | Alcanzó **L5** con ≥ 1 advertencia `playback`; ninguna incidencia impide reproducir | Solo con `--include-warnings` |
| `unstable` | INESTABLE | Alcanzó L5 y dejó de funcionar dentro de la ventana de estabilidad, o la continuidad cae bajo el umbral | No |
| `unavailable` | NO DISPONIBLE | Inaccesible de forma persistente tras agotar la política de reintentos (404/410 sostenidos) | No |
| `auth_error` | ERROR DE AUTENTICACIÓN | 401/403, o credenciales Xtream rechazadas. No se reintenta | No |
| `format_error` | ERROR DE FORMATO | Respuesta no interpretable: HTML, cuerpo vacío, manifiesto roto, esquema inválido | No |
| `network_error` | ERROR DE RED | DNS, conexión, TLS o timeout agotados los reintentos | No |
| `incompatible` | NO COMPATIBLE | Formato o protección fuera del perfil soportado: DRM, esquema prohibido, contenedor no soportado | No |
| `indeterminate` | INDETERMINADO | Evidencia insuficiente: presupuesto agotado, ffprobe ausente, ventana incompleta, menos de la evidencia mínima de L5 | No |

`FUNCIONAL` significa "reproduce ahora, con este contenido, en esta ventana", no "reproducirá siempre". La
revalidación (§5) existe por eso.

## 3. Mapeo evidencia → estado

Precedencia estricta: **la primera regla que aplica gana**. El orden importa y está congelado.

| # | Condición | Estado |
|---|---|---|
| 1 | DRM declarado (`ContentProtection`, `#KODIPROP` de licencia), esquema no `http(s)`, o contenedor fuera del perfil | `incompatible` |
| 2 | 401/403 (incluye credenciales Xtream) | `auth_error` |
| 3 | Cuerpo no interpretable como ninguno de los `Kind` admitidos | `format_error` |
| 4 | DNS/connect/TLS/timeout agotados los reintentos | `network_error` |
| 5 | 404/410 persistentes | `unavailable` |
| 6 | Alcanzó L5 y falló después dentro de `validate.stability_window` | `unstable` |
| 7 | No se alcanzó L5 con la evidencia mínima (presupuesto, ffprobe ausente, ventana insuficiente) | `indeterminate` |
| 8 | L5 correcto con ≥ 1 advertencia `playback` | `functional_with_warnings` |
| 9 | L5 correcto sin advertencias `playback` | `functional` |

Notas de frontera:

- Un `200` con HTML es `format_error` (regla 3), no `functional` ni `network_error`.
- Un `404` no se reintenta: es permanente. Si afecta a una sola variante y otra alcanza L5, el canal es
  `functional_with_warnings`; el canal entero solo es `unavailable` si no queda ninguna ruta sana.
- Un timeout aislado seguido de éxito es `functional`: el reintento resolvió el problema (R8).
- La ausencia de pistas **declaradas por un manifiesto** no es lo mismo que un contenedor sin pistas: lo
  primero puede ser advertencia `play.track_missing`, lo segundo es `format_error`.
- L4 con pistas y L5 sin evidencia suficiente es `indeterminate`, **nunca** `functional_with_warnings`.
- `indeterminate` nunca se presenta como funcional, ni con `--include-warnings`, ni con `--strict`.

## 4. Clasificación de advertencias (canonical)

Esta sección es la fuente única. El resto de los documentos referencia estos códigos; no los redefine.

### 4.1 Clase `playback` — sí afecta la reproducción

Solo estas pueden rebajar un canal **que ya alcanzó L5** a `functional_with_warnings`.

| Código | Condición medible | Nivel | Default del umbral |
|---|---|---|---|
| `play.variant_degraded` | Master con ≥ 2 variantes; la variante validada llega a L5 y al menos otra falla en L2/L3 | L5 | — |
| `play.segment_retry_recovered` | ≥ 1 segmento falló de forma transitoria (nunca 404/410) y se obtuvo en un reintento dentro del límite | L3 | `retry.max_attempts = 3` |
| `play.track_missing` | El manifiesto declara N ≥ 2 pistas; decodifica ≥ 1, pero no todas | L4 | — |
| `play.timestamp_discontinuity` | Discontinuidad declarada (`EXT-X-DISCONTINUITY` o salto de timeline marcado), con avance medible después del salto | L5 | — |
| `play.bitrate_deviation` | Bitrate medido < 50 % o > 200 % del declarado (`BANDWIDTH` HLS / `@bandwidth` DASH) | L4 | 50 % / 200 % |
| `play.live_edge_short` | Playlist en vivo con menos de 3 × `EXT-X-TARGETDURATION` de contenido disponible, pero aún con ≥ `advance_min_units` segmentos | L2 | 3 × target |
| `play.decode_errors_low` | ffprobe (L4) reporta errores de decodificación con ratio bajo y L5 sí avanza | L4 | 5 % de la ventana |
| `play.slow_start` | Primer byte o primer segmento por encima del umbral de aviso, dentro del timeout duro | L1 | 5 s |

**Código eliminado: `play.window_short`.** Su definición anterior ("L5 validó menos de la ventana pero
avanzó") contradecía la regla de que una advertencia solo describe algo que funciona con una imperfección
medida. Una ventana que no alcanza la evidencia mínima no demuestra avance: es `indeterminate` con
`advance.insufficient_window` o `advance.budget_exhausted`. Se elimina el código y todas sus referencias;
no se conserva por compatibilidad documental.

### 4.2 Clase `metadata` — no afecta la reproducción

Se registran en el journal y en el resumen. **Nunca** cambian el estado. Un canal `functional` con las ocho
advertencias de esta tabla sigue siendo `functional` y se exporta por defecto.

| Código | Condición | Qué NO significa |
|---|---|---|
| `meta.no_logo` | No hay `tvg-logo`, o está vacío | No es un problema de reproducción |
| `meta.no_epg_match` | `tvg-id` sin coincidencia en la guía, o no hay guía | No afecta la reproducción |
| `meta.no_group` | No hay `group-title` | No afecta la reproducción |
| `meta.no_tvg_name` | No hay `tvg-name` | No afecta la reproducción |
| `meta.duplicate_name` | Nombre repetido entre entradas | No implica URL repetida |
| `meta.name_mismatch` | `tvg-name` difiere del nombre visible | No afecta la reproducción |
| `meta.unusual_extension` | Extensión ausente o incoherente con el contenido detectado | Es solo un indicio; la detección va por contenido |
| `meta.duplicate_url` | La misma URL efectiva, las mismas cabeceras y el mismo `tvg-id` aparecen en más de una entrada | Solo ese triple exacto se deduplica (se conserva el primero por `Seq`); nombre igual no es duplicado |

### 4.3 Regla de frontera

Si una incidencia **impide** decodificar o impide demostrar avance, no es advertencia: es estado
(`format_error`, `incompatible`, `indeterminate`, `network_error`). Una advertencia describe algo que
funciona con una imperfección medida.

## 5. Revalidación

`SPEC.md` §8 exige revalidar según la ventana de estabilidad. La revalidación **vuelve a medir L5**, no
vuelve a invocar ffprobe: D3 fija una sola invocación de ffprobe por canal y la revalidación no puede
romper esa regla.

- Solo se revalida una vez por canal, y solo si el primer veredicto fue `functional`,
  `functional_with_warnings` o `unstable`.
- La revalidación toma una ventana nueva de `validate.stability_window` sobre el mismo recurso y mide
  avance con `AdvanceReader`. Si necesita volver a pedir segmentos, los pide; no ejecuta ffprobe otra vez.
- `functional`/`functional_with_warnings` → `functional` si la segunda ventana alcanza L5 sin advertencias
  `playback`; si conserva advertencias, `functional_with_warnings`.
- `functional`/`functional_with_warnings` → `unstable` si la segunda ventana no alcanza L5 por fallo del
  recurso una vez que el primero sí lo hizo.
- `unstable` → `functional` o `functional_with_warnings` si la segunda ventana alcanza L5; nunca se
  conserva `unstable` por inercia.
- Si la segunda ventana no alcanza la evidencia mínima por presupuesto, el estado final es `indeterminate`
  con `advance.budget_exhausted`; no se conserva el veredicto anterior.
- El journal conserva ambas observaciones.
- La revalidación no puede convertir un estado fallido en funcional: eso sería reintentar hasta acertar.

## 6. Matriz de exportación (D5 ratificada)

| Estado | Sin flags | `--include-warnings` | `--strict` |
|---|---|---|---|
| `functional` | ✅ | ✅ | ✅ |
| `functional_with_warnings` | ❌ | ✅ | ❌ |
| `unstable` | ❌ | ❌ | ❌ |
| `unavailable` | ❌ | ❌ | ❌ |
| `auth_error` | ❌ | ❌ | ❌ |
| `format_error` | ❌ | ❌ | ❌ |
| `network_error` | ❌ | ❌ | ❌ |
| `incompatible` | ❌ | ❌ | ❌ |
| `indeterminate` | ❌ | ❌ | ❌ |

`--strict` existe para anular `export.include_warnings: true` de un archivo de configuración. Sin archivo de
configuración es idéntico al comportamiento por defecto; con `--include-warnings` es un error de uso
(salida `2`).

## 7. Criterio de prueba por advertencia

Cada código necesita una prueba que lo produzca de forma determinista. Sin eso, el código no existe.

| Código | Fixture o escenario | Aserción |
|---|---|---|
| `play.variant_degraded` | Master con 2 variantes; una sirve 404 en su media playlist | `functional_with_warnings` y el código presente |
| `play.segment_retry_recovered` | Servidor que falla 1 vez el primer segmento y luego lo sirve | `functional_with_warnings` |
| `play.track_missing` | Master declara audio+video; media solo sirve video | `functional_with_warnings` |
| `play.timestamp_discontinuity` | TS con `EXT-X-DISCONTINUITY` declarada entre dos segmentos | `functional_with_warnings` |
| `play.bitrate_deviation` | Playlist declara `BANDWIDTH` 10× el real | `functional_with_warnings` |
| `play.live_edge_short` | Playlist en vivo con 2 segmentos cuando el target exigiría 3 | `functional_with_warnings` |
| `play.decode_errors_low` | TS con corrupción por debajo del 5 % | `functional_with_warnings` |
| `play.slow_start` | Servidor que demora 6 s el primer byte | `functional_with_warnings` |
| `meta.*` (los 8) | Fixture con esos metadatos ausentes o incoherentes | Estado `functional`, códigos solo en el journal |

Pruebas de conjunto obligatorias:

- `TestMetadataWarningsDoNotAffectState` recorre los ocho códigos `meta.*` y verifica que el estado no
  cambia y que el canal se exporta por defecto.
- `TestFunctionalRequiresAdvance` verifica que L4 sin L5 produce `indeterminate`.
- `TestWindowShortRemoved` verifica que ninguna referencia a `play.window_short` sobrevive en el código ni
  en la salida del journal.
