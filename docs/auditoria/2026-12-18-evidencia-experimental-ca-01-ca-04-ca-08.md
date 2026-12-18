# Evidencia experimental nueva — CA-01, CA-04 y CA-08

Fecha: 2026-12-18. Repositorio: `/root/ScannerIPTV`, HEAD `1090fd3c84abdc401b00ca0837896a154f26214f`.
Este informe es nuevo; no sobrescribe informes anteriores. No se hicieron cambios en código, contrato,
umbrales de producción ni documentación preexistente. No hubo commit ni push.

**Advertencia de alcance.** Los fixtures originales de la revisión técnica (`corrupt.ts`, `midgop.ts`,
`concat_dup_corrupt.ts`, `mild_video.ts`, `mild_audio.ts`, seed 4 de `fuzz.py`) no están disponibles. Todo
lo aquí reportado es **evidencia experimental nueva**, generada con nuevos nombres y comandos
reproducibles. No se afirma que reproduzca exactamente los fixtures históricos ni sus valores.

## 1. Estado inicial del repositorio

`git status --short` al inicio: 18 archivos modificados y 7 rutas no rastreadas (informes de auditoría,
propuesta/revisión DEF-03, documento ODD). Se preservaron todos. Al final el estado es el mismo, más este
informe. No se ejecutaron `reset`, `clean`, checkout destructivo ni servicios externos.

## 2. Presupuesto y entorno

| Parámetro | Valor |
|---|---|
| `uname -a` | `Linux localhost 6.17.0-PRoot-Distro #1 SMP PREEMPT_DYNAMIC Fri, 10 Oct 2025 00:00:00 +0000 aarch64 aarch64 aarch64 GNU/Linux` |
| `uname -m` | `aarch64` |
| `go version` | `go version go1.27.4 android/arm64` |
| `ffmpeg` | 9.0.2 (Termux, configuración completa en la salida local) |
| `ffprobe` | 9.0.2 (Termux) |
| `df -h /` | 225 G totales, 3,2 G libres, uso 99 % |
| `free -h` | 7,3 GiB total, 137 MiB libre, 2,2 GiB disponible, swap 8 GiB (3,4 GiB usado) |
| `nproc` | 8 |

Con 3,2 GiB libres y fixtures de 44–328 KB, la ejecución fue segura. Todas las corridas de ffprobe
fueron secuenciales; nunca más de una instancia a la vez. No se usó swap deliberadamente.

## 3. Aislamiento y harness

Directorio aislado: `/tmp/scanneriptv-ca-experiments/` con subdirectorios `ca01/`, `ca04/`, `ca08/` y
`harness/`. No se tocó `/tmp/opencode`.

El harness se inyectó con `go test -overlay`, sin escribir dentro del repositorio:

- `harness/ca_experiment_test.go` (paquete `app`) usa `media.NewProber` real, un decorador que solo
  registra el `ProbeResult`, y `v.validate` real. Llama a `evaluateTrackDecode` de producción para el
  veredicto de métrica. Un envoltorio `ffprobe_capture.sh` ejecuta ffprobe real y conserva stdout/stderr.
- `harness/ca_writer_test.go` (paquete `media`) alimenta el `boundedWriter` de producción con los bytes
  reales de stderr capturados.
- `harness/mutate_ts.py` y `harness/mutate_mv.py` generan mutaciones deterministas de TS.

No se reimplementó el algoritmo de métrica: se invocó el código de producción. El conteo de paquetes con
flag `D` en el arnés es solo informativo y explícitamente separado del cálculo.

Invocación L4 exacta (idéntica a `internal/media/probe.go`):

```text
ffprobe -v error -protocol_whitelist file -print_format json -err_detect explode \
  -show_streams -show_packets -show_frames \
  -show_entries 'stream=index,codec_type,codec_name:packet=stream_index,pts_time,flags:frame=stream_index,pts_time,best_effort_timestamp_time' \
  -read_intervals '%+#N' -i <fixture>
```

## 4. Procedimiento, hashes y tamaños

| Fixture experimental | Generación | SHA-256 | Bytes |
|---|---|---|---|
| CA-01 severo | `ffmpeg … duration=18 … -c:v mpeg2video -g 20 -b:v 300k -c:a mp2 -b:a 64k -f mpegts base_long.ts` + `mutate_ts.py full_both_ff base_long.ts full_both_ff_k2.ts 256 2` | `643176dd2c27f6665b567a3bc6b5e34d130c66ea2b696176a8a8ceb4141eb0c4` | 328248 |
| CA-04 midgop | `ffmpeg … libx264 -g 50 -keyint_min 50 -sc_threshold 0 -f mpegts midgop_src.ts` + `mutate_ts.py drop … 256 40` | `cde4ca95c44a49bda1849be061f32dcb3f27c93991295d24b0f45905aa6bb16e` | 44744 |
| CA-04 PTS duplicados | `cat base_mpeg2.ts base_mpeg2.ts > dup_concat.ts` + `mutate_ts.py full … 256 100` | `6bc7eae58a4ec9f4829d2250103c1f89a8aa8f07ff279200e4233eaf396879cb` | 218456 |
| CA-04 multiplicidad (suplementario) | `cat base_short.ts ×4 > dup_short_concat.ts` + `mutate_ts.py full … 256 40` | `1a61e189dac6b777870c830f959766f323bff47c0c5f4155a049af501982c707` | 80464 |
| CA-04 error vídeo | `ffmpeg … libx264 … base_h264.ts` + `mutate_ts.py full … 256 100` | `628122ebb73b03457091622ee18391fbe776d13464e379a87a9706396feb7bbd` | 148708 |
| CA-04 error audio | `cp base_mpeg2.ts` + `mutate_ts.py mild … 257 74,103,136` | `4e9ac3ce41c9a8b6b3d081d9d5eaf8cd10ce58ec91d0758d68342da73b390da4` | 109228 |
| CA-08 falso negativo | `ffmpeg … mpeg2video -g 200 -b:v 40k -f mpegts mp2_low_40k.ts` + `mutate_mv.py … repro_05.ts 5` | `2046cc665d900ec42af630afd1c6cbabed62d93edb4d5ccce07347e161fd02a9` | (ver manifiesto) |
| CA-08 control positivo | `mutate_mv.py … repro_02.ts 2` | `4709b8473a83c9547c24ae70357daa77a73c05aba47a09eb03f0d2a9ac99ab14` | (ver manifiesto) |

El manifiesto completo con hashes de todos los artefactos de evidencia (JSON de ffprobe, stderr y
resultados del validador) está en `/tmp/scanneriptv-ca-experiments/manifest.json`.

## 5. CA-01 — stderr real superior a 4 KiB

Se generaron 11 variantes antes de obtener la condición: `severe k=4/3/2` (stderr 71/217/133 bytes),
`full k=2/1` (842/0), `full_both k=3/2` (1686/1889), `long_full k=4/3/2` (2532/2310/3977),
`severe_22_k2` (3977) y `full_both_ff_k2` (**4301**). No se fabricó texto de stderr: los mensajes
`[mpeg2video] ac-tex damaged …` y `Last message repeated 6 times` salen del decodificador real.

Resultado de la corrida final sobre `full_both_ff_k2.ts`, N=200:

| Métrica | Valor |
|---|---|
| Bytes reales de stderr | 4301 |
| Bytes retenidos por `boundedWriter` de stderr | 4096 (límite `4 << 10`) |
| `Write` sobre stderr | devuelve 4301, `nil`; **sin short write** |
| `ProbeResult.OutputTruncated` | `false` (stdout, no stderr) |
| `probe.failed` | ausente |
| Métrica por pista | vídeo `U=73/F=1/E=72`, audio `U=127/F=4/E=123` |
| `evaluateTrackDecode` | `high` |
| Estado final de validación | `indeterminate`, sin `functional` |
| Evidencia L4 | `probe.ok` ausente; `probe.decode_errors_high` presente |

El writer de stderr marca internamente `truncated=true` porque descarta el exceso; ese flag **no** es
`ProbeResult.OutputTruncated`, que quedó falso. La precedencia y la clasificación contractuales no
cambiaron. **Estado experimental: PASS** (evidencia nueva; no equivale a `corrupt.ts` histórico).

## 6. CA-04 — Matriz completa de sensibilidad

24 ejecuciones secuenciales con N=10/20/50/100/150/200. Se muestran `U/F/E` por pista y el resultado de
`evaluateTrackDecode` (`none`, `low`, `high`); `insufficient` no aparece porque ninguna pista con
`F>0` quedó con `U<10` y `E>0` en esta muestra. `play.track_unobserved` se lista en advertencias cuando
`F=0`. Los archivos `matrix_<fixture>_N<N>.json` contienen suficiencia, `d_flags`, evidencia y estado.

| Fixture | N | Vídeo U/F/E | Audio U/F/E | Outcome | Advertencia | Estado |
|---|---:|---:|---:|---|---|---|
| midgop | 10 | 10/0/10 | — | none | `play.track_unobserved` | indeterminate |
| midgop | 20 | 20/0/20 | — | none | `play.track_unobserved` | indeterminate |
| midgop | 50 | 46/10/36 | — | high | — | indeterminate |
| midgop | 100 | 46/10/36 | — | high | — | indeterminate |
| midgop | 150 | 46/10/36 | — | high | — | indeterminate |
| midgop | 200 | 46/10/36 | — | high | — | indeterminate |
| dup PTS | 10 | 3/3/0 | 7/7/0 | none | — | unstable |
| dup PTS | 20 | 5/5/0 | 15/15/0 | none | — | unstable |
| dup PTS | 50 | 10/10/0 | 40/40/0 | none | — | unstable |
| dup PTS | 100 | 21/21/0 | 79/79/0 | none | — | unstable |
| dup PTS | 150 | 30/30/0 | 120/120/0 | none | — | unstable |
| dup PTS | 200 | 39/38/1 | 161/161/0 | low | — | unstable (L5 no alcanzado, N1) |
| error vídeo | 10 | 1/1/0 | 9/9/0 | none | — | functional |
| error vídeo | 20 | 5/5/0 | 15/15/0 | none | — | functional |
| error vídeo | 50 | 8/8/0 | 42/42/0 | none | — | functional |
| error vídeo | 100 | 19/19/0 | 81/81/0 | none | — | functional |
| error vídeo | 150 | 25/24/1 | 125/125/0 | low | `play.decode_errors_low` | functional_with_warnings |
| error vídeo | 200 | 36/35/1 | 164/164/0 | low | `play.decode_errors_low` | functional_with_warnings |
| error audio | 10 | 3/3/0 | 7/7/0 | none | — | functional |
| error audio | 20 | 5/5/0 | 15/15/0 | none | — | functional |
| error audio | 50 | 10/10/0 | 40/38/2 | low | `play.decode_errors_low` | functional_with_warnings |
| error audio | 100 | 21/21/0 | 79/76/3 | low | `play.decode_errors_low` | functional_with_warnings |
| error audio | 150 | 32/32/0 | 118/115/3 | low | `play.decode_errors_low` | functional_with_warnings |
| error audio | 200 | 39/39/0 | 161/158/3 | low | `play.decode_errors_low` | functional_with_warnings |

### Análisis de sensibilidad

- **Dependientes de N:** el error de vídeo mutado solo aparece a partir de N=150; el error de audio
  aparece a partir de N=50; el defecto del tramo duplicado solo se observa a N=200.
- **Estables:** midgop con `F=0` en N=10/20 y `high` en N≥50; error de audio `low` en N≥50.
- **Insuficientes / no evaluables:** N=10/20 con `U<10` y `E=0` no producen veredicto por ratio sin
  contaminar otras pistas. N=10/20 de midgop tienen `F=0`, por lo que reciben `play.track_unobserved`
  y no un ratio.
- **Falsos negativos observados en la muestra:** los fixtures de error de vídeo y PTS duplicados dan
  `E=0` en N bajos pese a las mutaciones aplicadas; `E=0` significa solo "sin déficits observados en
  la muestra", no ausencia total de error.
- **Multiplicidad:** el fixture suplementario `dup_short_full.ts` tiene 28 PTS duplicados en vídeo y
  120 en audio dentro de la ventana N=200. La métrica de producción produjo vídeo `U=38/F=36/E=2`,
 clasificado como `high`; un enfoque de pertenencia a conjunto habría dado `E=0`.
- **Flag D y tolerancia 1 ms:** ningún fixture real produjo paquetes con flag `D` (`d_flags` vacío en
  las 24 filas). El tratamiento de `D` y la tolerancia quedan cubiertos por las pruebas unitarias de
  producción `TestParseTrackDecodeMultiplicityReorderSurplusAndD` y por el código de
  `removeFramesForD`/`countMissingFrames`, no por un fixture nuevo.
- **Sin dilución entre pistas:** el audio limpio no redujo el `E` del vídeo en `midgop`, y el vídeo
  limpio no redujo el `E` del audio en `error audio`.
- **Precedencia:** `high > low > none` se observó dentro de la misma corrida (p. ej., N=200 dup).

**Estado experimental: PARTIAL.** Se demostró sensibilidad, multiplicidad, separación por pista,
muestra mínima y precedencia con medios reales; el flag `D` y la tolerancia no fueron ejercitados por
fixtures nuevos, sino por pruebas unitarias existentes. No se afirma equivalencia con los fixtures
históricos.

## 7. CA-08 — Falso negativo MP2 con `-err_detect explode`

Se generaron tres MP2 reales con bitrates 40k/20k/10k: ninguno produjo el warning (`stderr=0`, `E=0`).
Se probaron 16 mutaciones de un byte sobre PES de vídeo del clip 40k. El **variant 05** reprodujo el
caso:

- Generación: `python3 mutate_mv.py mp2_low_40k.ts repro_05.ts 5` (paquete TS 41, byte 50, XOR `0xff`).
- SHA-256: `2046cc665d900ec42af630afd1c6cbabed62d93edb4d5ccce07347e161fd02a9`.
- `stderr` completo (60 bytes): `[mpeg2video @ 0x…] Warning MVs not available`.
- Métrica: vídeo `U=40/F=40/E=0`; `outcome=none`; sin advertencia por ratio; estado `functional`.
- Repetido 3 veces: 3/3 con el mismo `stderr`, `E=0` y estado `functional`.

Control positivo (`repro_02.ts`, mutación análoga en otro byte):

- SHA-256: `4709b8473a83c9547c24ae70357daa77a73c05aba47a09eb03f0d2a9ac99ab14`.
- `stderr`: `[mpeg2video @ 0x…] ac-tex damaged at 1 3`.
- Métrica: vídeo `U=40/F=39/E=1`; `outcome=low`; `play.decode_errors_low`;
  estado `functional_with_warnings`.

Comparación: con el mismo códec y herramienta, una mutación produce un déficit observable y otra
produce un warning de decodificación sin déficit de frames. Esto confirma la limitación documentada de
`-err_detect explode`: `E=0` no demuestra ausencia total de errores. El warning textual **no** se usó
para inventar errores ni para cambiar la clasificación.

**Estado experimental: PASS** (falso negativo demostrado con fixture nuevo; no es el seed 4 histórico).

## 8. Evidencia histórica frente a evidencia nueva

| Caso | Histórico (revisión técnica) | Nuevo (este experimento) |
|---|---|---|
| CA-01 | `corrupt.ts`, stderr 4532 B, `E/U=7/8` | `full_both_ff_k2.ts`, stderr 4301 B, `E/U=72/73`, mismo efecto de límite |
| CA-04 | `midgop.ts` N=100 `U=19/E=9`; `concat_dup_corrupt.ts` `U=36/F=27/E=9`; `mild_video` `E=1/U=200`; `mild_audio` `E=2/U=200` | valores de la matriz anterior; severidad y denominadores distintos |
| CA-08 | seed 4 sobre `valid2.ts`: warning MVs, `E=0`, `U=49` | `repro_05.ts`: warning MVs, `E=0`, `U=40`, 3/3 repetible |

No se afirma equivalencia byte a byte ni de resultados históricos.

## 9. Pruebas de integración

```text
CGO_ENABLED=0 go test ./internal/media -count=1    -> ok
CGO_ENABLED=0 go test ./internal/app -count=1      -> ok
CGO_ENABLED=0 go test ./internal/transport -count=1-> ok
CGO_ENABLED=0 go test ./... -count=1               -> 22 paquetes ok, 1 sin pruebas, 0 FAIL
CGO_ENABLED=0 go vet ./...                         -> exit 0
gofmt -l .                                         -> vacío
git diff --check                                   -> vacío
```

Las regresiones cubiertas por la suite incluyen D5, L5, SSRF/cross-origin, D6, atomicidad, los cuatro
productores, N1 y N2, y la configuración de decode metrics. No se modificó ninguno de esos sistemas.

## 10. Riesgos y limitaciones

- Los fixtures originales siguen sin recuperarse; la aprobación de CA debe basarse en evidencia nueva o
  en una decisión explícita del owner.
- Ningún fixture real produjo paquetes con flag `D`; ese requisito descansa en pruebas unitarias.
- La mutación de PTS duplicados con cat produce un salto de timeline que el validador clasifica
  `unstable`; para CA-04 se usó solo la métrica L4, no el veredicto L5 de ese fixture.
- La sensibilidad observada depende del códec, del patrón de mutación y de ffprobe 9.0.2; no se
  generaliza a otros contenidos.
- `df -h /` mostraba 99 % de uso; se generaron menos de 2 MB de fixtures y se usó un solo proceso de
  ffprobe por vez.

## 11. Estado individual

| CA | Estado | Justificación |
|---|---|---|
| CA-01 | **PASS** (evidencia nueva) | stderr real 4301 B, captura acotada a 4096 B, sin short write ni `probe.failed`, `OutputTruncated=false`, métrica alta y estado `indeterminate`. |
| CA-04 | **PARTIAL** | 24 mediciones reales por pista, N-dependencia, multiplicidad de PTS, insuficiencia y precedencia demostradas; flag `D` y tolerancia cubiertos solo por pruebas unitarias. |
| CA-08 | **PASS** (evidencia nueva) | MP2 real con `Warning MVs not available`, `E=0` y estado `functional`, 3/3 repetible; control positivo con `E=1` y advertencia baja. |

Ningún estado cierra DEF-03 automáticamente.

## 12. Comandos reproducibles

```text
# Entorno
uname -a; uname -m; go version; ffmpeg -version | head -1; ffprobe -version | head -1
df -h /; free -h; nproc

# Generación base (ejemplo CA-01)
ffmpeg -v error -y -f lavfi -i 'testsrc=size=64x64:rate=10:duration=18' \
  -f lavfi -i 'sine=frequency=440:sample_rate=48000:duration=18' \
  -c:v mpeg2video -g 20 -b:v 300k -c:a mp2 -b:a 64k -f mpegts base_long.ts
python3 /tmp/scanneriptv-ca-experiments/harness/mutate_ts.py \
  full_both_ff base_long.ts full_both_ff_k2.ts 256 2

# Medición real con el validador de producción (sin escribir en el repo)
cd /root/ScannerIPTV
CA_FILE=<fixture> CA_N=<N> \
CA_RESULT_OUT=<json> CA_RAW_OUT=<json> CA_ERR_OUT=<txt> \
CA_CAPTURE_BIN=/tmp/scanneriptv-ca-experiments/harness/ffprobe_capture.sh \
CA_FFPROBE_REAL=$(command -v ffprobe) \
CGO_ENABLED=0 go test -overlay=/tmp/scanneriptv-ca-experiments/harness/overlay.json \
  ./internal/app -run TestCAExperiment -count=1

# Writer de stderr con bytes reales
CA_STDERR_FILE=<stderr.txt> CA_WRITER_OUT=<json> \
CGO_ENABLED=0 go test -overlay=/tmp/scanneriptv-ca-experiments/harness/overlay_media.json \
  ./internal/media -run TestCAWriterRetention -count=1
```

## 13. Conclusión técnica

La evidencia experimental nueva demuestra los tres comportamientos buscados con ffprobe 9.0.2 real:
el límite de stderr no rompe L4, la métrica por pista sensibiliza la muestra y conserva multiplicidad,
y `-err_detect explode` puede reportar `E=0` ante una anomalía MP2 observable. Persisten dos límites:
los fixtures originales no están disponibles y el flag `D` no fue ejercitado con medios nuevos. Se
entrega esta evidencia para revisión del owner; no se adelanta aprobación ni cierre de DEF-03.

Los 63 fixtures temporales generados se eliminaron después de registrar sus hashes en
`/tmp/scanneriptv-ca-experiments/all_fixtures_sha256.txt`; permanecen el manifiesto, los JSON de
ffprobe, los stderr capturados y los scripts de generación, para permitir repetir los experimentos.

No se modificaron código, contratos, umbrales ni documentos preexistentes. No se hizo commit ni push.
Se detiene aquí y espera revisión.
