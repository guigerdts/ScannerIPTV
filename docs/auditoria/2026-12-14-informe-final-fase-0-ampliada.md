# Informe final — Enmienda de `SPEC.md` y Fase 0 ampliada

**Fecha:** 2026-12-14
**Alcance:** intervención documental. Cero cambios de código, cero dependencias, cero operaciones Git.
**Estado:** `SPEC.md` v2 vigente; descubrimiento autónomo `[DISEÑADO / NO IMPLEMENTADO]`.


> **Nota de vigencia (2026-12-16).** Documento histórico de Fase 0. W3U es hoy un formato no soportado
> con motivo explícito (no bloquea el cierre) y A16 (compatibilidad con un reproductor externo) se retiró
> como criterio: la compatibilidad se verifica con pruebas propias, nunca dependiendo de un reproductor.
> Estado vigente: `README.md` y `docs/operatividad/2026-12-15-matriz-maestra-cierre.md`.
---

## 1. Resumen ejecutivo

El producto cambió de definición sin cambiar de código. `SPEC.md` v1 definía un validador de fuentes que el
usuario aporta; la orden del propietario exigía un sistema que **encuentre** esas fuentes por sí mismo. La
auditoría previa demostró que esa capacidad no existía y que la norma no la contemplaba. En lugar de
declararla implementada —la salida deshonesta— se enmendó la norma y se diseñó la capacidad.

Resultado de esta intervención:

| Elemento | Estado |
|---|---|
| `SPEC.md` v2 | Escrita; sustituye explícitamente v1 |
| v1 preservada | Copia verbatim, hash idéntico |
| Fase 0 ampliada | 17 documentos, 25/25 contenidos, ~16.000 palabras |
| Descubrimiento | `[DISEÑADO / NO IMPLEMENTADO]` |
| Validación existente | Intacta, `[IMPLEMENTADO]` |
| Código Go | Sin cambios (60 archivos, mismo estado) |
| Git | 0 commits, sin operaciones |

## 2. Autorización recibida y sus límites

El propietario autorizó expresamente: modificar `SPEC.md`, reescribir documentación, crear la Fase 0
ampliada, registrar decisiones en Engram y ejecutar una segunda auditoría.

La autorización **no** incluía, y no se hizo: implementar descubrimiento, crawler o proveedores; escribir o
modificar código Go; añadir dependencias; cambiar interfaces ejecutables; iniciar Fase 1 bis, 2 bis o 3 bis;
ejecutar `git add/commit/push/reset/clean/checkout`; borrar evidencia; sobrescribir historia.

La distinción es deliberada: **autorizar un documento no autoriza un sistema**. Confundirlas habría
producido exactamente el defecto que la auditoría señaló.

## 3. Integridad: hashes y copia histórica

```
sha256(SPEC.md v1) = 6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790
sha256(docs/historico/SPEC-v1-original-2026-12-13.md)
                   = 6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790
sha256(SPEC.md v2) = 00c1ca3c58436a62ebff349574e5a500b6187e4a53fb45de2d38c2d1ef464f2c
```

La copia histórica es byte a byte idéntica a la v1. No es una segunda fuente normativa: está marcada como
evidencia histórica en `docs/historico/README.md` y en la precedencia documental del README.

**Revisión registrada:** la primera redacción de v2 tenía hash `83566de9…a6b1`. La segunda auditoría detectó
que §24 citaba `README.md:456` y `:11`, líneas que dejaron de decir eso al corregir el README. Se sustituyó
por referencias de sección. El hash cambió; el hecho queda documentado, no oculto.

## 4. Ubicación de la evidencia

| Evidencia | Ruta |
|---|---|
| Norma vigente | `SPEC.md` |
| Norma anterior verbatim | `docs/historico/SPEC-v1-original-2026-12-13.md` |
| Contexto de la preservación | `docs/historico/README.md` |
| Diseño del descubrimiento | `docs/fase-0-ampliada/` (17 archivos) |
| Auditoría previa + addendum | `docs/auditoria/2026-12-14-informe-auditoria-producto.md` |
| Propuesta + addendum | `docs/auditoria/2026-12-14-propuesta-cambio-spec.md` |
| Este informe | `docs/auditoria/2026-12-14-informe-final-fase-0-ampliada.md` |

## 5. Definición oficial del producto (v2)

Sistema autónomo de **descubrimiento, rastreo, extracción, análisis, validación y consolidación** de fuentes
IPTV públicas. Encuentra listas y recursos por iniciativa propia y emite un M3U con los canales que cumplen
los criterios de funcionalidad. La entrada manual (archivo, URL, Xtream) es modalidad complementaria de
siembra, corrección o ampliación: **nunca requisito** para activar el descubrimiento.

La palabra "autónomo" queda desdoblada y ya no puede usarse ambigua:

- **autonomía de ejecución** — sin backend propio, local: implementada;
- **autonomía de descubrimiento** — busca fuentes por sí mismo: diseñada, no implementada.

## 6. Qué cambió en `SPEC.md`

| Sección | Cambio |
|---|---|
| Cabecera | v2 declara que sustituye la definición anterior; v1 no fue fracaso |
| §1–§2 | Objetivo y alcance con descubrimiento como núcleo |
| §5–§7 | Dos modalidades de entrada; modelo de fuente; modelo de procedencia |
| §8–§9 | Arquitectura y motor de descubrimiento (proveedores, crawler, presupuestos) |
| §10–§14 | Validación L0–L5 conservada; estados; seguridad; límites; persistencia |
| §18–§19 | Modelo de datos conceptual y deduplicación de fuentes y canales |
| §20–§22 | 18 RF (`RF-D01..D18`), 10 RNF, criterios A-D1..A-D6 |
| §23–§24 | Plan de fases; estado de aprobación de Fase 1 |
| §29–§32 | Dependencias evaluadas no adoptadas; D1–D8; estado honesto; instrucción final |

Lo conservado se conservó literalmente en sustancia: L0–L5, detección por contenido, parsers, transporte con
SSRF, nueve estados, D5, dedupe de canales, journal redactado y publicación atómica no se reinterpretaron.

## 7. Evaluación de D1–D8

| Decisión | Veredicto | Cambio requerido |
|---|---|---|
| D1 Go 1.27, stdlib, sin CGO | CONSERVAR CON AJUSTES | Permitir módulos oficiales `x/` justificados |
| D2 `net/http` + transporte propio | CONSERVAR CON AJUSTES | Capa de política de crawl encima |
| D3 ffprobe solo en L4 | CONSERVAR | Ninguno |
| D4 DASH sin cliente completo | CONSERVAR | Ninguno |
| D5 exportación estricta | **CONSERVAR** | **Ninguno; no se toca por conveniencia** |
| D6 journal JSONL redactado | CONSERVAR CON AJUSTES | Esquemas nuevos de frontier/procedencia |
| D7 binario estático y Makefile | CONSERVAR | Ninguno |
| D8 W3U sin evidencia | CONSERVAR + REVISAR EN FASE POSTERIOR | Reconocer W3U al descubrir |

Ninguna decisión se reemplazó. Ninguna autoriza a reescribir código.

## 8. Fase 0 ampliada: cobertura

`docs/fase-0-ampliada/README.md` contiene la matriz de los 25 contenidos exigidos; se verificaron 25 filas,
una por contenido, cada una con archivo y sección de referencia. Los 17 documentos suman ~16.000 palabras.

## 9. Arquitectura conceptual

Cuatro capas: **descubrimiento** (proveedores, crawler, frontier, extractor, procedencia), **ingesta**
(fuente descubierta o aportada), **validación** (L0–L5, existente) y **consolidación/exportación** (dedupe,
D5, M3U atómico). La capa nueva alimenta a la existente; no la sustituye ni la duplica. El embudo filtra en
L0–L3 antes de gastar ffprobe en L4.

## 10. Motor y proveedores

Contrato de proveedor con: identificador, consulta, resultados normalizados, cuota, timeout, errores tipados y
aislamiento. Un proveedor caído degrada la cobertura, no la corrida. Los proveedores concretos y sus
condiciones de uso **no están verificados** (`PR-04`); no se declara ninguno operativo.

## 11. Crawler acotado

Defaults propuestos y marcados como propuestas: profundidad 3, 500 documentos/corrida, 200/proveedor,
50/dominio, 100 hosts, concurrencia 8 global y 2 por host, timeout 10 s, 300 s/proveedor, 30 min/corrida,
10 MiB/documento, 500 referencias/documento, 5 redirecciones, 3 reintentos, backoff 1 s × 2ⁿ ± 20 % con tope
30 s, caché de `robots.txt` 1 h. Solo `GET`/`HEAD`, solo `http`/`https`, solo recursos públicos, `robots.txt`
y ToS respetados. Sin evasión.

## 12. Frontier persistente

Recomendación: JSONL append-only con eventos (`enqueue`, `lease`, `fetched`, `done`, `budget_exhausted`…) más
snapshot periódico y compactación, con `internal/atomicfile`. Sin base de datos. Idempotencia por `task_id`
derivado de URL canónica + profundidad + configuración; leases con TTL; terminales que no se reencolan. La URL
operativa vive en archivo `0600` fuera del journal (`FD-07.1`); el cifrado local queda como decisión abierta
(`PR-07`).

## 13. Procedencia

Modelo relacional de aristas, no grafo con dependencia: `ProvenanceRecord` y `ReferenceEdge` con códigos de
motivo cerrados (`depth_exceeded`, `cycle_url`, `robots_disallowed`, …). La deduplicación **fusiona sujetos,
no borra orígenes**: un canal consolidado conserva todas sus fuentes. La procedencia no se incrusta en el M3U
para no romper compatibilidad; va en salidas auxiliares redactadas.

## 14. Modelo de datos y estados

Trece entidades; ocho nuevas, cinco existentes. Seis máquinas de estado independientes: descubrimiento de
fuente, procesamiento de fuente, extracción de catálogo, identificación de canal, validación (los nueve
estados existentes) y exportación. El estado de la fuente no determina el de sus canales. Los estados de
fuente dejan de reutilizar tokens de canal: se declaran como enum propio en Fase 1 bis.

## 15. Seguridad

Superficie ampliada por contenido no confiable. Controles: SSRF con revalidación en cada salto y en recursos
secundarios, bloqueo de rangos privados/loopback/link-local/metadatos, defensa ante DNS rebinding, límites
contra bombas de descompresión y documentos gigantes, parser tolerante con topes, cabeceras sensibles que no
cruzan orígenes, redacción por denegación, sin evasión de DRM/auth/CAPTCHA/geobloqueo/cuotas.

## 16. Límites operativos

Todos los límites son configuración con default documentado, no constantes ocultas. El entorno medido
(8 núcleos, ~7,4 GB con swap, `/` al 97 %, ffprobe ~240 ms y 30 MB) los hace obligatorios desde el diseño, no
opcionales. Presupuesto agotado es resultado visible (`budget_exhausted`), no error fatal.

## 17. CLI y configuración

La CLI debe distinguir conceptos —descubrimiento, reanudación, estado, proveedores, estadísticas,
exportación, análisis manual, versión— sin imponer nombres antes de justificar coherencia (`PR-06`). `--input`
sigue funcionando y no es requisito. Precedencia CLI > entorno > archivo > defaults; configuración inválida
falla antes de tocar la red. Ningún nombre está implementado.

## 18. Salidas y requisitos

Salida principal `ListaIPTV.m3u` con publicación atómica y orden determinista. Siete salidas auxiliares
(informe de descubrimiento, registro de fuentes, catálogo, validación, descartes, cobertura, XMLTV). 18
requisitos funcionales y 10 no funcionales en `SPEC.md`, cada uno con justificación, prioridad, dependencias,
criterio de aceptación y método de verificación.

## 19. Criterios de aceptación

Los de v1 se conservan. Los nuevos: A-D1 descubre ≥ 1 lista real sin `--input`; A-D2 expande con corte;
A-D3 distingue H1–H9; A-D4 respeta política; A-D5 conserva procedencia; A-D6 solo exporta L5 bajo D5.

**A-D1 no se cierra con mocks.** Exige fuente autorizada o entorno controlado verificable. Hoy está
`[BLOQUEADO]`, no "cumplido".

## 20. Matriz de reutilización Fase 1–3

Sin cambios: detección, parsers M3U/HLS/DASH/Xtream/W3U, XMLTV, media, clasificación, `atomicfile`.
Con adaptador: transporte, ingesta. Con ampliación: `urlutil`, pipeline, jobs, journal, config, CLI
contratos, e2e, `cmd`. Con rediseño: **ninguno**. No existe aún: proveedores, crawl, extractor, frontier,
procedencia, presupuestos. La inversión existente se conserva; la capa nueva se añade.

## 21. Documentos modificados y conservados

| Documento | Acción |
|---|---|
| `SPEC.md` | Reescrito a v2 |
| `docs/historico/SPEC-v1-original-2026-12-13.md` | Creado (copia verbatim) |
| `docs/historico/README.md` | Creado |
| `docs/fase-0-ampliada/` (17) | Creados |
| `README.md` | §0, cabecera, precedencia, §1, §2, §14, §15.1 y tabla de entregables alineados |
| `AGENTS.md` | `Project`, `Discovery scope` y estado de fases alineados |
| `docs/auditoria/*` (2) | Addendum fechado, sin reescribir el cuerpo |
| `odd/tasks/fase-2-arquitectura-base.md` | **No tocado** (histórico; su `L1` se cita como evidencia) |

## 22. Estado de Fase 1

**APROBACIÓN FORMAL DE FASE 1: NO DEMOSTRADA.** Contradicción documental: `odd/tasks/fase-2-arquitectura-base.md`
(`L1`, 2026-12-13) afirma "Fase 1 aprobada"; `README.md` §0/§14 y `AGENTS.md` la registran entregada y
corregida sin aprobación demostrada. No se inventó fecha ni se alteró el historial. Queda como `PR-01`,
pendiente de confirmación del propietario, sin bloquear la nueva definición.

## 23. Riesgos

Doce riesgos registrados (`RT-01..RT-12`). Los tres de mayor impacto: saturación de memoria/disco en un
entorno con swap y `/` al 97 %; ruido masivo de páginas sin listas; contaminación de la salida. Mitigaciones:
límites conservadores, embudo, dedupe temprano, D5 intacta y L5 obligatorio. Riesgo legal: disponibilidad
pública no equivale a autorización de redistribución; el operador responde por el uso.

## 24. Pendientes

Catorce (`PR-01..PR-14`). Bloqueantes de la próxima fase: ratificar el parser HTML y su charset, verificar
proveedores y sus ToS, decidir persistencia definitiva y cifrado de frontier, y confirmar Fase 1. Bloqueados
por terceros: W3U (A4), validación externa (A5/A16/A17), compatibilidad con reproductor, A-D1/A-D6 reales.

## 25. Segunda auditoría: los 17 puntos

| # | Punto | Resultado |
|---|---|---|
| 1 | v2 existe y declara sustitución | ✅ `SPEC.md:1,5` |
| 2 | Copia v1 con hash idéntico | ✅ `6da42f65…3790` |
| 3 | Capacidades nuevas marcadas | ✅ 17/17 documentos con etiqueta explícita |
| 4 | Fase 0 ampliada cubre 25/25 | ✅ matriz con 25 filas |
| 5 | Requisitos con metodología completa | ✅ 18 RF + 10 RNF con 6 columnas |
| 6 | D1–D8 evaluadas una por una | ✅ `10-evaluacion-d1-d8.md` |
| 7 | D5 intacta | ✅ default solo `FUNCIONAL` |
| 8 | Fase 1 "NO DEMOSTRADA" | ✅ SPEC §24, README §0/§14, AGENTS, `16` §5 |
| 9 | Cero cambios de código | ✅ mtime `.go` 03:44 vs docs 04:31 |
| 10 | Cero dependencias nuevas | ✅ `go.mod` sin `require` |
| 11 | Cero operaciones Git | ✅ 0 commits; solo lecturas |
| 12 | Enlaces del README resuelven | ✅ 0 enlaces rotos |
| 13 | Ninguna afirmación de descubrimiento implementado | ✅ barrido sin hallazgos |
| 14 | Historia no sobrescrita | ✅ cuerpos de auditoría intactos; solo addenda |
| 15 | Evidencia Context7 registrada | ✅ `05-parser-html.md` |
| 16 | Engram actualizado sin destruir | ✅ #3090 actualizado; #3091 nuevo; 3 relaciones juzgadas |
| 17 | Compilación no alterada | ✅ `CGO_ENABLED=0 go build ./...` sin errores |

**Defecto encontrado y corregido durante esta auditoría:** `SPEC.md` §24 citaba números de línea del README
que mis propias ediciones invalidaron. Se reemplazaron por referencias de sección. Sin esa corrección, la
norma habría apuntado a texto que ya no dice lo que afirma.

## 26. Confirmación de no código y no Git

- 60 archivos `.go`; ninguno modificado en esta intervención (mtime anterior a los documentos).
- `go.mod` sin dependencias; `go build ./...` compila.
- 0 commits; `master` sin historial; árbol sin seguimiento.
- Sin `git add`, `commit`, `push`, `reset`, `clean`, `checkout` ni borrado.
- Sin `ffprobe`, sin red, sin descargas.

## 27. Qué NO se puede afirmar todavía

- Que el sistema descubra fuentes: no hay código.
- Que W3U funcione: sin especificación ni muestras.
- Que un canal real se reproduzca de punta a punta desde un hallazgo: sin fuente autorizada.
- Que el M3U se importe en un reproductor: sin reproductor en el entorno.
- Que las pruebas de carrera se ejecutaran: `-race` bloqueado en `android/arm64`.

## 28. Próxima intervención recomendada

1. Confirmar `PR-01` (Fase 1) y resolver `PR-02..PR-08`.
2. Ejecutar **Fase 1 bis**: contratos de descubrimiento y ratificación de dependencias.
3. Solo después, **Fase 2 bis**: motor MVP con pruebas de mecánica.
4. **Fase 3 bis**: integración con validación. **Fase 4 bis**: evidencia real.

Ninguna fase posterior está iniciada.

## 29. Conclusión

El proyecto ya no tiene una contradicción entre lo que dice ser y lo que hace. La norma define el
descubrimiento como núcleo; el código sigue siendo un validador; la documentación dice exactamente eso, sin
adornos. La parte difícil —implementar descubrimiento sin degradar la validación ni mentir sobre la
evidencia— queda por delante, con contratos, límites y criterios listos para exigirla.

## 30. Firma de la intervención

Documental, reversible y verificable por hash. La v1 se conservó intacta; la v2 se declara sucesora; el
descubrimiento se diseñó y no se declaró implementado. Cualquier afirmación de este informe se puede
reproducir con los comandos y rutas citados.

---

## 31. Addendum de corrección (2026-12-14)

Este addendum corrige tres afirmaciones del cuerpo de este informe que resultaron incompletas o
conceptualmente mezcladas. El cuerpo original no se reescribe: se conserva como historia y este addendum es
la lectura vigente de los puntos que toca.

### 31.1 PR-01 resuelto: la aprobación de Fase 1 sí está demostrada

La §22 de este informe declaraba `APROBACIÓN FORMAL DE FASE 1: NO DEMOSTRADA`. Esa afirmación queda
**corregida**.

Evidencia primaria: el mensaje del propietario registrado por Engram el **2026-12-13 a las 21:21:27**, que
abre la Fase 2, declara literalmente: *"La Fase 1 está formalmente APROBADA por el usuario"* y autoriza
implementar *"exactamente los contratos aprobados de `docs/fase-1/01-contratos.md`"*.

Secuencia verificable del mismo día: 20:27 D1–D8 ratificadas; 20:39 Fase 1 entregada; 21:13 auditoría
B1–B12 cerrada con estado "pendiente de aprobación"; 21:21 aprobación formal y apertura de Fase 2.

- **Qué se aprobó:** los tres documentos de `docs/fase-1/` en revisión 2 (correcciones B1–B12), sobre D1–D8.
- **Alcance:** aprobación definitiva de Fase 1 v1. Las condiciones del mensaje (sin `git init`, sin tocar
  `SPEC.md`, sin dependencias externas) rigen la ejecución de Fase 2, no condicionan la aprobación.
- **Limitación honesta:** no existe un mensaje aislado "apruebo la Fase 1"; el acto consta en el mensaje que
  abre Fase 2. Se acepta como declaración expresa del propietario con timestamp de Engram. No se inventa una
  fecha distinta.
- **Registros conservados:** `docs/fase-1/01-contratos.md` y `README.md` decían "pendientes de aprobación"
  porque reflejaban las 21:13, ocho minutos antes. Se conservan anotados como históricos, no como estado
  vigente.
- **No confundir:** aprobación de Fase 1 v1 (validación) ≠ aprobación de Fase 1 bis (contratos de
  descubrimiento), que sigue pendiente. Tampoco equivale a autorización de implementar el descubrimiento.

### 31.2 A-D1 redefinido: descubrimiento real, sin fuente aportada y sin mock

La §19 de este informe describía A-D1 como "descubre ≥ 1 lista real sin `--input`" con "fuente autorizada o
entorno controlado verificable". Esa redacción permitía dos lecturas incorrectas: que un mock en entorno
controlado cerrara el criterio, y que el hallazgo debía ser una *lista*.

Redacción vigente (`SPEC.md` §22.2): el Scanner descubre autónomamente ≥ 1 fuente IPTV real mediante un
**proveedor de descubrimiento real**, sin lista ni URL de entrada manual y **sin sustituir el proveedor por un
mock**. Se admiten repositorios públicos, páginas públicas, directorios y mecanismos de búsqueda permitidos.
El registro de prueba exige: proveedor, consulta, fecha, referencia pública encontrada, URL extraída,
evidencia de que el hallazgo procede del mecanismo real, resultado de detección IPTV y —cuando proceda—
resultado de extracción.

A-D1 **no** exige derechos de redistribución, **no** exige L5 y **no** exige reproductor.

### 31.3 Cinco ejes separados (corrige la §23 y la §27)

| Eje | Criterio | Evidencia propia | No se demuestra con |
|---|---|---|---|
| Descubrimiento real | A-D1 | Proveedor real permitido + registro del hallazgo | Extracción, L5, reproductor, derechos |
| Extracción real | A-D7 | Fuente descubierta parseable → canales con URL íntegra | Reproducción |
| Validación multimedia real | A-D8 | L5 con avance de media sobre bytes reales | Reproductor |
| Compatibilidad con reproductor | A16 | Importación y reproducción en reproductor independiente | Derechos |
| Derechos y redistribución | A-D9 | Licencia/ToS revisada y registrada | Código o mocks |

La agrupación "A5/A16/A17" del cuerpo original mezclaba dos dependencias distintas: A5/A17 dependen de una
fuente autorizada; A16 depende de un reproductor independiente. Corregido en `SPEC.md` §31,
`docs/fase-0-ampliada/13` §5.1 y §6, `01-identidad-y-alcance` §5/§7/§8, `README.md` §14 y `docs/fase-0/05`.

### 31.4 W3U y límites del crawler

- **W3U:** el descubrimiento puede **reconocer y registrar** una referencia W3U como fuente candidata con
  `unsupported_format`. Eso no la extrae, no la valida y no la declara funcional: el parser sigue
  `[BLOQUEADO]` (D8/A4) hasta contar con especificación verificable y muestras.
- **Crawler:** los valores de `04-crawler.md` §4 son **defaults propuestos**, sujetos a ratificación y a
  medición posterior. Ninguno es un resultado de rendimiento demostrado; el único dato medido es el hardware
  (8 núcleos), y no se extrapola al throughput de crawl.

### 31.5 Documentos modificados en esta corrección

| Documento | Cambio |
|---|---|
| `SPEC.md` | §22.2 A-D1 redefinido y A-D7–A-D9 añadidos; §22.3 independencia; §24 aprobación demostrada; §31 tabla de estado separada |
| `README.md` | Estado de Fase 1, §0, §14, §15.1, cierre de Fase 1 |
| `AGENTS.md` | `Working rules`: Fase 1 aprobada el 2026-12-13 |
| `docs/fase-0-ampliada/16-plan-fases-y-pendientes.md` | PR-01 resuelto, F1 v1 cerrada, F4 bis, PR-10/PR-11, §3.1 dependencias por criterio, §5 evidencia |
| `docs/fase-0-ampliada/13-salidas-requisitos-aceptacion.md` | A-D1 y A-D7–A-D9, independencia, tabla de bloqueados por dependencia propia |
| `docs/fase-0-ampliada/01-identidad-y-alcance.md` | Estado y métricas separadas; SM-01 sin fuente autorizada |
| `docs/fase-0-ampliada/03-motor-y-proveedores.md` | §8.1 W3U, §9 criterios |
| `docs/fase-0-ampliada/04-crawler.md` | Límites como propuestas no medidas |
| `docs/fase-0-ampliada/10-evaluacion-d1-d8.md` | D8: reconocer ≠ soportar |
| `docs/fase-0-ampliada/14-pruebas-riesgos-dependencias.md` | §3 mocks por eje |
| `docs/fase-0-ampliada/README.md` | Método `E` sin exigir fuente autorizada a A-D1 |
| `docs/fase-0/05-trazabilidad.md` | Estado de Fase 1 y dependencias de A5/A17/A16 |
| `docs/fase-1/01-contratos.md` | Anotación de estado histórico vs. aprobado |
| `docs/auditoria/*` | Este addendum y dos addenda de corrección |

### 31.6 Integridad

```
sha256(SPEC.md v1) = 6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790
sha256(SPEC.md v2, revisión 2) = 00c1ca3c58436a62ebff349574e5a500b6187e4a53fb45de2d38c2d1ef464f2c
sha256(SPEC.md v2, revisión 3 — vigente) = 91ee8423ac095460def264674968afa73c1c5733db06e45642dca98fd24bc57b
```

Los hashes anteriores quedan como evidencia de sus revisiones, no como estado vigente.

### 31.7 Qué NO cambia este addendum

- No implementa descubrimiento, extracción ni proveedores.
- No modifica código Go, `go.mod` ni dependencias.
- No ejecuta operaciones Git ni crea commits.
- No cierra A-D1, A-D2..A-D9, A4, A5, A16 ni A17: los reubica con su dependencia correcta.
- No autoriza ninguna fase posterior.
