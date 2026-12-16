# Cierre definitivo de bloqueos, saneamiento de alcance y consolidación

Branch: `main` (base `c855e75ed8ee6987265f62af4be1156b83e35511`). Delivery: `ask-on-risk`. Test runner: `CGO_ENABLED=0 go test ./... -count=1`; `-race` solo en CI Linux (`.github/workflows/race.yml`).

## Specs

S1. W3U no es bloqueo ni requisito pendiente de cierre: no exige adaptador, muestras ni documentación externa; no se declara soportado; se clasifica como **formato no soportado con motivo explícito**. Se eliminan los estados tipo `BLOCKED_EXTERNAL`/`pending` exclusivos de W3U. Catálogos JSON y W3U no se confunden.

S2. Advertencia oficial obligatoria (adaptable en CLI/README/reportes sin alterar sentido), texto exacto:
"ScannerIPTV es una herramienta de descubrimiento, análisis y validación técnica de fuentes IPTV. La generación de una lista no constituye autorización para acceder, reproducir, distribuir o comercializar su contenido. El usuario es el único responsable de verificar que el uso de las fuentes y listas generadas cumple las leyes aplicables y las condiciones de sus respectivos proveedores. Al utilizar o exportar los resultados, el usuario acepta dicha responsabilidad."

S3. No se exige declaración manual de derechos por fuente ni se bloquea la exportación por su ausencia. Se eliminan `--source-rights`, `contract/rights.go`, `ChannelRights`, `ExportWithRights`, `RightsExcluded`, `RunInfo.Rights`, `SourceReport.Rights`, `Result.Rights`, `Input.Rights`, `discovery/rights.go`. La exportación se rige solo por D5/L5. Se conserva procedencia útil (proveedor, consulta, profundidad, veredicto) sin derechos.

S4. Se conservan auth, DRM, CAPTCHA, geobloqueo, rate limits, robots.txt, SSRF/pin-DNS, headers por origen, redacción D6, secretos, límites, timeouts, cancelación, reintentos y publicación atómica/journal.

S5. Independencia absoluta: se eliminan referencias, dependencias, pruebas y objetivos vinculados a proyectos externos (p. ej. `CoperNicoTV`) y se elimina el criterio A16. Se conserva verificación propia del M3U (UTF-8 extendido, `#EXTM3U`, `#EXTINF`↔URL 1:1, atributos, directivas compatibles, URLs byte a byte, redacción en logs, sin DRM, relectura independiente, publicación atómica, integridad) y pruebas internas de compatibilidad sintáctica.

S6. Se reconcilian A-D1/A-D7/A-D8/A-D6 con el informe real `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md` (A-D1 CUMPLIDO, A-D7 CUMPLIDO, A-D8 CUMPLIDO, A-D6 OBSERVADO). No se inventan corridas; se conserva el informe histórico; se explican la variabilidad de fuentes públicas y los estados propuestos VERIFIED.

S7. `-race`: no se presentan pruebas alternativas como equivalentes a TSAN. Se añade workflow GitHub Actions Linux con `CGO_ENABLED=1 go test -race ./... -count=1`; se dispara y se registra el resultado real. No se marca PASS sin evidencia. La limitación local (android/arm64) no es bloqueo de producto.

S8. Auditoría de SPEC/roadmap: se actualizan solo las secciones afectadas de `SPEC.md`, registrando justificación. Se mantienen D5 (solo `FUNCIONAL` por defecto), D6, D8, L0–L5 y ffprobe solo L4 sobre archivo local. No se degrada seguridad ni descubrimiento autónomo.

S9. TDD RED→GREEN→REFACTOR por unidad con evidencia RED conservada; no se eliminan pruebas existentes ni se rebajan expectativas; fixtures/servidores locales deterministas.

S10. GGA obligatorio sin caché sobre archivos modificados hasta `STATUS: PASSED`.

S11. Verificación final mínima: `gofmt -l .`, `CGO_ENABLED=0 go vet ./...`, `CGO_ENABLED=0 go test ./... -count=1`, `CGO_ENABLED=0 go build -trimpath -o /tmp/iptvscan-final ./cmd/iptvscan`; GGA sin caché; workflow `-race` si disponible.

S12. Git: preservar cambios locales; prohibido `reset --hard`, `clean`, `stash` automático, force push o borrar evidencia histórica. Commits convencionales por unidad. Push normal a `main` solo con árbol preparado, pruebas verdes, GGA PASS y diff inspeccionado. Verificar SHA local = remoto. No declarar cerrado sin evidencia.

## Tasks

- T1 — W3U como formato no soportado, sin gate de requisito. S1. inline. HECHO. RED: `TestCurrentReportsUnsupportedFormatNoGate` falló con el motivo antiguo; GREEN tras reescribir `w3u.go`/`detect.go`/`source.go`.
- T2 — Política de responsabilidad: eliminar gate de derechos y `--source-rights`; exportación solo D5/L5; advertencia en CLI. S2,S3,S4. inline. HECHO. RED: `TestAutonomousDiscoveryToExport` falló con «exportación sin declaración de derechos: exit 1, se esperaba 0»; `TestUsageIncludesResponsibilityNotice` falló sin la advertencia. GREEN: paquetes `cli`, `e2e`, `classify`, `journal`, `source`, `discovery` OK.
- T3 — Independencia y A16: quitar `CoperNicoTV` y A16; renombrar contrato M3U propio. S5. inline. HECHO. `git mv a16-compat.m3u → contrato-salida.m3u`; `TestOutputContractFixtureRoundTrip` verde; sin referencias a `CoperNicoTV` fuera del ticket de la orden.
- T4 — Reconciliación documental A-D1/A-D7/A-D8/A-D6/W3U/A16/`-race`. S6,S8. inline. HECHO. README, AGENTS, SPEC (enmienda justificada), matriz, bloqueos, contrato M3U y docs de fase anotados.
- T5 — CI Linux `-race`. S7. inline. HECHO: workflow ejecutado en GitHub Actions; primer run falló por dos carreras en tests y fue corregido; runs posteriores en `success` (ver L6, L8, L9).
- T6 — GGA sin caché. S10. inline. HECHO: `gga run --no-cache` → `STATUS: PASSED` sobre el código de producción (excluye `*_test.go`); commits posteriores solo tocaron pruebas y documentación.
- T7 — Verificación final completa. S11. inline. HECHO: `gofmt -l .` vacío, `vet` OK, build `-trimpath` OK, suite completa 22 paquetes `ok` sobre `65d8f54`.
- T8 — Commits por unidad, push, verificación de SHA, informe de 19 secciones. S12. inline. HECHO: 9 commits convencionales, push normal a `main`, local = remoto en `65d8f54` (y en el commit documental posterior).

## Log

L1 (original, verbatim, 2026-12-15): «CIERRE DEFINITIVO DE BLOQUEOS, SANEAMIENTO DE ALCANCE Y CONSOLIDACIÓN DE SCANNERIPTV» — retirar W3U como bloqueo, sustituir el gate manual de derechos por advertencia de responsabilidad, eliminar A16 y referencias a proyectos externos, reconciliar A-D1/A-D7/A-D8/A-D6, añadir CI Linux para `-race`, consolidar documentación con TDD/GGA, publicar en `main` y entregar informe final de 19 secciones.

L6 (2026-12-16): commits, push y CI real. Cuatro commits convencionales
(`aa3c5b5` código, `e44d4bd` A16/alcance, `e52c739` documentación, `ba4be27` CI) y push
normal a `main` (`c855e75..ba4be27`, local = remoto). El workflow `race` se ejecutó de
verdad y **falló**: dos `WARNING: DATA RACE` en `internal/discovery`, ambas en código de
prueba (contadores escritos por handlers de `httptest` — `TestSlowServerTimeoutRetries`
y los de cuota GitHub/GitLab — leídos sin sincronización). No eran defectos del motor.
Corregido con `atomic.Int64` en `crawler_test.go`, `run_test.go`, `github_test.go` y
`gitlab_test.go` (`44561e9`), sin cambiar aserciones; segunda ejecución
([run 49724028944](https://github.com/guigerdts/ScannerIPTV/actions/runs/49724028944))
en `success`. El primer run fallido (49723293081) queda registrado, no oculto.

 cuarta corrida de GGA → FAILED con dos defectos y cuatro avisos.
Corregidos con prueba RED demostrada contra el código defectuoso:
(1) `app.localGet` abría el archivo y devolvía temprano sin `Close` cuando
`MaxBytes <= 0`: fuga de un descriptor por llamada. Ahora el tope se valida antes de
abrir → `TestLocalGetRejectsMissingLimit` cuenta `/proc/self/fd` (RED observado:
6 → 262 descriptores; GREEN: sin cambio).
(2) `app.inspect` corría la detección sobre `head(data)` con 4096 literales, dejando
inerte `limits.sniff_bytes`: un master HLS con el primer `#EXT-X-STREAM-INF` más allá
del byte 4096 no se reconocía. Ahora se pasa el cuerpo completo y el detector aplica su
`SniffBytes`; se elimina `head` → `TestInspectHonorsConfiguredSniffForHLSMaster`
(RED observado: `detect.unknown`/`format.unreadable`; GREEN: `structure.hls_master`).
Avisos atendidos: `classify.CodePrefixUnknown` era código muerto con un vocabulario más
angosto que los códigos reales (ningún llamador, ni siquiera pruebas) → eliminado;
`indexOf`/`splitOnComma` reemplazados por `strings.Index`/`strings.Split` (misma
semántica de recorte); el error de parseo de EPG ya no se silencia y una guía ilegible
deja de marcar `meta.no_epg_match` en todos los canales →
`TestRunReportsUnreadableEPGAndDoesNotFakeMissingMatches`; `DocumentReport.Document`
expone el documento declarado cuando el formato es no soportado, así el rechazo de W3U
nombra el formato en el reporte por fuente (un catálogo JSON genérico no) →
`TestRunRepositoryContentSelectionDiscardsFalsePositives` ampliado.

L4 (2026-12-16): segunda y tercera corridas de GGA. La segunda dio PASSED y sus dos
avisos no bloqueantes se corrigieron (`cli.RedactedConfig` prometía «sin secretos» y no
redactaba nada — se eliminó por no tener llamadores; `AGENTS.md` decía «discovery
designed, not implemented» contradiciendo su propia regla dura — corregido). La tercera
dio FAILED con tres hallazgos, todos corregidos con regresión:
(1) `HasW3USignature` aceptaba `"w3u"` como valor (`{"provider":"w3u"}`,
`{"channels":[{"name":"w3u"}]}`) y confundía un catálogo genérico con W3U; ahora exige
que sea una clave seguida de `:` → `TestHasW3USignature` ampliado.
(2) el techo de sniffing estaba fijado en 16 KiB en tres lugares e ignoraba
`limits.sniff_bytes` (32 KiB por defecto): `detect.NewWithSniff` recibe el techo,
`Detector.SniffBytes` lo conserva, y `RunSettings`/`ExtractionInput`/`source.Settings`
lo propagan desde `config.Limits` en `app`, `validator` y `cli` →
`TestDetectSniffBytesComesFromConfig`, `TestExtractSniffBytesComesFromSettings`;
se elimina `headOf` (el detector ya trunca con su propio techo).
(3) `journal.redactURLText` devolvía intacta una URL con esquema no HTTP
(`rtsp://u:p@host?token=…`) o no interpretable; ahora delega siempre en
`contract.Redact` (`esquema:***` o `***`) → `TestRunJSONRedactsConfig` cubre rtsp.
Suite completa verde (22 paquetes), `gofmt`/`vet` limpios, build `-trimpath` OK.

L3 (2026-12-16): primera corrida de GGA (`gga run --no-cache`) devolvió ❌ con 9
hallazgos bloqueantes; todos corregidos con prueba de regresión donde cambia el
comportamiento observable: (1) la firma W3U ya no la dispara «channels» y pasa a una
única función `detect.HasW3USignature` (JSON, sin distinguir mayúsculas, clave en
cualquier posición); (2) `w3u.Detect` delega en esa firma y se elimina el off-by-one;
(3) extractor y validador clasifican el mismo W3U con la misma firma y clase
(UNSUPPORTED); (4) el duplicado exacto se clasifica antes de escribir el journal (sin
`state(0)`); (5) `detect.min_confidence` se propaga por `RunSettings` hasta el
extractor; (6) `decodeHTML` respeta el techo cuando es menor que el cuerpo; (7)
`host:puerto/ruta` se resuelve como ruta relativa contra la base; (8) una cancelación
antes del rename no publica `report.json` y no se reporta como cancelada una corrida
ya publicada; (9) la configuración del journal se redacta (claves sensibles y URLs con
credenciales) y `run.json` se publica con `atomicfile.Publish`. Menores corregidos:
comentario de `enqueue`, `keep` sin uso, ayuda de `--dry-run`, `shortDigest` con guarda,
presupuesto de reintentos desde configuración (`retriesExhausted`), `headOf` a 16 KiB,
permisos del journal 0700/0600 y parámetro `name` sin uso en `detect.classify`.
Regresiones nuevas: `TestHasW3USignature`, `TestExtractKeepsHostPortReferences`,
`TestExtractJSONCatalogIsNotW3U`, `TestDecodeHTMLRespectsTighterLimit`,
`TestRunCancellationBeforePublishLeavesNoReport`, `TestRetriesExhaustedHonorsConfiguredBudget`,
`TestRunJSONRedactsConfig` (incluye permisos), aserción de estado del duplicado en
`TestRunCountsDuplicateURLCWarning`.

L2 (2026-12-16): T1–T5 completados. Evidencia verde: `gofmt -l .` vacío, `CGO_ENABLED=0 go vet ./...` limpio, `CGO_ENABLED=0 go test ./... -count=1` con 22 paquetes `ok`, build `-trimpath` en `/tmp/iptvscan-final`. Siguiente: GGA sin caché, re-verificación tras GGA, commits y push.

L7 (2026-12-16): la verificación final detectó un test inestable preexistente
(`TestBodyIdleTimeoutDoesNotFireOnActiveStream`): 6 de 30 corridas fallaban con
`net.read_timeout` pese a un flujo activo. Causa raíz medida: el planificador de este
entorno produce pausas de 350–450 ms (un `time.Sleep(40ms)` aislado tardó 449 ms),
mayores que el silencio permitido por el test (200 ms); el vigilante actuó bien y el
defecto era del margen temporal del test. Se amplió el margen conservando la
propiedad (el flujo dura 2.4 s > 2 s de silencio, así que sin reprogramar en cada
lectura el test falla): 5/5 verde; RED con `arm()` desactivado: timeout a los 2 s.
Sin cambios de código de producto; GGA no ve `*_test.go`. Suite completa verde (22
paquetes `ok`), `gofmt`/`vet`/build limpios.

L8 (2026-12-16): push final de la corrección del test (`c6d914c`) y segunda pasada de CI
real: run 49759992119 en `success` (el push intermedio de documentación `7c4205e` también
pasó en run 49724301701). Local = remoto en `c6d914c6364d3cdb2fb9be4e52676c83ff0deb4d`.
Suite local completa verde (22 paquetes `ok`), `gofmt -l .` vacío, `vet` y build
`-trimpath` limpios; GGA `STATUS: PASSED` sobre el código (los cambios posteriores son
`solo *_test.go` y documentación, fuera del patrón de GGA).

L9 (2026-12-16): cierre de T5–T8. Run 49760464920 en `success` sobre `65d8f54`
(CI del último commit documental; local = remoto). Verificación final repetida sobre
`65d8f54`: `gofmt -l .` vacío, `CGO_ENABLED=0 go vet ./...` OK, build `-trimpath`
OK, `CGO_ENABLED=0 go test ./... -count=1` 22 paquetes `ok`. `gga run --no-cache`
se ejecutó sobre el código de producción hasta `STATUS: PASSED`; sobre un árbol
limpio GGA informa «No matching files staged», y se comprobó diff vacío en `.go`
de producción desde `aa3c5b5` (solo cambiaron `*_test.go` y docs). Queda como
pendiente externo A5 (alcance local verificado; ejecución contra fuentes externas a cargo del operador,
sin reproductor externo como criterio) y la limitación local de
`-race` (medido en CI Linux, verde).
