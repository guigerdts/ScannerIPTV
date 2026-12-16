# Fase 0 ampliada — Fundamentos del descubrimiento autónomo

> **ESTADO HISTÓRICO de diseño (2026-12-14).** Este directorio conserva los fundamentos de diseño del
> descubrimiento y su texto original. **ESTADO VIGENTE (2026-12-16):** la capa de descubrimiento está
> implementada y validada con corridas reales el 2026-12-15 (A-D1, A-D7, A-D8); W3U es formato no
> soportado; la verificación de salida es propia; el estado vigente está en `README.md` y `SPEC.md` §31.

**Estado histórico: DISEÑADO / NO IMPLEMENTADO.** Estos documentos diseñan el producto definido por `SPEC.md` v2.
No existe código de descubrimiento, crawl, proveedores ni frontier. Nada de lo aquí descrito puede
presentarse como terminado hasta que exista código y pruebas que lo demuestren.

- **Norma vigente:** `SPEC.md` v2 (sustituye la v1; copia histórica en
  `docs/historico/SPEC-v1-original-2026-12-13.md`, sha256 `6da42f65…3790`).
- **Autorización:** el propietario aprobó el cambio de alcance el 2026-12-14 (ver `SPEC.md` encabezado y
  §23). La autorización cubre documentación, no implementación.
- **Alcance de esta fase:** dejar resueltos los fundamentos del descubrimiento **antes** de tocar código.
- **Regla de honestidad:** toda capacidad nueva figura como `[DISEÑADO / NO IMPLEMENTADO]`. La validación
  existente conserva su estado `[IMPLEMENTADO]` y no se reescribe.

## Orden de lectura

1. `01-identidad-y-alcance.md` — qué es el producto, para quién, qué queda fuera, cómo se mide el éxito.
2. `02-arquitectura-conceptual.md` — capas, integración con la validación existente, separación de
   operaciones.
3. `03-motor-y-proveedores.md` — motor de descubrimiento y contrato de proveedores.
4. `04-crawler.md` — crawler controlado, límites, `robots.txt`, política de acceso.
5. `05-parser-html.md` — evaluación del parser de documentos web.
6. `06-descubrimiento-recursivo.md` — qué referencias se siguen y cuáles no.
7. `07-frontier-persistente.md` — cola durable, reanudación, idempotencia.
8. `08-procedencia.md` — trazabilidad de cada hallazgo.
9. `09-modelo-datos-estados-dedupe.md` — entidades, estados independientes, deduplicación.
10. `10-evaluacion-d1-d8.md` — evaluación individual de D1–D8.
11. `11-seguridad.md` — superficie de ataque ampliada y controles.
12. `12-limites-cli-configuracion.md` — límites operativos, CLI y configuración.
13. `13-salidas-requisitos-aceptacion.md` — resultados, requisitos y criterios de aceptación.
14. `14-pruebas-riesgos-dependencias.md` — estrategia de pruebas, riesgos y dependencias externas.
15. `15-matriz-reutilizacion-fases.md` — reutilización de Fase 1–3 componente por componente.
16. `16-plan-fases-y-pendientes.md` — fases posteriores y registro de pendientes.

## Matriz de cobertura de los 25 contenidos exigidos

La orden maestra (§11) exige 25 contenidos. Esta tabla prueba que ninguno falta.

| # | Contenido exigido | Dónde está |
|---|---|---|
| 1 | Definición oficial del producto | `01` §1 |
| 2 | Alcance y exclusiones | `01` §2 |
| 3 | Arquitectura conceptual | `02` §2–§4 |
| 4 | Arquitectura del descubrimiento | `02` §3, `03` §2–§3, `04` §2 |
| 5 | Contrato de proveedores | `03` §4 |
| 6 | Diseño del crawler | `04` §2–§6 |
| 7 | Diseño de frontier persistente | `07` §2–§6 |
| 8 | Diseño de procedencia | `08` §2–§5 |
| 9 | Modelo de fuentes | `09` §3 |
| 10 | Modelo de canales | `09` §4 |
| 11 | Modelo de estados | `09` §5 |
| 12 | Modelo de deduplicación | `09` §6 |
| 13 | Integración con L0–L5 | `02` §5, `09` §5.4 |
| 14 | Política D5 revisada | `10` (D5), `13` §2 |
| 15 | Modelo de seguridad | `11` §1–§6 |
| 16 | Límites operativos | `12` §1 |
| 17 | Diseño de CLI | `12` §3 |
| 18 | Diseño de configuración | `12` §4 |
| 19 | Modelo de resultados | `13` §1 |
| 20 | Requisitos funcionales | `13` §3 + `SPEC.md` §20 |
| 21 | Requisitos no funcionales | `13` §4 + `SPEC.md` §21 |
| 22 | Criterios de aceptación | `13` §5 + `SPEC.md` §22 |
| 23 | Estrategia de pruebas | `14` §1–§4 |
| 24 | Riesgos y dependencias externas | `14` §5–§7 |
| 25 | Plan de fases posteriores | `16` §1 |

## Convenciones

- **IDs normativos:** los requisitos funcionales (`RF-Dxx`), no funcionales (`RNF-xx`) y criterios de
  aceptación (`A-Dx`) viven en `SPEC.md` §20–§22. Estos documentos los elaboran; no crean una segunda
  fuente de verdad.
- **IDs de diseño:** `FD-xx` (decisión de diseño) y `PR-xx` (pendiente de ratificación) son locales a esta
  fase y no son normativos.
- **Método de verificación:** `P` prueba automatizada, `R` revisión reproducible, `E` evidencia de ejecución
  real contra una fuente o proveedor real y permitido (público o autorizado según el criterio). `E` **no**
  puede sustituirse con mocks. Para A-D1, `E` es el hallazgo obtenido por un proveedor de descubrimiento real;
  no exige derechos de redistribución ni validación multimedia.
- **Defaults numéricos:** son propuestas conservadoras a ratificar en Fase 1 bis; no son constantes ocultas.
- **Secretos:** ningún documento registra credenciales, tokens ni URLs sensibles sin redactar.

## Límite de esta fase

Estos documentos **no** autorizan a escribir código, añadir dependencias, cambiar interfaces ejecutables ni
iniciar la Fase 1 revisada. La siguiente intervención requiere una orden independiente (`SPEC.md` §32).
