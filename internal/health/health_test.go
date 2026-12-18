package health

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/catalog"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
)

func deriveVerdict(state contract.State, class contract.ErrorClass) contract.Verdict {
	v := contract.Verdict{State: state}
	if class != "" {
		v.Err = &contract.Error{Class: class, Code: "test.error"}
	}
	return v
}

func TestDeriveHealthState(t *testing.T) {
	cases := []struct {
		name      string
		previous  []catalog.HealthCheckRecord
		verdict   contract.Verdict
		timedOut  bool
		threshold int
		want      State
	}{
		{"functional", nil, deriveVerdict(contract.StateFunctional, ""), false, 3, Healthy},
		{"warnings degrade", nil, deriveVerdict(contract.StateFunctionalWithWarnings, ""), false, 3, Degraded},
		{"transient network", nil, deriveVerdict(contract.StateIndeterminate, contract.ClassConnect), false, 3, Degraded},
		{"timeout alone", nil, deriveVerdict(contract.StateIndeterminate, ""), true, 3, Degraded},
		{"three failures unreachable", []catalog.HealthCheckRecord{
			{HealthState: string(Unreachable)}, {HealthState: string(Unreachable)},
		}, deriveVerdict(contract.StateIndeterminate, contract.ClassTimeout), false, 3, Unreachable},
		{"changed from functional", []catalog.HealthCheckRecord{{ValidationState: contract.StateFunctional.String()}},
			deriveVerdict(contract.StateIndeterminate, ""), false, 3, Changed},
		{"unknown without history", nil, deriveVerdict(contract.StateIndeterminate, ""), false, 3, Unknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := Derive(tc.previous, tc.verdict, tc.timedOut, tc.threshold)
			if got != tc.want {
				t.Fatalf("state=%s want %s", got, tc.want)
			}
		})
	}
}

func TestHealthRunRealCatalogAndValidator(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	dir := t.TempDir()
	media := filepath.Join(dir, "secret_token_stream.ts")
	cmd := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi",
		"-i", "testsrc=size=64x64:rate=10:duration=2",
		"-c:v", "mpeg2video", "-b:v", "200k", "-f", "mpegts", media)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot generate media: %v %s", err, out)
	}

	cfg := config.Default()
	cfg.Storage.Path = filepath.Join(dir, "store", "catalog.db")
	cfg.Retry.Base = config.Duration(time.Millisecond)
	cfg.Retry.Cap = config.Duration(time.Millisecond)
	cfg.Health.Limit = 5
	cat, err := catalog.Open(cfg)
	if err != nil {
		t.Fatalf("catalog open: %v", err)
	}
	defer func() { _ = cat.Close() }()

	ch := contract.Channel{URL: media, RawURL: media, Name: "health sample"}
	if _, err := cat.ProjectChannel(context.Background(), catalog.ChannelProjection{
		Channel:  ch,
		State:    contract.StateFunctional,
		MaxLevel: contract.LevelAdvance,
		RunID:    "health-run",
	}); err != nil {
		t.Fatalf("project channel: %v", err)
	}
	candidates, err := cat.HealthCandidates(10)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("candidates=%d err=%v", len(candidates), err)
	}
	results, err := Run(context.Background(), cfg, cat, candidates)
	if err != nil {
		t.Fatalf("health run: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results=%d", len(results))
	}
	validStates := map[State]bool{Healthy: true, Degraded: true, Unreachable: true, Changed: true, Unknown: true}
	if !validStates[results[0].HealthState] {
		t.Fatalf("invalid health state %q", results[0].HealthState)
	}
	if results[0].ValidationState == "" {
		t.Fatal("empty validation state")
	}
	if strings.Contains(results[0].EvidenceSummary, "secret_token") || strings.Contains(results[0].RedactedURL, "secret_token") {
		t.Fatalf("full path leaked in result: %+v", results[0])
	}
	checks, err := cat.HealthChecks(candidates[0].ChannelID, 10)
	if err != nil || len(checks) != 1 {
		t.Fatalf("stored checks=%d err=%v", len(checks), err)
	}
	for _, check := range checks {
		if strings.Contains(check.EvidenceSummary, "secret_token") {
			t.Fatalf("full URL leaked into health evidence: %q", check.EvidenceSummary)
		}
	}
}
