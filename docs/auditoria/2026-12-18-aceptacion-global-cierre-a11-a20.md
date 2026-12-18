# Aceptación global — cierre A11/A20

Fecha: 2026-12-18. Repositorio: `/root/ScannerIPTV`, rama `main`, HEAD
`1090fd3c84abdc401b00ca0837896a154f26214f`. Informe nuevo; no sobrescribe informes anteriores.
Fase exclusivamente de cierre, validación y auditoría. No se inició ampliación arquitectónica, SQLite,
Health Monitor, EPG ampliada, API pública ni interfaz web. No se modificaron contratos ni umbrales. No se
borraron artefactos. No hubo commit ni push.

## 1. Resumen ejecutivo

- **A11: PASS** con evidencia real de 100.000 entradas parseadas y verificadas por el motor de producción,
  RSS medido sin OOM, tope global de `ffprobe` verificado con 8 llamadas reales y límite por host/cancelación
  cubierto por pruebas de `internal/jobs`.
- **A20: PARTIAL / pendiente de decisión del owner.** No existe defecto de producción demostrado; existe una
  limitación experimental residual en CA-04 (flag `D` y límite exacto de 1 ms) que ya fue investigada sin
  nueva vía legítima. El criterio no se cierra unilateralmente.
- **Aceptación global propuesta: APROBADO CON OBSERVACIONES**, condicionada a la decisión explícita del
  owner sobre A20 y al cierre formal de los criterios de descubrimiento A-D2…A-D5. **No** se recomienda
  iniciar la ampliación arquitectónica sin esa decisión.

## 2. A11 — Evidencia real de carga grande

### 2.1 Requisito exacto

`docs/fase-0/06-plan-pruebas-y-riesgos.md` §R9: «100k entradas: parseo por streaming, RSS < presupuesto
configurado, sin OOM»; cola con límite N tareas y M por host; tope global `jobs.media_procs`; worker que
espera `ffprobe` no mantiene conexión HTTP abierta si puede evitarlo. `docs/fase-0/05-trazabilidad.md`
asigna A11 a R9 con «Benchmark con fixture grande y RSS medido». `README.md` §15 mantiene A11 abierto
por falta de medición real.

No hay un número de RSS configurado como presupuesto en la documentación; se mide RSS observado y se
comprueba ausencia de OOM frente a 2,3 GiB disponibles.

### 2.2 Entorno y estimación previa

Antes de generar datos: `/` con 3,0 GiB libres (99 % uso), RAM 7,3 GiB con 2,3 GiB disponibles, swap 8 GiB
(2,7 GiB usado), 8 CPUs. Estimación: 100.000 entradas × ~126 bytes ≈ 13 MB; lecturas y verificaciones en
memoria del orden de cientos de MB. No se usó swap deliberadamente; no se llenó almacenamiento.

### 2.3 Fixture y arnés

Fixture local autorizado: `/tmp/scanneriptv-a11/large100k.m3u`, 12.594.458 bytes, 200.001 líneas,
SHA-256 `15a32d611872fe357900940490ab40c57699b2f3f24ad663087a574b19377709`. Se generó con Python, sin
descargas. El arnés se inyectó con `go test -overlay` en `internal/m3u` y `internal/media`; no escribió
dentro del repositorio. Usó `m3u.Parse`, `m3u.Verify` y `media.NewProber` reales. No se usaron mocks.

### 2.4 Resultados observados

| Métrica | Valor |
|---|---:|
| Entradas generadas / parseadas / verificadas | 100000 / 100000 / 100000 |
| Bytes del fixture | 12.594.458 |
| Parseo | 1.201 ms |
| Verificación independiente | 754 ms |
| RSS antes / después | 19.112 KB / 260.960 KB |
| Delta RSS | 241.848 KB (~236 MiB) |
| HeapAlloc / Sys | 143.249.696 B / 297.212.232 B |
| GC | 9 ciclos |
| CPU | 94 ticks usuario + 204 ticks sistema |
| Entradas omitidas / errores de parseo | 0 / 0 |
| OOM | no |
| `ffprobe` concurrentes observados (MaxProcs=2, 8 llamadas) | 2 (nunca 3+), 0 errores |
| `TestPerHostLimit`, `TestStallWatchdogCancels`, `TestCancelStopsEverything` | PASS |

Interpretación: el parseo y la verificación de 100k entradas terminan en ~2 s acumulados con un pico RSS de
~255 MiB, muy por debajo de la memoria disponible. El semáforo global de `ffprobe` acotó la concurrencia a
2 procesos reales con 8 llamadas simultáneas. La cola por host y la cancelación están cubiertas por las
pruebas de `internal/jobs`. No se ejecutó L4/L5 sobre las 100k URLs: R9 exige parseo por streaming y
consumo controlado, no la validación multimedia de cada entrada; forzarla requeriría horas de `ffprobe` y
no añadiría evidencia al criterio.

**Estado A11: PASS.** Riesgo residual: no existe un techo numérico de RSS documentado contra el cual
comparar la medición; se reporta el valor observado y la ausencia de OOM.

## 3. A20 — Evidencia pendiente y decisión

### 3.1 Criterio literal

`docs/fase-0/05-trazabilidad.md`: A20 «Sin defectos ocultos ni capacidades sin evidencia», verificación R2
«Auditoría GGA + revisión final». `README.md` §15 lo mantiene abierto y ya no lo atribuye a DEF-04.

### 3.2 Evidencia disponible

- DEF-01, DEF-02, DEF-04 y DEF-06 corregidos y verificados; DEF-05 parcial por A11/A20; DEF-03 aprobado en
  su núcleo técnico con CA-04 `PARTIAL JUSTIFICADO`.
- N1–N4 ratificados por verificación focalizada; sin regresión en D5, L5, SSRF, D6 ni productores.
- CA-01 y CA-08 PASS con evidencia experimental nueva; CA-04 tiene 24 mediciones reales por pista y
  11 subcasos unitarios PASS.
- No se encontró nueva vía legítima para flag `D` real: TS H.264 B-frames, TS MPEG-2 corrupto con/sin
  `+discardcorrupt`, MP4 con edit list y TS con PTS limpiado dieron 0 paquetes `D`; `-discard` no existe
  en el CLI probado. En el TS de 1000 fps las diferencias ±1/±2 ms desaparecieron tras el ordenamiento
  de timestamps que hace producción. No se fabricó JSON ni se alteró el algoritmo.

### 3.3 Evaluación

A20 no exige textualmente una reproducción multimedia del flag `D`; exige que no existan defectos ocultos
ni capacidades sin evidencia. La limitación CA-04 es de **evidencia experimental**, no un defecto de
producción demostrado, y cuenta con respaldo contractual (11 subcasos PASS). No se alteró la
clasificación para forzar un resultado.

**Estado A20: PARTIAL / pendiente de decisión del owner.** No se cierra unilateralmente. El owner puede:
(a) aceptar explícitamente la limitación CA-04 como excepción documentada y cerrar A20, o
(b) mantenerlo abierto hasta que aparezca un fixture multimedia real apropiado o una regresión.

Riesgo residual si se acepta: el comportamiento de flag `D` y del límite exacto de 1 ms seguirá respaldado
solo por pruebas unitarias de producción, no por ffprobe real.

## 4. Tabla de aceptación global

Leyenda: PASS, PARTIAL, BLOCKED, NOT TESTED. A16/A17 están retirados por enmienda de `SPEC.md` §22.2.

| ID | Requisito verificable | Evidencia concreta | Comando / procedimiento | Observado | Estado | Riesgo residual | Referencia |
|---|---|---|---|---|---|---|---|
| A1 | Ejecución local Termux | `go version`, `make build`, suite | `go version; make build` | Go 1.27.4 android/arm64, build OK | PASS | `-race` local bloqueado | README §15, §19.1 |
| A2 | Detección por contenido | pruebas de `internal/detect` | `go test ./internal/detect -count=1` | PASS | PASS | — | README §15 |
| A3 | M3U/M3U8/HLS | `internal/m3u`, `internal/adapters/hls`, e2e | `go test ./internal/m3u ./internal/adapters/hls ./internal/e2e -count=1` | PASS | PASS | — | README §15 |
| A4 | W3U no soportado con motivo | `internal/adapters/w3u` | `go test ./internal/adapters/w3u -count=1` | PASS | PASS | — | README §15, AGENTS |
| A5 | HTTP/S y Xtream | `internal/source`, `adapters/xtream`, e2e local | `go test ./internal/source ./internal/adapters/xtream ./internal/e2e -count=1` | PASS | PASS | portales externos a cargo del operador | README §15 |
| A6 | Lista/HLS/DASH/TS/XMLTV | `TestDetect*`, `TestInspectDASH…` | `go test ./internal/detect ./internal/app -count=1` | PASS | PASS | — | README §15 |
| A7 | Metadatos sin romper reproducción | `TestMetadataWarnings*`, `TestFlowG…` | `go test ./internal/classify ./internal/e2e -count=1` | PASS | PASS | — | README §15 |
| A8 | Validación multimedia real L5 | `AdvanceReader`, e2e HLS/fMP4/DASH, informe real 2026-12-15 | `go test ./internal/media ./internal/e2e -count=1` | PASS + corrida real documentada | PASS | liveness variable | SPEC §22, README §15 |
| A9 | Fallos temporales/permanentes | `TestGetStatusClassification`, `TestPlaySegmentRetryRecovered` | `go test ./internal/transport ./internal/app -count=1` | PASS | PASS | — | README §15 |
| A10 | Reintentos y límites seguros | retry, SSRF, redirect, timeouts | `go test ./internal/transport -count=1` | PASS | PASS | — | README §15, AGENTS |
| A11 | Listas grandes, consumo controlado | 100k parse/verify, RSS 260.960 KB, probe concurrency 2/2, jobs | arneses A11 + `go test ./internal/jobs -count=1` | PASS, sin OOM | PASS | sin techo RSS numérico documentado | R9, README §15 |
| A12 | M3U UTF-8 atómico | `TestPublish*`, `TestVerifyRejectsBadArtifacts` | `go test ./internal/atomicfile ./internal/m3u -count=1` | PASS | PASS | — | README §15 |
| A13 | M3U8 equivalente, sin otros formatos | `TestOutputContractFixtureRoundTrip` | `go test ./internal/m3u -count=1` | PASS | PASS | — | README §15 |
| A14 | XMLTV auxiliar separado | `internal/epg`, `TestFlowG…` | `go test ./internal/epg ./internal/e2e -count=1` | PASS | PASS | alcance normativo actual | README §15, AGENTS |
| A15 | Solo canales validados exportados | `TestD5ExportMatrix`, `TestRun*` | `go test ./internal/e2e ./internal/app -count=1` | PASS | PASS | — | D5, README §15 |
| A16 | Compatibilidad reproductor externo | retirado por enmienda | — | no criterio | NOT TESTED | no aplica | SPEC §22.2 |
| A17 | Reproducción real externa | retirado por enmienda | — | no criterio | NOT TESTED | no aplica | SPEC §22.2 |
| A18 | Pruebas documentadas | suite completa, vet, informes | `CGO_ENABLED=0 go test ./... -count=1; go vet ./...` | 22 pkgs ok, vet limpio | PASS | `-race` solo CI Linux | README §15, §19.1 |
| A19 | Sin dependencia externa de reproductor | `go.mod` | `cat go.mod` | solo x/net, x/text | PASS | — | README §15 |
| A20 | Sin defectos/criterios sin evidencia | informe independiente + ratificación + CA | revisión documental | limitación CA-04 justificada | PARTIAL | decisión del owner | trazabilidad R2 |
| A-D1 | Descubrimiento real | informe 2026-12-15, 2 proveedores | `docs/operatividad/2026-12-15-…md` | 24 consultas reales | PASS | liveness variable | SPEC §22.2 |
| A-D2 | Expansión acotada | cotas y descartes tipados en `internal/discovery` | `go test ./internal/discovery -count=1` | implementado; cierre formal sin marcar | PARTIAL | falta formalización | SPEC §22.2 |
| A-D3 | H1–H9 registrados | motivos y estados en `internal/discovery` | inspección + pruebas | implementado; cierre formal sin marcar | PARTIAL | falta formalización | SPEC §22.2 |
| A-D4 | Política de acceso | módulos de política y pruebas locales | `go test ./internal/discovery -count=1` | implementado; sin corrida real nueva | PARTIAL | no re-ejecutado | SPEC §22.2 |
| A-D5 | Procedencia redactada | `discardByLimit`, ingest, pruebas | `go test ./internal/discovery -count=1` | implementado; cierre formal sin marcar | PARTIAL | falta formalización | SPEC §22.2 |
| A-D6 | Solo L5 bajo D5 | `TestD5ExportMatrix`, corrida real | `go test ./internal/e2e -run TestD5ExportMatrix` | observado en corrida real | PASS | observado, no garantía universal | SPEC §22.2 |
| A-D7 | Extracción real | informe 2026-12-15, 2291 canales | informe operativo | PASS | PASS | — | SPEC §22.2 |
| A-D8 | Validación multimedia real | `advance.ok` sobre fuentes descubiertas | informe operativo + `go test ./internal/media` | PASS | PASS | liveness variable | SPEC §22.2 |
| A-D9 | Responsabilidad del usuario | `internal/cli/notice.go`, README, sin gate de derechos | inspección + CLI help | PASS | PASS | — | SPEC §22.2, AGENTS |

Coberturas transversales exigidas: descubrimiento y proveedores (A-D1/A-D2), rastreo/extracción
(A-D7), parsing y clasificación (A2/A3/A6), transporte y SSRF (A5/A10), L0–L5 (A8), multimedia real
(A8/A-D8), clasificación y D5 (A15/A-D6), D6 (A10/A20), M3U (A12/A13), XMLTV en alcance actual (A14),
persistencia y trazabilidad (A12/A-D5), resiliencia (A9/A10), reproducibilidad (A18), CLI (A1/A5/A19),
seguridad y autonomía local (A1/A10/A19). XMLTV no se amplía; W3U sigue sin soporte (A4).

## 5. Matriz de pruebas ejecutadas en esta fase

| Prueba / verificación | Comando | Resultado |
|---|---|---|
| A11 parseo/verificación 100k | `go test -overlay=/tmp/scanneriptv-a11/overlay.json ./internal/m3u -run TestA11RealLoad -count=1 -v` | PASS |
| A11 tope global ffprobe | `go test -overlay=/tmp/scanneriptv-a11/overlay_media.json ./internal/media -run TestA11GlobalProbeLimit -count=1 -v` | PASS, máximo 2/2 |
| Cola por host y cancelación | `go test ./internal/jobs -run 'TestPerHostLimit|TestStallWatchdogCancels|TestCancelStopsEverything' -count=1 -v` | PASS |
| Integridad de producción | `sha256sum -c /tmp/scanneriptv-doc-baseline.sha256` | todos OK |
| Formato y diff | `gofmt -l .`; `git diff --check` | vacíos |

No se repitieron CA-01, la matriz CA-04 ni CA-08. No se ejecutó la suite completa porque los cambios son
exclusivamente documentales y la evidencia de código ya está registrada en informes anteriores.

## 6. Comandos reproducibles

```text
# Fixture A11
python3 - <<'PY'
n=100000
with open('large100k.m3u','w') as f:
    f.write('#EXTM3U\n')
    for i in range(n):
        f.write(f'#EXTINF:-1 tvg-id="c{i}" tvg-name="Canal {i}" group-title="G{i%20}",Canal {i}\n')
        f.write(f'http://127.0.0.1:1/stream/{i}.ts?token={i}\n')
PY
sha256sum large100k.m3u

# Arnés de parseo real (sin escribir en el repo)
cd /root/ScannerIPTV
A11_FILE=/tmp/scanneriptv-a11/large100k.m3u \
A11_OUT=/tmp/scanneriptv-a11/a11_result.json \
A11_SHA256=15a32d611872fe357900940490ab40c57699b2f3f24ad663087a574b19377709 \
CGO_ENABLED=0 go test -overlay=/tmp/scanneriptv-a11/overlay.json \
  ./internal/m3u -run TestA11RealLoad -count=1 -v

# Tope global de ffprobe
A11_CONCURRENCY_DIR=/tmp/scanneriptv-a11/concurrency \
A11_FILE=/tmp/scanneriptv-a11/probe_limit.ts \
A11_PROBE_OUT=/tmp/scanneriptv-a11/probe_limit_result.json \
A11_WRAPPER=/tmp/scanneriptv-a11/probe_counter.sh \
A11_FFPROBE_REAL=$(command -v ffprobe) \
CGO_ENABLED=0 go test -overlay=/tmp/scanneriptv-a11/overlay_media.json \
  ./internal/media -run TestA11GlobalProbeLimit -count=1 -v

CGO_ENABLED=0 go test ./internal/jobs -run 'TestPerHostLimit|TestStallWatchdogCancels|TestCancelStopsEverything' -count=1 -v
git diff --check; gofmt -l .; sha256sum -c /tmp/scanneriptv-doc-baseline.sha256
```

## 7. Resultados y artefactos

Manifiesto: `/tmp/scanneriptv-a11/manifest.json` (hashes, tamaños y resultados). Artefactos principales:

| Artefacto | SHA-256 | Bytes |
|---|---|---:|
| `large100k.m3u` | `15a32d611872fe357900940490ab40c57699b2f3f24ad663087a574b19377709` | 12594458 |
| `probe_limit.ts` | `16fe47ce9fc4abb4ed9c9a78d28888ff7d75761b0f21f2e075a50c1a94c80903` | 11656 |
| `a11_result.json` | `f553b199dbb4d5d915e2a36217ff26eb65dccbf2de1346d1e9ed21e020988fc3` | 561 |
| `probe_limit_result.json` | `5ab1f60037d647495829747688e612b4094c1365481b947359b6a5939f8d7427` | 147 |
| `manifest.json` | ver manifiesto | — |

Ningún artefacto experimental existente fue eliminado. El repositorio solo recibe este informe.

## 8. Riesgos residuales

- A20 depende de decisión del owner sobre la excepción CA-04; no se cerró unilateralmente.
- A-D2…A-D5 están implementados y probados localmente, pero siguen sin marca formal de cierre en SPEC/README.
- No hay techo RSS numérico documentado para A11; se reporta consumo observado.
- `-race` local no disponible en `android/arm64`; CI Linux es la evidencia externa.
- La liveness de fuentes públicas varía entre corridas; las evidencias reales son observaciones fechadas.

## 9. Hallazgos que requieren decisión del owner

1. **A20:** aceptar o no la excepción documentada por la limitación experimental CA-04. Sin decisión,
   permanece abierto.
2. **A-D2…A-D5:** formalizar o no su cierre con la evidencia de cotas/procedencia ya implementada.
3. **A11:** confirmar que el consumo observado (~255 MiB pico en 100k entradas) satisface la intención de
   «RSS bajo presupuesto» pese a no existir un número normado.

No se proponen cambios de código ni de contrato para estos puntos.

## 10. Estado propuesto de aceptación global

**APROBADO CON OBSERVACIONES.** A11 queda PASS con evidencia reproducible. A20 queda PARTIAL pendiente de
decisión del owner. DEF-01…DEF-06, N1–N4, CA-01 y CA-08 conservan los estados ratificados; CA-04 es
`PARTIAL JUSTIFICADO`. La aceptación plena no se declara unilateralmente.

## 11. Recomendación sobre ampliación arquitectónica

El núcleo técnico del producto está listo: validación L0–L5, D5/D6, SSRF, atomicidad, descubrimiento real,
exportación y ahora carga grande están verificados con evidencia reproducible. **No** recomiendo iniciar
SQLite, Health Monitor, ampliación de EPG ni ninguna otra evolución arquitectónica hasta que el owner
decida explícitamente sobre A20 (y formalice A-D2…A-D5). Esta recomendación no autoriza por sí sola ninguna
fase posterior.

No se modificaron código de producción, contratos ni umbrales; `sha256sum -c` sobre los archivos de
producción dio OK. `git diff --check` y `gofmt -l .` sin salida. Se detiene y espera revisión del owner y
auditoría independiente.
