# 16 — Plan de fases posteriores y registro de pendientes

> **ESTADO HISTÓRICO (plan 2026-12-14).** Este documento conserva el plan y los estados tal como se
> redactaron entonces; las filas marcadas «Pendiente» reflejan esa fecha y no el estado actual.
>
> **ESTADO VIGENTE (2026-12-16).** F1 bis fue aprobada (2026-12-14); F2 bis, F3 bis y F4 bis están
> implementadas y validadas; A-D1, A-D7 y A-D8 quedaron verificados con corridas reales (informe
> 2026-12-15). W3U es formato no soportado sin bloquear el cierre; A5 se verificó en local (URLs remotas y
> Xtream) y la ejecución contra fuentes externas queda a cargo del operador. La comprobación en un
> reproductor externo es opcional y no es criterio de aceptación.

## 1. Plan de fases

| Fase | Objetivo | Entregables | Puerta de salida | Estado |
|---|---|---|---|---|
| **F0 v1** | Entorno, D1–D8, arquitectura, trazabilidad | `docs/fase-0/` | Ratificada | Cerrada |
| **F0 ampliada** | Fundamentos del descubrimiento | `docs/fase-0-ampliada/` | 25 contenidos cubiertos; segunda auditoría sin contradicciones críticas | **Cerrada (corrección 2026-12-14)** |
| **F1 v1** | Contratos de validación | `docs/fase-1/` | Aprobación formal **DEMOSTRADA** (2026-12-13) | Cerrada |
| **F1 bis** | Contratos de descubrimiento | `DiscoveryProvider`, `SourceKind` extendido, enums de fuente, esquemas de frontier/procedencia, gramática CLI, ratificación de dependencia HTML | Revisión de contratos aprobada por el propietario | Cerrada (aprobada 2026-12-14) |
| **F2 bis** | Motor de descubrimiento MVP | Proveedores + crawler + frontier + extractor + procedencia | Pruebas P de mecánica en verde; aislamiento de fallos | Cumplida (implementada y probada) |
| **F3 bis** | Integración con validación | Candidatos → L0–L5 → D5 → M3U; informes | E2E mecánico; sin regresiones en validación existente | Cumplida (implementada y probada) |
| **F4 bis** | Validación real y endurecimiento | Evidencia E con proveedor y fuente reales; cobertura; seguridad | A-D1, A-D7 y A-D8 evaluados **por separado**; A-D9 como advertencia de responsabilidad | Cumplido (2026-12-15) |

## 2. Reglas de avance

- No se inicia F1 bis sin esta F0 ampliada completa y coherente.
- No se escribe código de descubrimiento hasta que F1 bis esté aprobada.
- Cada fase conserva la validación existente intacta.
- Una fase no se cierra con defectos críticos ni con pruebas fallidas.
- Los mocks no cierran criterios de aceptación reales.
- D5 no se modifica para "facilitar" una fase.

## 3. Registro de pendientes

| ID | Pendiente | Tipo | Bloquea | Decisión necesaria |
|---|---|---|---|---|
| PR-01 | Aprobación formal de Fase 1 v1 | Histórico | — | **RESUELTO 2026-12-14**: aprobada 2026-12-13; evidencia en §5 |
| PR-02 | Ratificación de `golang.org/x/net/html` | Dependencia | F1 bis | Evaluar versión/licencia/tamaño/CGO/Termux |
| PR-03 | Charset (`x/net/html/charset` + `x/text`) | Dependencia | F1 bis | Solo si se requiere decodificación |
| PR-04 | Proveedores concretos y sus ToS/cuotas | Externo | F1 bis | Verificar con docs oficiales/Context7 |
| PR-05 | Formato de persistencia definitivo | Diseño | F1 bis | JSONL vs SQLite si no alcanza |
| PR-06 | Nombres de comandos y claves | Diseño | F1 bis | Justificar coherencia |
| PR-07 | Cifrado de frontier | Seguridad | F1 bis | ¿AES-GCM local o `0600` documentado? |
| PR-08 | Algoritmo de normalización IDN | Diseño | F1 bis | ¿Aceptar IDN? ¿Con qué módulo? |
| PR-09 | W3U | Externo | Fase posterior | Sin spec verificable, no se implementa |
| PR-10 | A5 (URLs remotas y Xtream) | Operador | F4 bis | Alcance local implementado y probado con servidores propios; ejecución contra fuentes externas autorizadas a cargo del operador; sin reproductor externo como criterio |
| PR-11 | Verificación sintáctica propia del M3U | Propia | F4 bis | Contrato de salida propio; sin dependencia de reproductor |
| PR-12 | Cobertura mínima aceptable de descubrimiento | Producto | F4 bis | Definir umbral además de "≥ 1" |
| PR-13 | `AllowLocalDir` sin uso | Código | F1 bis | Implementar siembra por directorio o eliminar la promesa |
| PR-14 | Deriva documental futura | Proceso | Continuo | Reauditar tras cada fase |

### 3.1 Dependencias externas por criterio (no mezclarlas)

| Criterio | Qué necesita para cerrarse | Qué NO necesita | Riesgo de mezclarlo |
|---|---|---|---|
| A-D1 Descubrimiento | Un proveedor de descubrimiento real permitido (repo/página/directorio/búsqueda) y ejecución registrada | Validación multimedia, reproductor, derechos de redistribución | Declarar "no hay descubrimiento" cuando falla la reproducción |
| A-D7 Extracción | Una fuente descubierta que sea lista/catálogo parseable | Reproducción del canal | Confundir extracción con validación |
| A-D8 Validación | Bytes reales de una fuente a la que el operador está autorizado a acceder | Redistribución permitida | Bloquear A-D8 por derechos |
| A-D9 Responsabilidad | Advertencia oficial y exportación regida solo por D5/L5 | Código nuevo | Confundir validez técnica con autorización legal |

Cada criterio se cierra con su propia evidencia. Un mock nunca cierra A-D1.

## 4. Trazabilidad de esta intervención

| Documento | Acción |
|---|---|
| `SPEC.md` | Reescrito a v2 (sustituye v1; descubrimiento como núcleo) |
| `docs/historico/SPEC-v1-original-2026-12-13.md` | Copia verbatim de v1 |
| `docs/historico/README.md` | Contexto de la copia histórica |
| `docs/fase-0-ampliada/*` | Nuevos (este conjunto) |
| `README.md` | Alcance, definición y estado alineados a v2 |
| `AGENTS.md` | Reglas de alcance/descubrimiento alineadas a v2 |
| `docs/auditoria/2026-12-14-informe-auditoria-producto.md` | Addendum de cierre de la auditoría |
| `docs/auditoria/2026-12-14-propuesta-cambio-spec.md` | Addendum: propuesta aceptada |
| `odd/tasks/fase-2-arquitectura-base.md` | Histórico; no se altera; su `L1` contiene la declaración de aprobación de Fase 1 usada como evidencia |

## 5. Estado de aprobación de Fase 1

**APROBACIÓN FORMAL DE FASE 1: DEMOSTRADA (2026-12-13).**

Evidencia primaria: mensaje del propietario registrado por Engram el 2026-12-13 a las 21:21:27, que abre la
Fase 2 y declara: *"La Fase 1 está formalmente APROBADA por el usuario."* El mismo mensaje autoriza
implementar *"exactamente los contratos aprobados de `docs/fase-1/01-contratos.md`"*.

Secuencia: 20:27 D1–D8 ratificadas → 20:39 Fase 1 entregada → 21:13 auditoría B1–B12 cerrada con estado
"pendiente de aprobación" → 21:21 aprobación formal y apertura de Fase 2.

Se aprobaron los tres documentos de `docs/fase-1/` en revisión 2 sobre D1–D8. La aprobación fue definitiva;
las condiciones del mensaje (sin `git init`, sin tocar `SPEC.md`, sin dependencias) rigen la ejecución de
Fase 2, no condicionan la aprobación.

Las líneas "pendientes de aprobación" de `docs/fase-1/01` y del README reflejaban el estado de las 21:13,
ocho minutos antes. No eran una denegación: se conservan como historia y se anotan como desactualizadas.

**No es** aprobación de Fase 1 bis (contratos de descubrimiento); Fase 1 bis fue aprobada por el
propietario el 2026-12-14.

## 6. Próxima intervención recomendada (actualizada 2026-12-16)

1. No hay fases de descubrimiento pendientes: F1 bis, F2 bis, F3 bis y F4 bis están cerradas o cumplidas.
2. Mantener la evidencia de corridas reales y la documentación de vigencia al día; la ejecución contra
   fuentes externas autorizadas y cualquier comprobación opcional en un reproductor externo corresponde al
   operador.
3. Cualquier ampliación de alcance requiere orden independiente del propietario.
