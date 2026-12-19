# ScannerIPTV 0.3.0 — notas de versión

Fecha: 2026-12-18. Rama: `feat/evolucion-integral`. Versión: `0.3.0`.

## Resumen

Primera versión con el producto ampliado completado: índice SQLite reconstruible, Health Monitor por
lotes, EPG/XMLTV persistente y exportación opt-in desde catálogo. La validación L0–L5, la clasificación de
nueve estados, D5, la guarda SSRF, D6 y la publicación atómica se conservan sin regressions.

## Novedades

- `catalog init|import|query`: índice SQLite puro Go (`modernc.org/sqlite`), migraciones por `user_version`,
  permisos 0600/0700, importación idempotente de JSONL y consultas redactadas.
- `health run|query`: monitor acotado por CLI con `HealthState` propio; reutiliza el validador real y nunca
  sobrescribe `contract.State` ni autoriza exportación.
- `epg import|match|query`: guía XMLTV en flujo con programas, coincidencia conservadora por `tvg-id` o
  nombre normalizado, retención y consultas por ventana temporal.
- `export --from-catalog`: planificador opt-in con filtros de salud/EPG/grupo, manifiesto redactado y
  publicación M3U atómica verificada con `m3u.Verify`.
- Configuración cerrada: secciones `storage`, `health` y `epg` validadas por `config.Validate`.
- Documentación de entrega: README §20 y `docs/usuario/manual.md`.

## Compatibilidad

- `scan`, `xtream` y `discover` conservan su comportamiento.
- D5 por defecto: solo `FUNCIONAL`; `--include-warnings` y `--strict` mantienen su semántica.
- D6: journal, frontier, provenance y manifiestos siguen redactados; única excepción ratificada D-A4,
  `channel_endpoints.url` en SQLite 0600.
- `CGO_ENABLED=0` sigue siendo el modo de compilación de la aplicación.

## Instalación y uso

```bash
git clone https://github.com/guigerdts/ScannerIPTV.git
cd ScannerIPTV
git checkout v0.3.0
make build
./iptvscan version
./iptvscan --help
```

Guía completa: `docs/usuario/manual.md`.

## Evidencia

- `CGO_ENABLED=0 go test ./... -count=1`: suite completa en verde.
- `go vet ./...`, `gofmt -l .` y `git diff --check`: limpios.
- Pruebas reales de SQLite, salud, EPG y exportación en los paquetes correspondientes.
- Auditorías y decisiones: `docs/auditoria/`.

## Limitaciones conocidas

- CA-04 permanece `PARTIAL JUSTIFICADO`: no se obtuvo un fixture real con flag `D` ni confirmación
  independiente del límite exacto de 1 ms; A20 fue aceptado por el owner como excepción documentada.
- `-race` local no disponible en `android/arm64`; CI Linux es la evidencia externa.
- La exportación y el health check desde catálogo no pueden usar endpoints importados solo desde JSONL
  redactado: requieren `catalog project --input` para guardar la URL completa bajo D-A4.
- La proyección en catálogo conserva atributos `#EXTINF` y directivas de metadatos/comentario; las
  directivas de transporte con posibles credenciales no se persisten (D6). Para esos canales use `scan`.

## Trazabilidad posterior al release

El 2026-12-19 se formalizó el cierre de A-D2…A-D5 (ACCEPTED_AND_IMPLEMENTED / ACCEPTED_WITH_DOCUMENTED_
LIMITATION según cada caso) y se obtuvo aprobación de GGA nativo sobre la documentación de trazabilidad.
Detalle: `docs/auditoria/2026-12-19-cierre-trazabilidad-final-v0.3.0.md`. El tag `v0.3.0` no se modifica.
