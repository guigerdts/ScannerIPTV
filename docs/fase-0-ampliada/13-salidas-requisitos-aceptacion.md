# 13 — Salidas, requisitos y criterios de aceptación

**Estado: DISEÑADO / NO IMPLEMENTADO** para las salidas y requisitos nuevos. La exportación M3U y D5
existentes están `[IMPLEMENTADO]`.

## 1. Modelo de resultados

### 1.1 Salida principal

`ListaIPTV.m3u` — M3U extendido UTF-8, publicación atómica (temp → re-parse → verificación de pares
`#EXTINF`/URL → rename). Solo canales que alcanzaron el estado permitido por D5. URL íntegra byte a byte.
Orden determinista.

La procedencia **no** se incrusta en el M3U: se conserva en salidas auxiliares para no romper compatibilidad
con reproductores.

### 1.2 Salidas auxiliares

| Salida | Contenido | Formato |
|---|---|---|
| Informe de descubrimiento | Proveedores, consultas, páginas, hallazgos, fallos, cobertura | JSON |
| Registro de fuentes | Fuentes con estado, profundidad, procedencia | JSONL |
| Catálogo consolidado | Canales con estado, fuentes y validación | JSON |
| Informe de validación | L0–L5 por canal, estados, advertencias | JSON |
| Registro de descartes | Candidatos descartados con motivo | JSONL |
| Estadísticas de cobertura | Conteos por proveedor/estado/motivo | JSON |
| XMLTV | EPG cuando exista | XML |

Todas redactadas por denegación; nunca contienen credenciales.

### 1.3 Reglas de exportación

- Default: solo `functional` (D5).
- `--include-warnings`: añade `functional_with_warnings`.
- `--strict`: solo `functional`.
- `indeterminate` nunca se exporta, ni con flags.
- Un canal descubierto no se exporta por existir: debe alcanzar L5 y el estado permitido (A-D6).
- No se declara compatibilidad universal sin prueba con reproductor externo real.

## 2. Política D5 (revisada: se conserva)

| Modo | Exporta | No exporta |
|---|---|---|
| Default | `functional` | resto |
| `--include-warnings` | `functional`, `functional_with_warnings` | resto |
| `--strict` | `functional` | `functional_with_warnings` y resto |

`unstable`, `unavailable`, `auth_error`, `format_error`, `network_error`, `incompatible` e `indeterminate`
nunca se exportan por defecto. La advertencia `metadata` no cambia estado (regla existente). La advertencia
`playback` puede degradar según `docs/fase-1/02`.

**No se cambia la semántica de `functional`, `functional_with_warnings` ni `indeterminate`.**

## 3. Requisitos funcionales (elaboración de `SPEC.md` §20)

`SPEC.md` §20 es la fuente normativa; esta tabla añade el diseño asociado y la verificación concreta, sin
crear IDs nuevos.

| ID | Diseño asociado | Verificación concreta |
|---|---|---|
| RF-D01 | Motor + proveedores + CLI sin `--input` | P: proveedor simulado local; E: proveedor autorizado |
| RF-D02 | Registro de proveedores | R: alta sin tocar núcleo; P: fallo aislado |
| RF-D03 | Crawler con presupuestos | P: corte en profundidad/presupuesto con motivo |
| RF-D04 | Dedupe URL+huella; ciclos | P: repetido no se reprocesa |
| RF-D05 | `robots.txt` + política | P: servidor local con `Disallow`; R: ToS |
| RF-D06 | Extractor HTML | P: fixtures bien/mal formados, relativas, `base` |
| RF-D07 | Frontier durable | P: kill/restart sin reprocesar `done` |
| RF-D08 | Procedencia | P: 10 preguntas respondidas por hallazgo |
| RF-D09 | Seis máquinas de estado | P: fuente fallida no altera canales |
| RF-D10 | H1–H9 separados | P: 200 no produce `functional`; lista no produce `functional` |
| RF-D11 | Validación L0–L5 existente | P: canal descubierto pasa por la misma escalera |
| RF-D12 | D5 conservada | P: matriz de exportación |
| RF-D13 | Dedupe de fuentes | P: endpoints distintos no se fusionan |
| RF-D14 | Dedupe de canales con procedencia | P: dos fuentes conservadas |
| RF-D15 | Exportación atómica | P: temp→re-parse→rename; nunca truncado |
| RF-D16 | Modalidad manual | P: `--input` sigue funcionando |
| RF-D17 | Repetición | E: segunda corrida amplía cobertura |
| RF-D18 | Registro de descartes | P: 100 % con motivo |

## 4. Requisitos no funcionales (elaboración de `SPEC.md` §21)

| ID | Métrica concreta |
|---|---|
| RNF-01 | Corre en Termux/Ubuntu sin cloud; `CGO_ENABLED=0` |
| RNF-02 | Memoria/disco bajo límites de §`12`; prueba con documento máximo |
| RNF-03 | Misma config+semilla ⇒ misma admisión y decisiones |
| RNF-04 | 0 solicitudes a rangos SSRF; 100 % redirecciones revalidadas |
| RNF-05 | Recurso protegido no se fuerza; proveedor bloqueado se registra |
| RNF-06 | 0 secretos en journal/informes; frontier `0600` |
| RNF-07 | Señal deja estado consistente y reanudable |
| RNF-08 | Progreso y cobertura reales, sin porcentajes inventados |
| RNF-09 | Nuevo proveedor/extractor sin cambios en núcleo |
| RNF-10 | Pruebas reproducibles con fixtures; integración real solo autorizada |

## 5. Criterios de aceptación

### 5.1 Conservados de v1 (modalidad B)

Se mantienen los criterios de la especificación v1 §18 en lo relativo a ejecución local, detección por
contenido, formatos, URLs byte a byte, validación real, reintentos, listas grandes, publicación atómica,
XMLTV auxiliar, importación en reproductor externo y ausencia de capacidades sin evidencia. Siguen abiertos
A4 (W3U, sin especificación verificable), A5/A17 (validación externa, sin fuente autorizada) y A16
(compatibilidad con reproductor externo, sin reproductor independiente en el entorno).

### 5.2 Nuevos de descubrimiento

| ID | Criterio medible | Evidencia mínima |
|---|---|---|
| A-D1 | Descubre autónomamente ≥ 1 fuente IPTV real con un proveedor real permitido, sin `--input` y sin mock | E: registro con proveedor, consulta, fecha, referencia pública, URL extraída, evidencia del mecanismo y resultado de detección/extracción |
| A-D2 | Expande referencias hasta el límite y se detiene con motivo | P + E |
| A-D3 | Distingue y registra H1–H9 sin colapsarlos | P |
| A-D4 | Respeta `robots.txt`/ToS y no evade controles | P + R |
| A-D5 | Conserva procedencia y descartes redactados | P |
| A-D6 | Solo exporta canales con L5 bajo D5 | P |
| A-D7 | Extrae canales reales de una fuente descubierta parseable | E: canales con URL íntegra y metadatos |
| A-D8 | Valida media real (L5) sobre bytes de una fuente a la que el operador está autorizado a acceder | E: avance de media medido |
| A-D9 | Registra derechos/condiciones y no exporta sin permiso de redistribución | R + registro |

**Independencia (obligatoria):**

| Eje | Criterio | No se demuestra con |
|---|---|---|
| Descubrimiento | A-D1 | Extracción, L5, reproductor o derechos |
| Extracción | A-D7 | Reproducción del canal |
| Validación | A-D8 | Importación en reproductor |
| Reproductor | A16 (v1) | Derechos de redistribución |
| Derechos | A-D9 | Código o mocks |

**Regla de evidencia:** los mocks locales demuestran mecánica (P), **no** aceptación de descubrimiento real
(E). A-D1 no se cierra con un proveedor simulado ni con una lista aportada. Se cierra con un proveedor de
descubrimiento real permitido y el registro completo del hallazgo. A-D1 **no** requiere derechos de
redistribución, L5 ni reproductor: exigirlos mezclaría cinco criterios distintos. Mientras no haya proveedor
real disponible, A-D1 queda `[BLOQUEADO]` por dependencia externa, no "cumplido" ni "fallido".

**W3U:** una referencia W3U descubierta se reconoce y registra como `unsupported_format`; no se extrae ni se
declara funcional mientras el parser siga bloqueado.

## 6. Criterios que no pueden cerrarse hoy

| Criterio | Motivo | Estado |
|---|---|---|
| A4 W3U | Sin especificación verificable | `[BLOQUEADO]` |
| A5 validación externa | Sin fuente autorizada | `[BLOQUEADO]` |
| A17 reproducción real | Sin fuente autorizada | `[BLOQUEADO]` |
| A16 compatibilidad de reproductor | Sin reproductor independiente en el entorno | `[BLOQUEADO]` |
| A-D1 descubrimiento real | Sin código y sin proveedor real ejecutable | `[BLOQUEADO]` |
| A-D7 extracción real | Depende de A-D1 | `[BLOQUEADO]` |
| A-D8 validación real | Sin fuente real accesible para el operador | `[BLOQUEADO]` |
| A-D9 derechos | Requiere revisión del operador | `[PENDIENTE]` |
| A-D6 con canal descubierto real | Depende de A-D1 y A-D8 | `[BLOQUEADO]` |

Cada criterio tiene su propia dependencia. A5/A17 no se bloquean por el reproductor; A16 no se bloquea por
falta de fuente; A-D1 no se bloquea por derechos de redistribución.

No se marca ninguno como cumplido por conveniencia.
