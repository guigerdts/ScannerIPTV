# ScannerIPTV 0.4.0 — notas de liberación

Versión de corrección integral sobre v0.3.0. Conserva `v0.3.0` y su tag sin cambios.

## Alcance cerrado

- T1.1–T1.3: modelo de resultado, presupuesto unificado y resumen de validación.
- T2.1–T2.3: proveedores extensibles, paginación real, precisión medida.
- T3.1: configuración efectiva, User-Agent único y `catalog project` con presupuesto.
- T4.1–T4.3: H3/H4, diagnóstico redactado y límite de 500 referencias visible.
- T5.1–T5.2: objeto por canal y grafo completo de procedencia.
- T6.1–T6.2: journal, secuencias únicas y evento `export`.
- T7.1–T7.2: reanudación transaccional y concurrencia efectiva.
- T8.1–T8.3: catálogo desde resultados reales, manifiesto cohesionado y regresión de contratos.
- T9.1–T9.2: tabla única de ayuda y matriz de códigos de salida.

## Evidencia de la corrida real de liberación

- Binario: `CGO_ENABLED=0 go build -trimpath`, ELF ARM aarch64.
- Descubrimiento autónomo con proveedores `github`, `hn` e `iptvindex` sobre la consulta `iptv m3u`, sin lista M3U ni colección manual de URLs previa.
- 3 proveedores operativos, 3 consultas, 5 páginas reales con tokens/cursores, 60 candidatos de tres orígenes, 2 documentos, 2.219 canales extraídos, 2.219 objetos de canal (1 `emitted`, 1.234 `limited`, 980 `discarded`).
- 1 canal funcional validado por L5 y exportado en M3U con atributos `#EXTINF` conservados.
- Catálogo SQLite: 2.178 canales importados, 2.178 endpoints, 2.260 aristas de procedencia, `integrity_check` correcto.
- Health check real: `healthy`, `functional`, `advance_ok=true`, URL redactada.
- EPG XMLTV: 1 canal, 1 programa, 1 coincidencia por `tvg-id`, consulta por ventana temporal correcta.
- Reimportación del M3U exportado en catálogo limpio: 1 canal, 1 endpoint, estado `functional`, integridad correcta.
- Manifiesto de exportación con `published: true` y salida 0.

## Limitación conocida

N-04 permanece `PENDING_CONFIRMATION — DIFERIDO`: no hay ejecución válida de `go test -race` sobre el candidato porque el toolchain local es `android/arm64` y el branch no se publicó hasta esta liberación. La CI Linux (`ubuntu-latest`, `CGO_ENABLED=1 go test -race ./...`) queda como verificación futura opcional. Esta limitación está expresamente aceptada y no bloquea la liberación.

## Contratos preservados

L0–L5, D5, SSRF, D6, D-A4, redacción de secretos, identificadores estables, persistencia y reanudación.
