package catalog

import (
	"context"
	"fmt"
	"testing"

	"scanneriptv/internal/contract"
)

// T8.1 / P-N06: un canal con varios endpoints produce una sola fila; el filtro
// D5 se aplica antes de la selección y LIMIT cuenta canales, no filas JOIN.
func TestExportCandidatesOneRowPerChannelAndD5Prefilter(t *testing.T) {
	c := mustOpen(t, testConfig(t.TempDir()))
	ctx := context.Background()
	for i, tc := range []struct {
		state contract.State
		url   string
	}{
		{contract.StateFunctional, "https://example.test/a.ts"},
		{contract.StateUnavailable, "https://example.test/b.ts"},
	} {
		ch := contract.Channel{URL: tc.url, RawURL: tc.url, Name: fmt.Sprintf("ch%d", i)}
		if _, err := c.ProjectChannel(ctx, ChannelProjection{
			Channel: ch, State: tc.state, MaxLevel: contract.LevelAdvance, RunID: "run-n06",
		}); err != nil {
			t.Fatal(err)
		}
	}
	var id string
	if err := c.db.QueryRow(`SELECT channel_id FROM channels WHERE name = 'ch0'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	// Segundo endpoint del mismo canal con URL distinta y updated_at posterior.
	_, err := c.db.Exec(`INSERT INTO channel_endpoints
		(endpoint_id, channel_id, url, url_fingerprint, redacted_url, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?)`, "ep-2", id, "https://example.test/a2.ts",
		"fp-2", "https://example.test/***", "2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.ExportCandidates(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("filas = %d, quiero 1 canal: %#v", len(got), got)
	}
	if got[0].State != contract.StateFunctional.String() {
		t.Fatalf("estado = %q", got[0].State)
	}
	limited, err := c.ExportCandidates(1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limit=1: %d filas, %v", len(limited), err)
	}
}
