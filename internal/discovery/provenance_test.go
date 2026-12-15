package discovery

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/contract"
)

func fixedNow() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }

func newTestRecord(t *testing.T, in RecordInput) ProvenanceRecord {
	t.Helper()
	if in.Now.IsZero() {
		in.Now = fixedNow()
	}
	if in.ID == "" {
		in.ID = "rec-1"
	}
	if in.SubjectKind == "" {
		in.SubjectKind = SubjectCandidate
	}
	if in.Verdict == "" {
		in.Verdict = VerdictFollowed
	}
	if in.RunID == "" {
		in.RunID = "run-test"
	}
	rec, err := NewRecord(in)
	if err != nil {
		t.Fatalf("NewRecord: %v", err)
	}
	return rec
}

func openTestStore(t *testing.T, dir string) *ProvenanceStore {
	t.Helper()
	s, err := OpenProvenance(ProvenanceOptions{Dir: dir, RunID: "run-test", Now: fixedNow})
	if err != nil {
		t.Fatalf("OpenProvenance: %v", err)
	}
	return s
}

func readProvenance(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "provenance.jsonl"))
	if err != nil {
		t.Fatalf("leer procedencia: %v", err)
	}
	return string(data)
}

// T-PRV-PROV-01 — un canal sin arista de procedencia se rechaza (I-D2).
func TestProvenanceRejectsChannelWithoutLineage(t *testing.T) {
	ch := contract.Channel{URL: "https://cdn.example.com/live/stream.m3u8"}
	if err := CheckLineage(ch.Fingerprint(), nil); !errors.Is(err, ErrNoLineage) {
		t.Fatalf("sin aristas: %v, quiero ErrNoLineage", err)
	}

	other, err := NewEdge("parent-a", "https://other.example.com/x", "html.a.href", fixedNow())
	if err != nil {
		t.Fatalf("NewEdge: %v", err)
	}
	if err := CheckLineage(ch.Fingerprint(), []ReferenceEdge{other}); !errors.Is(err, ErrNoLineage) {
		t.Fatalf("arista no relacionada: %v, quiero ErrNoLineage", err)
	}

	edge, err := NewEdge("parent-a", ch.URL, "html.a.href", fixedNow())
	if err != nil {
		t.Fatalf("NewEdge: %v", err)
	}
	if err := CheckLineage(ch.Fingerprint(), []ReferenceEdge{edge}); err != nil {
		t.Fatalf("arista válida: %v", err)
	}
}

// T-PRV-PROV-02 — el mismo canal en dos fuentes conserva dos caminos y una sola
// identidad de canal (I-D3).
func TestProvenanceSameChannelTwoSources(t *testing.T) {
	dir := t.TempDir()
	s := openTestStore(t, dir)
	defer func() { _ = s.Close() }()

	const chURL = "https://cdn.example.com/live/stream.m3u8"
	key := ChannelKey(chURL, "", "")
	mk := func(provider string) ProvenanceRecord {
		return newTestRecord(t, RecordInput{
			ID:          "chan-" + provider,
			SubjectKind: SubjectChannel,
			SubjectID:   key,
			ProviderID:  provider,
			RawURL:      chURL,
			Verdict:     VerdictKept,
		})
	}
	if _, isNew, err := s.Record(mk("provider-a")); err != nil || !isNew {
		t.Fatalf("primer registro: new=%v err=%v", isNew, err)
	}
	if _, isNew, err := s.Record(mk("provider-b")); err != nil || isNew {
		t.Fatalf("segundo registro de la misma identidad: new=%v err=%v", isNew, err)
	}
	if got := len(s.Records()); got != 1 {
		t.Fatalf("identidades de canal = %d, quiero 1", got)
	}

	for _, parent := range []string{"doc-a", "doc-b"} {
		edge, err := NewEdge(parent, chURL, "m3u.entry", fixedNow())
		if err != nil {
			t.Fatalf("NewEdge: %v", err)
		}
		if err := s.AddEdge(edge); err != nil {
			t.Fatalf("AddEdge: %v", err)
		}
	}
	if got := len(s.Edges()); got != 2 {
		t.Fatalf("caminos = %d, quiero 2", got)
	}
	if s.Edges()[0].ParentID == s.Edges()[1].ParentID {
		t.Fatal("las dos aristas deberían venir de documentos distintos")
	}
}

// T-PRV-PROV-03 — `url_raw` se persiste redactada y `url_fingerprint` (canónica)
// permite deduplicar sin guardar la URL completa.
func TestProvenanceRedactsPersistedURL(t *testing.T) {
	dir := t.TempDir()
	s := openTestStore(t, dir)
	const raw = "https://user:pass@example.com/private/dir/stream.m3u8?token=abc#frag"
	rec, _, err := s.Record(newTestRecord(t, RecordInput{
		ID:          "src-1",
		SubjectKind: SubjectSource,
		SubjectID:   "source-1",
		RawURL:      raw,
	}))
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	persisted := readProvenance(t, dir)
	for _, secret := range []string{"user", "pass", "abc", "private"} {
		if strings.Contains(persisted, secret) {
			t.Fatalf("procedencia persistida contiene %q: %s", secret, persisted)
		}
	}
	if rec.URLFingerprint == "" || rec.URLFingerprint != contract.Fingerprint(rec.URLCanonical) {
		t.Fatalf("url_fingerprint no es sha256(url_canonical): %q vs %q", rec.URLFingerprint, contract.Fingerprint(rec.URLCanonical))
	}
	if rec.URLCanonical != "https://example.com/private/dir/stream.m3u8?token=abc" {
		t.Fatalf("url_canonical inesperada: %q", rec.URLCanonical)
	}
	// La dedupe de fuente se apoya en la canónica, no en la URL raw.
	again := newTestRecord(t, RecordInput{
		ID:          "src-1b",
		SubjectKind: SubjectSource,
		SubjectID:   "source-1b",
		RawURL:      "https://other:creds@example.com/private/dir/stream.m3u8?token=abc#other",
	})
	if again.URLFingerprint != rec.URLFingerprint {
		t.Fatal("dos URLs con distinta credencial/fragmento deben compartir huella canónica")
	}
}

// T-PRV-PROV-04 — antes del rename atómico nunca se emite `exported`.
func TestProvenanceVerdictNotExportedBeforeRename(t *testing.T) {
	dir := t.TempDir()
	s := openTestStore(t, dir)
	rec := newTestRecord(t, RecordInput{
		ID:          "chan-1",
		SubjectKind: SubjectChannel,
		SubjectID:   ChannelKey("https://cdn.example.com/a.m3u8", "", ""),
		RawURL:      "https://cdn.example.com/a.m3u8",
		Verdict:     VerdictKept,
	})
	if _, _, err := s.Record(rec); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if err := s.MarkExported(rec.ID, false, fixedNow()); !errors.Is(err, ErrExportBeforeCommit) {
		t.Fatalf("MarkExported sin rename: %v, quiero ErrExportBeforeCommit", err)
	}
	if got, _ := s.Get(rec.ID); got.Verdict == VerdictExported {
		t.Fatal("el veredicto exported no puede existir antes del rename")
	}
	if strings.Contains(readProvenance(t, dir), `"verdict":"exported"`) {
		t.Fatal("exported llegó al almacén antes del rename")
	}
	_ = s.Close()
}

// T-PRV-PROV-05 — tras confirmar el rename, `exported` queda registrado.
func TestProvenanceVerdictExportedAfterRename(t *testing.T) {
	dir := t.TempDir()
	s := openTestStore(t, dir)
	rec := newTestRecord(t, RecordInput{
		ID:          "chan-1",
		SubjectKind: SubjectChannel,
		SubjectID:   ChannelKey("https://cdn.example.com/a.m3u8", "", ""),
		RawURL:      "https://cdn.example.com/a.m3u8",
		Verdict:     VerdictKept,
	})
	if _, _, err := s.Record(rec); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if err := s.MarkExported(rec.ID, true, fixedNow()); err != nil {
		t.Fatalf("MarkExported tras rename: %v", err)
	}
	if got, _ := s.Get(rec.ID); got.Verdict != VerdictExported {
		t.Fatalf("veredicto = %q, quiero exported", got.Verdict)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Persistió: reabrir conserva exported.
	s2 := openTestStore(t, dir)
	defer func() { _ = s2.Close() }()
	if got, ok := s2.Get(rec.ID); !ok || got.Verdict != VerdictExported {
		t.Fatalf("tras reabrir: %+v ok=%v", got, ok)
	}
}

// T-PRV-PROV-06 — dos documentos con el mismo cuerpo deduplican por sha256(body),
// aunque sus URLs difieran.
func TestDocumentDedupeByBody(t *testing.T) {
	body := []byte("#EXTM3U\n#EXTINF:-1,Canal\nhttp://example.com/a.m3u8\n")
	fp := BodyFingerprint(body)
	if fp != BodyFingerprint(append([]byte(nil), body...)) {
		t.Fatal("BodyFingerprint no es determinista")
	}
	if fp == BodyFingerprint([]byte("otro cuerpo")) {
		t.Fatal("cuerpos distintos no pueden compartir huella")
	}

	dir := t.TempDir()
	s := openTestStore(t, dir)
	defer func() { _ = s.Close() }()
	mk := func(id, url string) ProvenanceRecord {
		return newTestRecord(t, RecordInput{
			ID:          id,
			SubjectKind: SubjectDocument,
			SubjectID:   fp,
			RawURL:      url,
			Verdict:     VerdictFollowed,
		})
	}
	if _, isNew, err := s.Record(mk("doc-a", "https://a.example.com/list")); err != nil || !isNew {
		t.Fatalf("primer documento: new=%v err=%v", isNew, err)
	}
	if _, isNew, err := s.Record(mk("doc-b", "https://b.example.com/list")); err != nil || isNew {
		t.Fatalf("mismo cuerpo: new=%v err=%v", isNew, err)
	}
	if got := len(s.Records()); got != 1 {
		t.Fatalf("documentos = %d, quiero 1", got)
	}
}

// T-PRV-PROV-07 — los motivos y las ErrorClass comparten espacio de nombres textual
// pero son vocabularios distintos; ningún valor colisiona.
func TestReasonIsNotErrorClass(t *testing.T) {
	classes := []contract.ErrorClass{
		contract.ClassDNS, contract.ClassConnect, contract.ClassTLS, contract.ClassTimeout,
		contract.ClassHTTPStatus, contract.ClassAuth, contract.ClassFormat,
		contract.ClassUnsupported, contract.ClassLimit, contract.ClassCancelled, contract.ClassInternal,
	}
	for _, c := range classes {
		if Reason(c).Valid() {
			t.Fatalf("la clase %q no puede ser un motivo de procedencia", c)
		}
	}
	if !ReasonAuthRequired.Valid() {
		t.Fatal("auth_required debe ser un motivo válido")
	}
	if Reason("auth_error").Valid() {
		t.Fatal("auth_error es un estado de canal, no un motivo")
	}
	if Reason(string(contract.ClassAuth)) == ReasonAuthRequired {
		t.Fatal("auth_required y auth no pueden ser el mismo valor")
	}
}

// T-PRV-PROV-08 — la redacción persistida cubre ruta, query, fragmento y último
// segmento inseguro (hex largo), sin filtrar secretos.
func TestProvenanceRedactionNoSecrets(t *testing.T) {
	dir := t.TempDir()
	s := openTestStore(t, dir)
	const raw = "https://example.com/a/b/0123456789abcdef0123456789abcdef.m3u8?user=x&pass=y#top"
	rec, _, err := s.Record(newTestRecord(t, RecordInput{
		ID:          "src-1",
		SubjectKind: SubjectSource,
		SubjectID:   "source-1",
		RawURL:      raw,
	}))
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	persisted := readProvenance(t, dir)
	for _, secret := range []string{"0123456789abcdef", "user=x", "pass=y", "top", "/a/", "/b/"} {
		if strings.Contains(persisted, secret) {
			t.Fatalf("procedencia persistida contiene %q: %s", secret, persisted)
		}
	}
	if !strings.Contains(rec.URLRaw, "***") {
		t.Fatalf("url_raw no está redactada: %q", rec.URLRaw)
	}
}

// T-PRV-PROV-09 — el join con SourceID depende del Kind y no toca contract.
func TestSourceIDJoinSemantics(t *testing.T) {
	const raw = "https://example.com/a/list.m3u8?x=1"
	rec := newTestRecord(t, RecordInput{
		ID:          "src-1",
		SubjectKind: SubjectSource,
		SubjectID:   "source-1",
		RawURL:      raw,
	})

	httpID := contract.SourceID{Kind: contract.SourceHTTP, Digest: contract.Fingerprint(raw)}
	if rec.RawFingerprint() != httpID.Digest {
		t.Fatalf("http: raw_fingerprint %q != SourceID.Digest %q", rec.RawFingerprint(), httpID.Digest)
	}
	discID := contract.SourceID{Kind: contract.SourceDiscovered, Digest: contract.Fingerprint(raw)}
	if got, err := SourceJoinDigest(discID); err != nil || got != rec.RawFingerprint() {
		t.Fatalf("discovered: join %q err=%v, quiero %q", got, err, rec.RawFingerprint())
	}

	absPath := "/srv/iptv/list.m3u8"
	fileID := contract.SourceID{Kind: contract.SourceFile, Digest: contract.Fingerprint(absPath)}
	if fileID.Digest == rec.RawFingerprint() {
		t.Fatal("file huella otra preimagen; no puede coincidir con la URL raw")
	}
	if got, err := SourceJoinDigest(fileID); err != nil || got != fileID.Digest {
		t.Fatalf("file: join %q err=%v, quiero %q", got, err, fileID.Digest)
	}

	portal := "http://portal.example.com"
	xID := contract.SourceID{Kind: contract.SourceXtream, Digest: contract.Fingerprint(portal)}
	if xID.Digest == rec.RawFingerprint() {
		t.Fatal("xtream huella otro origen; no puede coincidir con la URL raw")
	}
	if got, err := SourceJoinDigest(xID); err != nil || got != xID.Digest {
		t.Fatalf("xtream: join %q err=%v, quiero %q", got, err, xID.Digest)
	}

	// `contract` no cambia: SourceID conserva exactamente tres campos.
	if n := reflect.TypeOf(contract.SourceID{}).NumField(); n != 3 {
		t.Fatalf("SourceID tiene %d campos, quiero 3", n)
	}
}

// T-PRV-PROV-10 — reanudar el run conserva la procedencia previa y no duplica
// identidades.
func TestProvenanceResumeNoDuplicates(t *testing.T) {
	dir := t.TempDir()
	s := openTestStore(t, dir)
	a := newTestRecord(t, RecordInput{
		ID:          "src-a",
		SubjectKind: SubjectSource,
		SubjectID:   "source-a",
		RawURL:      "https://example.com/a",
	})
	b := newTestRecord(t, RecordInput{
		ID:          "src-b",
		SubjectKind: SubjectSource,
		SubjectID:   "source-b",
		RawURL:      "https://example.com/b",
	})
	for _, rec := range []ProvenanceRecord{a, b} {
		if _, _, err := s.Record(rec); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	edge, err := NewEdge("doc-1", "https://example.com/a", "html.a.href", fixedNow())
	if err != nil {
		t.Fatalf("NewEdge: %v", err)
	}
	if err := s.AddEdge(edge); err != nil {
		t.Fatalf("AddEdge: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	linesBefore := strings.Count(readProvenance(t, dir), "\n")

	s2 := openTestStore(t, dir)
	if got := len(s2.Records()); got != 2 {
		t.Fatalf("tras reabrir hay %d registros, quiero 2", got)
	}
	if got := len(s2.Edges()); got != 1 {
		t.Fatalf("tras reabrir hay %d aristas, quiero 1", got)
	}
	if got := strings.Count(readProvenance(t, dir), "\n"); got != linesBefore {
		t.Fatalf("reabrir agregó líneas: %d != %d", got, linesBefore)
	}

	// Reobservar una identidad actualiza last_seen_at sin crear un registro nuevo.
	later := fixedNow().Add(2 * time.Hour)
	again := newTestRecord(t, RecordInput{
		ID:          "src-a-again",
		SubjectKind: SubjectSource,
		SubjectID:   "source-a",
		RawURL:      "https://example.com/a",
		Now:         later,
	})
	got, isNew, err := s2.Record(again)
	if err != nil {
		t.Fatalf("Record repetido: %v", err)
	}
	if isNew {
		t.Fatal("reobservar la misma identidad no debe crear un registro nuevo")
	}
	if len(s2.Records()) != 2 {
		t.Fatalf("registros tras reobservar = %d, quiero 2", len(s2.Records()))
	}
	if got.LastSeenAt == got.DiscoveredAt {
		t.Fatal("last_seen_at debía avanzar")
	}
	_ = s2.Close()
}

// T-PRV-PROV-11 — con redirección, Channel.Fingerprint() huella la URL efectiva y
// no coincide con el raw_fingerprint de la fuente; el join del canal usa el suyo.
func TestChannelJoinUsesChannelFingerprint(t *testing.T) {
	const raw = "http://example.com/entry"
	const eff = "https://cdn.example.com/live/stream.m3u8"
	ch := contract.Channel{RawURL: raw, URL: eff}
	rec := newTestRecord(t, RecordInput{
		ID:          "src-1",
		SubjectKind: SubjectSource,
		SubjectID:   "source-1",
		RawURL:      raw,
	})
	if ch.Fingerprint() == rec.RawFingerprint() {
		t.Fatal("con redirección, el fingerprint del canal debe diferir del raw")
	}
	edge, err := NewEdge("doc-1", eff, "m3u.entry", fixedNow())
	if err != nil {
		t.Fatalf("NewEdge: %v", err)
	}
	if err := CheckLineage(ch.Fingerprint(), []ReferenceEdge{edge}); err != nil {
		t.Fatalf("el join del canal debe usar Channel.Fingerprint(): %v", err)
	}
	if err := CheckLineage(rec.RawFingerprint(), []ReferenceEdge{edge}); !errors.Is(err, ErrNoLineage) {
		t.Fatalf("usar raw_fingerprint para el canal: %v, quiero ErrNoLineage", err)
	}
}

// T-PRV-PROV-12 — cuando la canonicalización cambia algo, url_fingerprint y
// raw_fingerprint difieren; el dedupe de fuente usa el canónico.
func TestCanonicalizationSplitsFingerprints(t *testing.T) {
	const raw = "HTTP://Example.COM:80/a/b#frag"
	rec := newTestRecord(t, RecordInput{
		ID:          "src-1",
		SubjectKind: SubjectSource,
		SubjectID:   "source-1",
		RawURL:      raw,
	})
	if rec.URLCanonical != "http://example.com/a/b" {
		t.Fatalf("url_canonical = %q", rec.URLCanonical)
	}
	if rec.URLFingerprint == rec.RawFingerprint() {
		t.Fatal("canonicalización con cambios debe separar las huellas")
	}
	other := newTestRecord(t, RecordInput{
		ID:          "src-2",
		SubjectKind: SubjectSource,
		SubjectID:   "source-2",
		RawURL:      "http://example.com:80/a/b#otro",
	})
	if other.URLFingerprint != rec.URLFingerprint {
		t.Fatal("dos formas raw equivalentes deben compartir url_fingerprint")
	}
	if other.RawFingerprint() == rec.RawFingerprint() {
		t.Fatal("raw fingerprints de URLs distintas no pueden coincidir")
	}
}

// La evidencia es acotada: ni demasiadas entradas ni valores desmedidos.
func TestProvenanceEvidenceBounded(t *testing.T) {
	big := map[string]string{}
	for i := 0; i < 17; i++ {
		big[string(rune('a'+i))] = "v"
	}
	if _, err := NewRecord(RecordInput{
		ID:          "rec-1",
		SubjectKind: SubjectCandidate,
		SubjectID:   "s",
		Verdict:     VerdictFollowed,
		Evidence:    big,
		Now:         fixedNow(),
	}); err == nil {
		t.Fatal("más de 16 entradas de evidencia debe fallar")
	}
	if _, err := NewRecord(RecordInput{
		ID:          "rec-2",
		SubjectKind: SubjectCandidate,
		SubjectID:   "s",
		Verdict:     VerdictFollowed,
		Evidence:    map[string]string{"detail": strings.Repeat("x", 1024)},
		Now:         fixedNow(),
	}); err == nil {
		t.Fatal("un valor de evidencia desmedido debe fallar")
	}
}
