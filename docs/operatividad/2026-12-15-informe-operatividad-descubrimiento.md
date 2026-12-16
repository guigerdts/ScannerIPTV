# Informe de operatividad real del descubrimiento — 2026-12-15

> **ESTADO HISTÓRICO (nota de vigencia 2026-12-16).** Este documento se conserva como evidencia histórica de la corrida; no se
> reescribe ningún resultado observado. Posteriormente el propietario adaptó A-D9 a una política de
> responsabilidad del usuario (sin compuerta de derechos) y retiró A16 como criterio de compatibilidad con un
> reproductor externo. **ESTADO VIGENTE:** A-D1, A-D7 y A-D8 siguen verificados por lo aquí registrado, y
> A-D9 rige por la política de responsabilidad vigente; las limitaciones vigentes están en
> `docs/operatividad/2026-12-15-bloqueos-externos.md`.

Este informe registra la evidencia observada al ejecutar `iptvscan discover` **sin
`--input`, sin lista y sin URL inicial** sobre proveedores públicos reales, con
validación L0–L5 y exportación M3U. Cada afirmación tiene su evidencia; nada se infiere
de un HTTP 200.

## 1. Cambio técnico que hizo posible la ruta real

Las pruebas previas mostraban proveedores que respondían pero ningún canal. Causa raíz
diagnosticada: la búsqueda de GitHub/GitLab devuelve **repositorios**, y el motor rastreaba
la página HTML del repositorio, que no contiene la lista; la lista vive en el árbol del
repositorio y se sirve por una URL raw.

Se agregó una capacidad aditiva `RepositoryLister`:

- `RepositoryRef(rawURL)` reconoce **solo la raíz** de un repositorio (`owner/repo`); una
  subpágina no se expande.
- GitHub: `GET /repos/{owner}/{repo}/git/trees/{ref}?recursive=1`, filtra blobs `.m3u`/
  `.m3u8` y construye candidatos `https://raw.githubusercontent.com/{owner}/{repo}/{ref}/{path}`.
- GitLab: `GET /api/v4/projects/{id}/repository/tree?recursive=true&per_page=100`,
  sigue `X-Next-Page`, y construye candidatos `https://gitlab.com/{owner}/{repo}/-/raw/{ref}/{path}`.
- Orden determinista: profundidad de ruta, luego ruta en minúsculas; tope de archivos tras
  ordenar.
- Un fallo al listar el árbol **no pierde el candidato**: cae al rastreo HTML normal.
- Un único camino `admit → enqueue → drain`; la extracción y la validación no cambian.

Cotizaciones nuevas, todas configurables y con default: `discovery.max_repositories` (8),
`discovery.max_repository_files` (50), `discovery.max_channels` (50). Su justificación y
compatibilidad están en [`extension-contrato-fase-4.md`](./extension-contrato-fase-4.md).

## 2. Entorno y comando

- Fecha: 2026-12-15. Entorno: Ubuntu 25.10 PRoot/Termux, aarch64, Go 1.27.4.
- Binario: `CGO_ENABLED=0 go build -o /tmp/opencode/iptvscan ./cmd/iptvscan`.
- Cuota real observada en las sondas: GitHub core `60/h`, search `10/min`; GitLab `500/min`.

Corrida de exploración (sin exportación útil):

```sh
IPTVSCAN_DISCOVERY_STATE_DIR=/tmp/opencode/iptv-runs \
IPTVSCAN_DISCOVERY_MAX_REPOSITORIES=3 IPTVSCAN_DISCOVERY_MAX_REPOSITORY_FILES=5 \
IPTVSCAN_DISCOVERY_MAX_CHANNELS=8 IPTVSCAN_DISCOVERY_MAX_DOCUMENTS=12 \
IPTVSCAN_DISCOVERY_PROVIDER_TIMEOUT=25s IPTVSCAN_DISCOVERY_RUN_TIMEOUT=8m \
./iptvscan discover --export /tmp/opencode/ListaIPTV.m3u --out /tmp/opencode/report-real.json
```

## 3. Corrida A — descubrimiento autónomo real, sin canal funcional

`run_id = 6dea813bbc2147714f80d30e7dbd776a`

| Métrica | Valor |
|---|---:|
| Proveedores | 2 (`github`, `gitlab`) |
| Consultas | 24 |
| Candidatos | 1000 (tope) |
| Repositorios expandidos | 3 |
| Documentos extraídos | 12 |
| Fuentes | 2 |
| Canales entregados al validador | 8 |
| Canales extraídos | **2677** |

Repositorios expandidos (referencia pública): `iptv-org/iptv` (5 listas),
`Free-TV/IPTV` (5 listas), `vbskycn/iptv` (2 listas).

Resultado de validación: `auth_error 1`, `network_error 4`, `indeterminate 3`,
0 exportables; `--export` no produjo artefacto útil y el proceso salió con código 1.

Los tres `indeterminate` alcanzaron L4 y fallaron por motivos reales de stream, no por un
falso positivo:

- `structure.hls_master` + `resources.variant` + `probe.no_input` (manifiesto sin entrada
  local decodificable).
- `probe.ok` + `advance.fetch_failed` (el segmento no se pudo obtener en la ventana).
- `probe.ok` + `advance.discontinuity` (avance no continuo).

Conclusión de A: el motor descubre y extrae listas reales; ningún canal alcanzó L5. No se
declaró nada funcional.

## 4. Corrida B — descubrimiento, L5 y exportación

Misma configuración, semilla `free-tv`, topes `max_repositories=2`,
`max_repository_files=4`, `max_channels=48`, `max_documents=8`, `--include-warnings`.

`run_id = 6f40d93f2548974f8e560fabd8c8cde2`

| Métrica | Valor |
|---|---:|
| Proveedores | 2 |
| Consultas | 2 |
| Candidatos | 114 |
| Repositorios expandidos | 2 |
| Documentos extraídos | 8 |
| Fuentes | 1 |
| Canales entregados | 48 |
| Canales extraídos | **2291** |

Repositorios expandidos: `Free-TV/IPTV` (4 listas) y `artxia/FreedTV` (4 listas). La lista
`playlist.m3u8` de `Free-TV/IPTV` aportó 2190 canales y consumió el tope de entrega; el
informe deja visible la diferencia (`totals.channels = 48`,
`totals.channels_extracted = 2291`). Es una limitación honesta del tope *first-come*
(documentada en §7).

Estados observados: `functional 3`, `unavailable 2`, `auth_error 6`, `format_error 16`,
`network_error 12`, `incompatible 1`, `indeterminate 8`; total 48.

### 4.1 Evidencia L5 de los tres canales funcionales

Cadena completa de evidencia registrada en el journal redactado
(`runs/run-20261215T034900Z-1da7d3/events.jsonl`):

```
transport:net.ok, http:http.ok, structure:structure.hls_master,
resources:resources.variant, probe:probe.ok, advance:advance.ok
transport:net.ok, http:http.ok, structure:structure.hls_media,
resources:resources.segments, probe:probe.ok, advance:advance.ok
transport:net.ok, http:http.ok, structure:structure.hls_master,
resources:resources.variant, probe:probe.ok, advance:advance.ok
```

`advance.ok` es L5: avance temporal de media real medido por nuestro parser sobre bytes
reales (`internal/media`, `internal/app`), no `ffprobe`. El probe L4 usó un archivo local
escrito por nuestro transporte; `ffprobe` nunca hizo red.

Hosts de los canales funcionales (rutas y parámetros redactados conforme a D6):
`https://albportal.net/…`, `https://unlimited1-us.dps.live/…/chunks.m3u8`,
`https://unlimited1-us.dps.live/…/playlist.m3u8`.

Exportación: `ListaIPTV2.m3u`, 688 bytes, **3 entradas `#EXTINF`**, publicada de forma
atómica y releída por el verificador independiente de M3U. Salida del proceso: 0.

## 5. Corrida C — reproducibilidad

Corrida idéntica a B sobre un `state_dir` nuevo (`run_id` nuevo, journal
`run-20261215T034954Z-6e2df1`):

| Métrica | Valor |
|---|---:|
| Candidatos | 114 |
| Repositorios | 2 |
| Documentos | 8 |
| Canales entregados | 48 |
| Canales extraídos | 2291 |
| `functional` | 2 |
| `unstable` | 1 |

La misma consulta descubrió los mismos dos repositorios y la misma lista principal. Dos
canales volvieron a pasar L5 (`advance.ok`) y el tercero quedó `unstable`
(`advance.stability.failed`, fallo de la segunda ventana): es variación de liveness externa,
no del descubrimiento. Se exportaron 2 entradas (`ListaIPTV3.m3u`, 472 bytes); el canal
`unstable` **no** se exportó (D5). Salida del proceso: 0.

## 6. Reanudación

`--resume 6f40d93f2548974f8e560fabd8c8cde2` reabrió el frontier del `state_dir` de B,
recomputó `task_id` URL-blind (D6: no hay URLs completas en disco), reprodujo los mismos
114 candidatos y 2 repositorios, y **no re-descargó documentos**: las tareas ya terminales
se saltaron. No hubo reextracción ni doble validación. Salida 0.

## 7. Límites y riesgos residuales observados

- **Tope `max_channels` first-come.** Una lista grande consume el presupuesto completo; los
  documentos posteriores no aportan canales aunque se cuenten como extraídos. El informe lo
  expone, pero la selección no es por calidad. Es una limitación documentada, no un fallo
  silencioso.
- **Cuota de proveedor.** GitHub core `60/h` sin credenciales limita corridas grandes; la
  corrida usa topes y degradación explícita. No se usan credenciales.
- **Liveness externa.** Los canales públicos cambian entre corridas; `unstable` refleja eso
  y nunca se exporta.
- **Derechos (A-D9).** Las listas son públicas y se usan localmente; no se declara permiso
  de redistribución. A-D9 sigue abierto y es independiente.
- **Reproductor independiente (A16).** No hay `mpv`/`vlc`/`mediainfo` en este entorno; L5 es
  la evidencia propia y no se sustituye por un HTTP 200.
- **W3U.** Sigue pendiente; no se declaró soportado.

## 8. Estado de criterios

| Criterio | Estado | Evidencia |
|---|---|---|
| **A-D1 Descubrimiento real** | **CUMPLIDO (2026-12-15)** | Proveedores `github`/`gitlab`, 24 y 2 consultas reales, APIs públicas, sin `--input` y sin mock; referencia pública `Free-TV/IPTV`, `iptv-org/iptv`, `artxia/FreedTV`, `vbskycn/iptv`; URLs extraídas detectadas como `playlist_m3u`. |
| **A-D7 Extracción real** | **CUMPLIDO (2026-12-15)** | 2291 canales extraídos de `Free-TV/IPTV/playlist.m3u8` y documentos vecinos; 48 entregados; URLs íntegras en el M3U exportado. |
| **A-D8 Validación multimedia real (L5)** | **CUMPLIDO (2026-12-15)** | 3 canales con `advance.ok` sobre bytes reales en la corrida B; 2 en la corrida C. Medido por parser propio. |
| **A-D6 Solo exporta L5 bajo D5** | **OBSERVADO** | M3U B: solo `functional`; M3U C: solo los 2 `functional`; `unstable` no se exporta. |
| A-D9 Derechos | ABIERTO | Sin permiso de redistribución declarado. |
| A16 Reproductor independiente | ABIERTO | Sin player local. |
| A4 / W3U | PENDIENTE | Sin adaptador ni prueba real. |

## 9. Reproducción exacta

```sh
cd /root/ScannerIPTV
CGO_ENABLED=0 go build -o /tmp/opencode/iptvscan ./cmd/iptvscan
IPTVSCAN_DISCOVERY_STATE_DIR=/tmp/opencode/iptv-runs2 \
IPTVSCAN_DISCOVERY_SEEDS=free-tv \
IPTVSCAN_DISCOVERY_MAX_REPOSITORIES=2 IPTVSCAN_DISCOVERY_MAX_REPOSITORY_FILES=4 \
IPTVSCAN_DISCOVERY_MAX_CHANNELS=48 IPTVSCAN_DISCOVERY_MAX_DOCUMENTS=8 \
IPTVSCAN_DISCOVERY_PROVIDER_TIMEOUT=20s IPTVSCAN_DISCOVERY_RUN_TIMEOUT=7m \
/tmp/opencode/iptvscan discover --include-warnings \
  --export /tmp/opencode/ListaIPTV2.m3u --out /tmp/opencode/report-real2.json
```

Los resultados exactos pueden variar con la liveness de los canales públicos; lo que se
reproduce es el descubrimiento de las mismas fuentes, la extracción y la política de
validación/exportación.

## 10. Trazabilidad documental

- Inventario de herramientas: [`herramientas-verificadas.md`](./herramientas-verificadas.md).
- Extensión contractual aditiva: [`extension-contrato-fase-4.md`](./extension-contrato-fase-4.md).
- Documento ODD de la fase: `odd/tasks/fase-4-operatividad-descubrimiento.md`.
- Ticket: `docs/fase-1-bis/11-tickets.md` (`F2B-10`).
