// Package journal escribe el registro de una corrida con redacción por denegación.
// Nunca guarda URLs en claro, cabeceras ni secretos.
package journal

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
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
	Started   time.Time
	// Environment solo contiene datos técnicos no sensibles (D4). Nunca rutas
	// privadas, credenciales ni valores de configuración.
	Environment map[string]string
}

// RealClock implementa contract.Clock con el reloj del sistema.
type RealClock struct{}

// Now devuelve la hora actual en UTC.
func (RealClock) Now() time.Time { return time.Now().UTC() }

// TechnicalEnvironment produce únicamente datos técnicos no sensibles para D4.
// No incluye rutas, variables de entorno ni credenciales.
func TechnicalEnvironment(version string) map[string]string {
	return map[string]string{
		"os":         runtime.GOOS,
		"arch":       runtime.GOARCH,
		"go_version": runtime.Version(),
		"cpus":       fmt.Sprintf("%d", runtime.NumCPU()),
		"version":    version,
	}
}

// levelNumber convierte contract.Level a la numeración L0–L5 del contrato
// documental: L5 (advance) es 5, aunque el enum interno de Level valga 6 porque
// incluye `none` en el índice 0. No cambia el significado de los niveles.
func levelNumber(l contract.Level) int {
	if l == contract.LevelNone {
		return 0
	}
	return int(l) - 1
}

// Journal escribe events.jsonl, summary.json y, si se pide, state.jsonl.
type Journal struct {
	dir          string
	events       *os.File
	state        *os.File
	clock        contract.Clock
	started      time.Time
	states       map[string]int
	levels       map[string]int
	warnings     map[string]int
	sources      map[string]int
	verdicts     int
	lastObserved time.Time
	seq          uint64
	finished     time.Time
	info         RunInfo
	closed       bool
}

// New crea el directorio de la corrida y escribe run.json.
func New(baseDir string, info RunInfo, withState bool, clk contract.Clock) (*Journal, error) {
	if clk == nil {
		clk = RealClock{}
	}
	if info.Started.IsZero() {
		info.Started = clk.Now()
	}
	if info.Environment == nil {
		info.Environment = TechnicalEnvironment(info.Version)
	}
	suffix, err := atomicfile.RandomHex(3)
	if err != nil {
		return nil, fmt.Errorf("identificador de corrida: %w", err)
	}
	id := "run-" + info.Started.Format("20060102T150405Z") + "-" + suffix
	dir := filepath.Join(baseDir, id)
	// El journal contiene huellas y URLs redactadas: mismo criterio que la corrida
	// de descubrimiento (0700/0600), nunca permisos de lectura para terceros.
	if err := os.MkdirAll(dir, 0o700); err != nil {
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
	f, err := os.OpenFile(filepath.Join(dir, "events.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("events.jsonl: %w", err)
	}
	j.events = f
	// Un journal reabierto continúa la secuencia persistida: nunca reinicia un
	// seq ya usado (DEF-21), incluso tras reanudar una corrida.
	if seq := lastEventSeq(filepath.Join(dir, "events.jsonl")); seq > j.seq {
		j.seq = seq
	}
	if withState {
		sf, err := os.OpenFile(filepath.Join(dir, "state.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("state.jsonl: %w", err)
		}
		j.state = sf
	}
	return j, nil
}

// Dir devuelve el directorio de la corrida.
func (j *Journal) Dir() string { return j.dir }

type evidenceLine struct {
	Level    string `json:"level"`
	LevelNum int    `json:"level_num"`
	OK       bool   `json:"ok"`
	Code     string `json:"code"`
	Detail   string `json:"detail,omitempty"`
	// DurMS siempre se serializa: `dur_ms` forma parte del contrato canónico.
	DurMS int64 `json:"dur_ms"`
}

type warningLine struct {
	Code  string `json:"code"`
	Class string `json:"class"`
}

type eventLine struct {
	// Seq es la secuencia única y monótona del journal, no la posición del canal.
	Seq         uint64         `json:"seq"`
	Type        string         `json:"type,omitempty"`
	ChannelSeq  int            `json:"channel_seq,omitempty"`
	TS          string         `json:"ts"`
	TSObserved  string         `json:"ts_observed"`
	TSWritten   string         `json:"ts_written"`
	Fingerprint string         `json:"fingerprint"`
	URL         string         `json:"url"`
	State       string         `json:"state"`
	Level       string         `json:"level"`
	LevelNum    int            `json:"level_num"`
	Attempts    int            `json:"attempts"`
	Evidence    []evidenceLine `json:"evidence,omitempty"`
	Warnings    []warningLine  `json:"warnings,omitempty"`
}

// Verdict registra un veredicto. La URL se redacta y la huella es de los bytes exactos.
func (j *Journal) Verdict(v contract.Verdict) error {
	if j.closed {
		return fmt.Errorf("journal cerrado")
	}
	observedAt := j.clock.Now()
	j.lastObserved = observedAt
	writtenAt := j.clock.Now()
	j.seq++
	line := eventLine{
		Seq:         j.seq,
		Type:        "validation",
		ChannelSeq:  v.Channel.Seq,
		TS:          observedAt.Format(time.RFC3339),
		TSObserved:  observedAt.Format(time.RFC3339),
		TSWritten:   writtenAt.Format(time.RFC3339),
		Fingerprint: v.Channel.Fingerprint(),
		URL:         v.Channel.Redacted(),
		State:       v.State.String(),
		Level:       v.Level.String(),
		LevelNum:    levelNumber(v.Level),
		Attempts:    v.Attempts,
	}
	for _, e := range v.Evidence {
		line.Evidence = append(line.Evidence, evidenceLine{
			Level: e.Level.String(), LevelNum: levelNumber(e.Level),
			OK: e.OK, Code: e.Code, Detail: redactDetail(e.Detail),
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

// Export registra en events.jsonl la exportación confirmada de un canal. Solo
// se llama después del rename atómico: nunca se escribe un `export` especulativo.
func (j *Journal) Export(fingerprint, rawURL string, committed bool) error {
	if !committed {
		return fmt.Errorf("journal: export requiere rename confirmado")
	}
	if j.closed {
		return fmt.Errorf("journal cerrado")
	}
	observedAt := j.clock.Now()
	j.lastObserved = observedAt
	writtenAt := j.clock.Now()
	j.seq++
	line := eventLine{
		Seq: j.seq, Type: "export", TS: observedAt.Format(time.RFC3339),
		TSObserved: observedAt.Format(time.RFC3339), TSWritten: writtenAt.Format(time.RFC3339),
		Fingerprint: fingerprint, URL: contract.Redact(rawURL), State: "exported",
	}
	if j.events != nil {
		if err := json.NewEncoder(j.events).Encode(line); err != nil {
			return fmt.Errorf("escribir evento de exportación: %w", err)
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
	finished := j.clock.Now()
	j.finished = finished
	// run.json se reescribe al cerrar con finished/duration_ms coherentes con
	// summary.json (DEF-22); ambas representaciones salen del mismo instante.
	if err := j.writeRunJSON(); err != nil {
		return err
	}
	observed := j.lastObserved
	if observed.IsZero() {
		observed = j.started
	}
	// D1: el instante observado y el de escritura son distintos. Los campos son
	// aditivos: un summary.json anterior sigue siendo legible sin pérdida.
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
		"finished":          finished.Format(time.RFC3339),
		"duration_ms":       finished.Sub(j.started).Milliseconds(),
		"ts_observed":       observed.Format(time.RFC3339),
		"ts_written":        finished.Format(time.RFC3339),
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
		"version":     j.info.Version,
		"command":     redactArgs(j.info.Command),
		"config":      redactedConfig(j.info.Config),
		"seed":        j.info.Seed,
		"started":     j.started.Format(time.RFC3339),
		"sources":     sourceIDs(j.info.Sources),
		"partial":     j.info.Partial,
		"environment": j.info.Environment,
	}
	if !j.finished.IsZero() {
		info["finished"] = j.finished.Format(time.RFC3339)
		info["duration_ms"] = j.finished.Sub(j.started).Milliseconds()
	}
	path := filepath.Join(j.dir, "run.json")
	return atomicfile.Publish(path, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(info)
	}, func(data []byte) error {
		var out map[string]any
		return json.Unmarshal(data, &out)
	})
}

// redactedConfig serializa la configuración y redacta valores sensibles: claves de
// contraseña/secreto/token y URLs absolutas http(s) con userinfo, query o ruta. Un
// valor que no es URL se conserva tal cual (D6).
func redactedConfig(v any) any {
	if v == nil {
		return nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return map[string]string{"error": "configuración no serializable"}
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return map[string]string{"error": "configuración no interpretable"}
	}
	return redactNode(out)
}

func redactNode(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if isSensitiveKey(k) {
				t[k] = "***"
				continue
			}
			t[k] = redactNode(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = redactNode(t[i])
		}
		return t
	case string:
		return redactURLText(t)
	default:
		return v
	}
}

func isSensitiveKey(k string) bool {
	l := strings.ToLower(k)
	return strings.Contains(l, "password") || strings.Contains(l, "secret") || strings.Contains(l, "token")
}

// lastEventSeq devuelve el mayor seq ya persistido en events.jsonl.
func lastEventSeq(path string) uint64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var max uint64
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev struct {
			Seq uint64 `json:"seq"`
		}
		if json.Unmarshal([]byte(line), &ev) == nil && ev.Seq > max {
			max = ev.Seq
		}
	}
	return max
}

// redactDetail aplica la misma denegación por defecto a los detalles de
// evidencia: URLs completas y valores de claves sensibles se tapan (D5/D6).
func redactDetail(s string) string {
	if s == "" {
		return ""
	}
	fields := strings.Fields(s)
	for i, field := range fields {
		if strings.Contains(field, "://") {
			fields[i] = contract.Redact(field)
			continue
		}
		if key, _, ok := strings.Cut(field, "="); ok && isSensitiveKey(key) {
			fields[i] = key + "=***"
		}
	}
	return strings.Join(fields, " ")
}

func redactURLText(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	// Redacción por defecto, no por allowlist: un esquema no HTTP (rtsp, udp, …) o
	// una URL no interpretable también se tapan. contract.Redact devuelve
	// `esquema:***` o `***`, nunca el original.
	return contract.Redact(s)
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
