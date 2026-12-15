package discovery

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testClock devuelve un reloj fijo: los timestamps no deben depender del entorno.
func testClock() func() time.Time {
	return func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }
}

func testConfigDigest() string {
	return ConfigDigest(ConfigRelevant{MaxDepth: 3, MaxDocuments: 100, MaxDocumentsPerDomain: 10})
}

func openTestFrontier(t *testing.T, dir string) *Frontier {
	t.Helper()
	f, err := OpenFrontier(FrontierOptions{
		Dir:           dir,
		RunID:         "run-test",
		ConfigDigest:  testConfigDigest(),
		Now:           testClock(),
		SnapshotEvery: 1000,
	})
	if err != nil {
		t.Fatalf("OpenFrontier(%s): %v", dir, err)
	}
	return f
}

func mustEnqueue(t *testing.T, f *Frontier, url string, depth int) TaskRecord {
	t.Helper()
	rec, err := f.Enqueue(url, depth)
	if err != nil {
		t.Fatalf("Enqueue(%s): %v", url, err)
	}
	return rec
}

func mustAppend(t *testing.T, f *Frontier, id, typ string, data TaskData) TaskRecord {
	t.Helper()
	rec, err := f.Append(id, typ, data)
	if err != nil {
		t.Fatalf("Append(%s, %s): %v", id, typ, err)
	}
	return rec
}

func mustClose(t *testing.T, f *Frontier) {
	t.Helper()
	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func readLog(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "frontier.jsonl"))
	if err != nil {
		t.Fatalf("leer log: %v", err)
	}
	return string(data)
}

func logLines(t *testing.T, dir string) []string {
	t.Helper()
	raw := readLog(t, dir)
	raw = strings.TrimSuffix(raw, "\n")
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\n")
}

func appendPartialLog(t *testing.T, dir, fragment string) {
	t.Helper()
	fh, err := os.OpenFile(filepath.Join(dir, "frontier.jsonl"), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("abrir log: %v", err)
	}
	if _, err := fh.WriteString(fragment); err != nil {
		_ = fh.Close()
		t.Fatalf("agregar fragmento: %v", err)
	}
	if err := fh.Close(); err != nil {
		t.Fatalf("cerrar log: %v", err)
	}
}

func stateOf(t *testing.T, f *Frontier, id string) CrawlState {
	t.Helper()
	rec, ok := f.Task(id)
	if !ok {
		t.Fatalf("tarea %s ausente", id)
	}
	return rec.State
}

// T-FRN-01: misma entrada y mismo config_digest producen el mismo task_id,
// independientemente de la corrida y de que el frontier se reabra.
func TestTaskIDDeterministic(t *testing.T) {
	digest := testConfigDigest()
	a := TaskID("https://example.com/list.m3u", 1, digest)
	b := TaskID("https://example.com/list.m3u", 1, digest)
	if a != b {
		t.Fatalf("task_id inestable: %s != %s", a, b)
	}
	if len(a) != 64 {
		t.Fatalf("task_id no es sha256 hex: %q", a)
	}

	dirA := t.TempDir()
	dirB := t.TempDir()
	fa := openTestFrontier(t, dirA)
	ra := mustEnqueue(t, fa, "https://example.com/list.m3u", 1)
	mustClose(t, fa)

	fb := openTestFrontier(t, dirB)
	rb := mustEnqueue(t, fb, "https://example.com/list.m3u", 1)
	mustClose(t, fb)

	if ra.TaskID != rb.TaskID {
		t.Fatalf("misma entrada en dos corridas: %s != %s", ra.TaskID, rb.TaskID)
	}
	if ra.TaskID != a {
		t.Fatalf("Enqueue no usó TaskID canónico: %s != %s", ra.TaskID, a)
	}
}

// T-FRN-02: el digest solo depende de los cinco campos documentados. La
// concurrencia no forma parte del subconjunto: no existe campo que la represente,
// así que reordenar/duplicar/cambiar mayúsculas de los conjuntos tampoco altera el
// identificador.
func TestConfigDigestIgnoresNonRelevant(t *testing.T) {
	base := ConfigRelevant{
		MaxDepth:              2,
		MaxDocuments:          50,
		MaxDocumentsPerDomain: 5,
		AllowedSchemes:        []string{"https", "http"},
		AllowedContentTypes:   []string{"audio/mpegurl", "text/html"},
	}
	shuffled := ConfigRelevant{
		MaxDepth:              2,
		MaxDocuments:          50,
		MaxDocumentsPerDomain: 5,
		AllowedSchemes:        []string{"HTTP", "https", "https"},
		AllowedContentTypes:   []string{"TEXT/HTML", "audio/mpegurl"},
	}
	if ConfigDigest(base) != ConfigDigest(shuffled) {
		t.Fatalf("el orden, mayúsculas o duplicados de los conjuntos no deben cambiar el digest")
	}
}

// T-FRN-03: cambiar max_depth (campo del subconjunto) cambia el digest y el task_id.
func TestTaskIDChangesWithBudget(t *testing.T) {
	d1 := ConfigDigest(ConfigRelevant{MaxDepth: 2, MaxDocuments: 50})
	d2 := ConfigDigest(ConfigRelevant{MaxDepth: 3, MaxDocuments: 50})
	if d1 == d2 {
		t.Fatal("max_depth distinto no cambió el digest")
	}
	if TaskID("https://example.com/a", 1, d1) == TaskID("https://example.com/a", 1, d2) {
		t.Fatal("config relevante distinta no cambió el task_id")
	}
}

// T-FRN-04: reinicio con una tarea en `leased` sin cierre la devuelve a `pending`
// mediante un evento `lease_expired` real, no por mutación silenciosa.
func TestFrontierRecoversLeased(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)
	rec := mustEnqueue(t, f, "https://example.com/a", 0)
	mustAppend(t, f, rec.TaskID, EvLogLease, TaskData{Depth: 0})
	if got := stateOf(t, f, rec.TaskID); got != CrawlLeased {
		t.Fatalf("estado antes de cerrar = %s, quiero leased", got)
	}
	mustClose(t, f)

	f2 := openTestFrontier(t, dir)
	defer mustClose(t, f2)
	if got := stateOf(t, f2, rec.TaskID); got != CrawlPending {
		t.Fatalf("tras reinicio con lease abierto = %s, quiero pending", got)
	}
	lines := logLines(t, dir)
	if !strings.Contains(strings.Join(lines, "\n"), `"type":"lease_expired"`) {
		t.Fatalf("no se registró lease_expired en el log: %v", lines)
	}
}

// T-FRN-05: un snapshot truncado no reemplaza al válido; se cae al anterior válido
// y el replay del log reconstruye el resto.
func TestFrontierCorruptSnapshotFallsBack(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)
	a := mustEnqueue(t, f, "https://example.com/a", 0)
	if err := f.Snapshot(); err != nil { // snapshot #1: solo A
		t.Fatalf("snapshot 1: %v", err)
	}
	b := mustEnqueue(t, f, "https://example.com/b", 0)
	if err := f.Snapshot(); err != nil { // snapshot #2: A y B; #1 queda como respaldo
		t.Fatalf("snapshot 2: %v", err)
	}
	mustClose(t, f)

	// Corromper el snapshot actual: la próxima apertura debe usar el respaldo y replay.
	if err := os.WriteFile(filepath.Join(dir, "frontier.snapshot.json"), []byte(`{"version":1,"sha256":"00"`), 0o600); err != nil {
		t.Fatalf("corromper snapshot: %v", err)
	}

	f2 := openTestFrontier(t, dir)
	defer mustClose(t, f2)
	if len(f2.Tasks()) != 2 {
		t.Fatalf("tras snapshot corrupto hay %d tareas, quiero 2", len(f2.Tasks()))
	}
	if got := stateOf(t, f2, a.TaskID); got != CrawlPending {
		t.Fatalf("A = %s, quiero pending", got)
	}
	if got := stateOf(t, f2, b.TaskID); got != CrawlPending {
		t.Fatalf("B = %s, quiero pending", got)
	}
}

// T-FRN-06: la compactación publica snapshot y vacía el log sin alterar el estado
// lógico. Reabrir produce exactamente las mismas tareas y estados.
func TestFrontierCompactPreservesState(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)

	done := mustEnqueue(t, f, "https://example.com/done", 0)
	mustAppend(t, f, done.TaskID, EvLogLease, TaskData{})
	mustAppend(t, f, done.TaskID, EvLogFetchStart, TaskData{})
	mustAppend(t, f, done.TaskID, EvLogFetched, TaskData{})
	mustAppend(t, f, done.TaskID, EvLogExtracted, TaskData{})
	mustAppend(t, f, done.TaskID, EvLogDone, TaskData{})
	if got := stateOf(t, f, done.TaskID); got != CrawlDone {
		t.Fatalf("estado = %s, quiero done", got)
	}

	skipped := mustEnqueue(t, f, "https://example.com/skipped", 0)
	mustAppend(t, f, skipped.TaskID, EvLogSkipped, TaskData{})
	pending := mustEnqueue(t, f, "https://example.com/pending", 0)

	before := f.Tasks()
	beforeSeq := f.Seq()
	if err := f.Compact(); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if size := len(readLog(t, dir)); size != 0 {
		t.Fatalf("el log tras compactar mide %d bytes, quiero 0", size)
	}
	mustClose(t, f)

	f2 := openTestFrontier(t, dir)
	defer mustClose(t, f2)
	after := f2.Tasks()
	if len(after) != len(before) {
		t.Fatalf("tareas antes=%d después=%d", len(before), len(after))
	}
	byID := map[string]TaskRecord{}
	for _, r := range after {
		byID[r.TaskID] = r
	}
	for _, want := range before {
		got, ok := byID[want.TaskID]
		if !ok {
			t.Fatalf("tarea %s perdida tras compactar", want.TaskID)
		}
		if got.State != want.State {
			t.Fatalf("tarea %s: estado %s != %s tras compactar", want.TaskID, got.State, want.State)
		}
	}
	if got := stateOf(t, f2, pending.TaskID); got != CrawlPending {
		t.Fatalf("pending = %s", got)
	}
	if f2.Seq() != beforeSeq {
		t.Fatalf("seq tras compactar = %d, quiero %d", f2.Seq(), beforeSeq)
	}
}

// T-FRN-07: el log es 0600 y su directorio 0700; los snapshots publicados también.
func TestFrontierPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	f := openTestFrontier(t, dir)
	mustEnqueue(t, f, "https://example.com/a", 0)
	if err := f.Snapshot(); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	mustClose(t, f)

	check := func(path string, want os.FileMode) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Fatalf("%s: permisos %o, quiero %o", path, got, want)
		}
	}
	check(dir, 0o700)
	check(filepath.Join(dir, "frontier.jsonl"), 0o600)
	check(filepath.Join(dir, "frontier.snapshot.json"), 0o600)
}

// T-FRN-08: ningún artefacto de la frontier guarda userinfo, query, fragmento ni
// segmentos de ruta salvo el último inocuo; solo huella + forma redactada.
func TestFrontierRedaction(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)
	const raw = "https://hunter2:s3cr3t@example.com/private/dir/stream.m3u8?token=abc123#frag"
	rec := mustEnqueue(t, f, raw, 0)
	if err := f.Snapshot(); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	mustClose(t, f)

	artifacts := readLog(t, dir)
	logText := artifacts
	snap, err := os.ReadFile(filepath.Join(dir, "frontier.snapshot.json"))
	if err != nil {
		t.Fatalf("leer snapshot: %v", err)
	}
	artifacts += string(snap)

	for _, secret := range []string{"hunter2", "s3cr3t", "abc123", "private", "frag"} {
		if strings.Contains(artifacts, secret) {
			t.Fatalf("artefacto de frontier contiene %q: %s", secret, artifacts)
		}
	}
	// D6 conserva el nombre del parámetro y redacta su valor.
	if !strings.Contains(logText, "token=***") {
		t.Fatalf("el valor de la query no está redactado en el log: %s", logText)
	}
	if rec.Fingerprint == "" || rec.Redacted == "" {
		t.Fatalf("registro sin huella/forma redactada: %+v", rec)
	}
	if !strings.Contains(rec.Redacted, "/stream.m3u8") {
		t.Fatalf("la forma redactada debería conservar el último segmento inocuo: %q", rec.Redacted)
	}
}

// T-FRN-09: reanudar dos veces con el mismo log produce el mismo conjunto de tareas,
// los mismos task_id y ningún trabajo duplicado.
func TestFrontierDoubleReplay(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)
	a := mustEnqueue(t, f, "https://example.com/a", 0)
	b := mustEnqueue(t, f, "https://example.com/b", 0)
	mustAppend(t, f, a.TaskID, EvLogLease, TaskData{})
	mustClose(t, f)

	f2 := openTestFrontier(t, dir)
	first := f2.Tasks()
	pending := f2.PendingIDs()
	mustClose(t, f2)

	f3 := openTestFrontier(t, dir)
	defer mustClose(t, f3)
	second := f3.Tasks()

	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("tareas first=%d second=%d, quiero 2", len(first), len(second))
	}
	for i := range first {
		if first[i].TaskID != second[i].TaskID || first[i].State != second[i].State {
			t.Fatalf("replay no determinista: %+v != %+v", first[i], second[i])
		}
	}
	if len(pending) != 2 {
		t.Fatalf("pendientes tras recuperar = %d, quiero 2 (A recuperada y B)", len(pending))
	}
	seen := map[string]bool{}
	for _, id := range f3.PendingIDs() {
		if seen[id] {
			t.Fatalf("tarea duplicada en pendientes: %s", id)
		}
		seen[id] = true
	}
	if !seen[a.TaskID] || !seen[b.TaskID] {
		t.Fatalf("pendientes no incluyen ambas tareas: %v", f3.PendingIDs())
	}
}

// T-FRN-10: reinicio tras `fetching` reencola la tarea una sola vez, sin inventar
// `fetched` ni duplicar intentos en reaperturas sucesivas.
func TestFrontierRecoversFetching(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)
	rec := mustEnqueue(t, f, "https://example.com/a", 0)
	mustAppend(t, f, rec.TaskID, EvLogLease, TaskData{})
	mustAppend(t, f, rec.TaskID, EvLogFetchStart, TaskData{})
	mustClose(t, f)

	f2 := openTestFrontier(t, dir)
	if got := stateOf(t, f2, rec.TaskID); got != CrawlPending {
		t.Fatalf("tras reinicio en fetching = %s, quiero pending", got)
	}
	r2, _ := f2.Task(rec.TaskID)
	if r2.Attempts != 1 {
		t.Fatalf("intentos tras recuperar = %d, quiero 1", r2.Attempts)
	}
	mustClose(t, f2)

	f3 := openTestFrontier(t, dir)
	defer mustClose(t, f3)
	r3, _ := f3.Task(rec.TaskID)
	if r3.State != CrawlPending || r3.Attempts != 1 {
		t.Fatalf("segunda reapertura alteró la tarea: %+v", r3)
	}
	if strings.Count(readLog(t, dir), `"type":"deferred"`) != 1 {
		t.Fatalf("la recuperación escribió deferred más de una vez: %s", readLog(t, dir))
	}
}

// T-FRN-11: una última línea incompleta se descarta sola y el archivo queda apto
// para seguir agregando (sin concatenar con el fragmento).
func TestFrontierTruncatedTail(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)
	a := mustEnqueue(t, f, "https://example.com/a", 0)
	mustClose(t, f)
	sizeBefore := len(readLog(t, dir))

	appendPartialLog(t, dir, `{"seq":2,"ts":"2026-12-14T12:00:00.000Z","run_id":"run-test","task_id":"`)

	f2 := openTestFrontier(t, dir)
	if got := stateOf(t, f2, a.TaskID); got != CrawlPending {
		t.Fatalf("A tras línea truncada = %s", got)
	}
	if len(f2.Tasks()) != 1 {
		t.Fatalf("la línea truncada creó una tarea fantasma: %v", f2.Tasks())
	}
	b := mustEnqueue(t, f2, "https://example.com/b", 0)
	mustClose(t, f2)

	if got := len(readLog(t, dir)); got <= sizeBefore {
		t.Fatalf("el log no creció tras agregar B: %d <= %d", got, sizeBefore)
	}
	raw := readLog(t, dir)
	if !strings.HasSuffix(raw, "\n") {
		t.Fatal("el log no termina en salto de línea tras agregar")
	}
	for i, line := range logLines(t, dir) {
		var ev FrontierEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("línea %d ilegible tras reparar la cola: %v (%q)", i+1, err, line)
		}
	}
	f3 := openTestFrontier(t, dir)
	defer mustClose(t, f3)
	if len(f3.Tasks()) != 2 {
		t.Fatalf("tras reparar la cola hay %d tareas, quiero 2", len(f3.Tasks()))
	}
	if got := stateOf(t, f3, b.TaskID); got != CrawlPending {
		t.Fatalf("B = %s", got)
	}
}

// T-FRN-12: una línea inválida que no es la última es corrupción, no se ignora.
func TestFrontierCorruptLineRejected(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)
	mustEnqueue(t, f, "https://example.com/a", 0)
	mustClose(t, f)

	appendPartialLog(t, dir, "not-json-at-all\n")

	_, err := OpenFrontier(FrontierOptions{Dir: dir, RunID: "run-test", ConfigDigest: testConfigDigest(), Now: testClock()})
	if err == nil {
		t.Fatal("una línea corrupta intermedia debe fallar la apertura")
	}
	if !errors.Is(err, ErrFrontierIntegrity) {
		t.Fatalf("error = %v, quiero ErrFrontierIntegrity", err)
	}
}

// T-FRN-13: si la compactación no puede publicar el snapshot, el log previo queda
// intacto y el snapshot nuevo no se publica; no hay estado mezclado.
func TestFrontierCompactionFailureKeepsLog(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)
	rec := mustEnqueue(t, f, "https://example.com/a", 0)
	before := readLog(t, dir)

	snapPath := filepath.Join(dir, "frontier.snapshot.json")
	if err := os.MkdirAll(snapPath, 0o700); err != nil {
		t.Fatalf("preparar fallo: %v", err)
	}
	if err := f.Compact(); err == nil {
		t.Fatal("Compact debía fallar cuando no puede publicar el snapshot")
	}
	if got := readLog(t, dir); got != before {
		t.Fatalf("el log cambió pese al fallo de compactación:\nantes: %s\ndespués: %s", before, got)
	}
	if info, err := os.Stat(snapPath); err != nil || !info.IsDir() {
		t.Fatalf("se publicó un snapshot pese al fallo: %v %v", info, err)
	}
	if err := os.RemoveAll(snapPath); err != nil {
		t.Fatalf("limpiar: %v", err)
	}
	mustClose(t, f)

	f2 := openTestFrontier(t, dir)
	defer mustClose(t, f2)
	if got := stateOf(t, f2, rec.TaskID); got != CrawlPending {
		t.Fatalf("tras compactación fallida = %s, quiero pending", got)
	}
}

// Encolar dos veces la misma tarea es no-op idempotente: un solo registro y una sola
// línea de enqueue (I-D10).
func TestFrontierEnqueueIdempotent(t *testing.T) {
	dir := t.TempDir()
	f := openTestFrontier(t, dir)
	a := mustEnqueue(t, f, "https://example.com/a", 1)
	b := mustEnqueue(t, f, "https://example.com/a", 1)
	if a.TaskID != b.TaskID {
		t.Fatalf("misma entrada, distinto id: %s != %s", a.TaskID, b.TaskID)
	}
	if a.State != CrawlPending {
		t.Fatalf("Enqueue devolvió estado %q, quiero pending", a.State)
	}
	if got := len(f.Tasks()); got != 1 {
		t.Fatalf("tareas = %d, quiero 1", got)
	}
	if got := len(logLines(t, dir)); got != 1 {
		t.Fatalf("líneas de log = %d, quiero 1", got)
	}
	mustClose(t, f)
}

// El replay exige seq estrictamente creciente desde snapshot.seq: un salto es
// corrupción (§4.1.2).
func TestFrontierReplayGapRejected(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Evento aislado con seq 2 y sin snapshot: falta el seq 1.
	ev := FrontierEvent{
		Seq:    2,
		TS:     "2026-12-14T12:00:00.000Z",
		RunID:  "run-test",
		TaskID: TaskID("https://example.com/a", 0, testConfigDigest()),
		Type:   EvLogEnqueue,
		Data:   json.RawMessage(`{"depth":0}`),
	}
	line, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "frontier.jsonl"), append(line, '\n'), 0o600); err != nil {
		t.Fatalf("escribir log: %v", err)
	}

	_, err = OpenFrontier(FrontierOptions{Dir: dir, RunID: "run-test", ConfigDigest: testConfigDigest(), Now: testClock()})
	if err == nil {
		t.Fatal("un salto de seq debe fallar la apertura")
	}
	if !errors.Is(err, ErrFrontierIntegrity) {
		t.Fatalf("error = %v, quiero ErrFrontierIntegrity", err)
	}
}

// run.json conserva la semilla de backoff y la configuración relevante de forma
// atómica y con permisos 0600; se relee igual y rechaza un digest inconsistente.
func TestRunConfigRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	cfg := ConfigRelevant{MaxDepth: 3, MaxDocuments: 40, MaxDocumentsPerDomain: 4, AllowedSchemes: []string{"https"}}
	in := RunConfig{
		RunID:     "run-abc",
		CreatedAt: "2026-12-14T12:00:00.000Z",
		RetrySeed: 42,
		Config:    cfg,
	}
	if err := WriteRunConfig(dir, in); err != nil {
		t.Fatalf("WriteRunConfig: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatalf("stat run.json: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("run.json permisos %o, quiero 0600", got)
	}
	out, err := ReadRunConfig(dir)
	if err != nil {
		t.Fatalf("ReadRunConfig: %v", err)
	}
	if out.RetrySeed != in.RetrySeed || out.RunID != in.RunID {
		t.Fatalf("run.json no conservó semilla/run_id: %+v", out)
	}
	if out.ConfigDigest != ConfigDigest(cfg) {
		t.Fatalf("config_digest = %q, quiero %q", out.ConfigDigest, ConfigDigest(cfg))
	}

	// Un digest que no corresponde a la configuración no se acepta.
	bad := `{"version":1,"run_id":"run-abc","created_at":"2026-12-14T12:00:00.000Z","retry_seed":42,"config_digest":"00","config":{"max_depth":3,"max_documents":40,"max_documents_per_domain":4,"allowed_schemes":["https"],"allowed_content_types":null}}`
	if err := os.WriteFile(filepath.Join(dir, "run.json"), []byte(bad), 0o600); err != nil {
		t.Fatalf("escribir run.json inválido: %v", err)
	}
	if _, err := ReadRunConfig(dir); err == nil {
		t.Fatal("run.json con digest inconsistente debe fallar")
	}
}
