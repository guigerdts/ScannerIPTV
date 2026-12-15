package discovery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"scanneriptv/internal/atomicfile"
	"scanneriptv/internal/contract"
)

// La frontier es la cola de tareas de crawl (05 §1). Es un almacén distinto del
// journal de validación D6, que no modela trabajos pendientes: aquí no se escribe
// nada del journal y el journal no se lee.
//
// Persistencia (05 §2): JSONL append-only + snapshot periódico + compactación, todo
// con stdlib y escritura atómica.
//
// Qué se persiste y qué no (05 §8): de cada tarea se guardan el `task_id`
// determinista, su estado G, la profundidad, los intentos, el motivo de desenlace y
// la forma **redactada** de la URL más su huella. La URL completa no se escribe en
// ningún artefacto de run. La reanudación no necesita la URL: el `task_id` es
// determinista (05 §3), así que al re-sembrar las mismas entradas se recalculan los
// mismos identificadores y el log indica cuáles ya están resueltos.
const frontierVersion = 1

// Nombres de evento del log. Los doce primeros son los de F0A/07:32-44; `fetch_start`
// y `retry_ready` son la extensión mínima necesaria para que la máquina G ratificada
// (01 §4.G) sea expresable en el log: sin `fetch_start` el estado `fetching` nunca se
// persistiría, y sin `retry_ready` no existe nombre para «backoff cumplido»
// (`retry_wait → pending`). No añaden estados ni vocabulario de canal.
const (
	EvLogRunStarted      = "run_started"
	EvLogEnqueue         = "enqueue"
	EvLogLease           = "lease"
	EvLogLeaseExpired    = "lease_expired"
	EvLogFetchStart      = "fetch_start"
	EvLogFetched         = "fetched"
	EvLogExtracted       = "extracted"
	EvLogDeferred        = "deferred"
	EvLogRetryReady      = "retry_ready"
	EvLogFailedPermanent = "failed_permanent"
	EvLogDone            = "done"
	EvLogSkipped         = "skipped"
	EvLogBudgetExhausted = "budget_exhausted"
	EvLogRunFinished     = "run_finished"
)

// ErrFrontierIntegrity marca corrupción no reconciliable del log o del snapshot. No
// se repara a medias ni se ignora en silencio (05 §4.1).
var ErrFrontierIntegrity = errors.New("frontier: integridad")

// ConfigRelevant es el subconjunto explícito de configuración que sí cambia el
// `task_id` (05 §3). Ampliarlo o reducirlo es cambio de contrato.
type ConfigRelevant struct {
	MaxDepth              int      `json:"max_depth"`
	MaxDocuments          int      `json:"max_documents"`
	MaxDocumentsPerDomain int      `json:"max_documents_per_domain"`
	AllowedSchemes        []string `json:"allowed_schemes"`
	AllowedContentTypes   []string `json:"allowed_content_types"`
}

// ConfigDigest es el SHA-256 del JSON canónico del subconjunto relevante. Los
// conjuntos se normalizan (minúsculas, orden, sin duplicados) para que el orden de
// declaración no cambie la identidad de una tarea.
func ConfigDigest(c ConfigRelevant) string {
	c.AllowedSchemes = normalizeSet(c.AllowedSchemes)
	c.AllowedContentTypes = normalizeSet(c.AllowedContentTypes)
	data, err := json.Marshal(c)
	if err != nil {
		// La estructura es de tipos primitivos: el marshalling no puede fallar. Si
		// fallara, un digest vacío sería peor que el pánico controlado de un contrato
		// violado; se devuelve el hash de la representación vacía para no colapsar
		// dos configuraciones distintas en el mismo identificador.
		data = []byte("{}")
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func normalizeSet(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// TaskID es `sha256(canonical_url || 0x00 || depth || 0x00 || config_digest)`
// (05 §3, 01 §4.G). Es determinista: no incluye `run_id`.
func TaskID(canonicalURL string, depth int, configDigest string) string {
	h := sha256.New()
	h.Write([]byte(canonicalURL))
	h.Write([]byte{0})
	h.Write([]byte(fmt.Sprintf("%d", depth)))
	h.Write([]byte{0})
	h.Write([]byte(configDigest))
	return hex.EncodeToString(h.Sum(nil))
}

// TaskData es la carga útil de un evento de tarea. Nunca contiene la URL completa.
type TaskData struct {
	Depth       int    `json:"depth,omitempty"`
	Attempts    int    `json:"attempts,omitempty"`
	Reason      string `json:"reason,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Redacted    string `json:"redacted,omitempty"`
}

// FrontierEvent es una línea del JSONL. Los campos son los congelados por F0A/07:30.
type FrontierEvent struct {
	Seq    uint64          `json:"seq"`
	TS     string          `json:"ts"`
	RunID  string          `json:"run_id"`
	TaskID string          `json:"task_id"`
	Type   string          `json:"type"`
	Data   json.RawMessage `json:"data,omitempty"`
}

// TaskRecord es el estado durable de una tarea de crawl.
type TaskRecord struct {
	TaskID      string     `json:"task_id"`
	State       CrawlState `json:"state"`
	Depth       int        `json:"depth"`
	Attempts    int        `json:"attempts"`
	Reason      string     `json:"reason,omitempty"`
	Fingerprint string     `json:"fingerprint,omitempty"`
	Redacted    string     `json:"redacted,omitempty"`
	Seq         uint64     `json:"seq"`
}

// FrontierOptions configura el almacén de una corrida.
type FrontierOptions struct {
	Dir           string // directorio de la corrida (se crea 0700)
	RunID         string // identificador de corrida, nunca vacío en un run real
	ConfigDigest  string // digest del subconjunto relevante de configuración
	Now           func() time.Time
	SnapshotEvery int // eventos entre snapshots; 0 = 1000
}

// Frontier es el almacén de tareas y su log de eventos. Es seguro para uso
// concurrente entre goroutines del mismo proceso; no es multiescritor entre procesos.
type Frontier struct {
	opt     FrontierOptions
	mu      sync.Mutex
	seq     uint64
	tasks   map[string]*TaskRecord
	order   []string
	log     *os.File
	applied int
}

type snapEnvelope struct {
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
	Payload []byte `json:"payload"`
}

type snapPayload struct {
	RunID string       `json:"run_id"`
	Seq   uint64       `json:"seq"`
	Tasks []TaskRecord `json:"tasks"`
}

// OpenFrontier abre (o crea) el almacén: carga el último snapshot válido, reproduce
// el log desde su `seq`, recupera leases huérfanos y deja el archivo listo para
// agregar. Un error de integridad no se repara: se devuelve.
func OpenFrontier(opt FrontierOptions) (*Frontier, error) {
	if opt.Dir == "" {
		return nil, fmt.Errorf("frontier: directorio vacío")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.SnapshotEvery <= 0 {
		opt.SnapshotEvery = 1000
	}
	if err := os.MkdirAll(opt.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("frontier: crear directorio: %w", err)
	}
	// El directorio puede existir con permisos más amplios: el contrato es 0700.
	if err := os.Chmod(opt.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("frontier: permisos del directorio: %w", err)
	}
	f := &Frontier{opt: opt, tasks: map[string]*TaskRecord{}}

	if p, ok := loadSnapshot(f.snapPath(), f.prevSnapPath()); ok {
		f.seq = p.Seq
		for _, t := range p.Tasks {
			rec := t
			if _, exists := f.tasks[rec.TaskID]; !exists {
				f.order = append(f.order, rec.TaskID)
			}
			f.tasks[rec.TaskID] = &rec
		}
	}
	if err := f.replayLog(); err != nil {
		return nil, err
	}
	if err := f.recover(); err != nil {
		return nil, err
	}
	if err := f.openLog(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *Frontier) logPath() string  { return filepath.Join(f.opt.Dir, "frontier.jsonl") }
func (f *Frontier) snapPath() string { return filepath.Join(f.opt.Dir, "frontier.snapshot.json") }
func (f *Frontier) prevSnapPath() string {
	return filepath.Join(f.opt.Dir, "frontier.snapshot.prev.json")
}

func (f *Frontier) openLog() error {
	fh, err := os.OpenFile(f.logPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("frontier: abrir log: %w", err)
	}
	if err := fh.Chmod(0o600); err != nil {
		_ = fh.Close()
		return fmt.Errorf("frontier: permisos del log: %w", err)
	}
	f.log = fh
	return nil
}

// Close cierra el descriptor del log. El estado ya está durable línea a línea.
func (f *Frontier) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.log == nil {
		return nil
	}
	err := f.log.Close()
	f.log = nil
	return err
}

// ---------- run.json ----------

const runFileVersion = 1

// RunConfig es `run.json` (05 §5, §6): la semilla de jitter del backoff, sin la cual
// dos replays podrían diferir en los tiempos de espera, y la configuración relevante
// de la corrida. Esa configuración es también el presupuesto de la corrida: los
// límites de documentos, documentos por dominio y profundidad son los mismos que
// entran en el `config_digest` (05 §3), así que se persisten una sola vez y no pueden
// divergir de la identidad de las tareas.
type RunConfig struct {
	Version      int            `json:"version"`
	RunID        string         `json:"run_id"`
	CreatedAt    string         `json:"created_at"`
	RetrySeed    int64          `json:"retry_seed"`
	ConfigDigest string         `json:"config_digest"`
	Config       ConfigRelevant `json:"config"`
}

// WriteRunConfig publica run.json de forma atómica (temp → verify → rename) con
// permisos 0600 en un directorio 0700.
func WriteRunConfig(dir string, rc RunConfig) error {
	if rc.RunID == "" {
		return errors.New("run.json: run_id vacío")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("run.json: crear directorio: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("run.json: permisos del directorio: %w", err)
	}
	if rc.Version == 0 {
		rc.Version = runFileVersion
	}
	if rc.ConfigDigest == "" {
		rc.ConfigDigest = ConfigDigest(rc.Config)
	}
	return atomicfile.Publish(filepath.Join(dir, "run.json"), func(w io.Writer) error {
		return json.NewEncoder(w).Encode(rc)
	}, verifyRunConfig)
}

// ReadRunConfig lee y valida run.json. Un archivo con versión desconocida o con un
// digest que no corresponde a su configuración no se acepta.
func ReadRunConfig(dir string) (RunConfig, error) {
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return RunConfig{}, fmt.Errorf("run.json: %w", err)
	}
	if err := verifyRunConfig(data); err != nil {
		return RunConfig{}, err
	}
	var rc RunConfig
	if err := json.Unmarshal(data, &rc); err != nil {
		return RunConfig{}, fmt.Errorf("run.json: %w", err)
	}
	return rc, nil
}

func verifyRunConfig(data []byte) error {
	var rc RunConfig
	if err := json.Unmarshal(data, &rc); err != nil {
		return fmt.Errorf("run.json ilegible: %w", err)
	}
	if rc.Version != runFileVersion {
		return fmt.Errorf("run.json: versión %d desconocida", rc.Version)
	}
	if rc.RunID == "" {
		return errors.New("run.json: sin run_id")
	}
	if rc.ConfigDigest != ConfigDigest(rc.Config) {
		return errors.New("run.json: config_digest no corresponde a la configuración")
	}
	return nil
}

// ---------- snapshot ----------

func loadSnapshot(paths ...string) (snapPayload, bool) {
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if err := verifySnapshot(data); err != nil {
			// Un snapshot truncado o corrupto se descarta entero; nunca se usa a medias.
			continue
		}
		var env snapEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		var p2 snapPayload
		if err := json.Unmarshal(env.Payload, &p2); err != nil {
			continue
		}
		return p2, true
	}
	return snapPayload{}, false
}

// verifySnapshot es la verificación independiente que exige la publicación atómica:
// hash del contenido y parse completo.
func verifySnapshot(data []byte) error {
	var env snapEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("snapshot ilegible: %w", err)
	}
	if env.Version != frontierVersion {
		return fmt.Errorf("snapshot versión %d desconocida", env.Version)
	}
	if len(env.Payload) == 0 {
		return errors.New("snapshot sin contenido")
	}
	sum := sha256.Sum256(env.Payload)
	if hex.EncodeToString(sum[:]) != env.SHA256 {
		return errors.New("snapshot: hash del contenido no coincide")
	}
	var p snapPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return fmt.Errorf("snapshot: carga ilegible: %w", err)
	}
	for _, t := range p.Tasks {
		if t.TaskID == "" || !t.State.Valid() {
			return fmt.Errorf("snapshot: tarea inválida %q con estado %q", t.TaskID, t.State)
		}
	}
	return nil
}

// Snapshot publica el estado actual de forma atómica.
func (f *Frontier) Snapshot() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snapshotLocked()
}

func (f *Frontier) snapshotLocked() error {
	// El snapshot válido anterior se conserva como respaldo antes de publicar el nuevo.
	if data, err := os.ReadFile(f.snapPath()); err == nil && verifySnapshot(data) == nil {
		if err := atomicfile.Publish(f.prevSnapPath(), func(w io.Writer) error {
			_, werr := w.Write(data)
			return werr
		}, verifySnapshot); err != nil {
			return fmt.Errorf("frontier: respaldar snapshot: %w", err)
		}
	}

	payload := snapPayload{RunID: f.opt.RunID, Seq: f.seq, Tasks: f.recordsLocked()}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("frontier: serializar snapshot: %w", err)
	}
	sum := sha256.Sum256(raw)
	env := snapEnvelope{Version: frontierVersion, SHA256: hex.EncodeToString(sum[:]), Payload: raw}

	if err := atomicfile.Publish(f.snapPath(), func(w io.Writer) error {
		enc := json.NewEncoder(w)
		return enc.Encode(env)
	}, verifySnapshot); err != nil {
		return fmt.Errorf("frontier: publicar snapshot: %w", err)
	}
	return nil
}

// Compact publica un snapshot y, solo tras el rename exitoso, vacía el log. Si algo
// falla, el log previo sigue siendo la verdad (05 §4.2).
func (f *Frontier) Compact() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.snapshotLocked(); err != nil {
		return err
	}
	if f.log != nil {
		_ = f.log.Close()
		f.log = nil
	}
	if err := atomicfile.Publish(f.logPath(), func(w io.Writer) error { return nil }, nil); err != nil {
		// Se reabre el log existente para no dejar el almacén inutilizable.
		if oerr := f.openLog(); oerr != nil {
			return errors.Join(fmt.Errorf("frontier: truncar log: %w", err), oerr)
		}
		return fmt.Errorf("frontier: truncar log: %w", err)
	}
	f.applied = 0
	return f.openLog()
}

// ---------- replay ----------

func (f *Frontier) replayLog() error {
	data, err := os.ReadFile(f.logPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("frontier: leer log: %w", err)
	}
	s := string(data)
	// Un archivo que no termina en salto de línea dejó la última escritura a medias
	// por un corte: se descarta solo esa línea (05 §4.1.3) y se recorta el archivo,
	// porque un append posterior sobre una cola sin salto concatenaría el fragmento
	// con el evento nuevo y lo volvería ilegible.
	if s != "" && !strings.HasSuffix(s, "\n") {
		if idx := strings.LastIndexByte(s, '\n'); idx >= 0 {
			s = s[:idx+1]
		} else {
			s = ""
		}
		if err := os.Truncate(f.logPath(), int64(len(s))); err != nil {
			return fmt.Errorf("frontier: recortar cola incompleta: %w", err)
		}
	}
	if s == "" {
		return nil
	}
	// Los eventos con seq <= snapshot.seq ya están aplicados; desde ahí el orden es
	// estrictamente creciente: un salto, un duplicado o un retroceso es corrupción.
	snapSeq := f.seq
	next := snapSeq + 1
	for i, line := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev FrontierEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return fmt.Errorf("%w: línea %d ilegible: %v", ErrFrontierIntegrity, i+1, err)
		}
		if ev.Seq <= snapSeq {
			continue
		}
		if ev.Seq != next {
			return fmt.Errorf("%w: seq %d inesperado (se esperaba %d)", ErrFrontierIntegrity, ev.Seq, next)
		}
		if f.opt.RunID != "" && ev.RunID != "" && ev.RunID != f.opt.RunID {
			return fmt.Errorf("%w: run_id %q inesperado", ErrFrontierIntegrity, ev.RunID)
		}
		if err := f.applyLocked(ev); err != nil {
			return err
		}
		next = ev.Seq + 1
		f.seq = ev.Seq
		f.applied++
	}
	return nil
}

// recover reencola tareas que quedaron a medias. Siempre escribe el evento: sin
// evento previo no hay transición (I-D5), y así una segunda recuperación es no-op.
//
// 05 §4.1.4 pide `lease_expired → pending` para `leased` y `fetching`, pero G solo
// define `lease_expired` desde `leased`. Para `fetching` se usa el camino que G sí
// define y que produce el mismo resultado observable: `fetching --deferred-->
// retry_wait --retry_ready--> pending`. No se inventa ningún estado.
func (f *Frontier) recover() error {
	for _, id := range append([]string(nil), f.order...) {
		rec := f.tasks[id]
		if rec == nil {
			continue
		}
		switch rec.State {
		case CrawlLeased:
			if _, err := f.appendLocked(id, EvLogLeaseExpired, TaskData{Depth: rec.Depth, Attempts: rec.Attempts, Reason: "restart"}); err != nil {
				return err
			}
		case CrawlFetching:
			attempts := rec.Attempts + 1
			if _, err := f.appendLocked(id, EvLogDeferred, TaskData{Depth: rec.Depth, Attempts: attempts, Reason: "restart"}); err != nil {
				return err
			}
			if _, err := f.appendLocked(id, EvLogRetryReady, TaskData{Depth: rec.Depth, Attempts: attempts, Reason: "restart"}); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- events ----------

// Enqueue registra una tarea nueva. El identificador se deriva de la URL canónica, la
// profundidad y el digest de configuración: la URL completa no se persiste.
func (f *Frontier) Enqueue(canonicalURL string, depth int) (TaskRecord, error) {
	if canonicalURL == "" {
		return TaskRecord{}, fmt.Errorf("frontier: URL canónica vacía")
	}
	id := TaskID(canonicalURL, depth, f.opt.ConfigDigest)
	f.mu.Lock()
	defer f.mu.Unlock()
	if rec, ok := f.tasks[id]; ok {
		// Reencolar lo ya conocido es no-op idempotente (I-D10).
		return *rec, nil
	}
	return f.appendLocked(id, EvLogEnqueue, TaskData{
		Depth:       depth,
		Fingerprint: contract.Fingerprint(canonicalURL),
		Redacted:    contract.Redact(canonicalURL),
	})
}

// Append agrega un evento de tarea y devuelve el registro resultante.
func (f *Frontier) Append(taskID, typ string, data TaskData) (TaskRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if typ == EvLogEnqueue {
		return TaskRecord{}, fmt.Errorf("frontier: use Enqueue para crear la tarea")
	}
	return f.appendLocked(taskID, typ, data)
}

func (f *Frontier) appendLocked(taskID, typ string, data TaskData) (TaskRecord, error) {
	if _, ok := f.tasks[taskID]; !ok && typ != EvLogEnqueue {
		return TaskRecord{}, fmt.Errorf("frontier: tarea %s desconocida para %q", taskID, typ)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return TaskRecord{}, fmt.Errorf("frontier: serializar evento: %w", err)
	}
	ev := FrontierEvent{
		Seq:    f.seq + 1,
		TS:     f.opt.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		RunID:  f.opt.RunID,
		TaskID: taskID,
		Type:   typ,
		Data:   raw,
	}
	// Se valida contra G y se calcula el registro resultante antes de tocar el
	// disco: un evento que la máquina no permite nunca llega a escribirse.
	rec, applies, err := f.planLocked(ev)
	if err != nil {
		return TaskRecord{}, err
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return TaskRecord{}, fmt.Errorf("frontier: serializar línea: %w", err)
	}
	line = append(line, '\n')
	if f.log == nil {
		if err := f.openLog(); err != nil {
			return TaskRecord{}, err
		}
	}
	if _, err := f.log.Write(line); err != nil {
		return TaskRecord{}, fmt.Errorf("frontier: escribir log: %w", err)
	}
	if err := f.log.Sync(); err != nil {
		return TaskRecord{}, fmt.Errorf("frontier: sincronizar log: %w", err)
	}
	// El evento ya es durable: a partir de aquí el estado en memoria refleja el log.
	if applies {
		f.commitLocked(rec)
	}
	f.seq = ev.Seq
	f.applied++
	if f.applied >= f.opt.SnapshotEvery {
		if err := f.snapshotLocked(); err != nil {
			// El evento quedó persistido y aplicado; el fallo es del snapshot, no del
			// evento. Se propaga para no ocultar el problema de durabilidad, pero el
			// llamador no debe reintentar el mismo evento a ciegas.
			return TaskRecord{}, err
		}
		f.applied = 0
	}
	return rec, nil
}

// applyLocked valida el evento contra la máquina G y, si procede, lo aplica. Es el
// punto común de replay y de escritura, de modo que un evento reproducido y un evento
// nuevo siguen exactamente las mismas reglas.
func (f *Frontier) applyLocked(ev FrontierEvent) error {
	rec, applies, err := f.planLocked(ev)
	if err != nil {
		return err
	}
	if applies {
		f.commitLocked(rec)
	}
	return nil
}

// planLocked calcula el registro que produce el evento sin mutar el estado. Un
// evento que G no permite devuelve error de integridad.
func (f *Frontier) planLocked(ev FrontierEvent) (TaskRecord, bool, error) {
	var data TaskData
	if len(ev.Data) > 0 {
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			return TaskRecord{}, false, fmt.Errorf("%w: data del evento seq %d: %v", ErrFrontierIntegrity, ev.Seq, err)
		}
	}

	if ev.Type == EvLogRunStarted || ev.Type == EvLogRunFinished {
		return TaskRecord{}, false, nil
	}
	existing, exists := f.tasks[ev.TaskID]
	var out TaskRecord
	if exists {
		out = *existing
	} else {
		if ev.Type != EvLogEnqueue {
			return TaskRecord{}, false, fmt.Errorf("%w: evento %q para tarea desconocida %s", ErrFrontierIntegrity, ev.Type, ev.TaskID)
		}
		out = TaskRecord{TaskID: ev.TaskID}
	}
	if exists && ev.Type == EvLogEnqueue && existing.Seq != 0 {
		// Reencolar una tarea existente es no-op: no se retrocede el estado.
		out.Seq = ev.Seq
		return out, true, nil
	}

	switch ev.Type {
	case EvLogEnqueue:
		out.State = CrawlPending
	case EvLogLease:
		if err := stepInto(&out, EvLease); err != nil {
			return TaskRecord{}, false, err
		}
	case EvLogLeaseExpired:
		if err := stepInto(&out, EvLeaseExpired); err != nil {
			return TaskRecord{}, false, err
		}
	case EvLogFetchStart:
		if err := stepInto(&out, EvFetchStart); err != nil {
			return TaskRecord{}, false, err
		}
	case EvLogFetched:
		if err := stepInto(&out, EvFetchOK); err != nil {
			return TaskRecord{}, false, err
		}
	case EvLogExtracted:
		if err := stepInto(&out, EvExtractStart); err != nil {
			return TaskRecord{}, false, err
		}
	case EvLogDone:
		if err := stepInto(&out, EvExtractDone); err != nil {
			return TaskRecord{}, false, err
		}
	case EvLogRetryReady:
		if err := stepInto(&out, EvBackoffElapsed); err != nil {
			return TaskRecord{}, false, err
		}
	case EvLogDeferred:
		switch out.State {
		case CrawlFetching:
			if err := stepInto(&out, EvFetchRetryable); err != nil {
				return TaskRecord{}, false, err
			}
		case CrawlExtracting:
			if err := stepInto(&out, EvExtractRetry); err != nil {
				return TaskRecord{}, false, err
			}
		case CrawlRetryWait:
			// Re-diferir una tarea ya en espera no cambia su estado.
		default:
			return TaskRecord{}, false, fmt.Errorf("%w: %s + deferred", ErrFrontierIntegrity, out.State)
		}
	case EvLogFailedPermanent:
		if err := stepInto(&out, EvFetchPermanent); err != nil {
			return TaskRecord{}, false, err
		}
	case EvLogSkipped:
		if err := stepInto(&out, EvPolicyDenied); err != nil {
			return TaskRecord{}, false, err
		}
	case EvLogBudgetExhausted:
		if err := stepInto(&out, EvBudgetExhausted); err != nil {
			return TaskRecord{}, false, err
		}
	default:
		return TaskRecord{}, false, fmt.Errorf("%w: tipo de evento desconocido %q", ErrFrontierIntegrity, ev.Type)
	}

	applyData(&out, data)
	out.Seq = ev.Seq
	return out, true, nil
}

// commitLocked instala el registro calculado, preservando el orden de aparición.
func (f *Frontier) commitLocked(rec TaskRecord) {
	if _, ok := f.tasks[rec.TaskID]; !ok {
		f.order = append(f.order, rec.TaskID)
	}
	stored := rec
	f.tasks[rec.TaskID] = &stored
}

func stepInto(rec *TaskRecord, ev Event) error {
	next, err := StepG(rec.State, ev)
	if err != nil {
		return fmt.Errorf("%w: %s + %s", ErrFrontierIntegrity, rec.State, ev)
	}
	rec.State = next
	return nil
}

// applyData actualiza los campos durables sin permitir que un evento borre datos
// útiles con valores vacíos.
func applyData(rec *TaskRecord, data TaskData) {
	if data.Depth != 0 {
		rec.Depth = data.Depth
	}
	if data.Attempts != 0 {
		rec.Attempts = data.Attempts
	}
	if data.Reason != "" {
		rec.Reason = data.Reason
	}
	if data.Fingerprint != "" {
		rec.Fingerprint = data.Fingerprint
	}
	if data.Redacted != "" {
		rec.Redacted = data.Redacted
	}
}

// ---------- consultas ----------

// Task devuelve el registro de una tarea.
func (f *Frontier) Task(taskID string) (TaskRecord, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.tasks[taskID]
	if !ok {
		return TaskRecord{}, false
	}
	return *rec, true
}

// Tasks devuelve todas las tareas en orden de aparición en el log.
func (f *Frontier) Tasks() []TaskRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.recordsLocked()
}

func (f *Frontier) recordsLocked() []TaskRecord {
	out := make([]TaskRecord, 0, len(f.order))
	for _, id := range f.order {
		out = append(out, *f.tasks[id])
	}
	return out
}

// PendingIDs devuelve las tareas en `pending` en orden de aparición.
func (f *Frontier) PendingIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, id := range f.order {
		if f.tasks[id].State == CrawlPending {
			out = append(out, id)
		}
	}
	return out
}

// Seq devuelve el último `seq` aplicado.
func (f *Frontier) Seq() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seq
}
