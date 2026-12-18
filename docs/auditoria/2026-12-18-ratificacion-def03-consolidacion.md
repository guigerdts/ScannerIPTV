# Ratificación DEF-03 y consolidación de auditoría

Fecha: 2026-12-18. Repositorio: `/root/ScannerIPTV`, rama `main`, HEAD
`1090fd3c84abdc401b00ca0837896a154f26214f`.

Documento nuevo de consolidación. No sobrescribe ni modifica informes anteriores. No constituye una nueva
implementación ni una nueva auditoría completa. No se modificó código de producción, contrato, umbral,
D5/L5, SSRF, D6 ni N1–N4. No se repitió CA-01, la matriz de 24 mediciones CA-04 ni CA-08. No se eliminaron
artefactos experimentales. No hubo commit ni push.

## 1. Decisión técnica ratificada

| Elemento | Estado aceptado |
|---|---|
| DEF-01 | **CORREGIDO** |
| DEF-02 | **CORREGIDO** |
| DEF-03 | **APROBADO EN SU NÚCLEO TÉCNICO** |
| DEF-04 | **CORREGIDO** |
| DEF-05 | **CORRECCIÓN DOCUMENTAL PARCIAL** |
| DEF-06 | **CORREGIDO** |
| CA-01 | **PASS** |
| CA-04 | **PARTIAL JUSTIFICADO** |
| CA-08 | **PASS** |
| N1–N4 | **VERIFICADOS** |

DEF-03 queda aprobado **en su núcleo técnico**, con una limitación experimental residual explícita en
CA-04. No se describe como validación experimental completa.

## 2. Tratamiento definitivo de CA-04

Clasificación obligatoria: **PARTIAL JUSTIFICADO**.

Se probaron con ffmpeg/ffprobe 9.0.2 reales:

- TS H.264 con B-frames, invocación L4 estándar.
- TS MPEG-2 corrupto, con y sin `-fflags +discardcorrupt`.
- MP4 con B-frames y MP4 recortado con edit list.
- TS con PTS limpiado en cabeceras PES.
- TS de 1000 fps para acercarse a la resolución temporal de 1 ms.

Resultados registrados:

- **No se observó ningún paquete con flag `D`** mediante ffprobe 9.0.2 real en ninguno de los intentos.
- La opción **`-discard` no está disponible** en el CLI de ffprobe probado; `-discard:v` y los valores
  `noref`/`bidir`/`nokey`/`all` produjeron `Option not found`.
- Las diferencias de **±1/±2 ms** vistas en el TS de 1000 fps aparecían solo al comparar listas sin
  ordenar (reordenamiento de B-frames). Tras el ordenamiento de timestamps que aplica la producción,
  las listas quedaron idénticas y las diferencias desaparecieron.
- **No se fabricó JSON artificial** ni se alteró el algoritmo o la tolerancia de 1 ms.
- El comportamiento contractual sigue respaldado por
  `TestParseTrackDecodeMultiplicityReorderSurplusAndD`, con **11 subcasos PASS**, incluidos flag `D`,
  exclusión de `U_t`, retirada del frame correspondiente y tolerancia de 1 ms frente a 10 ms.

Interpretación: **no existe un defecto de producción demostrado**. Existe una limitación de evidencia
experimental real respecto al flag `D` y al límite exacto de 1 ms. No se exige otra ronda experimental;
se retomaría únicamente si aparece un fixture multimedia real apropiado o una regresión relacionada.

## 3. Tratamiento definitivo de CA-08

Ratificación de **PASS** con el alcance preciso:

- El fixture experimental utiliza **`mpeg2video`**, códec de **vídeo MPEG-2**.
- **No** utiliza `mp2`, códec de **audio MPEG-1/2 Layer II**.
- Se reprodujo el warning real `Warning MVs not available` con ffprobe, con **E=0** en tres ejecuciones.
- Se documentó un control positivo con **E=1** y `play.decode_errors_low`.
- El warning del decoder **no demuestra automáticamente** pérdida de frames ni corrupción efectiva;
  `E=0` significa solo ausencia de déficits observados en la muestra.
- No se modificaron umbrales ni reglas de clasificación.

No se volverá a describir el experimento como prueba de audio MP2 ni se generalizará su resultado más
allá de esa limitación observada.

## 4. Incorporación de evidencia y trazabilidad

Fuentes revisadas antes de esta consolidación:

- `docs/auditoria/2026-12-18-informe-auditoria-independiente.md`
- `docs/auditoria/DEF-03-propuesta-contractual.md`
- `docs/auditoria/DEF-03-revision-tecnica.md`
- `docs/auditoria/2026-12-18-verificacion-final-n1-n4.md`
- `docs/auditoria/2026-12-18-evidencia-experimental-ca-01-ca-04-ca-08.md`
- `docs/auditoria/2026-12-18-cierre-focalizado-ca-04-ca-08.md`

Registro final por categorías:

### 4.1 Defectos corregidos

DEF-01 (selección de tramos contiguos), DEF-02 (discontinuidad interna en revalidación), DEF-04
(descartes por cotas tipados) y DEF-06 (nombres de pruebas obligatorios). DEF-05 queda como corrección
documental parcial por A11 y A20.

### 4.2 Correcciones verificadas por GGA

N1 (`play.decode_errors_low` solo con L5, sin residuos en `Verdict.Warnings`/journal), N2
(`play.timestamp_discontinuity` ligada al tramo medido en validación inicial y revalidación), N3 (A20 ya
no atribuye su estado a DEF-04) y N4 (prueba de TTFB determinista con compuertas y aserciones
relativas). La verificación focalizada concluyó **APROBADO CON OBSERVACIONES** de cobertura menor, sin
reabrir los hallazgos.

### 4.3 Evidencia experimental PASS

- **CA-01:** stderr real de 4301 bytes; writer acotado retuvo 4096; sin `short write`, sin
  `probe.failed`, `OutputTruncated=false`; ratio alto y estado `indeterminate`.
- **CA-08:** vídeo `mpeg2video` con `Warning MVs not available`, `E=0`, estado `functional`, 3/3
  repetible; control positivo `E=1` con advertencia baja.

### 4.4 Evidencia experimental PARTIAL

**CA-04 — PARTIAL JUSTIFICADO:** 24 mediciones reales por pista demostraron sensibilidad a N,
multiplicidad de PTS, insuficiencia de muestra, separación por pista y precedencia alto > bajo. No se
logró flag `D` real ni una divergencia de ~1 ms tras ordenar; esos dos criterios descansan en pruebas
unitarias de producción.

### 4.5 Observaciones residuales que no bloquean la aceptación

- CA-04 conserva la limitación experimental señalada; no es un defecto de producción demostrado.
- La evidencia de N1 sobre el journal es indirecta: `app.go` escribe `v.Warnings`, que las pruebas dejan
  vacío sin L5.
- No existe un subcaso ejecutado de ratio bajo con L5 en HLS maestro/media y DASH; el cableado del
  resultado provisional y la ruta alta en las cuatro rutas sí están verificados.
- Los fixtures originales de la revisión técnica siguen sin recuperarse; la evidencia nueva no se
  presenta como equivalente.
- `-race` no se ejecuta localmente en `android/arm64`; CI Linux es la fuente externa.

### 4.6 Pendientes documentales que todavía requieren evidencia

- **A11** (listas grandes con consumo controlado): permanece abierto sin medición de carga real.
- **A20** (sin defectos críticos ocultos ni capacidades sin evidencia): permanece abierto por la
  limitación experimental de CA-04 y por la revisión pendiente del owner. Ya no se atribuye a DEF-04.
- No se marca ningún criterio cuyo soporte no exista; no se modifican los criterios para hacerlos pasar.

## 5. DEF-05 y pendientes documentales

`README.md` §15 conserva A11 y A20 sin marcar:

- A11 requiere evidencia real de carga con una lista grande; no existe.
- A20 requiere revisión de la limitación CA-04; no se atribuye a DEF-04, que está corregido y verificado.
- Los demás checkboxes `[x]` citan pruebas o evidencia reproducible; no se alteraron en esta ronda.

## 6. Verificación final de esta consolidación

| Comprobación | Resultado |
|---|---|
| `git diff --check` | sin salida |
| `gofmt -l .` | sin salida |
| Cambios en código de producción | **ninguno** durante esta tarea; hashes comparados antes y después (`/tmp/scanneriptv-doc-baseline.sha256`) |
| Estados DEF-01…DEF-06 | coherentes: esta consolidación fija el estado final; los informes anteriores son instantáneas fechadas |
| CA-04 | aparece como **PARTIAL JUSTIFICADO** |
| CA-08 | aparece como **PASS** con nomenclatura corregida (`mpeg2video`, no audio `mp2`) |
| N1–N4 | continúan verificados por `docs/auditoria/2026-12-18-verificacion-final-n1-n4.md` |
| Contradicciones restantes | solo de fechado: el informe independiente lista CA-01/04/08 como PENDIENTES por ser anterior a la evidencia experimental; el informe experimental usa «MP2 real» de forma imprecisa, corregida aquí y en el cierre focalizado. Ninguna contradicción sobre el estado final. |

No se ejecutaron suites completas: los cambios son exclusivamente documentales y la evidencia de código
ya está registrada en los informes de verificación y regresión.

## 7. Archivos documentales

- **Creado:** `docs/auditoria/2026-12-18-ratificacion-def03-consolidacion.md` (este documento).
- **No modificados:** ningún informe de auditoría existente, `README.md`, `docs/fase-1/02`,
  `docs/fase-1/03`, `docs/arquitectura/EVOLUCION-ARQUITECTONICA.md` ni `odd/tasks/…`.

## 8. Estado del árbol de trabajo

Sin cambios respecto al inicio de esta tarea, salvo el archivo nuevo de consolidación. Permanecen los 18
archivos modificados y las rutas no rastreadas ya presentes (informes, propuesta/revisión DEF-03,
documento ODD y `internal/app/def03_test.go`). No se hicieron limpiezas ni eliminaciones.

**Confirmación expresa:** no se realizó commit ni push. Se detiene y espera revisión del owner. No se
inicia ninguna fase posterior ni evolución arquitectónica sin autorización expresa.
