# 01 — Identidad y alcance del producto

**Estado: DISEÑADO / NO IMPLEMENTADO.** Define qué es el producto. No describe código existente salvo
donde lo reutiliza explícitamente.

## 1. Definición oficial

> **Scanner IPTV** es un sistema autónomo de descubrimiento, rastreo, extracción, análisis, validación y
> consolidación de fuentes IPTV disponibles públicamente en Internet, capaz de encontrar listas y recursos
> IPTV por iniciativa propia, inspeccionar sus canales y generar automáticamente archivos M3U con los
> resultados que cumplan los criterios de funcionalidad establecidos (`SPEC.md` §1).

El usuario **no** debe aportar una lista previamente para que el sistema empiece a descubrir. La entrada
manual de archivos, URLs y catálogos es una capacidad **complementaria** de siembra, corrección o
ampliación; nunca el mecanismo principal ni un requisito de arranque.

### 1.1 Qué es (capacidades núcleo)

1. Iniciar una búsqueda autónoma sin fuente aportada.
2. Consultar varios mecanismos de descubrimiento de forma coordinada.
3. Encontrar publicaciones y recursos que contengan información IPTV.
4. Identificar listas, catálogos y endpoints candidatos.
5. Extraer referencias que conduzcan a nuevas fuentes.
6. Explorarlas dentro de límites configurables.
7. Incorporar hallazgos a una cola de procesamiento durable.
8. Analizar cada fuente y extraer canales y recursos.
9. Comprobar disponibilidad y contenido multimedia real.
10. Clasificar por evidencia, consolidar, deduplicar y exportar.
11. Documentar procedencia, resultados y motivos de descarte.
12. Repetir el proceso en ejecuciones posteriores y descubrir fuentes nuevas.

### 1.2 Qué NO es (límite duro)

- No es un reproductor IPTV ni una GUI ni un panel de curaduría manual.
- No es un comprobador de disponibilidad HTTP presentado como validador multimedia.
- No es un renombrador de listas ni un generador de URLs no probadas.
- No es una herramienta de evasión: no elude DRM, autenticación, CAPTCHA, geobloqueo, cuotas ni
  rate-limit; no usa proxies para ocultar abuso.
- No depende de un backend cloud propio obligatorio.
- No es un módulo, plugin ni dependencia de otra aplicación IPTV; los reproductores son solo herramientas
  de prueba.
- No declara compatibilidad universal sin prueba con reproductores reales.
- No descubre "todo Internet": descubre dentro de presupuestos explícitos y verificables.

### 1.3 Distinción que el producto debe conservar

El producto integra seis capacidades que NO son la misma cosa: buscar enlaces, rastrear, extraer listas,
analizar IPTV, validar multimedia y generar M3U. Confundirlas produce los dos errores que el proyecto
prohíbe: declarar funcional un canal por HTTP 200, y declarar descubierta una fuente que solo se listó.

## 2. Alcance y exclusiones

### 2.1 Dentro de alcance

| Área | Incluido |
|---|---|
| Descubrimiento | Proveedores extensibles (buscadores por API/interfaz permitida, repositorios, APIs públicas, páginas y directorios públicos, archivos publicados, índices/catálogos) |
| Rastreo | Crawler acotado con profundidad, presupuestos, concurrencia, ciclos y `robots.txt` |
| Extracción | Enlaces, listas M3U/M3U8, catálogos, manifiestos, endpoints, metadatos |
| Análisis | Detección por contenido, parsers existentes, normalización |
| Validación | Escalera L0–L5 conservada; ffprobe solo en L4 y sin red |
| Resultado | Clasificación, deduplicación, consolidación, M3U atómico, procedencia y descartes |
| Operación | Ejecución local en Ubuntu/Termux/aarch64, reanudación, cancelación segura |

### 2.2 Fuera de alcance

Las exclusiones de §1.2, más: redistribución de contenido sin autorización; acceso a recursos privados;
almacenamiento de contenido multimedia; EPG como requisito (XMLTV es auxiliar cuando exista); cualquier
formato sin adaptador probado; W3U mientras no exista especificación verificable (D8, `[BLOQUEADO]`).

### 2.3 Separación de operaciones (regla de producto)

Descubrir un recurso público **no** autoriza a acceder, analizar ni redistribuir. Cada operación tiene su
política:

| Operación | Pregunta que responde | Política |
|---|---|---|
| Descubrimiento | ¿Dónde hay una referencia pública? | Proveedores permitidos, `robots.txt`, ToS |
| Acceso | ¿Puedo descargar este recurso? | Límites, autenticación solo aportada por el usuario, sin evasión |
| Análisis | ¿Qué contiene? | Parsers seguros, sin ejecutar contenido |
| Validación | ¿Reproduce de verdad? | L0–L5, ffprobe sin red, presupuesto |
| Redistribución | ¿Puedo incluirlo en el M3U? | D5 + autorización de la fuente; disponibilidad pública ≠ derecho a redistribuir |

## 3. Casos de uso

| ID | Caso | Entrada | Resultado esperado |
|---|---|---|---|
| UC-01 | Descubrimiento autónomo desde cero | Configuración de proveedores y presupuestos | `ListaIPTV.m3u` + informe de descubrimiento, sin `--input` |
| UC-02 | Ejecución sembrada | Una o más fuentes aportadas + descubrimiento | Misma cadena; las semillas se suman a la cola |
| UC-03 | Reanudación | Frontier de una corrida interrumpida | Continúa sin reprocesar lo completado |
| UC-04 | Ampliación incremental | Corrida previa completada | Nuevas fuentes descubiertas; resultados previos conservados |
| UC-05 | Análisis manual puro | Archivo/URL/Xtream aportado | Comportamiento v1 conservado (modalidad B) |
| UC-06 | Auditoría de procedencia | Resultado exportado | Cada canal responde de dónde salió |
| UC-07 | Diagnóstico de cobertura | Corrida con proveedores caídos | Informe que explica qué faltó y por qué |

## 4. Usuarios

- **Operador/propietario (usuario primario):** ejecuta la CLI localmente, configura proveedores y
  presupuestos, interpreta el informe. Perfil técnico; no cura canales a mano.
- **Usuario final del M3U (indirecto):** importa el archivo en un reproductor externo. No interactúa con el
  scanner; recibe una lista limpia.
- **Auditor (rol, no persona distinta):** revisa procedencia, descartes y evidencia. Usa los informes
  auxiliares, no el M3U.

## 5. Capacidades principales y estado real

| Capacidad | Estado | Evidencia |
|---|---|---|
| Validación L0–L5, L5 por parser propio | `[IMPLEMENTADO]` | `internal/app`, `internal/media`, `docs/fase-1/02` |
| Detección por contenido | `[IMPLEMENTADO]` | `internal/detect` |
| Parsers M3U/HLS/DASH/XMLTV/Xtream | `[IMPLEMENTADO]` | `internal/m3u`, `internal/adapters/*`, `internal/epg` |
| Transporte, SSRF, redirecciones, límites | `[IMPLEMENTADO]` | `internal/transport`, `internal/urlutil` |
| Clasificación 9 estados + D5 | `[IMPLEMENTADO]` | `internal/classify` |
| Dedupe de canales, publicación atómica, journal redactado | `[IMPLEMENTADO]` | `internal/app`, `internal/atomicfile`, `internal/journal` |
| W3U | `[NO SOPORTADO]` | formato no soportado con motivo explícito; no bloquea el cierre |
| Validación externa con fuentes reales | `[BLOQUEADO]` | sin fuente autorizada (A5/A17) |
| Compatibilidad con reproductor externo | `[OPCIONAL]` | verificación sintáctica propia; importar en un tercero es opcional |
| Descubrimiento autónomo | `[DISEÑADO / NO IMPLEMENTADO]` | este documento y `SPEC.md` §9 |
| Proveedores, crawler, frontier, procedencia, parser HTML | `[DISEÑADO / NO IMPLEMENTADO]` | `03`–`08`, `10` |

## 6. Resultados esperados

1. `ListaIPTV.m3u` válido, UTF-8, importable en reproductores externos, solo con canales que alcanzaron el
   estado permitido por D5.
2. Informe de descubrimiento: proveedores usados, consultas, fuentes halladas, cobertura y fallos.
3. Registro de fuentes y procedencia: qué se encontró, dónde, cómo y qué pasó.
4. Registro de descartes: cada candidato rechazado con causa.
5. Estado reanudable: una corrida interrumpida puede continuar.
6. Trazabilidad reproducible: misma configuración y semilla ⇒ mismo conjunto de decisiones.

## 7. Limitaciones reales

- **Entorno:** 8 núcleos, ~7.4 GB con swap en uso, `/` al 97 %; descubrimiento amplio puede saturar memoria
  y disco si no se acota.
- **Proveedores externos:** disponibilidad, cuotas, autenticación y términos cambian; ninguno se asume
  gratuito ni permanente.
- **Cobertura:** el descubrimiento es finito y presupuestado; no promete "todas las fuentes de Internet".
- **Legalidad:** disponibilidad pública ≠ autorización de redistribución; el operador es responsable del uso.
- **Verificación:** ffprobe cuesta ~240 ms y ~30 MB por invocación; validar millones de candidatos no es
  viable. El embudo debe filtrar antes de L4.
- **W3U y validación externa:** W3U es un formato no soportado con motivo explícito (no bloquea); A5/A17
  dependen de una fuente autorizada. La compatibilidad con un reproductor externo no es un criterio.
- **Implementación:** la capa de descubrimiento no existe todavía.

## 8. Métricas de éxito

| ID | Métrica | Umbral | Verificación |
|---|---|---|---|
| SM-01 | Corrida autónoma descubre ≥ 1 fuente IPTV real sin `--input` con un proveedor real permitido | ≥ 1 hallazgo registrado | E |
| SM-02 | Canales exportados con cadena de procedencia completa | 100 % | P |
| SM-03 | Corridas terminadas por presupuesto/profundidad con motivo registrado | 100 % | P/E |
| SM-04 | Solicitudes a rangos SSRF bloqueados | 0 | P |
| SM-05 | Reanudación tras interrupción sin reprocesar tareas completadas | ≤ 1 reintento por tarea interrumpida | P |
| SM-06 | Fallo de fuente que altere estado de sus canales | 0 casos | P |
| SM-07 | Descartes con motivo registrado | 100 % | P |
| SM-08 | Compatibilidad con ≥ 1 reproductor externo real | ≥ 1 | E (`[BLOQUEADO]`) |
| SM-09 | Determinismo de la cola con misma semilla y configuración | Misma secuencia de prioridades | P |
| SM-10 | Secretos en journal/informes | 0 | P |

SM-01 está `[BLOQUEADO]` por ausencia de implementación y de proveedor de descubrimiento real; no exige
fuente autorizada, L5 ni reproductor. SM-08 está `[BLOQUEADO]` hasta disponer de un reproductor externo real.
No se declaran cumplidos por simulación.
