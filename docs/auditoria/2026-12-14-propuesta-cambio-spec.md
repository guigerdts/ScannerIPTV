# Propuesta de enmienda de `SPEC.md` — 2026-12-14

**Estado: PROPUESTA. `SPEC.md` NO se ha modificado.**

`SPEC.md` es el documento normativo original, conservado verbatim. Su hash actual, re-verificado en esta
intervención, es:

```
sha256(SPEC.md) = 6da42f6576cc514779dbad4151c368a64216eca7ff6bcd1cf3c1720282033790
```

Esta propuesta **no** edita `SPEC.md`. Describe qué habría que cambiar, por qué, y con qué redacción
sugerida, para que el producto pase de "validador de fuentes suministradas" a "sabueso digital autónomo".
Requiere **aprobación explícita del usuario** antes de tocar el documento normativo.

---

## 0. Por qué hace falta una enmienda (y no un parche de README)

`SPEC.md` no es ambiguo sobre el modelo de entrada. Dice, textualmente:

- §1 (L11): *"recibir fuentes IPTV, analizarlas y producir automáticamente un archivo M3U nuevo, depurado y
  utilizable"*.
- §3 (L52): la única mención a Internet es *"acceso a Internet para consultar los servidores de origen"*.
- §17 (L486): *"El usuario proporciona una o varias fuentes IPTV y ejecuta el scanner."*
- §18 (L514): acepta *"URLs remotas y fuentes Xtream Codes"* como **entrada**.

La nueva orden invierte el sujeto: ya no es "el usuario proporciona", sino "el sistema descubre". Eso **no es
una interpretación**: es un cambio de requisito funcional. El README no puede resolverlo, porque el README
declara (`README.md:19-20`) que ante discrepancia de **intención normativa** manda `SPEC.md`. Por lo tanto:

> Mientras `SPEC.md` diga "recibir fuentes", el descubrimiento autónomo **no puede** ser el producto. Se
> necesita una enmienda aprobada.

## 1. Cambios propuestos, sección por sección

### 1.1 §1 — Objetivo del producto

**Redacción actual (L11):**
> Construir una herramienta cuyo propósito sea **recibir** fuentes IPTV, analizarlas y producir
> automáticamente un archivo M3U nuevo, depurado y utilizable en reproductores IPTV compatibles.

**Redacción propuesta:**
> Construir una herramienta cuyo propósito sea **descubrir de forma autónoma** fuentes IPTV en Internet,
> analizarlas, validar el contenido multimedia real y producir automáticamente un archivo M3U nuevo, depurado
> y utilizable en reproductores IPTV compatibles. La aportación manual de fuentes es un **modo complementario
> de siembra**, nunca el único modo de operación.

**Motivo:** convertir "recibir" en "descubrir" y dejar la entrada manual como complemento, tal como exige la
nueva definición.

### 1.2 §3 — Entorno

**Añadir** una frase que reconozca el uso de Internet para descubrimiento, no solo para validación:

> Además de consultar los servidores de origen para validar, el sistema puede **descubrir** referencias
> públicas en Internet mediante proveedores de descubrimiento explícitos, sujetos a los límites y la política
> de acceso definidos en el §X (nuevo).

### 1.3 Nuevo § (p. ej. §4-bis) — Descubrimiento autónomo de fuentes

Sección nueva, requisito de primer nivel. Contenido mínimo propuesto:

1. **Alcance del descubrimiento.** Buscadores (interfaces permitidas), repositorios de código, APIs públicas,
   directorios web, documentación y archivos publicados, enlaces M3U, y **expansión recursiva de
   referencias**.
2. **Arquitectura de proveedores.** El descubrimiento se organiza en *proveedores* registrables y
   extensibles; añadir uno no modifica el núcleo.
3. **Separación de hechos.** El sistema debe distinguir explícitamente: URL descubierta ≠ lista encontrada ≠
   canal extraído ≠ servidor que responde ≠ media válida ≠ evidencia funcional. Cada uno con su criterio.
4. **Límites operativos (no opcionales).** Profundidad máxima, presupuesto de peticiones, tope por dominio,
   tiempo total, detección de ciclos, backoff con jitter, dedupe de URLs visitadas, persistencia/reanudación
   de la frontera de descubrimiento.
5. **Política de acceso.** Respeto de `robots.txt`, términos de uso y límites del proveedor; prohibición de
   evadir CAPTCHA, autenticación, DRM, geobloqueo o rate-limit. El descubrimiento **no** autoriza
   redistribución: disponibilidad pública ≠ derecho a redistribuir.
6. **Procedencia y descarte.** Registro de qué referencia llevó a qué lista y qué candidatos se descartaron y
   por qué (redactado, sin secretos).

### 1.4 §17 — Qué espera el usuario

**Redacción actual (L486):**
> El usuario proporciona una o varias fuentes IPTV y ejecuta el scanner.

**Redacción propuesta:**
> El usuario ejecuta el scanner. El sistema **descubre** fuentes IPTV por sí mismo y produce el archivo final
> sin que el usuario tenga que aportar una lista. Opcionalmente, el usuario puede aportar fuentes para
> **sembrar, corregir o ampliar** el descubrimiento; esa aportación es complementaria, no sustitutiva.

### 1.5 §18 — Criterios de aceptación

**Conservar** todos los criterios actuales (formatos, URL byte a byte, HLS/DASH/TS/XMLTV, Xtream, etc.).
**Añadir** criterios de descubrimiento:

- **A-D1.** Sin ninguna fuente aportada, el sistema descubre al menos una lista real desde un proveedor de
  descubrimiento, en un entorno de prueba controlado o con fuentes autorizadas.
- **A-D2.** El sistema expande referencias recursivamente dentro de los límites configurados y **no** entra
  en crawl ilimitado.
- **A-D3.** El sistema distingue y registra H1–H6 (descubierta/lista/canal/responde/media/evidencia) sin
  colapsarlos.
- **A-D4.** El sistema respeta la política de acceso y no evade controles.
- **A-D5.** El sistema conserva procedencia y descartes de forma redactada y trazable.
- **A-D6.** Un canal descubierto solo se exporta si alcanza L5 bajo la política D5 vigente (por defecto solo
  `FUNCIONAL`).

### 1.6 §13 — Fases

**No borrar** el historial. Añadir una fase de descubrimiento (p. ej. "Fase 2-bis / Fase 6") que suceda a la
validación ya construida, y **re-evaluar** los criterios de aceptación de las fases existentes bajo el nuevo
alcance, marcando explícitamente que "validación de entrada conocida ≠ descubrimiento autónomo".

## 2. Qué NO cambia

- Los formatos soportados y su detección por contenido.
- La escalera L0–L5 y la exigencia de L5 para `FUNCIONAL`.
- La política D5 (por defecto solo `FUNCIONAL`).
- La prohibición de evasión (DRM/auth/geobloqueo/rate-limit).
- La preservación de URLs byte a byte y de directivas M3U.
- La publicación atómica y la redacción del journal.
- La obligación de no declarar capacidades sin prueba.

Estos requisitos son **compatibles** con el descubrimiento y deben mantenerse intactos.

## 3. Qué queda explícitamente fuera (límite duro, sin cambios)

- Reproductor, GUI, panel de administración.
- Evasión de controles de acceso de cualquier tipo.
- Dependencia de backend cloud propio obligatorio.
- Modificación o dependencia de otra aplicación IPTV (incluida CoperNicoTV: solo se garantiza que el M3U
  generado sea compatible con reproductores externos, incluido aquel).

## 4. Impacto de aprobar esta enmienda

- `SPEC.md` pasaría a describir el producto nuevo (hash cambiaría; se registraría el nuevo hash).
- `docs/fase-1/01-contratos.md` requeriría contrato de descubrimiento (`SourceKind` extendido,
  `DiscoveryProvider`, tipos de procedencia).
- `docs/fase-1/02` requeriría hechos H1–H3 además de los 9 estados de canal.
- `docs/fase-1/03` requeriría gramática de CLI y presupuestos de descubrimiento.
- Se abriría una nueva fase de diseño e implementación de la capa de descubrimiento.
- **Nada de esto ocurre sin aprobación.** La capa de validación existente se conserva.

## 5. Alternativas consideradas

| Alternativa | Efecto | Veredicto |
|---|---|---|
| No enmendar `SPEC.md`; documentar el descubrimiento solo en README | Contradice la precedencia documental (`README.md:19-20`): la intención normativa sigue siendo "recibir fuentes" | **Rechazada**: deja el producto sin base normativa |
| Enmendar `SPEC.md` (esta propuesta) | Alinea norma y producto; exige aprobación y trabajo posterior | **Recomendada** |
| Crear un `SPEC-2.md` paralelo | Duplica la norma y crea dos fuentes de verdad | **Rechazada** por riesgo de divergencia |

## 6. Solicitud

Se solicita al usuario:

1. **Aprobar o rechazar** esta enmienda.
2. Si se aprueba, indicar si se edita `SPEC.md` en sitio (registrando el nuevo hash) o si se prefiere un
   documento normativo sucesor explícito.
3. Aclarar el estado de Fase 1 (M-5 del informe de auditoría): ¿se aprobó el 2026-12-13 o sigue pendiente?

Hasta recibir respuesta, esta propuesta queda **congelada** y `SPEC.md` permanece intacto.

---

## Addendum 2026-12-14 — resolución de la propuesta

**Estado: ACEPTADA y EJECUTADA.** El propietario aprobó la enmienda y eligió edición en sitio de `SPEC.md`
(no un documento sucesor paralelo). Este addendum no reescribe la propuesta original; la cierra.

### R1. Qué se ejecutó

| Acción propuesta | Resultado |
|---|---|
| Enmendar `SPEC.md` | Hecho: v2 escrita; sustituye explícitamente la definición v1 |
| Preservar v1 | Hecho: `docs/historico/SPEC-v1-original-2026-12-13.md`, hash idéntico `6da42f65…3790` |
| Registrar nueva definición y decisiones | Hecho: `docs/fase-0-ampliada/`, README §0, AGENTS §Project |
| Diseñar el descubrimiento antes de implementar | Hecho: Fase 0 ampliada completa, `[DISEÑADO / NO IMPLEMENTADO]` |
| No escribir código | Cumplido: 0 archivos Go modificados |

### R2. Qué NO se ejecutó (y por qué)

- **No se implementó descubrimiento.** La aprobación fue de la enmienda normativa, no de la Fase 2 bis.
- **No se añadieron dependencias.** `golang.org/x/net/html` quedó como candidata sin adoptar.
- **No se resolvió M-5.** La aprobación de Fase 1 sigue `NO DEMOSTRADA` por contradicción documental.

### R3. Preguntas de la propuesta original

1. *¿Aprobar o rechazar?* → Aprobada.
2. *¿Edición en sitio o sucesor explícito?* → Edición en sitio, con copia verbatim de v1 y nuevo hash.
3. *¿Estado de Fase 1?* → No demostrado; documentado como PR-01 pendiente de confirmación del propietario.

### R4. Reemplazo de la alternativa rechazada

La alternativa "crear `SPEC-2.md` paralelo" sigue rechazada. La copia histórica en `docs/historico/` no es
una segunda fuente normativa: está marcada como evidencia histórica no vigente.

---

## Addendum R5 — Corrección posterior (2026-12-14)

> Posterior al addendum R1–R4. No reescribe lo anterior; corrige dos puntos que quedaron abiertos.

### R5.1 M-5 se resolvió

El addendum anterior dejaba "la aprobación de Fase 1 sigue `NO DEMOSTRADA`". **Corregido:** aprobación
**DEMOSTRADA el 2026-12-13**, con evidencia primaria en el mensaje del propietario de las 21:21:27 registrado
por Engram, que abre Fase 2 y declara *"La Fase 1 está formalmente APROBADA por el usuario"*.

- Se aprobaron los tres documentos de `docs/fase-1/` en revisión 2 (B1–B12), sobre D1–D8.
- La aprobación es definitiva; las condiciones del mensaje (sin `git init`, sin tocar `SPEC.md`, sin
  dependencias) rigen la ejecución de Fase 2.
- No es aprobación de Fase 1 bis: los contratos de descubrimiento siguen pendientes.
- El estado "no demostrado" registrado antes reflejaba las 21:13, ocho minutos antes del acto.

### R5.2 A-D1 redefinido y ejes separados

A-D1 pasa a exigir **descubrimiento real con proveedor real permitido**, sin fuente aportada y sin mock, con
registro de proveedor, consulta, fecha, referencia pública, URL extraída, evidencia del mecanismo y resultado
de detección/extracción. No exige derechos de redistribución, L5 ni reproductor.

Se separan cinco ejes: descubrimiento (A-D1), extracción (A-D7), validación multimedia (A-D8), reproductor
(A16) y derechos (A-D9). La agrupación "A5/A16/A17" del cuerpo original mezclaba fuente autorizada con
reproductor; queda corregida.

### R5.3 Integridad

```
sha256(SPEC.md v2, revisión 3 — vigente) = 91ee8423ac095460def264674968afa73c1c5733db06e45642dca98fd24bc57b
sha256(SPEC.md v2, revisión 2)           = 00c1ca3c58436a62ebff349574e5a500b6187e4a53fb45de2d38c2d1ef464f2c
```

Sin cambios de código, sin dependencias nuevas, sin operaciones Git.
