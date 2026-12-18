// Package catalog implements the optional SQLite catalog index described by
// docs/arquitectura/EVOLUCION-ARQUITECTONICA.md (Fase 1). The index is a
// rebuildable projection of the JSON/JSONL artifacts; it is never the source of
// truth and never changes validation, classification, discovery or export.
package catalog

import (
	"encoding/json"
	"fmt"
	"time"

	"scanneriptv/internal/contract"
)

// SchemaVersion is the only SQLite schema version understood by this build.
const SchemaVersion = 2

// timeFormat is a fixed-width UTC timestamp so SQLite text ordering matches
// chronological ordering for range predicates on observed_at.
const timeFormat = "2006-01-02T15:04:05.000000000Z"

func formatTime(t time.Time) string { return t.UTC().Format(timeFormat) }

// FormatTime renders a UTC timestamp in the catalog's fixed-width format.
func FormatTime(t time.Time) string { return formatTime(t) }

func parseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("empty timestamp")
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid timestamp %q: %w", s, err)
	}
	return t.UTC(), nil
}

// ParseState maps a contract state name to its enum value. It is exported so
// the CLI can validate query flags without duplicating the state vocabulary.
func ParseState(s string) (contract.State, bool) {
	for i := contract.StateFunctional; i <= contract.StateIndeterminate; i++ {
		if i.String() == s {
			return i, true
		}
	}
	return 0, false
}

func stateValid(s string) bool {
	_, ok := ParseState(s)
	return ok
}

// parseLevel accepts both the canonical level names and the numeric ordinals
// (0..6) seen in older documentation examples.
func parseLevel(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if levelNameValid(s) {
			return s, nil
		}
		return "", fmt.Errorf("unknown validation level %q", s)
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return "", fmt.Errorf("invalid validation level %s", string(raw))
	}
	if n < int(contract.LevelNone) || n > int(contract.LevelAdvance) {
		return "", fmt.Errorf("unknown validation level %d", n)
	}
	return contract.Level(n).String(), nil
}

func levelNameValid(s string) bool {
	for i := contract.LevelNone; i <= contract.LevelAdvance; i++ {
		if i.String() == s {
			return true
		}
	}
	return false
}

// EvidenceRecord is the bounded evidence summary stored per observation.
type EvidenceRecord struct {
	Level string `json:"level"`
	OK    bool   `json:"ok"`
	Code  string `json:"code"`
	DurMS int64  `json:"dur_ms,omitempty"`
}

// WarningRecord is the warning code and class stored per observation.
type WarningRecord struct {
	Code  string `json:"code"`
	Class string `json:"class"`
}

// ChannelRecord is the public, redacted view of a catalog channel. It never
// carries a full playback URL; only channel_endpoints may store that (D-A4).
type ChannelRecord struct {
	ChannelID   string `json:"channel_id"`
	Fingerprint string `json:"fingerprint"`
	ChannelKey  string `json:"channel_key,omitempty"`
	Name        string `json:"name,omitempty"`
	TvgID       string `json:"tvg_id,omitempty"`
	GroupTitle  string `json:"group_title,omitempty"`
	Logo        string `json:"logo,omitempty"`
	RedactedURL string `json:"redacted_url"`
	State       string `json:"state,omitempty"`
	MaxLevel    string `json:"max_level,omitempty"`
	FirstSeen   string `json:"first_seen"`
	LastSeen    string `json:"last_seen"`
}

// ObservationRecord is a validation observation with only redacted URL data.
type ObservationRecord struct {
	ObsID          string           `json:"obs_id"`
	ChannelID      string           `json:"channel_id"`
	RunID          string           `json:"run_id"`
	EventIndex     int              `json:"event_index"`
	Seq            int              `json:"seq"`
	ObservedAt     string           `json:"observed_at"`
	State          string           `json:"state"`
	Level          string           `json:"level"`
	MaxLevel       string           `json:"max_level"`
	Attempts       int              `json:"attempts"`
	WarningCount   int              `json:"warning_count"`
	ErrorCode      string           `json:"error_code,omitempty"`
	URLFingerprint string           `json:"url_fingerprint"`
	RedactedURL    string           `json:"redacted_url"`
	Evidence       []EvidenceRecord `json:"evidence,omitempty"`
	Warnings       []WarningRecord  `json:"warnings,omitempty"`
}

// Counts reports row counts per catalog table.
type Counts struct {
	SchemaVersion          int   `json:"schema_version"`
	Channels               int64 `json:"channels"`
	ChannelEndpoints       int64 `json:"channel_endpoints"`
	ChannelVariants        int64 `json:"channel_variants"`
	ValidationObservations int64 `json:"validation_observations"`
	ProvenanceRecords      int64 `json:"provenance_records"`
	ProvenanceEdges        int64 `json:"provenance_edges"`
	DiscoveryRuns          int64 `json:"discovery_runs"`
	JournalRuns            int64 `json:"journal_runs"`
	JournalStateEntries    int64 `json:"journal_state_entries"`
	CrawlTasks             int64 `json:"crawl_tasks"`
	HealthChecks           int64 `json:"health_checks"`
	EPGChannels            int64 `json:"epg_channels"`
	EPGProgrammes          int64 `json:"epg_programmes"`
	EPGMatches             int64 `json:"epg_matches"`
	ExportManifests        int64 `json:"export_manifests"`
}

// HealthCandidate is the minimal internal input for a bounded health check.
// URL is the full playback URL from channel_endpoints and must never be logged
// or emitted by the CLI; only redacted forms leave the process.
type HealthCandidate struct {
	ChannelID   string
	URL         string
	RedactedURL string
	Name        string
	TvgID       string
	State       string
}

// HealthCheckRecord is a persisted health observation. It never stores a full URL.
type HealthCheckRecord struct {
	CheckID         string `json:"check_id"`
	ChannelID       string `json:"channel_id"`
	CheckedAt       string `json:"checked_at"`
	HealthState     string `json:"health_state"`
	ValidationState string `json:"validation_state"`
	LatencyMS       int64  `json:"latency_ms"`
	AdvanceOK       bool   `json:"advance_ok"`
	EvidenceSummary string `json:"evidence_summary,omitempty"`
}

// ImportResult summarizes one transactional run-directory import.
type ImportResult struct {
	RunDir            string   `json:"run_dir"`
	RunID             string   `json:"run_id"`
	Artifacts         []string `json:"artifacts"`
	Channels          int      `json:"channels"`
	ChannelEndpoints  int      `json:"channel_endpoints"`
	Observations      int      `json:"observations"`
	CrawlTasks        int      `json:"crawl_tasks"`
	ProvenanceRecords int      `json:"provenance_records"`
	ProvenanceEdges   int      `json:"provenance_edges"`
	JournalRuns       int      `json:"journal_runs"`
	DiscoveryRuns     int      `json:"discovery_runs"`
}

// ChannelProjection is the explicit catalog input used when a full playback
// URL must be retained. Only channel_endpoints stores the raw URL (D-A4).
type ChannelProjection struct {
	Channel      contract.Channel
	State        contract.State
	MaxLevel     contract.Level
	RunID        string
	ProvenanceID string
	Format       string
}
