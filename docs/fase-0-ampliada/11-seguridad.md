# 11 — Seguridad del motor de descubrimiento

**Estado: DISEÑADO / NO IMPLEMENTADO** para los controles nuevos. Los controles de la capa de validación
(SSRF, redirecciones, cabeceras cross-origin, ffprobe sin red, redacción) están `[IMPLEMENTADO]` y se
reutilizan.

## 1. Superficie de ataque ampliada

El descubrimiento incorpora entradas no confiables: HTML, listas, catálogos, manifiestos y URLs de terceros.
Esto amplía la superficie respecto de la validación de fuentes aportadas.

| Amenaza | Vector | Control |
|---|---|---|
| SSRF | URL descubierta apunta a red interna | Bloqueo de rangos privados/loopback/link-local; revalidación de cada salto |
| DNS rebinding | DNS cambia entre validación y conexión | Resolución validada y conexión al destino verificado; no confiar en el primer DNS |
| Redirección maliciosa | 30x a destino interno | Revalidar cada destino; máximo de saltos |
| Fuga de credenciales | Cabeceras reenviadas entre orígenes | Allowlist mínima; strip de `Authorization`, `Cookie`, `Referer`, custom |
| Bomba de descompresión | `Content-Encoding` con payload enorme | Límite de tamaño descomprimido |
| Documento gigante | Millones de enlaces/nodos | Límite de bytes, nodos y referencias |
| HTML malformado | Parser que cae o consume CPU | Parser tolerante; recorrido iterativo acotado |
| Manifiesto envenenado | HLS/DASH apunta a destinos internos | Validación de cada recurso secundario (capa existente) |
| Path traversal en caché | Nombre de archivo derivado de URL | No se usa la URL como ruta; nombres por hash |
| Inyección de logs | URL con saltos de línea/control | Escapado y redacción al registrar |
| Reproducción no autorizada | Contenido de pago descubierto | No se evade DRM/auth; no se exporta sin evidencia y política |
| Abuso de recursos | Crawl sin cota | Presupuestos, profundidad, timeouts, cancelación |

## 2. SSRF

Requisitos:

- Bloquear direcciones privadas, loopback, link-local y rangos especiales, en IPv4 e IPv6.
- Bloquear endpoints de metadatos de nube (`169.254.169.254`, equivalentes IPv6).
- Validar el esquema (`http`/`https` únicamente).
- Revalidar **todos** los destinos: inicial, redirecciones y recursos secundarios de manifiestos.
- Resolver DNS y conectar al destino validado; no aceptar un segundo DNS no verificado.
- Rechazar URLs con userinfo cuando implique credenciales no aportadas.
- La validación existente ya aplica SSRF; el crawler debe usar la misma primitiva, no una copia.

Verificación: matriz de pruebas con destinos internos, redirecciones encadenadas y manifiestos que apuntan a
loopback. Se exige probar las cabeceras efectivamente recibidas en dos orígenes locales (regla ya aplicada
en la capa existente).

## 3. Límites de recursos

| Recurso | Límite |
|---|---|
| Tamaño de documento | 10 MiB (default) |
| Tamaño descomprimido | Igual o menor, con corte |
| Referencias por documento | 500 |
| Nodos recorridos | Tope explícito |
| Profundidad | 3 |
| Documentos por corrida | 500 |
| Descargas simultáneas | 8 |
| Tiempo por solicitud | 10 s |
| Tiempo por proveedor | 300 s |
| Tiempo por corrida | 30 min |
| Procesos externos | Solo ffprobe, en L4, con semáforo global |
| Memoria | Acotada por streaming y lotes |
| Disco | Caché con cuota; temporales en `/tmp/opencode`, limpieza tras uso |

## 4. Credenciales y secretos

- No registrar contraseñas ni tokens.
- No exponer URLs Xtream con credenciales; Xtream es modalidad B con entrada explícita.
- No compartir cabeceras sensibles entre orígenes.
- No persistir secretos en claro salvo la URL operativa necesaria, en archivo `0600` y fuera del journal
  (§`07` §7).
- Claves de proveedores por variable de entorno o archivo restringido.
- Redacción por denegación: se oculta userinfo, query, fragmento y segmentos de ruta salvo el último inocuo.

## 5. Restricciones (no evasión)

El Scanner **no**:

- evade DRM;
- evade autenticación;
- salta CAPTCHA;
- elude geobloqueos;
- evade cuotas ni rate-limit;
- vulnera servidores;
- accede a recursos privados sin autorización;
- usa proxies para ocultar abuso.

Un recurso protegido se registra como `access_forbidden`/`auth_required`, no se fuerza. La disponibilidad
pública de una URL **no** autoriza su redistribución: descubrimiento, acceso, análisis y redistribución
tienen políticas separadas (§`01` §2.3).

## 6. Defensa en profundidad

1. Validación de esquema y URL antes de encolar.
2. Validación SSRF antes de conectar y en cada salto.
3. Límites de tamaño y tiempo en el transporte.
4. Parseo sin ejecución y con topes.
5. Extracción sin confiar en el contenido.
6. Validación de recursos secundarios con la misma política.
7. Exportación gobernada por D5.
8. Registro redactado y auditable.

## 7. Riesgos residuales

- Un proveedor externo puede devolver resultados maliciosos; el diseño no confía en ellos.
- La detección de DNS rebinding depende de la implementación de red; se verifica con pruebas específicas.
- El cifrado de la frontier es una decisión abierta (`PR-07`).
- La legalidad del uso final depende del operador; el sistema no puede garantizarla.

## 8. Criterios de aceptación asociados

| Requisito | Verificación |
|---|---|
| RNF-04 SSRF robusta | P: matriz de destinos internos/redirecciones |
| RNF-02 Recursos acotados | P: documentos y colas bajo límite |
| RNF-05 Sin evasión | R: política; P: recurso protegido no se fuerza |
| RNF-06 Redacción | P: journal/informes sin secretos |
| RNF-07 Cancelación | P: señal sin estado ambiguo |
