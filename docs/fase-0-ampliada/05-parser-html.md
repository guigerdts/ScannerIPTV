# 05 — Parser de documentos web (evaluación)

**Estado: DISEÑADO / NO IMPLEMENTADO. Dependencia NO adoptada.**

## 1. Problema

El descubrimiento necesita extraer enlaces y texto de documentos HTML. Go **no** incluye un parser HTML5 en
la biblioteca estándar: `html/template` es un motor de plantillas, no un parser. Sin parser, la alternativa
es regex sobre HTML, que es frágil ante HTML real (atributos sin comillas, anidamiento, comentarios,
mayúsculas, caracteres escapados).

## 2. Evidencia consultada

Consulta vía Context7 sobre `golang.org/x/net/html` (documentación del repositorio oficial, vía DeepWiki):

> "The HTML package implements an HTML5 parser that creates a node tree from HTML documents."
> "The Parser and Renderer ... provides a robust implementation for parsing HTML documents into a tree
> structure ... follows the HTML5 parsing algorithm."

Hechos que se desprenden:

- Es un parser HTML5 con árbol de nodos (elemento, texto, comentario; atributos; relaciones padre/hijo).
- Tolera HTML malformado (comportamiento de parser HTML5).
- No ejecuta JavaScript; produce un árbol, no un navegador.

Esto es evidencia documental, no una prueba empírica en este repositorio. La verificación empírica
corresponde a Fase 1 bis.

## 3. Opciones evaluadas

| Opción | Ventajas | Problemas | Veredicto |
|---|---|---|---|
| Regex sobre HTML | Sin dependencias | Frágil; falsos negativos/positivos; no maneja anidamiento | **Rechazada** |
| `golang.org/x/net/html` | HTML5, árbol, tolerante, mantenido por el equipo de Go | Módulo externo (cuasi-estándar); arrastra `x/text` si se usa `charset` | **Candidata** |
| `goquery` (sobre `x/net/html`) | Selectores cómodos | Dependencia extra (cascadia); más superficie | **Rechazada por ahora** |
| Tokenizador propio | Sin dependencias | Coste alto; reimplementar HTML5 es un proyecto aparte | **Rechazada** |
| Servicio externo de parseo | Nada que mantener | Dependencia de red, privacidad, latencia, coste | **Rechazada** |

## 4. Decisión de diseño

- **Adoptar como candidata** `golang.org/x/net/html` para el extractor de documentos, **sujeta a**
  ratificación en Fase 1 bis.
- Si se requiere decodificación de charset, evaluar `golang.org/x/net/html/charset`, que arrastra
  `golang.org/x/text` (dependencia transitiva). Sin esto, solo se soportan documentos UTF-8/Latin-1
  detectados de forma conservadora.
- La dependencia **no se añade en esta intervención**: no hay código nuevo, ni `go.mod` modificado.

### 4.1 Condiciones de adopción (a verificar antes de sumar la dependencia)

1. Versión estable y licencia compatible (BSD-3 de Go).
2. Tamaño y mantenimiento; sin CGO.
3. Compatible con Termux/aarch64 y con `CGO_ENABLED=0`.
4. Registro del delta en `go.mod`/`go.sum` y justificación documentada.
5. Confirmación con documentación oficial y Context7 en el momento de adoptar.

## 5. Capacidades requeridas del extractor

| Capacidad | Requisito |
|---|---|
| Parsear HTML | Árbol de nodos, tolerante a malformado |
| Extraer enlaces | `a[href]`; evaluar `link[href]`, `area[href]`; `src` solo si el diseño lo justifica |
| Resolver relativas | `net/url.ResolveReference` contra la URL efectiva y `<base href>` si existe |
| Extraer texto | Con tope de tamaño; sin ejecutar nada |
| Detectar documentos | Por contenido y cabeceras, no por extensión |
| Identificar M3U/M3U8 | Por contenido (`#EXTM3U`), no por nombre |
| Detectar endpoints | Patrones de URL y tipos de recurso, con evidencia |
| Detectar referencias IPTV embebidas | Dentro de texto/atributos, sin falsos positivos groseros |
| Prevenir contenido excesivo | Límite previo de bytes y de nodos recorridos |
| Seguridad ante malformado | Sin pánico, sin consumo ilimitado, sin ejecución |

## 6. Controles de seguridad del parseo

- **Sin JavaScript:** no hay motor de script; un `<script>` es solo texto/atributo.
- **Sin red durante el parseo:** el parser recibe bytes ya descargados y acotados.
- **Límite de entrada:** se corta antes de parsear si supera el máximo (10 MiB por defecto, §`04`).
- **Límite de recorrido:** tope de nodos visitados y de referencias extraídas (500 por documento).
- **Recorrido iterativo:** evitar recursión profunda sobre documentos adversariales.
- **Sin expansión de entidades peligrosa:** el parser HTML5 no procesa DTDs como XML; aun así, se acota el
  tamaño.
- **Charset:** decodificación conservadora; un charset desconocido no rompe el documento.
- **Salida normalizada:** toda URL extraída se normaliza según §`04` §6 antes de encolarse o registrarse.

## 7. Qué NO hace este parser

- No renderiza la página ni espera JavaScript.
- No sigue formularios, no autentica, no resuelve CAPTCHA.
- No interpreta PDFs, imágenes ni binarios; esos documentos se descartan o se tratan con un extractor
  específico si se justifica.
- No convierte HTML en canales: solo produce referencias; la ingesta decide.

## 8. `robots.txt` no es HTML

`robots.txt` se parsea con un lector de texto simple y acotado (líneas `User-agent`, `Allow`, `Disallow`,
`Crawl-delay`). No requiere `x/net/html`. Se aplica la misma disciplina de tamaño máximo.

## 9. Pruebas previstas

| Caso | Qué prueba |
|---|---|
| HTML bien formado con enlaces | Extracción completa y ordenada |
| HTML malformado | Sin pánico; extrae lo que puede |
| `<base href>` | Resolución correcta de relativas |
| Enlaces relativos y absolutos | Normalización correcta |
| Documento enorme | Corte por tamaño, sin OOM |
| Documento con miles de enlaces | Corte por tope de referencias |
| Charset no UTF-8 | Decodificación conservadora o rechazo explícito |
| Contenido con `<script>` | No se ejecuta; se ignora como referencia salvo diseño explícito |
| Entidades y comentarios | No producen enlaces falsos |

## 10. Criterios de aceptación asociados

| Requisito | Verificación |
|---|---|
| RF-D06 Extracción de referencias | P: fixtures de §9 |
| RNF-02 Recursos acotados | P: documento enorme no agota memoria |
| RNF-04 Seguridad | P: sin ejecución ni red durante parseo |
| RNF-09 Extensibilidad | R: añadir extractor no toca el crawler |

## 11. Estado

- Parser: **no adoptado**, **no implementado**.
- Evaluación: completa a nivel documental.
- Decisión pendiente: ratificación de la dependencia en Fase 1 bis, con evidencia de versión y licencia.
