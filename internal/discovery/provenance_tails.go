package discovery

import (
	"time"

	"scanneriptv/internal/contract"
)

// TailOutcomes describe el desenlace de la validación y la exportación ya
// confirmada, para cerrar el grafo Provider→…→Endpoint→Validation→Export.
type TailOutcomes struct {
	Verdicts  []contract.Verdict
	ChannelID map[string]string // fingerprint del canal → ChannelID del informe
	Exported  map[string]bool   // fingerprint del canal → exportado tras rename
}

// RecordTailOutcomes agrega los nodos finales de procedencia al run de
// descubrimiento, sin borrar ni reescribir los nodos existentes. Los IDs de
// canal vienen del informe persistido, por lo que el grafo queda conectado.
func RecordTailOutcomes(runDir, runID string, out TailOutcomes, now func() time.Time) error {
	if now == nil {
		now = time.Now
	}
	store, err := OpenProvenance(ProvenanceOptions{Dir: runDir, RunID: runID, Now: now})
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	for _, v := range out.Verdicts {
		fp := contract.Fingerprint(v.Channel.URL)
		parent := out.ChannelID[fp]
		if parent == "" {
			continue
		}
		parent = "chan-" + parent
		if rec, err := NewRecord(RecordInput{
			ID: "endpoint-" + fp[:12], SubjectKind: SubjectEndpoint,
			SubjectID: fp, ParentID: &parent,
			Depth: 0, RawURL: v.Channel.URL, Verdict: VerdictKept,
			Evidence: map[string]string{"level": v.Level.String()}, RunID: runID, Now: now(),
		}); err == nil {
			_, _, _ = store.Record(rec)
		}
		validationID := "validation-" + fp[:12]
		if rec, err := NewRecord(RecordInput{
			ID: validationID, SubjectKind: SubjectValidation,
			SubjectID: fp, ParentID: &parent, Verdict: VerdictKept,
			Evidence: map[string]string{
				"state": v.State.String(), "level": v.Level.String(),
			}, RunID: runID, Now: now(),
		}); err == nil {
			_, _, _ = store.Record(rec)
		}
		if out.Exported[fp] {
			if err := store.MarkExported(validationID, true, now()); err != nil {
				continue
			}
			exportParent := validationID
			if rec, err := NewRecord(RecordInput{
				ID: "export-" + fp[:12], SubjectKind: SubjectExport,
				SubjectID: fp, ParentID: &exportParent, Verdict: VerdictExported,
				Evidence: map[string]string{"committed": "true"}, RunID: runID, Now: now(),
			}); err == nil {
				_, _, _ = store.Record(rec)
			}
		}
	}
	return nil
}
