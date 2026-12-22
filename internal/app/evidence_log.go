package app

import (
	"sync"
	"time"

	"scanneriptv/internal/contract"
)

// Los emisores de evidencia del validador comparten este reloj por corrida. La
// clave es la dirección del slice de evidencia, distinta para cada validate;
// se registra al inicio y se retira al final, sin estado global persistente.
var evidenceClocks sync.Map

type evidenceClock struct {
	last time.Time
	mu   sync.Mutex
}

func startEvidenceClock(ev *[]contract.Evidence) {
	evidenceClocks.Store(ev, &evidenceClock{last: time.Now()})
}

func stopEvidenceClock(ev *[]contract.Evidence) {
	evidenceClocks.Delete(ev)
}

// appendTimedEvidence mide el intervalo real desde la observación anterior y lo
// conserva en Evidence.Dur. Sin reloj registrado (llamadas directas en pruebas)
// elintervalo es cero, nunca un valor inventado.
func appendTimedEvidence(ev *[]contract.Evidence, e contract.Evidence) {
	if clock, ok := evidenceClocks.Load(ev); ok {
		c := clock.(*evidenceClock)
		c.mu.Lock()
		now := time.Now()
		dur := now.Sub(c.last)
		if dur < 0 {
			dur = 0
		}
		c.last = now
		c.mu.Unlock()
		e.Dur = dur
	}
	*ev = append(*ev, e)
}
