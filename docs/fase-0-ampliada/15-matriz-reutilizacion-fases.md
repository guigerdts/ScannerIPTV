# 15 — Matriz de reutilización de Fase 1–3

**Estado: evaluación documental basada en rutas e interfaces inspeccionadas; las capacidades de
descubrimiento siguen `DISEÑADO / NO IMPLEMENTADO`.** No se modificó ningún
componente. Las clasificaciones son propuestas; Fase 1 bis debe verificar interfaces antes de aceptarlas.

Clasificación: **REUTILIZABLE SIN CAMBIOS** (RS), **REUTILIZABLE CON ADAPTADOR** (RA), **REQUIERE
AMPLIACIÓN** (AM), **REQUIERE REDISEÑO** (RD), **NO APLICA** (NA).

## 1. Matriz

| Componente | Ruta | Responsabilidad actual | Responsabilidad futura | Cambios necesarios | Riesgos | Pruebas adicionales | Clase |
|---|---|---|---|---|---|---|---|
| Ingesta de fuentes | `internal/source` | Archivo/URL/Xtream → fuente | Aceptar fuentes descubiertas además de aportadas | Extender `SourceKind` (F1 bis); `AllowLocalDir` sin uso | Romper tipos existentes | Fuente descubierta + aportada en la misma corrida | RA |
| Detección por contenido | `internal/detect` | Clasifica cuerpo | Igual, también para documentos descubiertos | Ninguno | Ninguno relevante | Documentos sin extensión | RS |
| Parser M3U | `internal/m3u` | Parsea listas y directivas | Igual | Ninguno | Pérdida de `RawURL` | Listas con `#EXTVLCOPT`/`#EXTHTTP` | RS |
| Adaptador HLS | `internal/adapters/hls` | Manifiestos master/media | Igual | Ninguno | Recursos secundarios | Manifiesto con `EXT-X-MAP` | RS |
| Adaptador DASH | `internal/adapters/dash` | MPD | Igual | Ninguno | Ninguno nuevo | MPD con init/media | RS |
| Adaptador Xtream | `internal/adapters/xtream` | Catálogo con credenciales | Modalidad B | Ninguno | Credenciales en logs | Redacción | RS |
| Adaptador W3U | `internal/adapters/w3u` | Declara `pending` | Igual hasta spec verificable | Reconocer W3U al descubrir | Confundir con error de red | `unsupported_format` | RS |
| XMLTV | `internal/epg` | EPG auxiliar | Igual | Ninguno | Ninguno | XMLTV malformado | RS |
| Transporte | `internal/transport` | HTTP/TLS, SSRF, límites | Base del crawl | Política de crawl encima | SSRF secundario | Matriz §`14` §4 | RA |
| URL util | `internal/urlutil` | Resolución/normalización | Canonicalización para dedupe | Ampliar normalización segura | Destruir parámetros | URLs con query sensible | AM |
| Media | `internal/media` | L4/L5 sin red | Igual | Ninguno | Coste ffprobe | L4 con bytes locales | RS |
| Clasificación | `internal/classify` | 9 estados y precedencia | Igual | Ninguno | Cambiar D5 | Matriz D5 | RS |
| Pipeline | `internal/app` | Orquesta validación y export | Aceptar candidatos descubiertos | Punto de entrada para descubrimiento | Duplicar lógica | Canal descubierto validado | AM |
| Jobs/concurrencia | `internal/jobs` | Semáforos y `Seq` | Presupuestos de crawl | Reutilizar semáforos | Saturación | Límites por host | AM |
| Archivo atómico | `internal/atomicfile` | Publicación temp→rename | Frontier/M3U | Ninguno | Corte de energía | Publicación interrumpida | RS |
| Journal | `internal/journal` | Eventos redactados | Eventos de descubrimiento | Esquemas nuevos | Mezclar secretos | Journal de crawl | AM |
| Configuración | `internal/config` | Config validada | Claves de descubrimiento | Ampliar esquema | Defaults inseguros | Config inválida | AM |
| CLI | `internal/cli` | `scan`, `xtream`, `version` | Verbos de descubrimiento | Ampliar gramática | Romper `scan` | `--input` sigue funcionando | AM |
| Contratos/errores | `internal/contract`, `internal/apperr` | Clases y errores tipados | Errores de descubrimiento | Nuevas clases | Inconsistencia | Errores mapeados | AM |
| E2E | `internal/e2e` | Validación local | E2E de descubrimiento | Casos nuevos | Mocks como aceptación | Proveedor simulado + real autorizado | AM |
| Entrada | `cmd/iptvscan` | Arranque | Arranque con nuevos verbos | Ampliar | — | Arranque sin `--input` | AM |

## 2. Componentes inexistentes (no reutilizables)

| Componente | Estado |
|---|---|
| `discovery/provider` | No existe |
| `discovery/crawl` | No existe |
| `discovery/extract` | No existe |
| `discovery/frontier` | No existe |
| `discovery/provenance` | No existe |
| `discovery/budget` | No existe |

## 3. Conclusión

- **RS:** detección, parsers, media, clasificación, atomicfile, adaptadores. Es la inversión más valiosa y
  no se toca.
- **RA/AM:** transporte, urlutil, pipeline, jobs, journal, config, CLI, contratos. Se extienden sin
  reescribir.
- **RD:** ninguno. No hay evidencia de que algo existente deba rediseñarse.
- **NA:** nada de la capa de descubrimiento existe.

Ninguna clasificación autoriza a modificar código en esta intervención.
