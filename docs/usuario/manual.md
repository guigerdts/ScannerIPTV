# Manual de usuario — ScannerIPTV

ScannerIPTV es un validador y descubridor local de fuentes IPTV. No es un reproductor, no consulta un
backend propio y no certifica licencias. Todo se ejecuta en el equipo del usuario (Ubuntu/Termux, aarch64).

## 1. Instalación y compilación

```bash
cd ScannerIPTV
make build                 # binario bin/iptvscan, CGO_ENABLED=0
go version                 # Go 1.27 o superior
ffmpeg -version            # requerido para L4; ffprobe 9.0.2 recomendado
```

El driver SQLite es puro Go (`modernc.org/sqlite`); no se necesita CGO para la aplicación. Las pruebas
`-race` requieren CGO y se ejecutan en CI Linux, no en Termux/aarch64.

## 2. Configuración mínima

La CLI usa defaults documentados. Para habilitar el índice, cree un JSON:

```json
{
  "storage": {"path": "catalog/scanneriptv.db", "busy_timeout": "5s", "retention_days": 30},
  "health": {"failure_threshold": 3, "window": "24h", "limit": 10, "timeout": "30s"},
  "epg": {"max_channels": 10000, "max_programmes": 100000, "max_field_bytes": 512,
          "retention_days": 7, "match_by_name": true, "match_confidence": 0.8},
  "export": {"include_warnings": false, "output": "ListaIPTV.m3u"},
  "journal": {"dir": "runs", "keep_runs": 5, "state": false}
}
```

Pase `--config config.json` a cualquier subcomando. El esquema es cerrado: una clave desconocida produce
salida 2 y no crea artefactos. Nunca ponga contraseñas en el JSON: Xtream se lee de variable de entorno o
stdin.

## 3. Flujo clásico (sin cambios)

```bash
bin/iptvscan scan --input lista.m3u --output ListaIPTV.m3u
bin/iptvscan scan --input lista.m3u --include-warnings
bin/iptvscan xtream --host proveedor --user usuario --password-env IPTV_PASS
bin/iptvscan discover --dry-run --report descubrimiento.json
```

Por defecto solo se exportan canales `FUNCIONAL` (D5). `--include-warnings` añade
`FUNCIONAL CON ADVERTENCIAS`; `--strict` anula la configuración que habilitó advertencias. Ningún otro
estado se exporta. XMLTV se pasa con `--epg guia.xmltv` y sigue siendo un archivo auxiliar.

## 4. Índice SQLite

```bash
bin/iptvscan catalog init --config config.json
bin/iptvscan catalog import --dir runs/<run-id> --config config.json
bin/iptvscan catalog project --input lista.m3u --config config.json
bin/iptvscan catalog prune --config config.json
bin/iptvscan catalog query counts --config config.json
bin/iptvscan catalog query channels --state functional --limit 20 --config config.json
bin/iptvscan catalog query observations --channel <id> --config config.json
bin/iptvscan catalog query integrity --config config.json
```

La base es una proyección reconstruible de journal/discovery; borrarla no destruye la evidencia JSONL.
Importar dos veces el mismo directorio no duplica filas. Las consultas muestran solo URLs redactadas.

## 5. Salud

```bash
bin/iptvscan health run --limit 10 --config config.json
bin/iptvscan health query --channel <id> --config config.json
```

`health run` reutiliza la validación L0–L5 sobre hasta `--limit` canales del índice y guarda una observación
por canal. Es un lote invocado por CLI o por el programador del sistema; no hay demonio residente. Los
estados de salud son `healthy`, `degraded`, `unreachable`, `changed` y `unknown`, y nunca reescriben el
estado de validación ni autorizan exportación por sí solos.

## 6. EPG/XMLTV

```bash
bin/iptvscan epg import --file guia.xmltv --config config.json
bin/iptvscan epg match --config config.json
bin/iptvscan epg query --channel <channel_id-del-catálogo> --from 2026-12-22T00:00:00Z --to 2026-12-22T23:59:59Z --config config.json
```

La coincidencia prioriza `tvg-id` exacto; como respaldo usa nombre normalizado, registrando método y
confianza. No se inventa programación. Una guía ausente o corrupta se informa sin cambiar la clasificación
de funcionalidad. Los programas se conservan durante `epg.retention_days`.

## 7. Exportación desde catálogo (opcional)

```bash
iptvscan export --from-catalog --output ListaIPTV.m3u --config config.json
iptvscan export --from-catalog --include-warnings --config config.json
iptvscan export --from-catalog --use-health --epg-required --group "Noticias" --config config.json
```

Sin filtros opcionales aplica exactamente D5. `--use-health` exige salud `healthy` y `--epg-required`
exige al menos un programa; ambos son opt-in. La salida se escribe con publicación atómica (temporal →
verificación independiente → `rename`) y se genera un manifiesto redactado con el motivo de cada decisión.
Un canal importado solo desde JSONL redactado no puede exportarse ni health-checkarse: ejecute primero
`catalog project --input <ruta|URL>` para guardar la URL completa en `channel_endpoints` (política D-A4).
La proyección conserva atributos `#EXTINF` y directivas de metadatos/comentario; las directivas de
transporte (`#EXTVLCOPT`, `#EXTHTTP`) no se persisten para no almacenar credenciales (D6). Para canales que
requieran esas directivas, use la ruta clásica `scan`.

## 8. Códigos de salida

| Código | Significado |
|---:|---|
| 0 | Operación completada; artefacto publicado cuando aplica. |
| 1 | Sin artefacto exportable o fallo operativo. |
| 2 | Error de uso o configuración; no se escaneó nada. |
| 3 | Cancelación por señal; sin artefacto parcial. |

## 9. Seguridad

- SSRF: direcciones privadas, loopback y enlace local bloqueados por defecto (`transport.allow_loopback` solo en configuración de pruebas locales).
- `ffprobe` recibe únicamente archivos locales; nunca URLs ni cabeceras.
- Redacción por denegación en journal, provenance, consultas y manifiestos: se ocultan credenciales, valores de query, fragmento y segmentos de ruta.
- La URL completa solo vive en el M3U publicado y en `channel_endpoints` (SQLite 0600), según D-A4.
- Sin DRM, evasión de geobloqueo ni acceso no autorizado.

## 10. Responsabilidad del usuario

ScannerIPTV informa y valida técnicamente. No certifica propiedad, licencias ni autorización legal de las
fuentes. La exportación se rige solo por D5/L5; el usuario decide el uso conforme a la ley y las condiciones
de sus proveedores.
