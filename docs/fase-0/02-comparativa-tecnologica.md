# Fase 0 — Comparativa tecnológica

Los tres stacks fueron evaluados con las mismas pruebas en esta máquina. Ninguno se elige por preferencia:
la recomendación se deriva de los números y de los requisitos del proyecto.

## 1. Medición común

| Métrica | Python 3.13 | Node 22 | Go 1.27 |
|---|---|---|---|
| Arranque de proceso (mediana) | 58,7 ms | 53,3 ms | 35,8 ms |
| RSS mínimo | 10,5 MB | 32,7 MB | 10,7 MB |
| 100.000 tareas concurrentes vacías | 735 ms / 101 MB | 56 ms / 70 MB | 44,6 ms / 2,2 MB |
| Parse de lista M3U de 20.000 entradas | 27 ms | 32 ms | 10 ms |
| Binario/artefacto distribuible | requiere venv + paquetes | requiere node_modules | 1,7 MB estático |
| Gestión de dependencias | `pip` bloqueado; `uv` funciona (5,2 s para httpx) | npm funcional (0,88 s registry) | módulos; stdlib suficiente |
| Cancelación por tarea | `asyncio.Task.cancel` (cooperativa) | `AbortController` | `context.Context` (propagación nativa) |
| Timeouts por fase HTTP | httpx: connect/read/write/pool (verificado en Context7) | undici: headers/body | `http.Transport` + `context` |
| Límite de conexiones por host | httpx `Limits` global; por host requiere semáforo propio | pool global; por host manual | semáforo propio (trivial) |
| XMLTV / XML | `xml.etree` (stdlib) | sin parser XML en stdlib | `encoding/xml` (stdlib) |
| Pruebas | pytest (excelente DX) | node:test/vitest | `go test` + golden + `httptest` |
| Servidor HTTP de prueba | `http.server`/aiohttp | `http.createServer` | `net/http/httptest` |

## 2. El dato que relativiza el rendimiento

El trabajo real por canal es: espera de red + validación de manifiesto + **una invocación de ffprobe**.
El costo dominante medido es ffprobe (240 ms, 30 MB) y la ventana L5 (6,3 s). La CPU del lenguaje es un
porcentaje menor del total.

Por lo tanto: **el rendimiento del lenguaje no es el criterio decisivo**. Lo decisivo es el modelo de
concurrencia/cancelación, el despliegue en Termux y el costo de mantenimiento.

Aun así, Go gana las tres métricas medidas de forma clara, y su ventaja (2,2 MB y 44 ms para 100k tareas)
describe exactamente la forma del problema: muchas tareas de red independientes con cancelación.

## 3. Evaluación por criterio

Escala: ++ fuerte, + aceptable, − débil.

| Criterio | Python | Node | Go |
|---|---|---|---|
| Rendimiento CPU | − | + | ++ |
| Consumo de memoria | + | − | ++ |
| Modelo de concurrencia | + (asyncio) | + (event loop) | ++ (goroutines + context) |
| Soporte de protocolos | ++ (vía ffprobe y librerías maduras) | + | + (vía ffprobe; manifiestos propios) |
| Mantenimiento a largo plazo | ++ (código expresivo, menos líneas) | + (TS + toolchain extra) | + (más verboso, stdlib estable) |
| Compatibilidad Termux | + (venv obligatorio) | + (node_modules, runtime externo) | ++ (binario único, cero runtime) |
| Facilidad de pruebas | ++ (pytest) | + | + (`go test`, `httptest`) |
| Ausencia de dependencias | − | − | ++ (stdlib suficiente) |

## 4. Riesgos específicos por stack

**Python**
- `pip` del sistema bloqueado → venv obligatorio en cada instalación (verificado que `uv` lo resuelve bien).
- 101 MB para 100k tareas: irrelevante con concurrencia real (8–32), pero indica mayor costo por tarea.
- Ventaja real: es el stack más rápido para iterar y el que mejor soporta pruebas y parsing.

**Node**
- RSS base 32,7 MB sin hacer nada: el peor de los tres en un dispositivo con swap activo.
- TypeScript añade un paso de build en Termux; JS puro pierde tipado, que el requisito R12 exige.
- Ventaja real: event loop eficiente y ecosistema HTTP/streaming amplio.

**Go**
- Ecosistema HLS/DASH menos uniforme: gohlslib existe (verificado en Context7) pero es un cliente
  en Go, con 543 fragmentos de código; es un cliente y muxer completo, más de lo necesario para validar.
- Verbosidad: más líneas para el mismo comportamiento; el tipado y `go test` lo compensan.
- Riesgo de toolchain: el `go` presente es `android/arm64` de Termux. Se verificó que compila y ejecuta
  dentro de PRoot; si se reconstruye el entorno, hay que reconfirmarlo.

## 5. Recomendación

**Go 1.27, con biblioteca estándar como base y ffprobe como sonda externa.**

Justificación en orden de peso:

1. **Concurrencia y cancelación nativas** (`context`, goroutines, `sync.Semaphore`): el requisito R8 pide
   cancelación segura, detección de tareas sin progreso y límites por host. En Go es el modelo idiomático;
   en Python/Node hay que construirlo encima.
2. **Despliegue en Termux sin runtime**: un binario estático de ~2 MB elimina venv, node_modules y las
   roturas de dependencias en un entorno PRoot con disco al 97 %.
3. **Memoria**: 10,7 MB base frente a 32,7 MB de Node, con swap en uso en el dispositivo.
4. **Facilidad para cumplir R12 sin dependencias**: XMLTV (`encoding/xml`), JSON (`encoding/json`),
   HTTP/TLS (`net/http`), pruebas (`httptest`) están en la stdlib. Menos superficie de licencias y auditoría.

**Lo que NO justifica la elección:** la velocidad de CPU. Con ffprobe dominando el perfil, Python habría
sido suficiente en rendimiento puro. La decisión se apoya en operación, concurrencia y dependencias.

**Contrapropuesta honesta:** si la prioridad del usuario fuera velocidad de desarrollo y comodidad de
pruebas por encima del despliegue, **Python + uv + httpx** es la alternativa defendible (timeouts por fase
y límites de pool verificados en Context7). Queda registrada como alternativa formal en D1.

## 6. Consecuencia si se ratifica Go

- Sin dependencias externas en el motor; solo `ffprobe` como proceso.
- Sin CGO (`CGO_ENABLED=0`) para binario estático portable.
- Configuración en JSON (stdlib) o flags; sin parser TOML/YAML externo.
- Persistencia en JSONL (stdlib); SQLite queda diferido porque requiere driver externo.
