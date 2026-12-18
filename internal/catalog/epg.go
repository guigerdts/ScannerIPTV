package catalog

import (
	"context"
	"fmt"
	"strings"
	"time"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/epg"
)

// EPGImportResult summarizes one transactional XMLTV import.
type EPGImportResult struct {
	Channels          int   `json:"channels"`
	Programmes        int   `json:"programmes"`
	InvalidProgrammes int   `json:"invalid_programmes"`
	Pruned            int64 `json:"pruned"`
}

// EPGChannelRecord is a stored XMLTV channel.
type EPGChannelRecord struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

// EPGProgrammeRecord is a stored programme in a time window.
type EPGProgrammeRecord struct {
	ProgrammeID string    `json:"programme_id"`
	ChannelID   string    `json:"channel_id"`
	Start       time.Time `json:"start"`
	Stop        time.Time `json:"stop"`
	Title       string    `json:"title,omitempty"`
	Category    string    `json:"category,omitempty"`
	Description string    `json:"description,omitempty"`
}

// EPGMatchRecord records a conservative channel-to-guide match.
type EPGMatchRecord struct {
	ChannelID    string  `json:"channel_id"`
	EpgChannelID string  `json:"epg_channel_id"`
	Method       string  `json:"method"`
	Confidence   float64 `json:"confidence"`
	MatchedAt    string  `json:"matched_at"`
}

// ImportEPG projects a parsed XMLTV guide into the SQLite index. It is
// idempotent by channel id and (channel, start, stop), transactional, and never
// changes validation state, D5 or the M3U output.
func (c *Catalog) ImportEPG(ctx context.Context, guide *epg.DetailedGuide, retentionDays int, now time.Time) (EPGImportResult, error) {
	if c.readOnly {
		return EPGImportResult{}, fmt.Errorf("catalog: EPG import not allowed on read-only catalog")
	}
	if guide == nil {
		return EPGImportResult{}, fmt.Errorf("catalog: nil EPG guide")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if now.IsZero() {
		now = c.now().UTC()
	}
	if retentionDays <= 0 {
		retentionDays = 7
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return EPGImportResult{}, fmt.Errorf("catalog: begin EPG import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stamp := formatTime(now)
	res := EPGImportResult{InvalidProgrammes: guide.InvalidProgrammes}
	for _, ch := range guide.Channels {
		id := sanitizeText(ch.ID)
		if id == "" {
			continue
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO epg_channels(epg_channel_id, display_name, icon, created_at, updated_at)
			VALUES(?,?,?,?,?)
			ON CONFLICT(epg_channel_id) DO UPDATE SET
				display_name=excluded.display_name, icon=excluded.icon, updated_at=excluded.updated_at`,
			id, sanitizeText(ch.DisplayName), sanitizeText(ch.Icon), stamp, stamp)
		if err != nil {
			return EPGImportResult{}, fmt.Errorf("catalog: import EPG channel: %w", err)
		}
		res.Channels++
	}
	for _, p := range guide.Programmes {
		if p.ChannelID == "" || !p.Start.Before(p.Stop) {
			continue
		}
		id := contract.Fingerprint(fmt.Sprintf("epg|%s|%s|%s|%s", p.ChannelID,
			formatTime(p.Start), formatTime(p.Stop), p.Title))
		_, err := tx.ExecContext(ctx, `
			INSERT INTO epg_programmes(programme_id, epg_channel_id, start_at, stop_at,
				title, category, description, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?)
			ON CONFLICT(programme_id) DO UPDATE SET
				title=excluded.title, category=excluded.category,
				description=excluded.description, updated_at=excluded.updated_at`,
			id, sanitizeText(p.ChannelID), formatTime(p.Start), formatTime(p.Stop),
			sanitizeText(p.Title), sanitizeText(p.Category), sanitizeText(p.Description), stamp, stamp)
		if err != nil {
			return EPGImportResult{}, fmt.Errorf("catalog: import EPG programme: %w", err)
		}
		res.Programmes++
	}
	cutoff := formatTime(now.Add(-time.Duration(retentionDays) * 24 * time.Hour))
	deleted, err := tx.ExecContext(ctx, `DELETE FROM epg_programmes WHERE stop_at < ?`, cutoff)
	if err != nil {
		return EPGImportResult{}, fmt.Errorf("catalog: prune EPG programmes: %w", err)
	}
	if n, err := deleted.RowsAffected(); err == nil {
		res.Pruned = n
	}
	if err := tx.Commit(); err != nil {
		return EPGImportResult{}, fmt.Errorf("catalog: commit EPG import: %w", err)
	}
	return res, nil
}

// MatchEPG associates catalog channels with guide channels. Exact tvg-id wins;
// normalized display name is a conservative fallback recorded with configured
// confidence. It never invents a programme or changes validation state.
func (c *Catalog) MatchEPG(ctx context.Context, matchByName bool, confidence float64, limit int) ([]EPGMatchRecord, error) {
	if c.readOnly {
		return nil, fmt.Errorf("catalog: EPG match not allowed on read-only catalog")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if confidence <= 0 || confidence > 1 {
		confidence = 0.8
	}
	channels, err := c.Channels(limit)
	if err != nil {
		return nil, err
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("catalog: begin EPG match: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stamp := formatTime(c.now())
	out := []EPGMatchRecord{}
	for _, ch := range channels {
		if ch.ChannelID == "" {
			continue
		}
		method, epgID, conf := "", "", 0.0
		if ch.TvgID != "" {
			err := tx.QueryRowContext(ctx, `SELECT epg_channel_id FROM epg_channels WHERE epg_channel_id = ?`, ch.TvgID).Scan(&epgID)
			if err == nil {
				method, conf = "tvg_id", 1.0
			}
		}
		if epgID == "" && matchByName && ch.Name != "" {
			rows, err := tx.QueryContext(ctx, `SELECT epg_channel_id, display_name FROM epg_channels`)
			if err != nil {
				return nil, fmt.Errorf("catalog: query EPG names: %w", err)
			}
			var best string
			matches := 0
			for rows.Next() {
				var id, display string
				if err := rows.Scan(&id, &display); err != nil {
					_ = rows.Close()
					return nil, err
				}
				if normalizeName(display) == normalizeName(ch.Name) && display != "" {
					best = id
					matches++
				}
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return nil, err
			}
			_ = rows.Close()
			if matches == 1 {
				epgID, method, conf = best, "normalized_name", confidence
			}
		}
		if epgID == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO epg_matches(channel_id, epg_channel_id, method, confidence, matched_at)
			VALUES(?,?,?,?,?)
			ON CONFLICT(channel_id, epg_channel_id) DO UPDATE SET
				method=excluded.method, confidence=excluded.confidence,
				matched_at=excluded.matched_at`, ch.ChannelID, epgID, method, conf, stamp); err != nil {
			return nil, fmt.Errorf("catalog: record EPG match: %w", err)
		}
		out = append(out, EPGMatchRecord{ChannelID: ch.ChannelID, EpgChannelID: epgID,
			Method: method, Confidence: conf, MatchedAt: stamp})
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("catalog: commit EPG match: %w", err)
	}
	return out, nil
}

// Programmes returns stored programmes in [from, to) for one channel or every
// matched channel. Full URLs are never stored here.
func (c *Catalog) Programmes(channelID string, from, to time.Time, limit int) ([]EPGProgrammeRecord, error) {
	ctx := context.Background()
	query := `SELECT p.programme_id, p.epg_channel_id, p.start_at, p.stop_at,
		p.title, p.category, p.description
		FROM epg_programmes p`
	args := []any{}
	if strings.TrimSpace(channelID) != "" {
		query += ` JOIN epg_matches m ON m.epg_channel_id = p.epg_channel_id WHERE m.channel_id = ?`
		args = append(args, channelID)
	} else {
		query += ` WHERE 1=1`
	}
	if !from.IsZero() {
		query += ` AND p.stop_at > ?`
		args = append(args, formatTime(from))
	}
	if !to.IsZero() {
		query += ` AND p.start_at < ?`
		args = append(args, formatTime(to))
	}
	query += ` ORDER BY p.start_at ASC, p.programme_id ASC LIMIT ?`
	args = append(args, clampLimit(limit))
	rows, err := c.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("catalog: query programmes: %w", err)
	}
	defer rows.Close()
	out := []EPGProgrammeRecord{}
	for rows.Next() {
		var rec EPGProgrammeRecord
		var start, stop string
		if err := rows.Scan(&rec.ProgrammeID, &rec.ChannelID, &start, &stop,
			&rec.Title, &rec.Category, &rec.Description); err != nil {
			return nil, err
		}
		rec.Start, err = parseTime(start)
		if err != nil {
			return nil, err
		}
		rec.Stop, err = parseTime(stop)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func normalizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ', r == '-', r == '_', r == '.', r == ':':
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
