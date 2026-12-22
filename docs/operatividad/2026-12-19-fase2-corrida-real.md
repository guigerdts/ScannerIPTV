# Evidencia real de descubrimiento — Fase 2 v0.4.0 (2026-12-19)

Documento de evidencia operativa. Las corridas se ejecutaron con el binario real del repositorio sobre la API
pública oficial de GitHub, sin credenciales, sin scraping HTML, sin evasión de controles y con topes estrictos.
Los artefactos quedaron fuera del repositorio, bajo `/tmp/opencode/iptvscan-real-*`, sin tocar `catalog/`,
`runs/`, `discovery-runs/`, `config.json` ni `descubrimiento-real.json`.

## Condiciones

- Comando: `CGO_ENABLED=0 go run ./cmd/iptvscan discover --config <config> --out <report>`.
- Configuración: proveedor `github`, semilla `iptv m3u`, `page_size=30`, `max_pages=2`,
  `max_candidates=60`, `max_depth=0`, `max_documents=1`, `max_channels=1`, `provider_timeout=30s`,
  `run_timeout=2m`, `concurrency=1`, `per_host=1`.
- Acceso: API REST pública `https://api.github.com/search/repositories`, `Accept: application/vnd.github+json`,
  `User-Agent: iptvscan-audit`. Cuota observada por curl: `search.limit=10`, `remaining=9` tras la primera
  petición. No se agotó la cuota ni se reintentó una respuesta 429.
- Red: `rel="next"` real devuelto por la API en la consulta de 30 resultados; la segunda respuesta no devolvió
  `next`. Los tokens de paginación se registran solo como hash (`next_token_hash`), nunca en claro.

## Corrida A — paginación por límite configurado

- `run_id`: `9186f4d70b447a14ca09d4e93f6df0a0` (primera), `bc3e89e9913d785540b2b5174b2ad867` (corrida final tras corregir el motivo del corte).
- Consulta: `iptv m3u` (`q1:7c125fa1…`).
- Páginas: 2 eventos `provider_page`; página 1 `count=30`, `next_token_hash=220d9c833a657b1f`;
  página 2 `count=30`, `next_token_hash=""`.
- `QueryReport`: `pages=2`, `candidates=60`, `stop_reason=max_pages` tras corregir la precedencia del motivo.
- Candidatos: 60; relevancia `accepted=60`, con razones `iptv_signal:m3u8` / `m3u` y
  `list_extension:.m3u8` / `.m3u`; `rejected=0`.
- Extracción: 1 documento, 2.190 canales extraídos; 1 canal entregado al validador; resto `limited` con
  motivo `channel_limit`; 974 repetidos contabilizados como `channel_duplicate`; 100 referencias
  descartadas por `depth_exceeded`.
- Validación: 1 canal, 0 exportables; estado `unavailable`. Código de salida 1: el descubrimiento publicó
  su informe y la validación no encontró un canal funcional. Esto no es un fallo del descubrimiento.

## Corrida B — agotamiento real y reanudación

- `run_id`: `5c4ae197e1f6bb65b5973b64c5810c77`.
- Consulta: `iptv m3u8 playlist in:name` (`q1:48d0f620…`), con 5 repositorios en total.
- Página única: `count=5`, `next_token_hash=""`, `stop_reason=exhausted`. No se inventó una segunda página.
- Reanudación: `discover --resume <run_id>` con la misma configuración; duración 42 ms; el journal solo
  añadió `run_started`, `provider_query` y `run_finished`; `provider_page` sigue en 1 y no se descargó
  ningún documento. El informe reanudado conserva `pages=1`, `stop_reason=exhausted`.

## Métricas de precisión (corpus etiquetado)

Corpus: `internal/discovery/testdata/relevance_corpus.jsonl`, 60 referencias, 8 categorías
(listas IPTV, manifiestos HLS, recursos multimedia, catálogos/directorios, páginas informativas,
repositorios, documentos irrelevantes y URLs inválidas).

`TestRelevanceCorpusMetrics`: `accuracy=1.000`, `precision(accepted)=1.000`, `recall(accepted)=1.000`,
`tp=34`, `fp=0`, `fn=0`, `tn=26`. Es un corpus sintético etiquetado y reproducible: no sustituye una
medición de precisión sobre resultados web reales con verdad fundamental verificada.

## Límites de la evidencia

- GitHub y GitLab son proveedores reales y autónomos por consulta de texto; no requieren URLs manuales.
- `webindex` y `websearch` son adaptadores funcionales probados localmente con servidor HTTP, pero no se
  ejecutaron contra superficies públicas reales: requieren un índice o endpoint autorizado configurado.
- No se ejecutó integración real con motores de búsqueda generales, blogs, foros ni catálogos arbitrarios.
- DEF-07 y DEF-18 permanecen parciales: falta evidencia de descubrimiento web amplio y de precisión medida
  sobre resultados reales con ground truth.

## Corrida C — descubrimiento amplio multi-superficie (cierre)

- `run_id`: `671b364183696f6134440381693bfe57` (corrida `multi4`, artefactos bajo
  `/tmp/opencode/iptvscan-real-*-multi4`). Configuración: proveedores `hn`, `iptvindex`, `gitlab`;
  semilla `iptv m3u`; `page_size=20`, `max_pages=2`, `max_candidates=90`, `max_hosts=50`,
  `max_documents=2`, `run_timeout=3m`; journal redirigido a la carpeta de la corrida para no tocar `runs/`.
- Proveedores operativos: 3/3 (`hn`, `iptvindex`, `gitlab`), ninguno degradado.
- Consultas: GitLab 2 páginas × 20 resultados (`max_pages`); HN 2 páginas × 20/11 resultados
  (`max_pages`); índice público 1 página × 20 entradas (`exhausted`). Sin errores de proveedor.
- Candidatos admitidos: 80 — GitLab 30, HN 30, índice público 20. Clasificación: 37 `accepted`,
  42 `uncertain`, 1 `rejected`; cada candidato conserva razones y procedencia.
- Superficies cubiertas en evidencia real: repositorios (GitLab), foro (Hacker News vía Algolia) y
  catálogo público (iptv-org). GitHub sigue cubierto por las corridas A/B anteriores.
- Tiempo total: 13,3 s. Sin cuotas agotadas. `runs/` quedó intacto.

## Métricas separadas de precisión

| Corpus | Filas | Categorías | Accuracy | Precision(accepted) | Recall(accepted) | FP | FN | Uncertain |
|---|---|---|---|---|---|---|---|---|
| Sintético `relevance_corpus.jsonl` | 60 | 8 | 1.000 | 1.000 | 1.000 | 0 | 0 | — |
| Real `relevance_real_corpus.jsonl` | 60 | 5 (3 proveedores) | 0.883 | 0.750 | 0.947 | 6 | 1 | 36 |

Los seis falsos positivos se concentran en repositorios y páginas de herramientas cuyo título o ruta
contiene `iptv`/`m3u` sin ser listas reproducibles; se conservan como `accepted` y quedan trazables
para su posterior filtrado. La disponibilidad multimedia no se infiere de esta clasificación: sigue
dependiendo de L0–L5.

## Superficies evaluadas y no integradas

- Gitea.com: API pública respondió, pero `robots.txt` declara `Disallow: /api/*`; se descartó por política,
  sin evasión. Context7 confirmó el contrato de paginación `page`/`limit` y `Link`.
- Codeberg: respuesta HTTP 429 con mensaje de alta carga en búsqueda; no se integró ni se reintentó.
- Bitbucket: el endpoint consultado devolvió 404 (`there is no API hosted at this URL`); no se integró.
- DuckDuckGo Instant Answer: respondió 200 pero sin resultados web utilizables; no se integró.
