package discovery

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"scanneriptv/internal/contract"
)

// DiscoveryEvent es un evento real de ejecución del descubrimiento. Los datos
// nunca contienen URLs completas: las referencias pasan por contract.Redact.
type DiscoveryEvent struct {
	Seq   uint64         `json:"seq"`
	TS    string         `json:"ts"`
	RunID string         `json:"run_id"`
	Type  string         `json:"type"`
	Ref   string         `json:"ref,omitempty"`
	Data  map[string]any `json:"data,omitempty"`
}

// DiscoveryEvents es el journal aditivo de la corrida de descubrimiento. Se
// escribe en el mismo directorio persistido que report.json y frontier.jsonl,
// con permisos 0600, y permite reconstruir la actividad del scanner (DEF-19/20).
type DiscoveryEvents struct {
	path  string
	runID string
	now   func() time.Time
	seq   uint64
	f     *os.File
}

// OpenDiscoveryEvents abre (o crea) el journal de descubrimiento de una corrida.
func OpenDiscoveryEvents(runDir, runID string, now func() time.Time) (*DiscoveryEvents, error) {
	if now == nil {
		now = time.Now
	}
	path := filepath.Join(runDir, "discovery-events.jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("descubrimiento: journal de eventos: %w", err)
	}
	e := &DiscoveryEvents{path: path, runID: runID, now: now, f: f}
	e.seq = lastDiscoverySeq(path)
	return e, nil
}

func lastDiscoverySeq(path string) uint64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var max uint64
	for _, line := range splitLines(string(data)) {
		var ev DiscoveryEvent
		if json.Unmarshal([]byte(line), &ev) == nil && ev.Seq > max {
			max = ev.Seq
		}
	}
	return max
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// Emit registra un evento con seq único y monótono por corrida.
func (e *DiscoveryEvents) Emit(typ, ref string, data map[string]any) {
	if e == nil || e.f == nil {
		return
	}
	e.seq++
	ev := DiscoveryEvent{
		Seq: e.seq, TS: e.now().UTC().Format(time.RFC3339),
		RunID: e.runID, Type: typ, Ref: redactRef(ref), Data: data,
	}
	enc := json.NewEncoder(e.f)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(ev)
}

func (e *DiscoveryEvents) Close() error {
	if e == nil || e.f == nil {
		return nil
	}
	err := e.f.Close()
	e.f = nil
	return err
}

func redactRef(ref string) string {
	if ref == "" {
		return ""
	}
	if len(ref) > 12 && ref[:7] == "http://" || len(ref) > 13 && ref[:8] == "https://" {
		return contract.Redact(ref)
	}
	return ref
}

// redactedURL devuelve la forma segura de una URL para los datos del evento.
func redactedURL(raw string) string {
	if raw == "" {
		return ""
	}
	return contract.Redact(raw)
}
