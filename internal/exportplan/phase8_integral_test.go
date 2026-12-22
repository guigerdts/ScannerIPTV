package exportplan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/catalog"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
)

// T8.1 / P-DEF23: recorrido integral journal→catálogo→exportación. La importación
// conserva metadatos y seguridad; la proyección en vivo aporta el endpoint
// completo bajo D-A4, y una reimportación no lo destruye.
func TestJournalToCatalogToExportIntegralFlow(t *testing.T) {
	base := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Path = filepath.Join(base, "catalog.sqlite")
	cfg.Journal.Dir = filepath.Join(base, "runs")
	raw := "https://example.test/canal.ts"
	fp := contract.Fingerprint(raw)
	redacted := contract.Redact(raw)
	runDir := filepath.Join(base, "run-integral")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"run.json":     `{"version":"1.0","started":"2026-12-20T00:00:00Z","partial":false}`,
		"summary.json": `{"partial":false,"verdicts":1,"started":"2026-12-20T00:00:00Z","finished":"2026-12-20T00:00:05Z"}`,
		"events.jsonl": fmt.Sprintf(`{"seq":1,"ts":"2026-12-20T00:00:01Z","fingerprint":%q,`+
			`"url":%q,"state":"functional","level":"advance","attempts":1,`+
			`"evidence":[{"level":"advance","ok":true,"code":"advance.ok","dur_ms":10}],"warnings":[]}`+"\n", fp, redacted),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(runDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := catalog.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.ImportDir(context.Background(), runDir); err != nil {
		t.Fatalf("ImportDir: %v", err)
	}
	// Endpoint completo desde proyección en vivo (D-A4: solo channel_endpoints.url).
	if _, err := c.ProjectChannel(context.Background(), catalog.ChannelProjection{
		Channel: contract.Channel{URL: raw, RawURL: raw, Name: "Canal integral"},
		State:   contract.StateFunctional, MaxLevel: contract.LevelAdvance, RunID: "run-live",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ImportDir(context.Background(), runDir); err != nil {
		t.Fatalf("reimport: %v", err)
	}
	plan, err := Build(context.Background(), cfg, c, Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if plan.Included != 1 {
		t.Fatalf("incluidos=%d entries=%#v", plan.Included, plan.Entries)
	}
	if len(plan.Channels) != 1 || plan.Channels[0].URL != raw {
		t.Fatalf("endpoint incompleto: %#v", plan.Channels)
	}
	for _, e := range plan.Entries {
		if strings.Contains(e.RedactedURL, "user:") || strings.Contains(e.RedactedURL, "token=") {
			t.Fatalf("manifiesto filtró datos sensibles: %#v", e)
		}
	}
}
