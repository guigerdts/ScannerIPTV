package discovery

import (
	"fmt"
	"time"

	"scanneriptv/internal/contract"
)

// BuildValidationSummary resume los veredictos ya calculados por el validador
// (T1.3). Reutiliza contract.Verdict como única fuente de verdad: no reclasifica,
// no vuelve a ejecutar classify y no inventa observaciones ausentes.
func BuildValidationSummary(verdicts []contract.Verdict, observedAt, writtenAt time.Time) ValidationSummary {
	s := ValidationSummary{
		Total:        len(verdicts),
		StateCounts:  map[string]int{},
		LevelCounts:  map[string]int{},
		ObservedAt:   observedAt,
		WrittenAt:    writtenAt,
		Observations: make([]ValidationObservationReport, 0, len(verdicts)),
	}
	if !observedAt.IsZero() && !writtenAt.IsZero() && writtenAt.After(observedAt) {
		s.DurationMs = writtenAt.Sub(observedAt).Milliseconds()
	}
	for i, v := range verdicts {
		state := v.State.String()
		level := v.Level.String()
		s.StateCounts[state]++
		s.LevelCounts[level]++
		switch v.State {
		case contract.StateFunctional:
			s.Functional++
		case contract.StateFunctionalWithWarnings:
			s.WithWarnings++
		case contract.StateIndeterminate:
			s.Indeterminate++
		default:
			s.NonFunctional++
		}
		dur := int64(0)
		for _, e := range v.Evidence {
			dur += e.Dur.Milliseconds()
		}
		s.Observations = append(s.Observations, ValidationObservationReport{
			ObsID:      fmt.Sprintf("obs-%d", i+1),
			ChannelID:  contract.Fingerprint(channelRef(v.Channel)),
			Verdict:    state,
			Level:      level,
			Attempts:   v.Attempts,
			DurationMs: dur,
		})
	}
	return s
}

func channelRef(c contract.Channel) string {
	if c.URL != "" {
		return c.URL
	}
	return c.RawURL
}
