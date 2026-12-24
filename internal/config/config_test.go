package config

import (
	"strings"
	"testing"
	"time"
)

func TestDefaultsAreValid(t *testing.T) {
	c := Default()
	if err := c.Validate(); err != nil {
		t.Fatalf("defaults inválidos: %v", err)
	}
	if c.Jobs.MediaProcs != 2 || c.Transport.AllowLoopback {
		t.Fatalf("defaults D: %#v", c)
	}
}

func TestCloneCopiesDiscoverySlices(t *testing.T) {
	c := Default()
	c.Discovery.Providers = []string{"github"}
	clone := c.Clone()
	clone.Discovery.Providers[0] = "mutado"
	clone.Discovery.Seeds = append(clone.Discovery.Seeds, "semilla")
	clone.Discovery.AllowedSchemes[0] = "ftp"
	clone.Discovery.AllowedContentTypes[0] = "x/y"
	if c.Discovery.Providers[0] == "mutado" || len(c.Discovery.Seeds) != 0 ||
		c.Discovery.AllowedSchemes[0] == "ftp" || c.Discovery.AllowedContentTypes[0] == "x/y" {
		t.Fatalf("Clone compartió slices de Discovery: %#v", c.Discovery)
	}
}

func TestParseRejectsUnknownAndBadTypes(t *testing.T) {
	if _, err := Parse(strings.NewReader(`{"jobs":{"workers":8},"extra":1}`)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("clave desconocida: %v", err)
	}
	if _, err := Parse(strings.NewReader(`{"jobs":{"workers":"8"}}`)); err == nil {
		t.Fatal("tipo incorrecto debía fallar")
	}
	if _, err := Parse(strings.NewReader(`{"retry":{"base":"9s"}}`)); err == nil || !strings.Contains(err.Error(), "retry.base") {
		t.Fatalf("relación base>cap: %v", err)
	}
}

func TestParseAcceptsValidOverrides(t *testing.T) {
	c, err := Parse(strings.NewReader(`{"transport":{"allow_loopback":true},"validate":{"advance_window":"3s"}}`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !c.Transport.AllowLoopback {
		t.Fatal("allow_loopback")
	}
	if c.Validation.AdvanceWindow.Std() != 3*time.Second {
		t.Fatalf("duración: %v", c.Validation.AdvanceWindow.Std())
	}
	if c.Jobs.Workers != 8 {
		t.Fatalf("default perdido: %d", c.Jobs.Workers)
	}
}

func TestValidationTable(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"min_confidence", func(c *Config) { c.Detect.MinConfidence = 0 }, "detect.min_confidence"},
		{"dns > total", func(c *Config) { c.Transport.DNSTimeout = Duration(2 * time.Minute) }, "transport.dns_timeout"},
		{"redirects", func(c *Config) { c.Transport.MaxRedirects = 21 }, "transport.max_redirects"},
		{"attempts", func(c *Config) { c.Retry.MaxAttempts = 0 }, "retry.max_attempts"},
		{"per_host", func(c *Config) { c.Jobs.PerHost = 9 }, "jobs.per_host"},
		{"media_procs", func(c *Config) { c.Jobs.MediaProcs = 0 }, "jobs.media_procs"},
		{"queue", func(c *Config) { c.Jobs.Queue = 0 }, "jobs.queue"},
		{"segment > channel", func(c *Config) { c.Limits.SegmentBytes = 1 << 30 }, "limits.segment_bytes"},
		{"channel < manifest", func(c *Config) { c.Limits.ChannelBytes = 1 }, "limits.channel_bytes"},
		{"sniff", func(c *Config) { c.Limits.SniffBytes = 0 }, "limits.sniff_bytes"},
		{"probe_prefix", func(c *Config) { c.Limits.ProbePrefixBytes = 0 }, "limits.probe_prefix_bytes"},
		{"direct_sample", func(c *Config) { c.Limits.DirectMinSampleBytes = 0 }, "limits.direct_min_sample_bytes"},
		{"manifest_segments", func(c *Config) { c.Limits.MaxManifestSegments = 0 }, "limits.max_manifest_segments"},
		{"measure_slack", func(c *Config) { c.Validation.MeasureSlack = 0 }, "validate.measure_slack"},
		{"advance_window", func(c *Config) { c.Validation.AdvanceWindow = Duration(500 * time.Millisecond) }, "validate.advance_window"},
		{"advance_max", func(c *Config) { c.Validation.AdvanceWindowMax = Duration(time.Second) }, "validate.advance_window_max"},
		{"min_media", func(c *Config) { c.Validation.AdvanceMinMedia = Duration(3 * time.Second) }, "validate.advance_min_media"},
		{"units", func(c *Config) { c.Validation.AdvanceMinUnits = 1 }, "validate.advance_min_units"},
		{"stability", func(c *Config) { c.Validation.StabilityWindow = Duration(time.Second) }, "validate.stability_window"},
		{"min_tracks", func(c *Config) { c.Validation.MinTracks = 0 }, "validate.min_tracks"},
		{"ratio", func(c *Config) { c.Validation.DecodeErrorRatio = 2 }, "validate.decode_error_ratio"},
		{"output", func(c *Config) { c.Export.Output = "  " }, "export.output"},
		{"journal dir", func(c *Config) { c.Journal.Dir = "" }, "journal.dir"},
		{"keep_runs", func(c *Config) { c.Journal.KeepRuns = 0 }, "journal.keep_runs"},
		{"ffprobe", func(c *Config) { c.FFprobe.Path = "" }, "ffprobe.path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Default()
			tc.mutate(&c)
			err := c.Validate()
			if err == nil {
				t.Fatal("debía fallar")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want contiene %s", err, tc.want)
			}
		})
	}
}
