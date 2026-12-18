package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/discovery"
)

// ImportDir projects a journal run directory or a discovery run directory into
// the catalog in one transaction. Re-importing the same directory is idempotent
// by natural keys (run_id + event index, task_id, provenance id, channel
// fingerprint). Artifacts are parsed and validated completely before the
// transaction starts, so an unknown version or malformed artifact imports
// nothing.
func (c *Catalog) ImportDir(ctx context.Context, dir string) (ImportResult, error) {
	if c.readOnly {
		return ImportResult{}, errors.New("catalog: import not allowed on read-only catalog")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ImportResult{}, fmt.Errorf("catalog: resolve import directory: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return ImportResult{}, fmt.Errorf("catalog: inspect import directory: %w", err)
	}
	if !info.IsDir() {
		return ImportResult{}, fmt.Errorf("catalog: import path %s is not a directory", abs)
	}
	now := c.now().UTC()
	plan, err := parseRunArtifacts(abs, now)
	if err != nil {
		return ImportResult{}, err
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return ImportResult{}, fmt.Errorf("catalog: begin import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res := ImportResult{
		RunDir:    abs,
		RunID:     plan.runID,
		Artifacts: plan.artifacts,
	}
	if err := applyImportPlan(ctx, tx, plan, now, &res); err != nil {
		return ImportResult{}, fmt.Errorf("catalog: import %s: %w", filepath.Base(abs), err)
	}
	if err := tx.Commit(); err != nil {
		return ImportResult{}, fmt.Errorf("catalog: commit import: %w", err)
	}
	return res, nil
}

type importPlan struct {
	runID        string
	artifacts    []string
	hasJournal   bool
	hasDiscovery bool
	journal      *journalPlan
	discovery    *discoveryPlan
}

type journalPlan struct {
	runID        string
	version      string
	startedAt    string
	finishedAt   string
	partial      bool
	verdictCount int
	runJSON      string
	summaryJSON  string
	events       []journalEventPlan
	states       []journalStatePlan
}

type journalEventPlan struct {
	eventIndex  int
	seq         int
	fingerprint string
	urlFinger   string
	redactedURL string
	state       string
	level       string
	maxLevel    string
	observedAt  string
	attempts    int
	evidence    []EvidenceRecord
	warnings    []WarningRecord
}

type journalStatePlan struct {
	seq         int
	fingerprint string
	state       string
}

type discoveryPlan struct {
	runID             string
	createdAt         string
	retrySeed         int64
	configDigest      string
	configJSON        string
	reportVersion     int
	reportJSON        string
	totalsJSON        string
	provenanceRecords []discovery.ProvenanceRecord
	provenanceEdges   []discovery.ReferenceEdge
	tasks             map[string]*crawlTaskPlan
	taskOrder         []string
}

type crawlTaskPlan struct {
	taskID      string
	runID       string
	state       discovery.CrawlState
	depth       int
	attempts    int
	reason      string
	fingerprint string
	redacted    string
	lastSeq     int64
	runTS       string
	seen        bool
}

func parseRunArtifacts(dir string, now time.Time) (*importPlan, error) {
	plan := &importPlan{}
	base := filepath.Base(filepath.Clean(dir))
	runPath := filepath.Join(dir, "run.json")
	runData, runExists, err := readOptionalFile(runPath)
	if err != nil {
		return nil, err
	}

	runStyle := ""
	journalVersion := ""
	if runExists {
		runStyle, journalVersion, err = classifyRunJSON(runData)
		if err != nil {
			return nil, fmt.Errorf("catalog: %s: %w", runPath, err)
		}
	}

	eventsPath := filepath.Join(dir, "events.jsonl")
	statePath := filepath.Join(dir, "state.jsonl")
	summaryPath := filepath.Join(dir, "summary.json")
	reportPath := filepath.Join(dir, "report.json")
	frontierPath := filepath.Join(dir, "frontier.jsonl")
	provPath := filepath.Join(dir, "provenance.jsonl")

	hasEvents := fileExists(eventsPath)
	hasState := fileExists(statePath)
	hasSummary := fileExists(summaryPath)
	hasReport := fileExists(reportPath)
	hasFrontier := fileExists(frontierPath)
	hasProv := fileExists(provPath)

	if !hasEvents && !hasState && !hasSummary && !hasReport && !hasFrontier && !hasProv && !runExists {
		return nil, fmt.Errorf("catalog: import %s: no supported artifacts found", base)
	}

	journalPresent := hasEvents || hasState || hasSummary || runStyle == "journal"
	discoveryPresent := hasReport || hasFrontier || hasProv || runStyle == "discovery"

	if journalPresent {
		jp, artifacts, err := parseJournalArtifacts(dir, base, runData, runExists, runStyle == "journal", journalVersion, now)
		if err != nil {
			return nil, err
		}
		plan.hasJournal = true
		plan.journal = jp
		plan.artifacts = append(plan.artifacts, artifacts...)
	}
	if discoveryPresent {
		dp, artifacts, err := parseDiscoveryArtifacts(dir, base, runData, runExists, runStyle == "discovery", now,
			hasReport, hasFrontier, hasProv)
		if err != nil {
			return nil, err
		}
		plan.hasDiscovery = true
		plan.discovery = dp
		plan.artifacts = append(plan.artifacts, artifacts...)
	}
	sort.Strings(plan.artifacts)
	switch {
	case plan.hasDiscovery && plan.discovery.runID != "":
		plan.runID = plan.discovery.runID
	case plan.hasJournal:
		plan.runID = plan.journal.runID
	case plan.hasDiscovery:
		plan.runID = plan.discovery.runID
	}
	if plan.runID == "" {
		plan.runID = base
	}
	return plan, nil
}

func parseJournalArtifacts(dir, base string, runData []byte, runExists bool, isJournalRun bool,
	version string, now time.Time) (*journalPlan, []string, error) {
	jp := &journalPlan{
		runID:       base,
		version:     version,
		runJSON:     "{}",
		summaryJSON: "{}",
	}
	var artifacts []string
	if runExists && isJournalRun {
		artifacts = append(artifacts, "run.json")
		sanitized, err := sanitizeJSON(runData)
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: run.json: %w", err)
		}
		jp.runJSON = sanitized
		var raw struct {
			Started string `json:"started"`
			Partial bool   `json:"partial"`
		}
		if err := json.Unmarshal(runData, &raw); err != nil {
			return nil, nil, fmt.Errorf("catalog: run.json: invalid artifact: %w", err)
		}
		if raw.Started != "" {
			t, err := parseTime(raw.Started)
			if err != nil {
				return nil, nil, fmt.Errorf("catalog: run.json: %w", err)
			}
			jp.startedAt = raw.Started
			now = t // fallback for events without own timestamps
		}
		jp.partial = raw.Partial
	}

	summaryPath := filepath.Join(dir, "summary.json")
	if data, ok, err := readOptionalFile(summaryPath); err != nil {
		return nil, nil, err
	} else if ok {
		artifacts = append(artifacts, "summary.json")
		sanitized, err := sanitizeJSON(data)
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: summary.json: %w", err)
		}
		jp.summaryJSON = sanitized
		var sum struct {
			Partial  bool   `json:"partial"`
			Verdicts int    `json:"verdicts"`
			Started  string `json:"started"`
			Finished string `json:"finished"`
		}
		if err := json.Unmarshal(data, &sum); err != nil {
			return nil, nil, fmt.Errorf("catalog: summary.json: invalid artifact: %w", err)
		}
		jp.partial = sum.Partial
		jp.finishedAt = sum.Finished
		if jp.startedAt == "" {
			jp.startedAt = sum.Started
		}
		jp.verdictCount = sum.Verdicts
	}

	eventsPath := filepath.Join(dir, "events.jsonl")
	if data, ok, err := readOptionalFile(eventsPath); err != nil {
		return nil, nil, err
	} else if ok {
		artifacts = append(artifacts, "events.jsonl")
		events, err := parseJournalEvents(data, now)
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: events.jsonl: %w", err)
		}
		jp.events = events
	}
	if jp.verdictCount == 0 && len(jp.events) > 0 && !fileExists(summaryPath) {
		jp.verdictCount = len(jp.events)
	}

	statePath := filepath.Join(dir, "state.jsonl")
	if data, ok, err := readOptionalFile(statePath); err != nil {
		return nil, nil, err
	} else if ok {
		artifacts = append(artifacts, "state.jsonl")
		states, err := parseJournalStates(data)
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: state.jsonl: %w", err)
		}
		jp.states = states
	}
	return jp, artifacts, nil
}

func parseJournalEvents(data []byte, fallback time.Time) ([]journalEventPlan, error) {
	lines := strings.Split(string(data), "\n")
	out := []journalEventPlan{}
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var raw struct {
			Seq         int             `json:"seq"`
			TS          string          `json:"ts"`
			Fingerprint string          `json:"fingerprint"`
			URL         string          `json:"url"`
			State       string          `json:"state"`
			Level       json.RawMessage `json:"level"`
			Attempts    int             `json:"attempts"`
			Evidence    []struct {
				Level json.RawMessage `json:"level"`
				OK    bool            `json:"ok"`
				Code  string          `json:"code"`
				DurMS int64           `json:"dur_ms"`
			} `json:"evidence"`
			Warnings []struct {
				Code  string `json:"code"`
				Class string `json:"class"`
			} `json:"warnings"`
		}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return nil, fmt.Errorf("line %d: invalid JSON: %w", i+1, err)
		}
		if !stateValid(raw.State) {
			return nil, fmt.Errorf("line %d: unknown validation state %q", i+1, raw.State)
		}
		level, err := parseLevel(raw.Level)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		observed, err := normalizeTimestamp(raw.TS, fallback)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		fp := raw.Fingerprint
		if fp == "" {
			fp = contract.Fingerprint(raw.URL)
		}
		if fp == "" {
			return nil, fmt.Errorf("line %d: event has neither fingerprint nor url", i+1)
		}
		redacted := contract.Redact(raw.URL)
		maxLevel := level
		evidence := make([]EvidenceRecord, 0, len(raw.Evidence))
		for _, ev := range raw.Evidence {
			evLevel, err := parseLevel(ev.Level)
			if err != nil {
				return nil, fmt.Errorf("line %d: evidence: %w", i+1, err)
			}
			maxLevel = higherLevelName(maxLevel, evLevel)
			evidence = append(evidence, EvidenceRecord{
				Level: evLevel,
				OK:    ev.OK,
				Code:  sanitizeText(ev.Code),
				DurMS: ev.DurMS,
			})
		}
		warnings := make([]WarningRecord, 0, len(raw.Warnings))
		for _, w := range raw.Warnings {
			warnings = append(warnings, WarningRecord{Code: sanitizeText(w.Code), Class: sanitizeText(w.Class)})
		}
		out = append(out, journalEventPlan{
			eventIndex:  i,
			seq:         raw.Seq,
			fingerprint: sanitizeText(fp),
			urlFinger:   sanitizeText(fp),
			redactedURL: contract.Redact(redacted),
			state:       raw.State,
			level:       level,
			maxLevel:    maxLevel,
			observedAt:  observed,
			attempts:    raw.Attempts,
			evidence:    evidence,
			warnings:    warnings,
		})
	}
	return out, nil
}

func parseJournalStates(data []byte) ([]journalStatePlan, error) {
	lines := strings.Split(string(data), "\n")
	out := []journalStatePlan{}
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var raw struct {
			Seq         int    `json:"seq"`
			Fingerprint string `json:"fingerprint"`
			State       string `json:"state"`
		}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return nil, fmt.Errorf("line %d: invalid JSON: %w", i+1, err)
		}
		if !stateValid(raw.State) {
			return nil, fmt.Errorf("line %d: unknown validation state %q", i+1, raw.State)
		}
		out = append(out, journalStatePlan{
			seq:         raw.Seq,
			fingerprint: sanitizeText(raw.Fingerprint),
			state:       raw.State,
		})
	}
	return out, nil
}

// classifyRunJSON distinguishes the journal run.json (program version string)
// from the discovery run.json (numeric artifact format version 1). Any other
// version or type is rejected explicitly.
func classifyRunJSON(data []byte) (style string, version string, err error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", "", fmt.Errorf("run.json: invalid JSON: %w", err)
	}
	rawVersion, ok := fields["version"]
	if !ok {
		return "", "", errors.New("run.json: missing version field")
	}
	trimmed := bytes.TrimSpace(rawVersion)
	if len(trimmed) == 0 {
		return "", "", errors.New("run.json: empty version field")
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return "", "", fmt.Errorf("run.json: invalid string version: %w", err)
		}
		return "journal", s, nil
	}
	var n int
	if err := json.Unmarshal(trimmed, &n); err != nil {
		return "", "", fmt.Errorf("run.json: invalid version field %s", string(trimmed))
	}
	if n != 1 {
		return "", "", fmt.Errorf("run.json: unsupported artifact version %d (supported: 1)", n)
	}
	return "discovery", "", nil
}

func parseDiscoveryArtifacts(dir, base string, runData []byte, runExists bool, isDiscoveryRun bool,
	now time.Time, hasReport, hasFrontier, hasProv bool) (*discoveryPlan, []string, error) {
	dp := &discoveryPlan{
		configJSON: "{}",
		reportJSON: "{}",
		totalsJSON: "{}",
		tasks:      map[string]*crawlTaskPlan{},
	}
	var artifacts []string
	runID := ""
	if runExists && isDiscoveryRun {
		artifacts = append(artifacts, "run.json")
		rc, err := discovery.ReadRunConfig(dir)
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: %w", err)
		}
		if rc.Version != 1 {
			return nil, nil, fmt.Errorf("catalog: run.json: unsupported artifact version %d (supported: 1)", rc.Version)
		}
		runID = rc.RunID
		dp.runID = runID
		dp.retrySeed = rc.RetrySeed
		dp.configDigest = rc.ConfigDigest
		dp.createdAt = rc.CreatedAt
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(runData, &fields); err != nil {
			return nil, nil, fmt.Errorf("catalog: run.json: invalid JSON: %w", err)
		}
		if rawConfig, ok := fields["config"]; ok && len(bytes.TrimSpace(rawConfig)) > 0 {
			sanitized, err := sanitizeJSON(rawConfig)
			if err != nil {
				return nil, nil, fmt.Errorf("catalog: run.json: config: %w", err)
			}
			if sanitized != "" {
				dp.configJSON = sanitized
			}
		}
	}

	if hasReport {
		data, err := os.ReadFile(filepath.Join(dir, "report.json"))
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: read report.json: %w", err)
		}
		artifacts = append(artifacts, "report.json")
		var rep struct {
			Version int             `json:"version"`
			RunID   string          `json:"run_id"`
			Totals  json.RawMessage `json:"totals"`
		}
		if err := json.Unmarshal(data, &rep); err != nil {
			return nil, nil, fmt.Errorf("catalog: report.json: invalid artifact: %w", err)
		}
		if rep.Version != 1 {
			return nil, nil, fmt.Errorf("catalog: report.json: unsupported artifact version %d (supported: 1)", rep.Version)
		}
		if strings.TrimSpace(rep.RunID) == "" {
			return nil, nil, errors.New("catalog: report.json: missing run_id")
		}
		if runID != "" && rep.RunID != runID {
			return nil, nil, fmt.Errorf("catalog: report.json: run_id %q does not match run.json %q", rep.RunID, runID)
		}
		if runID == "" {
			runID = rep.RunID
			dp.runID = runID
		}
		dp.reportVersion = rep.Version
		sanitized, err := sanitizeJSON(data)
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: report.json: %w", err)
		}
		dp.reportJSON = sanitized
		if len(bytes.TrimSpace(rep.Totals)) > 0 {
			totals, err := sanitizeJSON(rep.Totals)
			if err != nil {
				return nil, nil, fmt.Errorf("catalog: report.json: totals: %w", err)
			}
			if totals != "" {
				dp.totalsJSON = totals
			}
		}
	}

	if hasFrontier {
		data, err := os.ReadFile(filepath.Join(dir, "frontier.jsonl"))
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: read frontier.jsonl: %w", err)
		}
		artifacts = append(artifacts, "frontier.jsonl")
		tasks, order, frontierRunID, err := parseFrontier(data, dp.tasks)
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: frontier.jsonl: %w", err)
		}
		dp.tasks = tasks
		dp.taskOrder = order
		if runID == "" && frontierRunID != "" {
			runID = frontierRunID
			dp.runID = runID
		}
	}
	if hasProv {
		data, err := os.ReadFile(filepath.Join(dir, "provenance.jsonl"))
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: read provenance.jsonl: %w", err)
		}
		artifacts = append(artifacts, "provenance.jsonl")
		recs, edges, err := parseProvenance(data)
		if err != nil {
			return nil, nil, fmt.Errorf("catalog: provenance.jsonl: %w", err)
		}
		dp.provenanceRecords = recs
		dp.provenanceEdges = edges
		if runID == "" {
			for _, rec := range recs {
				if rec.RunID != "" {
					runID = rec.RunID
					break
				}
			}
			if runID != "" {
				dp.runID = runID
			}
		}
	}
	if dp.runID == "" {
		dp.runID = base
	}
	// Ensure tasks carry the resolved run id when their events omitted it.
	for _, task := range dp.tasks {
		if task.runID == "" {
			task.runID = dp.runID
		}
	}
	if dp.createdAt == "" {
		dp.createdAt = formatTime(now)
	}
	return dp, artifacts, nil
}

func parseFrontier(data []byte, existing map[string]*crawlTaskPlan) (map[string]*crawlTaskPlan, []string, string, error) {
	tasks := existing
	if tasks == nil {
		tasks = map[string]*crawlTaskPlan{}
	}
	var order []string
	firstRunID := ""
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev discovery.FrontierEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, nil, "", fmt.Errorf("line %d: invalid JSON: %w", i+1, err)
		}
		if ev.RunID != "" && firstRunID == "" {
			firstRunID = ev.RunID
		}
		if ev.Type == discovery.EvLogRunStarted || ev.Type == discovery.EvLogRunFinished {
			continue
		}
		if ev.TaskID == "" {
			return nil, nil, "", fmt.Errorf("line %d: event %q without task_id", i+1, ev.Type)
		}
		var td discovery.TaskData
		if len(bytes.TrimSpace(ev.Data)) > 0 {
			if err := json.Unmarshal(ev.Data, &td); err != nil {
				return nil, nil, "", fmt.Errorf("line %d: invalid task data: %w", i+1, err)
			}
		}
		if ev.TS != "" {
			if _, err := parseTime(ev.TS); err != nil {
				return nil, nil, "", fmt.Errorf("line %d: %w", i+1, err)
			}
		}
		rec := tasks[ev.TaskID]
		isNew := rec == nil
		if isNew {
			if ev.Type != discovery.EvLogEnqueue {
				return nil, nil, "", fmt.Errorf("line %d: event %q for unknown task %s", i+1, ev.Type, ev.TaskID)
			}
			rec = &crawlTaskPlan{taskID: ev.TaskID}
			tasks[ev.TaskID] = rec
			order = append(order, ev.TaskID)
		}
		// A re-enqueue of an existing task is a no-op except for seq.
		if !isNew && ev.Type == discovery.EvLogEnqueue && rec.seen {
			rec.lastSeq = int64(ev.Seq)
			if ev.TS != "" {
				rec.runTS = ev.TS
			}
			if rec.runID == "" && ev.RunID != "" {
				rec.runID = ev.RunID
			}
			continue
		}
		if err := applyCrawlEvent(rec, ev, td, i+1); err != nil {
			return nil, nil, "", err
		}
		rec.seen = true
		rec.lastSeq = int64(ev.Seq)
		if ev.TS != "" {
			rec.runTS = ev.TS
		}
		if ev.RunID != "" {
			rec.runID = ev.RunID
		}
	}
	if order == nil {
		order = []string{}
	}
	return tasks, order, firstRunID, nil
}

func applyCrawlEvent(rec *crawlTaskPlan, ev discovery.FrontierEvent, td discovery.TaskData, line int) error {
	switch ev.Type {
	case discovery.EvLogEnqueue:
		rec.state = discovery.CrawlPending
	case discovery.EvLogLease:
		if err := stepCrawl(rec, discovery.EvLease); err != nil {
			return frontierErr(line, err)
		}
	case discovery.EvLogLeaseExpired:
		if err := stepCrawl(rec, discovery.EvLeaseExpired); err != nil {
			return frontierErr(line, err)
		}
	case discovery.EvLogFetchStart:
		if err := stepCrawl(rec, discovery.EvFetchStart); err != nil {
			return frontierErr(line, err)
		}
	case discovery.EvLogFetched:
		if err := stepCrawl(rec, discovery.EvFetchOK); err != nil {
			return frontierErr(line, err)
		}
	case discovery.EvLogExtracted:
		if err := stepCrawl(rec, discovery.EvExtractStart); err != nil {
			return frontierErr(line, err)
		}
	case discovery.EvLogDone:
		if err := stepCrawl(rec, discovery.EvExtractDone); err != nil {
			return frontierErr(line, err)
		}
	case discovery.EvLogRetryReady:
		if err := stepCrawl(rec, discovery.EvBackoffElapsed); err != nil {
			return frontierErr(line, err)
		}
	case discovery.EvLogDeferred:
		switch rec.state {
		case discovery.CrawlFetching:
			if err := stepCrawl(rec, discovery.EvFetchRetryable); err != nil {
				return frontierErr(line, err)
			}
		case discovery.CrawlExtracting:
			if err := stepCrawl(rec, discovery.EvExtractRetry); err != nil {
				return frontierErr(line, err)
			}
		case discovery.CrawlRetryWait:
			// Re-deferring a waiting task keeps its state.
		default:
			return fmt.Errorf("frontier.jsonl line %d: remote state %s + deferred", line, rec.state)
		}
	case discovery.EvLogFailedPermanent:
		if err := stepCrawl(rec, discovery.EvFetchPermanent); err != nil {
			return frontierErr(line, err)
		}
	case discovery.EvLogSkipped:
		if err := stepCrawl(rec, discovery.EvPolicyDenied); err != nil {
			return frontierErr(line, err)
		}
	case discovery.EvLogBudgetExhausted:
		if err := stepCrawl(rec, discovery.EvBudgetExhausted); err != nil {
			return frontierErr(line, err)
		}
	default:
		return fmt.Errorf("frontier.jsonl line %d: unknown event type %q", line, ev.Type)
	}
	if td.Depth != 0 {
		rec.depth = td.Depth
	}
	if td.Attempts != 0 {
		rec.attempts = td.Attempts
	}
	if td.Reason != "" {
		rec.reason = sanitizeText(td.Reason)
	}
	if td.Fingerprint != "" {
		rec.fingerprint = sanitizeText(td.Fingerprint)
	}
	if td.Redacted != "" {
		rec.redacted = contract.Redact(td.Redacted)
	}
	return nil
}

func stepCrawl(rec *crawlTaskPlan, ev discovery.Event) error {
	next, err := discovery.StepG(rec.state, ev)
	if err != nil {
		return err
	}
	rec.state = next
	return nil
}

func frontierErr(line int, err error) error {
	return fmt.Errorf("frontier.jsonl line %d: %w", line, err)
}

func parseProvenance(data []byte) ([]discovery.ProvenanceRecord, []discovery.ReferenceEdge, error) {
	var recs []discovery.ProvenanceRecord
	var edges []discovery.ReferenceEdge
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var pl struct {
			Type   string                      `json:"type"`
			Record *discovery.ProvenanceRecord `json:"record,omitempty"`
			Edge   *discovery.ReferenceEdge    `json:"edge,omitempty"`
		}
		if err := json.Unmarshal([]byte(line), &pl); err != nil {
			return nil, nil, fmt.Errorf("line %d: invalid JSON: %w", i+1, err)
		}
		switch pl.Type {
		case "record":
			if pl.Record == nil {
				return nil, nil, fmt.Errorf("line %d: record line without record", i+1)
			}
			if strings.TrimSpace(pl.Record.ID) == "" {
				return nil, nil, fmt.Errorf("line %d: record without id", i+1)
			}
			if pl.Record.Verdict != "" && !pl.Record.Verdict.Valid() {
				return nil, nil, fmt.Errorf("line %d: unknown verdict %q", i+1, pl.Record.Verdict)
			}
			if pl.Record.Reason != "" && !pl.Record.Reason.Valid() {
				return nil, nil, fmt.Errorf("line %d: unknown reason %q", i+1, pl.Record.Reason)
			}
			rec := *pl.Record
			rec.URLRaw = contract.Redact(rec.URLRaw)
			rec.Evidence = sanitizeStringMap(rec.Evidence)
			rec.URLFingerprint = sanitizeText(rec.URLFingerprint)
			rec.RawFP = sanitizeText(rec.RawFP)
			recs = append(recs, rec)
		case "edge":
			if pl.Edge == nil {
				return nil, nil, fmt.Errorf("line %d: edge line without edge", i+1)
			}
			if strings.TrimSpace(pl.Edge.ParentID) == "" || strings.TrimSpace(pl.Edge.ChildFingerprint) == "" {
				return nil, nil, fmt.Errorf("line %d: edge without parent_id or child_fingerprint", i+1)
			}
			edge := *pl.Edge
			edge.ChildURL = contract.Redact(edge.ChildURL)
			edges = append(edges, edge)
		default:
			return nil, nil, fmt.Errorf("line %d: unknown provenance line type %q", i+1, pl.Type)
		}
	}
	return recs, edges, nil
}

func normalizeTimestamp(s string, fallback time.Time) (string, error) {
	if strings.TrimSpace(s) == "" {
		return formatTime(fallback), nil
	}
	t, err := parseTime(s)
	if err != nil {
		return "", err
	}
	return formatTime(t), nil
}

func readOptionalFile(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("catalog: read %s: %w", filepath.Base(path), err)
	}
	return data, true, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
