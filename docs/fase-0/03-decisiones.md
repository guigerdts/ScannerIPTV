# Fase 0 — Decisiones técnicas D1–D8

Estado: **D1–D8 ratificadas por el usuario el 2026-12-13**. D5 quedó ratificada con la política invertida
(excluir advertencias por defecto). D8 queda ratificada como *no soportado* hasta disponer de especificación
verificable. Ninguna decisión se implementó todavía; los contratos —corregidos en la revisión 2 y pendientes
de aprobación— viven en `docs/fase-1/`.
Evidencia: mediciones de `01-diagnostico-entorno.md`, comparativa de `02-comparativa-tecnologica.md`,
documentación consultada vía Context7 donde se indica.

---

## D1 — Lenguaje y runtime del motor

**Problema.** Elegir el stack del motor entre Python, Node y Go sin sesgo previo.

**Alternativas.** Python 3.13 + asyncio + httpx · Node 22 + undici · Go 1.27 stdlib.

**Ventajas / desventajas.**
- Python: iteración y pruebas superiores; exige venv (sistema `EXTERNALLY-MANAGED`); 101 MB/100k tareas.
- Node: event loop eficiente; RSS base 32,7 MB; toolchain TS añade build en Termux.
- Go: concurrencia y cancelación nativas; binario 1,7 MB; más verboso; ecosistema HLS menos uniforme.

**Compatibilidad con el entorno.** Los tres funcionan; solo Go no requiere instalar runtime ni dependencias.

**Evidencia documental.** Context7: httpx expone timeouts separados connect/read/write/pool y `Limits`;
Context7 confirma `gohlslib` (`/bluenviron/gohlslib`): cliente y muxer HLS en Go, con 543 fragmentos de
código, orientado a MediaMTX. Mediciones propias de arranque, RSS, concurrencia y parseo.

**Riesgos.** Toolchain Go es `android/arm64` de Termux: si se reconstruye el entorno hay que reconfirmar que
compila en PRoot (hoy verificado). Ecosistema Go obliga a escribir parsers de manifiestos.

**Recomendación.** Go 1.27, stdlib como base, `CGO_ENABLED=0`, ffprobe externo.

**Decisión ratificada.** Go. El criterio decisivo es concurrencia + cancelación + despliegue sin runtime, no
la CPU. Alternativa ratificable: Python + uv + httpx si se prioriza velocidad de desarrollo.

---

## D2 — Cliente HTTP/TLS y modelo de concurrencia

**Problema.** Necesitamos timeouts independientes por fase, límite de conexiones por host, redirecciones
controladas, reutilización de conexiones y cancelación segura (R8, R9).

**Alternativas.** `net/http` + `context` con `Transport` propio · `golang.org/x/net/http2` explícito ·
librería de terceros tipo retry.

**Ventajas / desventajas.** Stdlib: cero dependencias, control total del `Transport`, `DialContext` con
timeouts, `CheckRedirect` para revalidar SSRF. Terceros: menos código, más superficie de dependencia.

**Compatibilidad.** Stdlib funciona en Termux; el build de ffmpeg trae OpenSSL, pero Go usa su propio
stack TLS, independiente de ffmpeg.

**Evidencia.** Go `net/http` documentado en stdlib. Context7 documentó el equivalente en httpx (pool de 100
conexiones por defecto, keepalive 5 s): se usa ese modelo como referencia de valores iniciales. **No se midió
todavía** concurrencia HTTP real contra un servidor externo; esa medición corresponde a Fase 2, cuando el
`Fetcher` exista.

**Riesgos.** Reutilizar conexiones contra hosts que devuelven respuestas raras puede dejar sockets sucios;
se mitiga con `DisableKeepAlives` configurable y límites por host.

**Decisión ratificada.** `net/http.Client` por ejecución, con: `DialContext` con timeout de
conexión, `ResponseHeaderTimeout`, `TLSHandshakeTimeout`, timeout total por request vía `context`,
`CheckRedirect` limitado (máx. 10) con revalidación de destino, y semáforo por host independiente del pool
global. Sin dependencias externas.

---

## D3 — Estrategia de decodificación (L4/L5)

**Problema.** Probar que hay multimedia interpretable, no solo un manifiesto accesible.

**Alternativas.** (a) ffprobe externo; (b) bindings cgo a libav*; (c) parser propio de contenedores.

**Ventajas / desventajas.**
- (a) Cero código de decodificación, cubre HLS/DASH/TS/MP4, detecta códecs; costo 240 ms y 30 MB por spawn.
- (b) Sin spawn, pero exige cgo, headers de desarrollo y compilación cruzada: frágil en Termux.
- (c) Control total, inviable en plazo: implicaría reimplementar demuxers.

**Compatibilidad.** ffprobe 9.0.2 de Termux funcionó sobre HLS local y HLS remoto HTTPS dentro de PRoot.

**Evidencia medida.** Arranque 231,7 ms; HLS local en 0,29 s; master remoto resuelto con pistas h264+aac;
decodificación de 2 s de contenido en 6,3 s; paralelismo 8× rinde 1,85×.

**Riesgos.** Costo por canal y contención de CPU si se lanza en cada nivel. Versión del ffmpeg de Termux
puede cambiar; se registra la versión en el diagnóstico de ejecución.

**Decisión ratificada.** ffprobe **solo en L4**, una invocación por canal, con:
`-v error`, salida JSON acotada, timeout propio, tope de salida, y `context` kill. L2 (estructura) y L3
(segmentos) se validan con parser propio, sin proceso. L5 (avance) usa una ventana corta y, si el formato lo
permite, decodificación acotada. Presupuesto por canal configurable; ffprobe se omite si está ausente y el
canal queda como INDETERMINADO, nunca como funcional.

**Nota de revisión 2 (precisión, sin cambiar D3).** "Una invocación por canal" se mantiene: L5 **no**
vuelve a invocar ffprobe. El avance se mide con parser propio sobre los bytes de media ya obtenidos
(timestamps PTS/DTS o `tfdt` sobre ≥ 2 segmentos, o lectura continua), que es lo que la frase "decodificación
acotada" cubría de forma ambigua. L4 confirma que el medio es decodificable; L5 confirma que su tiempo
avanza. Sin L5 no hay estado funcional.

---

## D4 — Alcance de MPEG-DASH

**Problema.** El requisito pide evaluar DASH sin declarar compatibilidad universal.

**Alternativas.** (a) Sin soporte; (b) validación de manifiesto + probar representación con ffprobe;
(c) cliente DASH propio completo.

**Ventajas / desventajas.** (b) cubre la necesidad real (¿este canal reproduce?) con costo bajo: el MPD es
XML y stdlib lo parsea; ffprobe tiene demuxer `dash` (verificado en `-demuxers`). (c) es un proyecto aparte.

**Compatibilidad.** `dash` demuxer presente en ffmpeg 9.0.2 de Termux.

**Riesgos.** MPDs con DRM (`ContentProtection`) deben clasificarse como NO COMPATIBLE, no como caídos, y no
intentarse descifrar. Variantes malformadas requieren tolerancia.

**Decisión ratificada.** Soporte **de validación**: parsear MPD, resolver `BaseURL` y
seleccionar una `Representation`, verificar acceso a segmentos iniciales y delegar decodificación a
ffprobe. Se declara explícitamente "DASH: validación, no cliente de reproducción". DRM → NO COMPATIBLE.

**Nota de revisión 2.** La validación DASH se ordena en la escalera: MPD válido solo habilita L2/L3; L4 es
ffprobe sobre la representación elegida; L5 exige ≥ 2 segmentos con timeline monótona. Un MPD válido **no**
autoriza estado funcional por sí mismo. Los streams directos sin manifiesto tienen su propia ruta de
evidencia (sniff de contenedor en L2, lectura continua en L5) y no se clasifican inválidos por carecer de
manifiesto. Detalle en `docs/fase-1/02-estados-y-advertencias.md` §1.2.

---

## D5 — Advertencias: inclusión en la lista y clasificación

**Estado: RATIFICADA (2026-12-13), con la política invertida respecto de la recomendación original.**

**Problema.** El §7 exige superar un umbral de funcionalidad, pero no define si "FUNCIONAL CON
ADVERTENCIAS" queda dentro de ese umbral ni qué cuenta como advertencia.

**Alternativas.** (a) incluir por defecto; (b) excluir por defecto; (c) excluir por defecto con inclusión
optativa mediante flag.

**Decisión ratificada — (c) invertida.** La lista por defecto contiene **solo FUNCIONAL**.

| Superficie | Efecto |
|---|---|
| Sin flags | Exporta únicamente `FUNCIONAL` |
| `--include-warnings` | Añade `FUNCIONAL CON ADVERTENCIAS`; no añade ningún estado fallido ni `INDETERMINADO` |
| `--strict` | Fuerza solo `FUNCIONAL`. Su utilidad es anular `export.include_warnings: true` de un archivo de configuración; sin archivo de configuración es equivalente al comportamiento por defecto |
| Ambos flags juntos | Error de uso, salida `2`, sin ejecutar el escaneo |

Precedencia: flag de línea de comandos > archivo de configuración > valor por defecto (`false`).

**Interpretación del §7 (no modifica la especificación).** El §7 ya establece que conservar entradas por
debajo del umbral debe ser "una modalidad explícita y separada, no el comportamiento predeterminado". Se
aplica el mismo principio a las advertencias: el umbral predeterminado es `FUNCIONAL` estricto y la
inclusión de advertencias es la modalidad explícita. `SPEC.md` no se toca; esta es una interpretación
ratificada por el usuario.

**Clasificación de advertencias — regla dura.** Una advertencia solo puede rebajar un canal a `FUNCIONAL
CON ADVERTENCIAS` si pertenece a la clase **`playback`**. Las de clase **`metadata`** se registran en el
journal y **nunca alteran el estado**.

- **`playback` (sí afecta la reproducción):** variante de un master que falla mientras otra reproduce;
  segmento recuperado tras reintento; pista declarada que no decodifica mientras otra sí; ventana de
  validación más corta que el mínimo configurado; anomalías de timestamp o continuidad corregidas por el
  decodificador; bitrate inestable o muy alejado del declarado; playlist en vivo con pocos segmentos
  disponibles; errores de decodificación no fatales por debajo del umbral; arranque lento dentro del
  timeout duro.
- **`metadata` (no afecta la reproducción, jamás baja el estado):** ausencia de `tvg-logo`, de
  coincidencia EPG/`tvg-id`, de `group-title` o de `tvg-name`; nombre duplicado o discordante con
  `tvg-name`; extensión ausente o poco habitual en la URL; URL repetida en varias entradas.

**Nota de revisión 2 (corrección editorial, sin revertir D5).** La frase "ventana de validación más corta
que el mínimo configurado" pertenecía a una lista de códigos que este mismo documento delega en
`fase-1/02` §4. Se elimina porque una ventana que no alcanza la evidencia mínima de L5 no demuestra avance
y deja el canal en `INDETERMINADO`, nunca en `FUNCIONAL CON ADVERTENCIAS`; el código `play.window_short`
desaparece. La decisión ratificada —solo `playback` rebaja, `metadata` nunca, y el default exporta solo
`FUNCIONAL`— no cambia.

**Consecuencia explícita:** un canal sin logo y sin EPG que reproduce correctamente es `FUNCIONAL`, no
`FUNCIONAL CON ADVERTENCIAS`. La falta de logo o de guía nunca se reporta como problema de reproducción.

Códigos exactos, umbrales y criterio de prueba de cada advertencia:
[`docs/fase-1/02-estados-y-advertencias.md`](../fase-1/02-estados-y-advertencias.md) §4.

**Riesgo aceptado.** Excluir advertencias por defecto reduce el tamaño de la lista y puede perder canales
reproducibles con incidencias menores. Es una decisión del usuario, no una inferencia del agente.

---

## D6 — Modelo de persistencia e historial técnico

**Problema.** R12 pide persistencia temporal e historial; R11 prohíbe guardar secretos sin justificación.

**Alternativas.** SQLite (requiere driver externo) · JSONL append-only · sin persistencia.

**Ventajas / desventajas.** SQLite facilita consultas pero rompe el objetivo de cero dependencias y obliga
a elegir driver (cgo o pure-Go). JSONL es stdlib, tolerante a corrupción parcial, legible y suficiente para
historial por ejecución. Sin persistencia impide reanudar y auditar.

**Compatibilidad.** `encoding/json` en stdlib; `sqlite3` CLI existe pero no es necesario.

**Riesgos.** JSONL crece sin límite → rotación por ejecución y retención configurable. Duplicar URLs
completas en el historial repetiría credenciales: **el historial guarda hash + URL redactada**, no la URL
completa; la URL íntegra solo vive en el artefacto de salida.

**Decisión ratificada.** JSONL por ejecución (`run-<timestamp>.jsonl`) + resumen `run.json`.
Estado de reanudación en archivo aparte. SQLite queda diferido y documentado como extensión futura.

**Nota de revisión 2 (redacción).** La regla "hash + URL redactada" se endurece: la redacción es por
denegación, sin lista blanca de parámetros. Se ocultan `userinfo`, todos los valores de `query`, el
`fragment` y todos los segmentos de `path` salvo un último segmento con forma de nombre de archivo inocuo.
Los valores de cabeceras no se registran (solo sus nombres). Detalle y pruebas en
`docs/fase-1/03-reglas-de-funcionamiento.md` §6.1.

---

## D7 — Empaquetado, configuración y ejecución local

**Problema.** Instalación reproducible en Ubuntu/Termux sin contenedores ni servicios.

**Alternativas.** Binario estático + Makefile · contenedor · script Python con venv.

**Ventajas / desventajas.** Binario: copiar y ejecutar, sin runtime; Makefile da build reproducible.
Contenedor: imposible/práctico en este PRoot y añade peso. Script: depende del stack elegido.

**Compatibilidad.** `go build` verificado; binario estático 1,7 MB ejecutado en PRoot.

**Riesgos.** Cross-compilación desde otra arquitectura puede introducir diferencias; se compila en destino.
Configuración JSON requiere validación estricta con mensajes claros.

**Decisión ratificada.** `make build` → `bin/iptvscan` estático; configuración por flags +
JSON opcional; sin archivos de estado obligatorios; `make test`, `make lint` (vet), `make bench`.
Instalación: copiar el binario o `go install`.

---

## D8 — Formato W3U / JSON de catálogo

**Problema.** R4.1 exige W3U si la estructura corresponde al formato conocido, validando esquema.

**Estado: BLOQUEADO por falta de evidencia verificable.**

- La búsqueda web falló con **HTTP 402** durante esta fase.
- No se dispone de especificación formal ni de muestras autorizadas.
- Context7 no indexa un esquema W3U.

**Alternativas.** (a) Implementar por conjetura; (b) no soportar hasta tener evidencia; (c) interfaz de
adaptador lista y activación posterior.

**Riesgos.** (a) viola el principio de veracidad y produce falsos positivos de formato: un JSON arbitrario
sería aceptado como lista.

**Decisión ratificada.** (c). Se define la interfaz `FormatAdapter` y se deja W3U como
**no soportado** en la lista de capacidades. Se activa cuando el usuario aporte especificación o muestras
verificables, con pruebas contra ellas. Ningún otro JSON se interpreta como lista IPTV.

**Nota de revisión 2 (auditoría de Fase 1).** W3U sigue siendo un **requisito original vigente**
(`SPEC.md` §4.1, §11 y criterio A4), no un requisito cancelado: la decisión es sobre el *soporte actual*, no
sobre el alcance del producto. Mientras no haya evidencia, A4 permanece abierto y el producto no puede
declararse completo. Las condiciones de desbloqueo y las pruebas obligatorias están en
`docs/fase-1/03-reglas-de-funcionamiento.md` §8.1. El JSON de catálogo IPTV es un requisito distinto y no se
trata como sinónimo de W3U.
