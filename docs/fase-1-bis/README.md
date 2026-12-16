# Fase 1 bis — Contratos del motor de descubrimiento

> **ESTADO HISTÓRICO de diseño (2026-12-14).** Los documentos de este directorio son contratos de diseño
> previos a la implementación y conservan su texto original. **ESTADO VIGENTE (2026-12-16):** Fase 1 bis
> fue aprobada por el propietario el 2026-12-14; Fases 2 bis y 4 se implementaron y validaron con corridas
> reales el 2026-12-15 (A-D1, A-D7, A-D8). El estado vigente está en `README.md`, `SPEC.md` §31 y
> `docs/operatividad/2026-12-15-bloqueos-externos.md`.

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO (histórico).** Este directorio contiene contratos, no código.
No existe motor de descubrimiento, proveedor, crawler, frontier ni extractor.

## Lectura recomendada (orden)

| Doc | Contenido |
|---|---|
| `01-dominio.md` | Entidades, siete ejes de estado, invariantes I-D1…I-D13 |
| `02-proveedores.md` | Contrato de proveedores, capacidades, cuotas, PR-04 |
| `03-crawler.md` | Canonicalización, IDN (PR-08), acceso, límites propuestos |
| `04-extractor.md` | HTML/charset (PR-02, PR-03), W3U reconocido-sin-extraer |
| `05-frontier-persistencia.md` | JSONL (PR-05), `task_id`, lease, cifrado (PR-07) |
| `06-procedencia-dedupe.md` | `ProvenanceRecord`, `ReferenceEdge`, dedupe por eje |
| `07-integracion-validador.md` | Frontera descubrimiento/validación, `SourceKind=discovered` |
| `08-cli-config.md` | `discover`, `discovery.*`, precedencia (PR-06) |
| `09-matriz-tdd.md` | Pruebas contractuales por nivel y por contrato |
| `10-matrices.md` | Matrices de errores, seguridad y trazabilidad |
| `11-tickets.md` | Tickets de implementación F2B con criterios de aceptación |
| `12-adr.md` | Decisiones arquitectónicas (ADR-001…ADR-010) |
| `13-gga.md` | Revisión GGA del código existente (baseline) |
| `14-informe.md` | Informe final, control de integridad, próximos pasos |
| `15-cierre-contractual.md` | Cierre C-01…C-12, 10 puntos, ratificaciones e integridad |

## Estado de las incógnitas

PR-02, PR-03, PR-05, PR-06, PR-07 y PR-08 **resueltas**; PR-04 y PR-13 **resueltas como no bloqueantes**.
Detalle en `14-informe.md` §3.

## Precedencia normativa

`SPEC.md` v2 > decisiones ratificadas del propietario (incluida la orden de Fase 1 bis) > Fase 0 ampliada >
contratos de Fase 1 v1 > ADR > histórico.
