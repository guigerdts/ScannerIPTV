# 06 — Descubrimiento recursivo

**Estado: DISEÑADO / NO IMPLEMENTADO.**

## 1. Objetivo

Definir cómo una fuente descubierta conduce a otras, sin explosión de referencias, sin ciclos y con
procedencia completa. La recursión es una capacidad controlada, no un crawl abierto.

## 2. Cadena conceptual

```
página pública → enlace a repositorio → archivo M3U → referencias de canales → recursos multimedia
```

La cadena puede acortarse o ramificarse. Cada arista se registra; cada nodo pasa por dedupe y presupuesto.

## 3. Tipos de referencia

| Tipo | Ejemplo | ¿Se sigue? | Condición |
|---|---|---|---|
| Página → página | HTML con enlaces | Sí | Dentro de profundidad y presupuesto |
| Página → repositorio | Enlace a repo público | Sí | Repositorio accesible por API o web |
| Repositorio → archivo | Archivo M3U en repo | Sí | Tamaño y tipo permitidos |
| Archivo → lista | Descarga de `.m3u`/`.m3u8` | Sí | Parseable como lista |
| Lista → canal | `#EXTINF` + URL | Sí (a validación) | No es "seguir referencia"; es extracción |
| Lista/manifiesto → segmento | HLS media/segmentos | Sí (dominio de validación L3) | Lo hace la capa existente, no el crawler |
| Catálogo → endpoint | JSON/Xtream | Sí | Adaptador disponible |
| Enlace a binario/imagen/video | `.mp4`, `.jpg` | No (como documento) | Se descarta o se trata como recurso de canal |
| `mailto:`, `javascript:`, `data:` | — | No | Esquema no admitido |
| Enlace autenticado/privado | Requiere login | No | Sin credenciales aportadas no se accede |
| Enlace a formulario/acción | POST, búsqueda | No | El crawler solo hace GET de documentos |

## 4. Reglas de seguimiento

1. Solo esquemas `http` y `https`.
2. Solo métodos seguros (`GET`/`HEAD`); nunca `POST` ni acciones mutantes.
3. Solo recursos públicos; nada que requiera autenticación no aportada.
4. Solo tipos de contenido admitidos; se corta por tamaño.
5. Se respeta `robots.txt` y términos.
6. Profundidad máxima: 3 por defecto.
7. Fan-out máximo por documento: 500 referencias; por rama, presupuesto compartido.
8. Un mismo recurso no se procesa dos veces (clave canónica + huella de contenido).
9. Un enlace que cruza a otro origen se trata como nodo nuevo con su propia política de host.
10. Las cabeceras sensibles no cruzan orígenes.

## 5. Detección de ciclos

Dos señales complementarias:

- **Ciclo por URL:** la clave canónica ya fue visitada.
- **Ciclo por contenido:** la huella SHA-256 del cuerpo ya fue procesada (misma lista en otra URL).

Un ciclo detectado se registra como arista descartada con motivo `cycle`, no como error fatal.

## 6. Prevención de explosión

| Control | Efecto |
|---|---|
| Profundidad | Corta cadenas largas |
| Fan-out por documento | Evita que una página con miles de enlaces monopolice |
| Hosts distintos | Evita dispersión a miles de dominios |
| Cola máxima | Evita crecimiento sin cota |
| Presupuesto de solicitudes | Techo duro de coste |
| Tiempo por corrida | Techo temporal |
| Prioridad por profundidad | Procesa lo cercano primero |
| Dedupe antes de encolar | Evita trabajo repetido |

## 7. Priorización

- Menor profundidad primero.
- Dentro de la misma profundidad, señales de valor (tipo de contenido, extensión como pista, contexto del
  enlace) sin confundir pista con verdad.
- Desempate por hash estable para reproducibilidad.
- Una rama que agota presupuesto se marca `budget_exhausted`, no se reintenta indefinidamente.

## 8. Procedencia de cada arista

Toda referencia seguida produce un registro: `parent` (documento de origen), `child` (URL extraída),
`provider`/`query` que inició la cadena, `depth`, `discovered_at`, `reason` (seguida/descartada). Ver §`08`.

## 9. Reanudación

La recursión se apoya en la frontier persistente (§`07`). Reanudar reconstruye el conjunto abierto, respeta
el presupuesto consumido y no repite nodos ya `done`.

## 10. Reproducibilidad

Misma configuración, misma semilla, mismo estado inicial ⇒ mismas decisiones de seguimiento. El orden de
finalización puede variar por latencia de red.

## 11. Ejemplo de corte correcto

```
Inicio: consulta "lista m3u" (proveedor A)
  → página P1 (profundidad 1)
    → enlace a repo R (profundidad 2)
      → archivo lista.m3u (profundidad 3)
        → 120 canales extraídos (a validación)
  → enlace a página P2 (profundidad 2)
    → enlace a P3 (profundidad 3, se procesa)
      → enlace a P4 (profundidad 4: NO se sigue, motivo depth)
```

El presupuesto y la profundidad se registran; el operador puede ver por qué no se siguió P4.

## 12. Criterios de aceptación asociados

| Requisito | Verificación |
|---|---|
| RF-D02 Extensibilidad | R: nuevo tipo de referencia sin tocar crawler |
| RF-D03 Profundidad/presupuesto | P: corte en profundidad 4 con motivo |
| RF-D04 Ciclos/dedupe | P: URL y contenido repetido no se reprocesan |
| RF-D06 Extracción | P: referencias correctas y normalizadas |
| RF-D08 Procedencia | P: cada arista registrada |
| RF-D17 Repetición | E: corridas posteriores amplían cobertura |
