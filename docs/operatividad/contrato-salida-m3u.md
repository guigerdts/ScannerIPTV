# Contrato de salida M3U (propio)

Fecha: 2026-12-16. Precedencia: `README.md` (fuente de verdad operativa) → `SPEC.md` v2 (documento
normativo) → ADR → contratos Fase 1 bis → tickets → código/pruebas. `AGENTS.md` contiene solo reglas de
trabajo para agentes y no define producto.

## Alcance

ScannerIPTV **no es un reproductor** ni un módulo de una app de reproducción. Su producto hacia
cualquier reproductor es un archivo M3U UTF-8 válido y autocontenido. La verificación de
compatibilidad es **interna y sintáctica**: no depende de, ni exige, un reproductor externo
concreto, y la interoperabilidad con un tercero no es un criterio de cierre del producto.

No se introducen Media3, Android TV, favoritos, EPG visual ni UI de reproducción: quedan fuera de
alcance.

## Estado

| Aspecto | Estado | Evidencia |
| --- | --- | --- |
| Contrato de salida M3U (escritor, directivas, UTF-8, exclusión DRM) | VERIFIED | `internal/m3u/testdata/contrato-salida.m3u`, `TestOutputContractFixtureRoundTrip` |
| Verificación independiente del artefacto antes del rename | VERIFIED | `internal/m3u/m3u.go` `Verify(r, strict)`, `internal/app/app.go` publicación atómica |
| Saneamiento de metadatos y verificación estricta (v0.5.1) | VERIFIED | pruebas `TestWriterSanitizes*`, `TestVerifyStrict*`, `TestPublishSanitizes*` en `internal/m3u` e `internal/app` |
| Compatibilidad sintáctica interna | VERIFIED | fixture + pruebas de `internal/m3u` y `internal/app` |

No existe bloqueo externo de interoperabilidad: la compatibilidad con un reproductor concreto no es
un requisito del producto. Cualquier reproductor que consuma M3U UTF-8 estándar puede importar el
archivo; verificarlo en un tercero es una comprobación opcional del operador, no una condición de
aceptación.

## Contrato verificado

El fixture `internal/m3u/testdata/contrato-salida.m3u` cubre y la prueba confirma:

1. Cabecera `#EXTM3U` y entradas `#EXTINF` bien formadas.
2. Atributos `tvg-id`, `tvg-name`, `tvg-logo`, `group-title` preservados cuando existen.
3. Directivas de transporte/metadatos (`#EXTVLCOPT`, `#EXTHTTP`, `#EXTGRP`) preservadas en su orden y
   antes de la URL de su entrada.
4. UTF-8 válido en nombres (incluido `—` y acentos).
5. URLs absolutas preservadas byte a byte (tokens y query incluidos); relativas resueltas contra su base.
6. Entrada con `#KODIPROP` (licencia/descifrado) no se exporta; la lista resultante verifica con
   `m3u.Verify(r, true)`.
7. En el pipeline completo, el artefacto se escribe en temporal, se re-parsea, se verifica cada par
   `#EXTINF`/URL y solo entonces se mueve atómicamente (invariante de publicación de `README.md` §11).
8. **Saneamiento y serialización únicos (v0.5.1, F-01):** todo nombre y atributo pasa por
   `m3u.SanitizeMetadata`; CR, LF y caracteres de control no pueden inyectar entradas, directivas ni URLs;
   comillas (`"`) y barras invertidas (`\`) se escapan como `\"`/`\\` y el parser las desescapa de forma
   coherente. El escritor re-serializa `#EXTINF` con `SynthesizeEXTINF` en lugar de confiar en `RawEXTINF`;
   `#KODIPROP`/directivas no permitidas se omiten y las directivas permitidas pasan por
   `serializeDirective`. Una URL o atributo no serializable de forma segura se rechaza con error explícito.
9. **Verificación estricta y publicación:** `m3u.Verify(r, true)` rechaza caracteres de control y
   emparejamientos inválidos; `app.publish` y `exportplan` verifican en modo estricto antes del rename. El
   rename es el punto de commit: un fallo posterior (manifiesto) queda como diagnóstico `ManifestError` y
   no convierte la publicación confirmada en error.

Comando ejecutado:

```text
CGO_ENABLED=0 go test ./internal/m3u -run TestOutputContractFixtureRoundTrip -count=1 -v
=== RUN   TestOutputContractFixtureRoundTrip
--- PASS: TestOutputContractFixtureRoundTrip (0.00s)
```

## Responsabilidad

La validez técnica del archivo no certifica titularidad, licencias ni autorización legal del
contenido. La advertencia oficial de responsabilidad del usuario aplica a toda exportación y se
replica en `README.md` y en la ayuda de la CLI.
