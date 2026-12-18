package catalog

// schemaV1 is the complete transactional migration for SchemaVersion 1.
// Every statement is idempotent under CREATE ... IF NOT EXISTS so an interrupted
// migration rollback leaves no partial schema and a retry starts clean.
const schemaV1 = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	applied_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS channels (
	channel_id TEXT PRIMARY KEY,
	fingerprint TEXT NOT NULL DEFAULT '',
	channel_key TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	tvg_id TEXT NOT NULL DEFAULT '',
	group_title TEXT NOT NULL DEFAULT '',
	logo TEXT NOT NULL DEFAULT '',
	redacted_url TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT '',
	max_level TEXT NOT NULL DEFAULT '',
	first_seen TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_channels_tvg_id ON channels(tvg_id);
CREATE INDEX IF NOT EXISTS idx_channels_state ON channels(state);
CREATE INDEX IF NOT EXISTS idx_channels_fingerprint ON channels(fingerprint);

CREATE TABLE IF NOT EXISTS channel_variants (
	variant_id TEXT PRIMARY KEY,
	channel_id TEXT NOT NULL,
	other_channel_id TEXT NOT NULL,
	tvg_id TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL,
	created_at TEXT NOT NULL,
	UNIQUE(channel_id, other_channel_id, reason)
);

CREATE TABLE IF NOT EXISTS channel_endpoints (
	endpoint_id TEXT PRIMARY KEY,
	channel_id TEXT NOT NULL,
	url TEXT NOT NULL DEFAULT '',
	url_fingerprint TEXT NOT NULL,
	redacted_url TEXT NOT NULL,
	headers_hash TEXT NOT NULL DEFAULT '',
	format TEXT NOT NULL DEFAULT '',
	source_id TEXT NOT NULL DEFAULT '',
	provenance_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(channel_id, url_fingerprint, headers_hash),
	FOREIGN KEY(channel_id) REFERENCES channels(channel_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_channel_endpoints_url_fingerprint ON channel_endpoints(url_fingerprint);

CREATE TABLE IF NOT EXISTS validation_observations (
	obs_id TEXT PRIMARY KEY,
	channel_id TEXT NOT NULL,
	run_id TEXT NOT NULL,
	event_index INTEGER NOT NULL,
	seq INTEGER NOT NULL DEFAULT 0,
	observed_at TEXT NOT NULL,
	state TEXT NOT NULL,
	level TEXT NOT NULL DEFAULT '',
	max_level TEXT NOT NULL DEFAULT '',
	attempts INTEGER NOT NULL DEFAULT 0,
	warning_count INTEGER NOT NULL DEFAULT 0,
	error_code TEXT NOT NULL DEFAULT '',
	url_fingerprint TEXT NOT NULL DEFAULT '',
	redacted_url TEXT NOT NULL DEFAULT '',
	evidence_json TEXT NOT NULL DEFAULT '[]',
	warnings_json TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	UNIQUE(run_id, event_index),
	FOREIGN KEY(channel_id) REFERENCES channels(channel_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_validation_observations_state_observed
	ON validation_observations(state, observed_at);
CREATE INDEX IF NOT EXISTS idx_validation_observations_channel_observed
	ON validation_observations(channel_id, observed_at);
CREATE INDEX IF NOT EXISTS idx_validation_observations_url_fingerprint
	ON validation_observations(url_fingerprint);

CREATE TABLE IF NOT EXISTS provenance_records (
	provenance_id TEXT PRIMARY KEY,
	run_id TEXT NOT NULL DEFAULT '',
	subject_kind TEXT NOT NULL,
	subject_id TEXT NOT NULL,
	provider_id TEXT NOT NULL DEFAULT '',
	query_id TEXT NOT NULL DEFAULT '',
	parent_id TEXT,
	depth INTEGER NOT NULL DEFAULT 0,
	redacted_url TEXT NOT NULL DEFAULT '',
	url_fingerprint TEXT NOT NULL DEFAULT '',
	raw_fingerprint TEXT NOT NULL DEFAULT '',
	discovered_at TEXT NOT NULL DEFAULT '',
	last_seen_at TEXT NOT NULL DEFAULT '',
	verdict TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	evidence_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_provenance_records_subject
	ON provenance_records(subject_kind, subject_id);

CREATE TABLE IF NOT EXISTS provenance_edges (
	parent_id TEXT NOT NULL,
	child_fingerprint TEXT NOT NULL,
	extraction_rule TEXT NOT NULL,
	child_redacted_url TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	PRIMARY KEY(parent_id, child_fingerprint, extraction_rule)
);

CREATE TABLE IF NOT EXISTS discovery_runs (
	run_id TEXT PRIMARY KEY,
	created_at TEXT NOT NULL DEFAULT '',
	retry_seed INTEGER NOT NULL DEFAULT 0,
	config_digest TEXT NOT NULL DEFAULT '',
	config_json TEXT NOT NULL DEFAULT '{}',
	report_version INTEGER NOT NULL DEFAULT 0,
	report_json TEXT NOT NULL DEFAULT '',
	totals_json TEXT NOT NULL DEFAULT '{}',
	imported_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS journal_runs (
	run_id TEXT PRIMARY KEY,
	version TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL DEFAULT '',
	partial INTEGER NOT NULL DEFAULT 0,
	verdict_count INTEGER NOT NULL DEFAULT 0,
	run_json TEXT NOT NULL DEFAULT '{}',
	summary_json TEXT NOT NULL DEFAULT '{}',
	imported_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS journal_state_entries (
	run_id TEXT NOT NULL,
	seq INTEGER NOT NULL,
	fingerprint TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL,
	imported_at TEXT NOT NULL,
	PRIMARY KEY(run_id, seq)
);

CREATE TABLE IF NOT EXISTS crawl_tasks (
	task_id TEXT PRIMARY KEY,
	run_id TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL,
	depth INTEGER NOT NULL DEFAULT 0,
	attempts INTEGER NOT NULL DEFAULT 0,
	reason TEXT NOT NULL DEFAULT '',
	fingerprint TEXT NOT NULL DEFAULT '',
	redacted_url TEXT NOT NULL DEFAULT '',
	last_seq INTEGER NOT NULL DEFAULT 0,
	run_ts TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS health_checks (
	check_id TEXT PRIMARY KEY,
	channel_id TEXT NOT NULL,
	checked_at TEXT NOT NULL,
	health_state TEXT NOT NULL,
	validation_state TEXT NOT NULL DEFAULT '',
	latency_ms INTEGER NOT NULL DEFAULT 0,
	advance_ok INTEGER NOT NULL DEFAULT 0,
	evidence_summary TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_health_checks_channel_checked
	ON health_checks(channel_id, checked_at);

CREATE TABLE IF NOT EXISTS epg_channels (
	epg_channel_id TEXT PRIMARY KEY,
	display_name TEXT NOT NULL DEFAULT '',
	icon TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS epg_programmes (
	programme_id TEXT PRIMARY KEY,
	epg_channel_id TEXT NOT NULL,
	start_at TEXT NOT NULL,
	stop_at TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(epg_channel_id, start_at, stop_at)
);
CREATE INDEX IF NOT EXISTS idx_epg_programmes_channel_start
	ON epg_programmes(epg_channel_id, start_at);

CREATE TABLE IF NOT EXISTS epg_matches (
	channel_id TEXT NOT NULL,
	epg_channel_id TEXT NOT NULL,
	method TEXT NOT NULL DEFAULT '',
	confidence REAL NOT NULL DEFAULT 0,
	matched_at TEXT NOT NULL,
	PRIMARY KEY(channel_id, epg_channel_id)
);

CREATE TABLE IF NOT EXISTS export_manifests (
	export_id TEXT PRIMARY KEY,
	created_at TEXT NOT NULL,
	policy TEXT NOT NULL DEFAULT '',
	filters_json TEXT NOT NULL DEFAULT '{}',
	output_path TEXT NOT NULL DEFAULT '',
	entries_json TEXT NOT NULL DEFAULT '[]'
);
`

// schemaV2 adds bounded metadata to endpoints so a live projection can
// reproduce #EXTINF attributes and safe directives in catalog exports.
// Transport directives (which may carry credentials) are deliberately not
// persisted; see D-A4/D6.
const schemaV2 = `
ALTER TABLE channel_endpoints ADD COLUMN headers_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE channel_endpoints ADD COLUMN directives_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE channel_endpoints ADD COLUMN attrs_json TEXT NOT NULL DEFAULT '[]';
`

// requiredTables is checked on open for an existing SchemaVersion 1 database:
// a version marker without its tables means corruption, never an empty catalog.
var requiredTables = []string{
	"schema_migrations",
	"channels",
	"channel_variants",
	"channel_endpoints",
	"validation_observations",
	"provenance_records",
	"provenance_edges",
	"discovery_runs",
	"journal_runs",
	"journal_state_entries",
	"crawl_tasks",
	"health_checks",
	"epg_channels",
	"epg_programmes",
	"epg_matches",
	"export_manifests",
}

// indexedColumns documents the contract-required indexes and is verified by
// tests via PRAGMA index_list/index_info.
var requiredIndexes = []struct {
	name    string
	table   string
	columns []string
}{
	{"idx_validation_observations_state_observed", "validation_observations", []string{"state", "observed_at"}},
	{"idx_validation_observations_channel_observed", "validation_observations", []string{"channel_id", "observed_at"}},
	{"idx_validation_observations_url_fingerprint", "validation_observations", []string{"url_fingerprint"}},
	{"idx_channel_endpoints_url_fingerprint", "channel_endpoints", []string{"url_fingerprint"}},
	{"idx_channels_tvg_id", "channels", []string{"tvg_id"}},
}
