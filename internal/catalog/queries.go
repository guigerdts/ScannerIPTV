package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"scanneriptv/internal/contract"
)

const (
	defaultQueryLimit = 100
	maxQueryLimit     = 10000
)

func clampLimit(limit int) int {
	if limit <= 0 {
		return defaultQueryLimit
	}
	if limit > maxQueryLimit {
		return maxQueryLimit
	}
	return limit
}

// ChannelsByState returns channels whose latest observed validation state
// matches state, newest first, with only redacted URL data.
func (c *Catalog) ChannelsByState(state contract.State, limit int) ([]ChannelRecord, error) {
	if state < contract.StateFunctional || state > contract.StateIndeterminate {
		return nil, fmt.Errorf("catalog: invalid channel state %d", uint8(state))
	}
	ctx := context.Background()
	rows, err := c.db.QueryContext(ctx, `
		SELECT channel_id, fingerprint, channel_key, name, tvg_id, group_title,
		       logo, redacted_url, state, max_level, first_seen, last_seen
		FROM channels
		WHERE state = ?
		ORDER BY last_seen DESC, channel_id ASC
		LIMIT ?`, state.String(), clampLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("catalog: query channels by state: %w", err)
	}
	defer rows.Close()
	return scanChannels(rows)
}

// Channels returns channels of every state, newest first, with redacted URLs.
func (c *Catalog) Channels(limit int) ([]ChannelRecord, error) {
	ctx := context.Background()
	rows, err := c.db.QueryContext(ctx, `
		SELECT channel_id, fingerprint, channel_key, name, tvg_id, group_title,
		       logo, redacted_url, state, max_level, first_seen, last_seen
		FROM channels
		ORDER BY last_seen DESC, channel_id ASC
		LIMIT ?`, clampLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("catalog: query channels: %w", err)
	}
	defer rows.Close()
	return scanChannels(rows)
}

func scanChannels(rows *sql.Rows) ([]ChannelRecord, error) {
	out := []ChannelRecord{}
	for rows.Next() {
		var rec ChannelRecord
		if err := rows.Scan(&rec.ChannelID, &rec.Fingerprint, &rec.ChannelKey, &rec.Name,
			&rec.TvgID, &rec.GroupTitle, &rec.Logo, &rec.RedactedURL, &rec.State,
			&rec.MaxLevel, &rec.FirstSeen, &rec.LastSeen); err != nil {
			return nil, fmt.Errorf("catalog: scan channel: %w", err)
		}
		// Read-only queries never expose a full URL, even if a legacy row had one.
		rec.RedactedURL = contract.Redact(rec.RedactedURL)
		rec.Name = sanitizeText(rec.Name)
		rec.TvgID = sanitizeText(rec.TvgID)
		rec.GroupTitle = sanitizeText(rec.GroupTitle)
		rec.Logo = sanitizeText(rec.Logo)
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: iterate channels: %w", err)
	}
	return out, nil
}

// ObservationsByChannel returns the full observation history for one channel,
// newest first. URLs are always returned redacted.
func (c *Catalog) ObservationsByChannel(channelID string) ([]ObservationRecord, error) {
	if strings.TrimSpace(channelID) == "" {
		return nil, errors.New("catalog: channel id cannot be empty")
	}
	ctx := context.Background()
	rows, err := c.db.QueryContext(ctx, observationSelect+`
		WHERE channel_id = ?
		ORDER BY observed_at DESC, event_index DESC`, channelID)
	if err != nil {
		return nil, fmt.Errorf("catalog: query observations by channel: %w", err)
	}
	defer rows.Close()
	return scanObservations(rows)
}

// RecentObservations returns observations at or after since (or all when since
// is zero), newest first. URLs are always returned redacted.
func (c *Catalog) RecentObservations(since time.Time, limit int) ([]ObservationRecord, error) {
	ctx := context.Background()
	var (
		rows *sql.Rows
		err  error
	)
	if since.IsZero() {
		rows, err = c.db.QueryContext(ctx, observationSelect+`
			ORDER BY observed_at DESC, event_index DESC
			LIMIT ?`, clampLimit(limit))
	} else {
		rows, err = c.db.QueryContext(ctx, observationSelect+`
			WHERE observed_at >= ?
			ORDER BY observed_at DESC, event_index DESC
			LIMIT ?`, formatTime(since), clampLimit(limit))
	}
	if err != nil {
		return nil, fmt.Errorf("catalog: query recent observations: %w", err)
	}
	defer rows.Close()
	return scanObservations(rows)
}

const observationSelect = `
	SELECT obs_id, channel_id, run_id, event_index, seq, observed_at, state, level,
	       max_level, attempts, warning_count, error_code, url_fingerprint,
	       redacted_url, evidence_json, warnings_json
	FROM validation_observations`

func scanObservations(rows *sql.Rows) ([]ObservationRecord, error) {
	out := []ObservationRecord{}
	for rows.Next() {
		var (
			rec                        ObservationRecord
			evidenceJSON, warningsJSON string
		)
		if err := rows.Scan(&rec.ObsID, &rec.ChannelID, &rec.RunID, &rec.EventIndex,
			&rec.Seq, &rec.ObservedAt, &rec.State, &rec.Level, &rec.MaxLevel,
			&rec.Attempts, &rec.WarningCount, &rec.ErrorCode, &rec.URLFingerprint,
			&rec.RedactedURL, &evidenceJSON, &warningsJSON); err != nil {
			return nil, fmt.Errorf("catalog: scan observation: %w", err)
		}
		rec.RedactedURL = contract.Redact(rec.RedactedURL)
		if evidenceJSON != "" && evidenceJSON != "[]" {
			if err := json.Unmarshal([]byte(evidenceJSON), &rec.Evidence); err != nil {
				return nil, fmt.Errorf("catalog: corrupt evidence_json for observation %s: %w", rec.ObsID, err)
			}
		}
		if warningsJSON != "" && warningsJSON != "[]" {
			if err := json.Unmarshal([]byte(warningsJSON), &rec.Warnings); err != nil {
				return nil, fmt.Errorf("catalog: corrupt warnings_json for observation %s: %w", rec.ObsID, err)
			}
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: iterate observations: %w", err)
	}
	return out, nil
}

// Counts returns the current row count of every catalog table plus the schema
// version understood by this build.
func (c *Catalog) Counts() (Counts, error) {
	ctx := context.Background()
	var out Counts
	out.SchemaVersion = c.schemaVersion(ctx)
	tables := []struct {
		name string
		dst  *int64
	}{
		{"channels", &out.Channels},
		{"channel_endpoints", &out.ChannelEndpoints},
		{"channel_variants", &out.ChannelVariants},
		{"validation_observations", &out.ValidationObservations},
		{"provenance_records", &out.ProvenanceRecords},
		{"provenance_edges", &out.ProvenanceEdges},
		{"discovery_runs", &out.DiscoveryRuns},
		{"journal_runs", &out.JournalRuns},
		{"journal_state_entries", &out.JournalStateEntries},
		{"crawl_tasks", &out.CrawlTasks},
		{"health_checks", &out.HealthChecks},
		{"epg_channels", &out.EPGChannels},
		{"epg_programmes", &out.EPGProgrammes},
		{"epg_matches", &out.EPGMatches},
		{"export_manifests", &out.ExportManifests},
	}
	for _, t := range tables {
		if err := c.db.QueryRowContext(ctx, "SELECT count(*) FROM "+t.name).Scan(t.dst); err != nil {
			return Counts{}, fmt.Errorf("catalog: count %s: %w", t.name, err)
		}
	}
	return out, nil
}

// HealthCandidates returns channels with a stored playback endpoint, newest
// first. The full URL is returned only to in-process callers (the health
// runner); CLI queries never expose it.
func (c *Catalog) HealthCandidates(limit int) ([]HealthCandidate, error) {
	ctx := context.Background()
	rows, err := c.db.QueryContext(ctx, `
		SELECT ch.channel_id, e.url, ch.redacted_url, ch.name, ch.tvg_id, ch.state
		FROM channels ch
		JOIN channel_endpoints e ON e.channel_id = ch.channel_id
		ORDER BY ch.last_seen DESC, ch.channel_id ASC
		LIMIT ?`, clampLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("catalog: query health candidates: %w", err)
	}
	defer rows.Close()
	out := []HealthCandidate{}
	for rows.Next() {
		var h HealthCandidate
		if err := rows.Scan(&h.ChannelID, &h.URL, &h.RedactedURL, &h.Name, &h.TvgID, &h.State); err != nil {
			return nil, fmt.Errorf("catalog: scan health candidate: %w", err)
		}
		// Redacted endpoints from D6 artifacts are not playback URLs. Sending
		// them to the validator would test a fake target and could mark a
		// working channel unreachable.
		if strings.Contains(h.URL, "***") || strings.TrimSpace(h.URL) == "" {
			continue
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: iterate health candidates: %w", err)
	}
	return out, nil
}

// HealthChecks returns stored health observations, newest first. Full URLs are
// never stored in this table.
func (c *Catalog) HealthChecks(channelID string, limit int) ([]HealthCheckRecord, error) {
	ctx := context.Background()
	query := `
		SELECT check_id, channel_id, checked_at, health_state, validation_state,
		       latency_ms, advance_ok, evidence_summary
		FROM health_checks`
	args := []any{}
	if strings.TrimSpace(channelID) != "" {
		query += ` WHERE channel_id = ?`
		args = append(args, channelID)
	}
	query += ` ORDER BY checked_at DESC, check_id ASC LIMIT ?`
	args = append(args, clampLimit(limit))
	rows, err := c.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("catalog: query health checks: %w", err)
	}
	defer rows.Close()
	out := []HealthCheckRecord{}
	for rows.Next() {
		var h HealthCheckRecord
		var advance int
		if err := rows.Scan(&h.CheckID, &h.ChannelID, &h.CheckedAt, &h.HealthState, &h.ValidationState,
			&h.LatencyMS, &advance, &h.EvidenceSummary); err != nil {
			return nil, fmt.Errorf("catalog: scan health check: %w", err)
		}
		h.AdvanceOK = advance != 0
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: iterate health checks: %w", err)
	}
	return out, nil
}

func (c *Catalog) schemaVersion(ctx context.Context) int {
	var version int
	if err := c.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0
	}
	return version
}
