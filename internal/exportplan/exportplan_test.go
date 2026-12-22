package exportplan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/catalog"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/epg"
)

func testCatalog(t *testing.T) (*catalog.Catalog, config.Config) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Path = filepath.Join(dir, "store", "catalog.db")
	cfg.Export.Output = filepath.Join(dir, "ListaIPTV.m3u")
	cat, err := catalog.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cat.Close() })
	return cat, cfg
}

func project(t *testing.T, cat *catalog.Catalog, url, name, group, tvgID string, state contract.State) string {
	t.Helper()
	ch := contract.Channel{
		URL: url, RawURL: url, Name: name,
		Attrs: []contract.Attribute{
			{Key: "tvg-id", Value: tvgID},
			{Key: "tvg-name", Value: name},
			{Key: "group-title", Value: group},
		},
	}
	id, err := cat.ProjectChannel(context.Background(), catalog.ChannelProjection{
		Channel: ch, State: state, MaxLevel: contract.LevelAdvance, RunID: "r1",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestBuildD5DefaultAndOptions(t *testing.T) {
	cat, cfg := testCatalog(t)
	a := project(t, cat, "http://example.test/a.ts?token=aaa", "A", "g1", "chA", contract.StateFunctional)
	project(t, cat, "http://example.test/b.ts", "B", "g1", "chB", contract.StateIndeterminate)
	c := project(t, cat, "http://example.test/c.ts", "C", "g2", "chC", contract.StateFunctionalWithWarnings)

	p, err := Build(context.Background(), cfg, cat, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// N-06: ExportCandidates aplica el prefiltrado D5 antes de seleccionar:
	// indeterminate ya no entra en la consulta; functional_with_warnings sí entra
	// y el planificador lo excluye con --include-warnings desactivado.
	if p.Included != 1 || p.Excluded != 1 || p.Channels[0].Name != "A" {
		t.Fatalf("default plan=%+v entries=%+v", p, p.Entries)
	}

	p, err = Build(context.Background(), cfg, cat, Options{IncludeWarnings: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Included != 2 {
		t.Fatalf("include-warnings plan=%+v", p)
	}

	p, err = Build(context.Background(), cfg, cat, Options{IncludeWarnings: true, Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Included != 1 {
		t.Fatalf("strict plan=%+v", p)
	}

	p, err = Build(context.Background(), cfg, cat, Options{IncludeWarnings: true, Group: "g2"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Included != 1 || p.Channels[0].Name != "C" {
		t.Fatalf("group plan=%+v", p)
	}
	_ = a
	_ = c
}

func TestBuildRejectsRedactedOnlyEndpoint(t *testing.T) {
	cat, cfg := testCatalog(t)
	project(t, cat, "http://example.test/canal.ts?token=***", "R", "g1", "chR", contract.StateFunctional)
	p, err := Build(context.Background(), cfg, cat, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Included != 0 || len(p.Entries) != 1 || p.Entries[0].Reason != "missing_full_url" {
		t.Fatalf("plan=%+v entries=%+v", p, p.Entries)
	}
}

func TestBuildHealthAndEPGFilters(t *testing.T) {
	cat, cfg := testCatalog(t)
	id := project(t, cat, "http://example.test/a.ts", "A", "g1", "chA", contract.StateFunctional)

	p, err := Build(context.Background(), cfg, cat, Options{UseHealth: true})
	if err != nil || p.Included != 0 {
		t.Fatalf("health filter without checks: included=%d err=%v", p.Included, err)
	}
	if _, err := cat.RecordHealthCheck(context.Background(), catalog.HealthCheckRecord{
		ChannelID: id, HealthState: "healthy", ValidationState: contract.StateFunctional.String(),
		CheckedAt: catalog.FormatTime(time.Now().UTC()),
	}); err != nil {
		t.Fatal(err)
	}
	p, err = Build(context.Background(), cfg, cat, Options{UseHealth: true})
	if err != nil || p.Included != 1 {
		t.Fatalf("health filter with healthy: included=%d err=%v", p.Included, err)
	}

	p, err = Build(context.Background(), cfg, cat, Options{EPGRequired: true})
	if err != nil || p.Included != 0 {
		t.Fatalf("epg filter without guide: included=%d err=%v", p.Included, err)
	}
	now := time.Now().UTC()
	guide := &epg.DetailedGuide{
		Channels:   []epg.GuideChannel{{ID: "chA", DisplayName: "A"}},
		Programmes: []epg.Programme{{ChannelID: "chA", Start: now, Stop: now.Add(time.Hour), Title: "P"}},
	}
	if _, err := cat.ImportEPG(context.Background(), guide, 1, now); err != nil {
		t.Fatal(err)
	}
	if _, err := cat.MatchEPG(context.Background(), true, 0.8, 10); err != nil {
		t.Fatal(err)
	}
	p, err = Build(context.Background(), cfg, cat, Options{EPGRequired: true})
	if err != nil || p.Included != 1 {
		t.Fatalf("epg filter with guide: included=%d err=%v", p.Included, err)
	}
}

func TestBuildPreservesMetadataAttributesAndSafeDirectives(t *testing.T) {
	cat, cfg := testCatalog(t)
	ch := contract.Channel{
		URL:   "http://example.test/a.ts?token=x",
		Name:  "Canal",
		Attrs: []contract.Attribute{{Key: "tvg-id", Value: "ch1"}, {Key: "group-title", Value: "Noticias"}},
		Directives: []contract.Directive{
			{Tag: "#EXTGRP", Value: "Noticias", Class: contract.DirectiveMetadata},
			{Tag: "#EXTVLCOPT", Value: "http-user=secret", Class: contract.DirectiveTransport},
		},
	}
	if _, err := cat.ProjectChannel(context.Background(), catalog.ChannelProjection{
		Channel: ch, State: contract.StateFunctional, MaxLevel: contract.LevelAdvance,
	}); err != nil {
		t.Fatal(err)
	}
	p, err := Build(context.Background(), cfg, cat, Options{})
	if err != nil || p.Included != 1 {
		t.Fatalf("plan=%+v err=%v", p, err)
	}
	got := p.Channels[0]
	if !strings.Contains(got.RawEXTINF, `tvg-id="ch1"`) || strings.Contains(got.RawEXTINF, `\"`) {
		t.Fatalf("EXTINF=%q", got.RawEXTINF)
	}
	if len(got.Directives) != 1 || got.Directives[0].Tag != "#EXTGRP" {
		t.Fatalf("directives=%+v", got.Directives)
	}
	if strings.Contains(string(mustReadAll(t, cfg.Storage.Path)), "http-user=secret") {
		t.Fatal("transport directive leaked into catalog")
	}
}

func mustReadAll(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPublishAtomicAndRedactedManifest(t *testing.T) {
	cat, cfg := testCatalog(t)
	rawURL := "http://example.test/live.ts?token=supersecret"
	project(t, cat, rawURL, "A", "g1", "chA", contract.StateFunctional)
	plan, id, err := Publish(context.Background(), cfg, cat, Options{}, cfg.Export.Output)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if plan.Included != 1 || id == "" {
		t.Fatalf("plan=%+v id=%q", plan, id)
	}
	out, err := os.ReadFile(cfg.Export.Output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), rawURL) {
		t.Fatalf("M3U must keep full playback URL: %s", out)
	}
	manifest, err := cat.ExportManifest(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range manifest.Entries {
		if strings.Contains(entry.RedactedURL, "supersecret") || strings.Contains(entry.Reason, "supersecret") {
			t.Fatalf("manifest leaked token: %+v", entry)
		}
	}
	if strings.Contains(string(manifest.Filters), "supersecret") {
		t.Fatalf("manifest filters leaked token: %s", manifest.Filters)
	}
}
