# Fase 3 — Cierre técnico: cabeceras cross-origin, cancelación de publicación y aleatoriedad

Objetivo: corregir los defectos técnicos y deudas del informe de Fase 3 en una sola intervención
controlada, con regresiones deterministas y segunda validación. Rama: `master` (0 commits). Runner:
`go test ./...`.

## Specs

- S1. `SPEC.md` es INMUTABLE. No modificarlo bajo ninguna circunstancia (sha256
  `6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790`).
- S2. Conservar Go 1.27, stdlib pura, `CGO_ENABLED=0`, ARM64, D1–D8, D5 sin modificaciones, contratos
  aprobados, separación L0–L5, ffprobe solo en L4 y con archivos locales, publicación atómica, redacción
  del journal, protección SSRF y orden determinista.
- S3. No ejecutar `git add`, `git commit`, `git push`, `git reset`, `git clean` ni operaciones que
  modifiquen el historial. No borrar archivos preexistentes ni sobrescribir datos del usuario.
- S4. Cabeceras entre orígenes: el origen se define por «esquema, host normalizado y puerto efectivo».
  «No reenviar credenciales cuando cambia el origen.» Aplicar a «URLs de canales M3U», variantes HLS,
  media playlists, segmentos, `EXT-X-MAP`, redirecciones HTTP, recursos DASH, initialization y media
  segments, «cualquier otra solicitud secundaria». Al cambiar el origen: eliminar credenciales, cookies y
  cabeceras de autenticación; política explícita para cabeceras personalizadas; «no confiar en las
  cabeceras suministradas por el manifiesto remoto». Las pruebas deben comprobar «el resultado HTTP
  efectivo», no solo que se llame a una función de saneamiento.
- S5. Publicación y cancelación: una operación cancelada antes del punto de publicación «no debe publicar
  un artefacto final». Definir el punto de commit. Si la cancelación ocurre después del rename, «el
  resultado debe reflejar correctamente que la publicación fue confirmada». Sin estados ambiguos entre
  resultado, archivo final y journal. Pruebas deterministas sin sleeps arbitrarios.
- S6. `RandomHex`: ante fallo de `crypto/rand` «devolver un error explícito», sin cadena constante, sin
  colisiones silenciosas, sin `math/rand` como reemplazo de seguridad. Probar fuente con error, lectura
  incompleta e identificadores distintos.
- S7. Pruebas: cada defecto con regresión propia, comportamiento observable, caminos de error,
  deterministas. «No debilitar pruebas previas», «no eliminar pruebas existentes», no usar mocks como
  evidencia de avance multimedia.
- S8. Reauditoría crítica posterior con severidades CRÍTICO/ALTO/MEDIO/BAJO; corregir CRÍTICOS y ALTOS y
  los MEDIOS relacionados razonables; documentar los BAJOS restantes; sin ronda indefinida.
- S9. Segunda validación: `gofmt -l .`, `go vet ./...`, `go test ./... -count=1`, `go test -cover ./...`,
  `make test`, `make build`, `make lint`, `make cover`, `make race` si el entorno lo soporta; sin procesos
  ffprobe huérfanos; sin temporales; SHA-256 de `SPEC.md` verificado.
- S10. Documentar política de cabeceras, semántica de cancelación y comportamiento ante fallo de
  `crypto/rand`, pruebas añadidas, resultados y riesgos residuales. No presentar como resueltas las
  dependencias externas pendientes.
- S11. Benchmarks con entrada pequeña, mediana y grande, repeticiones razonables, registrando entorno,
  arquitectura, iteraciones, tiempo, memoria y allocations. No optimizar sin evidencia.
- S12. Informe final A–J con evidencia verificable; estado final entre los tres permitidos; no iniciar otra
  fase.

## Tasks

- T1 inspección inicial y registro de estado — inline — completado — S1, S2, S3
- T2 política de origen y saneamiento en transporte/validación — inline — completado — S4
- T3 regresiones de cabeceras cross-origin con dos orígenes locales — inline — completado — S4, S7
- T4 punto de commit y cancelación en publicación atómica — inline — completado — S5
- T5 regresiones deterministas de cancelación/reintento — inline — completado — S5, S7
- T6 `RandomHex` con error propagado y fuente inyectable — inline — completado — S6
- T7 riesgos relacionados (redirects, recursos secundarios, temporales, journal) — inline — completado — S4, S5
- T8 benchmarks ampliados y carrera si el entorno lo permite — inline — completado — S9, S11
- T9 reauditoría crítica, segunda validación y documentación — inline (re-auditoría del orquestador) — completado — S8, S9, S10, S12

## Log

L1 (2026-12-14, usuario): "ORDEN MAESTRA — CIERRE TÉCNICO DE FASE 3: CORRECCIÓN INTEGRAL DE DEFECTOS,
SEGURIDAD Y VALIDACIÓN FINAL". Autoriza una única intervención integral sobre los defectos del informe
consolidado: reenvío de cabeceras `#EXTHTTP` entre orígenes, publicación después de cancelar y `RandomHex`
constante ante fallo de `crypto/rand`; más riesgos relacionados, benchmarks ampliados, reauditoría crítica,
segunda validación y un informe A–J. Sin aprobaciones intermedias; sin fase nueva; sin auditoría
interminable.

L2 (2026-12-14): Inspección. `SPEC.md` sha256 `6da42f65…3790`; rama `master` sin commits (todo sin
trackear salvo `bin/` ignorado); Go 1.27.4 `android/arm64`; ffmpeg/ffprobe 9.0.2; ~8.3 GB libres.
Causa raíz del defecto 1: `validator` pasa `ch.HTTP` a **toda** petición secundaria (variante, media
playlist, segmentos, `EXT-X-MAP`, init y segmentos DASH) sin comparar origen, y `transport.CheckRedirect`
solo cuenta saltos: Go conserva cabeceras personalizadas y, en cambio de puerto, también las sensibles.
Causa raíz del defecto 2: `os.Rename` final no tiene comprobación de contexto tras la verificación; una
cancelación durante la relectura/validación igual publica. Causa raíz del defecto 3:
`RandomHex` devuelve la constante `"000000"` si `crypto/rand` falla.

L3 (2026-12-14): Correcciones. `urlutil.Origin`/`SameOrigin` normalizan esquema, host y puerto efectivo;
`validator` aplica `headersFor(ch, target)` en un único punto (`get`/`getSniff`/`getPrefix` y la medición
L5 directa); `transport.CheckRedirect` sanea cada salto a una allowlist mínima (`User-Agent`, `Accept`,
`Accept-Language`); la primera versión comparaba con el salto anterior y L6 corrigió el caso multi-salto
comparando con el origen inicial. `atomicfile.PublishContext` define
el rename exitoso como punto de commit: comprueba el contexto antes del temporal, tras escribir, tras
verificar y justo antes del rename; en cancelación elimina el temporal y devuelve el error de cancelación;
tras el rename no vuelve a consultar el contexto y reporta publicación confirmada. `atomicfile.RandomHex`
devuelve `(string, error)` y `RandomHexFrom` acepta un lector inyectable con `io.ReadFull`; `journal.New`
propaga el fallo al crear el identificador de corrida.

L4 (2026-12-14): Regresiones. `urlutil` (origen: mismo, puerto, esquema, host, IPv6, inválidas);
`transport` (redirect mismo origen conserva, cross-origin sanea, cambio de puerto sanea, allowlist);
`atomicfile` (cancelación antes de escribir, durante escritura, antes de validar, en la relectura,
inmediatamente antes del rename, concurrente, publicación previa a cancelar, reintento; invariantes de
temporal/archivo/resultado); `RandomHexFrom` (normal, error, lectura incompleta, n<=0, sin constante).
E2E de dos orígenes locales: variante, media playlist, segmento, `EXT-X-MAP` y recursos DASH cross-origin
no reciben credenciales, y un redirect cross-origin tampoco; los receptores registran las cabeceras
efectivamente recibidas.

L5 (2026-12-14): Reauditoría crítica y segunda validación. Ver informe final: `gofmt`, `go vet`,
`go test ./...`, `make lint`, `make test`, `make cover`, `make build` en verde; `go test -cover ./...`
registrado; `make race` bloqueado por `android/arm64` (no aprobado, no simulado). Benchmarks con entradas
pequeña/mediana/grande y repeticiones ampliadas. `SPEC.md` intacto. Deuda BAJA restante documentada; sin
nuevas rondas.

L6 (2026-12-14, evidencia final verificada tras reinicio del servidor):
- Reauditoría inline sobre el diff completo. Hallazgos: (ALTO, corregido) la primera versión saneaba cada
  salto comparando con el salto anterior; Go recopia las cabeceras de la petición inicial en cada salto, así
  que una cadena A→B→C podía reenviar `Authorization`/`Cookie`/cabeceras personalizadas a C aunque B y C
  compartieran origen. Se corrigió comparando cada destino con `via[0]` (origen inicial) y se añadió
  `TestRedirectMultiHopCrossOriginNeverResendsHeaders` (más `TestRedirectBackToInitialOriginPreservesHeaders`
  para no over-strip). (BAJO) en redirección cross-origin se conserva `User-Agent` (incluido uno
  personalizado) como cabecera estándar no credencial; documentado en `README` §19.3. Sin CRÍTICOS ni MEDIOS
  abiertos.
- Segunda validación: `gofmt -l .` vacío; `go vet ./...` limpio; `go test ./... -count=1` 21 paquetes `ok`
  (corrida final tras corregir el ALTO: `e2e` 28.2 s, `app` 7.4 s; la primera corrida había medido 73.9 s y
  10.3 s con el entorno frío); `go test -cover ./...` registrado; `make test`, `make cover`, `make lint`,
  `make build` en verde (binario `bin/iptvscan`, 10 811 847 B, ignorado); `make race` falla con
  `-race is not supported on android/arm64` (bloqueo honesto, no simulado).
- Cobertura: hls 93.7 %, dash 90.1 %, w3u 88.9 %, jobs 87.5 %, epg 86.3 %, m3u 85.5 %, xtream 84.0 %,
  classify 82.7 %, apperr 82.2 %, journal 81.1 %, config 81.4 %, cli 76.9 %, media 76.6 %, urlutil 76.4 %,
  transport 79.2 %, atomicfile 75.9 %, detect 75.5 %, contract 66.7 %, app 56.0 %, source 54.5 %.
- Benchmarks (`-benchmem -benchtime=1s -count=3`, mediana): parse large 90.0 ms/op (6.69 MB/s, 30 021
  allocs), verify large 84.2 ms/op (7.15 MB/s), parse/verify medium ~10.9 ms, small ~1.2 ms; parallel medium
  9.74 ms/op (11.91 MB/s). Varianza alta por swap; sin optimización (no hay evidencia que la justifique).
- Higiene: sin procesos `ffprobe`/`ffmpeg` huérfanos; sin `*.tmp`, `runs/` ni `ListaIPTV.m3u` en el árbol;
  `SPEC.md` sha256 `6da42f65…3790` intacto; rama `master` sin commits (todo sin trackear salvo `bin/`
  ignorado). Documentación actualizada: `README` §12/§14/§19.3 y `AGENTS.md` (reglas de cabeceras,
  publicación/cancelación, aleatoriedad).
- Estado final: `CORRECCIONES TÉCNICAS DE FASE 3 COMPLETADAS — VALIDACIÓN EXTERNA PENDIENTE`.
