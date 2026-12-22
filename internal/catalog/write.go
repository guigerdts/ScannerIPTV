package catalog

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/discovery"
)

// RecordHealthCheck persists one bounded health observation. The full playback
// URL is never written to this table; only the channel identity and a bounded
// evidence summary are retained.
func (c *Catalog) RecordHealthCheck(ctx context.Context, h HealthCheckRecord) (string, error) {
	if c.readOnly {
		return "", errors.New("catalog: health check recording not allowed on read-only catalog")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(h.ChannelID) == "" {
		return "", errors.New("catalog: health check requires channel_id")
	}
	if strings.TrimSpace(h.HealthState) == "" {
		return "", errors.New("catalog: health check requires health_state")
	}
	if strings.Contains(h.EvidenceSummary, "://") || strings.Contains(h.EvidenceSummary, "token=") {
		return "", errors.New("catalog: health evidence summary must be redacted")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("catalog: health check id: %w", err)
	}
	checkID := hex.EncodeToString(nonce[:])
	now := formatTime(c.now())
	checkedAt := h.CheckedAt
	if checkedAt == "" {
		checkedAt = now
	}
	if _, err := parseTime(checkedAt); err != nil {
		return "", fmt.Errorf("catalog: invalid health check timestamp: %w", err)
	}
	advance := 0
	if h.AdvanceOK {
		advance = 1
	}
	_, err := c.db.ExecContext(ctx, `
		INSERT INTO health_checks(check_id, channel_id, checked_at, health_state,
			validation_state, latency_ms, advance_ok, evidence_summary, created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		checkID, h.ChannelID, checkedAt, sanitizeText(h.HealthState),
		sanitizeText(h.ValidationState), h.LatencyMS, advance,
		sanitizeText(h.EvidenceSummary), now)
	if err != nil {
		return "", fmt.Errorf("catalog: record health check: %w", err)
	}
	return checkID, nil
}

// ProjectChannel projects a channel with its full playback URL into the
// catalog. Per D-A4, the full URL is written only to channel_endpoints.url; the
// channel row, redacted endpoint column and all other catalog data receive a
// redacted form. Repeating the same projection is idempotent. When another
// channel shares the same tvg-id with a different URL, a channel_variants row
// records the relationship without merging either channel.
func (c *Catalog) ProjectChannel(ctx context.Context, p ChannelProjection) (string, error) {
	if c.readOnly {
		return "", errors.New("catalog: project channel not allowed on read-only catalog")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rawURL := p.Channel.URL
	if rawURL == "" {
		rawURL = p.Channel.RawURL
	}
	if rawURL == "" {
		return "", errors.New("catalog: project channel requires a URL")
	}
	state := ""
	if p.State != 0 {
		if p.State < contract.StateFunctional || p.State > contract.StateIndeterminate {
			return "", fmt.Errorf("catalog: invalid channel state %d", uint8(p.State))
		}
		state = p.State.String()
	}
	maxLevel := ""
	if p.MaxLevel != 0 || p.MaxLevel.String() != "" {
		if p.MaxLevel < contract.LevelNone || p.MaxLevel > contract.LevelAdvance {
			return "", fmt.Errorf("catalog: invalid validation level %d", uint8(p.MaxLevel))
		}
		maxLevel = p.MaxLevel.String()
	}
	channelID := contract.Fingerprint(rawURL)
	tvgID := channelAttr(p.Channel, "tvg-id")
	headers := headersKey(p.Channel.HTTP)
	headersHash := ""
	if !p.Channel.HTTP.IsZero() {
		headersHash = contract.Fingerprint(headers)
	}
	channelKey := contract.Fingerprint(discovery.ChannelKey(rawURL, headers, tvgID))
	observedAt := formatTime(c.now())
	tvgMeta := channelUpsert{
		ChannelID:   channelID,
		Fingerprint: channelID,
		ChannelKey:  channelKey,
		Name:        channelAttr(p.Channel, "tvg-name"),
		TvgID:       tvgID,
		GroupTitle:  channelAttr(p.Channel, "group-title"),
		Logo:        channelAttr(p.Channel, "tvg-logo"),
		RedactedURL: contract.Redact(rawURL),
		State:       state,
		MaxLevel:    maxLevel,
		ObservedAt:  observedAt,
		FirstSeen:   observedAt,
		LastSeen:    observedAt,
	}
	if tvgMeta.Name == "" {
		tvgMeta.Name = p.Channel.Name
	}
	attrsJSON, _ := json.Marshal(p.Channel.Attrs)
	directivesJSON, _ := json.Marshal(safeDirectives(p.Channel.Directives))
	endpoint := endpointUpsert{
		ChannelID:      channelID,
		URL:            rawURL, // full URL is allowed only in channel_endpoints.url (D-A4)
		RedactedURL:    contract.Redact(rawURL),
		URLFingerprint: channelID,
		HeadersHash:    headersHash,
		Format:         sanitizeText(p.Format),
		SourceID:       sourceDigest(p.Channel.Source),
		ProvenanceID:   sanitizeText(p.ProvenanceID),
		AttrsJSON:      string(attrsJSON),
		DirectivesJSON: string(directivesJSON),
	}

	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("catalog: begin channel projection: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	nowStr := formatTime(c.now())
	if err := upsertChannelTx(ctx, tx, tvgMeta, nowStr); err != nil {
		return "", err
	}
	if err := upsertEndpointTx(ctx, tx, endpoint, nowStr); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("catalog: commit channel projection: %w", err)
	}
	return channelID, nil
}

// safeDirectives keeps only metadata/comment directives. Transport and
// unsupported directives can contain credentials or licence keys and are never
// persisted in the catalog (D6).
func safeDirectives(in []contract.Directive) []contract.Directive {
	out := make([]contract.Directive, 0, len(in))
	for _, d := range in {
		if d.Class == contract.DirectiveMetadata || d.Class == contract.DirectiveComment {
			out = append(out, d)
		}
	}
	return out
}

func channelAttr(ch contract.Channel, key string) string {
	if v, ok := ch.Attr(key); ok {
		return sanitizeText(v)
	}
	return ""
}

func sourceDigest(s contract.SourceID) string {
	if s.Digest != "" {
		return sanitizeText(s.Digest)
	}
	if s.Label != "" {
		return sanitizeText(s.Label)
	}
	return ""
}

func headersKey(h contract.HTTPHeaders) string {
	var b strings.Builder
	b.WriteString(h.UserAgent)
	b.WriteByte(0)
	b.WriteString(h.Referer)
	b.WriteByte(0)
	for _, kv := range h.Extra {
		b.WriteString(kv[0])
		b.WriteByte(0)
		b.WriteString(kv[1])
		b.WriteByte(0)
	}
	return b.String()
}

type channelUpsert struct {
	ChannelID   string
	Fingerprint string
	ChannelKey  string
	Name        string
	TvgID       string
	GroupTitle  string
	Logo        string
	RedactedURL string
	State       string
	MaxLevel    string
	ObservedAt  string
	FirstSeen   string
	LastSeen    string
}

type endpointUpsert struct {
	ChannelID      string
	URL            string
	RedactedURL    string
	URLFingerprint string
	HeadersHash    string
	Format         string
	SourceID       string
	ProvenanceID   string
	// Metadata used by catalog exports. Transport directives are deliberately
	// excluded because they may carry credentials (D6).
	AttrsJSON      string
	DirectivesJSON string
}

func upsertChannelTx(ctx context.Context, tx *sql.Tx, u channelUpsert, nowStr string) error {
	if strings.TrimSpace(u.ChannelID) == "" {
		return errors.New("catalog: channel_id cannot be empty")
	}
	u.Fingerprint = sanitizeText(u.Fingerprint)
	u.ChannelKey = sanitizeText(u.ChannelKey)
	u.Name = sanitizeText(u.Name)
	u.TvgID = sanitizeText(u.TvgID)
	u.GroupTitle = sanitizeText(u.GroupTitle)
	u.Logo = sanitizeText(u.Logo)
	u.RedactedURL = contract.Redact(u.RedactedURL)
	if u.State != "" && !stateValid(u.State) {
		return fmt.Errorf("catalog: invalid channel state %q", u.State)
	}
	if u.MaxLevel != "" && !levelNameValid(u.MaxLevel) {
		return fmt.Errorf("catalog: invalid channel max_level %q", u.MaxLevel)
	}
	if u.ObservedAt == "" {
		u.ObservedAt = nowStr
	}
	if u.FirstSeen == "" {
		u.FirstSeen = u.ObservedAt
	}
	if u.LastSeen == "" {
		u.LastSeen = u.ObservedAt
	}
	if u.FirstSeen == "" {
		u.FirstSeen = nowStr
	}
	if u.LastSeen == "" {
		u.LastSeen = nowStr
	}

	var cur struct {
		fingerprint, channelKey, name, tvgID, groupTitle, logo, redactedURL string
		state, maxLevel, firstSeen, lastSeen                                string
	}
	err := tx.QueryRowContext(ctx, `
		SELECT fingerprint, channel_key, name, tvg_id, group_title, logo,
		       redacted_url, state, max_level, first_seen, last_seen
		FROM channels WHERE channel_id = ?`, u.ChannelID).Scan(
		&cur.fingerprint, &cur.channelKey, &cur.name, &cur.tvgID, &cur.groupTitle,
		&cur.logo, &cur.redactedURL, &cur.state, &cur.maxLevel, &cur.firstSeen, &cur.lastSeen)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("catalog: read channel %s: %w", u.ChannelID, err)
	}
	if !exists {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO channels(channel_id, fingerprint, channel_key, name, tvg_id,
				group_title, logo, redacted_url, state, max_level, first_seen,
				last_seen, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			u.ChannelID, u.Fingerprint, u.ChannelKey, u.Name, u.TvgID, u.GroupTitle,
			u.Logo, u.RedactedURL, u.State, u.MaxLevel, u.FirstSeen, u.LastSeen,
			nowStr, nowStr)
		if err != nil {
			return fmt.Errorf("catalog: insert channel %s: %w", u.ChannelID, err)
		}
	} else {
		merged := cur
		mergeNonEmpty := func(dst *string, v string) {
			if v != "" {
				*dst = v
			}
		}
		mergeNonEmpty(&merged.fingerprint, u.Fingerprint)
		mergeNonEmpty(&merged.channelKey, u.ChannelKey)
		mergeNonEmpty(&merged.name, u.Name)
		mergeNonEmpty(&merged.tvgID, u.TvgID)
		mergeNonEmpty(&merged.groupTitle, u.GroupTitle)
		mergeNonEmpty(&merged.logo, u.Logo)
		mergeNonEmpty(&merged.redactedURL, u.RedactedURL)
		if u.State != "" && (cur.lastSeen == "" || u.ObservedAt >= cur.lastSeen) {
			merged.state = u.State
		}
		if u.MaxLevel != "" {
			merged.maxLevel = higherLevelName(cur.maxLevel, u.MaxLevel)
		}
		if cur.firstSeen == "" || u.FirstSeen < cur.firstSeen {
			merged.firstSeen = u.FirstSeen
		}
		if cur.lastSeen == "" || u.LastSeen > cur.lastSeen {
			merged.lastSeen = u.LastSeen
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE channels SET fingerprint=?, channel_key=?, name=?, tvg_id=?,
				group_title=?, logo=?, redacted_url=?, state=?, max_level=?,
				first_seen=?, last_seen=?, updated_at=?
			WHERE channel_id=?`,
			merged.fingerprint, merged.channelKey, merged.name, merged.tvgID,
			merged.groupTitle, merged.logo, merged.redactedURL, merged.state,
			merged.maxLevel, merged.firstSeen, merged.lastSeen, nowStr, u.ChannelID)
		if err != nil {
			return fmt.Errorf("catalog: update channel %s: %w", u.ChannelID, err)
		}
	}

	// D-A8: record same tvg-id channels with different identities as variants;
	// never merge them automatically.
	tvgID := u.TvgID
	if tvgID == "" {
		tvgID = cur.tvgID
	}
	if tvgID != "" {
		rows, err := tx.QueryContext(ctx,
			`SELECT channel_id FROM channels WHERE tvg_id = ? AND channel_id <> ? ORDER BY channel_id`,
			tvgID, u.ChannelID)
		if err != nil {
			return fmt.Errorf("catalog: query tvg-id variants: %w", err)
		}
		var others []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return fmt.Errorf("catalog: scan tvg-id variant: %w", err)
			}
			others = append(others, id)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("catalog: iterate tvg-id variants: %w", err)
		}
		_ = rows.Close()
		for _, other := range others {
			a, b := u.ChannelID, other
			if a > b {
				a, b = b, a
			}
			variantID := contract.Fingerprint("channel_variant|" + tvgID + "|" + a + "|" + b)
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO channel_variants(variant_id, channel_id, other_channel_id,
					tvg_id, reason, created_at)
				VALUES(?,?,?,?,?,?)
				ON CONFLICT(variant_id) DO NOTHING`,
				variantID, a, b, tvgID, "same_tvg_id_different_url", nowStr); err != nil {
				return fmt.Errorf("catalog: record channel variant: %w", err)
			}
		}
	}
	return nil
}

func upsertEndpointTx(ctx context.Context, tx *sql.Tx, u endpointUpsert, nowStr string) error {
	if strings.TrimSpace(u.ChannelID) == "" {
		return errors.New("catalog: endpoint channel_id cannot be empty")
	}
	if u.URL == "" {
		u.URL = u.RedactedURL
	}
	if u.RedactedURL == "" {
		u.RedactedURL = contract.Redact(u.URL)
	}
	u.RedactedURL = contract.Redact(u.RedactedURL)
	if u.URLFingerprint == "" {
		u.URLFingerprint = contract.Fingerprint(u.URL)
	}
	u.HeadersHash = sanitizeText(u.HeadersHash)
	u.Format = sanitizeText(u.Format)
	u.SourceID = sanitizeText(u.SourceID)
	u.ProvenanceID = sanitizeText(u.ProvenanceID)
	if strings.TrimSpace(u.AttrsJSON) == "" {
		u.AttrsJSON = `[]`
	}
	if strings.TrimSpace(u.DirectivesJSON) == "" {
		u.DirectivesJSON = `[]`
	}
	endpointID := contract.Fingerprint(u.ChannelID + "|" + u.URLFingerprint + "|" + u.HeadersHash)
	// D-A4: una URL completa ya proyectada desde fuente viva nunca se sustituye
	// por la forma redactada que aporta un journal importado.
	_, err := tx.ExecContext(ctx, `
		INSERT INTO channel_endpoints(endpoint_id, channel_id, url, url_fingerprint,
			redacted_url, headers_hash, format, source_id, provenance_id,
			attrs_json, directives_json, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(channel_id, url_fingerprint, headers_hash) DO UPDATE SET
			url=CASE WHEN channel_endpoints.url<>'' AND channel_endpoints.url NOT LIKE '%***%'
				THEN channel_endpoints.url ELSE excluded.url END,
			redacted_url=excluded.redacted_url,
			format=CASE WHEN excluded.format<>'' THEN excluded.format ELSE channel_endpoints.format END,
			source_id=CASE WHEN excluded.source_id<>'' THEN excluded.source_id ELSE channel_endpoints.source_id END,
			provenance_id=CASE WHEN excluded.provenance_id<>'' THEN excluded.provenance_id ELSE channel_endpoints.provenance_id END,
			attrs_json=CASE WHEN excluded.attrs_json<>'[]' THEN excluded.attrs_json ELSE channel_endpoints.attrs_json END,
			directives_json=CASE WHEN excluded.directives_json<>'[]' THEN excluded.directives_json ELSE channel_endpoints.directives_json END,
			updated_at=excluded.updated_at`,
		endpointID, u.ChannelID, u.URL, u.URLFingerprint, u.RedactedURL, u.HeadersHash,
		u.Format, u.SourceID, u.ProvenanceID, u.AttrsJSON, u.DirectivesJSON, nowStr, nowStr)
	if err != nil {
		return fmt.Errorf("catalog: upsert channel endpoint: %w", err)
	}
	return nil
}

func higherLevelName(a, b string) string {
	ra, oka := levelRank(a)
	rb, okb := levelRank(b)
	switch {
	case !oka && !okb:
		return ""
	case !oka:
		return b
	case !okb:
		return a
	case rb > ra:
		return b
	}
	return a
}

func levelRank(s string) (int, bool) {
	for l := contract.LevelNone; l <= contract.LevelAdvance; l++ {
		if l.String() == s {
			return int(l), true
		}
	}
	return 0, false
}

func applyImportPlan(ctx context.Context, tx *sql.Tx, plan *importPlan, now time.Time, res *ImportResult) error {
	if plan.journal != nil {
		if err := applyJournalPlan(ctx, tx, plan.journal, now, res); err != nil {
			return err
		}
	}
	if plan.discovery != nil {
		if err := applyDiscoveryPlan(ctx, tx, plan.discovery, now, res); err != nil {
			return err
		}
	}
	return nil
}

func applyJournalPlan(ctx context.Context, tx *sql.Tx, jp *journalPlan, now time.Time, res *ImportResult) error {
	nowStr := formatTime(now)
	partial := 0
	if jp.partial {
		partial = 1
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO journal_runs(run_id, version, started_at, finished_at, partial,
			verdict_count, run_json, summary_json, imported_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(run_id) DO UPDATE SET
			version=CASE WHEN excluded.version<>'' THEN excluded.version ELSE journal_runs.version END,
			started_at=CASE WHEN excluded.started_at<>'' THEN excluded.started_at ELSE journal_runs.started_at END,
			finished_at=CASE WHEN excluded.finished_at<>'' THEN excluded.finished_at ELSE journal_runs.finished_at END,
			partial=excluded.partial,
			verdict_count=excluded.verdict_count,
			run_json=CASE WHEN excluded.run_json<>'{}' THEN excluded.run_json ELSE journal_runs.run_json END,
			summary_json=CASE WHEN excluded.summary_json<>'{}' THEN excluded.summary_json ELSE journal_runs.summary_json END,
			updated_at=excluded.updated_at`,
		jp.runID, sanitizeText(jp.version), jp.startedAt, jp.finishedAt, partial,
		jp.verdictCount, jp.runJSON, jp.summaryJSON, nowStr, nowStr)
	if err != nil {
		return fmt.Errorf("catalog: upsert journal run: %w", err)
	}
	res.JournalRuns = 1

	channels := map[string]bool{}
	endpoints := map[string]bool{}
	for _, ev := range jp.events {
		channelID := ev.fingerprint
		if channelID == "" {
			channelID = contract.Fingerprint(ev.redactedURL)
		}
		redacted := contract.Redact(ev.redactedURL)
		cu := channelUpsert{
			ChannelID:   channelID,
			Fingerprint: channelID,
			RedactedURL: redacted,
			State:       ev.state,
			MaxLevel:    ev.maxLevel,
			ObservedAt:  ev.observedAt,
			FirstSeen:   ev.observedAt,
			LastSeen:    ev.observedAt,
		}
		if err := upsertChannelTx(ctx, tx, cu, nowStr); err != nil {
			return err
		}
		channels[channelID] = true
		urlFP := ev.urlFinger
		if urlFP == "" {
			urlFP = channelID
		}
		eu := endpointUpsert{
			ChannelID:      channelID,
			URL:            redacted, // journal artifacts are already redacted; never persist raw
			RedactedURL:    redacted,
			URLFingerprint: urlFP,
		}
		if err := upsertEndpointTx(ctx, tx, eu, nowStr); err != nil {
			return err
		}
		endpoints[channelID+"|"+urlFP] = true
		evidence := ev.evidence
		if evidence == nil {
			evidence = []EvidenceRecord{}
		}
		warnings := ev.warnings
		if warnings == nil {
			warnings = []WarningRecord{}
		}
		evidenceJSON, err := json.Marshal(evidence)
		if err != nil {
			return fmt.Errorf("catalog: marshal evidence: %w", err)
		}
		warningsJSON, err := json.Marshal(warnings)
		if err != nil {
			return fmt.Errorf("catalog: marshal warnings: %w", err)
		}
		obsID := fmt.Sprintf("%s:event:%d", jp.runID, ev.eventIndex)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO validation_observations(obs_id, channel_id, run_id, event_index,
				seq, observed_at, state, level, max_level, attempts, warning_count,
				error_code, url_fingerprint, redacted_url, evidence_json,
				warnings_json, created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(run_id, event_index) DO UPDATE SET
				obs_id=excluded.obs_id,
				channel_id=excluded.channel_id,
				seq=excluded.seq,
				observed_at=excluded.observed_at,
				state=excluded.state,
				level=excluded.level,
				max_level=excluded.max_level,
				attempts=excluded.attempts,
				warning_count=excluded.warning_count,
				error_code=excluded.error_code,
				url_fingerprint=excluded.url_fingerprint,
				redacted_url=excluded.redacted_url,
				evidence_json=excluded.evidence_json,
				warnings_json=excluded.warnings_json`,
			obsID, channelID, jp.runID, ev.eventIndex, ev.seq, ev.observedAt,
			ev.state, ev.level, ev.maxLevel, ev.attempts, len(warnings), "",
			urlFP, redacted, string(evidenceJSON), string(warningsJSON), nowStr)
		if err != nil {
			return fmt.Errorf("catalog: upsert validation observation %s: %w", obsID, err)
		}
	}
	for _, st := range jp.states {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO journal_state_entries(run_id, seq, fingerprint, state, imported_at)
			VALUES(?,?,?,?,?)
			ON CONFLICT(run_id, seq) DO UPDATE SET
				fingerprint=excluded.fingerprint,
				state=excluded.state,
				imported_at=excluded.imported_at`,
			jp.runID, st.seq, sanitizeText(st.fingerprint), st.state, nowStr)
		if err != nil {
			return fmt.Errorf("catalog: upsert journal state entry: %w", err)
		}
	}
	res.Channels = len(channels)
	res.ChannelEndpoints = len(endpoints)
	res.Observations = len(jp.events)
	res.JournalRuns = 1
	return nil
}

func applyDiscoveryPlan(ctx context.Context, tx *sql.Tx, dp *discoveryPlan, now time.Time, res *ImportResult) error {
	nowStr := formatTime(now)
	_, err := tx.ExecContext(ctx, `
		INSERT INTO discovery_runs(run_id, created_at, retry_seed, config_digest,
			config_json, report_version, report_json, totals_json, imported_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(run_id) DO UPDATE SET
			created_at=CASE WHEN excluded.created_at<>'' THEN excluded.created_at ELSE discovery_runs.created_at END,
			retry_seed=excluded.retry_seed,
			config_digest=CASE WHEN excluded.config_digest<>'' THEN excluded.config_digest ELSE discovery_runs.config_digest END,
			config_json=CASE WHEN excluded.config_json<>'{}' THEN excluded.config_json ELSE discovery_runs.config_json END,
			report_version=CASE WHEN excluded.report_version<>0 THEN excluded.report_version ELSE discovery_runs.report_version END,
			report_json=CASE WHEN excluded.report_json<>'{}' THEN excluded.report_json ELSE discovery_runs.report_json END,
			totals_json=CASE WHEN excluded.totals_json<>'{}' THEN excluded.totals_json ELSE discovery_runs.totals_json END,
			updated_at=excluded.updated_at`,
		dp.runID, dp.createdAt, dp.retrySeed, sanitizeText(dp.configDigest),
		dp.configJSON, dp.reportVersion, dp.reportJSON, dp.totalsJSON, nowStr, nowStr)
	if err != nil {
		return fmt.Errorf("catalog: upsert discovery run: %w", err)
	}
	res.DiscoveryRuns = 1

	channelSet := map[string]bool{}
	endpointSet := map[string]bool{}
	for _, rec := range dp.provenanceRecords {
		evidence := rec.Evidence
		if evidence == nil {
			evidence = map[string]string{}
		}
		evidenceJSON, err := json.Marshal(evidence)
		if err != nil {
			return fmt.Errorf("catalog: marshal provenance evidence: %w", err)
		}
		var parent any
		if rec.ParentID != nil {
			parent = *rec.ParentID
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO provenance_records(provenance_id, run_id, subject_kind,
				subject_id, provider_id, query_id, parent_id, depth, redacted_url,
				url_fingerprint, raw_fingerprint, discovered_at, last_seen_at,
				verdict, reason, evidence_json, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(provenance_id) DO UPDATE SET
				run_id=excluded.run_id,
				subject_kind=excluded.subject_kind,
				subject_id=excluded.subject_id,
				provider_id=excluded.provider_id,
				query_id=excluded.query_id,
				parent_id=excluded.parent_id,
				depth=excluded.depth,
				redacted_url=excluded.redacted_url,
				url_fingerprint=excluded.url_fingerprint,
				raw_fingerprint=excluded.raw_fingerprint,
				discovered_at=excluded.discovered_at,
				last_seen_at=excluded.last_seen_at,
				verdict=excluded.verdict,
				reason=excluded.reason,
				evidence_json=excluded.evidence_json,
				updated_at=excluded.updated_at`,
			sanitizeText(rec.ID), sanitizeText(rec.RunID), sanitizeText(string(rec.SubjectKind)),
			sanitizeText(rec.SubjectID), sanitizeText(rec.ProviderID), sanitizeText(rec.QueryID),
			parent, rec.Depth, contract.Redact(rec.URLRaw), sanitizeText(rec.URLFingerprint),
			sanitizeText(rec.RawFP), sanitizeText(rec.DiscoveredAt), sanitizeText(rec.LastSeenAt),
			sanitizeText(string(rec.Verdict)), sanitizeText(string(rec.Reason)),
			string(evidenceJSON), nowStr, nowStr)
		if err != nil {
			return fmt.Errorf("catalog: upsert provenance record: %w", err)
		}

		if rec.SubjectKind == discovery.SubjectChannel {
			channelID := rec.SubjectID
			if channelID == "" {
				channelID = rec.RawFP
			}
			if channelID == "" {
				return fmt.Errorf("catalog: provenance channel record %s has no subject_id", rec.ID)
			}
			observedAt := now
			ts := rec.LastSeenAt
			if ts == "" {
				ts = rec.DiscoveredAt
			}
			if ts != "" {
				parsed, err := parseTime(ts)
				if err != nil {
					return fmt.Errorf("catalog: provenance channel record %s: %w", rec.ID, err)
				}
				observedAt = parsed
			}
			obsStr := formatTime(observedAt)
			redactedURL := contract.Redact(rec.URLRaw)
			fp := rec.RawFP
			if fp == "" {
				fp = rec.URLFingerprint
			}
			if fp == "" {
				fp = channelID
			}
			tvgID := extractTVGID(rec.Evidence)
			cu := channelUpsert{
				ChannelID:   channelID,
				Fingerprint: fp,
				TvgID:       tvgID,
				RedactedURL: redactedURL,
				ObservedAt:  obsStr,
				FirstSeen:   obsStr,
				LastSeen:    obsStr,
			}
			if err := upsertChannelTx(ctx, tx, cu, nowStr); err != nil {
				return err
			}
			channelSet[channelID] = true
			urlFP := rec.RawFP
			if urlFP == "" {
				urlFP = rec.URLFingerprint
			}
			if urlFP == "" {
				urlFP = channelID
			}
			eu := endpointUpsert{
				ChannelID:      channelID,
				URL:            redactedURL, // provenance never stores full URLs (D6)
				RedactedURL:    redactedURL,
				URLFingerprint: urlFP,
				ProvenanceID:   rec.ID,
			}
			if err := upsertEndpointTx(ctx, tx, eu, nowStr); err != nil {
				return err
			}
			endpointSet[channelID+"|"+urlFP] = true
		}
	}
	for _, edge := range dp.provenanceEdges {
		createdAt := edge.CreatedAt
		if createdAt == "" {
			createdAt = nowStr
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO provenance_edges(parent_id, child_fingerprint, extraction_rule,
				child_redacted_url, created_at)
			VALUES(?,?,?,?,?)
			ON CONFLICT(parent_id, child_fingerprint, extraction_rule) DO UPDATE SET
				child_redacted_url=excluded.child_redacted_url`,
			sanitizeText(edge.ParentID), sanitizeText(edge.ChildFingerprint),
			sanitizeText(edge.ExtractionRule), contract.Redact(edge.ChildURL), createdAt)
		if err != nil {
			return fmt.Errorf("catalog: upsert provenance edge: %w", err)
		}
	}
	for _, taskID := range dp.taskOrder {
		task := dp.tasks[taskID]
		if task == nil {
			continue
		}
		if !task.state.Valid() {
			return fmt.Errorf("catalog: crawl task %s has invalid state %q", task.taskID, task.state)
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO crawl_tasks(task_id, run_id, state, depth, attempts, reason,
				fingerprint, redacted_url, last_seq, run_ts, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(task_id) DO UPDATE SET
				run_id=excluded.run_id,
				state=excluded.state,
				depth=excluded.depth,
				attempts=excluded.attempts,
				reason=excluded.reason,
				fingerprint=excluded.fingerprint,
				redacted_url=excluded.redacted_url,
				last_seq=excluded.last_seq,
				run_ts=excluded.run_ts,
				updated_at=excluded.updated_at`,
			sanitizeText(task.taskID), sanitizeText(task.runID), string(task.state),
			task.depth, task.attempts, sanitizeText(task.reason), sanitizeText(task.fingerprint),
			contract.Redact(task.redacted), task.lastSeq, sanitizeText(task.runTS),
			nowStr, nowStr)
		if err != nil {
			return fmt.Errorf("catalog: upsert crawl task %s: %w", task.taskID, err)
		}
	}
	res.Channels += len(channelSet)
	res.ChannelEndpoints += len(endpointSet)
	res.ProvenanceRecords = len(dp.provenanceRecords)
	res.ProvenanceEdges = len(dp.provenanceEdges)
	res.CrawlTasks = len(dp.taskOrder)
	return nil
}

func extractTVGID(evidence map[string]string) string {
	for _, key := range []string{"tvg_id", "tvg-id", "tvgID"} {
		if v, ok := evidence[key]; ok && strings.TrimSpace(v) != "" {
			return sanitizeText(strings.TrimSpace(v))
		}
	}
	return ""
}
