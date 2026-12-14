# Documentos históricos

Esta carpeta conserva, **verbatim y sin edición**, versiones normativas anteriores del proyecto. No se
modifican: su propósito es permitir auditar qué se especificó, cuándo y con qué hash.

## `SPEC-v1-original-2026-12-13.md`

- **Qué es:** `SPEC.md` original, la especificación maestra con la que se implementaron las Fases 0–3.
- **Qué definía:** un **validador/depurador de fuentes IPTV que el usuario aporta** (archivo, URL o catálogo
  Xtream). Recibía entradas, validaba multimedia real (L0–L5) y publicaba un M3U depurado.
- **SHA-256:** `6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790`
- **Fecha de referencia:** 2026-12-13 (fecha de ratificación de Fase 0; hash re-verificado el 2026-12-14).
- **Estado:** implementado y probado localmente como validador de fuentes suministradas (Fases 2–3); la
  validación externa con fuentes reales quedó bloqueada por falta de fuente autorizada. **No fue un
  fracaso:** cumplió la especificación que tenía.

## Relación con la versión vigente

El 2026-12-14 el propietario aprobó expresamente **ampliar y transformar** el producto: la nueva definición
incorpora el **descubrimiento autónomo de fuentes en Internet** como capacidad central, y mantiene el
análisis de fuentes aportadas como modalidad **complementaria**. Por eso:

- `SPEC.md` (vigente) **sustituye** la definición anterior y lo declara al inicio.
- Esta copia permite entender que la especificación original definía un validador, que se implementó, y que
  el propietario decidió ampliar el alcance de forma explícita.
- La nueva capacidad de descubrimiento está marcada como **DISEÑADA / NO IMPLEMENTADA**: no se presenta como
  si ya existiera.

No se borró ni falsificó ningún registro histórico. La trazabilidad de Fase 0–3 permanece en
`docs/fase-0/`, `docs/fase-1/`, `odd/tasks/` y `README.md` §14/§18.
