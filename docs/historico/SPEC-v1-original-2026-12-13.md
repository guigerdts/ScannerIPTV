# Especificación maestra — Scanner IPTV autónomo

Documento para ejecución por OpenCode

Estado: Requisitos y criterios de aceptación

Objetivo: Construir un scanner IPTV completo, independiente y ejecutable localmente en Ubuntu dentro de Termux.

## 1. Objetivo del producto

Construir una herramienta cuyo propósito sea recibir fuentes IPTV, analizarlas y producir automáticamente un archivo M3U nuevo, depurado y utilizable en reproductores IPTV compatibles.

El resultado principal que espera el usuario es un archivo con un nombre como:

ListaEjemploIPTV.m3u

El usuario no debe tener que revisar resultados técnicos, seleccionar canales manualmente, corregir URLs, reconstruir la lista ni entender los protocolos. El scanner debe realizar internamente todo el trabajo necesario y entregar el archivo final.

No construir un reproductor IPTV. No integrar el scanner dentro de [REFERENCIA EXTERNA ELIMINADA]. No convertir el producto en un panel de administración de canales.

El scanner debe funcionar y producir listas por sí mismo. La compatibilidad se comprobará con reproductores IPTV independientes que el usuario elija.

## 2. Principios obligatorios

Completitud: no reducir deliberadamente el alcance a un comprobador de URLs o a un parser M3U elemental.

Autonomía: el scanner debe poder ejecutarse localmente en Ubuntu/Termux, sin backend de procesamiento, API comercial ni servicio cloud obligatorio.

Independencia: código, ciclo de vida, configuración, almacenamiento y ejecución separados de [REFERENCIA EXTERNA ELIMINADA].

Automatización: el proceso debe llegar desde la fuente de entrada hasta el archivo M3U final sin intervención manual sobre cada canal.

Veracidad: nunca declarar funcional un canal basándose únicamente en DNS resuelto, conexión TCP o respuesta HTTP 200.

Tolerancia a fallos: distinguir fallos permanentes, temporales, restricciones del proveedor, errores de formato y limitaciones del entorno.

Preservación: conservar los metadatos útiles y la información de reproducción necesaria, sin alterar arbitrariamente las URLs.

Evidencia: cada capacidad declarada debe estar respaldada por pruebas reproducibles.

Seguridad: no evadir DRM, controles de acceso, geobloqueos, límites del proveedor ni mecanismos de protección. Utilizar únicamente fuentes y credenciales que el usuario esté autorizado a utilizar.

Entrega orientada al usuario: la salida principal es el archivo M3U final. Los logs y diagnósticos son internos o auxiliares, no una tarea que el usuario deba interpretar.

## 3. Entorno y forma de ejecución

Entorno inicial:

- Android con Termux.
- Ubuntu ejecutado dentro del entorno virtual del usuario.
- Desarrollo y orquestación mediante OpenCode.
- Ejecución local, con acceso a Internet para consultar los servidores de origen.
- Sin depender de infraestructura remota propia para analizar o procesar las listas.

OpenCode debe inspeccionar primero el entorno real: sistema operativo, arquitectura, versiones disponibles, memoria, almacenamiento, conectividad, herramientas instaladas y restricciones de ejecución.

No asumir que una dependencia, comando, puerto, servicio o capacidad está disponible. Comprobarlo.

La arquitectura debe separar el motor de scanner de la interfaz o mecanismo de invocación. La primera entrega puede priorizar una ejecución sencilla desde terminal; no se debe construir una interfaz gráfica innecesaria para satisfacer el objetivo.

## 4. Entradas y formatos que debe admitir

El scanner no puede depender de una única extensión ni asumir que la extensión identifica correctamente el contenido. Debe detectar el formato real mediante inspección del contenido, estructura, encabezados y respuesta del servidor.

### 4.1 Archivos de listas

Implementar soporte para:

- M3U: listas M3U básicas y extendidas.
- M3U8: listas M3U codificadas habitualmente en UTF-8. Diferenciar una lista IPTV M3U8 de un manifiesto HLS M3U8 usado por un canal individual.
- W3U: listas IPTV basadas en JSON, cuando la estructura corresponda al formato conocido. Validar el esquema antes de procesar.
- JSON de catálogos IPTV: admitir variantes documentadas mediante adaptadores de formato. No interpretar cualquier JSON arbitrario como una lista IPTV.
- Otros formatos estructurados: arquitectura extensible mediante adaptadores. Investigar formatos utilizados realmente por reproductores IPTV y añadirlos cuando exista una especificación o muestras verificables.

No asumir que cambiar la extensión convierte un formato en otro. La detección y validación deben basarse en el contenido.

### 4.2 Fuentes remotas

- URLs HTTP y HTTPS que entreguen listas compatibles.
- Redirecciones HTTP válidas.
- Respuestas con tipos de contenido o nombres de archivo no convencionales.
- Listas remotas servidas sin extensión.
- URLs directas de streams individuales, si el usuario las proporciona como entradas.
- Fuentes que entreguen JSON u otro formato admitido por un adaptador.

### 4.3 APIs y servicios IPTV

Xtream Codes y APIs compatibles: servidor, puerto/base URL, usuario y contraseña proporcionados por el usuario.

- Consultar catálogo Live, categorías y metadatos disponibles.
- Construir las URLs de reproducción a partir de respuestas válidas del servidor.
- Detectar variaciones de implementación, autenticación, expiración, límites y respuestas malformadas.

Portales tipo Stalker/MAG: evaluar como adaptador independiente únicamente si existe autorización, documentación o muestras verificables y una implementación legal y técnicamente viable. No declarar soporte hasta completar pruebas reales.

### 4.4 Distinguir listas, manifiestos y medios

El scanner debe reconocer que no todo archivo relacionado con IPTV es una lista de canales:

- Un M3U/M3U8 puede ser una lista IPTV o un manifiesto HLS de un canal.
- Un manifiesto HLS puede ser maestro o de medios.
- Un MPD es un manifiesto MPEG-DASH de un stream, no una lista general de canales.
- Un archivo TS es un contenedor de transporte audiovisual, no una lista IPTV.
- XMLTV es información de guía electrónica de programación (EPG), no una lista de reproducción.
- URLs Xtream son una fuente/API de catálogo, no una extensión de archivo.

El sistema debe clasificar cada recurso correctamente y dirigirlo al componente adecuado. No debe confundir un manifiesto de un canal con una lista que contiene muchos canales.

### 4.5 XMLTV y EPG

Admitir XMLTV como fuente auxiliar opcional para metadatos de programación:

- Analizar archivos XMLTV locales o remotos.
- Asociar tvg-id y canales cuando exista correspondencia fiable.
- Conservar la separación entre playlist y guía EPG.
- No descartar canales porque no tengan EPG.
- No generar una guía inventada.

Si se exporta EPG, producir un archivo XMLTV independiente y claramente identificado; nunca presentarlo como una lista M3U.

### 4.6 Detección de formato

La detección debe considerar contenido, firmas, estructura, encabezados HTTP, tipo MIME y extensión como indicio secundario. Debe tolerar extensiones incorrectas o ausentes, sin aceptar contenido ambiguo como válido.

Si el formato no puede identificarse con evidencia suficiente, clasificarlo como desconocido/no soportado y explicar la causa en el diagnóstico técnico. No intentar procesarlo silenciosamente como M3U.

## 5. Análisis y normalización de listas

Implementar un parser robusto que comprenda, como mínimo:

- #EXTM3U.
- #EXTINF y su duración.
- Nombre visible del canal.
- tvg-id, tvg-name, tvg-logo.group-title.
- Atributos adicionales de #EXTINF.
- Directivas M3U adicionales que sean relevantes.
- URLs de reproducción y sus líneas asociadas.
- Comentarios, líneas vacías, caracteres especiales y entradas malformadas.

Requisitos:

- Asociar correctamente cada entrada con su URL.
- Admitir atributos entrecomillados, espacios y caracteres Unicode.
- No confundir comas dentro de atributos con el separador del nombre visible.
- Detectar entradas incompletas sin desplazar la asociación de los canales siguientes.
- Conservar metadatos desconocidos cuando sea seguro hacerlo.
- Identificar duplicados mediante criterios explícitos, evitando eliminar canales distintos solo porque comparten nombre.
- No modificar tokens, parámetros, rutas, cabeceras o credenciales incorporadas a una URL.
- Evitar exponer credenciales en logs, informes o nombres de archivos.

La normalización debe generar M3U válido y conservar la información necesaria para que el reproductor pueda acceder al stream. No debe convertir una URL válida en otra que deje de funcionar.

## 6. Motor de validación multimedia

La validación debe ser escalonada. Cada etapa debe aportar evidencia y no confundir conectividad con reproducción.

### 6.1 Red y transporte

- Resolución DNS.
- Conectividad TCP.
- HTTP y HTTPS.
- Códigos HTTP y encabezados relevantes.
- Redirecciones.
- TLS y certificados.
- Tiempos de conexión, lectura y respuesta.
- Errores de socket, DNS, timeout y desconexión.
- Requisitos de cabeceras HTTP cuando estén legítimamente definidos por la fuente.

### 6.2 HLS

- Reconocer manifiestos HLS.
- Analizar playlists maestras y playlists de medios.
- Resolver correctamente URLs relativas.
- Reconocer variantes y selección de streams.
- Comprobar disponibilidad de segmentos y recursos referenciados.
- Validar ventanas de segmentos, secuencias y continuidad durante una prueba acotada.
- Distinguir manifiesto accesible de contenido realmente descargable.
- Manejar listas en vivo que cambian durante la validación.
- Respetar límites de descarga y no descargar indefinidamente una emisión en directo.

### 6.3 MPEG-TS y otros contenedores

- Identificar contenido MPEG-TS cuando sea posible.
- Comprobar estructura y consistencia de paquetes.
- Detectar si el recurso contiene datos audiovisuales reconocibles.
- No considerar válido un archivo HTML de error, una página de login o una respuesta vacía como stream.
- Identificar otros contenedores o formatos que el reproductor objetivo pueda admitir.

### 6.4 Otros protocolos y formatos

Investigar e implementar los protocolos y formatos de streaming legítimos que sean relevantes para listas IPTV y para el reproductor objetivo, incluyendo MPEG-DASH cuando corresponda.

No declarar compatibilidad universal si no existe implementación y evidencia para ese protocolo. Los formatos no soportados deben identificarse con precisión, no clasificarse falsamente como canales caídos.

### 6.5 Validación de reproducción

- Comprobar que existe contenido multimedia interpretable.
- Detectar pistas de vídeo y audio cuando el formato lo permita.
- Comprobar que el contenido avanza durante una ventana de prueba.
- Distinguir stream de audio, vídeo y contenido mixto.
- Identificar errores de códec, contenedor o manifiesto.
- Comprobar compatibilidad con el reproductor objetivo cuando sea posible.
- No afirmar que un canal es reproducible en cualquier reproductor por el solo hecho de superar una prueba genérica.

Usar herramientas multimedia locales adecuadas, seleccionadas después de inspeccionar el entorno y justificar su uso. No depender de servicios externos para analizar el contenido.

## 7. Clasificación interna

El motor debe distinguir, como mínimo:

- FUNCIONAL: superó las pruebas definidas y entregó contenido multimedia válido.
- FUNCIONAL CON ADVERTENCIAS: contenido válido, pero con incidencias no impeditivas.
- INESTABLE: funcionamiento intermitente o continuidad insuficiente.
- NO DISPONIBLE: recurso inaccesible después de los reintentos definidos.
- ERROR DE AUTENTICACIÓN: credenciales o autorización rechazadas.
- ERROR DE FORMATO: entrada o respuesta no interpretable.
- ERROR DE RED: DNS, conexión, TLS, timeout u otra incidencia de transporte.
- NO COMPATIBLE: formato o características no soportados por el perfil de reproducción comprobado.
- INDETERMINADO: evidencia insuficiente para emitir un resultado fiable.

Los criterios, tiempos, límites y cantidad de reintentos deben ser configurables y documentados. No usar una única prueba instantánea como veredicto definitivo.

La lista final predeterminada debe incluir los canales que superen el umbral de funcionalidad definido. No incluir entradas indeterminadas o fallidas como si fueran funcionales. Si el usuario solicita conservarlas, eso debe ser una modalidad explícita y separada, no el comportamiento predeterminado.

## 8. Reintentos, estabilidad y recuperación

Implementar:

- Reintentos con backoff y jitter.
- Límites máximos de intentos y duración.
- Clasificación de errores reintentables y no reintentables.
- Cancelación segura.
- Timeouts independientes para DNS, conexión, lectura y validación multimedia.
- Control de concurrencia.
- Límites de conexiones por host para no saturar al proveedor.
- Detección de bloqueos y tareas sin progreso.
- Recuperación ante interrupciones cuando sea viable.
- Progreso interno por etapas, sin dejar procesos largos aparentemente congelados.

Un timeout aislado no debe provocar que un canal se descarte automáticamente sin aplicar la política de reintentos correspondiente.

## 9. Rendimiento y listas grandes

El scanner debe estar diseñado para listas pequeñas, medianas y grandes.

No fijar un límite arbitrario bajo de canales. Medir y optimizar.

Requisitos:

- Procesamiento por streaming o lotes cuando convenga.
- Memoria acotada.
- Concurrencia configurable y adaptativa.
- Cola de trabajo con límites.
- Reutilización segura de conexiones y recursos.
- Protección contra duplicación de tareas.
- Cancelación y limpieza de recursos.
- Métricas de tiempo, memoria, throughput y errores.
- Pruebas de carga con fixtures grandes y fuentes reales autorizadas.
- No aumentar la concurrencia sin medir el efecto sobre la red, el dispositivo y los servidores de origen.

## 10. Generación de resultados y formatos de salida

El scanner debe generar un resultado principal sencillo para el usuario y ofrecer formatos adicionales únicamente cuando aporten compatibilidad real.

### 10.1 Formato principal universal

La salida predeterminada será:

ListaIPTV.m3u

Debe ser una lista M3U extendida, codificada en UTF-8 y con estructura válida:

- Encabezado #EXTM3U.
- Entradas #EXTINF correctamente formadas.
- Nombre visible y metadatos disponibles.
- Una URL de reproducción asociada a cada entrada.
- Atributos como tvg-id, tvg-name, tvg-logo y group-title cuando existan.
- Sin entradas huérfanas, vacías ni duplicados confirmados.
- Conservación de parámetros, tokens y cabeceras requeridos para la reproducción, sin alteraciones indebidas.
- Orden original, salvo decisión técnica documentada.

La extensión .m3u no significa que el contenido deba usar una codificación antigua. UTF-8 es válido y recomendado.

### 10.2 Formato M3U8

Permitir exportar el mismo contenido de lista extendida con extensión:

ListaIPTV.m3u8

M3U8 debe tratarse como una variante UTF-8 de M3U, no como un protocolo de reproducción distinto. El archivo debe seguir siendo una lista IPTV, no un manifiesto HLS de un único stream.

### 10.3 Formatos adicionales de exportación

Investigar y añadir exportadores adicionales solo cuando exista compatibilidad demostrable con reproductores reales:

- W3U/JSON IPTV: exportación opcional si se implementa un serializador que cumpla el esquema del formato y se prueba con reproductores que lo admitan.
- Otros formatos estructurados: mediante plugins/adaptadores independientes, documentando qué reproductores los aceptan.

No generar archivos con extensiones que no correspondan a su estructura. No prometer que todos los reproductores aceptan todos los formatos.

### 10.4 EPG como salida auxiliar

Si el usuario aporta EPG o el scanner obtiene datos de guía de una fuente autorizada, podrá generar opcionalmente:

GuiaIPTV.xml

Este archivo XMLTV es complementario. No reemplaza la lista M3U ni debe mezclarse con ella.

### 10.5 Política de exportación

- El resultado predeterminado debe ser ListaIPTV.m3u.
- Permitir ListaIPTV.m3u8 como alternativa equivalente.
- Los exportadores adicionales solo se habilitan cuando estén implementados y probados.
- No generar todos los formatos indiscriminadamente ni crear archivos inútiles.
- El usuario no debe tener que escoger canal por canal ni reconstruir la lista.
- Si la entrada contiene metadatos de EPG, logos o grupos, preservarlos cuando sea posible.

### 10.6 Calidad y publicación atómica

La escritura debe ser atómica: generar archivo temporal, validarlo con un parser independiente y solo entonces publicar el resultado final.

Antes de entregar:

- Validar sintaxis y codificación.
- Comprobar correspondencia entre cada #EXTINF y su URL.
- Confirmar que no existan líneas huérfanas.
- Verificar que los canales exportados hayan superado la política de validación.
- Revalidar los recursos según la ventana de estabilidad configurada.
- No publicar una lista truncada o inválida como resultado satisfactorio.

El resultado principal presentado al usuario es el archivo final. Los logs y diagnósticos técnicos son auxiliares y no deben convertir el proceso normal en una tarea manual.

## 11. Seguridad y protección de datos

- Las credenciales Xtream son secretos.
- No imprimir contraseñas, tokens ni URLs sensibles completas en logs.
- No almacenar credenciales en texto plano sin una necesidad justificada.
- No incluir secretos en reportes o archivos exportados distintos de las URLs que necesariamente los requieran para reproducción.
- Protegerse contra URLs locales o privadas inesperadas, redirecciones peligrosas y accesos a servicios internos (SSRF).
- Validar esquemas, hosts, tamaños de respuesta y tipos de contenido.
- Limitar descargas, segmentos y recursos.
- No ejecutar contenido recibido desde las listas.
- No eludir DRM, autenticación, restricciones geográficas, controles de acceso ni límites del proveedor.
- Trabajar con listas y servicios que el usuario esté autorizado a utilizar.

## 12. Arquitectura y calidad del código

OpenCode debe inspeccionar el repositorio y el entorno antes de elegir o modificar tecnologías.

Diseñar módulos con responsabilidades separadas, contratos claros y pruebas independientes. Como mínimo, separar:

- Ingesta de fuentes.
- Detección de formato.
- Parser M3U.
- Cliente Xtream.
- Resolución y normalización de URLs.
- Transporte HTTP/TLS.
- Adaptadores de protocolos multimedia.
- Validación de contenido.
- Clasificación y política de reintentos.
- Gestión de trabajos y concurrencia.
- Generador M3U.
- Persistencia temporal e historial técnico.
- CLI o interfaz mínima de ejecución.
- Pruebas y fixtures.

No imponer una biblioteca o framework sin comprobar compatibilidad con el entorno Termux/Ubuntu. Justificar dependencias, versiones, licencias, tamaño y mantenimiento.

Aplicar tipado, manejo explícito de errores, logs estructurados con redacción de secretos, documentación y pruebas automatizadas. Evitar funciones monolíticas, duplicación y abstracciones innecesarias.

## 13. Plan de ejecución obligatorio para OpenCode

### Fase 0 — Inspección y diagnóstico

- Revisar repositorio, historial, ramas, archivos y estado de trabajo.
- Identificar decisiones previas y restricciones vigentes.
- Inspeccionar Ubuntu/Termux, arquitectura, recursos y dependencias.
- No sobrescribir ni eliminar trabajo existente.
- Presentar un diagnóstico de riesgos, dependencias y plan técnico.

### Fase 1 — Especificación verificable

- Convertir este documento en requisitos trazables.
- Definir contratos entre módulos.
- Definir estados, errores, límites y criterios de clasificación.
- Identificar capacidades implementables y limitaciones reales.
- No declarar una capacidad soportada antes de implementar y probarla.

### Fase 2 — Implementación por módulos

- Implementar parser e ingesta.
- Implementar transporte y adaptadores de protocolos.
- Implementar validación multimedia.
- Implementar reintentos, concurrencia y recuperación.
- Implementar normalización y exportación.
- Integrar el flujo completo de extremo a extremo.

Cada módulo debe tener pruebas antes de integrarse con el siguiente. No avanzar dejando fallos conocidos sin resolver o sin una decisión técnica explícita.

### Fase 3 — Pruebas reales

Usar listas y servicios autorizados proporcionados por el usuario, además de fixtures controlados. Probar:

- M3U válido, malformado y con atributos variados.
- M3U remoto y redirecciones.
- Xtream con credenciales válidas e inválidas.
- HLS con playlist maestra y de medios.
- Segmentos válidos, ausentes y transitorios.
- MPEG-TS válido y respuestas que simulan streams pero son HTML.
- Errores DNS, TLS, timeout y desconexión.
- Duplicados y metadatos incompletos.
- Listas grandes y múltiples hosts.
- Cancelación, recuperación y escritura atómica.

Los mocks sirven para pruebas unitarias, pero no sustituyen las pruebas de integración con servicios reales autorizados.

### Fase 4 — Validación del archivo generado

- Ejecutar el scanner de principio a fin.
- Abrir y analizar el M3U producido con un parser independiente.
- Comprobar que todas las entradas están bien formadas.
- Revalidar una muestra representativa y, cuando sea viable, todos los canales incluidos.
- Importar el resultado en al menos un reproductor IPTV independiente.
- Comprobar reproducción real de canales seleccionados y registrar evidencia.
- Probar también con un segundo reproductor M3U cuando esté disponible.

### Fase 5 — Entrega

Entregar:

- Código fuente completo.
- Instrucciones reproducibles de instalación y ejecución en Ubuntu/Termux.
- Configuración de ejemplo sin secretos.
- Suite de pruebas y resultados.
- Evidencia de una ejecución real.
- Archivo M3U final de prueba generado con fuentes autorizadas.
- Limitaciones conocidas, claramente diferenciadas de defectos pendientes.

## 14. Regla de resolución de inconvenientes

No ocultar, saltar ni posponer problemas que comprometan el resultado.

Cuando aparezca un inconveniente:

1. Detener la parte del flujo afectada.
2. Reproducir el problema.
3. Obtener logs y evidencia suficientes, ocultando secretos.
4. Identificar la causa raíz; no aplicar cambios especulativos.
5. Evaluar el impacto en arquitectura, compatibilidad, seguridad y datos.
6. Implementar la corrección mínima y sólida.
7. Añadir una prueba que reproduzca el fallo.
8. Ejecutar las pruebas afectadas y las de regresión.
9. Verificar que la corrección no degrada otras capacidades.
10. Documentar causa, solución y evidencia antes de continuar.

Si existe un bloqueo externo real —por ejemplo, proveedor fuera de servicio, credenciales inválidas o restricción del entorno—, identificarlo como tal. No simular éxito ni eliminar silenciosamente la capacidad afectada.

No marcar una fase como completada mientras existan defectos críticos o pruebas obligatorias fallidas.

## 15. Independencia del proyecto

Este scanner es un proyecto completamente independiente. No debe importar, reutilizar, modificar ni depender del código fuente, la base de datos, los componentes, la configuración, los procesos de compilación ni la infraestructura de ninguna aplicación reproductora IPTV.

La validación del archivo generado se realizará mediante reproductores IPTV externos e independientes, elegidos como herramientas de prueba. Esa validación no convierte al reproductor en parte del proyecto ni autoriza cambios en él.

No incorporar requisitos, tareas, hitos, cierres, versiones, pruebas internas ni dependencias pertenecientes a otros proyectos. El alcance de este documento se limita exclusivamente al Scanner IPTV y al archivo M3U que produce.

## 16. Qué NO debe ser el producto

El producto NO debe convertirse en:

- Un reproductor IPTV.
- Un panel donde el usuario tenga que inspeccionar cientos de canales.
- Un simple verificador de disponibilidad HTTP.
- Un parser que solo cambie el nombre o la extensión del archivo.
- Un generador de listas con URLs no probadas.
- Una herramienta que marque como funcional todo lo que responde HTTP 200.
- Un proyecto que dependa de una API externa o de un servidor cloud para realizar el escaneo.
- Un prototipo basado exclusivamente en mocks.
- Una integración obligatoria dentro de [REFERENCIA EXTERNA ELIMINADA].
- Una solución que oculte errores, omita formatos sin informar o declare compatibilidad universal sin evidencia.
- Una herramienta que eluda DRM, controles de acceso o restricciones del proveedor.

## 17. Qué espera el usuario

El usuario proporciona una o varias fuentes IPTV y ejecuta el scanner.

El scanner realiza automáticamente el análisis, las pruebas, los reintentos, la clasificación y la generación.

El usuario recibe como resultado predeterminado un archivo:

ListaIPTV.m3u

También puede obtener ListaIPTV.m3u8 o exportaciones adicionales verificadas cuando las necesite. El archivo M3U es el producto principal. Debe poder importarlo directamente en su reproductor IPTV compatible y reproducir los canales que el scanner haya validado.

No debe tener que:

- Corregir manualmente el M3U.
- Copiar y pegar URLs.
- Elegir qué canales conservar.
- Interpretar códigos HTTP.
- Resolver errores técnicos.
- Ejecutar herramientas multimedia por separado.
- Reconstruir la lista.

## 18. Criterios finales de aceptación

El scanner solo puede considerarse entregado cuando se demuestre todo lo siguiente:

- [ ] Se ejecuta localmente en el Ubuntu del entorno Termux.
- [ ] Detecta formatos por contenido, no solo por extensión.
- [ ] Acepta M3U y M3U8, incluidas listas extendidas y manifiestos HLS diferenciados correctamente.
- [ ] Admite W3U/JSON IPTV mediante esquemas validados y adaptadores probados.
- [ ] Acepta URLs remotas y fuentes Xtream Codes; evalúa portales adicionales solo con soporte verificado.
- [ ] Distingue listas IPTV, manifiestos HLS/DASH, medios TS y fuentes EPG XMLTV.
- [ ] Analiza y normaliza metadatos sin romper la reproducción.
- [ ] Valida contenido multimedia y no solo conectividad.
- [ ] Reconoce y diagnostica fallos temporales y permanentes.
- [ ] Implementa reintentos y límites seguros.
- [ ] Procesa listas grandes con consumo controlado.
- [ ] Genera M3U extendido UTF-8 válido mediante escritura atómica.
- [ ] Puede exportar M3U8 equivalente y formatos adicionales solo cuando estén implementados y probados.
- [ ] XMLTV/EPG como archivo auxiliar separado cuando corresponda.
- [ ] El archivo final contiene los canales que superaron el criterio de validación.
- [ ] La lista se importa correctamente en al menos un reproductor IPTV independiente.
- [ ] Se demuestra reproducción real de canales de prueba autorizados.
- [ ] Las pruebas automatizadas y de integración están ejecutadas y sus resultados documentados.
- [ ] El scanner no depende de ningún otro proyecto ni modifica aplicaciones externas.
- [ ] No quedan defectos críticos ocultos ni capacidades declaradas sin evidencia.

Definición de terminado: una ejecución real recibe fuentes autorizadas de distintos formatos, identifica su estructura, completa el proceso y produce ListaIPTV.m3u válido, que se importa y reproduce correctamente en reproductores compatibles. Los formatos adicionales solo se consideran entregables cuando cuentan con pruebas. Cualquier limitación externa o física pendiente debe quedar identificada; nunca se debe declarar superada sin evidencia.

Instrucción final para OpenCode

Lee este documento completo antes de actuar. Inspecciona el repositorio y el entorno existentes. No empieces escribiendo código de forma impulsiva.

Primero presenta el diagnóstico del estado actual, los riesgos, las decisiones técnicas necesarias y un plan de ejecución trazable contra los requisitos de este documento.

Después implementa por fases, con pruebas y evidencia. Resuelve los inconvenientes en su causa raíz antes de avanzar. No reduzcas el alcance, no inventes resultados y no marques como terminado algo que no haya sido probado.

La prioridad absoluta es entregar una lista final funcional en un formato estándar compatible, con M3U extendido UTF-8 como salida predeterminada. Todo lo demás existe para garantizar ese resultado.
