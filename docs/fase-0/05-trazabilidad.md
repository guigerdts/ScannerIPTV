# Fase 0/1 — Matriz de trazabilidad

> **Nota (2026-12-16).** Matriz histórica de Fase 0/1. El estado vigente vive en `README.md` y en
> `docs/operatividad/2026-12-15-matriz-maestra-cierre.md`. W3U pasó a formato no soportado con motivo
> explícito (no bloquea el cierre) y A16 se retiró como criterio.

Cada requisito de `SPEC.md` se vincula a un elemento de diseño, un módulo y una prueba concreta. Ninguna
capacidad se declara implementada: la columna **Estado** refleja la realidad actual (diseño y contratos
entregados, corregidos en la revisión 2 y aprobados por el propietario el 2026-12-13 — ver `SPEC.md` §24;
nada construido en el momento de esta matriz).

Los contratos de Fase 1 viven en `docs/fase-1/`: [`01-contratos.md`](../fase-1/01-contratos.md),
[`02-estados-y-advertencias.md`](../fase-1/02-estados-y-advertencias.md) y
[`03-reglas-de-funcionamiento.md`](../fase-1/03-reglas-de-funcionamiento.md).

## 1. Requisitos de especificación → diseño → prueba

| Req | Requisito (resumen) | Diseño | Módulo | Prueba prevista | Estado |
|---|---|---|---|---|---|
| R1 | Producto: archivo M3U final | Pipeline E2E + publicación atómica | `app`, `atomicfile` | `TestEndToEndProducesValidM3U` | Diseñado |
| R2 | Principios (veracidad, evidencia…) | Reglas transversales (§1 arq.) | todos | Revisión de diseño + pruebas por principio | Diseñado |
| R3 | Entorno local Termux, sin backend | binario estático, sin servicios | `cmd` | `TestRunsWithoutNetworkServices` | Diseñado |
| R4.1 | M3U/M3U8/W3U/JSON | Detección + parser + adapters | `detect`, `m3u`, `adapters` | `TestDetect*`, `TestParse*` | Diseñado; W3U es requisito **pendiente** (D8, B3) |
| R4.2 | Fuentes remotas y redirecciones | `Fetcher` con redirects controlados | `source`, `transport` | `TestRedirectChain`, `TestNoExtension` | Diseñado |
| R4.3 | Xtream Codes | Cliente de catálogo | `xtream` | `TestXtreamAuth`, `TestXtreamCatalog` | Diseñado |
| R4.4 | Distinguir lista/manifiesto/medio | `Kind` + confianza | `detect` | `TestClassifyResourceKinds` | Diseñado |
| R4.5 | XMLTV auxiliar | Parseo y asociación sin mezclar | `epg` | `TestEPGSeparateArtifact` | Diseñado |
| R4.6 | Detección por contenido | Firmas + headers + mime | `detect` | `TestDetectWrongExtension` | Diseñado |
| R5 | Parsing y preservación | `RawEXTINF`, `Directive`, `RawURL`/`URL` | `m3u` | `TestParseQuotedAttrs`, `TestAbsoluteURLByteExact`, `TestDirectiveRoundTrip` | Diseñado |
| R6 | Validación multimedia escalonada | Escalera L0–L5 | `validate`, `media` | `TestLadder*` | Diseñado |
| R7 | Clasificación en 9 estados | `classify.Policy` | `classify` | `TestStateFromEvidence` | Diseñado |
| R8 | Reintentos y recuperación | Backoff+jitter, watchdog | `validate`, `jobs` | `TestRetryOnlyTransient`, `TestCancellation` | Diseñado |
| R9 | Listas grandes | Streaming + pool + límites | `jobs`, `m3u` | `TestParse100kStreaming`, `BenchQueue` | Diseñado |
| R10 | Salida M3U/M3U8/EPG atómica | `Exporter` + `atomicfile` | `m3u`, `atomicfile` | `TestAtomicPublish`, `TestNoOrphanURL` | Diseñado |
| R11 | Seguridad y secretos | SSRF, redacción, límites | `transport`, `journal` | `TestSSRFBlocked`, `TestNoSecretInLogs` | Diseñado |
| R12 | Arquitectura modular | Paquetes por responsabilidad | todos | Revisión de dependencias (`go list`) | Diseñado |
| R13 | Plan por fases | Roadmap (§14 README) | — | Verificación de fase | Diseñado |
| R14 | Resolución de inconvenientes | Proceso de 10 pasos | — | Registro en journal + Engram | Diseñado |
| R15 | Independencia | Sin dependencias de terceros | todos | `TestNoExternalProjectImports` | Diseñado |
| R16 | Qué no debe ser | Límites explícitos (§14 arq.) | — | Revisión de alcance | Diseñado |
| R17 | Expectativa del usuario | CLI de una invocación | `cli` | `TestSingleCommandRun` | Diseñado |
| R18 | Aceptación | A1–A20 | — | Ver §2 | Pendiente |

## 2. Trazabilidad de Fase 1: contrato → invariante → prueba

| Requisito | Contrato | Documento | Invariante / regla | Prueba |
|---|---|---|---|---|
| R5 | `Channel.RawURL`, `Channel.URL`, `Channel.RawEXTINF` | doc 01 §3 | I1 (URL absoluta byte a byte), I2 (`RawEXTINF` y directivas íntegros), I13 | `TestAbsoluteURLByteExact`, `TestRoundTripEXTINF`, `TestRawURLPreserved` |
| R6 | `Level` L0–L5, `Prober`, `Advance`, `AdvanceReader`, `Budget` | doc 02 §1 | L4 exige L2/L3; L5 exige L4; `functional*` exige L5 (I16); ffprobe solo en L4 | `TestProberNotCalledBelowL4`, `TestLadder*`, `TestFunctionalRequiresAdvance` |
| R7 | `State`, `Policy.Classify` | doc 02 §2–§3 | I4 (un solo enum); precedencia de 9 reglas | `TestStateFromEvidence`, `TestStatesAreNine` |
| R7/R11 | `Warning`, `WarningClass` | doc 02 §4 | I3: `metadata` nunca altera estado | `TestMetadataWarningsDoNotAffectState` + los 8 escenarios `play.*` |
| D5 | `Policy.Export`, flags | doc 02 §6, doc 03 §2 | Matriz de exportación cerrada | `TestExportPolicyMatrix` |
| R8 | `Error`, `ErrorClass`, `retry` | doc 01 §7, doc 03 §3 | Reintentables vs. no reintentables; un timeout aislado no cambia el estado | `TestRetryOnlyTransient`, `TestSingleTimeoutDoesNotFail` |
| R8/R9 | `jobs` (workers, per-host, watchdog) | doc 03 §4 | Pool acotado, semáforo por host, cancelación < 2 s | `TestPerHostLimit`, `TestCancelStopsWithin2s` |
| R10 | `Exporter`, publicación atómica | doc 01 §6, doc 03 §6 | I5: nunca se publica un artefacto inválido | `TestPublishRejectsInvalidArtifact` |
| R11 | `Channel.Redacted`, `Journal` | doc 01 §3, doc 03 §6.1 | I7: sin URLs completas ni secretos; denegación por defecto | `TestJournalContainsNoFullURL`, `TestNoKnownSecretInAnyArtifact` |
| R12 | Dirección de dependencias | doc 01 §9 | Ningún paquete de dominio importa `cli`/`config` | `TestDependencyDirection` |
| R17 | CLI y códigos de salida | doc 03 §2 | Una invocación; `0/1/2/3` sin ambigüedad | `TestSingleCommandRun`, `TestExitCodes` |
| R5 | `Directive`, `HTTPHeaders` | doc 01 §3 | I11 (transporte preservado), I12 (DRM no se exporta) | `TestPreservesEXTVLCOPT`, `TestEXTHTTPHeadersExported`, `TestKODIPROPDrmNotExported` |
| R5/R4.2 | `RawURL`, `URL` | doc 01 §3 | I13 (`RawURL`/`URL`), I14 (base correcta) | `TestRawURLPreserved`, `TestRelativeAgainstPlaylist`, `TestNestedManifestBase`, `TestRedirectBaseUsed` |
| R6 | `Advance`, `AdvanceReader` | doc 01 §4.1, doc 02 §1.1 | L5 sin ffprobe; I16 (`functional*` exige L5); reintento tras L4 no repite ffprobe | `TestFunctionalRequiresAdvance`, `TestL4OnlyIsIndeterminate`, `TestAdvanceReaderDoesNotExecFFprobe`, `TestRetryAfterL4DoesNotReprobe` |
| R6/R7 | `play.window_short` eliminado | doc 02 §4.1 | Ventana insuficiente → `indeterminate` | `TestWindowShortRemoved` |
| R9 | `jobs.media_procs` | doc 03 §1/§4 | Tope global de procesos; no se supera nunca | `TestGlobalProbeLimit` |
| R10 | `Channel.Seq`, buffer de reordenamiento | doc 01 I15, doc 03 §7 | Salida idéntica al orden de entrada con finalización invertida | `TestReorderBufferRestoresInputOrder` |
| R10/R17 | `SourceResult`, `PARTIAL`, `--strict-sources`, `truncated` | doc 03 §2.1–§2.2 | Fallo o truncamiento de fuente no oculta canales sanos ni se presenta como completo | `TestPartialPublicationMarked`, `TestStrictSourcesAborts`, `TestTruncatedSourceMarkedPartial` |
| R11 | Redacción por denegación | doc 03 §6.1 | Sin lista blanca; ningún secreto conocido en ningún artefacto | `TestNoKnownSecretInAnyArtifact` |
| R8/R17 | Validación de configuración completa | doc 03 §1.1 | Se valida antes de escanear; inválida → `2` sin artefactos | `TestConfigValidationTable`, `TestInvalidConfigNoArtifacts` |

## 3. Criterios de aceptación → requisito → evidencia

| ID | Criterio | Req | Evidencia necesaria |
|---|---|---|---|
| A1 | Corre local en Termux | R3 | Ejecución registrada con `run.json` del entorno |
| A2 | Detecta por contenido | R4.6 | Suite de detección con extensión incorrecta |
| A3 | M3U/M3U8 y HLS diferenciados | R4.1/R4.4 | Fixtures de lista vs. master vs. media |
| A4 | W3U/JSON validado | R4.1 | **Requisito pendiente (D8)**: requiere especificación o muestras. A4 no se puede cerrar |
| A5 | Remotas + Xtream | R4.2/R4.3 | Integración con servidor autorizado |
| A6 | Distingue lista/HLS/DASH/TS/XMLTV | R4.4 | Suite de clasificación de recursos |
| A7 | Normaliza sin romper reproducción | R5 | Comparación byte a byte de URLs |
| A8 | Valida multimedia | R6 | Evidencia L4/L5 con pistas reales |
| A9 | Fallos temporales vs. permanentes | R8 | Inyección de fallos |
| A10 | Reintentos y límites | R8 | Pruebas de política + configuración |
| A11 | Listas grandes controladas | R9 | Benchmark con fixture grande y RSS medido |
| A12 | M3U UTF-8 atómico | R10 | Re-parse independiente del artefacto |
| A13 | M3U8 y otros solo si probados | R10 | Exportador + prueba con reproductor |
| A14 | XMLTV separado | R4.5 | Artefacto distinto, nunca mezclado |
| A15 | Solo canales que pasaron | R7 | Inspección del M3U contra veredictos; matriz de exportación de doc 02 §6 |
| A16 | Importa en reproductor independiente | R18 | Evidencia del usuario, externa al proyecto |
| A17 | Reproducción real demostrada | R18 | Evidencia del usuario |
| A18 | Pruebas ejecutadas y documentadas | R18 | Salida de `go test ./...` en el repo |
| A19 | Sin dependencia de otro proyecto | R15 | `go list -deps` sin módulos de terceros |
| A20 | Sin defectos ocultos ni capacidades sin evidencia | R2 | Auditoría GGA + revisión final |

## 4. Cobertura de requisitos por fase

| Fase | Requisitos cubiertos | Quedan abiertos |
|---|---|---|
| Fase 0 (cerrada, D1–D8 ratificadas) | R3 (diagnóstico), R12 (diseño), R13 (plan) | R1–R2, R4–R11, R14–R18 |
| Fase 1 (entregada, corregida B1–B12 y aprobada el 2026-12-13 — ver `SPEC.md` §24) | R2, R4.6, R5, R6, R7, R8, R10, R11, R12, R17 (contratos y reglas) | Implementación y validación real |
| Fase 2 | R1, R4, R5, R6, R8, R9, R10, R11 | Validación con fuentes reales |
| Fase 3 | R7, R8, R14, R18 | A16/A17 |
| Fase 4 | A1–A20 | — |

## 5. Brechas conocidas a la fecha

| Brecha | Requisito afectado | Estado |
|---|---|---|
| Sin fuentes autorizadas del usuario | A5, A17 | **Bloqueante para cerrar Fase 4**, no para diseñar |
| W3U sin especificación verificable | A4 | **Requisito pendiente**, no cancelado (D8, B3); A4 abierto |
| Sin reproductor IPTV local | A16 | Se resuelve con reproductor externo del usuario; no requiere fuente nueva |
| Stalker/MAG sin documentación ni muestras | R4.3 | No soportado, correctamente declarado |
| Búsqueda web no disponible (HTTP 402) | R4.1 (W3U), evidencia externa | Limitación de la sesión, registrada |
