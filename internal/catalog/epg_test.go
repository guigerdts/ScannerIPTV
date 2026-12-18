package catalog

import (
	"context"
	"testing"
	"time"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/epg"
)

func TestCatalogEPGImportMatchAndQuery(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(dir)
	c := mustOpen(t, cfg)
	ch := contract.Channel{
		URL:    "http://example.test/canal.ts",
		RawURL: "http://example.test/canal.ts",
		Name:   "Canal Uno",
		Attrs:  []contract.Attribute{{Key: "tvg-id", Value: "ch1"}},
	}
	if _, err := c.ProjectChannel(context.Background(), ChannelProjection{
		Channel: ch, State: contract.StateFunctional, MaxLevel: contract.LevelAdvance,
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	guide := &epg.DetailedGuide{
		Channels: []epg.GuideChannel{{ID: "ch1", DisplayName: "Canal Uno"}},
		Programmes: []epg.Programme{
			{ChannelID: "ch1", Start: now.Add(-time.Hour), Stop: now, Title: "Noticias"},
			{ChannelID: "ch1", Start: now.Add(-10 * 24 * time.Hour), Stop: now.Add(-10*24*time.Hour + time.Hour), Title: "Antiguo"},
		},
		InvalidProgrammes: 1,
	}
	res, err := c.ImportEPG(context.Background(), guide, 1, now)
	if err != nil {
		t.Fatalf("ImportEPG: %v", err)
	}
	if res.Channels != 1 || res.Programmes != 2 || res.Pruned != 1 || res.InvalidProgrammes != 1 {
		t.Fatalf("import result=%+v", res)
	}
	res2, err := c.ImportEPG(context.Background(), guide, 1, now)
	if err != nil {
		t.Fatalf("second ImportEPG: %v", err)
	}
	if res2.Channels != 1 || res2.Programmes != 2 {
		t.Fatalf("second import result=%+v", res2)
	}
	matches, err := c.MatchEPG(context.Background(), true, 0.8, 10)
	if err != nil {
		t.Fatalf("MatchEPG: %v", err)
	}
	if len(matches) != 1 || matches[0].Method != "tvg_id" || matches[0].Confidence != 1 {
		t.Fatalf("matches=%+v", matches)
	}
	rows, err := c.Programmes(matches[0].ChannelID, now.Add(-2*time.Hour), now.Add(time.Hour), 10)
	if err != nil {
		t.Fatalf("Programmes: %v", err)
	}
	if len(rows) != 1 || rows[0].Title != "Noticias" {
		t.Fatalf("programmes=%+v", rows)
	}
	var n int
	if err := c.db.QueryRow(`SELECT COUNT(*) FROM epg_programmes`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("stored programmes=%d, expected 1 (retention)", n)
	}
}

func TestCatalogEPGRejectsReadOnlyImport(t *testing.T) {
	cfg := testConfig(t.TempDir())
	c := mustOpen(t, cfg)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := OpenReadOnly(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ro.Close() }()
	if _, err := ro.ImportEPG(context.Background(), &epg.DetailedGuide{}, 1, time.Now()); err == nil {
		t.Fatal("read-only EPG import should fail")
	}
}
