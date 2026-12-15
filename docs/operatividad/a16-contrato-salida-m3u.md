# A16 — Contrato de salida M3U e interoperabilidad con reproductor

Fecha: 2026-12-15. Requisito: SPEC §4.1/§11/§24 (A16, criterio v1). Precedencia:
`AGENTS.md` → `SPEC.md` v2 → ADR → contratos Fase 1 bis → tickets → código/pruebas → README.

## Separación de responsabilidades

ScannerIPTV **no es un reproductor** ni un módulo de una app de reproducción. Su producto hacia el
reproductor es un archivo M3U UTF-8 válido y autocontenido. No se introducen Media3, Android TV, favoritos,
EPG visual ni UI de reproducción: quedan fuera de alcance.

## Estado

| Aspecto | Estado | Evidencia |
| --- | --- | --- |
| Contrato de salida M3U (escritor, redacción de directivas, UTF-8, exclusión DRM) | VERIFIED | `internal/m3u/testdata/a16-compat.m3u`, `TestA16CompatibilityFixtureRoundTrip` |
| Verificación independiente del artefacto antes del rename | VERIFIED | `internal/m3u/m3u.go` `Verify`, `internal/app/app.go` publicación atómica |
| Prueba de interoperabilidad en reproductor independiente real (A16) | BLOCKED_EXTERNAL | Sin reproductor local; CoperNicoTV requiere runtime Android |
| Integración con CoperNicoTV | PENDIENTE EXTERNA | Repositorio presente en `/root/CoperNicoTV`; no se modifica ni se asume ejecutable aquí |

## Contrato verificado

El fixture `internal/m3u/testdata/a16-compat.m3u` cubre y la prueba confirma:

1. Cabecera `#EXTM3U` y entradas `#EXTINF` bien formadas.
2. Atributos `tvg-id`, `tvg-name`, `tvg-logo`, `group-title` preservados cuando existen.
3. Directivas de transporte/metadatos (`#EXTVLCOPT`, `#EXTHTTP`, `#EXTGRP`) preservadas en su orden y
   antes de la URL de su entrada.
4. UTF-8 válido en nombres (incluido `—` y acentos).
5. URLs absolutas preservadas byte a byte (tokens y query incluidos); relativas resueltas contra su base.
6. Entrada con `#KODIPROP` (licencia/descifrado) no se exporta; la lista resultante verifica con
   `m3u.Verify(r, true)`.
7. En el pipeline completo, el artefacto se escribe en temporal, se re-parsea y solo entonces se mueve
   atómicamente (invariante de publicación de `README.md` §11).

Comando ejecutado:

```text
CGO_ENABLED=0 go test ./internal/m3u -run TestA16 -count=1 -v
=== RUN   TestA16CompatibilityFixtureRoundTrip
--- PASS: TestA16CompatibilityFixtureRoundTrip (0.00s)
```

## Bloqueo externo de interoperabilidad (A16)

- **Causa:** no hay reproductor independiente real en el entorno (`mpv`, `vlc`, `mediainfo`, `ffplay`
  ausentes). CoperNicoTV es una app Android/Kotlin (`/root/CoperNicoTV`) y no puede ejecutarse en este
  contenedor Linux/aarch64; no se modifica ni se simula su resultado.
- **Impacto:** la importación y reproducción reales del M3U producido no se pueden observar aquí; el
  contrato de salida sí está verificado contra el fixture.
- **Condición de resolución:** dispositivo/emulador Android con CoperNicoTV (o un reproductor
  independiente instalado) importando un `ListaIPTV.m3u` generado por `iptvscan`, con fuente autorizada
  para la prueba.
- **Responsable:** operador/owner con el dispositivo o la fuente autorizada.
- **Prueba pendiente:** generar la lista con al menos un canal funcional (`FUNCIONAL`), abrirla en el
  reproductor independiente, reproducir y registrar nombre de canal, URL preservada y resultado de
  reproducción observable.
- **Restricciones:** A-D9 sigue aplicando: la importación en el reproductor no convierte un contenido sin
  permiso de redistribución en exportable; `not_applicable` solo cubre entradas manuales del operador.
