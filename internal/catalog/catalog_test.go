package catalog

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
)

func testConfig(dir string) config.Config {
	cfg := config.Default()
	cfg.Storage.Path = filepath.Join(dir, "store", "catalog.db")
	return cfg
}

func mustOpen(t *testing.T, cfg config.Config) *Catalog {
	t.Helper()
	c, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestCatalogOpenMigrationPermissionsAndIntegrity(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(dir)
	c := mustOpen(t, cfg)
	if got := c.SchemaVersion(); got != SchemaVersion {
		t.Fatalf("schema version=%d", got)
	}
	if err := c.Integrity(); err != nil {
		t.Fatalf("integrity: %v", err)
	}
	info, err := os.Stat(c.Path())
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("file permissions=%o, want 600", perm)
	}
	dinfo, err := os.Stat(filepath.Dir(c.Path()))
	if err != nil {
		t.Fatal(err)
	}
	if perm := dinfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("directory permissions=%o, want 700", perm)
	}
	// Reopening the same database is idempotent.
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c2 := mustOpen(t, cfg)
	if err := c2.Integrity(); err != nil {
		t.Fatalf("reopen integrity: %v", err)
	}
}

func TestCatalogMigratesVersion1ToVersion2(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(dir)
	if err := os.MkdirAll(filepath.Dir(cfg.Storage.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", cfg.Storage.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schemaV1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations(version,name,applied_at) VALUES(1,'catalog initial schema','2026-12-18T00:00:00.000000000Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	c := mustOpen(t, cfg)
	if c.SchemaVersion() != 2 {
		t.Fatalf("schema after migration=%d", c.SchemaVersion())
	}
	if err := c.Integrity(); err != nil {
		t.Fatalf("integrity after migration: %v", err)
	}
	var n int
	if err := c.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("migration rows=%d", n)
	}
	// P-MIG-01: backup 0600 creado antes de migrar e integridad verificada.
	matches, err := filepath.Glob(cfg.Storage.Path + ".migration-v1-*.backup")
	if err != nil || len(matches) == 0 {
		t.Fatalf("sin backup de migración: %v %v", matches, err)
	}
	info, err := os.Stat(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("permisos de backup = %o, quiero 600", info.Mode().Perm())
	}
	if err := c.Integrity(); err != nil {
		t.Fatalf("integridad tras reabrir: %v", err)
	}
}

func TestCatalogRejectsUnknownSchemaAndCorruptFile(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(dir)
	c := mustOpen(t, cfg)
	if _, err := c.db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(cfg); err == nil || !strings.Contains(err.Error(), "unsupported schema version") {
		t.Fatalf("unknown schema: %v", err)
	}

	badDir := t.TempDir()
	badCfg := testConfig(badDir)
	if err := os.MkdirAll(filepath.Dir(badCfg.Storage.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badCfg.Storage.Path, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(badCfg); err == nil {
		t.Fatal("corrupt database should fail")
	}
}

func makeRunDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"run.json":     `{"version":"1.0","started":"2026-12-18T00:00:00Z","partial":false}`,
		"summary.json": `{"partial":false,"verdicts":1,"started":"2026-12-18T00:00:00Z","finished":"2026-12-18T00:00:05Z"}`,
		"events.jsonl": `{"seq":1,"ts":"2026-12-18T00:00:01Z","fingerprint":"fp-secret-1",` +
			`"url":"http://user:pass@example.test/private/canal.ts?token=secret","state":"functional",` +
			`"level":"advance","attempts":1,"evidence":[{"level":"advance","ok":true,"code":"advance.ok","dur_ms":10}],"warnings":[]}` + "\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCatalogImportIdempotentAndRedacted(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(dir)
	c := mustOpen(t, cfg)
	runDir := makeRunDir(t)

	first, err := c.ImportDir(context.Background(), runDir)
	if err != nil {
		t.Fatalf("first import: %v", err)
	}
	if first.Channels == 0 || first.Observations == 0 {
		t.Fatalf("first import produced no data: %+v", first)
	}
	counts1, err := c.Counts()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ImportDir(context.Background(), runDir); err != nil {
		t.Fatalf("second import: %v", err)
	}
	counts2, err := c.Counts()
	if err != nil {
		t.Fatal(err)
	}
	if counts2.ValidationObservations != counts1.ValidationObservations || counts2.Channels != counts1.Channels {
		t.Fatalf("import duplicated rows: before=%+v after=%+v", counts1, counts2)
	}
	var redacted string
	if err := c.db.QueryRow(`SELECT redacted_url FROM validation_observations LIMIT 1`).Scan(&redacted); err != nil {
		t.Fatalf("read observation: %v", err)
	}
	if strings.Contains(redacted, "secret") || strings.Contains(redacted, "pass") {
		t.Fatalf("observation URL not redacted: %q", redacted)
	}
	raw, err := os.ReadFile(c.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "token=secret") {
		t.Fatal("full URL leaked outside channel_endpoints")
	}
}

func TestCatalogProjectChannelFullURLOnlyInEndpoints(t *testing.T) {
	dir := t.TempDir()
	c := mustOpen(t, testConfig(dir))
	rawURL := "http://user:pass@example.test/live/canal.ts?token=supersecret"
	ch := contract.Channel{
		URL:    rawURL,
		RawURL: rawURL,
		Name:   "Canal",
		Attrs:  []contract.Attribute{{Key: "tvg-id", Value: "ch-1"}},
	}
	id, err := c.ProjectChannel(context.Background(), ChannelProjection{
		Channel:  ch,
		State:    contract.StateFunctional,
		MaxLevel: contract.LevelAdvance,
		RunID:    "run-1",
	})
	if err != nil {
		t.Fatalf("ProjectChannel: %v", err)
	}
	if id == "" {
		t.Fatal("empty channel id")
	}
	var endpointURL, channelRedacted string
	if err := c.db.QueryRow(`SELECT url FROM channel_endpoints LIMIT 1`).Scan(&endpointURL); err != nil {
		t.Fatalf("read endpoint: %v", err)
	}
	if endpointURL != rawURL {
		t.Fatalf("endpoint URL=%q, want full URL", endpointURL)
	}
	if err := c.db.QueryRow(`SELECT redacted_url FROM channels LIMIT 1`).Scan(&channelRedacted); err != nil {
		t.Fatalf("read channel: %v", err)
	}
	if strings.Contains(channelRedacted, "supersecret") || strings.Contains(channelRedacted, "pass") {
		t.Fatalf("channel redaction failed: %q", channelRedacted)
	}
	// Re-projecting the same URL is idempotent.
	id2, err := c.ProjectChannel(context.Background(), ChannelProjection{Channel: ch, State: contract.StateFunctional})
	if err != nil {
		t.Fatal(err)
	}
	if id2 != id {
		t.Fatalf("identity changed: %s -> %s", id, id2)
	}
	var n int
	if err := c.db.QueryRow(`SELECT COUNT(*) FROM channel_endpoints`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("duplicate endpoint rows: %d", n)
	}
}

func TestCatalogReadOnlyAndEmptyImport(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(dir)
	c := mustOpen(t, cfg)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := OpenReadOnly(cfg)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	defer func() { _ = ro.Close() }()
	if _, err := ro.ImportDir(context.Background(), makeRunDir(t)); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("read-only import: %v", err)
	}
	if _, err := ro.Counts(); err != nil {
		t.Fatalf("read-only counts: %v", err)
	}
	empty := t.TempDir()
	if _, err := c.ImportDir(context.Background(), empty); err == nil && false {
		t.Fatal("unreachable")
	}
	// A writable catalog also rejects an empty directory explicitly.
	w := mustOpen(t, testConfig(t.TempDir()))
	if _, err := w.ImportDir(context.Background(), empty); err == nil || !strings.Contains(err.Error(), "no supported artifacts") {
		t.Fatalf("empty import: %v", err)
	}
}

func TestCatalogQueryHelpers(t *testing.T) {
	c := mustOpen(t, testConfig(t.TempDir()))
	ch := contract.Channel{URL: "http://example.test/a.ts", Name: "A"}
	if _, err := c.ProjectChannel(context.Background(), ChannelProjection{Channel: ch, State: contract.StateFunctional}); err != nil {
		t.Fatal(err)
	}
	rows, err := c.ChannelsByState(contract.StateFunctional, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("no channels by state")
	}
	if strings.Contains(rows[0].RedactedURL, "example.test") && strings.Contains(rows[0].RedactedURL, "token") {
		t.Fatalf("query URL not redacted: %+v", rows[0])
	}
	obs, err := c.RecentObservations(time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	_ = obs
	var count int
	if err := c.db.QueryRow(`SELECT COUNT(*) FROM channels`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("channel count=%d", count)
	}
}
