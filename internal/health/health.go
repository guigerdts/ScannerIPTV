// Package health implements the bounded, CLI-invoked health monitor (F2).
// It reuses the existing L0–L5 validator and never rewrites contract.State,
// classification, D5 or the M3U exporter.
package health

import (
	"context"
	"fmt"
	"strings"
	"time"

	"scanneriptv/internal/app"
	"scanneriptv/internal/catalog"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
)

// State is the health domain state. It is never written to validation tables.
type State string

const (
	Healthy     State = "healthy"
	Degraded    State = "degraded"
	Unreachable State = "unreachable"
	Changed     State = "changed"
	Unknown     State = "unknown"
)

// Result is the in-memory outcome of one bounded health check.
type Result struct {
	ChannelID       string    `json:"channel_id"`
	RedactedURL     string    `json:"redacted_url"`
	HealthState     State     `json:"health_state"`
	ValidationState string    `json:"validation_state"`
	LatencyMS       int64     `json:"latency_ms"`
	AdvanceOK       bool      `json:"advance_ok"`
	EvidenceSummary string    `json:"evidence_summary,omitempty"`
	CheckedAt       time.Time `json:"checked_at"`
}

// Run executes at most len(candidates) bounded health checks sequentially,
// persists each result in the catalog and returns the in-memory results.
func Run(ctx context.Context, cfg config.Config, cat *catalog.Catalog, candidates []catalog.HealthCandidate) ([]Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cat == nil {
		return nil, fmt.Errorf("health: catalog not available")
	}
	limit := cfg.Health.Limit
	if limit <= 0 {
		limit = config.DefaultHealthLimit
	}
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	threshold := cfg.Health.FailureThreshold
	if threshold <= 0 {
		threshold = config.DefaultHealthFailureThreshold
	}
	budget := cfg.Health.Timeout.Std()
	if budget <= 0 {
		budget = config.DefaultHealthTimeout.Std()
	}
	results := make([]Result, 0, len(candidates))
	for _, cand := range candidates {
		start := time.Now()
		checkCtx, cancel := context.WithTimeout(ctx, budget)
		verdict := app.ValidateChannel(checkCtx, cfg, channelFromCandidate(cand))
		timedOut := checkCtx.Err() != nil
		cancel()
		latency := time.Since(start).Milliseconds()
		previous, err := cat.HealthChecks(cand.ChannelID, threshold)
		if err != nil {
			return nil, fmt.Errorf("health: read history for %s: %w", redactedID(cand.ChannelID), err)
		}
		window := cfg.Health.Window.Std()
		if window <= 0 {
			window = config.DefaultHealthWindow.Std()
		}
		cutoff := time.Now().UTC().Add(-window)
		recent := make([]catalog.HealthCheckRecord, 0, len(previous))
		for _, p := range previous {
			at, perr := time.Parse(time.RFC3339Nano, p.CheckedAt)
			if perr == nil && at.Before(cutoff) {
				continue
			}
			recent = append(recent, p)
		}
		state, reason := Derive(recent, verdict, timedOut, threshold)
		summary := summarize(verdict, reason)
		checkedAt := time.Now().UTC()
		id, err := cat.RecordHealthCheck(ctx, catalog.HealthCheckRecord{
			ChannelID:       cand.ChannelID,
			CheckedAt:       catalog.FormatTime(checkedAt),
			HealthState:     string(state),
			ValidationState: verdict.State.String(),
			LatencyMS:       latency,
			AdvanceOK:       hasAdvance(verdict),
			EvidenceSummary: summary,
		})
		if err != nil {
			return nil, fmt.Errorf("health: persist check %s: %w", redactedID(id), err)
		}
		results = append(results, Result{
			ChannelID:       cand.ChannelID,
			RedactedURL:     cand.RedactedURL,
			HealthState:     state,
			ValidationState: verdict.State.String(),
			LatencyMS:       latency,
			AdvanceOK:       hasAdvance(verdict),
			EvidenceSummary: summary,
			CheckedAt:       checkedAt,
		})
	}
	return results, nil
}

func channelFromCandidate(c catalog.HealthCandidate) contract.Channel {
	ch := contract.Channel{
		URL:    c.URL,
		RawURL: c.URL,
		Name:   c.Name,
	}
	if strings.TrimSpace(c.TvgID) != "" {
		ch.Attrs = append(ch.Attrs, contract.Attribute{Key: "tvg-id", Value: c.TvgID})
	}
	return ch
}

// Derive maps one validation verdict plus bounded history into a HealthState.
// It never changes the validation state and never authorizes export.
func Derive(previous []catalog.HealthCheckRecord, v contract.Verdict, timedOut bool, threshold int) (State, string) {
	if threshold <= 0 {
		threshold = config.DefaultHealthFailureThreshold
	}
	failures := 0
	for _, p := range previous {
		if p.HealthState == string(Unreachable) {
			failures++
		} else {
			break
		}
	}
	networkFailure := timedOut || v.Err != nil && isNetworkClass(v.Err.Class)
	if networkFailure {
		failures++
		if failures >= threshold {
			return Unreachable, "consecutive_network_failure"
		}
		return Degraded, "transient_network_failure"
	}
	if !v.State.IsFunctional() {
		if len(previous) > 0 && previous[0].ValidationState != "" &&
			previous[0].ValidationState != v.State.String() {
			return Changed, "validation_state_changed"
		}
		return Unknown, "validation_not_functional"
	}
	if v.State == contract.StateFunctionalWithWarnings {
		return Degraded, "playback_warning"
	}
	if len(previous) > 0 && previous[0].HealthState == string(Unreachable) {
		return Changed, "recovered_after_failure"
	}
	return Healthy, "validation_functional"
}

func isNetworkClass(c contract.ErrorClass) bool {
	switch c {
	case contract.ClassDNS, contract.ClassConnect, contract.ClassTLS, contract.ClassTimeout,
		contract.ClassHTTPStatus, contract.ClassCancelled:
		return true
	default:
		return false
	}
}

func hasAdvance(v contract.Verdict) bool {
	for _, e := range v.Evidence {
		if e.Level == contract.LevelAdvance && e.OK {
			return true
		}
	}
	return false
}

func summarize(v contract.Verdict, reason string) string {
	parts := []string{"reason=" + reason, "validation=" + v.State.String()}
	for _, w := range v.Warnings {
		parts = append(parts, "warn="+string(w.Code))
	}
	for _, e := range v.Evidence {
		if !e.OK {
			parts = append(parts, "fail="+e.Code)
		}
	}
	summary := strings.Join(parts, ",")
	if len(summary) > 512 {
		summary = summary[:512]
	}
	return summary
}

func redactedID(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:12]
}
