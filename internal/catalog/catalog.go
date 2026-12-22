package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go SQLite driver, CGO_ENABLED=0 (D-A3)

	"scanneriptv/internal/config"
)

// Catalog owns the SQLite index connection. It is not an evidence authority:
// deleting the database only loses the rebuildable projection.
type Catalog struct {
	db            *sql.DB
	path          string
	retentionDays int
	busyTimeout   time.Duration
	now           func() time.Time
	readOnly      bool
}

// Open opens (creating if needed) the SQLite catalog configured by cfg.Storage,
// enforces 0700 directory and 0600 file permissions, configures DELETE journal
// mode and busy_timeout, and runs transactional migrations keyed by
// PRAGMA user_version. Any corrupt or unknown schema is reported explicitly.
func Open(cfg config.Config) (*Catalog, error) {
	return open(cfg, false)
}

// OpenReadOnly opens an existing catalog without creating, modifying or
// migrating it. It is the path used by CLI queries (SQLite is only an index,
// never evidence).
func OpenReadOnly(cfg config.Config) (*Catalog, error) {
	return open(cfg, true)
}

func open(cfg config.Config, readOnly bool) (*Catalog, error) {
	path := strings.TrimSpace(cfg.Storage.Path)
	if path == "" {
		return nil, errors.New("catalog: storage.path cannot be empty")
	}
	busy := cfg.Storage.BusyTimeout.Std()
	if busy <= 0 {
		busy = 5 * time.Second
	}
	retention := cfg.Storage.RetentionDays
	if retention <= 0 {
		retention = 30
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("catalog: resolve storage path: %w", err)
	}
	absDir := filepath.Dir(abs)
	if readOnly {
		info, err := os.Stat(abs)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, fmt.Errorf("catalog: storage file %s does not exist", abs)
			}
			return nil, fmt.Errorf("catalog: inspect storage file: %w", err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("catalog: storage path %s is a directory", abs)
		}
	} else {
		rawDir := filepath.Dir(path)
		if err := os.MkdirAll(absDir, 0o700); err != nil {
			return nil, fmt.Errorf("catalog: create storage directory: %w", err)
		}
		if rawDir != "." && rawDir != string(filepath.Separator) {
			if err := os.Chmod(absDir, 0o700); err != nil {
				return nil, fmt.Errorf("catalog: set storage directory permissions: %w", err)
			}
		}
		if _, statErr := os.Stat(abs); os.IsNotExist(statErr) {
			f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				return nil, fmt.Errorf("catalog: create storage file: %w", err)
			}
			if err := f.Close(); err != nil {
				return nil, fmt.Errorf("catalog: create storage file: %w", err)
			}
		} else if statErr != nil {
			return nil, fmt.Errorf("catalog: inspect storage file: %w", statErr)
		}
		if err := os.Chmod(abs, 0o600); err != nil {
			return nil, fmt.Errorf("catalog: set storage file permissions: %w", err)
		}
	}

	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busy.Milliseconds()))
	if readOnly {
		// SQLite URI mode=ro is honored by the driver's SQLITE_OPEN_URI flag.
		q.Add("mode", "ro")
	} else {
		// D-A6: DELETE journal mode (no WAL side files), 0600/0700 permissions,
		// explicit foreign keys, and FULL synchronous for recoverability.
		q.Add("_pragma", "journal_mode(DELETE)")
		q.Add("_pragma", "foreign_keys(1)")
		q.Add("_pragma", "synchronous(FULL)")
	}
	u.RawQuery = q.Encode()

	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("catalog: open database: %w", err)
	}
	// Single-writer CLI process: one connection keeps per-connection pragmas
	// deterministic and bounds memory on Termux/PRoot.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	c := &Catalog{
		db:            db,
		path:          abs,
		retentionDays: retention,
		busyTimeout:   busy,
		now:           time.Now,
		readOnly:      readOnly,
	}
	if err := c.initialize(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	if !readOnly {
		// Re-apply chmod after SQLite opened the file in case a platform touched it.
		if err := os.Chmod(abs, 0o600); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("catalog: set storage file permissions: %w", err)
		}
	}
	return c, nil
}

// Path returns the absolute database path.
func (c *Catalog) Path() string { return c.path }

// SchemaVersion returns the schema version implemented by this build.
func (c *Catalog) SchemaVersion() int { return SchemaVersion }

// Close closes the database connection.
func (c *Catalog) Close() error {
	if c == nil || c.db == nil {
		return nil
	}
	return c.db.Close()
}

func (c *Catalog) initialize(ctx context.Context) error {
	var version int
	if err := c.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("catalog: corrupt or invalid SQLite database: %w", err)
	}
	if c.readOnly {
		if version != SchemaVersion {
			return fmt.Errorf("catalog: unsupported schema version %d (supported: %d)", version, SchemaVersion)
		}
		return c.verifySchema(ctx)
	}
	switch {
	case version == 0:
		tables, err := c.userTableCount(ctx)
		if err != nil {
			return err
		}
		if tables > 0 {
			return fmt.Errorf("catalog: unknown schema (user_version=0 but %d tables exist)", tables)
		}
		if err := c.migrate(ctx, 0); err != nil {
			return err
		}
		if err := c.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return fmt.Errorf("catalog: read schema version after migration: %w", err)
		}
		if version != SchemaVersion {
			return fmt.Errorf("catalog: migration produced user_version=%d, expected %d", version, SchemaVersion)
		}
	case version == 1:
		if err := c.migrate(ctx, 1); err != nil {
			return err
		}
	case version == SchemaVersion:
		if err := c.verifySchema(ctx); err != nil {
			return err
		}
	default:
		return fmt.Errorf("catalog: unsupported schema version %d (supported: %d)", version, SchemaVersion)
	}
	return nil
}

func (c *Catalog) userTableCount(ctx context.Context) (int, error) {
	var n int
	err := c.db.QueryRowContext(ctx,
		"SELECT count(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("catalog: inspect schema tables: %w", err)
	}
	return n, nil
}

// integrityOK comprueba la base antes y después de cualquier migración
// (P-MIG-01). Una base corrupta nunca se migra "para ver si funciona".
func (c *Catalog) integrityOK(ctx context.Context) error {
	var result string
	if err := c.db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("catalog: integrity_check=%q", result)
	}
	return nil
}

// backupBeforeMigration escribe una copia consistente con permisos 0600 antes
// de tocar el esquema. El nombre incluye la versión de origen para no pisar
// copias anteriores.
func (c *Catalog) backupBeforeMigration(ctx context.Context, from int) (string, error) {
	path := fmt.Sprintf("%s.migration-v%d-%s.backup", c.path, from, formatTime(c.now()))
	path = strings.ReplaceAll(path, ":", "-")
	if _, err := c.db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", strings.ReplaceAll(path, "'", "''"))); err != nil {
		return "", fmt.Errorf("catalog: backup before migration: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", fmt.Errorf("catalog: backup permissions: %w", err)
	}
	return path, nil
}

func (c *Catalog) migrate(ctx context.Context, from int) error {
	if err := c.integrityOK(ctx); err != nil {
		return fmt.Errorf("catalog: integrity before migration: %w", err)
	}
	backup, err := c.backupBeforeMigration(ctx, from)
	if err != nil {
		return err
	}
	_ = backup // la copia queda disponible para recuperación manual
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("catalog: begin migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := formatTime(c.now())
	if from == 0 {
		if _, err := tx.ExecContext(ctx, schemaV1); err != nil {
			return fmt.Errorf("catalog: apply schema v1: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, name, applied_at) VALUES(1, ?, ?)`,
			"catalog initial schema", now); err != nil {
			return fmt.Errorf("catalog: record v1 migration: %w", err)
		}
		from = 1
	}
	if from == 1 {
		if _, err := tx.ExecContext(ctx, schemaV2); err != nil {
			return fmt.Errorf("catalog: apply schema v2: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, name, applied_at) VALUES(2, ?, ?)`,
			"endpoint metadata projection", now); err != nil {
			return fmt.Errorf("catalog: record v2 migration: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)); err != nil {
		return fmt.Errorf("catalog: set user_version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("catalog: commit migration: %w", err)
	}
	if err := c.integrityOK(ctx); err != nil {
		return fmt.Errorf("catalog: integrity after migration: %w", err)
	}
	return nil
}

func (c *Catalog) verifySchema(ctx context.Context) error {
	for _, table := range requiredTables {
		var name string
		err := c.db.QueryRowContext(ctx,
			`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("catalog: schema corrupt: required table %q is missing", table)
		}
		if err != nil {
			return fmt.Errorf("catalog: verify schema table %q: %w", table, err)
		}
	}
	var n int
	if err := c.db.QueryRowContext(ctx,
		`SELECT count(*) FROM schema_migrations WHERE version=?`, SchemaVersion).Scan(&n); err != nil {
		return fmt.Errorf("catalog: verify schema_migrations: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("catalog: schema corrupt: schema_migrations has %d rows for version %d", n, SchemaVersion)
	}
	for _, idx := range requiredIndexes {
		var gotTable string
		err := c.db.QueryRowContext(ctx,
			`SELECT tbl_name FROM sqlite_master WHERE type='index' AND name=?`, idx.name).Scan(&gotTable)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("catalog: schema corrupt: required index %q is missing", idx.name)
		}
		if err != nil {
			return fmt.Errorf("catalog: verify schema index %q: %w", idx.name, err)
		}
		if gotTable != idx.table {
			return fmt.Errorf("catalog: schema corrupt: index %q belongs to %q, expected %q", idx.name, gotTable, idx.table)
		}
		rows, err := c.db.QueryContext(ctx, `PRAGMA index_info(`+quoteIdent(idx.name)+`)`)
		if err != nil {
			return fmt.Errorf("catalog: inspect index %q: %w", idx.name, err)
		}
		var cols []string
		for rows.Next() {
			var seqno, cid int
			var name string
			if err := rows.Scan(&seqno, &cid, &name); err != nil {
				_ = rows.Close()
				return fmt.Errorf("catalog: inspect index %q columns: %w", idx.name, err)
			}
			cols = append(cols, name)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("catalog: inspect index %q columns: %w", idx.name, err)
		}
		_ = rows.Close()
		if len(cols) != len(idx.columns) {
			return fmt.Errorf("catalog: schema corrupt: index %q has columns %v, expected %v", idx.name, cols, idx.columns)
		}
		for i := range cols {
			if cols[i] != idx.columns[i] {
				return fmt.Errorf("catalog: schema corrupt: index %q has columns %v, expected %v", idx.name, cols, idx.columns)
			}
		}
	}
	return nil
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// Integrity verifies SQLite structural integrity, foreign keys and the catalog
// schema contract. It returns an explicit error on any finding.
func (c *Catalog) Integrity() error {
	ctx := context.Background()
	var version int
	if err := c.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("catalog: integrity check cannot read schema version: %w", err)
	}
	if version != SchemaVersion {
		return fmt.Errorf("catalog: integrity check: unsupported schema version %d (supported: %d)", version, SchemaVersion)
	}
	if err := c.verifySchema(ctx); err != nil {
		return err
	}
	rows, err := c.db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("catalog: integrity_check failed: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return fmt.Errorf("catalog: read integrity_check: %w", err)
		}
		if result != "ok" {
			return fmt.Errorf("catalog: integrity check failed: %s", result)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("catalog: integrity_check: %w", err)
	}
	fkRows, err := c.db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("catalog: foreign_key_check failed: %w", err)
	}
	defer fkRows.Close()
	if fkRows.Next() {
		var table, parent string
		var rowid, fkid sql.NullInt64
		if err := fkRows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("catalog: foreign_key_check returned an inconsistency")
		}
		return fmt.Errorf("catalog: foreign key violation in table %s referencing %s", table, parent)
	}
	if err := fkRows.Err(); err != nil {
		return fmt.Errorf("catalog: foreign_key_check: %w", err)
	}
	return nil
}

// IntegrityCheck is an alias for Integrity.
func (c *Catalog) IntegrityCheck() error { return c.Integrity() }

// Prune deletes observations and health checks older than the configured
// retention window. It is explicit (never automatic) so callers control when
// rebuildable projection history is trimmed.
func (c *Catalog) Prune(ctx context.Context, now time.Time) (int64, error) {
	if c.readOnly {
		return 0, errors.New("catalog: prune not allowed on read-only catalog")
	}
	if now.IsZero() {
		now = c.now()
	}
	cutoff := formatTime(now.Add(-time.Duration(c.retentionDays) * 24 * time.Hour))
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("catalog: begin prune: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`DELETE FROM validation_observations WHERE observed_at < ?`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("catalog: prune validation_observations: %w", err)
	}
	n, _ := res.RowsAffected()
	res2, err := tx.ExecContext(ctx,
		`DELETE FROM health_checks WHERE checked_at < ?`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("catalog: prune health_checks: %w", err)
	}
	n2, _ := res2.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("catalog: commit prune: %w", err)
	}
	return n + n2, nil
}
