// Package exportplan implements the opt-in catalog-driven export planner (F4).
// It reuses the existing D5 policy, M3U writer and atomic publisher; it never
// changes validation, L5 or the default scan/xtream export path.
package exportplan

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"scanneriptv/internal/atomicfile"
	"scanneriptv/internal/catalog"
	"scanneriptv/internal/classify"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/m3u"
)

// Options selects the optional catalog filters. With no filters, D5 alone
// decides and the output matches the classic exporter.
type Options struct {
	IncludeWarnings bool
	Strict          bool
	UseHealth       bool
	EPGRequired     bool
	Group           string
	Limit           int
}

// Plan is the explainable result of one export planning pass.
type Plan struct {
	Channels      []contract.Channel      `json:"-"`
	Entries       []catalog.ManifestEntry `json:"entries"`
	Included      int                     `json:"included"`
	Excluded      int                     `json:"excluded"`
	Policy        string                  `json:"policy"`
	Filters       json.RawMessage         `json:"filters"`
	ManifestError string                  `json:"manifest_error,omitempty"`
}

// Build plans an export from the catalog without writing any file.
func Build(ctx context.Context, cfg config.Config, cat *catalog.Catalog, opt Options) (*Plan, error) {
	if cat == nil {
		return nil, fmt.Errorf("exportplan: catalog not available")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	policy := classify.New(classify.Options{IncludeWarnings: opt.IncludeWarnings, Strict: opt.Strict})
	candidates, err := cat.ExportCandidates(opt.Limit)
	if err != nil {
		return nil, err
	}
	filters := map[string]any{
		"include_warnings": opt.IncludeWarnings,
		"strict":           opt.Strict,
		"use_health":       opt.UseHealth,
		"epg_required":     opt.EPGRequired,
		"group":            opt.Group,
	}
	filtersJSON, _ := json.Marshal(filters)
	p := &Plan{Policy: "D5", Filters: filtersJSON, Entries: []catalog.ManifestEntry{}}
	for i, cand := range candidates {
		entry := catalog.ManifestEntry{ChannelID: cand.ChannelID, RedactedURL: cand.RedactedURL, State: cand.State}
		// A journal/provenance import is redacted by D6 and cannot supply a
		// playback URL. Such a row is not exportable until a live projection
		// stores the full URL in channel_endpoints (D-A4).
		if strings.Contains(cand.URL, "***") || cand.URL == "" {
			entry.Reason = "missing_full_url"
			p.Entries = append(p.Entries, entry)
			p.Excluded++
			continue
		}
		state, ok := catalog.ParseState(cand.State)
		if !ok || !policy.Export(state) {
			entry.Reason = "d5_state_excluded"
			p.Entries = append(p.Entries, entry)
			p.Excluded++
			continue
		}
		if opt.Group != "" && cand.GroupTitle != opt.Group {
			entry.Reason = "group_filter"
			p.Entries = append(p.Entries, entry)
			p.Excluded++
			continue
		}
		if opt.UseHealth {
			checks, err := cat.HealthChecks(cand.ChannelID, 1)
			if err != nil {
				return nil, err
			}
			if len(checks) == 0 || checks[0].HealthState != string(healthHealthy) {
				entry.Reason = "health_not_healthy"
				p.Entries = append(p.Entries, entry)
				p.Excluded++
				continue
			}
		}
		if opt.EPGRequired {
			programmes, err := cat.Programmes(cand.ChannelID, time.Time{}, time.Time{}, 1)
			if err != nil {
				return nil, err
			}
			if len(programmes) == 0 {
				entry.Reason = "epg_missing"
				p.Entries = append(p.Entries, entry)
				p.Excluded++
				continue
			}
		}
		var attrs []contract.Attribute
		if strings.TrimSpace(cand.AttrsJSON) != "" {
			_ = json.Unmarshal([]byte(cand.AttrsJSON), &attrs)
		}
		var directives []contract.Directive
		if strings.TrimSpace(cand.DirectivesJSON) != "" {
			_ = json.Unmarshal([]byte(cand.DirectivesJSON), &directives)
		}
		ch := contract.Channel{
			Seq:        i,
			Name:       cand.Name,
			URL:        cand.URL,
			RawURL:     cand.URL,
			Attrs:      attrs,
			Directives: directives,
		}
		ch.RawEXTINF = synthesizeEXTINF(ch)
		p.Channels = append(p.Channels, ch)
		entry.Included = true
		entry.Reason = "d5_allowed"
		p.Entries = append(p.Entries, entry)
		p.Included++
	}
	return p, nil
}

type healthState string

const healthHealthy healthState = "healthy"

func synthesizeEXTINF(ch contract.Channel) string {
	var b strings.Builder
	b.WriteString("#EXTINF:-1")
	for _, a := range ch.Attrs {
		if strings.TrimSpace(a.Key) == "" || strings.TrimSpace(a.Value) == "" {
			continue
		}
		b.WriteByte(' ')
		b.WriteString(a.Key)
		b.WriteString(`="`)
		b.WriteString(strings.ReplaceAll(a.Value, `"`, `\"`))
		b.WriteByte('"')
	}
	b.WriteByte(',')
	b.WriteString(ch.Name)
	return b.String()
}

// Publish atomically writes the planned M3U and records its redacted manifest.
func Publish(ctx context.Context, cfg config.Config, cat *catalog.Catalog, opt Options, output string) (*Plan, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	plan, err := Build(ctx, cfg, cat, opt)
	if err != nil {
		return nil, "", err
	}
	if plan.Included == 0 {
		return plan, "", fmt.Errorf("exportplan: no exportable channels")
	}
	writer := m3u.Writer{}
	verify := func(data []byte) error {
		n, err := m3u.Verify(bytes.NewReader(data), true)
		if err != nil {
			return err
		}
		if n != plan.Included {
			return fmt.Errorf("exportplan: verification found %d entries, expected %d", n, plan.Included)
		}
		return nil
	}
	if err := atomicfile.PublishContext(ctx, output, func(w io.Writer) error {
		return writer.Write(ctx, w, plan.Channels)
	}, verify); err != nil {
		return plan, "", err
	}
	manifest := catalog.ExportManifestRecord{
		Policy:     plan.Policy,
		Filters:    plan.Filters,
		OutputPath: output,
		Entries:    plan.Entries,
	}
	id, err := cat.RecordExportManifest(ctx, manifest)
	if err != nil {
		// The atomic rename already committed the M3U. A manifest failure must
		// not report publication as failed; it is a bounded residual risk.
		plan.ManifestError = err.Error()
		return plan, "", nil
	}
	if _, err := os.Stat(output); err != nil {
		return plan, id, err
	}
	return plan, id, nil
}
