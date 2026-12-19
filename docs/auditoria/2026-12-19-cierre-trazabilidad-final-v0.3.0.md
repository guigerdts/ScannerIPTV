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

Preflight selectorless: `gentle-ai review status --cwd . --contract gentle-ai.review-integration/v2
--agent opencode --next-transition` devolvió `fresh_target_ready` y el START exacto para el candidato
`sha256:a027e6a9d000a895237196efb988879f5793372883d5177cd1d914fd0be91053`, linaje
`review-3bd2b3ac2801d2f3`, base `ce780b2e546ecf343a516ad1803cc402b68befd8`, `committed-only`.
Se ejecutó el START exacto; la autoridad quedó en estado `approved` y se quemó con la invocación
provider-issued `review acknowledge-approved`. No se usó consentimiento ni invocación sintetizada.

## 5. Resultado de GGA nativo

**APROBADO.** Evidencia: `gentle-ai.review-acknowledged/v1` con
`action: "acknowledged"`, `lineage_id: "review-3bd2b3ac2801d2f3"`,
`target_identity: "sha256:a027e6a9d000a895237196efb988879f5793372883d5177cd1d914fd0be91053"`,
`consumed_revision: "sha256:67c0607a4a77f605673f14e83397c0b098f2e0404880d80e98ba9e44aadd4bfc"`,
`authority: "burned"`. El STATUS inmediatamente anterior devolvió
`next_reason: "approved_acknowledgement_required"` y el token exacto ejecutado. No hay hallazgos GGA
bloqueantes sobre el candidato documental de trazabilidad.

Los dos commits posteriores son exclusivamente pasivos: registrar el propio resultado GGA y añadir una
nota de trazabilidad al release. El preflight final devolvió
`next_reason: "acknowledged_predecessor_passive_delta"`, `action: "stop"`, sin nueva autoridad: el cambio
es una delta pasiva sobre el candidato aprobado y no requiere nueva revisión. Se conserva esa salida como
evidencia de cobertura del estado final.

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
- Trazabilidad: rama `docs/trazabilidad-v0.3.0`, commit `bcaa8c2`; GGA nativo aprobado sobre ese candidato.
  Publicación documental: PR de trazabilidad y merge seguro pendientes de ejecutar en este cierre.

## 9. Riesgos residuales

- CA-04 limitación experimental documentada; A20 excepción aceptada.
- ToS no se interpreta automáticamente (A-D4).
- `-race` local no disponible en `android/arm64`.

## 10. Dictamen de cierre

La trazabilidad documental de A-D2…A-D5 queda **formalizada, coherente y auditada** entre README, SPEC y
arquitectura. GGA nativo aprobó el candidato y la autoridad fue quemada con evidencia verificable. El cierre
se declara **COMPLETO** para la versión publicada `v0.3.0`, con las limitaciones documentadas de CA-04/A20
y sin nuevas funcionalidades.
