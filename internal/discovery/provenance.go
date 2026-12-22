package discovery

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"scanneriptv/internal/contract"
)

// Archivo único append-only del almacén de procedencia (06 §1, §10).
const provFile = "provenance.jsonl"

// Límites de evidencia acotada (06 §2: `evidence` son «datos acotados de apoyo»).
const (
	maxEvidenceEntries = 16
	maxEvidenceKey     = 64
	maxEvidenceValue   = 512
)

var (
	// ErrNoLineage se devuelve cuando un canal no tiene ningún camino hasta el
	// documento que lo originó (I-D2): es un rechazo de ingesta, no un huérfano válido.
	ErrNoLineage = errors.New("procedencia: el canal no tiene arista de linaje")

	// ErrExportBeforeCommit protege el punto de commit de `01-dominio` §4.F: `exported`
	// solo puede registrarse después del `rename` atómico exitoso.
	ErrExportBeforeCommit = errors.New("procedencia: exported requiere rename confirmado")
)

// SubjectKind es `subject_kind` (06 §3): qué describe el registro.
type SubjectKind string

const (
	SubjectCandidate  SubjectKind = "candidate"
	SubjectSource     SubjectKind = "source"
	SubjectChannel    SubjectKind = "channel"
	SubjectDocument   SubjectKind = "document"
	SubjectProvider   SubjectKind = "provider"
	SubjectQuery      SubjectKind = "query"
	SubjectExtraction SubjectKind = "extraction"
	SubjectEndpoint   SubjectKind = "endpoint"
	SubjectValidation SubjectKind = "validation"
	SubjectExport     SubjectKind = "export"
)

// Valid informa si el sujeto pertenece a la enumeración cerrada.
func (k SubjectKind) Valid() bool {
	switch k {
	case SubjectCandidate, SubjectSource, SubjectChannel, SubjectDocument,
		SubjectProvider, SubjectQuery, SubjectExtraction,
		SubjectEndpoint, SubjectValidation, SubjectExport:
		return true
	}
	return false
}

// Verdict es `verdict` (06 §3). `exported` nace únicamente en el eje de exportación
// y solo tras el rename.
type Verdict string

const (
	VerdictFollowed  Verdict = "followed"
	VerdictKept      Verdict = "kept"
	VerdictDiscarded Verdict = "discarded"
	VerdictRejected  Verdict = "rejected"
	VerdictExported  Verdict = "exported"
)

// Valid informa si el veredicto pertenece a la enumeración cerrada.
func (v Verdict) Valid() bool {
	switch v {
	case VerdictFollowed, VerdictKept, VerdictDiscarded, VerdictRejected, VerdictExported:
		return true
	}
	return false
}

// Reason es un motivo de procedencia (06 §4): vocabulario cerrado de 17 valores más
// `other`, distinto de `contract.ErrorClass`. La conversión motivo → clase ocurre en
// un único punto y solo cuando el motivo además impidió una operación.
type Reason string

const (
	ReasonDepthExceeded         Reason = "depth_exceeded"
	ReasonBudgetExhausted       Reason = "budget_exhausted"
	ReasonCycleURL              Reason = "cycle_url"
	ReasonCycleContent          Reason = "cycle_content"
	ReasonSchemeNotAllowed      Reason = "scheme_not_allowed"
	ReasonContentTypeNotAllowed Reason = "content_type_not_allowed"
	ReasonSizeExceeded          Reason = "size_exceeded"
	ReasonAccessForbidden       Reason = "access_forbidden"
	ReasonRobotsDisallowed      Reason = "robots_disallowed"
	ReasonTOSDisallowed         Reason = "tos_disallowed"
	ReasonAuthRequired          Reason = "auth_required"
	ReasonNotAList              Reason = "not_a_list"
	ReasonParseError            Reason = "parse_error"
	ReasonDuplicate             Reason = "duplicate"
	ReasonUnreachable           Reason = "unreachable"
	ReasonInvalidMedia          Reason = "invalid_media"
	ReasonPolicyD5Excluded      Reason = "policy_d5_excluded"
	ReasonOther                 Reason = "other"
)

var reasonSet = map[Reason]struct{}{
	ReasonDepthExceeded: {}, ReasonBudgetExhausted: {}, ReasonCycleURL: {},
	ReasonCycleContent: {}, ReasonSchemeNotAllowed: {}, ReasonContentTypeNotAllowed: {},
	ReasonSizeExceeded: {}, ReasonAccessForbidden: {}, ReasonRobotsDisallowed: {},
	ReasonTOSDisallowed: {}, ReasonAuthRequired: {}, ReasonNotAList: {},
	ReasonParseError: {}, ReasonDuplicate: {}, ReasonUnreachable: {},
	ReasonInvalidMedia: {}, ReasonPolicyD5Excluded: {}, ReasonOther: {},
}

// Valid informa si el motivo pertenece al vocabulario cerrado. La cadena vacía no es
// válida: significa «sin motivo», y se representa omitiendo el campo.
func (r Reason) Valid() bool {
	_, ok := reasonSet[r]
	return ok
}

// ProvenanceRecord es un registro de procedencia (06 §2). `url_raw` se persiste en su
// forma redactada (D6); la URL canónica vive solo en memoria y su huella es la clave
// de dedupe de fuente. `raw_fingerprint` se persiste como columna de apoyo porque la
// URL raw completa no se guarda y de otro modo no podría reconstruirse el join.
type ProvenanceRecord struct {
	ID             string            `json:"id"`
	SubjectKind    SubjectKind       `json:"subject_kind"`
	SubjectID      string            `json:"subject_id"`
	ProviderID     string            `json:"provider_id,omitempty"`
	QueryID        string            `json:"query_id,omitempty"`
	ParentID       *string           `json:"parent_id"`
	Depth          int               `json:"depth"`
	URLRaw         string            `json:"url_raw,omitempty"`
	URLCanonical   string            `json:"-"`
	URLFingerprint string            `json:"url_fingerprint,omitempty"`
	RawFP          string            `json:"raw_fingerprint,omitempty"`
	DiscoveredAt   string            `json:"discovered_at"`
	LastSeenAt     string            `json:"last_seen_at"`
	RunID          string            `json:"run_id"`
	Verdict        Verdict           `json:"verdict"`
	Reason         Reason            `json:"reason,omitempty"`
	Evidence       map[string]string `json:"evidence,omitempty"`
}

// RawFingerprint es `sha256(URL raw)` (06 §7.1): la clave de join con
// `SourceID.Digest` para `SourceKind=http`/`discovered`.
func (r ProvenanceRecord) RawFingerprint() string { return r.RawFP }

// RecordInput describe una observación a registrar.
type RecordInput struct {
	ID          string
	SubjectKind SubjectKind
	SubjectID   string
	ProviderID  string
	QueryID     string
	ParentID    *string
	Depth       int
	RawURL      string
	Verdict     Verdict
	Reason      Reason
	Evidence    map[string]string
	RunID       string
	Now         time.Time
}

// NewRecord valida y construye un registro. Aplica la redacción D6 a `url_raw` y
// deriva ambas huellas: la canónica (dedupe de fuente) y la raw (join con el
// validador).
func NewRecord(in RecordInput) (ProvenanceRecord, error) {
	if in.Now.IsZero() {
		return ProvenanceRecord{}, errors.New("procedencia: Now es obligatorio")
	}
	rec := ProvenanceRecord{
		ID:           in.ID,
		SubjectKind:  in.SubjectKind,
		SubjectID:    in.SubjectID,
		ProviderID:   in.ProviderID,
		QueryID:      in.QueryID,
		ParentID:     in.ParentID,
		Depth:        in.Depth,
		RunID:        in.RunID,
		Verdict:      in.Verdict,
		Reason:       in.Reason,
		Evidence:     in.Evidence,
		DiscoveredAt: formatTime(in.Now),
		LastSeenAt:   formatTime(in.Now),
	}
	if in.RawURL != "" {
		rec.URLRaw = contract.Redact(in.RawURL)
		rec.RawFP = contract.Fingerprint(in.RawURL)
		// La canonicalización no admite userinfo (03 §2.1): se elimina antes de
		// calcularla, porque la credencial no forma parte de la identidad de fuente.
		if canon, cerr := CanonicalKey(stripUserinfo(in.RawURL)); cerr == nil {
			rec.URLCanonical = canon
			rec.URLFingerprint = contract.Fingerprint(canon)
		}
	}
	if err := validateRecord(rec); err != nil {
		return ProvenanceRecord{}, err
	}
	return rec, nil
}

func validateRecord(rec ProvenanceRecord) error {
	if rec.ID == "" {
		return errors.New("procedencia: id vacío")
	}
	if !rec.SubjectKind.Valid() {
		return fmt.Errorf("procedencia: subject_kind inválido %q", rec.SubjectKind)
	}
	if rec.SubjectID == "" {
		return errors.New("procedencia: subject_id vacío")
	}
	if !rec.Verdict.Valid() {
		return fmt.Errorf("procedencia: verdict inválido %q", rec.Verdict)
	}
	if rec.Reason != "" && !rec.Reason.Valid() {
		return fmt.Errorf("procedencia: motivo inválido %q", rec.Reason)
	}
	if len(rec.Evidence) > maxEvidenceEntries {
		return fmt.Errorf("procedencia: evidencia con %d entradas, máximo %d",
			len(rec.Evidence), maxEvidenceEntries)
	}
	for k, v := range rec.Evidence {
		if len(k) > maxEvidenceKey {
			return fmt.Errorf("procedencia: clave de evidencia desmedida (%d bytes)", len(k))
		}
		if len(v) > maxEvidenceValue {
			return fmt.Errorf("procedencia: valor de evidencia desmedido (%d bytes)", len(v))
		}
	}
	return nil
}

// ReferenceEdge es una arista de referencia seguida (06 §6). `child_url` se persiste
// redactada; `child_fingerprint` es el sha256 de la URL byte-exacta, que es lo que
// permite comparar sin conservar la URL completa.
type ReferenceEdge struct {
	ParentID         string `json:"parent_id"`
	ChildURL         string `json:"child_url"`
	ChildFingerprint string `json:"child_fingerprint"`
	ExtractionRule   string `json:"extraction_rule"`
	CreatedAt        string `json:"created_at"`
}

// NewEdge construye una arista. child_fingerprint se calcula sobre la URL exacta
// antes de redactar, porque la redacción es irreversible.
func NewEdge(parentID, childURL, rule string, now time.Time) (ReferenceEdge, error) {
	if parentID == "" {
		return ReferenceEdge{}, errors.New("procedencia: arista sin parent_id")
	}
	if childURL == "" {
		return ReferenceEdge{}, errors.New("procedencia: arista sin URL de hijo")
	}
	if rule == "" {
		return ReferenceEdge{}, errors.New("procedencia: arista sin extraction_rule")
	}
	if now.IsZero() {
		return ReferenceEdge{}, errors.New("procedencia: arista sin created_at")
	}
	return ReferenceEdge{
		ParentID:         parentID,
		ChildURL:         contract.Redact(childURL),
		ChildFingerprint: contract.Fingerprint(childURL),
		ExtractionRule:   rule,
		CreatedAt:        formatTime(now),
	}, nil
}

// CheckLineage exige al menos una arista cuyo hijo huella al canal (I-D2).
func CheckLineage(channelFingerprint string, edges []ReferenceEdge) error {
	if channelFingerprint == "" {
		return ErrNoLineage
	}
	for _, e := range edges {
		if e.ChildFingerprint == channelFingerprint {
			return nil
		}
	}
	return ErrNoLineage
}

// ChannelKey es la clave de dedupe de canal (06 §7): URL, cabeceras y tvg-id en bytes
// exactos, separados por NUL para que ninguna concatenación ambigua colisione.
func ChannelKey(rawURL, headers, tvgID string) string {
	return rawURL + "\x00" + headers + "\x00" + tvgID
}

// BodyFingerprint es la clave de dedupe de documento: sha256 del cuerpo exacto.
func BodyFingerprint(body []byte) string {
	return contract.Fingerprint(string(body))
}

// SourceJoinDigest devuelve la clave de join de procedencia para un `SourceID`
// (06 §8). El join depende del `Kind`: para `http`/`discovered` es el
// `raw_fingerprint` de la URL raw —que es exactamente `Digest`—; para `file` y
// `xtream` es la huella de su propia preimagen, que no es una URL y nunca se compara
// con huellas de URL.
func SourceJoinDigest(id contract.SourceID) (string, error) {
	switch id.Kind {
	case contract.SourceHTTP, contract.SourceDiscovered, contract.SourceFile,
		contract.SourceXtream, contract.SourceDirect:
	default:
		return "", fmt.Errorf("procedencia: SourceKind desconocido %q", id.Kind)
	}
	if id.Digest == "" {
		return "", errors.New("procedencia: SourceID sin digest")
	}
	return id.Digest, nil
}

// ProvenanceOptions configura el almacén.
type ProvenanceOptions struct {
	Dir   string
	RunID string
	Now   func() time.Time
}

// ProvenanceStore es un almacén append-only: un registro nunca se reescribe en sitio;
// una nueva observación agrega una línea y una reobservación agrega una actualización
// de last_seen_at/verdict (I-D3).
type ProvenanceStore struct {
	mu    sync.Mutex
	dir   string
	runID string
	now   func() time.Time
	file  *os.File

	records map[string]ProvenanceRecord // por (subject_kind, subject_id)
	order   []string
	edges   []ReferenceEdge
	seen    map[string]struct{}
}

type provLine struct {
	Type   string            `json:"type"`
	Record *ProvenanceRecord `json:"record,omitempty"`
	Edge   *ReferenceEdge    `json:"edge,omitempty"`
}

// OpenProvenance reabre (o crea) el almacén: replay íntegro del JSONL, descarte de
// una última línea truncada y apertura en modo append.
func OpenProvenance(opt ProvenanceOptions) (*ProvenanceStore, error) {
	if opt.Dir == "" {
		return nil, errors.New("procedencia: directorio vacío")
	}
	if err := os.MkdirAll(opt.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("procedencia: crear directorio: %w", err)
	}
	if err := os.Chmod(opt.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("procedencia: permisos de directorio: %w", err)
	}
	now := opt.Now
	if now == nil {
		now = time.Now
	}
	s := &ProvenanceStore{
		dir:     opt.Dir,
		runID:   opt.RunID,
		now:     now,
		records: map[string]ProvenanceRecord{},
		seen:    map[string]struct{}{},
	}
	path := filepath.Join(opt.Dir, provFile)
	if err := s.replay(path); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("procedencia: abrir almacén: %w", err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("procedencia: permisos del almacén: %w", err)
	}
	s.file = f
	return s, nil
}

// replay aplica el log. Como en el frontier, una última línea sin salto de línea es
// una escritura interrumpida y se descarta entera.
func (s *ProvenanceStore) replay(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("procedencia: leer almacén: %w", err)
	}
	text := string(data)
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] != "" {
		lines = lines[:len(lines)-1]
	}
	for i, line := range lines {
		if line == "" {
			continue
		}
		var pl provLine
		if err := json.Unmarshal([]byte(line), &pl); err != nil {
			return fmt.Errorf("procedencia: línea %d ilegible: %w", i+1, err)
		}
		switch pl.Type {
		case "record":
			if pl.Record == nil {
				return fmt.Errorf("procedencia: línea %d sin registro", i+1)
			}
			if err := validateRecord(*pl.Record); err != nil {
				return fmt.Errorf("procedencia: línea %d: %w", i+1, err)
			}
			s.applyRecord(*pl.Record)
		case "edge":
			if pl.Edge == nil {
				return fmt.Errorf("procedencia: línea %d sin arista", i+1)
			}
			s.applyEdge(*pl.Edge)
		default:
			return fmt.Errorf("procedencia: línea %d con tipo desconocido %q", i+1, pl.Type)
		}
	}
	return nil
}

func (s *ProvenanceStore) applyRecord(rec ProvenanceRecord) {
	key := subjectKey(rec)
	if cur, ok := s.records[key]; ok {
		cur.LastSeenAt = rec.LastSeenAt
		cur.Verdict = rec.Verdict
		if rec.Reason != "" {
			cur.Reason = rec.Reason
		}
		cur.Evidence = mergeEvidence(cur.Evidence, rec.Evidence)
		s.records[key] = cur
		return
	}
	s.records[key] = rec
	s.order = append(s.order, key)
}

func (s *ProvenanceStore) applyEdge(e ReferenceEdge) {
	key := edgeKey(e)
	if _, ok := s.seen[key]; ok {
		return
	}
	s.seen[key] = struct{}{}
	s.edges = append(s.edges, e)
}

// Record registra una observación. Devuelve el registro resultante y si la identidad
// era nueva: la misma identidad actualiza last_seen_at/verdict sin duplicarse.
func (s *ProvenanceStore) Record(rec ProvenanceRecord) (ProvenanceRecord, bool, error) {
	if err := validateRecord(rec); err != nil {
		return ProvenanceRecord{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	key := subjectKey(rec)
	if cur, ok := s.records[key]; ok {
		merged := cur
		merged.LastSeenAt = rec.LastSeenAt
		merged.Verdict = rec.Verdict
		if rec.Reason != "" {
			merged.Reason = rec.Reason
		}
		merged.Evidence = mergeEvidence(cur.Evidence, rec.Evidence)
		if err := s.appendLocked(provLine{Type: "record", Record: &merged}); err != nil {
			return ProvenanceRecord{}, false, err
		}
		s.records[key] = merged
		return merged, false, nil
	}
	if err := s.appendLocked(provLine{Type: "record", Record: &rec}); err != nil {
		return ProvenanceRecord{}, false, err
	}
	s.records[key] = rec
	s.order = append(s.order, key)
	return rec, true, nil
}

// AddEdge agrega un camino. Las aristas idénticas no se duplican (I-D3: se agrega,
// nunca se borra ni se repite).
func (s *ProvenanceStore) AddEdge(e ReferenceEdge) error {
	if e.ParentID == "" || e.ChildFingerprint == "" || e.ExtractionRule == "" {
		return errors.New("procedencia: arista incompleta")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.seen[edgeKey(e)]; ok {
		return nil
	}
	if err := s.appendLocked(provLine{Type: "edge", Edge: &e}); err != nil {
		return err
	}
	s.seen[edgeKey(e)] = struct{}{}
	s.edges = append(s.edges, e)
	return nil
}

// MarkExported registra `exported` solo si el rename atómico ya se confirmó.
func (s *ProvenanceStore) MarkExported(id string, committed bool, now time.Time) error {
	if !committed {
		return ErrExportBeforeCommit
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key, ok := s.keyByID(id)
	if !ok {
		return fmt.Errorf("procedencia: registro %q inexistente", id)
	}
	rec := s.records[key]
	rec.Verdict = VerdictExported
	if !now.IsZero() {
		rec.LastSeenAt = formatTime(now)
	}
	if err := s.appendLocked(provLine{Type: "record", Record: &rec}); err != nil {
		return err
	}
	s.records[key] = rec
	return nil
}

// Get devuelve el registro vigente de una identidad de registro.
func (s *ProvenanceStore) Get(id string) (ProvenanceRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, ok := s.keyByID(id)
	if !ok {
		return ProvenanceRecord{}, false
	}
	return s.records[key], true
}

// Records devuelve las identidades vigentes ordenadas de forma estable.
func (s *ProvenanceStore) Records() []ProvenanceRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ProvenanceRecord, 0, len(s.records))
	for _, key := range s.order {
		out = append(out, s.records[key])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Edges devuelve los caminos en orden de aparición.
func (s *ProvenanceStore) Edges() []ReferenceEdge {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ReferenceEdge, len(s.edges))
	copy(out, s.edges)
	return out
}

// Close sincroniza y cierra el almacén.
func (s *ProvenanceStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	if err := s.file.Sync(); err != nil {
		_ = s.file.Close()
		s.file = nil
		return fmt.Errorf("procedencia: sincronizar: %w", err)
	}
	err := s.file.Close()
	s.file = nil
	return err
}

func (s *ProvenanceStore) appendLocked(pl provLine) error {
	if s.file == nil {
		return errors.New("procedencia: almacén cerrado")
	}
	data, err := json.Marshal(pl)
	if err != nil {
		return fmt.Errorf("procedencia: serializar: %w", err)
	}
	data = append(data, '\n')
	if _, err := s.file.Write(data); err != nil {
		return fmt.Errorf("procedencia: escribir: %w", err)
	}
	if err := s.file.Sync(); err != nil {
		return fmt.Errorf("procedencia: sincronizar: %w", err)
	}
	return nil
}

func (s *ProvenanceStore) keyByID(id string) (string, bool) {
	for key, rec := range s.records {
		if rec.ID == id {
			return key, true
		}
	}
	return "", false
}

func subjectKey(rec ProvenanceRecord) string {
	return string(rec.SubjectKind) + "\x00" + rec.SubjectID
}

func edgeKey(e ReferenceEdge) string {
	return e.ParentID + "\x00" + e.ChildFingerprint + "\x00" + e.ExtractionRule
}

func mergeEvidence(a, b map[string]string) map[string]string {
	if len(b) == 0 {
		return a
	}
	out := make(map[string]string, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func stripUserinfo(raw string) string {
	i := strings.Index(raw, "://")
	if i < 0 {
		return raw
	}
	rest := raw[i+3:]
	end := strings.IndexAny(rest, "/?#")
	authority, tail := rest, ""
	if end >= 0 {
		authority, tail = rest[:end], rest[end:]
	}
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		authority = authority[at+1:]
	}
	return raw[:i+3] + authority + tail
}
