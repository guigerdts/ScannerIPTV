// Package journal escribe el registro de una corrida con redacción por denegación.
// Nunca guarda URLs en claro, cabeceras ni secretos.
package journal

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"scanneriptv/internal/atomicfile"
	"scanneriptv/internal/contract"
)

// RunInfo describe la corrida para run.json.
type RunInfo struct {
	Version   string
	Command   []string
	Config    any
	Seed      int64
	Sources   []contract.SourceID
	Partial   bool
	Failed    []contract.SourceID
	Truncated []contract.SourceID
	// Rights registra las condiciones de uso resueltas por fuente (A-D9); se
	// persisten redactadas (D6) en run.json.
	Rights  []contract.RightsRecord
	Started time.Time
}

// RealClock implementa contract.Clock con el reloj del sistema.
type RealClock struct{}

// Now devuelve la hora actual en UTC.
func (RealClock) Now() time.Time { return time.Now().UTC() }

// Journal escribe events.jsonl, summary.json y, si se pide, state.jsonl.
type Journal struct {
	dir      string
	events   *os.File
	state    *os.File
	clock    contract.Clock
	started  time.Time
	states   map[string]int
	levels   map[string]int
	warnings map[string]int
	sources  map[string]int
	verdicts int
	info     RunInfo
	closed   bool
}

// New crea el directorio de la corrida y escribe run.json.
func New(baseDir string, info RunInfo, keep int, withState bool, clk contract.Clock) (*Journal, error) {
	if clk == nil {
		clk = RealClock{}
	}
	if info.Started.IsZero() {
		info.Started = clk.Now()
	}
	suffix, err := atomicfile.RandomHex(3)
	if err != nil {
		return nil, fmt.Errorf("identificador de corrida: %w", err)
	}
	id := "run-" + info.Started.Format("20060102T150405Z") + "-" + suffix
	dir := filepath.Join(baseDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("crear corrida: %w", err)
	}
	j := &Journal{
		dir:      dir,
		clock:    clk,
		started:  info.Started,
		states:   map[string]int{},
		levels:   map[string]int{},
		warnings: map[string]int{},
		sources:  map[string]int{},
		info:     info,
	}
	if err := j.writeRunJSON(); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "events.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("events.jsonl: %w", err)
	}
	j.events = f
	if withState {
		sf, err := os.OpenFile(filepath.Join(dir, "state.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("state.jsonl: %w", err)
		}
		j.state = sf
	}
	_ = keep
	return j, nil
}

// Dir devuelve el directorio de la corrida.
func (j *Journal) Dir() string { return j.dir }

type evidenceLine struct {
	Level string `json:"level"`
	OK    bool   `json:"ok"`
	Code  string `json:"code"`
	DurMS int64  `json:"dur_ms,omitempty"`
}

type warningLine struct {
	Code  string `json:"code"`
	Class string `json:"class"`
}

type eventLine struct {
	Seq         int            `json:"seq"`
	TS          string         `json:"ts"`
	Fingerprint string         `json:"fingerprint"`
	URL         string         `json:"url"`
	State       string         `json:"state"`
	Level       string         `json:"level"`
	Attempts    int            `json:"attempts"`
	Evidence    []evidenceLine `json:"evidence,omitempty"`
	Warnings    []warningLine  `json:"warnings,omitempty"`
}

// Verdict registra un veredicto. La URL se redacta y la huella es de los bytes exactos.
func (j *Journal) Verdict(v contract.Verdict) error {
	if j.closed {
		return fmt.Errorf("journal cerrado")
	}
	line := eventLine{
		Seq:         v.Channel.Seq,
		TS:          j.clock.Now().Format(time.RFC3339),
		Fingerprint: v.Channel.Fingerprint(),
		URL:         v.Channel.Redacted(),
		State:       v.State.String(),
		Level:       v.Level.String(),
		Attempts:    v.Attempts,
	}
	for _, e := range v.Evidence {
		line.Evidence = append(line.Evidence, evidenceLine{
			Level: e.Level.String(), OK: e.OK, Code: e.Code,
			DurMS: e.Dur.Milliseconds(),
		})
	}
	for _, w := range v.Warnings {
		line.Warnings = append(line.Warnings, warningLine{Code: string(w.Code), Class: w.Class.String()})
		j.warnings[string(w.Code)]++
	}
	j.states[v.State.String()]++
	j.levels[v.Level.String()]++
	j.verdicts++
	if j.events != nil {
		if err := json.NewEncoder(j.events).Encode(line); err != nil {
			return fmt.Errorf("escribir evento: %w", err)
		}
	}
	if j.state != nil {
		rec := map[string]any{
			"seq": v.Channel.Seq, "fingerprint": line.Fingerprint, "state": line.State,
		}
		data, _ := json.Marshal(rec)
		if _, err := j.state.Write(append(data, '\n')); err != nil {
			return fmt.Errorf("escribir estado: %w", err)
		}
	}
	return nil
}

// Partial marca la corrida como parcial con las fuentes implicadas.
func (j *Journal) Partial(failed, truncated []contract.SourceID) {
	j.info.Partial = len(failed)+len(truncated) > 0
	j.info.Failed = failed
	j.info.Truncated = truncated
}

// Close escribe summary.json, cierra archivos y rota corridas antiguas.
func (j *Journal) Close(keep int) error {
	if j.closed {
		return nil
	}
	j.closed = true
	if j.events != nil {
		_ = j.events.Close()
	}
	if j.state != nil {
		_ = j.state.Close()
	}
	// run.json se reescribe al cerrar para reflejar el estado parcial definitivo.
	if err := j.writeRunJSON(); err != nil {
		return err
	}
	summary := map[string]any{
		"partial":           j.info.Partial,
		"verdicts":          j.verdicts,
		"states":            j.states,
		"levels":            j.levels,
		"warnings":          j.warnings,
		"sources":           j.sources,
		"sources_failed":    sourceIDs(j.info.Failed),
		"sources_truncated": sourceIDs(j.info.Truncated),
		"started":           j.started.Format(time.RFC3339),
		"finished":          j.clock.Now().Format(time.RFC3339),
	}
	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicfile.Publish(filepath.Join(j.dir, "summary.json"), func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}, func(b []byte) error {
		var tmp map[string]any
		if err := json.Unmarshal(b, &tmp); err != nil {
			return fmt.Errorf("summary ilegible: %w", err)
		}
		if _, ok := tmp["states"]; !ok {
			return fmt.Errorf("summary sin estados")
		}
		return nil
	}); err != nil {
		return err
	}
	if keep > 0 {
		rotate(filepath.Dir(j.dir), keep)
	}
	return nil
}

func sourceIDs(ids []contract.SourceID) []map[string]string {
	out := make([]map[string]string, 0, len(ids))
	for _, s := range ids {
		out = append(out, map[string]string{
			"kind": string(s.Kind), "label": s.Label, "digest": s.Digest,
		})
	}
	return out
}

// Source cuenta los canales vistos por origen.
func (j *Journal) Source(kind contract.SourceKind) {
	j.sources[string(kind)]++
}

func (j *Journal) writeRunJSON() error {
	info := map[string]any{
		"version": j.info.Version,
		"command": redactArgs(j.info.Command),
		"config":  j.info.Config,
		"seed":    j.info.Seed,
		"started": j.started.Format(time.RFC3339),
		"sources": sourceIDs(j.info.Sources),
		"partial": j.info.Partial,
	}
	if len(j.info.Rights) > 0 {
		redacted := make([]contract.RightsRecord, len(j.info.Rights))
		for i, r := range j.info.Rights {
			redacted[i] = r.Redacted()
		}
		info["rights"] = redacted
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(j.dir, "run.json"), data, 0o644)
}

// redactArgs oculta valores que parezcan secretos sin tocar nombres de archivo.
func redactArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.Contains(a, "://") {
			out[i] = contract.Redact(a)
			continue
		}
		out[i] = a
	}
	return out
}

// rotate conserva las keep corridas más recientes.
func rotate(base string, keep int) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	var runs []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "run-") {
			runs = append(runs, e.Name())
		}
	}
	if len(runs) <= keep {
		return
	}
	sort.Strings(runs)
	for _, name := range runs[:len(runs)-keep] {
		_ = os.RemoveAll(filepath.Join(base, name))
	}
}
