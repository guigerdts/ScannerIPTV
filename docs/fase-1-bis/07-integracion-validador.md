# 07 — Integración con el validador existente

**FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO.** Nada de este documento está implementado. La
capa de validación descrita en §2 **sí** existe y no se modifica.

## 1. Principio

El descubrimiento **produce candidatos**; la validación existente **decide**. La frontera es un contrato
de datos, no una llamada compartida: el descubrimiento no importa `classify`, no emite veredictos y no
conoce la política D5.

## 2. Superficie existente que se reutiliza

Hechos verificados sobre el código actual:

| Elemento | Identificador real | Ubicación |
|---|---|---|
| Ingreso de una fuente | `source.Load(ctx, source.Settings, source.Input) source.Result` | `internal/source/source.go:60` |
| Entrada | `source.Input{Ref, Xtream, Headers}` | `internal/source/source.go:34-38` |
| Salida | `source.Result{ID, Entries, Exportable, State, Channels, Err}` | `internal/source/source.go:41-48` |
| Orquestación | `app.Run(ctx, app.Options) (int, Report)` con `Options.Inputs []source.Input` | `internal/app/app.go:52`, `:31` |
| Identidad de fuente | `contract.SourceID{Kind, Label, Digest}` | `internal/contract/contract.go:87-91` |
| Veredicto | `contract.Journal.Verdict(contract.Verdict) error` | `internal/contract/contract.go:470-473` |
| Clasificación | `classify.Policy.Classify` (único asignador de los nueve estados) | `internal/classify/classify.go:38-98` |
| Publicación | `atomicfile.Publish(path, write, verify)` | `internal/atomicfile/atomicfile.go:21` |
| Redacción/huella | `contract.Redact`, `contract.Fingerprint` | `internal/contract/contract.go:482`, `:573` |

## 3. Veredicto de compatibilidad por elemento

| Elemento | Veredicto | Justificación |
|---|---|---|
| `source.Load` y `source.Input` | **Reutilizar sin cambios** | Un candidato descubierto es, para el validador, una referencia más |
| `source.Result` | **Reutilizar sin cambios** | El descubrimiento no necesita ampliarlo |
| `contract.SourceID` | **Ampliar por valor de enum, no por campo** | §4 |
| `contract.State` (nueve estados) | **Intacto** | Cambiarlo rompería D5 y Fase 1 v1 |
| `contract.Verdict` / `Journal` | **Intacto** | §5: la procedencia no vive en el journal |
| `classify` | **Intacto** | El descubrimiento no clasifica |
| `app.Run` | **Adaptador nuevo, sin firma nueva obligatoria** | §6 |
| `internal/adapters/w3u` | **Intacto** | §4.3 |
| `atomicfile` | **Intacto** | La exportación descubierta usa la misma publicación atómica |

## 4. `SourceKind`: la única ampliación autorizada

`F0A/15:14` y `F0A/16:13` autorizan extender `SourceKind` en Fase 1 bis y nada más. `SourceKind` actual es
`file|http|xtream|direct` (`internal/contract/contract.go:77-84`; `fase-1/01:73-80`), cerrado.

### 4.1 Decisión propuesta

Agregar **un** valor: `SourceDiscovered = "discovered"`.

Semántica: idéntica a `http` en transporte y validación; la diferencia es **declarativa** y sirve para
que el informe distinga una fuente aportada por el operador de una hallada por el motor. No altera
la precedencia de validación, no crea estados y no habilita evidencia.

### 4.2 Por qué no se agrega un campo de procedencia a `SourceID`

Agregar `Provider`, `Query` o `Document` a `SourceID` cambiaría una estructura congelada y obligaría a
tocar `m3u`, `journal` y `app`. La procedencia se une por **huella**, y `SourceID.Digest` reutiliza
`contract.Fingerprint`:

| `SourceKind` | `SourceID.Digest` | Clave de procedencia |
|---|---|---|
| `http` / `discovered` | `contract.Fingerprint(In.Ref)` = `raw_fingerprint` | `raw_fingerprint` (URL raw) |
| `file` | `contract.Fingerprint(absPath)` | `sha256(absPath)` |
| `xtream` | `contract.Fingerprint(scheme://host)` | `sha256(scheme://host)` |

La igualdad `SourceID.Digest == url_fingerprint` **no** es universal: `url_fingerprint` es
`sha256(URL canónica)`. Solo coincide con `SourceID.Digest` para una URL raw cuando la canonicalización no
cambia nada (ni host, ni IDN, ni puerto default, ni fragmento). El join correcto usa `raw_fingerprint` para
`http`/`discovered` y la preimagen propia para `file`/`xtream` (`06` §7.1, §8). Además,
`Channel.Fingerprint()` huella la **URL efectiva** (`c.URL`, no `RawURL`), así que el join por canal usa ese
fingerprint, no el de la fuente.

Consecuencia contractual: **el descubrimiento puede reconstruir la cadena de una fuente URL a partir de su
`SourceID.Digest = raw_fingerprint` sin que `contract` cambie**. Un canal conserva su procedencia per-canal
en el almacén, no en `Channel.Source`.

### 4.3 W3U

`w3u.Current()`, `w3u.Detect(head)` y `w3u.UnsupportedError()` (`internal/adapters/w3u/w3u.go:29,46,39`)
no se modifican. Una referencia W3U descubierta termina en `CatalogExtractionState=unsupported_format`
y **no genera** `source.Input`: no hay parser que la convierta en canales, y registrarla como `http`
produciría un `format_error` indistinguible de una lista rota.

## 5. Journal: por qué no se toca

El journal guarda `fingerprint`, `url` redactada, estado, nivel, intentos, evidencia y advertencias
(`internal/journal/journal.go:116-126`). No tiene —ni debe tener— proveedor, consulta ni documento.

Razón de contrato: `RunInfo` y `eventLine` son el registro de **validación**; mezclarles procedencia
haría que un cambio en el modelo de descubrimiento altere el esquema que D6 ya fijó. La procedencia se
persiste en su propio almacén (`06-procedencia-dedupe.md`) y se une por huella.

Consecuencia: **el journal permanece byte-compatible**. La única información nueva que el run necesita es
la lista de fuentes descubiertas, y ya existe como `RunInfo.Sources []contract.SourceID`
(`journal.go:25`) expresada en `SourceKind=discovered`.

## 6. Contrato del adaptador de ingesta

Interfaz conceptual (Fase 2 bis la implementará; aquí se fija la forma y el comportamiento):

```go
// Package discovery — contrato, no implementación.
type Ingestor interface {
    // Ingest convierte una fuente descubierta y extraída en entradas para el validador.
    // Precondición: la fuente tiene ≥1 canal en ChannelIdentificationState=ready_for_validation
    // y ≥1 camino de procedencia (I-D2).
    // Postcondición: cada canal conserva su procedencia en el almacén; el SourceID usa
    // SourceKind=discovered; no se asigna ningún contract.State.
    Ingest(ctx context.Context, src DiscoveredSource, chans []IPTVChannel) ([]source.Input, error)
}
```

Reglas de comportamiento, todas verificables con pruebas de Nivel 1–2:

1. **No asigna estado.** `Ingest` nunca escribe `contract.State`. El veredicto lo produce `classify`.
2. **No reordena ni deduplica canales ya validados.** El dedupe de canal ocurre en D
   (`ChannelIdentificationState`), antes de la validación.
3. **No crea `SourceID` sin huella.** `Digest` vacío ⇒ error de contrato, no ingesta parcial silenciosa.
4. **No propaga `source.Result.State` como salud.** Ver §8.
5. **Cancelación**: si `ctx` se cancela entre fuentes, las ya publicadas quedan; las no iniciadas no se
   registran como fallidas.
6. **Idempotencia**: ingerir dos veces la misma fuente produce los mismos `task_id`/claves de dedupe y no
   duplica trabajo (`I-D10`).

## 7. Flujo completo

```
Proveedor → DiscoveryQuery → DiscoveredDocument → DiscoveredSource
   → CrawlTask (G) → CatalogExtractionState (C)
   → ChannelIdentificationState (D) → Ingest → source.Input
   → source.Load → app.Run → validate L0–L5 → classify.State
   → consolidación (dedupe + D5) → atomicfile.Publish
```

Cada flecha es una frontera con contrato propio. Ninguna capa adelanta la decisión de la siguiente:
el descubrimiento no sabe si un canal funciona y la validación no sabe de dónde salió.

## 8. Riesgos de integración detectados en el código actual

| Riesgo | Evidencia | Contrato que lo neutraliza |
|---|---|---|
| `source.Result.Exportable` existe y nunca se asigna | `internal/source/source.go:44` | Prohibido usarlo como conteo de canales útiles; el adaptador no lo lee |
| `SourceDirect` no tiene productor | `internal/contract/contract.go:83` | Prohibido inventar productores en descubrimiento |
| `source.Result.State` (`ok`/`truncated`/…) comparte palabras con los nueve estados | `internal/source/source.go:158,197,223,256` | Prohibida toda conversión `source.State → contract.State` |
| `Channel.Source` es único por documento | `internal/contract/contract.go:161`, `internal/m3u/m3u.go:122` | La procedencia múltiple vive en el almacén, no en el canal |
| Evidencia temprana (L0/L1) existe antes de cualquier media | `internal/app/validator.go:169-170` | I-D9: hallazgo ≠ `LevelAdvance` |

## 9. D5 y exportación

- La política D5 es de la consolidación existente y **no se reimplementa** en descubrimiento.
- El descubrimiento no filtra por D5: entrega todo candidato válido; la consolidación decide qué se
  exporta (`ExportState`).
- Un canal descubierto y validado como `functional_with_warnings` sigue la regla D5 vigente: no se
  exporta sin `--include-warnings`. El descubrimiento no puede cambiar ese default.

## 10. Pruebas de contrato de esta frontera

| ID | Prueba | Nivel |
|---|---|---|
| T-INT-01 | Un canal descubierto sin L5 termina `indeterminate`, nunca `functional` | 4 |
| T-INT-02 | `Ingest` no escribe ningún `contract.State` (verificación estática + runtime) | 1 |
| T-INT-03 | `SourceKind=discovered` se acepta en `source.Load` sin cambiar su comportamiento | 2 |
| T-INT-04 | Dos fuentes con el mismo canal conservan ambas procedencias y exportan una | 4 |
| T-INT-05 | Cancelación entre fuentes no marca como fallidas las no iniciadas | 2 |
| T-INT-06 | Ingerir dos veces no duplica trabajo ni canales | 2 |
| T-INT-07 | `source.Result.State` nunca se copia a `contract.State` | 1 |
| T-INT-08 | Journal de un run descubierto es byte-compatible con el esquema D6 | 2 |
