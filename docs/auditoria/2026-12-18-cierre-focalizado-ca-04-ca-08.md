# Cierre experimental focalizado — CA-04 (flag D / 1 ms) y CA-08 (nomenclatura)

Fecha: 2026-12-18. Repositorio: `/root/ScannerIPTV`, HEAD `1090fd3c84abdc401b00ca0837896a154f26214f`.
Informe nuevo; no sobrescribe `docs/auditoria/2026-12-18-evidencia-experimental-ca-01-ca-04-ca-08.md`.
No se repitió CA-01 ni la matriz de 24 mediciones. No se modificaron código de producción, contratos,
umbrales, D5/L5, SSRF, D6 ni N1/N2. No se borraron artefactos experimentales. Sin commit ni push.

## 1. Procedimiento experimental

Se trabajó en `/tmp/scanneriptv-ca-experiments/ca04_dflag/`, dentro del directorio aislado ya existente.
Se usaron ffmpeg/ffprobe 9.0.2 reales y la invocación exacta de L4:

```text
ffprobe -v error -protocol_whitelist file -print_format json -err_detect explode \
  -show_streams -show_packets -show_frames \
  -show_entries 'stream=index,codec_type,codec_name:packet=stream_index,pts_time,flags:frame=stream_index,pts_time,best_effort_timestamp_time' \
  -read_intervals '%+#200' -i <fixture>
```

Se inspeccionó el JSON real antes de ejecutar cualquier validador. El conteo de paquetes con flag `D` se
hizo sobre `packets_and_frames`, filtrando `type == "packet"` y `flags` con `D`. Para la tolerancia se
compararon las listas ordenadas de `pts_time` de paquetes y frames, porque el algoritmo de producción
ordena ambos conjuntos antes del emparejamiento (`removeFramesForD` / `countMissingFrames`, tolerancia
fija `decodeTimestampToleranceUS = 1000`).

Versiones: `ffmpeg version 9.0.2`, `ffprobe version 9.0.2`, `go version go1.27.4 android/arm64`,
arquitectura `aarch64`. Manifest completo: `/tmp/scanneriptv-ca-experiments/ca04_dflag/manifest_focal.json`.

## 2. Evidencia real y hashes

| Artefacto | SHA-256 | Bytes | Uso |
|---|---|---:|---|
| `bframes.ts` | `c646a74099c0700faa47a3c04d2b53f842f0faf5e560c8853e52d21e505a17e5` | 29516 | H.264 con B-frames, invocación L4 estándar |
| `bframes_l4.json` | `c9144bc09c6509e2709fd580f78fe54151fcdb7cd20963c9bb2d94d70cfef790` | 11054 | JSON real inspeccionado |
| `corrupt2_ff.ts` | `2135c84e39c49f13891cdec7eccc2f8b543cebcbdbfbbfa29a4d034ff3731353` | 36284 | TS MPEG-2 corrupto, con/sin `+discardcorrupt` |
| `ts_1000fps.ts` | `625f8322dad18e490cd47f2f0527fdadf3d17c4c0143ee54eff7f21c32071de2` | 56024 | TS 1000 fps con B-frames, PTS a 1 ms |
| `ts_1000fps_l4.json` | `51004066d528168e09ca8cc63008596ccb3391a1ba73214671a1dbc00bc834ca` | 98534 | JSON real de timestamps |
| `ts_1000fps_result.json` | `fbd388109f7bc6e3cc6e7dff9d6948c2235f8842f4e50f279c73fd80460b2944` | 1661 | Resultado del validador real |
| `no_pts_flags.ts` | `adea7fd839c484ff72ae24270098debe153bd2fe50e79f037a85d4b135724e37` | 29516 | PES con flag PTS limpiado |
| `bframes.mp4` | `24eb9e9e91f0f3c1ae50c52fa2b830d1c813613ffd8f734b0bf335a1df3c9f4e` | 19462 | MP4 con B-frames, contenedor alternativo |
| `trimmed.mp4` | `57e6cbf03e741ce853d2c6e91d1c6c64487738f7daa4daba9e50dcffdd56ecce` | 19474 | MP4 recortado, edit list resultante |
| `ts_1000fps.mp4` | `797c17a863949fa9b75a0de5214ad9d2ab363b7bb1a5180d556f3f0e04c3cf6c` | 33765 | MP4 timescale 1000, control de tolerancia |
| `manifest_focal.json` | `45e6c547dbe3833324d004d969106f0211e5b03abf2a64f6a78292ff6f8caf1a` | 5823 | Hashes y conteos de todo el experimento |

Comandos de generación reproducibles:

```text
ffmpeg -v error -y -f lavfi -i 'testsrc=size=64x64:rate=10:duration=2' \
  -c:v libx264 -bf 2 -g 20 -preset ultrafast -b:v 300k -f mpegts bframes.ts
ffmpeg -v error -y -f lavfi -i 'testsrc=size=64x64:rate=10:duration=2' \
  -f lavfi -i 'sine=frequency=440:duration=2' -c:v mpeg2video -g 20 -b:v 300k \
  -c:a mp2 -b:a 64k -f mpegts corrupt2.ts
python3 ../harness/mutate_ts.py full_both_ff corrupt2.ts corrupt2_ff.ts 256 2
ffmpeg -v error -y -f lavfi -i 'testsrc=size=64x64:rate=1000:duration=0.2' \
  -c:v libx264 -bf 2 -g 20 -preset ultrafast -b:v 500k -f mpegts ts_1000fps.ts
ffmpeg -v error -y -f lavfi -i 'testsrc=size=64x64:rate=10:duration=2' \
  -c:v libx264 -bf 2 -g 20 -preset ultrafast -b:v 300k -movflags +faststart bframes.mp4
ffmpeg -v error -y -ss 0.2 -i bframes.mp4 -c copy -avoid_negative_ts make_zero trimmed.mp4
ffmpeg -v error -y -f lavfi -i 'testsrc=size=64x64:rate=1000:duration=0.2' \
  -c:v libx264 -bf 1 -g 20 -preset ultrafast -video_track_timescale 1000 \
  -movflags +faststart ts_1000fps.mp4
```

## 3. Resultado de flag D

| Intento | Resultado real |
|---|---|
| TS H.264 con B-frames, invocación L4 estándar | flags observados: `K__` (1) y `___` (19); **0 paquetes con `D`** |
| TS MPEG-2 corrupto, invocación L4 estándar | **0 paquetes con `D`** |
| Mismo TS con `-fflags +discardcorrupt` | **0 paquetes con `D`**; `stderr` idéntico (644 bytes) |
| `-discard`, `-discard:v` con `noref`/`bidir`/`nokey`/`all` | ffprobe 9.0.2 rechaza la opción: `Option not found`; no se generó JSON |
| MP4 con B-frames y MP4 recortado con edit list | **0 paquetes con `D`** |
| TS con 20 PES de vídeo sin flag PTS en cabecera | **0 paquetes con `D`**; packet y frame `pts_time = N/A`, sin `best_effort_timestamp_time` útil |

No se encontró una forma legítima, con ffmpeg/ffprobe reales y sin manipular la salida, de que la
invocación L4 produzca paquetes con `AV_PKT_FLAG_D` en los formatos probados. La mutación de bytes, por
sí sola, no genera el flag; tampoco los B-frames, la corrupción, el edit list ni el descarte de PTS.

## 4. Resultado de tolerancia de 1 ms

El fixture `ts_1000fps.ts` produjo paquetes y frames a 1 ms de separación nominal. Antes de ordenar, las
diferencias por índice llegaban a ±1000/±2000 µs por el reordenamiento de B-frames; ese resultado es un
artefacto de comparar listas en órdenes distintos. Después de ordenar ambas listas —como hace la
producción— las multisets fueron idénticas:

```text
packets=200 frames=200 sorted_equal=true
unique(frame_minus_packet)=[0]
near_1ms_after_sort=0
```

El validador real sobre el mismo fixture devolvió `video U=200/F=200/E=0`, `outcome=none`, sin
`d_flags`, estado `indeterminate` por falta de revalidación L5 en este experimento. No se logró una
diferencia real de ~500 µs o ~1010 µs entre un paquete computable y su frame correspondiente; las
mutaciones de PTS desplazan por igual paquete y frame, y MP4 con `timescale=1000` y `ctts` tampoco
produjo divergencia (`sorted_equal=true`). Fabricar un JSON con esos valores sería un mock y se descartó.

## 5. Comparación con pruebas unitarias y limitaciones

La prueba unitaria de producción `TestParseTrackDecodeMultiplicityReorderSurplusAndD` pasa (11 subcasos),
incluidos: «tolerancia de 1 ms empareja y 10 ms no», «flag D se excluye de U y su frame se retira; E=1 en
el computable», «D sin frame no altera F_t ni cuenta error» y «solo un paquete D y su frame: E=0». Esa
cobertura es sintética y determinista, pero **no** sustituye evidencia multimedia real.

Limitaciones:

- El flag `D` depende de marcas del demuxer/decodificador que no aparecieron en TS ni MP4 reales con
  ffprobe 9.0.2; la opción `-discard` no está disponible en el CLI de ffprobe probado.
- Los B-frames explican diferencias aparentes de ±1/±2 ms solo si se comparan listas sin ordenar; el
  algoritmo de producción ordena y elimina esa diferencia.
- No se manipuló la tolerancia contractual (1 ms) ni el algoritmo.
- Los artefactos de este experimento se conservan; no se eliminó nada.

Por tanto CA-04 permanece **PARTIAL**: sensibilidad, multiplicidad, separación por pista, insuficiencia y
precedencia están probadas con medios reales; flag `D` y el límite exacto de 1 ms solo con pruebas
unitarias de producción.

## 6. Corrección de nomenclatura CA-08

La denominación correcta es:

- **`mpeg2video`**: códec de **vídeo MPEG-2**.
- **`mp2`**: códec de **audio MPEG-1/2 Layer II**.

El experimento reportado usó un TS con **`mpeg2video`**, es decir, vídeo MPEG-2. No debe describirse
como un fixture de audio MP2. La mutación se aplicó a bytes PES de la pista de vídeo y el mensaje
observado provenía del decodificador de vídeo (`[mpeg2video @ …]`).

Se deja documentado, sin cambiar el estado ni los umbrales:

- El warning `Warning MVs not available` se reprodujo con ffprobe real (`repro_05.ts`).
- La métrica dio `E=0`, `U=40`, `outcome=none`, estado `functional`, repetible 3/3.
- El control positivo (`repro_02.ts`) dio `E=1`, `outcome=low`, `play.decode_errors_low`, estado
  `functional_with_warnings`.
- El resultado demuestra una limitación de la métrica frente a ese comportamiento del decoder con
  `-err_detect explode`.
- El warning textual **no** debe interpretarse automáticamente como prueba de pérdida de frames; `E=0`
  significa únicamente que no se observaron déficits de frames en la muestra.

CA-08 conserva su estado **PASS (evidencia experimental nueva)**; no se modifica la clasificación ni la
configuración de producción sin nueva evidencia.

## 7. Estado final propuesto

| Caso | Estado propuesto | Motivo |
|---|---|---|
| CA-04 | **PARTIAL** (sin cambio) | No fue posible generar con ffmpeg/ffprobe reales un TS legítimo con paquetes flag `D` ni con divergencia de ~1 ms tras ordenar; cobertura real insuficiente para esos dos criterios, cubiertos sí por pruebas unitarias. |
| CA-08 | **PASS (evidencia nueva)** (sin cambio de estado; corregida la nomenclatura) | Falso negativo demostrado con vídeo `mpeg2video`, no con audio `mp2`; warning real, `E=0`, control `E=1`, 3/3 repetible. |

No se cierra DEF-03 automáticamente. No se modificaron contratos, umbrales ni código. No se hizo commit
ni push. Se detiene y espera revisión del owner.
