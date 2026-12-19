# Cierre definitivo de trazabilidad y auditoría pendiente — v0.3.0

Fecha: 2026-12-19. Repositorio: https://github.com/guigerdts/ScannerIPTV. Baseline inmutable: `main`
`ce780b2e546ecf343a516ad1803cc402b68befd8`, tag `v0.3.0`, PR #1 mergeado, release publicado.
No se modifica la versión publicada; este documento es documental y de trazabilidad.

## 1. Estado de A-D2, A-D3, A-D4 y A-D5

| Criterio | Formulación original | Solución efectiva | Evidencia verificable | Clasificación |
|---|---|---|---|---|
| A-D2 | Expansión recursiva dentro de límites; sin crawl ilimitado | `internal/discovery/run.go`: BFS con `max_depth`, `max_candidates`, presupuesto de documentos y `discardByLimit` con motivos tipados | `TestRunMaxDepthRecordsOmittedReferences`, `TestRunMaxCandidatesRecordsRemainingCandidates`, `TestRunRepositoryExpansionTruncationReported`, `TestRunTruncationDetailIsBoundedWithSummary` — PASS | **ACCEPTED_AND_IMPLEMENTED** |
| A-D3 | Distinguir y registrar H1–H9 sin colapsarlos | `SPEC.md` §3.1 define los nueve hechos; `internal/discovery/state_machine.go` proyecta estados G/C y eventos; procedencia conserva linaje | `TestProjectBExhaustive`, `TestMachinesA_C_D_F`, `TestCrawlTransitions`, `docs/fase-1-bis/01-dominio.md` §8 | **ACCEPTED_WITH_DOCUMENTED_LIMITATION** |
| A-D4 | Respetar política de acceso; no evadir controles | `internal/discovery/robots.go` (RFC 9309, Allow/Disallow/Crawl-delay), backoff/cuotas, sin credenciales | `TestRobotsDisallowed`, `TestRobotsLongestMatchAllowWins`, corrida real 2026-12-15 | **ACCEPTED_WITH_DOCUMENTED_LIMITATION** |
| A-D5 | Procedencia y descartes redactados y trazables | `internal/discovery/provenance.go`, `ingest.go`, `discardByLimit`; redacción por denegación D6; no se borra linaje | `TestProvenanceRedactsPersistedURL`, `TestProvenanceRedactionNoSecrets`, `TestIngestRequiresLineage`, `TestRunProvenanceWithoutRightsIsTraceable` | **ACCEPTED_AND_IMPLEMENTED** |

Alternativas descartadas: crawl sin cotas (ILIMITADO, contradice A-D2), colapsar H1–H9 en un solo estado
(pierde trazabilidad, contradice A-D3), ignorar `robots.txt` o usar credenciales para eludir cuotas
(contradice A-D4 y las reglas de trabajo), y persistir URLs completas en procedencia (contradice D6).
Consecuencias: los cortes se registran como descarte tipado y acotado; la identidad de canal se conserva
por huella/ clave; ToS sigue siendo responsabilidad del operador.

## 2. Referencias cruzadas

- `SPEC.md` §3.1 y §22.2 — definición de H1–H9 y criterios de descubrimiento.
- `README.md` §15.1 — checkboxes con evidencia.
- `docs/arquitectura/EVOLUCION-ARQUITECTONICA.md` §21 — matriz de cierre A-D2…A-D5.
- `docs/fase-1-bis/01-dominio.md` §8 — semántica única de H1–H9.
- `docs/auditoria/2026-12-18-aceptacion-global-cierre-a11-a20.md` — A11/A20 y matriz global.
- `docs/auditoria/2026-12-18-ratificacion-def03-consolidacion.md` — DEF-01…DEF-06, N1–N4, CA.
- `docs/operatividad/RELEASE-0.3.0.md` — notas de versión publicada.

## 3. CA-04 y A20

- **CA-04:** `PARTIAL JUSTIFICADO`. No se obtuvo flag `D` con ffprobe 9.0.2 real; la tolerancia de 1 ms no
  tiene confirmación experimental independiente; 11 subcasos unitarios PASS. No se cambia a PASS ni se fabrica evidencia.
- **A20:** `ACCEPTED_WITH_DOCUMENTED_LIMITATION` por decisión del owner. No se atribuye a DEF-04 (corregido).
  Se conserva el riesgo residual de CA-04.

## 4. Resultado de Gentle AI

El flujo nativo `gentle-ai review` se ejecutó sobre un candidato de documentación: `review.start` devolvió
consentimiento `medium` y el owner eligió «Revisar este cambio»; se ejecutó la invocación exacta de
`--consent granted`, creando la autoridad `review-c8292a84d21484b2` con lens `review-reliability`. La
captura del lens no pudo completarse por el proveedor de OpenCode. No existe evidencia de aprobación GGA
nativa y por tanto no se declara aprobado.

## 5. Resultado de GGA nativo

**PENDIENTE / PAUSADO por problema del proveedor.** Detalle en la sección de bloqueo comunicada al owner.
No se cambia de auditor ni se desactiva GGA.

## 6. Hallazgos y correcciones

Los hallazgos de auditoría independiente anterior (URLs redactadas sin proyección, health sobre URLs
redactadas, manifiesto post-commit, directivas y flags) fueron corregidos en `d9c0893` y verificados con
suite completa. No hay hallazgos nuevos en esta ronda documental.

## 7. Verificación final

```text
CGO_ENABLED=0 go test ./... -count=1        -> todos los paquetes ok
CGO_ENABLED=0 go vet ./...                  -> exit 0
gofmt -l .                                  -> vacío
git diff --check                            -> vacío
git status --short                          -> limpio sobre la baseline (salvo este cambio documental)
```

## 8. Commits y referencias de publicación

- Baseline publicada: `ce780b2` (merge PR #1), tag `v0.3.0`, release publicado.
- Trazabilidad: commit local de este documento; publicación pendiente de resolución GGA.

## 9. Riesgos residuales

- GGA nativo sin resultado verificable; no se declara cierre completo.
- CA-04 limitación experimental documentada; A20 excepción aceptada.
- ToS no se interpreta automáticamente (A-D4).
- `-race` local no disponible en `android/arm64`.

## 10. Dictamen de cierre

La trazabilidad documental de A-D2…A-D5 queda **formalizada y coherente** entre README, SPEC y
arquitectura. El cierre completo del proceso queda **PAUSADO** hasta que GGA nativo emita un resultado
verificable. No se declara finalizado mientras esa evidencia no exista.
