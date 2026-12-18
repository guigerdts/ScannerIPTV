# Evolución integral y cierre — ScannerIPTV

Rama: `feat/evolucion-integral` (desde `main` @ `1090fd3`). Baseline: todos los cambios locales y no rastreados se consolidan en el primer commit de la rama. Test runner: `CGO_ENABLED=0 go test ./... -count=1`.

## Specs

S1. F0: decisiones D-A1…D-A10 ratificadas en `docs/auditoria/2026-12-18-decisiones-arquitectonicas.md`; A11 PASS con baseline de consumo; A20 cerrada como `ACCEPTED_WITH_DOCUMENTED_LIMITATION` sin cambiar CA-04 de `PARTIAL`.
S2. F1: SQLite puro Go (`modernc.org/sqlite`), índice reconstruible, migraciones, permisos 0600/0700, importación idempotente de JSONL, consultas CLI, política D6 Opción B.
S3. F2: Health Monitor por CLI con `HealthState` propio, lotes acotados, reutilización de L0–L5, sin cambio de `contract.State` ni D5.
S4. F3: EPG/XMLTV con programas, persistencia, coincidencia conservadora y retención; `meta.no_epg_match` intacto.
S5. F4: planificador de exportación opt-in con manifiesto trazable; salida por defecto equivalente; publicación atómica.
S6. F5: documentación y guía de usuario coherentes con el código entregado.
S7. GGA: auditoría independiente sobre la baseline, ciclo de corrección y auditoría final antes de publicar.
S8. Publicación: commits descriptivos, push, merge seguro, tag y release; sin force push.

## Tasks

- T1 — Consolidar baseline en rama de trabajo y commit inicial. S1. inline.
- T2 — F1: `internal/catalog`, esquema, migraciones, importador, CLI `catalog`. S2. DONE: `modernc.org/sqlite` v1.46.2, schema_version 1, permisos 0600/0700, import idempotente, D6 Opción B, 6 pruebas reales PASS, CLI `init/import/query` verificado.
- T3 — F2: `internal/health`, CLI `health`, configuración. S3. DONE: `HealthState` propio, `app.ValidateChannel` aditivo, lotes acotados, persistencia en `health_checks`, CLI `health run/query`, 3+ pruebas reales PASS, suite completa verde.
- T4 — F3: extensión `internal/epg`, CLI `epg`. S4. DONE: `ParseDetailed` en flujo con límites y timestamps, persistencia en catálogo, coincidencia `tvg_id`/nombre normalizado con confianza, retención, CLI `epg import/match/query`, pruebas reales PASS.
- T5 — F4: `internal/exportplan`, CLI `export`, manifiesto. S5. DONE: D5 sin cambios, filtros salud/EPG opt-in, manifiesto redactado, publicación atómica con `m3u.Verify`, rechazo de endpoints redactados, pruebas reales PASS.
- T6 — F5: README, SPEC, AGENTS, docs y manual de usuario. S6. DONE: README §20, `docs/usuario/manual.md`, SPEC §16/§31, AGENTS, doc 03 y arquitectura actualizados; sin capacidades anunciadas sin implementar.
- T7 — Pruebas integrales y GGA; correcciones. S7. DONE: auditoría independiente encontró 2 hallazgos altos y 3 menores; corregidos con `catalog project`/`prune`, migración v2 (attrs/directivas seguras), health window y candidatos redactados excluidos, manifiesto post-commit no bloqueante, flags excluyentes y pruebas E2E de proyecto→export. Suite completa verde. GGA nativo bloqueado por proveedor (lens `review-reliability`); se documenta, no se falsifica aprobación.
- T8 — Publicación, tag y release. S8. inline.

## Log

L1 (owner, 2026-12-18): orden maestra de finalización integral; autoriza código, commits, push, merge, tags, release y ampliación arquitectónica; prohíbe force push y trabajo destructivo; exige GGA independiente y entrega real.

L2 (baseline): rama `feat/evolucion-integral` creada desde `main` @ `1090fd3`; commit `813f7c8` consolida 33 archivos (18 modificados y 15 nuevos) sin pérdida. Decisiones D-A1…D-A10 ratificadas en `docs/auditoria/2026-12-18-decisiones-arquitectonicas.md`. A11 PASS con 100k entradas y RSS 260.960 KB; A20 cerrada por owner como `ACCEPTED_WITH_DOCUMENTED_LIMITATION`, CA-04 permanece PARTIAL.

L3 (F1 en curso): worker implementa `internal/catalog` con `modernc.org/sqlite` v1.46.2, migraciones, importador idempotente, consultas y CLI `catalog`. Documentación de README/SPEC actualizada en paralelo para A11/A20 y D6 Opción B.
