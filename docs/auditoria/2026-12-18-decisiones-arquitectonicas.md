# Decisiones arquitectónicas ratificadas — D-A1…D-A10

Fecha: 2026-12-18. Owner: autorización maestra de finalización integral.Este documento congela F0 de `docs/arquitectura/EVOLUCION-ARQUITECTONICA.md` antes de escribir código nuevo.

| ID | Decisión | Justificación | Consecuencias | Estado |
|---|---|---|---|---|
| D-A1 | Aprobar la arquitectura objetivo y el orden F1→F2→F3→F4→F5 | Preserva L0–L5, D5, SSRF, D6 y la CLI; capas aditivas | F1 comienza con SQLite; sin UI web ni API pública | RATIFICADO |
| D-A2 | Ratificar DEF-03 y el cierre de DEF-01…DEF-06, N1–N4, CA-01/04/08 con A11 PASS y A20 excepción aceptada | Evidencia consolidada en informes de auditoría | Contratos de validación congelados; CA-04 sigue `PARTIAL JUSTIFICADO` | RATIFICADO |
| D-A3 | Usar `modernc.org/sqlite` v1.46.2, driver puro Go, con `CGO_ENABLED=0` | El módulo ya está en caché; evita CGO y mantiene el modo de compilación documentado | Nueva dependencia en `go.mod`; sin `mattn/go-sqlite3` | RATIFICADO |
| D-A4 | Opción B: catálogo con tabla `channel_endpoints` que guarda URL completa bajo permisos 0600, fuera de journal/procedencia; enmienda explícita de D6 en README/SPEC | Necesaria para exportar desde catálogo sin reconectar; la URL completa ya vive en el M3U | D6 se mantiene para historial/journal; se documenta la excepción operativa del almacén de trabajo | RATIFICADO |
| D-A5 | Subcomandos `catalog`, `health`, `epg`, `export`; secciones `storage`, `health`, `epg`, `export` en configuración | Superficie explícita, sin romper `scan`/`xtream`/`discover` | CLI ampliada; esquema cerrado con validación | RATIFICADO |
| D-A6 | Default `storage.path = catalog/scanneriptv.db`, modo `DELETE`, `busy_timeout=5000` ms, retención de 30 días para health y 7 días de EPG pasado | Bajo consumo en Termux/PRoot y recuperación simple | Archivo 0600, directorio 0700; sin WAL para reducir artefactos | RATIFICADO |
| D-A7 | `HealthState`: `healthy`, `degraded`, `unreachable`, `changed`, `unknown`; 3 fallos de red consecutivos y ventana de 24 h; salud solo afecta exportación con flag `--use-health` | Separa dominios y conserva D5 | Nuevo enum propio; nunca se escribe en `contract.State` | RATIFICADO |
| D-A8 | Identidad por `ChannelKey`/`Fingerprint`; dedupe exacto; `tvg-id` distinto se registra como variante sin fusión automática | Evita fusiones peligrosas y preserva procedencia | Tabla de variantes; sin borrado de linaje | RATIFICADO |
| D-A9 | EPG: `tvg-id` exacto primero; fallback por nombre normalizado con confianza 0.8; retención 7 días pasados + 1 futuro | Coincidencia conservadora y consultable | Sin invención de programación; `meta.no_epg_match` conservado | RATIFICADO |
| D-A10 | Exportación por defecto idéntica a la actual (D5 + orden actual); planificador y manifiesto opt-in | Cero regresión E2E; trazabilidad opcional | Nuevo subcomando `export` con filtros; M3U atómico intacto | RATIFICADO |

Estas decisiones son la base de F1. Cualquier cambio posterior requiere evidencia nueva y registro explícito.
