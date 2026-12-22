package catalog

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// ExportCandidate is the in-process input for the export planner. URL is the
// full playback URL from channel_endpoints; it is never written to the manifest.
type ExportCandidate struct {
	ChannelID      string
	URL            string
	RedactedURL    string
	Name           string
	TvgID          string
	GroupTitle     string
	Logo           string
	State          string
	MaxLevel       string
	AttrsJSON      string
	DirectivesJSON string
}

// ExportCandidates returns one row per exportable channel, newest first.
// N-06: D5 is applied before ranking, endpoints are collapsed to one per
// channel and LIMIT counts channels, not JOIN rows. The planner still applies
// the final D5 decision (including --include-warnings) on each returned row.
func (c *Catalog) ExportCandidates(limit int) ([]ExportCandidate, error) {
	rows, err := c.db.QueryContext(context.Background(), `
		WITH ranked AS (
			SELECT ch.channel_id, e.url, ch.redacted_url, ch.name, ch.tvg_id,
			       ch.group_title, ch.logo, ch.state, ch.max_level,
			       e.attrs_json, e.directives_json,
			       ROW_NUMBER() OVER (PARTITION BY ch.channel_id
			           ORDER BY e.updated_at DESC, e.endpoint_id ASC) AS rn
			FROM channels ch
			JOIN channel_endpoints e ON e.channel_id = ch.channel_id
			WHERE ch.state IN ('functional', 'functional_with_warnings')
		)
		SELECT channel_id, url, redacted_url, name, tvg_id,
		       group_title, logo, state, max_level, attrs_json, directives_json
		FROM ranked WHERE rn = 1
		ORDER BY channel_id ASC
		LIMIT ?`, clampLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("catalog: query export candidates: %w", err)
	}
	defer rows.Close()
	out := []ExportCandidate{}
	for rows.Next() {
		var e ExportCandidate
		if err := rows.Scan(&e.ChannelID, &e.URL, &e.RedactedURL, &e.Name,
			&e.TvgID, &e.GroupTitle, &e.Logo, &e.State, &e.MaxLevel,
			&e.AttrsJSON, &e.DirectivesJSON); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ManifestEntry records why a channel was included or excluded. It contains
// only redacted identity data, never a full URL or credential.
type ManifestEntry struct {
	ChannelID   string `json:"channel_id"`
	RedactedURL string `json:"redacted_url"`
	State       string `json:"state,omitempty"`
	Included    bool   `json:"included"`
	Reason      string `json:"reason"`
}

// ExportManifestRecord is the persisted, redacted export explanation.
type ExportManifestRecord struct {
	ExportID   string          `json:"export_id"`
	CreatedAt  string          `json:"created_at"`
	Policy     string          `json:"policy"`
	Filters    json.RawMessage `json:"filters"`
	OutputPath string          `json:"output_path"`
	Entries    []ManifestEntry `json:"entries"`
}

// RecordExportManifest persists the manifest supplied by the planner. The
// caller must redact entries; this method does not parse URLs.
func (c *Catalog) RecordExportManifest(ctx context.Context, m ExportManifestRecord) (string, error) {
	if c.readOnly {
		return "", fmt.Errorf("catalog: manifest recording not allowed on read-only catalog")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	blob, err := json.Marshal(m.Entries)
	if err != nil {
		return "", err
	}
	// Redaction is performed by contract.Redact before this point. The manifest
	// must be non-empty; the planner tests assert that no secret value leaks.
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("catalog: export id: %w", err)
	}
	id := hex.EncodeToString(nonce[:])
	filters := m.Filters
	if len(filters) == 0 {
		filters = json.RawMessage(`{}`)
	}
	created := m.CreatedAt
	if created == "" {
		created = formatTime(c.now())
	}
	_, err = c.db.ExecContext(ctx, `
		INSERT INTO export_manifests(export_id, created_at, policy, filters_json, output_path, entries_json)
		VALUES(?,?,?,?,?,?)`, id, created, sanitizeText(m.Policy),
		string(filters), sanitizeText(m.OutputPath), string(blob))
	if err != nil {
		return "", fmt.Errorf("catalog: record export manifest: %w", err)
	}
	return id, nil
}

// ExportManifest reads one persisted manifest by id.
func (c *Catalog) ExportManifest(exportID string) (ExportManifestRecord, error) {
	var m ExportManifestRecord
	var entries, filters string
	err := c.db.QueryRowContext(context.Background(), `
		SELECT export_id, created_at, policy, filters_json, output_path, entries_json
		FROM export_manifests WHERE export_id = ?`, exportID).Scan(
		&m.ExportID, &m.CreatedAt, &m.Policy, &filters, &m.OutputPath, &entries)
	m.Filters = json.RawMessage(filters)
	if err == sql.ErrNoRows {
		return m, fmt.Errorf("catalog: export manifest %s not found", exportID)
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal([]byte(entries), &m.Entries); err != nil {
		return m, fmt.Errorf("catalog: invalid manifest entries: %w", err)
	}
	return m, nil
}
