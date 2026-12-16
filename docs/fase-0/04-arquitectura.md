# Fase 0 — Arquitectura propuesta

> **ESTADO HISTÓRICO (Fase 0).** Diseño previo a la implementación; el estado vigente está en
> `README.md` y `docs/operatividad/2026-12-15-matriz-maestra-cierre.md`. La compatibilidad de salida se
> verifica con el contrato M3U propio, sin depender de un reproductor externo.

Diseño previo a la implementación. Ningún componente está escrito todavía. Base tecnológica: **Go 1.27,
stdlib, sin CGO**, con `ffprobe` como único proceso externo (sujeto a ratificación de D1).

## 1. Principios de diseño

1. **Dirección única de dependencias.** `cmd` → `app` → dominio (`internal/*`). Ningún paquete de dominio
   importa `cli`, `config` ni otro paquete de infraestructura.
2. **La URL es un dato opaco.** Se transporta byte a byte; solo se resuelven URLs *relativas* dentro de
   manifiestos. Ninguna función reescribe, normaliza ni reordena parámetros de una URL de reproducción.
3. **La evidencia manda.** Un canal no tiene estado sin evidencia asociada; el estado es una función pura
   de las evidencias recolectadas, no de una heurística del llamador.
4. **Fallo explícito.** Todo error tiene clase, reintentabilidad y causa; nada se traga en silencio.
5. **Ampliación sin tocar el núcleo.** Formatos, exportadores y sondas son registros, no ramas `switch`
   dentro del motor.

## 2. Estructura de directorios

```
.
├── cmd/iptvscan/            # main: solo wiring y salida de usuario
├── internal/
│   ├── cli/                 # flags, validación de entrada, mensajes
│   ├── contract/            # tipos e interfaces (docs/fase-1/01, pendiente de aprobación)
│   ├── config/              # defaults + carga/validación de JSON
│   ├── app/                 # orquestación del pipeline (caso de uso)
│   ├── source/              # resolución de entradas (archivo, URL, Xtream, stream directo)
│   ├── detect/              # clasificación por contenido (R4.6)
│   ├── m3u/                 # parser + serializador extendido
│   ├── adapters/            # FormatAdapter: w3u (inactivo), json-catalog
│   ├── xtream/              # cliente de catálogo
│   ├── epg/                 # XMLTV: parseo, asociación, exportación
│   ├── transport/           # http.Client, timeouts, redirects, SSRF, límites
│   ├── urlutil/             # resolución relativa, redacción, huella (fingerprint)
│   ├── media/               # sondas: hls, dash, ts, ffprobe
│   ├── validate/            # escalera L0–L5, presupuesto y reintentos
│   ├── classify/            # estados + política de umbral
│   ├── jobs/                # cola, pool, semáforo por host, watchdog
│   ├── journal/             # run.json, events.jsonl, métricas
│   ├── atomicfile/          # escritura temporal + rename atómico
│   └── apperr/              # taxonomía de errores
├── docs/                    # fase 0 (este directorio)
├── testdata/                # fixtures pequeños y deterministas
├── tests/integration/       # mocks HTTP locales + ffmpeg lavfi
└── Makefile
```

## 3. Módulos y responsabilidades

| Paquete | Responsabilidad | Explícitamente no hace |
|---|---|---|
| `contract` | Tipos, interfaces, enums y errores (`docs/fase-1/01`) | Implementar comportamiento |
| `source` | Abrir archivo/URL, detectar Xtream, producir `Resource` | Interpretar playlist |
| `detect` | Clasificar `Resource` en `Kind` con confianza | Parsear |
| `m3u` | Parsear `#EXTINF`/URL preservando la línea original | Validar red |
| `adapters` | Convertir JSON/otros a `[]Channel` | Adivinar esquemas |
| `xtream` | Autenticar, listar Live/categorías, construir URLs | Validar streams |
| `transport` | HTTP/TLS, timeouts, redirects, SSRF, límites | Decidir estado |
| `media` | Sondas por protocolo y contenedor | Clasificar |
| `validate` | Escalera, presupuesto, reintentos, evidencia | Serializar |
| `classify` | `[]Evidence` → `State` con política | Leer red |
| `jobs` | Concurrencia, cancelación, watchdog | Protocolo |
| `journal` | Persistir evidencia y métricas | Guardar secretos |
| `atomicfile` | Publicación atómica | Validar contenido |
| `cli` | Argumentos, salida de usuario | Lógica de dominio |

## 4. Contratos

Los contratos de tipos e interfaces tienen **una sola fuente**: [`docs/fase-1/01-contratos.md`](../fase-1/01-contratos.md).
Este documento no los repite; los resume para situar la arquitectura.

| Pieza | Dónde vive el contrato |
|---|---|
| `Level`, `Kind`, `Detection`, `SourceID` | `fase-1/01` §2 |
| `Channel`, `Directive`, `HTTPHeaders`, `Playlist` | `fase-1/01` §3 |
| `Evidence`, `Warning`, `Advance`, `AdvanceReader` | `fase-1/01` §4 |
| `State`, `Verdict` | `fase-1/01` §5 |
| `Detector`, `Parser`, `FormatAdapter`, `Fetcher`, `Prober`, `Policy`, `Exporter`, `Journal`, `Clock` | `fase-1/01` §6 |
| `Error`, `ErrorClass` | `fase-1/01` §7 |

Piezas propias de la arquitectura que no son contrato entre módulos:

- El pool de trabajadores recibe `Verdict` y reordena por `Channel.Seq` antes de exportar (ver §6).
- El semáforo global de `ffprobe` vive en `media` y se configura con `jobs.media_procs`.

**Invariante del contrato:** una URL absoluta nunca se reconstruye a partir de sus partes. `RawEXTINF` y
las directivas se conservan para preservar información desconocida (R5) y solo se regeneran si el usuario
pide normalización explícita. El detalle y las pruebas están en `fase-1/01` §3 e invariantes I1–I16.

## 5. Flujo de datos

```
entrada(s)
   │
   ├─ archivo ─────────────┐
   ├─ URL ────────────────►│ source.Resolve ──► Resource (lectura acotada)
   ├─ Xtream ─► xtream ───►│
   └─ URL de stream ──────►┘
                              │
                        detect.Detect(head, headers, name)
                              │
             ┌────────────────┴─────────────────┐
        KindPlaylist → m3u.Parse ──► []Channel   │
        KindJSON     → adapters  ──► []Channel   │
        KindHLS/MPD  → error de formato: no es lista
        KindXMLTV    → epg.Parse (auxiliar, no canales)
                              │
                      inferencia de duplicados
                              │
                     jobs.Enqueue (pool + límite/host)
                              │
                     validate.Validate(channel)
                       L0 red → L1 HTTP → L2 estructura
                       → L3 recursos → L4 ffprobe → L5 avance
                              │
                  Policy.Classify(evidencias, advertencias, err)
                              │
                  filtro de exportación (D5: solo FUNCIONAL por defecto)
                              │
                 export.M3U → atomicfile → re-parse independiente → publicar
```

## 6. Modelo de concurrencia

Tres límites independientes, que no se sustituyen entre sí:

| Límite | Parámetro | Default | Acota |
|---|---|---|---|
| Tareas en vuelo | `jobs.workers` | 8 | Canales procesados a la vez |
| Conexiones por host | `jobs.per_host` | 2 | Carga sobre un proveedor |
| Procesos multimedia | `jobs.media_procs` | 2 | `ffprobe` vivos a la vez |

- **Un pool global** de trabajadores, no una goroutine por canal.
- **Semáforo por host** independiente del pool: dos canales del mismo proveedor no saturan su servidor
  aunque haya workers libres.
- **Semáforo global de `ffprobe`** independiente de los dos anteriores: un worker que espera turno de
  proceso no debe retener una conexión HTTP abierta si puede evitarlo.
- **Cancelación**: `context` raíz ligado a SIGINT/SIGTERM; segundo SIGINT aborta inmediato. Toda operación
  hija (HTTP, ffprobe, descarga de segmento) recibe ese contexto.
- **Watchdog**: cada tarea registra progreso (bytes, nivel alcanzado, timestamp). Sin progreso durante
  `stall_timeout`, se cancela y se clasifica como timeout — no como caída definitiva.
- **Backpressure**: canal de entrada acotado; el parser emite por streaming y bloquea, sin acumular la lista.
- **Progreso**: contadores atómicos por estado y nivel; un ticker emite una línea de progreso, nunca silencio.
- **Orden determinista**: cada canal lleva `Seq`; la exportación escribe el prefijo contiguo de veredictos
  completados, de modo que el orden de finalización no altera la salida.

## 7. Errores y reintentos

La taxonomía de errores (`ErrorClass`) tiene una sola fuente en
[`fase-1/01-contratos.md`](../fase-1/01-contratos.md) §7, y la política de reintentos una sola fuente en
[`fase-1/03-reglas-de-funcionamiento.md`](../fase-1/03-reglas-de-funcionamiento.md) §3. Aquí solo se fija la
regla arquitectónica:

- El error describe la **causa**; el clasificador decide el **estado**. Ningún paquete de transporte asigna
  estados.
- `404` y `410` no se reintentan por defecto: son permanentes y terminan en `NO DISPONIBLE`.
- `401`/`403` no se reintentan: son `ERROR DE AUTENTICACIÓN`.
- Un timeout aislado seguido de éxito **no** cambia el estado final (R8).
- La suma de intentos está acotada por `retry.total_timeout`, no cada intento.

## 8. Persistencia

```
runs/<run-id>/
├── run.json        # configuración efectiva (secretos redactados), versión, entorno
├── events.jsonl    # una línea por veredicto: huella, estado, nivel, evidencias, tiempos
├── summary.json    # agregados por estado/nivel, duración, throughput
└── state.jsonl     # opcional: reanudación (huella + resultado), sin URLs completas
```

- **La URL completa no se persiste** en el historial: se guarda `fingerprint = sha256(url)` y una versión
  redactada. La URL íntegra existe solo en el M3U de salida, que es el artefacto que el usuario necesita.
- Retención configurable; rotación por ejecución.
- Escritura de eventos con `append` + `fsync` periódico; tolerante a corte.

## 9. Publicación atómica del artefacto

```
escribir en ./ListaIPTV.m3u.tmp-<rand>
    ↓
re-parsear con el parser del propio proyecto en modo estricto (independiente del writer)
    ↓
verificar: #EXTM3U, cada #EXTINF con exactamente una URL, sin líneas huérfanas, UTF-8 válido
    ↓
verificar: todo canal presente supera el umbral configurado
    ↓
rename(2) al destino final
```

Si cualquier paso falla: se conserva el `.tmp`, se informa la causa y **no** se publica. Nunca se sobrescribe
un resultado válido anterior con uno inválido.

## 10. Seguridad

| Control | Implementación |
|---|---|
| SSRF | Resolver el host antes de conectar; rechazar loopback, privadas (RFC1918), link-local, multicast, `169.254.169.254` y equivalentes; **revalidar en cada redirección**. Única excepción: `transport.allow_loopback: true` en configuración de pruebas locales, nunca por flag de CLI |
| Esquemas | Solo `http`, `https`; rechazo explícito de `file`, `ftp`, `gopher`, `data` en fuentes remotas |
| Tamaño | Tope por respuesta, por segmento y por canal; `io.LimitReader` en toda lectura |
| Redacción | Logger con `Redact(url)` y huella; prohibido loguear query completa |
| TLS | Verificación siempre activa; un error de certificado es `ClassTLS`, no un bypass |
| Contenido | Nunca se ejecuta nada recibido; XML sin entidades externas (anti-XXE) |
| Secretos | Credenciales Xtream solo en memoria y en la URL de salida; nunca en `run.json` |

## 11. Rendimiento

Presupuesto objetivo por canal (configurable):

| Nivel | Costo esperado | Origen del dato |
|---|---|---|
| L0–L1 | 0,2–1,5 s | **estimación**; no medido contra hosts reales |
| L2 estructura | < 50 ms | parser propio: 10–32 ms medidos para 20.000 entradas |
| L3 segmentos | 0,5–3 s | **estimación**; depende del tamaño de segmento |
| L4 ffprobe | ~0,24 s | **medido** (231,7–239,9 ms según entrada) |
| L5 avance | ~6,3 s para 2 s de contenido | **medido** sobre HLS público remoto |

**Extrapolación explícita, no medición.** Si el camino completo por canal escalara linealmente con 8 workers,
1.000 canales tardarían ≈13 min con L5 y ≈5 min solo con L4. Pero el único paralelismo medido es el del
`fork/exec` de ffprobe: **1,85×**, no 8×. Por lo tanto esos totales son un piso optimista; el tiempo real será
mayor y se calibrará en Fase 2 con el `Fetcher` y la cola ya implementados. No se usa esta cifra como
compromiso de rendimiento (R9).

Memoria: la lista de canales de 20.000 entradas ocupa pocos MB; el límite práctico es el parser y el backlog
del canal de trabajo, no el modelo de datos.

## 12. Puntos de extensión (R12, ampliaciones futuras)

| Punto | Interfaz | Uso |
|---|---|---|
| Formato de entrada | `FormatAdapter` | W3U, catálogos JSON, formatos futuros |
| Exportador | `Exporter` | M3U8, W3U, otros |
| Sonda de protocolo | `Prober` | HLS, DASH, TS, nuevos |
| Política de clasificación | `classify.Policy` | umbral, advertencias, `--strict` |
| Transporte | `Fetcher` | proxies futuros, autenticación por cabecera |

El motor central no contiene `switch` sobre formatos: consulta registros.

## 13. Instalación y ejecución previstas

```bash
make build                  # → bin/iptvscan (estático)
./bin/iptvscan scan --input lista.m3u --output ListaIPTV.m3u
./bin/iptvscan scan --input https://host/lista --epg guia.xml --output ListaIPTV.m3u
./bin/iptvscan xtream --host H --user U --pass P --output ListaIPTV.m3u
make test                   # go test ./...
make test PKG=./internal/m3u          # suite acotada
make test RUN=TestParseQuotedAttrs    # una prueba
make lint                   # go vet + formato
make bench                  # benchmarks de parser y cola
```

La contraseña Xtream se toma de flag, variable de entorno o prompt; nunca se imprime ni se escribe en
`run.json`.

## 14. Lo que la arquitectura deliberadamente no incluye

- Reproductor, interfaz gráfica o servidor web.
- Cliente DASH completo (solo validación, D4).
- Almacenamiento en base de datos (D6).
- Dependencias externas en el motor (D1).
- Reescritura de URLs para "arreglarlas".
- Bypass de TLS, DRM, geobloqueo o autenticación.
