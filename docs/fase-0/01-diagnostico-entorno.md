# Fase 0 — Diagnóstico del entorno

> **Nota de vigencia (2026-12-16).** Documento histórico de Fase 0. W3U es hoy un formato no soportado
> con motivo explícito (no bloquea el cierre) y A16 (compatibilidad con un reproductor externo) se retiró
> como criterio: la compatibilidad se verifica con pruebas propias, nunca dependiendo de un reproductor.
> Estado vigente: `README.md` y `docs/operatividad/2026-12-15-matriz-maestra-cierre.md`.

Medición ejecutada el 2026-12-13. Todo dato aquí fue observado en esta máquina; nada proviene de
suposiciones. Los comandos de verificación se indican para poder reproducir cada cifra.

## 1. Plataforma

| Dato | Valor | Verificación |
|---|---|---|
| Distribución | Ubuntu 25.10 (questing) | `cat /etc/os-release` |
| Kernel | `6.17.0-PRoot-Distro` — entorno **PRoot** sobre Android/Termux | `uname -a`, `/proc/version` |
| Prefijo Termux | `/data/data/com.termux` presente y accesible | `ls -d /data/data/com.termux` |
| Arquitectura | `aarch64` (ARM64) | `uname -m` |
| CPU | 8 núcleos; extensions `asimd`, `aes`, `crc32`, `sha2` | `nproc`, `/proc/cpuinfo` |
| RAM | 7.435 MB totales, ~2.200 MB disponibles | `free -m` |
| Swap | 8.191 MB (4.648 en uso) → presión de memoria real | `free -m` |
| Disco `/` | 225 GB, **97 % usado, 8,2 GB libres** | `df -h /` |
| Límite de fds | 32.768 | `ulimit -n` |

**Implicaciones:** PRoot no es un contenedor con namespaces completos; no hay systemd. El swap en uso
indica que la memoria no es abundante en la práctica: el scanner debe mantener RSS acotado y no cargar
listas completas en estructuras costosas. El disco libre limita fixtures y capturas de segmentos.

## 2. Runtimes y toolchains

| Herramienta | Versión | Nota |
|---|---|---|
| Python | 3.13.7 (GCC 15.2.0) | `sys.prefix=/`; sistema **EXTERNALLY-MANAGED** |
| Node.js / npm | 22.23.3 / 12.2.3 | |
| Go | 1.27.4 `android/arm64` | Compila y ejecuta dentro de PRoot (verificado) |
| gcc / cc | 15.2.0 | |
| clang | 21.1.8 | |
| rustc / cargo | 1.100.0 | |
| javac | 17.0.19 | |
| make / cmake | 4.4.1 / 4.5.0 | |

`go build -ldflags="-s -w"` produce un binario estático de **1,7 MB** que se ejecuta correctamente en
este entorno.

## 3. Multimedia

`ffmpeg`/`ffprobe` **9.0.2**, build de Termux (`--target-os=android --enable-openssl --enable-gpl`).

Demuxers relevantes presentes: `hls`, `dash`, `mpegts`, `mov/mp4`, `matroska`, `rtmp`/`live_flv`.
Protocolos de entrada: `http`, `https`, `tls`, `tcp`, `udp`, `rtmp(e/s/t)`, `srt`, `file`, `pipe`.

Ausentes: `mpv`, `vlc`, `mediainfo`, `exiftool`. No hay reproductor local para la Fase 4; se usará un
reproductor externo del usuario, tal como exige el requisito de independencia.

Coste medido (mediana de 7 ejecuciones, `os.wait4`):

| Proceso | Arranque | RSS máx |
|---|---|---|
| `ffprobe -version` | 231,7 ms | 25,6 MB |
| `ffprobe` sobre TS local | 239,9 ms | 30,2 MB |
| `python3 -c pass` | 58,7 ms | 10,5 MB |
| `node -e 0` | 53,3 ms | 32,7 MB |
| binario Go estático | 35,8 ms | 10,7 MB |

**Consecuencia arquitectónica:** cada invocación de ffprobe cuesta ~0,24 s y 30 MB. Con 1.000 canales eso
son ~4 minutos de CPU pura de arranque. ffprobe solo puede usarse en el nivel de decodificación (L4), nunca
como sonda de conectividad.

Pruebas funcionales del camino multimedia:

| Prueba | Resultado |
|---|---|
| HLS local (3 segmentos TS generados con ffmpeg) | `ffprobe` detecta `mpeg2video` en 0,29 s |
| HLS remoto público (master playlist, asset demo Mux) | `ffprobe` resuelve variante y detecta `h264`+`aac` |
| Decodificación de 2 s de contenido real | 6,3 s de pared (incluye red + arranque + 2 s de media) |
| 8 ffprobe en serie vs. en paralelo | 2,00 s vs. 1,08 s → **aceleración 1,85×**, no 8× |

El último dato es el más importante para planificar: el `fork/exec` domina y el paralelismo rinde menos de
lo esperado incluso en 8 núcleos.

## 4. Red

| Aspecto | Resultado |
|---|---|
| DNS | `8.8.8.8`, `8.8.4.4`; resuelve A y AAAA |
| HTTPS | 200 en npm registry (0,88 s), Go proxy (1,25 s), ffmpeg.org (2,78 s) |
| `pypi.org/simple/` | 200 pero >20 s: es un índice de 49 MB, no un fallo de red |
| `files.pythonhosted.org` | responde rápido (404 esperado en raíz) |
| Proxy | solo `no_proxy` local; sin proxy corporativo |
| IPv6 | funcional (pypi resolvió y respondió por v6) |

Instalación de dependencias comprobada: `uv venv` en 0,32 s; `uv pip install httpx` (5 paquetes) en 5,2 s.

No se probó conectividad hacia proveedores IPTV reales: no hay fuentes autorizadas provistas todavía
(ver Riesgo R-01).

## 5. Capacidades de prueba

| Necesidad | Estado |
|---|---|
| Servidores HTTP locales para mocks | **Sí** — `bind 127.0.0.1:0` funciona |
| Generar fixtures multimedia | **Sí** — ffmpeg con `lavfi` (testsrc), TS, HLS, fMP4 |
| Ejecutar suites paralelas | Sí, 8 núcleos |
| Aislamiento de red | Limitado (PRoot); los tests deben usar tiempo y tamaño acotados, no namespaces |

## 6. Herramientas del flujo de trabajo

| Herramienta | Estado verificado | Uso en este proyecto |
|---|---|---|
| Context7 | Disponible (MCP). Consultas ejecutadas sobre httpx y gohlslib | Documentación oficial antes de adoptar librerías/API |
| Engram | Disponible | Decisiones, descubrimientos, restricciones |
| Codegraph | CLI `codegraph` 1.6.7 presente; **sin `.codegraph/`** porque no hay código | Análisis estructural cuando exista fuente (se indexará en Fase 2) |
| GGA | `gga v2.10.1` en `/usr/local/bin/gga` | Auditoría de cambios cuando existan implementaciones |

Limitación registrada: la búsqueda web falló con HTTP 402 durante esta fase, por lo que **no se pudo
verificar documentación externa sobre el formato W3U** (ver D8).

## 7. Restricciones del entorno que condicionan el diseño

1. **Memoria efectiva escasa** (swap en uso): RSS acotado y streaming de listas.
2. **Disco casi lleno**: fixtures pequeños, sin retener segmentos, limpieza obligatoria.
3. **PRoot**: sin systemd, sin namespaces; los procesos hijo (ffprobe) son la única vía de decodificación.
4. **ffprobe caro**: uso restringido a L4 y con presupuesto por canal.
5. **Sin reproductor local**: la aceptación final (A16/A17) depende de un reproductor externo del usuario.
6. **Python del sistema bloqueado** para `pip`: cualquier alternativa Python exige venv.

## 8. Veredicto de viabilidad

El entorno **es suficiente** para construir y ejecutar el scanner completo:

- compila y ejecuta Go, Python y Node;
- tiene el stack multimedia necesario con protocolos HLS/DASH/TS;
- permite levantar servidores de prueba locales;
- tiene red saliente funcional hacia registries y hosts HTTPS.

Los límites reales son de presupuesto (memoria, disco, tiempo por canal) y de **fuentes autorizadas**, no
de capacidad técnica.
