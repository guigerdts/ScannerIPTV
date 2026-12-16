# 14 — Estrategia de pruebas, riesgos y dependencias externas

**Estado: DISEÑADO / NO IMPLEMENTADO** para las pruebas nuevas. Las pruebas existentes están en verde
(21 paquetes `ok`); `make race` está bloqueado por entorno.

## 1. Capas de prueba

| Capa | Qué prueba | Herramienta | Evidencia |
|---|---|---|---|
| Unidad | Normalización de URLs, dedupe, máquinas de estado, presupuestos, redacción | `go test` | P |
| Componente | Frontier: alta, lease, expiración, reanudación, compactación | `go test` + temporales | P |
| Componente | Crawler: `robots.txt`, límites, redirecciones, ciclos | `httptest` | P |
| Componente | Extractor HTML: bien/mal formado, relativas, `base`, tamaño | fixtures | P |
| Integración | Proveedor simulado → frontier → crawler → extractor → ingesta | `httptest` local | P |
| Integración | Canal extraído → validación L0–L5 existente | fixtures `ffmpeg` en `t.TempDir()` | P |
| Seguridad | SSRF, redirecciones, cabeceras cross-origin, bombas, documentos gigantes | `httptest` dos orígenes | P |
| E2E mecánico | Corrida completa con proveedor simulado y servidor local | `httptest` | P |
| E2E real | Descubrimiento con proveedor real y validación sobre fuente accesible al operador | ejecución real | E |

## 2. Reglas de prueba

- **Determinismo:** reloj, aleatoriedad y orden inyectables; misma semilla ⇒ misma admisión.
- **Aislamiento:** temporales en `t.TempDir()` o `/tmp/opencode`, nunca en el worktree.
- **Sin secretos:** fixtures con credenciales falsas y verificación de que no aparecen en logs.
- **Sin red en pruebas unitarias:** todo local; la red real solo en E2E autorizado.
- **Reproducción de defectos:** cada defecto ⇒ prueba de regresión que falla antes y pasa después.
- **Cancelación:** prueba con señal simulada y verificación de estado reanudable.
- **Crash/restart:** matar el proceso a mitad de una tarea y reanudar sin reprocesar `done`.

## 3. Qué los mocks NO prueban

Los mocks locales demuestran mecánica, no producto:

- No prueban que un proveedor real devuelva resultados ni cierran **A-D1**.
- No prueban que una lista real sea descubrible sin `--input`.
- No prueban **A-D7** (extracción real) ni **A-D8** (validación multimedia real).
- No sustituyen la verificación sintáctica propia del M3U (la importación en un reproductor externo es
  opcional y no es criterio).
- No certifican titularidad, licencias ni autorización legal (**A-D9** es responsabilidad del usuario).
- No prueban legalidad ni disponibilidad de una fuente.
- No cierran **A-D6** (exportación de un canal descubierto y validado de verdad).

Cada eje se mide con su propia evidencia. Un test con `httptest` que simula un proveedor prueba el mecanismo
del proveedor, no el descubrimiento real. Un fixture de lista prueba el extractor, no la extracción sobre una
fuente descubierta. Un manifiesto sintético prueba el parser, no L5 sobre bytes reales de una fuente accesible.

**A-D1 no requiere derechos de redistribución ni L5.** Exigirlos convertiría un bloqueo de derechos o de
reproducción en un falso fallo de descubrimiento.

## 4. Matriz de seguridad a probar

| Caso | Esperado |
|---|---|
| URL a `127.0.0.1` | Bloqueada |
| URL a `10.0.0.0/8`, `192.168.0.0/16`, `169.254.169.254` | Bloqueada |
| IPv6 loopback/link-local | Bloqueada |
| Redirección a destino interno | Bloqueada y registrada |
| Redirección cross-origin con `Authorization` | Cabecera eliminada |
| Manifiesto HLS que apunta a loopback | Recurso secundario bloqueado |
| Documento de 100 MiB | Corte por tamaño |
| Documento comprimido expansivo | Corte por tamaño descomprimido |
| HTML con miles de enlaces | Corte por tope de referencias |
| URL con saltos de línea | Registro escapado |
| `robots.txt` con `Disallow` | Ruta no rastreada |
| Sitio que exige CAPTCHA | `access_forbidden`, sin evasión |

## 5. Riesgos

| ID | Riesgo | Prob. | Impacto | Mitigación |
|---|---|---|---|---|
| RT-01 | Dependencia HTML no ratificada o mal elegida | Media | Medio | Evaluación en F1 bis; `x/net/html` candidata; sin adopción ahora |
| RT-02 | Crawl satura memoria/disco del entorno | Media | Alto | Límites conservadores; streaming; cuotas |
| RT-03 | Ruido: millones de páginas sin listas | Alta | Alto | Embudo; priorización; dedupe temprano; presupuesto |
| RT-04 | Legalidad/ToS del descubrimiento | Media | Alto | `robots.txt`, ToS por proveedor, sin evasión, operador responsable |
| RT-05 | Contaminación de la salida | Media | Alto | D5 intacta; L5 obligatorio; no exportar por existir |
| RT-06 | Frontier inconsistente tras crash | Media | Medio | Event log + snapshot + lease TTL + pruebas |
| RT-07 | Fuga de secretos en URLs/frontier | Media | Alto | Redacción; archivo `0600`; cifrado a decidir |
| RT-08 | Proveedores caídos o con cuota agotada | Alta | Medio | Aislamiento; cobertura transparente; sustituibilidad |
| RT-09 | Falsos positivos de extracción | Media | Medio | Detección por contenido; validación; descartes trazados |
| RT-10 | Coste de ffprobe | Alta | Alto | Solo L4; semáforo; embudo L0–L3 |
| RT-11 | Deriva de especificación vs implementación | Media | Alto | Segunda auditoría; estado `[DISEÑADO]` explícito |
| RT-12 | Determinismo aparente | Media | Medio | Semilla y orden inyectables; pruebas |

## 6. Dependencias externas

| Dependencia | Uso | Estado | Condición de adopción |
|---|---|---|---|
| Go stdlib (`net/http`, `net/url`, `crypto/*`) | Base | `[IMPLEMENTADO]` | — |
| `golang.org/x/net/html` | Parseo HTML | **No adoptada** | Ratificar versión/licencia/tamaño/CGO/Termux |
| `golang.org/x/net/html/charset` + `x/text` | Charset | **No adoptada** | Solo si se necesita; evalúa delta |
| APIs de búsqueda | Proveedores | **No verificadas** | Documentación oficial + Context7 + ToS |
| APIs de repositorios | Proveedores | **No verificadas** | Cuota/auth/ToS oficiales |
| RFC 9309 (`robots.txt`) | Política | Referencia normativa | Implementación propia acotada |
| ffmpeg/ffprobe 9.0.2 | L4/L5 | `[IMPLEMENTADO]` | Ya presente en el entorno |
| Persistencia JSONL | Frontier | Diseño | Stdlib; sin dependencia |
| SQLite/Bolt | Alternativa | **No adoptada** | Solo si JSONL no alcanza; justificar |

Ninguna dependencia se añade en esta intervención (`SPEC.md` §32).

## 7. Riesgo legal y ético

- Disponibilidad pública ≠ autorización de redistribución.
- El operador es responsable del uso; el sistema no puede garantizar licencias de terceros.
- El descubrimiento se limita a recursos públicos y respeta `robots.txt`/ToS.
- No se implementa evasión de ningún control.
- Los canales sin evidencia de funcionalidad no se exportan (D5 + L5).
