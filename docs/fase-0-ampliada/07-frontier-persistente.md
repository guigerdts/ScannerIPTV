# 07 — Frontier persistente y reanudación

**Estado: DISEÑADO / NO IMPLEMENTADO.** No existe frontier. La persistencia propuesta no se implementa en
esta intervención.

## 1. Requisitos

La frontier debe: guardar trabajos pendientes; registrar los en curso; recuperar interrumpidos; evitar
duplicados; controlar reintentos; registrar errores permanentes; impedir que una URL defectuosa se procese
indefinidamente; reanudar exploraciones; registrar cuándo se agotó un presupuesto.

## 2. Opciones de persistencia evaluadas

Restricciones reales: Termux/PRoot, aarch64, `CGO_ENABLED=0`, memoria y disco acotados, sin cloud. D6 ya fija
journal JSONL para validación.

| Opción | Ventajas | Problemas en este entorno | Veredicto |
|---|---|---|---|
| **JSONL append-only + snapshot/compactación** (stdlib) | Sin dependencias, auditable, compatible con D6, atómico con `internal/atomicfile` | Requiere compactación; un escritor único | **Recomendada** |
| SQLite con driver puro Go | Consultas cómodas, transacciones | Dependencia grande; binario y disco; driver a verificar | **Candidata** (solo si JSONL no alcanza) |
| bbolt | Transaccional, rápido | Dependencia; mmap; menos auditable a mano | **Rechazada por ahora** |
| Un archivo por tarea | Simple | Miles de archivos; difícil de compactar; inodos | **Rechazada** |
| Base de datos externa | Potente | Viola "sin backend propio" | **Rechazada** |

**Decisión de diseño (FD-07):** JSONL append-only para eventos + snapshot periódico + compactación, con
escritura atómica. Se reevalúa solo si las mediciones de Fase 1 bis muestran que no alcanza.

## 3. Modelo de eventos

Cada línea es un evento con `seq`, `ts`, `run_id`, `task_id`, `type`, `data`. Tipos mínimos:

| Evento | Datos | Efecto |
|---|---|---|
| `enqueue` | url canónica, profundidad, padre, proveedor, consulta | Alta de tarea |
| `lease` | worker, expira_en | Tarea en curso |
| `lease_expired` | — | Vuelve a `pending` |
| `fetched` | status, bytes, huella, tipo | Documento obtenido |
| `extracted` | nº referencias, huella | Extracción completada |
| `deferred` | motivo, reintento_en | Backoff |
| `failed_permanent` | causa | No se reintenta |
| `done` | resultado | Cierre |
| `skipped` | política | No se sigue |
| `budget_exhausted` | alcance, consumido | Corte registrado |
| `run_started` / `run_finished` | config, resumen | Ciclo de vida |

El snapshot resume el estado vigente para arranque rápido; el log permite auditar cómo se llegó.

## 4. Idempotencia

- `task_id` = hash(URL canónica + profundidad + configuración relevante).
- `enqueue` repetido del mismo `task_id` se ignora y se registra como duplicado con su procedencia extra.
- `lease` tiene TTL; un lease vencido reencola la tarea.
- `done`/`failed_permanent`/`skipped` son terminales: no se reencolan.
- Reintentos acotados por `attempt`; superado el máximo ⇒ `failed_permanent`.

## 5. Reanudación

Al iniciar una corrida sobre una frontier existente:

1. Leer snapshot (si existe) y reproducir eventos posteriores.
2. Reconstruir `pending`, `leased`, `retry_wait`.
3. Reencolar leases vencidos según `attempt`.
4. Conservar presupuesto consumido.
5. Continuar.

Criterio: no se reprocesa una tarea `done`; una tarea interrumpida se reintenta como máximo lo permitido.

## 6. Presupuestos persistentes

El consumo se registra por alcance (global, proveedor, dominio, corrida). Al reanudar no se reinicia el
contador. Un corte por presupuesto queda visible en el informe de cobertura.

## 7. Secretos y datos sensibles

- La frontier necesita la URL funcional para operar; puede contener parámetros sensibles.
- **FD-07.1:** el archivo operativo se escribe con permisos `0600`, fuera del journal y de los informes; el
  journal y los informes usan forma redactada + huella.
- **PR-07:** evaluar cifrado local (AES-GCM de stdlib con clave en variable de entorno) si el operador lo
  exige. No se adopta por defecto en esta fase.
- Nunca se registran credenciales Xtream en la frontier de descubrimiento: Xtream es modalidad B.

## 8. Compactación y corrupción

- Compactación periódica: snapshot atómico + nuevo log; el anterior se conserva hasta confirmar.
- Línea corrupta al final (corte de energía) se descarta con advertencia; líneas corruptas intermedias se
  aíslan y se reportan.
- Nunca se "repara" silenciosamente perdiendo tareas: lo no reconstruible se marca y se informa.

## 9. Concurrencia de escritura

- Un único escritor (el orquestador) serializa eventos; los workers envían resultados por canal.
- Evita locks distribuidos y condiciones de carrera.
- La lectura de trabajo se hace desde memoria, respaldada por la frontier.

## 10. Criterios de aceptación asociados

| Requisito | Verificación |
|---|---|
| RF-D07 Reanudación | P: matar proceso a mitad, reiniciar, no reprocesar `done` |
| RF-D03 Presupuesto | P: consumo persiste tras reanudar |
| RF-D04 Dedupe | P: `enqueue` repetido no duplica |
| RNF-02 Recursos | P: snapshot/compactación acotados |
| RNF-06 Redacción | P: journal sin secretos; archivo operativo `0600` |
| RNF-07 Cancelación | P: señal deja estado consistente |

## 11. Riesgos abiertos

- Crecimiento del log en corridas muy largas ⇒ mitigado por compactación; medir en Fase 1 bis.
- Coste de reconstrucción al arrancar ⇒ snapshot acota; medir.
- Decisión de cifrado local pendiente (`PR-07`).
