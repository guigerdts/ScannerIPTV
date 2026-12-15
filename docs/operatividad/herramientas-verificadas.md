# Herramientas verificadas — fase de operatividad real del descubrimiento

Inventario de las herramientas efectivamente usadas en esta fase. Cada fila fue
verificada ejecutando el comando indicado sobre este entorno; lo no disponible figura
como **no disponible**. No se registra ninguna herramienta ni resultado que no se haya
observado.

Fecha de verificación: 2026-12-15. Entorno: Ubuntu 25.10 PRoot sobre Termux, aarch64.

## Herramientas

| Nombre | Versión | Estado | Comando / MCP / skill | Etapa | Evidencia | Limitaciones |
| --- | --- | --- | --- | --- | --- | --- |
| Go | `go1.27.4 android/arm64` | disponible | `go version`, `go build`, `go test` | compilación, pruebas | `go version` | `CGO_ENABLED=0` obligatorio; sin cgo. |
| Node.js | `v22.23.3` | disponible | `node --version` | utillaje auxiliar | `node --version` | No es dependencia del producto. |
| Python | `3.13.7` | disponible | `python3 --version` | inspección de respuestas JSON de proveedores | `python3 --version` | Entorno `EXTERNALLY-MANAGED`; usar `uv` para venv. |
| uv | `0.11.19` | disponible | `uv --version` | entornos Python efímeros | `uv --version` | — |
| ffprobe / ffmpeg | `9.0.2` (Termux) | disponible | `ffprobe -version` | L4 (probe local, nunca red) | `ffprobe version 9.0.2 ...` | ~240 ms y ~30 MB por invocación; solo sobre archivo local. |
| curl | disponible | disponible | `curl` | sondas HTTP autorizadas a APIs públicas | respuestas HTTP registradas abajo | — |
| git | disponible | disponible | `git status`, `git rev-parse`, `git push` | control de versiones | `origin` = `guigerdts/ScannerIPTV` | Publicación a `main` solo con push normal. |
| gentle-ai | `5.1.0` | disponible | `gentle-ai --version`; `gentle-ai review mode status` | orquestación ODD, RDD | `gentle-ai 5.1.0`; RDD `on (decided by global)` | RDD encendido por global; clone-local `unset`. |
| gga | `v2.10.1` | disponible | `gga --version` | auditoría técnica en puntos de control | `gga v2.10.1` | Se declara explícitamente cuando no hay proveedor de revisión. |
| codegraph | binario en `//bin/codegraph` | disponible | `codegraph`; MCP `codegraph_explore` | estructura, impacto, dependencias | `.codegraph/` presente en la raíz | El índice debe estar fresco; se usa antes de refactorizar. |
| Engram | MCP `engram_*` | disponible | `mem_save`, `mem_search`, `mem_context`, `mem_get_observation` | memoria persistente, espejo ODD | observaciones del proyecto `scanneriptv` | Fuera de línea no bloquea trabajo local; se marca el espejo pendiente. |
| Context7 | MCP `context7` | disponible | `resolve-library-id`, `query-docs` | documentación oficial antes de adoptar APIs | consultas de GitHub REST y GitLab API registradas en el diseño | Requiere ID de librería; no sustituye pruebas reales. |

## Herramientas no disponibles

| Nombre | Estado | Motivo | Consecuencia |
| --- | --- | --- | --- |
| Player local (mpv/vlc/mediainfo) | no disponible | no instalado en el entorno | la reproducción se demuestra con L5 propio (avance temporal de media real), no con un player externo. |
| `make race` | no disponible en `android/arm64` | limitación de `-race` en esta plataforma | se documenta como preexistente; no se usa como evidencia de aprobación. |

## Evidencia de proveedores reales observada (sondas autorizadas)

Sondas ejecutadas contra APIs públicas, sin credenciales, solo para verificar la ruta
técnica del descubrimiento. No sustituyen la prueba autónoma integral.

| Proveedor / recurso | Solicitud | Resultado observado |
| --- | --- | --- |
| GitHub REST — cuota | `GET /rate_limit` | core `60/h` (~32 restantes al sondear); search `10/min`. |
| GitHub — búsqueda de repos | `GET /search/repositories?q=iptv-org+iptv` | `total_count = 551`. |
| GitHub — árbol | `GET /repos/IPTV-CN/IPTV/git/trees/HEAD?recursive=1` | 42 blobs, 7 `.m3u`. |
| GitHub — árbol | `GET /repos/Free-TV/IPTV/git/trees/HEAD?recursive=1` | 213 blobs, 99 `.m3u`; incluye `playlist.m3u8` y `playlists/playlist_<país>.m3u8`. |
| GitHub — árbol | `GET /repos/iptv-org/iptv/git/trees/HEAD?recursive=1` | 649 entradas, 441 `.m3u`; `streams/ad.m3u` tiene 1 canal. |
| GitHub — raw | `GET raw.githubusercontent.com/Free-TV/IPTV/master/playlist.m3u8` | HTTP 200, 585 656 bytes, `text/plain; charset=utf-8`, 2190 `#EXTINF`. |
| GitHub — raw | `GET raw.githubusercontent.com/iptv-org/iptv/HEAD/streams/ad.m3u` | HTTP 200, 150 bytes, 1 `#EXTINF` (Andorra TV). |
| GitLab — búsqueda | `GET /api/v4/projects?search=iptv` | responde; cuota `500/min` (`remaining: 499`). |
| GitLab — árbol | `GET /api/v4/projects/iptv-org%2Fiptv/repository/tree?recursive=true&per_page=100` | primera página 100 entradas, 71 `channels/xx.m3u`. |
| GitLab — raw | `GET gitlab.com/iptv-org/iptv/-/raw/HEAD/channels/ad.m3u` | HTTP 200, 347 bytes, 1 `#EXTINF`. |

Conclusión de las sondas: las APIs públicas **responden** y exponen el árbol del
repositorio, que es la ruta real hacia las listas. La corrida autónoma real posterior
(2026-12-15) confirmó la ruta completa: 3 repositorios expandidos y 2677 canales extraídos
en la primera corrida acotada, y 3 canales `FUNCIONAL` con L5 (`advance.ok`) y exportación
M3U en la segunda. Ver
[`2026-12-15-informe-operatividad-descubrimiento.md`](./2026-12-15-informe-operatividad-descubrimiento.md).
