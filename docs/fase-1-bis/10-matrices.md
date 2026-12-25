# 10 — Matrices: errores, seguridad y trazabilidad

**ESTADO HISTÓRICO (Fase 1 Bis — diseño de contratos).** Las matrices de este documento son la
referencia de diseño; el motor de descubrimiento y el extractor están implementados desde v0.5.0
(`internal/discovery/`), con las precisiones vigentes en `README.md` y `SPEC.md` §31.

## 1. Matriz de errores y motivos

### 1.1 Motivo de procedencia → clase de error (única conversión)

Un **motivo** (`06-procedencia` §4) no es un error. Se convierte a `contract.ErrorClass`
(`fase-1/01:405-417`) **solo** cuando además impidió una operación, en un único punto del código futuro:

| Motivo | ErrorClass | Reintentable | Efecto |
|---|---|---|---|
| `depth_exceeded` | `limit` | No | `discovered` sin encolar |
| `budget_exhausted` | `limit` | No | Terminal de alcance (I-D11) |
| `cycle_url` | — (no error) | — | `discovered`, no reencolar |
| `cycle_content` | — (no error) | — | Documento dedup, no reprocesar |
| `scheme_not_allowed` | `unsupported` | No | Rechazo en A |
| `content_type_not_allowed` | `unsupported` | No | Rechazo |
| `size_exceeded` | `limit` | No (truncar) | Truncamiento |
| `access_forbidden` | `auth` | No | `auth_required` en A |
| `robots_disallowed` | — (política) | No | `skipped` |
| `tos_disallowed` | — (política) | No | Proveedor `disabled` |
| `auth_required` | `auth` | No | Proveedor `unavailable` |
| `not_a_list` | `format` | No | C=`parse_error` |
| `parse_error` | `format` | No | C=`parse_error` |
| `duplicate` | — (no error) | — | Descartado |
| `unreachable` | `connect`/`tls`/`timeout`/`http_status` según causa | Sí salvo 4xx | Según causa |
| `invalid_media` | `format` | No | Canal no funcional |
| `policy_d5_excluded` | — (política) | — | `excluded_policy_d5` |
| `other` | `internal` | No | Inesperado |

### 1.2 ErrorClass ↔ estado de canal (no se mezclan)

`ErrorClass` describe **qué falló**; el estado de canal lo asigna `classify` con la precedencia congelada
(`fase-1/02:102-112`). El descubrimiento **no** deriva estados de canal de `ErrorClass`: solo aporta
evidencia. Mapa ilustrativo (no implementado aquí):

| ErrorClass | Estado de canal resultante (lo decide `classify`) |
|---|---|
| `auth` | `auth_error` |
| `format` (DRM/scheme/container) | `incompatible` |
| `format` (no parseable) | `format_error` |
| `dns`/`connect`/`tls`/`timeout` | `network_error` |
| `http_status` 404/410 | `unavailable` |

### 1.3 No-colisión de motivos

`auth_required` (motivo) ≠ `auth` (clase) ≠ `auth_error` (estado). `parse_error` (motivo) ≠ `format`
(clase) ≠ `format_error` (estado). `unreachable` (motivo) ≠ `connect` (clase). Cada familia vive en su eje
y no se traduce entre sí salvo por §1.1.

## 2. Matriz de seguridad

| Control | Amenaza | Prueba | Documento |
|---|---|---|---|
| SSRF: bloqueo de rangos privados/loopback/link-local/IPv6 | Acceso a red interna | T-CRW-05 | `03` §4.2 |
| Pin DNS: conectar al destino validado | Rebinding DNS | T-CRW-15/16 | `03` §4.2 |
| Revalidar cada salto de redirección | Salto a IP privada | T-CRW-05/06/16 | `03` §4.3 |
| Cabeceras: allowlist mínima; strip en cambio de origen | Fuga de credenciales | (T-INT cabeceras) | `03` §4.4, `07` §8 |
| Bomba de descompresión: cap descomprimido | DoS por memoria | T-CRW-14 | `03` §5 |
| Límite de documento/referencias | DoS por tamaño | T-CRW-07, T-EXT-09 | `03` §5, `04` §5 |
| Parser tolerante + profundidad 512 | Crash/memoria | T-EXT-04 | `04` §2.1 |
| Nombres por hash, no por URL | Path traversal | T-FRN-08 | `05` §8 |
| Redacción deny-by-default | Fuga de tokens en artefactos | T-FRN-08, T-PRV-PROV-08 | `05` §8, `06` §5 |
| Frontier `0600`/`0700` | Lectura local indebida | T-FRN-07 | `05` §7 |
| Sin secretos en journal/procedencia/frontier | Fuga | T-PRV-PROV-08, I-D12 | `06` §5 |
| `crypto/rand` propaga fallo (IDs) | ID predecible | (existente) | `AGENTS.md` |
| Lista anti-evasão (DRM/auth/CAPTCHA/geoblock/cuota/proxy) | Evasión prohibida | contrato | `03` §4, `13` |
| Saneamiento M3U y verificación estricta (v0.5.1, F-01) | Inyección de entradas/directivas/URL por metadatos | `TestWriterSanitizesMetadataInjection`, `TestWriterSanitizesDirectiveLines`, `TestVerifyStrictRejectsControlCharacters`, `TestPublishSanitizesUnsafeMetadata` | `internal/m3u`, `internal/app`, `README` §11 |
| Límite real de bytes en transporte (v0.5.1, F-06) | Cuerpo ilimitado o silenciosamente truncado | `TestGetEnforcesMaxBytes`, `TestGetMaxBytesBoundary`, `TestGetMaxBytesAppliesAfterDecompression` | `internal/transport`, `internal/contract` |
| Xtream con `net/url`/`url.Values` (v0.5.1, F-05) | Credenciales truncadas o mal interpretadas; fuga D6 | `TestFetchCatalogEscapesCredentials` | `internal/adapters/xtream` |
| Publicación atómica: rename como punto de commit (v0.5.1, F-08) | Error post-commit que invite a reintentar | `TestPublishManifestFailureConfirmsPublishedFile`, `TestPublishDoesNotStatAfterRename` | `internal/exportplan` |

## 3. Matriz de trazabilidad Spec → documento

| Spec | Documento(s) |
|---|---|
| S11 Modelo de dominio | `01-dominio` |
| S12 Fuente/canal/referencia | `01` §5, `06` |
| S13 Seis máquinas + D5 | `01` §3–4 |
| S14 Proveedores | `02-proveedores` |
| S15 Crawler | `03-crawler` |
| S16 Extractor / PR-02,03 / W3U | `04-extractor` |
| S17 Frontier / PR-05,07 | `05-frontier-persistencia` |
| S18 Procedencia / PR-08 | `06-procedencia-dedupe`, `03` §2 |
| S19 Integración | `07-integracion-validador` |
| S20 CLI / PR-06 | `08-cli-config` |
| S9/S10 TDD y niveles | `09-matriz-tdd` |
| S8/S26 Tickets | `11-tickets` |
| S21 Context7, S22 CodeGraph/Engram | `12-adr`, evidencia en este doc |
| S23 Unidades | `11-tickets` |
| S24 GGA | `13-gga` |
| S25/S28/S26 Cierre | `14-informe` |

## 4. Incógnitas de Fase 0 ampliada → resolución

| Incógnita | Resolución | Documento |
|---|---|---|
| PR-02 `x/net/html` | Adoptado; BSD-3, v0.65.0, sin CGO | `04` §2 |
| PR-03 charset | Adoptado `charset`+`x/text`; transitiva declarada | `04` §3 |
| PR-04 proveedores | Implementado vía registro autónomo de capacidades (v0.5.0): `github`, `gitlab`, `hn`, `iptvindex` (`ready`) y `webindex`/`websearch` (`configuration_required`); evidencia real en `docs/operatividad/2026-12-23-registro-autonomo-capacidades.md` | `02` §5; `README` §19.5 |
| PR-05 persistencia | JSONL stdlib; SQLite rechazado sin medición | `05` §2 |
| PR-06 nombres/keys | `discover`; `discovery.*`; precedencia 4 niveles (orden S20) | `08` |
| PR-07 cifrado frontier | `0600` documentado; AES-GCM opt-in no adoptado | `05` §7 |
| PR-08 IDN | Aceptado vía `x/net/idna` `ToASCII` | `03` §2 |

## 5. Contradicciones de Fase 0 ampliada → resolución

| # | Contradicción | Resolución |
|---|---|---|
| 1 | H1–H9 con semántica distinta en auditoría | H1–H9 solo de `SPEC.md:85-93`; auditoría = histórico (`01` §8) |
| 3 | Tres vocabularios de fetch | G persistido; B derivado; eventos = transiciones de G (`01` §3) |
| 4 | `unsupported_format` en A vs C | Estado de C, no de A/E (`01` §4.C) |
| 5 | «Seis» vs siete máquinas | Seis de dominio (A–F) + una operativa (G) (`01` §3) |
| 6 | Máquina F sin estado de éxito | `exported` añadido, tras `rename` (`01` §4.F) |
| 7 | `SourceKind` cerrado pero extensible | `SourceDiscovered="discovered"` (`07` §4) |
| 8 | Precedencia env vs no-env | Cuatro niveles por orden S20 (`08` §1.3) |
| 9 | `export.policy` inventado | Rechazado; solo D5 (`08` §1.4) |
| 10 | `respect_robots` configurable | Eliminado; robots incondicional (`03` §4.1) |
| 11 | Charset sin paquete | `charset` adoptado (`04` §3) |
| 12 | IDN indefinido | `x/net/idna` (`03` §2) |
| 13 | Persistencia «decidida en nombre» | JSONL adoptado (`05` §2) |
| 14 | Colisión motivo/clase/estado | Tabla de conversión única (§1) |
| 15 | `retry.max_attempts` en dos objetos | Una sola política semántica (`02` §4.1); valores por capa (`03` §3, `08` §1.5) |
| 16 | `max_redirects` 5 vs 10 | Dos objetos distintos, intencional (`08` §1.5) |
| 17 | `AllowLocalDir` sin uso | Fuera de alcance descubrimiento (`08` §5) |
| 18 | Seis campos de proveedor sin tipo | Tipados (`02` §2) |
| 21 | `task_id` con «config relevante» vaga | Subconjunto explícito de 5 campos (`05` §3) |
| 22 | Sin enum de estados de fuente | `SourceProcessingState` derivado (`01` §4.B) |

Items 2, 19, 20 del handoff son de conteo/histórico documental (no afectan contratos): se registran como
histórico y no se reabren (S25/S30).
