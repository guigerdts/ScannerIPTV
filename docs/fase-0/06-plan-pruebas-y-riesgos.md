# Fase 0 — Estrategia de pruebas y riesgos

> **Nota de vigencia (2026-12-16).** Documento histórico de Fase 0. W3U es hoy un formato no soportado
> con motivo explícito (no bloquea el cierre) y A16 (compatibilidad con un reproductor externo) se retiró
> como criterio: la compatibilidad se verifica con pruebas propias, nunca dependiendo de un reproductor.
> Estado vigente: `README.md` y `docs/operatividad/2026-12-15-matriz-maestra-cierre.md`.

## 1. Niveles de prueba

| Nivel | Qué prueba | Herramienta | Coste | Sustituye a integración real |
|---|---|---|---|---|
| Unitario | Parser, detección, clasificación, redacción | `go test` tabla-driven | ms | No |
| Componente | `Fetcher`, `Prober`, `Exporter` con dobles | `httptest` + interfaces | <1 s | No |
| Integración local | Pipeline completo contra servidor HTTP local | `httptest` + fixtures | segundos | No |
| Multimedia | Sondas reales sobre media generada | ffmpeg `lavfi` + ffprobe | segundos | Parcialmente |
| Carga | 100k entradas, RSS y throughput | benchmark + perfil | minutos | No |
| Fallos | DNS/TLS/timeout/5xx/segmentos ausentes | servidor que falla a propósito | segundos | No |
| Aceptación manual | Importación y reproducción real | reproductor externo del usuario | — | **Es la evidencia real** |

Regla del proyecto: los mocks son obligatorios para unitarias y prohibidos como única evidencia de
integración (R13, Fase 3).

## 2. Fixtures

| Fixture | Contenido | Origen |
|---|---|---|
| `basic.m3u` | 3 canales con tvg-* y group-title | escrito a mano |
| `quoted.m3u` | atributos con comas y espacios entrecomillados | escrito a mano |
| `unicode.m3u` | nombres con acentos, CJK, emoji | escrito a mano |
| `malformed.m3u` | `#EXTINF` sin URL, URL sin `#EXTINF`, línea vacía | escrito a mano |
| `master.m3u8` / `media.m3u8` | HLS maestro y de medios | ffmpeg |
| `seg%03d.ts` | segmentos TS deterministas | ffmpeg `lavfi testsrc` |
| `resource.mpd` | MPD mínimo con una Representation | escrito a mano |
| `guide.xml` | XMLTV con 2 canales y 2 programas | escrito a mano |
| `bignum.m3u` | 100.000 entradas generadas | script de test |
| `not-a-stream.html` | página de login que simula stream | escrito a mano |

Los fixtures multimedia se generan, no se versionan (disco al 97 %): el test los crea en `t.TempDir()` y los
borra al terminar.

## 3. Pruebas por requisito crítico

**R5 parsing (A2, A7)**
- Atributos entrecomillados con comas: el nombre visible no se desplaza.
- La URL se compara byte a byte contra la del fixture (`bytes.Equal`), incluyendo query y tokens
  (`TestAbsoluteURLByteExact`). No hay `url.Parse`→`String()` sobre URLs absolutas.
- `RawURL` conserva lo recibido y `URL` solo difiere si la entrada era relativa
  (`TestRawURLPreserved`, `TestRelativeURLResolved`).
- Resolución contra la base correcta: playlist tras redirecciones, directorio local y manifiesto padre
  (`TestRelativeAgainstPlaylist`, `TestNestedManifestBase`, `TestRedirectBaseUsed`).
- Directivas de transporte por entrada sobreviven ida y vuelta, en orden y antes de la URL
  (`TestPreservesEXTVLCOPT`, `TestEXTHTTPHeadersExported`); una directiva de otra entrada no se hereda.
- `#KODIPROP` con clave de licencia o descifrado no se exporta y la entrada resulta `incompatible`
  (`TestKODIPROPDrmNotExported`).
- Entrada incompleta: se reporta y el canal siguiente conserva su URL y sus directivas.
- Unicode: nombres con caracteres multibyte sobreviven ida y vuelta.

**R6/R7 validación y clasificación (A8, A9, A15)**
- 200 con HTML → `ERROR DE FORMATO`, nunca funcional.
- Manifiesto válido con una variante cuyo segmento devuelve 404: `404` no se reintenta; si queda una
  variante sana con L5, `functional_with_warnings` (`play.variant_degraded`); si no queda ninguna,
  `NO DISPONIBLE`. `INESTABLE` se reserva a fallar **después** de haber alcanzado L5.
- 401 → `ERROR DE AUTENTICACIÓN` sin reintentos.
- ffprobe ausente → `INDETERMINADO`, jamás `FUNCIONAL`.
- **L4 sin L5 → `INDETERMINADO`** (`TestFunctionalRequiresAdvance`, `TestL4OnlyIsIndeterminate`): pistas
  detectadas no son reproducción sostenida.
- L5 se mide con parser propio, sin una segunda invocación de ffprobe
  (`TestAdvanceReaderDoesNotExecFFprobe`); un segmento aislado no demuestra avance. Un timeout posterior a
  L4 reintenta en L5 sin repetir ffprobe (`TestRetryAfterL4DoesNotReprobe`).
- Ventana insuficiente → `indeterminate` con `advance.*`, nunca `functional_with_warnings`
  (`TestWindowShortRemoved`).
- Un MPD válido solo habilita L3; sin L5 no hay estado funcional (`TestDASHMPDDoesNotAuthorizeFunctional`).
- Un stream directo sin manifiesto no es inválido por eso: sniff de contenedor en L2 y lectura continua en
  L5 (`TestDirectStreamWithoutManifest`).
- Timeout aislado seguido de éxito → `FUNCIONAL`, con evidencia del reintento.
- La lista por defecto excluye `INDETERMINADO` y todo estado fallido.

**R8 reintentos (A10)**
- Backoff respeta base, jitter y tope de tiempo total.
- Fallo no reintentable no consume intentos.
- Cancelación: `SIGINT` corta en < 2 s y no deja `.tmp` publicado.

**R9 carga (A11)**
- 100k entradas: parseo por streaming, RSS < presupuesto configurado, sin OOM.
- Cola con límite: nunca más de N tareas y M por host en vuelo.
- Tope global de procesos: `jobs.media_procs` nunca se supera, aunque haya workers libres
  (`TestGlobalProbeLimit`).
- Un worker que espera turno de `ffprobe` no mantiene una conexión HTTP abierta si puede evitarlo.

**R8 configuración (R8, R9)**
- Tabla de validación completa: clave desconocida, tipo incorrecto, valor fuera de rango y relación inválida
  producen salida `2` antes de escanear, sin directorio de corrida ni artefacto
  (`TestConfigValidationTable`, `TestInvalidConfigNoArtifacts`).
- Precedencia CLI > `--config` > default comprobada para al menos dos claves.
- El journal guarda la configuración efectiva redactada, nunca el archivo crudo ni valores secretos.

**R10 salida (A12, A13, A14)**
- El artefacto se re-parsea con el parser en modo estricto y coincide en número de entradas.
- `#EXTINF` sin URL provoca aborto de publicación (test con writer manipulado).
- `ListaIPTV.m3u8` es idéntico en contenido a `.m3u`, no un manifiesto.
- XMLTV se genera como archivo separado y el M3U no contiene líneas de guía.
- Orden determinista: con veredictos que terminan en orden inverso, el archivo respeta el orden de entrada
  (`TestReorderBufferRestoresInputOrder`).
- Corrida parcial: una fuente fallida con canales sanos produce artefacto marcado `PARTIAL`, `"partial":
  true` y `sources_failed` (`TestPartialPublicationMarked`); `--strict-sources` aborta sin artefacto
  (`TestStrictSourcesAborts`). Una fuente cortada a mitad de lectura se marca `truncated` y
  `sources_truncated`, nunca como completa (`TestTruncatedSourceMarkedPartial`). Cero canales exportables →
  salida `1`, sin archivo.

**R11 seguridad (A19)**
- Con `transport.allow_loopback: false` (default), URL a `127.0.0.1`, `10.0.0.1`, `169.254.169.254` y
  `[::1]` → bloqueada antes de conectar. Los servidores mock de integración se habilitan solo con
  `transport.allow_loopback: true` en el archivo de configuración de prueba.
- Redirección desde host público hacia IP privada → bloqueada.
- Log de error con credencial en query → la contraseña no aparece en `events.jsonl`.
- Redacción por denegación: todos los valores de `query`, `userinfo`, `fragment` y todos los segmentos de
  `path` salvo un último inocuo quedan ocultos; no hay lista blanca
  (`TestJournalContainsNoFullURL`, `TestNoKnownSecretInAnyArtifact`). Un parámetro llamado `id` con un token
  también se oculta.
- Ningún valor de cabecera se escribe; solo sus nombres, incluso para `Authorization`/`Cookie`.
- El M3U publicado conserva la URL íntegra y sus cabeceras: la redacción no destruye el artefacto.
- XML con entidad externa → rechazado, sin lectura de archivo local.

**R7 advertencias y política de exportación (D5, A15)**
- Los ocho códigos `meta.*` se producen con fixtures propios y el estado sigue siendo `functional`: un canal
  sin logo ni EPG no se degrada ni se excluye (`TestMetadataWarningsDoNotAffectState`).
- Cada código `play.*` de la tabla de `docs/fase-1/02-estados-y-advertencias.md` §4.1 produce
  `functional_with_warnings` con su evidencia registrada.
- Matriz de exportación: sin flags solo `functional`; `--include-warnings` añade advertencias; `--strict`
  anula `export.include_warnings`; ambos flags juntos devuelven salida `2`
  (`TestExportPolicyMatrix`).
- Ningún modo exporta `indeterminate`, `unstable` ni estados fallidos.

```bash
make test RUN=TestMetadataWarningsDoNotAffectState
make test RUN=TestExportPolicyMatrix
```

## 4. Comandos

```bash
make test                                  # suite completa
make test PKG=./internal/m3u               # un paquete
make test RUN=TestParseQuotedAttrs         # una prueba
make test-race                             # -race en paquetes con concurrencia
make test-integration                      # servidores locales + ffmpeg
make bench                                 # benchmarks
make lint                                  # go vet + gofmt -l
```

`-race` es obligatorio en `jobs`, `validate` y `journal`: son los paquetes con estado compartido.

## 5. Riesgos

| ID | Riesgo | Prob. | Impacto | Mitigación |
|---|---|---|---|---|
| R-01 | Sin fuentes IPTV autorizadas no se puede cerrar A16/A17 | Alta | Alto | El usuario aporta fuentes; el diseño no depende de ellas para avanzar |
| R-02 | ffprobe domina el tiempo (240 ms, 30 MB) | Certeza | Medio | Solo en L4; presupuesto por canal; concurrencia calibrada |
| R-03 | Proveedor limita o bloquea por concurrencia | Media | Medio | Límite por host, backoff con jitter, 429 con `Retry-After` |
| R-04 | W3U sin especificación (D8) | Certeza | Bajo | No se declara soportado; interfaz de adaptador lista |
| R-05 | Inestabilidad de PRoot/Termux (procesos, señales) | Media | Alto | Pruebas de cancelación tempranas; sin dependencia de systemd |
| R-06 | Disco al 97 % | Certeza | Medio | Fixtures efímeros, sin retener segmentos, limpieza en tests |
| R-07 | Cambio de versión de ffmpeg en Termux | Media | Medio | Versión registrada en `run.json`; pruebas tolerantes a códecs |
| R-08 | Concurrencia sobrecalibrada degrada todo | Media | Medio | Medir antes de subir; paralelismo real medido 1,85× |
| R-09 | Interceptación TLS corporativa/ISP | Baja | Medio | Error TLS se reporta como tal; sin bypass automático |
| R-10 | Uso indebido (fuentes no autorizadas) | Media | Alto | El producto no evade controles; documentación explícita |
| R-11 | Listas con manifiestos embebidos (URL que es HLS) | Alta | Bajo | Clasificación por contenido antes de parsear como lista |
| R-12 | Pérdida de metadatos al normalizar | Media | Medio | `RawEXTINF` y directivas íntegros; round-trip en tests |
| R-13 | Directiva M3U de transporte perdida en la exportación | Media | Alto | `Directive` por entrada, orden conservado, pruebas de ida y vuelta |
| R-14 | Secreto filtrado en journal o informe | Media | Alto | Redacción por denegación; `TestNoKnownSecretInAnyArtifact` sobre todos los artefactos |
| R-15 | Orden de salida no determinista por concurrencia | Media | Medio | `Seq` + buffer de reordenamiento; prueba con finalización invertida |
| R-16 | Corrida parcial presentada como completa | Media | Alto | Marcado `PARTIAL` en stderr y `summary.json`; `--strict-sources` aborta |
| R-17 | Configuración inválida a mitad de corrida | Baja | Medio | Validación previa completa; inválida → salida `2` sin efectos |
| R-18 | `jobs.media_procs` mal calibrado degrada throughput | Media | Bajo | Default conservador 2; pendiente de benchmark, no se declara óptimo |

## 6. Puertas de calidad por fase

| Fase | Puerta |
|---|---|
| 0 | Diagnóstico con evidencia reproducible; D1–D8 ratificadas por el usuario |
| 1 | Contratos (`docs/fase-1/`) entregados y corregidos (B1–B12), **aprobados por el usuario**; ninguna capacidad declarada sin prueba asociada |
| 2 | `go test ./...` verde; `-race` limpio; cobertura de los paquetes de dominio |
| 3 | Integración con fuentes autorizadas ejecutada y registrada |
| 4 | Artefacto importado y reproducido en reproductor externo, con evidencia |
| 5 | Auditoría GGA sin hallazgos críticos abiertos |

Ninguna puerta se cruza con defectos críticos abiertos o pruebas obligatorias fallidas (R14).
