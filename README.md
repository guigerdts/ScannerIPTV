# Scanner IPTV autónomo

Sistema local, autónomo en descubrimiento y ejecución, que busca fuentes IPTV públicas por iniciativa
propia —o recibe las que el usuario aporte como semilla—, extrae canales, valida el contenido multimedia
real y produce una lista M3U nueva y depurada conforme al contrato de salida propio. La importación en un
reproductor externo es una comprobación opcional del operador, nunca un requisito del producto.

**Salida principal:** `ListaIPTV.m3u` (M3U extendido, UTF-8). El usuario no revisa canales, no corrige
URLs y no interpreta diagnósticos: ejecuta el scanner y recibe el archivo final.

> **Advertencia de responsabilidad.** ScannerIPTV es una herramienta de descubrimiento, análisis y validación
> técnica de fuentes IPTV. La generación de una lista no constituye autorización para acceder, reproducir,
> distribuir o comercializar su contenido. El usuario es el único responsable de verificar que el uso de las
> fuentes y listas generadas cumple las leyes aplicables y las condiciones de sus respectivos proveedores. Al
> utilizar o exportar los resultados, el usuario acepta dicha responsabilidad.

| | |
|---|---|
| Estado | **v0.5.1** publicada el 2026-12-25 ([release](https://github.com/guigerdts/ScannerIPTV/releases/tag/v0.5.1)) · Fase 0 cerrada y ratificada · Fase 1 aprobada el 2026-12-13 · Fase 1 bis aprobada el 2026-12-14 · correcciones T1.1–T9.2 cerradas y auditadas · descubrimiento, validación, catálogo y exportación verificados en corrida real · **v0.5.1: correcciones forenses F-01–F-10** · v0.5.0 publicada previamente (registro autónomo de capacidades) · v0.4.2 publicada previamente (identificación de versión) · N-04 resuelto en CI Linux ([run 51820480018](https://github.com/guigerdts/ScannerIPTV/actions/runs/51820480018), `go test -race` sobre `1bf9eb6`) |
| Entorno objetivo | Ubuntu (aarch64) dentro de Termux, ejecución local |
| Documento normativo | [`SPEC.md`](./SPEC.md) — **v2**, descubrimiento autónomo como núcleo |
| Versión normativa anterior | [`docs/historico/SPEC-v1-original-2026-12-13.md`](docs/historico/SPEC-v1-original-2026-12-13.md) — v1 verbatim, sha256 `6da42f65…3790` |
| Reglas para agentes | [`AGENTS.md`](./AGENTS.md) |

## Precedencia documental

1. **Este README** es la fuente de verdad operativa: interpretación precisa, contratos y estado del roadmap.
2. **`SPEC.md`** es el documento normativo vigente (**v2**, 2026-12-14), que sustituye la definición v1.
   Ante una discrepancia de redacción o de alcance, la intención normativa es la de `SPEC.md`; ante una
   discrepancia de interpretación, detalle técnico o estado, manda este README. Toda divergencia debe
   corregirse aquí, no en `SPEC.md`.
3. **`docs/historico/SPEC-v1-original-2026-12-13.md`** conserva la especificación v1 verbatim. Es evidencia
   histórica, no normativa vigente: no se edita y no se usa para resolver el alcance actual.
4. **`AGENTS.md`** contiene solo reglas de trabajo para agentes; no define producto.

Las etiquetas `R<n>` de este documento corresponden a la numeración de secciones de `SPEC.md`, de modo
que cada requisito es rastreable en ambos archivos.

## 0. Alcance vigente (`SPEC.md` v2, 2026-12-14)

`SPEC.md` v2 define el producto como un **sistema autónomo de descubrimiento, rastreo, extracción, análisis,
validación y consolidación de fuentes IPTV públicas**: encuentra listas y recursos por iniciativa propia y
genera un M3U con los canales que cumplen los criterios de funcionalidad. El usuario **no** necesita aportar
una lista para iniciar el descubrimiento; la entrada manual es una modalidad complementaria de siembra,
corrección o ampliación.

Estado real, sin ambigüedad:

- **Implementado y probado localmente:** la capa de análisis/validación/consolidación/exportación (L0–L5,
  detección por contenido, parsers, transporte con SSRF, nueve estados, D5, dedupe, journal redactado,
  publicación atómica). Es la mitad "validar" del producto y se conserva intacta.
- **Capa de descubrimiento implementada, probada y validada con corridas reales (2026-12-15):** el motor
  descubre fuentes sin `--input`, extrae canales y los entrega al validador. El informe real registra
  **A-D1 cumplido** (24 consultas con 2 proveedores reales), **A-D7 cumplido** (2291 canales extraídos) y
  **A-D8 cumplido** (canales con `advance.ok` sobre fuentes descubiertas). La evidencia está en
  [`docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`](docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md);
  el estado vigente y las limitaciones están en
  [`docs/operatividad/2026-12-15-bloqueos-externos.md`](docs/operatividad/2026-12-15-bloqueos-externos.md).
- **Registro autónomo de capacidades (v0.5.0, publicada el 2026-12-24):** el
  descubrimiento dejó de usar una lista fija de proveedores. El registro (`internal/discovery/registry.go`)
  enumera los seis adaptadores (`github`, `gitlab`, `hn`, `iptvindex`, `webindex`, `websearch`), evalúa su
  disponibilidad (`ready`, `ready_with_configuration`, `configuration_required`, `credentials_required`,
  `temporarily_unavailable`, `unsupported`), inicializa y ejecuta los operativos y reporta el requisito
  exacto de los que no lo son. `iptvindex` usa el índice público canónico sin configuración y deduplica su
  descarga por URL de índice; `webindex` y `websearch` se activan declarando `discovery.web_indexes` o
  `discovery.web_search_url`. El informe separa ocho métricas (`queries_executed`, `physical_downloads`,
  `processed_documents`, `unique_sources`, `extracted_channels`, `unique_channels`, `validated_channels`,
  `exported_channels`). Evidencia real del 2026-12-23 en
  [`docs/operatividad/2026-12-23-registro-autonomo-capacidades.md`](docs/operatividad/2026-12-23-registro-autonomo-capacidades.md).
- **Variabilidad de fuentes públicas:** la disponibilidad de los canales cambia entre corridas; `unstable` no
  se exporta. El tope `max_channels` es first-come y el informe expone extraídos frente a entregados.
- **Responsabilidad del usuario:** ScannerIPTV informa y valida técnicamente; no certifica titularidad,
  licencias ni autorización legal. No hay compuerta manual de derechos: la exportación se rige solo por
  D5/L5 y la advertencia oficial se muestra en la CLI y en este documento.
- **W3U:** formato **no soportado** con motivo explícito (sin adaptador ni especificación verificable). No
  bloquea el cierre ni exige muestras externas; no se confunde con un catálogo JSON.
- **"Autónomo" cubre dos sentidos que aquí se distinguen:** *autonomía de ejecución* (sin backend propio,
  local) y *autonomía de descubrimiento* (busca fuentes por sí mismo). La autonomía de descubrimiento está
  implementada y validada con corridas reales el 2026-12-15; como la disponibilidad de fuentes públicas varía
  entre corridas, cada resultado describe la observación de esa corrida y no una disponibilidad permanente.
- La versión normativa anterior (validador de fuentes aportadas) se conserva verbatim en
  [`docs/historico/SPEC-v1-original-2026-12-13.md`](docs/historico/SPEC-v1-original-2026-12-13.md)
  (sha256 `6da42f65…3790`). No fue un fracaso: cumplió su especificación.
- **Estado de las capacidades:** el descubrimiento, la extracción y la validación multimedia reales cuentan
  con evidencia de corridas reales (A-D1, A-D7, A-D8; ver §15.1 y §19.3). Las limitaciones subsistentes
  están en `docs/operatividad/2026-12-15-bloqueos-externos.md`; no se declara terminada ninguna capacidad
  sin evidencia. La auditoría que motivó el cambio de alcance está en
  [`docs/auditoria/2026-12-14-informe-auditoria-producto.md`](docs/auditoria/2026-12-14-informe-auditoria-producto.md).

## Entregables documentales

El análisis de Fase 0 vive en `docs/fase-0/`; los contratos de Fase 1 —entregados, corregidos y **aprobados
por el propietario el 2026-12-13** (evidencia en `SPEC.md` §24)— en `docs/fase-1/`; los fundamentos del
descubrimiento en `docs/fase-0-ampliada/`; y la especificación anterior en `docs/historico/`. Este README
solo resume y decide.

| Documento | Contenido |
|---|---|
| [`01-diagnostico-entorno.md`](docs/fase-0/01-diagnostico-entorno.md) | Medición real de plataforma, runtimes, multimedia y red |
| [`02-comparativa-tecnologica.md`](docs/fase-0/02-comparativa-tecnologica.md) | Python vs. Node vs. Go con métricas propias |
| [`03-decisiones.md`](docs/fase-0/03-decisiones.md) | D1–D8 con alternativas, evidencia, riesgos y decisión ratificada |
| [`04-arquitectura.md`](docs/fase-0/04-arquitectura.md) | Arquitectura, módulos, contratos, concurrencia, seguridad, estructura |
| [`05-trazabilidad.md`](docs/fase-0/05-trazabilidad.md) | Matriz R1–R18 → módulo → prueba y A1–A20 → evidencia |
| [`06-plan-pruebas-y-riesgos.md`](docs/fase-0/06-plan-pruebas-y-riesgos.md) | Estrategia de pruebas, fixtures, riesgos y puertas de calidad |
| [`fase-1/01-contratos.md`](docs/fase-1/01-contratos.md) | Tipos, directivas, interfaces, invariantes I1–I16 y taxonomía de errores (revisión 2) |
| [`fase-1/02-estados-y-advertencias.md`](docs/fase-1/02-estados-y-advertencias.md) | Niveles L0–L5, 9 estados, códigos de advertencia y mapeo a estado |
| [`fase-1/03-reglas-de-funcionamiento.md`](docs/fase-1/03-reglas-de-funcionamiento.md) | Configuración, CLI, límites, journal, determinismo y capacidades declaradas |
| [`fase-0-ampliada/README.md`](docs/fase-0-ampliada/README.md) | Índice y cobertura de los 25 contenidos de la Fase 0 ampliada (diseño del descubrimiento) |
| [`fase-0-ampliada/10-evaluacion-d1-d8.md`](docs/fase-0-ampliada/10-evaluacion-d1-d8.md) | Evaluación individual de D1–D8 bajo el producto ampliado |
| [`historico/SPEC-v1-original-2026-12-13.md`](docs/historico/SPEC-v1-original-2026-12-13.md) | Especificación v1 verbatim (validador de fuentes aportadas), sha256 `6da42f65…3790` |
| [`auditoria/2026-12-14-informe-auditoria-producto.md`](docs/auditoria/2026-12-14-informe-auditoria-producto.md) | Auditoría adversarial que motivó el cambio de alcance |


## 1. Objetivo, alcance y expectativa del usuario (`R1`, `R16`, `R17`)

Construir un **sistema autónomo de descubrimiento y validación** de fuentes IPTV públicas cuyo resultado
principal sea un archivo M3U utilizable. El producto es el archivo; el resto del sistema existe para
garantizar que ese archivo contenga solo canales que realmente reproducen, y que el sistema encuentre las
fuentes por sí mismo sin exigir una lista previa (`SPEC.md` §1, §5).

**No es** (límite duro, no preferencia):

- un reproductor IPTV;
- un panel de administración o curaduría manual de canales;
- un verificador de disponibilidad HTTP;
- un buscador de enlaces sueltos o un crawler sin límites presentado como producto terminado;
- un renombrador de archivos o cambiador de extensión;
- un generador de listas con URLs no probadas;
- un marcador automático de "funciona" ante HTTP 200;
- un cliente de una API externa o backend cloud propio obligatorio;
- un prototipo basado solo en mocks;
- un módulo, plugin o integración de otra aplicación IPTV;
- una herramienta que eluda DRM, autenticación, geobloqueo o límites del proveedor.

## 2. Principios verificables (`R2`)

Cada principio se traduce en una condición comprobable, no en una intención:

| Principio | Condición verificable |
|---|---|
| Completitud | El sistema cubre ingesta, detección, parsing, validación multimedia, clasificación y exportación. Un entregable que solo verifica URLs no cumple. |
| Autonomía de ejecución | Se ejecuta sin backend propio ni servicio cloud obligatorio; solo requiere red hacia las fuentes. |
| Autonomía de descubrimiento | Encuentra fuentes sin que el usuario aporte una lista; la entrada manual es semilla complementaria, no requisito. Motor implementado y validado con corridas reales (A-D1, A-D7, A-D8 cumplidos). W3U es formato no soportado; la exportación se rige por D5/L5. |
| Independencia | No importa, modifica ni depende de otra aplicación IPTV; la verificación de salida es propia (contrato M3U). |
| Automatización | De fuente a `ListaIPTV.m3u` sin intervención por canal. |
| Veracidad | Ningún canal se declara funcional por DNS, TCP o HTTP 200. Requiere evidencia multimedia (§9). |
| Tolerancia a fallos | Fallo permanente, temporal, restricción del proveedor, error de formato y limitación del entorno se distinguen y se clasifican distinto. |
| Preservación | Metadatos útiles conservados; URLs de reproducción intactas byte a byte. |
| Evidencia | Cada capacidad declarada tiene prueba reproducible asociada. Sin prueba, la capacidad figura como no soportada. |
| Seguridad | Sin evasión de DRM, control de acceso, geobloqueo ni límites. Solo fuentes y credenciales autorizadas. |
| Entrega orientada al usuario | El resultado es el archivo. Logs y diagnósticos son auxiliares. |

## 3. Entorno (`R3`)

Verificado en esta máquina el 2026-12-13:

| Dato | Valor |
|---|---|
| SO / arquitectura | Ubuntu 25.10 (PRoot sobre Termux), kernel `6.17.0-PRoot-Distro`, `aarch64` |
| CPU | 8 núcleos ARM64 |
| Memoria | 7,4 GB RAM + 8 GB swap (swap en uso: memoria efectiva escasa) |
| Almacenamiento | `/` al 97 % — ≈8 GB libres |
| Python | 3.13.7, con `EXTERNALLY-MANAGED` (instalar en venv, no con `pip` de sistema) |
| Herramientas | `uv` 0.11, `node` 22, `gcc` 15, `clang` 21, `rustc` 1.100, `curl` 8.14, `git` 2.51 |
| Multimedia | `ffmpeg`/`ffprobe` 9.0.2 (build Termux) con demuxers `hls`, `dash`, `mpegts`, `rtmp` y protocolo `https`. Sin reproductor local |
| Coste medido | ffprobe ≈ **240 ms y 30 MB por invocación**; validación L5 real ≈ 6,3 s; paralelismo 8× rinde 1,85× |
| Toolchain Go | `go1.27.4 android/arm64` (binario de Termux). Usar `go version`; `go --version` no es sintaxis válida |
| Red | DNS y HTTPS saliente funcionales; registries npm/Go rápidos; `uv venv` + instalación de 5 paquetes en 5,2 s |
| Pruebas locales | Loopback `127.0.0.1:0` operativo → servidores mock viables |
| Repositorio | Sin `git init`, sin código |

Consecuencias operativas:

- Nada se asume disponible: cada dependencia, comando, puerto o capacidad se comprueba antes de usarla.
- El espacio libre es escaso: fixtures pequeños, sin volcar segmentos completos, limpieza tras cada corrida.
- ffprobe es la operación más cara del sistema: solo en el nivel de decodificación, nunca como sonda de red.
- El motor se separa de la invocación. Primera entrega: CLI. Sin GUI.
- Detalle completo y comandos de reproducción en `docs/fase-0/01-diagnostico-entorno.md`.

## 4. Entradas admitidas (`R4`)

La detección es **por contenido**: firmas, estructura, encabezados HTTP, tipo MIME. La extensión es un
indicio secundario y nunca determina el parser.

| Fuente | Detección requerida | Estado |
|---|---|---|
| M3U básico y extendido | Contenido `#EXTM3U` / `#EXTINF` | Implementado |
| M3U8 como lista IPTV | Igual que M3U, decodificado UTF-8 | Implementado |
| M3U8 como manifiesto HLS | `#EXT-X-` → **no es lista**, es un stream | Implementado |
| W3U (JSON IPTV) | Se reconoce la firma para rechazarlo con precisión | **Formato no soportado** (D8, §13.1-B3); no bloquea el cierre |
| JSON de catálogo IPTV | API Xtream validada como catálogo; JSON arbitrario se rechaza como desconocido | Implementado solo para Xtream; **distinto** de W3U |
| URL remota HTTP/S | Descarga + detección; redirecciones válidas; sin extensión es normal | Implementado |
| Stream directo | URL provista por el usuario → entra al motor de validación | Implementado |
| Xtream Codes | Server/base URL + usuario + contraseña; catálogo Live, categorías, metadatos | Implementado |
| Stalker/MAG | Solo con autorización, documentación/muestras verificables y viabilidad técnica | **No soportado** hasta prueba real |
| XMLTV/EPG | Fuente auxiliar; nunca es playlist | Implementado (auxiliar) |

Reglas de precisión:

- Un formato no identificable con evidencia suficiente se clasifica **desconocido/no soportado** con causa
  explícita. Nunca se procesa en silencio como M3U.
- Cambiar la extensión no convierte un formato en otro.
- Xtream es una API de catálogo, no una extensión de archivo.

### 4.4 Clasificación de recursos

Cada recurso se clasifica antes de procesarse, y la clasificación enruta el componente:

| Recurso observado | Tipo | Destino |
|---|---|---|
| `#EXTM3U` + entradas `#EXTINF` | Lista de canales | Parser M3U |
| `#EXT-X-STREAM-INF` | Manifiesto HLS maestro | Validador HLS (validar variante) |
| `#EXT-X-TARGETDURATION` + segmentos | Manifiesto HLS de medios | Validador HLS (probar segmentos) |
| `.mpd` / `<MPD>` | Manifiesto MPEG-DASH | Validador DASH |
| Paquetes `0x47` de 188 bytes | Contenedor MPEG-TS | Validador de contenedor |
| `<tv>` | Guía XMLTV | Módulo EPG |
| JSON de catálogo | Fuente Xtream/adaptador | Cliente de catálogo |
| HTML, login, vacío | No es stream | Error de formato |

Un manifiesto de un solo canal **nunca** se trata como lista de canales.

## 5. Parsing y normalización (`R5`)

El parser debe comprender: `#EXTM3U`, `#EXTINF` y duración, nombre visible, `tvg-id`, `tvg-name`,
`tvg-logo`, `group-title`, atributos adicionales, **directivas M3U por entrada y globales**, URL asociada,
comentarios, líneas vacías, Unicode y entradas malformadas.

Una entrada no es solo metadatos: es un bloque ordenado de directivas más una URL. El contrato
(`fase-1/01` §3) conserva ese bloque y lo re-emite.

| Directiva | Clase | Se re-exporta | Motivo |
|---|---|---|---|
| `#EXTVLCOPT:http-user-agent` | transporte | Sí | El reproductor la necesita para pedir el recurso |
| `#EXTVLCOPT:http-referrer` / `http-referer` | transporte | Sí | Igual; muchos proveedores exigen Referer |
| `#EXTHTTP` con `User-Agent`, `Referer` y cabeceras | transporte | Sí | Idem |
| `#EXTGRP` | metadatos | Sí | Agrupación visible |
| Comentario inocuo | comentario | Sí | No altera la reproducción |
| `#KODIPROP` con clave de licencia o descifrado | no soportado | **No** | Sería evasión de DRM; la entrada pasa a `no compatible` |
| Cualquier directiva de descifrado o de plugin del reproductor | no soportado | **No** | Queda fuera del perfil soportado |

Requisitos verificables:

- Cada `#EXTINF` se asocia a exactamente una URL y a **sus** directivas; una directiva de otra entrada no
  se hereda ni se mezcla.
- Atributos entrecomillados con espacios y comas internas no rompen la separación nombre/atributos.
- Una entrada incompleta se detecta y se reporta **sin desplazar** la asociación de las siguientes.
- Metadatos y directivas desconocidas se conservan cuando es seguro hacerlo; nunca se inventan.
- Duplicados se detectan por criterio explícito y documentado (`fase-1/02` §4.2: URL, cabeceras y `tvg-id`
  idénticos); **nombre igual no es duplicado**.
- La URL **absoluta** de reproducción no se reescribe: tokens, parámetros, rutas, cabeceras y credenciales
  se preservan byte a byte. Solo se resuelven URLs **relativas**, contra la base correcta (playlist remota
  tras redirecciones, directorio de la playlist local o manifiesto padre según corresponda).
- Se conservan `RawURL` (lo que llegó) y `URL` (lo que se exporta). Si la URL era absoluta, son idénticos.
- Ningún secreto aparece en logs, informes ni nombres de archivo.

## 6. Arquitectura de módulos (`R12`)

Responsabilidades separadas, contratos explícitos, pruebas independientes por módulo:

| Módulo | Responsabilidad | No hace |
|---|---|---|
| Ingesta | Obtener recurso local/remoto, límites de tamaño | Interpretar formato |
| Detección | Clasificar el recurso (§4.4) | Parsear |
| Parser M3U | Modelo de playlist y metadatos | Validar red |
| Cliente Xtream | Autenticar, listar Live/categorías, construir URLs | Validar streams |
| URL/red normalización | Resolver relativas, preservar original | Reescribir tokens |
| Transporte HTTP/TLS | Timeouts, reintentos, TLS, headers, SSRF guard | Decidir clasificación |
| Adaptadores multimedia | HLS, DASH, TS: estructura y segmentos | Descargar sin límite |
| Validación de contenido | Evidencia multimedia real | Emitir resultado de usuario |
| Clasificación/reintentos | Política y estados finales | Generar salida |
| Concurrencia/cola | Límites, cancelación, progreso | Lógica de protocolo |
| Generador M3U | Serializar y publicar atómicamente | Validar canales |
| Persistencia | Estado temporal, historial técnico | Guardar secretos en claro |
| CLI | Invocación y salida de usuario | Contener lógica de dominio |

## 7. Pipeline

```
entrada → detección/validación de formato → parsing o adaptador de catálogo
        → normalización (URL intacta) → encolado con concurrencia limitada
        → validación escalonada (§8) → clasificación (§9) → revalidación de estabilidad
        → serialización M3U → re-parse independiente → publicación atómica
```

Contratos completos, modelo de concurrencia, taxonomía de errores y estructura de directorios:
[`docs/fase-0/04-arquitectura.md`](docs/fase-0/04-arquitectura.md).

```
cmd/iptvscan/      main + wiring
internal/
  cli config contract app
  source detect m3u adapters xtream epg
  transport urlutil media validate classify
  jobs journal atomicfile apperr
testdata/  tests/integration/
```

## 8. Niveles de evidencia de validación (`R6`, `R7`)

Ningún nivel por sí solo autoriza "FUNCIONAL". **`FUNCIONAL` y `FUNCIONAL CON ADVERTENCIAS` exigen L5**:
detección de pistas (L4) no es reproducción sostenida.

| Nivel | Comprueba | Evidencia que aporta | No prueba |
|---|---|---|---|
| L0 Red | DNS, TCP, TLS, certificado | Alcanzabilidad del host | Que exista contenido |
| L1 HTTP | Código, headers, redirecciones, tipo de contenido | Respuesta legítima del origen | Que sea multimedia |
| L2 Estructura | Manifiesto, lista o contenedor interpretable; URLs relativas resueltas | Formato interpretable | Que los segmentos existan |
| L3 Recursos | Segmentos/recursos referenciados accesibles y con tamaño plausible | Contenido descargable | Que sea decodificable |
| L4 Decodificación | Pistas de vídeo/audio detectadas, códec/contenedor reconocidos (`ffprobe` sobre bytes locales, sin red) | Multimedia interpretable | **Que el contenido avance** |
| L5 Avance | Ventana acotada: el tiempo de media avanza sobre bytes reales, medido con parser propio | Reproducción sostenida en la ventana | Compatibilidad con todo reproductor |

Cómo se mide L5 (detalle en `fase-1/02` §1.1):

- **No** se vuelve a invocar ffprobe: D3 lo reserva a L4.
- Fuente segmentada: ≥ 2 segmentos en orden con timestamps monótonos y delta de media ≥
  `validate.advance_min_media` (default 1 s).
- Fuente continua: lectura durante `validate.advance_window` con PTS/`tfdt` avanzando.
- Un segmento aislado no demuestra avance. Una ventana que no alcanza la evidencia mínima deja el canal en
  `INDETERMINADO`, nunca en "con advertencias".

Relación L4/L5 (una sola verdad, código y documentos alineados):

- **L4 aporta** que el medio tiene al menos `validate.min_tracks` pista(s) decodificable(s) con códec y
  contenedor reconocidos. No demuestra avance, duración ni que el flujo siga vivo.
- **L5 aporta** el avance real de media sobre bytes obtenidos por nuestro transporte: unidades, delta de
  media y discontinuidades. Es la única evidencia que autoriza `FUNCIONAL` / `FUNCIONAL CON ADVERTENCIAS`.
- **L4 es puerta de L5** en todas las rutas (manifiesto o stream directo): sin L4 no se intenta L5, porque el
  contrato exige decodificar antes de medir (tabla por recurso, `fase-1/02` §1.2).
- **ffprobe ausente** produce `probe.unavailable` y el canal queda `INDETERMINADO` (doc 03, `ffprobe.path`).
  El veredicto no se apoya en la evidencia de ffprobe, pero sí requiere que L4 pueda ejecutarse.
- **ffprobe recibe bytes locales**, nunca la red: la muestra es acotada (256 KiB) y su truncamiento no es un
  límite excedido.

Reglas:

- HTML de error, página de login o respuesta vacía nunca cuentan como stream.
- HLS en vivo: se prueban segmentos acotados, nunca la emisión completa.
- Los formatos no soportados se reportan como **NO COMPATIBLE**, no como caídos.
- Un stream directo sin manifiesto **no es inválido por eso**: su L2 es el reconocimiento de contenedor por
  bytes, no la existencia de un `.m3u8`. Un MPD válido, en cambio, solo habilita L3.
- Herramientas locales (ffmpeg/ffprobe) solo se usan si están disponibles y verificadas en el entorno.
- La prueba genérica no autoriza a afirmar compatibilidad con cualquier reproductor.

## 9. Clasificación de canales (`R7`)

Estados únicos, definidos en un solo lugar del código:

| Estado | Criterio de entrada |
|---|---|
| FUNCIONAL | Alcanzó **L5** con multimedia válido y sin advertencias de clase `playback` |
| FUNCIONAL CON ADVERTENCIAS | Alcanzó **L5** con incidencias `playback` no impeditivas |
| INESTABLE | Alcanzó L5 y dejó de funcionar dentro de la ventana de estabilidad, o continuidad bajo umbral |
| NO DISPONIBLE | Inaccesible tras agotar la política de reintentos (404/410 persistentes) |
| ERROR DE AUTENTICACIÓN | Credenciales o autorización rechazadas; no se reintenta |
| ERROR DE FORMATO | Entrada o respuesta no interpretable |
| ERROR DE RED | DNS, conexión, TLS, timeout u otra incidencia de transporte |
| NO COMPATIBLE | Formato o características fuera del perfil soportado: DRM, esquema, contenedor |
| INDETERMINADO | Evidencia insuficiente para un veredicto fiable, incluida L5 sin evidencia mínima |

- Un timeout aislado **no** descarta un canal: primero se aplica la política de reintentos.
- Un veredicto no se emite con una única prueba instantánea. L4 sin L5 es `INDETERMINADO`.
- La lista por defecto incluye **solo `FUNCIONAL`**. Los `INDETERMINADO` y los estados fallidos no se
  incluyen nunca como si fueran funcionales.
- `--include-warnings` añade `FUNCIONAL CON ADVERTENCIAS`. `--strict` fuerza solo `FUNCIONAL` y anula
  `export.include_warnings` de la configuración. Juntos son un error de uso (D5).
- Solo las advertencias de clase `playback` rebajan un canal a `FUNCIONAL CON ADVERTENCIAS`. Las de clase
  `metadata` (p. ej. sin logo, sin coincidencia EPG, sin grupo, sin `tvg-name`, nombre duplicado o
  discordante, extensión atípica, URL repetida) se registran en el journal y **nunca** alteran el estado: no
  son problemas de reproducción. Lista normativa en `fase-1/02` §4.

## 10. Reintentos, concurrencia y límites (`R8`, `R9`)

Todo parámetro es configuración documentada, no constante oculta. Valores iniciales **propuestos** (a
validar en Fase 0/3; no son requisitos del usuario):

| Parámetro | Propuesta inicial |
|---|---|
| Timeout DNS / conexión / lectura | 5 s / 5 s / 10 s |
| Intentos por canal | 3 (1 + 2 reintentos) con backoff exponencial y jitter |
| Timeout total por canal | 60 s |
| Concurrencia global / por host | 8 / 2 |
| **Procesos `ffprobe` simultáneos** | **2** (tope global, conservador; pendiente de benchmark) |
| Tamaño máximo de playlist | Límite configurable, con streaming o lotes |
| Segmentos HLS probados | 2–3, con tope de bytes por canal |
| Ventana de avance L5 / estabilidad | 2 s (mínimo 2 segmentos) / 10 s |
| Criterio de duplicado | URL efectiva idéntica (huella SHA-256) **y mismas cabeceras de transporte** + mismo `tvg-id`; nunca solo nombre |

Los tres límites de concurrencia son independientes y no se sustituyen: `jobs.workers` acota tareas,
`jobs.per_host` acota conexiones por proveedor y `jobs.media_procs` acota procesos multimedia vivos. Un
worker que espera turno de `ffprobe` no debe retener una conexión HTTP abierta si puede evitarlo.

Requisitos no negociables: cancelación segura, detección de tareas sin progreso, progreso por etapas,
recuperación ante interrupción cuando sea viable, protección contra ejecución duplicada de la misma tarea,
límites de conexión por host para no saturar al proveedor, y métricas de tiempo/memoria/throughput/errores.
No se aumenta la concurrencia sin medir el efecto sobre la red y el dispositivo.

## 11. Contrato de salida (`R10`)

| Artefacto | Formato | Condición |
|---|---|---|
| `ListaIPTV.m3u` | M3U extendido, UTF-8, `#EXTM3U` | Salida por defecto; nombre configurable |
| `ListaIPTV.m3u8` | La misma lista, extensión UTF-8 | Alternativa equivalente, nunca manifiesto HLS |
| `GuiaIPTV.xml` | XMLTV | Opcional, siempre archivo separado |
| W3U/JSON | JSON según esquema validado | JSON de catálogo solo con exportador implementado y probado. W3U es **formato no soportado** con motivo explícito (D8); no se exporta por conjetura y no bloquea el cierre |

Invariantes del M3U publicado:

- Encabezado `#EXTM3U` y entradas `#EXTINF` bien formadas.
- Exactamente una URL de reproducción por entrada; sin huérfanas, vacías ni truncadas.
- Nombres y atributos saneados en un único punto (`internal/m3u`): ningún `\r`/`\n` ni carácter de control
  puede introducir entradas, directivas o URLs adicionales; comillas y barras invertidas se escapan de forma
  coherente con el parser. Un contenido no serializable de forma segura se rechaza con error explícito.
- `tvg-id`, `tvg-name`, `tvg-logo`, `group-title` preservados cuando existen.
- Directivas de transporte preservadas con su entrada (`#EXTVLCOPT`, `#EXTHTTP`, `#EXTGRP`), en su orden
  original y antes de la URL. Las directivas de DRM o descifrado **no** se exportan.
- URL efectiva correcta: la absoluta se copia byte a byte; la relativa se resuelve contra su base y nunca se
  reconstruye una absoluta.
- Orden original por `Seq`, independiente del orden de finalización de las goroutines.
- Parámetros, tokens y cabeceras requeridos intactos.
- Sin duplicados confirmados.
- UTF-8 válido (la extensión `.m3u` no implica codificación antigua).

**Publicación atómica obligatoria:** escribir temporal → re-parsear con un parser independiente →
verificar en modo estricto sintaxis, codificación, ausencia de caracteres de control y emparejamiento
`#EXTINF`/URL → revalidar según ventana de estabilidad → mover a destino. Una lista truncada o inválida
nunca se publica como resultado satisfactorio. El `rename` atómico es el punto de commit: un fallo posterior
—por ejemplo al registrar el manifiesto en `exportplan.Publish`— se informa como diagnóstico post-commit
(`ManifestError`) y nunca convierte una publicación confirmada en error.

**Política de exportación (`D5`, ratificada):** por defecto solo `FUNCIONAL`; `--include-warnings` añade
`FUNCIONAL CON ADVERTENCIAS`; `--strict` fuerza solo `FUNCIONAL` y anula `export.include_warnings` de la
configuración; ambos flags juntos son error de uso (salida `2`). Ningún flag exporta estados fallidos ni
`INDETERMINADO`. El detalle de la clasificación de advertencias está en §9 y en
[`docs/fase-1/02-estados-y-advertencias.md`](docs/fase-1/02-estados-y-advertencias.md).

**Corrida parcial:** si alguna fuente falla como unidad o queda truncada a mitad de lectura y al menos un
canal es exportable, se publica el artefacto y se marca la corrida como parcial (línea `PARTIAL` en stderr,
`"partial": true` y `sources_failed`/`sources_truncated` en `summary.json`). No se presenta como corrida
completa. `--strict-sources` convierte esa situación en fallo sin artefacto (salida `1`). Una fuente de
formato no soportado (W3U) se reporta con estado propio `unsupported` y aviso preciso, pero **no** cuenta
como fuente fallida, no marca parcialidad y no bloquea `--strict-sources`. El truncamiento por límite se
marca siempre como `truncated`, aunque no se haya podido extraer ningún canal. Detalle en
[`fase-1/03`](docs/fase-1/03-reglas-de-funcionamiento.md) §2.2.

## 12. Seguridad y datos (`R11`, `D6`)

- Credenciales Xtream son secretos: no se imprimen, no se registran en claro, no se incluyen en informes ni
  en archivos distintos de las URLs que las necesitan para reproducir.
- **Redacción por denegación**: el journal oculta `userinfo`, todos los valores de `query`, el `fragment` y
  todos los segmentos de `path` salvo el último cuando parece un nombre de archivo inocuo. No existe una
  lista blanca de parámetros "seguros". Detalle en `fase-1/03` §6.1.
- Se conserva un `fingerprint` SHA-256 de la URL efectiva para trazabilidad, nunca la URL completa.
- El artefacto de salida conserva la URL íntegra y sus cabeceras: es lo que el reproductor necesita. La
  redacción no se aplica al M3U publicado.
- **Excepción operativa D6 ratificada (D-A4):** el índice SQLite local puede guardar la URL completa solo
  en `channel_endpoints` (archivo 0600, directorio 0700), tratada como equivalente al M3U de reproducción.
  Journal, frontier, provenance, resúmenes y manifiestos siguen redactados por denegación; la base no es
  fuente de verdad y puede reconstruirse desde los JSONL.
- Protección SSRF: rechazo de hosts privados/loopback/link-local y redirecciones hacia ellos, validación de
  esquema, tamaño y tipo de contenido, límite de descargas y segmentos. La única excepción es
  `transport.allow_loopback: true` en un archivo de configuración de pruebas locales; no existe flag de CLI
  para desactivar la guarda.
- **Cabeceras entre orígenes (cierre técnico de Fase 3).** El origen se define por esquema + host normalizado
  + puerto efectivo. Al cambiar de origen no se reenvían credenciales ni cabeceras personalizadas: se eliminan
  `Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `Referer` y toda cabecera de `#EXTHTTP`;
  sobrevive solo una allowlist mínima (`User-Agent`, `Accept`, `Accept-Language`). Se aplica a redirecciones
  HTTP, variantes y media playlists HLS, segmentos, `EXT-X-MAP`, init y media segments DASH y cualquier
  solicitud secundaria. No se confía en las cabeceras del manifiesto remoto entre orígenes. Detalle y pruebas
  en §19.3.
- El contenido recibido no se ejecuta.
- Sin evasión de DRM, autenticación, geobloqueo ni límites. Una directiva `#KODIPROP` de licencia convierte
  la entrada en `NO COMPATIBLE`; no se intenta descifrar.

## 13. Decisiones técnicas D1–D8 (ratificadas 2026-12-13)

Resueltas mediante medición y documentación (Context7 donde aplica), y **ratificadas por el usuario**. El
análisis completo —alternativas, ventajas, compatibilidad, evidencia, riesgos y contrapropuesta— está en
[`docs/fase-0/03-decisiones.md`](docs/fase-0/03-decisiones.md).

| ID | Decisión ratificada | Justificación en una línea | Estado |
|---|---|---|---|
| D1 | **Go 1.27, stdlib, sin CGO** | Concurrencia/cancelación nativas y binario único sin runtime en Termux; la CPU no es el factor decisivo | Ratificada |
| D2 | `net/http` + `context`, `Transport` propio, semáforo por host | Timeouts por fase, redirects controlados y límite por proveedor con stdlib | Ratificada |
| D3 | **ffprobe externo solo en L4** | Cubre HLS/DASH/TS sin reimplementar demuxers; 240 ms/30 MB obligan a reservarlo | Ratificada |
| D4 | DASH: validación de manifiesto + ffprobe, no cliente completo | Cubre "¿reproduce?" sin construir un cliente DASH; DRM → NO COMPATIBLE | Ratificada |
| D5 | **Solo `FUNCIONAL` por defecto**; `--include-warnings` añade advertencias; `--strict` anula la configuración | El usuario excluye advertencias del umbral predeterminado; solo las de clase `playback` rebajan el estado | Ratificada (invertida) |
| D6 | Historial en JSONL; sin URLs completas, solo huella y URL redactada; excepción operativa D-A4 para `channel_endpoints` en SQLite 0600 | Protección de credenciales (R11) con índice reconstruible para exportación | Ratificada con excepción documentada |
| D7 | Binario estático + `make build/test/lint/bench` | Instalación reproducible sin contenedores ni venv | Ratificada |
| D8 | W3U **no soportado** hasta tener spec o muestras | Sin evidencia verificable (búsqueda web 402); implementarlo sería violar R2 | Ratificada como no soportado |

D1–D8 están ratificadas por el usuario. Las correcciones de la auditoría de Fase 1 **no revocan** ninguna
decisión: añaden notas de precisión donde una frase contradecía un contrato corregido. El sentido
ratificado de cada decisión se mantiene.

### 13.1 Correcciones de la auditoría de Fase 1

| ID | Bloqueador | Documentos afectados | Resolución | Estado |
|---|---|---|---|---|
| B1 | `functional` sin L5 | `fase-1/01` §3–§5, `02` §1–§3, `03` §1, README §8–§9, AGENTS | L5 obligatorio; `Advance` medido con parser propio; ffprobe sigue solo en L4 | Resuelto |
| B2 | `play.window_short` contradictorio | `02` §4.1/§7, `06` | Código eliminado; ventana insuficiente → `indeterminate` con `advance.*` | Resuelto |
| B3 | W3U frente a D8 | README §4/§13.1, `03` §8.1, `05`, `06` | W3U clasificado como formato no soportado con motivo explícito; no bloquea el cierre; distinto del JSON de catálogo | Resuelto |
| B4 | Pérdida de directivas M3U | `fase-1/01` §3, README §5/§11, `06` | `Directive` + política de preservación; DRM no se exporta | Resuelto |
| B5 | URL original vs. efectiva | `fase-1/01` §3, README §5, `05`, `06` | `RawURL`/`URL`, reglas de resolución por base | Resuelto |
| B6 | DASH y streams directos | `02` §1.2, `03` §8, README §8 | Ruta de evidencia por tipo; MPD válido no autoriza funcional | Resuelto |
| B7 | Redacción de secretos | `fase-1/03` §6.1, README §12, `03-decisiones` D6 | Denegación por defecto; sin lista blanca; prueba de artefactos | Resuelto |
| B8 | Concurrencia global de ffprobe | `fase-1/03` §1/§4, `04-arquitectura` §6, README §10 | `jobs.media_procs` con semáforo global; default 2 conservador | Resuelto; valor óptimo pendiente de benchmark |
| B9 | Reintentos HTTP | `fase-1/03` §3, `02` §3, `06` | Tabla única por status/clase; 404/410 no se reintentan | Resuelto |
| B10 | Orden determinista | `fase-1/01` I15, `03` §7, README §11, `06` | `Seq` + buffer de reordenamiento antes de publicar | Resuelto |
| B11 | Fuentes múltiples y fallos parciales | `fase-1/03` §2.2, README §11/§14, `06` | `SourceResult`, marcado `PARTIAL`, `--strict-sources` | Resuelto |
| B12 | Validación de configuración | `fase-1/03` §1.1 | Tabla completa tipo/default/rango/relación; validación previa | Resuelto |

## 14. Roadmap (`R13`)

Estado actual: Fase 0 cerrada y ratificada (D1–D8). Fase 1 entregada, corregida (B1–B12) y **aprobada por
el propietario el 2026-12-13** (evidencia primaria en `SPEC.md` §24: mensaje del propietario de las 21:21:27
que declara la aprobación formal y abre Fase 2). Fase 2 implementada y probada localmente con suite verde
(`go test ./...`, `go vet`, `gofmt`), con `-race` verificado en CI Linux; su evidencia vigente es la
correlativa de A-D1/A-D7/A-D8. Fase 1 bis entregada y **aprobada por el
propietario el 2026-12-14**; Fase 2 bis (motor de descubrimiento) implementada, probada y validada con
corridas reales: A-D1, A-D7 y A-D8 quedaron **CUMPLIDOS** según el informe de operatividad del 2026-12-15. La
variabilidad de las fuentes públicas se documenta como limitación del dominio, no como fallo del producto.
W3U es un formato **no soportado** (sin bloqueo); el contrato de salida M3U es
propio y no depende de reproductores externos; la exportación se rige por D5/L5 y la responsabilidad legal es del usuario. El
repositorio está publicado en GitHub como `guigerdts/ScannerIPTV`
(público desde 2026-12-14, rama `main`, commit inicial `0e01abe`). `.gitignore` excluye `bin/`, `runs/`,
`ListaIPTV.m3u`, `.codegraph/` y los temporales de compilación y pruebas. Los informes de `docs/auditoria/`
conservan el estado histórico del momento en que se escribieron (rama `master`, 0 commits).

### Fase 0 — Inspección y diagnóstico

- [x] Revisar repositorio, historial y estado de trabajo (vacío, sin git)
- [x] Inspeccionar entorno: SO, arquitectura, recursos, dependencias, conectividad
- [x] Diagnóstico de riesgos y dependencias
- [x] Plan técnico trazable contra `R1`–`R18`
- [x] Comparativa tecnológica con métricas propias
- [x] Arquitectura, contratos y estructura de directorios
- [x] D1–D8 resueltas y ratificadas
- [x] Ratificación del usuario (D5 invertida: solo `FUNCIONAL` por defecto)
- **Evidencia:** `docs/fase-0/01`–`06`. **Cierre:** ratificación registrada en §13.

### Fase 0 ampliada — Descubrimiento autónomo (diseño)

- [x] Definición oficial, alcance y métricas de éxito
- [x] Arquitectura conceptual e integración con L0–L5
- [x] Motor de descubrimiento y contrato de proveedores
- [x] Crawler acotado, `robots.txt` y política de acceso
- [x] Evaluación del parser HTML (Context7; dependencia adoptada en Fase 1 bis/Fase 2 bis)
- [x] Descubrimiento recursivo, frontier persistente y procedencia
- [x] Modelo de fuentes/canales, estados independientes y deduplicación
- [x] Evaluación D1–D8 y matriz de reutilización Fase 1–3
- [x] Seguridad, límites, CLI/configuración y criterios de aceptación
- **Evidencia:** `docs/fase-0-ampliada/` (17 documentos). **Estado:** entregado como diseño; su implementación
  posterior quedó validada con corridas reales el 2026-12-15 (los documentos de diseño conservan su nota
  histórica; el estado vigente está en §0 y en `docs/operatividad/2026-12-15-bloqueos-externos.md`).

### Fase 1 — Especificación verificable

- [x] Requisitos trazables con IDs (R1–R18 ↔ contratos ↔ pruebas)
- [x] Contratos entre módulos revisados (`fase-1/01`)
- [x] Estados, errores, límites y criterios de clasificación cerrados (`fase-1/02`, `fase-1/03`)
- [x] Clasificación de advertencias: `playback` vs. `metadata` (D5)
- [x] Capacidades implementables vs. limitaciones reales (`fase-1/03` §8–§9)
- [x] Correcciones de auditoría B1–B12 aplicadas y verificadas (§13.1)
- [x] **Aprobación del usuario** — puerta de Fase 1: **DEMOSTRADA (2026-12-13)**. Evidencia: mensaje del
  propietario de las 21:21:27 que declara "La Fase 1 está formalmente APROBADA por el usuario" y abre Fase 2
  para implementar los contratos aprobados. Los registros "pendientes de aprobación" son el estado previo de
  las 21:13, conservados como historia. Ver `SPEC.md` §24 y PR-01 resuelto en
  `docs/fase-0-ampliada/16-plan-fases-y-pendientes.md`.
- **Salida:** contratos revisados y coherentes, base de la Fase 2. Fase 1 **entregada, corregida y aprobada**.

### Fase 2 — Implementación por módulos

- [x] Ingesta + detección + parser M3U con directivas y `RawURL`/`URL` (`internal/source`, `internal/detect`,
  `internal/m3u`)
- [x] Transporte HTTP/TLS con cabeceras por entrada + resolución de URLs (`internal/transport`,
  `internal/urlutil`)
- [x] Adaptadores HLS y contenedores (`internal/adapters/hls`, `internal/adapters/dash`)
- [x] Validación escalonada L0–L5, con L5 medido por parser propio (`internal/app`, `internal/media`)
- [x] Semáforo global de `ffprobe` (`jobs.media_procs`) (`internal/app`, `internal/media`)
- [x] `ffprobe` sin red: L4 interpreta solo bytes locales obtenidos por nuestro transporte (barrera SSRF
  verificada con pruebas; `internal/media`, `internal/app`)
- [x] Reintentos, concurrencia, cancelación y reordenamiento por `Seq` (`internal/transport`,
  `internal/jobs`)
- [x] Fuentes múltiples con publicación parcial marcada (`PARTIAL`) (`internal/source`, `internal/app`)
- [x] Cliente Xtream (`internal/adapters/xtream`)
- [x] Generador M3U + publicación atómica (`internal/m3u`, `internal/atomicfile`)
- [x] Integración extremo a extremo — **pruebas locales**: servidores `httptest` y muestras `ffmpeg`
  generadas en `t.TempDir()`. Demuestran el alcance local de A5 (URLs remotas y Xtream); no son evidencia
  de fuentes externas reales, y los mocks nunca sustituyen esa evidencia.
- **Evidencia:** `make test` verde (20 paquetes `ok`), `go vet ./...` limpio, `gofmt -l .` vacío,
  `make build` produce `bin/iptvscan` (ELF aarch64, `CGO_ENABLED=0`). Cobertura por paquete en el informe de
  Fase 2. `make race` no corre localmente en `android/arm64`, pero se verifica en CI Linux
  (`.github/workflows/race.yml`; ver §19.3 y `docs/operatividad/bloqueo-race-arm64.md`).
- **Salida:** base ejecutable con contratos de Fase 1. W3U es **formato no soportado** con motivo explícito
  (no bloquea el cierre); Stalker/MAG y DRM siguen fuera de alcance. Fase 2 implementada y probada
  localmente; su evidencia de fuentes reales es la correlativa de A-D1/A-D7/A-D8 (2026-12-15).

### Fase 2 bis — Motor de descubrimiento (implementado; operativo en descubrimiento desde Fase 4)

- [x] `F2B-00` … `F2B-08`: siete ejes y máquina de estados, contrato de proveedores, crawler acotado con
  `robots.txt` incondicional, extractor, frontier persistente, procedencia, ingesta y CLI `discover`.
- [x] `F2B-09` (orden maestra 2026-12-15): motor de consultas determinista, proveedor GitLab, BFS real sobre
  la frontier, `--resume`, `--report`, `--provider`, y validación/exportación de los canales descubiertos.
- [x] Motor de consultas: sin semillas genera variantes acotadas y deterministas desde términos IPTV
  (`iptv`, `m3u`, `lista iptv`, `iptv playlist`, `xtream codes`, `iptv-org`) y sus formatos; con semillas
  explícitas se usan literalmente. Nada de consultas infinitas ni de resultados distorsionados.
- [x] Proveedor GitLab (`/api/v4/projects`) independiente de GitHub: sin credenciales, cuota observada por
  cabeceras, degradación explícita. Proveedor sin credencial o caído es `unavailable`/`degraded` y la
  corrida continúa.
- [x] BFS real: las referencias extraídas de un documento se encolan y se rastrean; el orden es FIFO
  determinista, la profundidad y los presupuestos por documento/dominio/proveedor/host se aplican, y cada
  desenlace se persiste en la frontier (`lease`, `fetch_start`, `fetched`, `extracted`, `done`, `skipped`,
  `budget_exhausted`, `failed_permanent`).
- [x] `--resume <run_id>` reabre la corrida, reutiliza la semilla de backoff persistida y salta las tareas ya
  terminales. Como D6 prohíbe persistir URLs completas, la reanudación **reconsulta los proveedores** y
  recomputa el `task_id`; no re-extrae URLs del disco.
- [x] Integración aditiva: los canales descubiertos entran a `app.Run` (`Options.Channels`) y pasan por el
  mismo validador L0–L5, clasificación, journal y exportación que los leídos de fuentes. `discover` exporta
  `ListaIPTV.m3u` (o `--export`) con la misma política D5 (`FUNCIONAL` por defecto, `--include-warnings`,
  `--strict` incompatible).
- [x] CLI: `iptvscan discover [--config] [--providers|--provider] [--out|--report] [--export] [--dry-run]
  [--resume <run_id>] [--include-warnings] [--strict]`; `--dry-run` no toca red ni disco.
- [x] Suite local: `CGO_ENABLED=0 go test ./... -count=1` → 22 paquetes `ok`; `go vet` limpio;
  `gofmt -l .` vacío. Pruebas nuevas: motor de consultas, GitLab, BFS HTML→M3U, reanudación, deriva de
  configuración y flujo autónomo integral (sin entrada → proveedor → BFS → L5 → M3U exportado).
- [x] Evidencia real de proveedor (A-D1 cumplido según informe 2026-12-15): `IPTVSCAN_REAL_NETWORK=1` ejecutado aquí.
  GitHub respondió 5 candidatos (cuota 10/9) y GitLab 5 candidatos (cuota 500/499, primer resultado
  `iptv-org/iptv`). Corrida autónoma real acotada (sin `--input`): 2 proveedores, 16 consultas, 8
  candidatos, 4 documentos HTML rastreados, **0 canales**; las páginas de repositorio no son listas.
- [x] Reanudación real verificada sobre una corrida anterior: 0 documentos re-descargados, mismo informe.
- [x] E2E con fuente y canal **descubiertos en Internet** (A-D7). **Cumplido el 2026-12-15** (Fase 4):
  2291 canales extraídos de `Free-TV/IPTV/playlist.m3u8` y documentos vecinos, con URL íntegra; 48 entregados
  al validador. Evidencia: `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`.
- **Estado:** implementado; **operativo en descubrimiento desde Fase 4**. La ruta real es el árbol del
  repositorio por API, no su página HTML. GitHub y GitLab contra sus APIs públicas, sin credenciales ni
  scraping; fallo de árbol cae al rastreo HTML sin perder el candidato.
- **Evidencia:** `odd/tasks/fase-2-bis-motor-descubrimiento.md` (T1–T10, Log L1–L12),
  `odd/tasks/fase-4-operatividad-descubrimiento.md`, `docs/fase-1-bis/11-tickets.md`,
  `internal/{config,cli,discovery,app,e2e}`.

### Fase 4 — Operatividad real del descubrimiento (2026-12-15)

- [x] `RepositoryLister` aditivo: GitHub `git/trees?recursive=1`, GitLab `repository/tree` paginada
  (`X-Next-Page`); solo la raíz `owner/repo`; orden determinista; tope de archivos.
- [x] Fallback: un fallo del árbol no pierde el candidato (vuelve al rastreo HTML).
- [x] Cotas configurables `discovery.max_repositories`, `max_repository_files`, `max_channels`; informe con
  `candidates[].tree`, `totals.repositories`, `totals.channels_extracted`.
- [x] Corrida autónoma real 1: 3 repositorios, 12 documentos, 2677 canales extraídos, 0 funcionales (L4/L5
  fallaron por motivos reales de stream).
- [x] Corrida autónoma real 2: 2 repositorios, 2291 canales extraídos, 48 entregados, **3 `FUNCIONAL` con L5
  (`advance.ok`)**, `ListaIPTV.m3u` con 3 entradas (`#EXTINF`), salida 0.
- [x] Corrida 3 de reproducibilidad: mismas fuentes, 2 `FUNCIONAL` + 1 `unstable` (liveness externa), 2
  exportados; `unstable` no se exporta (D5).
- [x] `--resume` real: frontier reabierto, 0 documentos re-descargados, 114 candidatos recomputados URL-blind.
- [x] Suite: `CGO_ENABLED=0 go test ./... -count=1` verde (22 paquetes), `go vet` limpio, `gofmt` limpio.
- **Estado vigente:** A-D1, A-D7 y A-D8 **CUMPLIDOS** con evidencia del informe real; la variabilidad de
  fuentes públicas entre corridas se documenta y no invalida la demostración. W3U es formato no soportado.
- **Evidencia:** `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`,
  `docs/operatividad/extension-contrato-fase-4.md`, `docs/operatividad/herramientas-verificadas.md`.

### Fase 5 — Cierre integral de pendientes (2026-12-15)

- [x] G-6: una sola decisión L3 coherente en `inspectDirect` (`TestInspectDirectSingleL3DecisionLocalShort`,
  `TestInspectDirectSingleL3DecisionRemoteShort`).
- [x] G-2/G-5: cancelación antes del rename → sin artefacto y salida 3; rename confirmado → publicado aunque
  se cancele después; resumen con código de salida real; re-ejecución idempotente (`app.Report.Published`/
  `Cancelled`, `ExitForRun`; `TestPublishedResultSurvivesCancellationAfterRename`,
  `TestCancelledBeforePublishReturnsCancelled`, `TestRunRepublishIsIdempotent`).
- [x] Selección de archivos de repositorio por contenido/estructura con cotas y descartes nombrados
  (`repository.go`; `TestRunRepositoryContentSelectionDiscardsFalsePositives`).
- [x] Política de responsabilidad: se retiró el gate manual de derechos (`--source-rights`, `ChannelRights`,
  `ExportWithRights`, `RightsExcluded`, `contract/rights.go`). La exportación se rige solo por D5/L5; la
  advertencia oficial está en `internal/cli/notice.go` (`TestUsageIncludesResponsibilityNotice`) y en este
  README. La procedencia conserva proveedor, consulta, profundidad y veredicto, sin derechos.
- [x] Contrato de salida M3U propio: fixture `internal/m3u/testdata/contrato-salida.m3u`,
  `TestOutputContractFixtureRoundTrip` y `docs/operatividad/contrato-salida-m3u.md`. Sin dependencia de
  reproductores externos.
- [x] Deudas G-1/G-3/G-4/G-7: `limits.sniff_bytes`/`limits.probe_prefix_bytes` configurables, `localGet` sin
  fallback, temporales L4 bajo `TMPDIR`; símbolos muertos eliminados.
- [x] `-race`: limitación local android/arm64 documentada (`docs/operatividad/bloqueo-race-arm64.md`) y CI
  Linux con `CGO_ENABLED=1 go test -race ./... -count=1` (`.github/workflows/race.yml`), **ejecutado con
  resultado real**: run [49724028944](https://github.com/guigerdts/ScannerIPTV/actions/runs/49724028944)
  `success` sobre `44561e9`, y de nuevo `success` sobre `c6d914c` (run
  [49759992119](https://github.com/guigerdts/ScannerIPTV/actions/runs/49759992119)) tras ampliar el margen
  temporal de un test inestable de `internal/transport`. La primera ejecución (run 49723293081) falló con
  dos `DATA RACE` en contadores de prueba de `internal/discovery`; se sincronizaron con `atomic` y el
  detector quedó limpio. Las pruebas alternativas de estrés no se presentan como equivalentes a TSAN.
- [x] W3U y limitaciones: `docs/operatividad/2026-12-15-bloqueos-externos.md`; W3U es formato no soportado
  (`unsupported_format`/`w3u.unsupported`), sin implementar por conjetura y sin bloquear el cierre.
- **Matriz maestra:** `docs/operatividad/2026-12-15-matriz-maestra-cierre.md`; ticket:
  `odd/tasks/fase-5-cierre-integral.md`.

### Fase 3 — Pruebas reales

Evidencia: `internal/e2e/*_test.go` con medios reales generados por `ffmpeg` en `t.TempDir()` y servidores
`httptest` propios; CLI real (`cli.Run`) y relectura independiente del M3U publicado. Todo en verde con
`CGO_ENABLED=0 go test ./...`.

- [x] M3U válido, malformado, atributos variados — Flujos A/B, subtest `cuerpo_html`
- [x] M3U remoto y redirecciones — servidor `httptest` propio; redirección a IP privada bloqueada
  (`TestSecurityRedirectToPrivateIPBlocked`)
- [x] Xtream con credenciales válidas e inválidas — contra servidor Xtream **simulado** local
  (`TestFlowF_XtreamLocal`, `http_401`). Catálogo Xtream real `BLOQUEADO POR FALTA DE FUENTE AUTORIZADA`
- [x] HLS maestro y de medios; segmentos válidos, ausentes y transitorios — Flujos C/C2 (fMP4)/C3 (DRM),
  `TestLadderManifestTruncated`, `TestStabilityManifestBecomesUnstable`
- [x] MPEG-TS válido y HTML que simula stream — Flujo D; HTML→`format_error`
- [x] DNS, TLS, timeout, desconexión — `TestLadderFailureStates` (dns/connect), `TestLadderTimeout`,
  `TestFlowI_Cancellation`
- [x] Duplicados y metadatos incompletos — Flujo B; `TestFlowG_XMLTVMetadataWarnings` (`metadata` no degrada)
- [x] Listas grandes y múltiples hosts — `BenchmarkParseLargePlaylist` (5000 entradas); `jobs.per_host`
- [x] Cancelación, recuperación, escritura atómica — Flujo I; `atomicfile` (temp→re-parse→rename). El punto
  de commit es el `rename` exitoso: una cancelación anterior elimina el temporal y no publica; una posterior
  reporta publicación confirmada (§19.3)
- **Salida:** motor validado localmente de punta a punta (L0–L5, nueve estados, D5, SSRF, journal
  redactado). Los mocks/servidores propios demuestran mecánica y multimedia real local y no sustituyen
  evidencia de fuentes externas reales. A5 (URLs remotas y Xtream) está implementado y probado localmente;
  la ejecución contra fuentes externas autorizadas queda a cargo del operador y no exige reproductor
  externo. W3U se rechaza con `w3u.unsupported` como formato no soportado. Fase 3 implementada y probada
  localmente. El cierre técnico posterior corrigió cabeceras entre orígenes, publicación tras cancelar y
  `RandomHex` (§19.3).

### Fase 4 — Validación del artefacto

- [ ] Corrida completa del scanner
- [ ] Parseo independiente del M3U generado
- [ ] Revalidación de una muestra representativa (o de todos los canales si es viable)
- La importación y reproducción en un reproductor externo es una comprobación **opcional del operador**,
  no un criterio de aceptación del producto (ver `docs/operatividad/contrato-salida-m3u.md`).

### Fase 5 — Entrega

- [ ] Código fuente completo
- [ ] Instrucciones reproducibles para Ubuntu/Termux
- [ ] Configuración de ejemplo sin secretos
- [ ] Suite de pruebas y resultados
- [ ] Evidencia de una ejecución real
- [ ] M3U de prueba generado con fuentes autorizadas
- [ ] Limitaciones conocidas separadas de defectos pendientes

## 15. Criterios de aceptación (`R18`)

Ninguno se marca sin evidencia reproducible. La evidencia citada es la suite local
(`CGO_ENABLED=0 go test ./... -count=1`, `go vet ./...`; detalle en §19.1 y en
`docs/auditoria/INFORME-FINAL-AUDITORIA.md` §2, §5–§7) o una corrida real documentada.

- [x] A1 Ejecuta localmente en el Ubuntu de Termux — `go version go1.27.4 android/arm64`, `make build`
  y suite completa en verde; entorno medido en §19 y en el informe de auditoría §1.
- [x] A2 Detecta formatos por contenido, no por extensión — `internal/detect`:
  `TestDetectExtensionIsOnlyAHint`, `TestDetectMPEGTS`, `TestDetectHLSMasterAndMedia`,
  `TestDetectDASHAndXMLTV`; `TestInspectHonorsConfiguredSniffForHLSMaster`.
- [x] A3 Acepta M3U y M3U8, extendidas, y distingue manifiestos HLS — `internal/m3u`:
  `TestParseQuotedAttrs`, `TestDirectiveRoundTripAndClasses`, `TestOutputContractFixtureRoundTrip`;
  `internal/adapters/hls` y `TestFlowA_M3UFunctionalHLS` (`internal/e2e`).
- [x] A4 W3U se clasifica como **formato no soportado** con motivo explícito (sin adaptador): no condiciona
  el cierre; un catálogo JSON es un requisito distinto y no se confunde con W3U — `internal/adapters/w3u`:
  `TestCurrentReportsUnsupportedFormat`, `TestUnsupportedErrorIsUnsupported`,
  `TestCurrentReportsUnsupportedFormatNoGate`.
- [x] A5 Acepta URLs remotas HTTP/S y Xtream (probado localmente con servidores de prueba propios,
  `internal/source`, `internal/adapters/xtream`); portales adicionales solo con soporte verificado. La
  ejecución contra fuentes externas autorizadas queda a cargo del operador y no se infiere de A-D1/A-D7/A-D8 —
  `TestGetReturnsBodyAndFinalURL`, `TestFlowF_XtreamLocal`, `TestGetLoopbackBlockedByDefault`.
- [x] A6 Distingue listas, manifiestos HLS/DASH, medios TS y XMLTV — `TestDetectPlaylist`,
  `TestDetectHLSMasterAndMedia`, `TestDetectDASHAndXMLTV`, `TestDetectMPEGTS`, `TestDetectDirectContainers`;
  `TestInspectDASHRecordsSegmentResourceEvidence`.
- [x] A7 Analiza y normaliza metadatos sin romper la reproducción — `TestMetadataWarningsNeverDegrade`,
  `TestMetadataWarningsDoNotAffectState`, `TestFlowG_XMLTVMetadataWarnings`, `TestParseAttrsPreservesOrderAndDuplicates`.
- [x] A8 Valida contenido multimedia, no solo conectividad — L5 con parser propio:
  `TestMeasureTSAdvances`, `TestMeasureFMP4Advances`, `TestFlowA_M3UFunctionalHLS`,
  `TestPlaySlowStart`; corrida real con `advance.ok` en el informe de descubrimiento 2026-12-15.
- [x] A9 Distingue fallos temporales de permanentes — `TestGetStatusClassification`,
  `TestRetryPolicyRetriesTransientThenSucceeds`, `TestRevalidateNetworkFailureIsUnstable`,
  `TestPlaySegmentRetryRecovered`.
- [x] A10 Implementa reintentos y límites seguros — `TestGetRespectsRetryAfter`,
  `TestRetryPolicyStopsWhenTotalTimeoutExceededByRetryAfter`, `TestGetSniffBoundedInfiniteStreamDoesNotBlock`,
  `TestLocalGetRejectsMissingLimit`, `TestRedirectCrossOriginStripsSensitiveHeaders`.
- [x] A11 Procesa listas grandes con consumo controlado — evidencia real de 100.000 entradas con el motor
  de producción: `m3u.Parse` 1.201 ms y `m3u.Verify` 754 ms, 100.000/100.000 entradas, 0 descartes, RSS
  19.112 KB → 260.960 KB sin OOM; tope global de `ffprobe` verificado con 8 llamadas reales y concurrencia
  máxima 2 (`MaxProcs=2`); cola por host y cancelación cubiertas por `internal/jobs`. Detalle y comandos en
  `docs/auditoria/2026-12-18-aceptacion-global-cierre-a11-a20.md`. La prueba valida procesamiento y consumo,
  **no** 100.000 canales validados con L4/L5. Riesgo residual: no hay techo RSS numérico normado.
- [x] A12 Genera M3U extendido UTF-8 con escritura atómica — `TestWriterOrdersBySeq`,
  `TestVerifyRejectsBadArtifacts`, `TestPublishWritesAndVerifies`,
  `TestPublishVerifyFailureKeepsDestination`, `TestPublishAtomicUnderConcurrentWritersAndReaders`,
  `TestPublishContextCancelImmediatelyBeforeRenameKeepsDestination`.
- [x] A13 Exporta M3U8 equivalente y otros formatos solo si están implementados y probados —
  `TestOutputContractFixtureRoundTrip`, `TestRoundTripEXTINF`, `TestCRLFAndBlankLines`; no se declara
  ningún otro formato de exportación.
- [x] A14 Mantiene XMLTV/EPG como archivo auxiliar separado — `internal/epg`:
  `TestParseValidGuide`, `TestParseRejectsWrongRoot`, `TestParseRejectsExceededLimit`;
  `TestFlowG_XMLTVMetadataWarnings`.
- [x] A15 El archivo final contiene solo canales que superaron el criterio de validación — `TestD5ExportMatrix`,
  `TestRunPublishesFunctionalAndClassifiesFailures`, `TestRunWithoutExportableFailsAndPublishesNothing`,
  `TestDRMDirectiveNeverExported`.
- [x] A18 Pruebas automatizadas e integración ejecutadas y documentadas — `go test ./... -count=1` y
  `go vet ./...` en verde (informe de auditoría §2: 413 `PASS`, 0 `FAIL`, 2 `SKIP` de red real);
  `internal/e2e` cubre flujos HLS/fMP4/DASH/Xtream/XMLTV y D5. `-race` está bloqueado por entorno en
  `android/arm64` y se ejecuta en CI Linux (`.github/workflows/race.yml`), documentado en §19.1.
- [x] A19 Sin dependencia de otro proyecto ni modificación de aplicaciones externas — `go.mod` declara
  `golang.org/x/net`, `golang.org/x/text` (indirecta) y `modernc.org/sqlite` (índice local puro Go, decisión
  D-A3), sin reproductores ni servicios externos; reproducible con `cat go.mod`.
- [x] A20 Sin defectos críticos ocultos ni capacidades declaradas sin evidencia — **aceptado por el owner
  como `ACCEPTED_WITH_DOCUMENTED_LIMITATION`** (`docs/auditoria/2026-12-18-aceptacion-global-cierre-a11-a20.md`).
  DEF-04 quedó corregido y verificado; N1–N4 ratificados; CA-01 y CA-08 en PASS con evidencia experimental
  nueva; CA-04 permanece **`PARTIAL JUSTIFICADO`**: no se demostró defecto de producción, 11 subcasos
  unitarios PASS y no fue posible un fixture real legítimo con flag `D` ni confirmación independiente del
  límite exacto de 1 ms. Riesgo residual: flag `D` y tolerancia respaldados solo por pruebas unitarias.
  No se falseó evidencia ni se modificó el contrato para ocultar la limitación.

### 15.1 Criterios de descubrimiento (v2)

- [x] **A-D1 Descubrimiento real — CUMPLIDO (informe 2026-12-15; reconfirmado con registro autónomo 2026-12-23, publicado en v0.5.0).**
  24 consultas reales con 2 proveedores (`github`, `gitlab`), sin `--input` ni mock. Evidencia:
  `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`. El 2026-12-23 una corrida real sin
  lista de proveedores ejecutó automáticamente los cuatro adaptadores `ready` (`github`, `gitlab`, `hn`,
  `iptvindex`), reportó `webindex`/`websearch` como `configuration_required` con su requisito exacto y separó
  las ocho métricas: `docs/operatividad/2026-12-23-registro-autonomo-capacidades.md`.
- [x] A-D2 Expande referencias hasta el límite y se detiene con motivo registrado — `discardByLimit` y
  pruebas de cotas en `internal/discovery` (`TestRunMaxDepthRecordsOmittedReferences`,
  `TestRunMaxCandidatesRecordsRemainingCandidates`, `TestRunTruncationDetailIsBoundedWithSummary`). Cierre
  `ACCEPTED_AND_IMPLEMENTED`.
- [x] A-D3 Distingue y registra H1–H9 sin colapsarlos — `SPEC.md` §3.1 y máquinas/estados en
  `internal/discovery/state_machine.go` (`TestProjectBExhaustive`, `TestMachinesA_C_D_F`). Los H son hechos
  contractuales derivados, no un enum literal. Cierre `ACCEPTED_WITH_DOCUMENTED_LIMITATION`.
- [x] A-D4 Respeta `robots.txt`/ToS y no evade controles — `internal/discovery/robots.go` y pruebas
  `TestRobotsDisallowed`/`TestRobotsLongestMatchAllowWins`; sin evasión de cuotas. ToS queda a criterio del
  operador. Cierre `ACCEPTED_WITH_DOCUMENTED_LIMITATION`.
- [x] A-D5 Conserva procedencia y descartes redactados — `internal/discovery/provenance.go`, `ingest.go` y
  pruebas `TestProvenanceRedactsPersistedURL`, `TestProvenanceRedactionNoSecrets`,
  `TestRunProvenanceWithoutRightsIsTraceable`. Cierre `ACCEPTED_AND_IMPLEMENTED`.
- [x] A-D6 Solo exporta canales descubiertos con L5 bajo D5 — OBSERVADO en corrida real (solo `functional` exportado)
- [x] **A-D7 Extracción real — CUMPLIDO (informe 2026-12-15).** 2291 canales extraídos de fuentes
  descubiertas (`Free-TV/IPTV/playlist.m3u8` y documentos vecinos), con URL íntegra. El 2026-12-23 el índice
  público canónico descubierto `iptvindex` aportó 11 454 canales extraídos (11 453 únicos) con una sola
  descarga física y un solo documento procesado; ver el informe 2026-12-23.
- [x] **A-D8 Validación multimedia real — CUMPLIDO (informe 2026-12-15).** Canales con `advance.ok` (L5) sobre
  fuentes descubiertas en dos corridas; la variabilidad de liveness se documenta como limitación del dominio.
- [x] **Responsabilidad del usuario** — advertencia oficial en `internal/cli/notice.go` y en este README; la
  exportación se rige solo por D5/L5, sin gate manual de derechos. El usuario verifica leyes y condiciones de
  sus proveedores (ver `docs/operatividad/2026-12-15-bloqueos-externos.md`).

**Independencia:** descubrimiento (A-D1), extracción (A-D7) y validación (A-D8) son criterios separados. La
responsabilidad legal del uso es del usuario y la compatibilidad con un reproductor externo no es un criterio.

**Definición de terminado:** una corrida real con fuentes autorizadas de distintos formatos identifica su
estructura, completa el proceso y produce `ListaIPTV.m3u` válido conforme al contrato de salida propio
(ver [`docs/operatividad/contrato-salida-m3u.md`](docs/operatividad/contrato-salida-m3u.md)): UTF-8,
`#EXTM3U`/`#EXTINF`, emparejamiento `#EXTINF`↔URL, atributos y directivas permitidas, URLs preservadas
byte a byte, sin DRM, relectura independiente e integridad. La importación o reproducción en un reproductor
externo es una comprobación opcional del operador y nunca un criterio de aceptación. Los formatos
adicionales solo cuentan como entregables con pruebas propias. Cualquier limitación externa o física
pendiente queda identificada; nunca se declara superada sin evidencia.

## 16. Regla de resolución de inconvenientes (`R14`)

No ocultar, saltar ni posponer un problema que comprometa el resultado:

1. Detener la parte afectada del flujo.
2. Reproducir el problema.
3. Reunir logs y evidencia con secretos ocultos.
4. Identificar causa raíz — sin cambios especulativos.
5. Evaluar impacto en arquitectura, compatibilidad, seguridad y datos.
6. Aplicar la corrección mínima y sólida.
7. Añadir una prueba que reproduzca el fallo.
8. Ejecutar pruebas afectadas y de regresión.
9. Verificar que no se degrada otra capacidad.
10. Documentar causa, solución y evidencia antes de continuar.

Un bloqueo externo real (proveedor caído, credenciales inválidas, restricción del entorno) se identifica
como tal: no se simula éxito ni se elimina en silencio la capacidad afectada. Una fase no se marca
completada mientras existan defectos críticos o pruebas obligatorias fallidas.

## 17. Independencia (`R15`)

Proyecto completamente independiente: sin código, base de datos, configuración, procesos de build ni
infraestructura de otra aplicación IPTV. La validación del artefacto final es propia, mediante el contrato
de salida M3U; si el operador desea comprobar la lista en un reproductor externo, esa es una decisión
opcional y no forma parte del proyecto ni de sus criterios de aceptación.

## 18. Herramientas del flujo de trabajo

Disponibilidad verificada en esta máquina. Si alguna falta, se informa la limitación; no se simula.

| Herramienta | Estado verificado | Regla de uso |
|---|---|---|
| **Context7** | Disponible (MCP). Consultas ejecutadas para D1–D4 | Consultar documentación oficial **antes** de adoptar una librería, API o protocolo; registrar la referencia en la decisión |
| **Engram** | Disponible | Registrar decisiones, descubrimientos, restricciones y soluciones; recuperar contexto al reanudar |
| **Codegraph** | CLI 1.6.7; sin `.codegraph/` (no hay código) | Indexar y consultar estructura/dependencias a partir de Fase 2, antes de refactorizar |
| **GGA** | `gga v2.10.1` | **Obligatorio antes de cada commit**: `gga run --no-cache` (`.gga` con `PROVIDER="opencode:opencode/hy4-flash-free"`, `RULES_FILE="AGENTS.md"`; el hook pre-commit opcional se instala con `gga install`); sin `CODE REVIEW PASSED` no se commitea salvo decisión expresa del propietario. La revisión nativa de Gentle AI es complementaria. N-04 quedó resuelto en CI Linux (`go test -race`, run 51820480018 sobre `1bf9eb6`); cada candidato nuevo requiere su propia corrida `-race` |

Limitación registrada de esta fase: la búsqueda web devolvió **HTTP 402**, por lo que no se pudo verificar
documentación externa sobre W3U. Decisión 2026-12-16: W3U queda como formato no soportado con motivo
explícito, sin implementar por conjetura y sin bloquear el cierre.

## 19. Cómo se trabaja en este repositorio

- Leer este README y `SPEC.md` antes de planificar; `AGENTS.md` fija las reglas no negociables.
- Implementar por módulos con pruebas antes de la integración; nunca arrastrar fallos conocidos.
- Pasar GGA (`gga run --no-cache`, con hook pre-commit opcional vía `gga install`) **antes de cada commit**; si la revisión queda bloqueada o incompleta, no crear el commit y reportar el bloqueo.
- Actualizar el estado del roadmap en este archivo al cerrar cada fase o hito, con la evidencia asociada.
- Toda decisión nueva se registra en la tabla §13 con su requisito y su evidencia, y se archiva en Engram.

### 19.1 Comandos reales

| Uso | Comando |
|---|---|
| Compilar | `make build` (`CGO_ENABLED=$(CGO_ENABLED) go build $(BUILD_FLAGS) -o bin/iptvscan ./cmd/iptvscan`). Si HEAD tiene tag exacto `vX.Y.Z`, inyecta `X.Y.Z` con `-ldflags -X scanneriptv/internal/cli.buildVersion=...`; sin tag usa `0.5.1-dev`. Conserva `-trimpath` y no depende de `-buildvcs`. `BUILD_VERSION=...` permite probar la inyección sin crear tags. |
| Suite completa | `make test` (`CGO_ENABLED=0 go test ./...`) |
| Un paquete | `CGO_ENABLED=0 go test ./internal/app/... -count=1` |
| Una prueba | `CGO_ENABLED=0 go test ./internal/transport/... -run TestMaxRedirectsExactBoundary -count=1 -v` |
| Vet + formato | `make lint` (`go vet` y `gofmt -l .` vacío) |
| Cobertura | `make cover` |
| Carreras | `make race` — limitación local en `android/arm64`; verificado en CI Linux (`.github/workflows/race.yml`, `CGO_ENABLED=1 go test -race ./... -count=1`) |

`make` no requiere instalación adicional: usa el `go` del `PATH` y `CGO_ENABLED=0` por defecto.

**Identificación de versión (defecto v0.4.1 → corrección v0.4.2):** v0.4.1 publicó un literal
hardcodeado `"iptvscan 0.4.0"` en `internal/cli/cli.go`, que afectaba a `iptvscan version`, journal,
metadatos y User-Agent (`iptvscan/iptvscan 0.4.0`). Desde v0.4.2 la única fuente es
`internal/cli/version.go`: `buildVersion` (`0.5.1-dev` por defecto, inyectable por `-ldflags -X`),
`discovery.Product` (`"iptvscan"`) y `discovery.UserAgent(Version())` → `iptvscan/0.5.1` en builds con tag v0.5.1 (v0.5.0 usó `iptvscan/0.5.0`). Los esquemas
`reportVersion`, `frontierVersion` y `runCountersVersion` siguen en `1`, independientes de la versión.

### 19.2 Riesgos residuales conocidos de Fase 2

- **`ffprobe` sin red (resuelto en Fase 2).** `ffprobe` recibe siempre una **ruta de archivo local** escrita por
  nuestro transporte: nunca una URL ni cabeceras. `ProbeRequest` solo admite `File`, y cualquier entrada con
  esquema (`http://`, `https://`, `file://`, `rtmp://`…) se rechaza antes de crear el proceso
  (`probe.remote_input_rejected`). Así no puede conectarse a un destino interno, seguir redirecciones por su
  cuenta ni pedir recursos secundarios de un manifiesto: la guarda SSRF, el tope de redirecciones y los
  límites de bytes se aplican una sola vez, en nuestro cliente. Consecuencia: `ps` ya no expone URLs ni
  cabeceras del canal.
- **W3U sin soporte.** No hay especificación ni adaptador verificable: se clasifica como formato no
  soportado con motivo explícito, nunca como canal muerto, y no condiciona el cierre.
- **A5: alcance local verificado; fuentes externas a cargo del operador.** URLs remotas HTTP/S y Xtream se
  aceptan y prueban localmente con servidores propios. La ejecución contra fuentes externas autorizadas no
  se infiere de A-D1/A-D7/A-D8 ni de los mocks; ningún mock cuenta como evidencia de fuentes reales, y un eje
  no se cierra con el resultado de otro.

### 19.3 Riesgos residuales conocidos de Fase 3

- **Barrera `ffprobe` reforzada (corregido).** Además del rechazo por esquema, el archivo local se inspecciona
  por contenido (`#EXTM3U`, `#EXT-X-`, `<?xml`, `<MPD`, BOM) y `ffprobe` corre con `-protocol_whitelist file`:
  un manifiesto disfrazado de `.bin` no puede hacer que `ffprobe` haga red.
- **Revalidación de estabilidad (corregido).** HLS/DASH ahora se revalidan re-pidiendo manifiesto y segmentos y
  re-midiendo L5 sin volver a `ffprobe` (D3): fallo del recurso en la segunda ventana → `unstable`; sin
  evidencia mínima por presupuesto → `indeterminate`; nunca se convierte un fallo en funcional (doc 02 §5).
- **Cierre técnico de Fase 3 (corregido).** Tres defectos que figuraban como deuda BAJA se corrigieron con
  regresiones deterministas:
  - **Cabeceras entre orígenes.** Antes, `validator` reenviaba `ch.HTTP` a toda solicitud secundaria y
    `transport.CheckRedirect` solo contaba saltos. Ahora `urlutil.Origin`/`SameOrigin` normalizan esquema,
    host y puerto efectivo y `validator.headersFor` entrega cabeceras solo al mismo origen; `CheckRedirect`
    compara cada destino con el **origen inicial** (no con el salto anterior) y sanea a una allowlist mínima,
    de modo que una cadena A→B→C no reenvía credenciales a C aunque B y C compartan origen. Probado en dos
    orígenes locales (`internal/e2e/crossorigin_test.go` y `internal/transport/origin_test.go`, incluido el
    caso multi-salto): mismo origen recibe credenciales; variante, media playlist, segmento, `EXT-X-MAP`,
    init/media DASH y redirección cross-origin no las reciben; los receptores registran las cabeceras
    efectivamente recibidas.
  - **Publicación tras cancelar.** `atomicfile.PublishContext` define el `rename` exitoso como punto de
    commit. Antes del rename una cancelación elimina el temporal y devuelve el error de cancelación; después
    del rename la publicación está confirmada y no se vuelve a consultar el contexto. Cubierto con barreras
    deterministas (sin sleeps) para cancelar antes de escribir, durante la escritura, tras escribir, durante la
    relectura, antes del rename, concurrente, publicación previa a cancelar y reintento.
  - **`RandomHex`.** Devolvía la constante `"000000"` si `crypto/rand` fallaba. Ahora `RandomHex` devuelve
    `(string, error)` y `RandomHexFrom(io.Reader, n)` usa `io.ReadFull`; `journal.New` propaga el fallo. Sin
    fallback constante, sin `math/rand`, con pruebas de lectura normal, error, lectura corta, longitud inválida
    e identificadores distintos. Los identificadores sin implicación de seguridad deben evitar esta función.
- **Riesgo residual BAJO (cabeceras).** En una redirección cross-origin se conserva `User-Agent` (incluido uno
  personalizado) como cabecera estándar no credencial; `Accept`/`Accept-Language` también sobreviven. Si un
  despliegue codificara un secreto en un `User-Agent` personalizado, esa práctica quedaría fuera de la
  política; no se detectó en el código ni en las pruebas. El resto de cabeceras se elimina.
- **Carreras: medidas en CI, no localmente.** `make race` no corre en `android/arm64`; el CI Linux
  (`.github/workflows/race.yml`) ejecuta `CGO_ENABLED=1 go test -race ./... -count=1` y pasó sobre `44561e9`
  y sobre el commit de código final `c6d914c` (runs [49724028944](https://github.com/guigerdts/ScannerIPTV/actions/runs/49724028944)
  y [49759992119](https://github.com/guigerdts/ScannerIPTV/actions/runs/49759992119)). La primera corrida
  detectó dos carreras en el código de prueba del descubrimiento, ya corregidas con `atomic`.
- **Reproductor externo: comprobación opcional.** La validación de salida se hace con el contrato propio
  (`docs/operatividad/contrato-salida-m3u.md`); importar o reproducir en un reproductor externo es una
  comprobación opcional del operador y nunca un criterio de aceptación ni un pendiente del producto.

#### Benchmarks reproducibles (Fase 3, ampliados en el cierre técnico)

`CGO_ENABLED=0 go test ./internal/e2e/ -run '^$' -bench 'Benchmark(Parse|Verify)' -benchmem -benchtime=1s -count=3`

Entorno medido: Go 1.27.4 `android/arm64`, Ubuntu 25.10 PRoot/Termux, 8 núcleos, ~7.3 GiB RAM con swap en
uso, ~8.3 GB libres. `-count=3`; se reporta la mediana de las tres corridas. La varianza es alta por la
presión de memoria/swap del entorno, así que los valores son de referencia local, no una meta contractual.

| Benchmark | ns/op (mediana) | MB/s | B/op | allocs/op |
|---|---:|---:|---:|---:|
| `ParsePlaylistSizes/small` (100) | 1,213,423 | 9.15 | 194,920 | 612 |
| `ParsePlaylistSizes/medium` (1000) | 10,947,500 | 10.59 | 1,491,819 | 6,016 |
| `ParsePlaylistSizes/large` (5000) | 90,046,169 | 6.69 | 8,229,788 | 30,021 |
| `VerifyOutputSizes/small` (100) | 1,123,603 | 9.89 | 194,920 | 612 |
| `VerifyOutputSizes/medium` (1000) | 10,754,853 | 10.78 | 1,491,817 | 6,016 |
| `VerifyOutputSizes/large` (5000) | 84,239,577 | 7.15 | 8,229,772 | 30,021 |
| `ParsePlaylistParallel` (1000, por operación) | 9,738,673 | 11.91 | 1,491,828 | 6,016 |

Las mediciones previas con `-benchtime=3x` (~38.8 ms/op) no son comparables: muy pocas iteraciones, caché
caliente y sin presión de GC. No se optimizó nada: no hay evidencia que justifique cambiar `media_procs` ni el
diseño. `BenchmarkParseLargePlaylist` y `BenchmarkVerifyOutput` se conservan sin cambios.

### 19.4 Riesgos residuales conocidos de Fase 4

- **Tope `max_channels` first-come.** La primera lista que llega consume el presupuesto de entrega; los
  documentos posteriores cuentan como extraídos pero no entregan canales. No es silencioso:
  `totals.channels_extracted` vs. `totals.channels` queda en el informe. Selección por calidad sigue fuera de
  alcance y no se simula.
- **Cuota de proveedor.** GitHub core `60/h` y search `10/min` sin credenciales limitan corridas grandes; la
  corrida usa topes y degradación explícita. No se usan credenciales ni se evade la cuota.
- **Liveness externa.** Los canales públicos cambian entre corridas; `unstable` refleja la segunda ventana y
  nunca se exporta. La reproducibilidad demostrada es de descubrimiento y política, no de disponibilidad
  eterna de un canal.
- **Solo la raíz del repositorio se expande.** Una URL de subpágina no se trata como repositorio; sigue el
  rastreo HTML normal. Un repositorio sin `.m3u`/`.m3u8` en su árbol no aporta listas.
- **`--resume` reconsulta proveedores.** D6 prohíbe persistir URLs completas; el frontier guarda fingerprints
  y la reanudación recomputa `task_id`. Reabre el estado y salta tareas terminales, no reproduce por sí sola
  la lista de candidatos sin red.
- **Responsabilidad del usuario.** ScannerIPTV no certifica titularidad, licencias ni autorización legal de
  las listas públicas. La exportación se rige solo por D5/L5; el usuario verifica las leyes y condiciones de
  sus proveedores antes de usar o redistribuir el resultado.

### 19.5 Registro autónomo de capacidades (v0.5.0, publicada 2026-12-24)

Publicado en `v0.5.0` sobre la base `v0.4.2` (`8580471`), sin modificar las releases anteriores. Sustituye
la lista fija de proveedores por un registro de capacidades:

- **Universo por registro:** `BuildAll` enumera todo adaptador registrado; `discovery.providers` vacío
  significa «todos» y solo una lista explícita acota. No hay `DefaultProviders` ni lista fija.
- **Inventario y disponibilidad:** cada adaptador declara `Availability()` y `Requirements()`; el run
  conserva en `report.json` todos los proveedores (también los no operativos) con capacidades, estado,
  requisitos, `executed`, descargas, documentos y error de inicialización. `webindex` y `websearch` quedan
  `configuration_required` sin `discovery.web_indexes`/`discovery.web_search_url` y
  `ready_with_configuration` cuando se declaran; no se inventan URLs.
- **Ejecución coordinada e independiente:** los operativos se ejecutan; un fallo o `quota_exhausted` corta
  solo las consultas restantes de ese proveedor. `iptvindex` usa el índice público canónico
  `https://iptv-org.github.io/iptv/index.m3u` y `WebIndex` cachea por URL (una descarga física y un documento
  procesado aunque varias consultas generadas reutilicen el índice).
- **Ocho métricas:** `queries_executed`, `physical_downloads`, `processed_documents`, `unique_sources`,
  `extracted_channels`, `unique_channels`, `validated_channels`, `exported_channels`, más contadores por
  proveedor y procedencia conservada.
- **Evidencia:** corrida real del 2026-12-23 con los seis adaptadores registrados y pruebas
  `IPTVSCAN_REAL_NETWORK=1` (GitHub, GitLab, Hacker News, índice público): ver
  [`docs/operatividad/2026-12-23-registro-autonomo-capacidades.md`](docs/operatividad/2026-12-23-registro-autonomo-capacidades.md).
  Las pruebas locales cubren registro, disponibilidad, requisitos, continuidad por cuota, deduplicación,
  crawler alimentado por mecanismos distintos y exportación; no sustituyen la evidencia real.
- **Publicación:** release oficial `https://github.com/guigerdts/ScannerIPTV/releases/tag/v0.5.0`, commit y
tag anotado `v0.5.0`; build con `CGO_ENABLED=0`, `go vet`, `gofmt`, `git diff --check`, suite completa y GGA
aprobados. N-04 continuaba PENDING en v0.5.0 y quedó resuelto en v0.5.1 (ver §19.6).

### 19.6 Correcciones forenses F-01–F-10 (v0.5.1)

Implementación correctiva sobre `v0.5.0` (`e1a3a1a`), sin reescribir historial ni mover etiquetas
existentes. Publicada como `v0.5.1` en la rama `fix/v0.5.1-forense-f01-f10`, con etiqueta anotada
`v0.5.1` y release oficial `https://github.com/guigerdts/ScannerIPTV/releases/tag/v0.5.1`. No se fusionó en `main`
(`9dd0542`), que permanece en `v0.3.0`: se mantiene el modelo de publicación de `v0.4.0`–`v0.5.0`, cuyas
ramas y etiquetas conservan su historia. El detalle con evidencias, pruebas y limitaciones está en
[`docs/operatividad/2026-12-25-correcciones-forenses-f01-f10.md`](docs/operatividad/2026-12-25-correcciones-forenses-f01-f10.md).

- **F-01 (integridad M3U):** política única de saneamiento/serialización (`m3u.SanitizeMetadata`,
  `SynthesizeEXTINF`, `serializeDirective`, `validateExportURL`); el escritor re-serializa `#EXTINF` en vez
  de confiar en `RawEXTINF`; parser desescapa `\"`/`\\`; `Verify(r, strict)` y publicación principal
  estricta; Xtream, exportplan y `app` comparten la misma política. Pruebas de inyección con CR/LF,
  directivas falsas, comillas, controles y URL insegura.
- **F-02 (detección M3U):** `#EXTM3U` es señal de candidato (confianza 0.85 configurable) y el parser decide
  lista válida/vacía/incompleta/malformada; HTML/JSON con texto `#EXTM3U` no se clasifican como M3U; el
  extractor distingue `not_a_list`, `header_only`, `empty_list`, `incomplete_entry`, `size_exceeded` y
  `parse_error`. Preámbulos largos y `#EXTINF` más allá de `sniff_bytes` funcionan.
- **F-05 (Xtream):** `endpoint` construye la URL con `net/url` + `url.Values.Encode()`; credenciales con
  `+`, `&`, `#`, `%`, espacios y Unicode llegan exactamente del otro lado; D6 sigue redactando.
- **F-03/F-09 (métricas):** una extracción cacheada se cuenta una sola vez por huella de índice
  (`indexSeen`); se separan extraídos en bruto, únicos, duplicados, limitados y emitidos. `TotalsReport`
  añade `channels_extracted_unique`, `channels_duplicate`, `channels_limited`; `MetricsReport` añade
  `queries_effective`, `queries_cached`, `extracted_unique_channels`, `duplicate_channels`,
  `limited_channels`, `emitted_channels`; `ProviderReport` añade `effective_queries`, `cached_queries`,
  `channels`, `unique_channels`. `unique_channels` se documenta como huellas únicas en todos los registros
  del informe (incluidos limitados), igual a `extracted_unique_channels`. Serialización aditiva: los campos
  anteriores se conservan.
- **F-04 (deduplicación):** duplicados exactos (URL + headers + `tvg-id`) se validan una sola vez y reutilizan
  el veredicto; cada aparición conserva procedencia en el journal (con `meta.duplicate_url`), y el resumen
  separa entradas observadas, únicas y validadas (`unique_entries`, `duplicates`, `validated`).
- **F-06 (límite de transporte):** `FetchRequest.MaxBytes` se aplica dentro de `transport.Get/GetDetailed`
  sobre el cuerpo descomprimido: hasta el límite se entrega; un byte más devuelve
  `*contract.Error{Class: limit, Code: "limit.bytes"}`. Los llamadores que detectan exceso piden
  `limite+1`; sniffer y prefijo quedan intactos.
- **F-07 (W3U):** estado de fuente `unsupported`/`StateUnsupported` distinto de `format_error`; W3U se
  nombra con `w3u.unsupported`, no bloquea `--strict-sources` ni marca parcialidad, y no se confunde con
  canal muerto o fallo de red. Un fallo real junto a W3U sí bloquea.
- **F-08 (post-rename):** se elimina la comprobación `os.Stat` posterior al rename en `exportplan.Publish`;
  el rename es el punto de commit y un fallo de manifiesto queda como `ManifestError` con el artefacto ya
  publicado.
- **F-10 (truncamiento):** una lectura cortada por `MaxBytes` conserva `StateTruncated` y diagnóstico aunque
  no se haya extraído ningún canal; el diagnóstico del parser se conserva si existe.

**User-Agent y robots (correcciones GGA):** el CLI, `app.Run` y `catalog project` usan la versión efectiva
(`discovery.UserAgent(Version())`; `internal/product` es la fuente única) y `WebIndex` trata `5xx`, `429`,
fallo de red o cuerpo ilegible de `robots.txt` como «todo prohibido» (RFC 9309 §2.3.1), consistente con el
crawler.

**Cambios visibles:** formato de informe aditivo (campos nuevos, ningún campo eliminado); aviso de
duplicados en `discover`; W3U ya no ensucia el recuento de parciales; error `limit.bytes` reproducible desde
el transporte. **Pruebas:** suite local `CGO_ENABLED=0 go test ./... -count=1`, `go vet`, `gofmt`,
`make build`, `git diff --check` y GGA (`gga run --no-cache`, `STRICT_MODE=true`) ejecutado sobre cada
lote staged antes de su commit, con los hallazgos atribuibles corregidos. `-race` en CI Linux
(`.github/workflows/race.yml`): run [51820480018](https://github.com/guigerdts/ScannerIPTV/actions/runs/51820480018) `success` sobre `1bf9eb6` (`workflow_dispatch` sobre la rama), que cierra N-04; el commit final solo documental se revalidó con CI. No se ejecutaron corridas externas nuevas contra proveedores públicos ni se declara liveness externo.

## 20. Producto ampliado — índice, salud, EPG y exportación

Las decisiones D-A1…D-A10 están ratificadas en
`docs/auditoria/2026-12-18-decisiones-arquitectonicas.md`. La ampliación es aditiva: `scan`, `xtream` y
`discover` conservan su comportamiento y D5/L5 no cambian.

| Subcomando | Función |
|---|---|
| `iptvscan catalog init` | Crea el índice SQLite (`catalog/scanneriptv.db`, 0600/0700, `user_version=2`). |
| `iptvscan catalog import --dir <corrida>` | Proyecta journal/discovery JSONL de forma idempotente (URLs redactadas). |
| `iptvscan catalog project --input <ruta|URL> [--timeout <dur>] [--concurrency N]` | Proyecta una fuente en vivo con el validador real, contexto cancelable, presupuesto de tiempo y concurrencia acotada; guarda la URL completa en `channel_endpoints` (requerido para `health` y `export`). |
| `iptvscan catalog prune` | Aplica la retención configurada a observaciones y health checks. |
| `iptvscan catalog query (channels|observations|counts|integrity)` | Consultas de solo lectura; URLs redactadas. |
| `iptvscan health run [--limit N]` | Lote acotado de revalidaciones L0–L5 sobre el catálogo; escribe `health_checks`. |
| `iptvscan health query [--channel <id>]` | Historial de salud; nunca muestra URLs completas. |
| `iptvscan epg import --file <guia.xmltv>` | Importa canales y programas XMLTV con topes y retention. |
| `iptvscan epg match` | Asocia canales por `tvg-id` exacto o nombre normalizado con confianza. |
| `iptvscan epg query [--channel <id>] [--from …] [--to …]` | Consulta programas por ventana temporal; `--channel` es el `channel_id` del catálogo, no el `tvg-id`. |
| `iptvscan export --from-catalog [--output …] [--include-warnings|--strict] [--use-health] [--epg-required] [--group …]` | Planificador opt-in: aplica D5, filtros explícitos, publicación atómica y manifiesto redactado. |
| `iptvscan frontier compact --run <run_id> [--dir <state_dir>] [--config <json>]` | Mantenimiento explícito de frontier: publica snapshot y luego compacta el log, sin borrar tareas pendientes. |

Nuevas secciones de configuración (esquema cerrado, validadas por `config.Validate`):

- `storage.path` (default `catalog/scanneriptv.db`), `storage.busy_timeout` (`5s`), `storage.retention_days` (`30`). Motor `modernc.org/sqlite`, puro Go, `CGO_ENABLED=0`, modo `DELETE` (sin WAL).
- `health.failure_threshold` (`3`), `health.window` (`24h`), `health.limit` (`10`), `health.timeout` (`30s`). La salud tiene enum propio y nunca sobrescribe `contract.State`.
- `epg.max_channels` (`10000`), `epg.max_programmes` (`100000`), `epg.max_field_bytes` (`512`), `epg.retention_days` (`7`), `epg.match_by_name` (`true`), `epg.match_confidence` (`0.8`).

D6 se mantiene para journal, frontier, provenance y manifiestos: todos redactan por denegación. La única
excepción ratificada (D-A4) es `channel_endpoints.url` en SQLite, con permisos 0600, equivalente al M3U de
reproducción; la base es reconstruible desde los JSONL y no es fuente de verdad.

`catalog project` es obligatorio antes de `health run` o `export --from-catalog` cuando el catálogo se
construyó con `catalog import`: los JSONL están redactados por D6. La proyección en vivo conserva
atributos `#EXTINF` y directivas de metadatos/comentario; las directivas de transporte (`#EXTVLCOPT`,
`#EXTHTTP`) no se persisten para no almacenar credenciales. Para canales que las requieran use `scan`.

Guía operativa completa: [`docs/usuario/manual.md`](docs/usuario/manual.md).

Verificación: `CGO_ENABLED=0 go test ./... -count=1` cubre `internal/catalog`, `internal/health`,
`internal/epg` y `internal/exportplan`; el paquete `catalog` usa SQLite real en `t.TempDir()`, `health`
usa el validador real y `exportplan` verifica el M3U publicado con `m3u.Verify`.
