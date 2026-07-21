package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type SQLiteStore struct {
	db *sql.DB
}

func Open(path string) (*SQLiteStore, error) {
	if path == "" {
		return nil, fmt.Errorf("store path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create store directory: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Serialize writers: SQLite does not like concurrent write transactions from many jobs.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA synchronous=NORMAL;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite pragmas: %w", err)
	}
	s := &SQLiteStore{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) Ping() error {
	return s.db.Ping()
}

func (s *SQLiteStore) SetState(key, value string) error {
	if key == "" {
		return fmt.Errorf("state key is required")
	}
	_, err := s.db.Exec(
		`INSERT INTO service_state(key, value, updated_at) VALUES(?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		key, value, time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("set state: %w", err)
	}
	return nil
}

func (s *SQLiteStore) GetState(key string) (string, error) {
	if key == "" {
		return "", fmt.Errorf("state key is required")
	}
	var value string
	err := s.db.QueryRow(`SELECT value FROM service_state WHERE key = ?`, key).Scan(&value)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}
		return "", fmt.Errorf("get state: %w", err)
	}
	return value, nil
}

func (s *SQLiteStore) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS service_state (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS clusters (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	name TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS workloads (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	cluster_id TEXT NOT NULL,
	namespace TEXT NOT NULL,
	name TEXT NOT NULL,
	kind TEXT NOT NULL,
	uid TEXT,
	criticality INTEGER NOT NULL DEFAULT 0,
	active INTEGER NOT NULL DEFAULT 1,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL,
	deleted_at TEXT
);
CREATE TABLE IF NOT EXISTS pods (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	cluster_id TEXT NOT NULL,
	namespace TEXT NOT NULL,
	name TEXT NOT NULL,
	uid TEXT NOT NULL,
	workload_id TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS endpoints (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	hostname TEXT NOT NULL DEFAULT '',
	ip_address TEXT NOT NULL DEFAULT '',
	port INTEGER NOT NULL DEFAULT 0,
	protocol TEXT,
	provider TEXT,
	type TEXT,
	active INTEGER NOT NULL DEFAULT 1,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS endpoint_ips (
	endpoint_id TEXT NOT NULL,
	ip_address TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL,
	PRIMARY KEY (endpoint_id, ip_address)
);
CREATE TABLE IF NOT EXISTS resources (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	provider_id TEXT NOT NULL,
	type TEXT NOT NULL,
	name TEXT NOT NULL,
	metadata TEXT,
	active INTEGER NOT NULL DEFAULT 1,
	inaccessible INTEGER NOT NULL DEFAULT 0,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL,
	deleted_at TEXT
);
CREATE TABLE IF NOT EXISTS resource_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	resource_id TEXT NOT NULL,
	tenant_id TEXT NOT NULL,
	type TEXT,
	name TEXT,
	metadata TEXT,
	recorded_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS relations (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	source_id TEXT NOT NULL,
	target_id TEXT NOT NULL,
	type TEXT NOT NULL,
	attributes TEXT,
	active INTEGER NOT NULL DEFAULT 1,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS scope_errors (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	tenant_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	scope TEXT NOT NULL,
	code TEXT,
	message TEXT NOT NULL,
	recorded_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS endpoint_ip_resolutions (
	tenant_id TEXT NOT NULL,
	ip_address TEXT NOT NULL,
	resource_id TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL,
	PRIMARY KEY (tenant_id, ip_address)
);
CREATE TABLE IF NOT EXISTS dependencies (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	source_id TEXT NOT NULL,
	target_id TEXT NOT NULL,
	source_type TEXT NOT NULL,
	target_type TEXT NOT NULL,
	status TEXT NOT NULL,
	confidence REAL NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS evidence (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	type TEXT NOT NULL,
	source TEXT NOT NULL,
	subject_id TEXT NOT NULL,
	object_id TEXT NOT NULL,
	attributes TEXT,
	confidence REAL NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS secret_refs (
	tenant_id TEXT NOT NULL,
	workload_id TEXT NOT NULL,
	namespace TEXT NOT NULL,
	secret_name TEXT NOT NULL,
	key_name TEXT NOT NULL,
	PRIMARY KEY (tenant_id, workload_id, namespace, secret_name, key_name)
);
CREATE TABLE IF NOT EXISTS workload_identities (
	workload_id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	namespace TEXT NOT NULL,
	service_account TEXT NOT NULL,
	client_id TEXT,
	managed_identity_id TEXT,
	principal_id TEXT,
	status TEXT NOT NULL,
	attributes TEXT,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_workloads_tenant ON workloads(tenant_id);
CREATE INDEX IF NOT EXISTS idx_dependencies_source ON dependencies(source_id);
CREATE INDEX IF NOT EXISTS idx_dependencies_tenant ON dependencies(tenant_id);
CREATE INDEX IF NOT EXISTS idx_pods_workload ON pods(workload_id);
CREATE INDEX IF NOT EXISTS idx_pods_lookup ON pods(cluster_id, namespace, name);
CREATE INDEX IF NOT EXISTS idx_endpoint_ips_ip ON endpoint_ips(ip_address);
CREATE INDEX IF NOT EXISTS idx_evidence_type ON evidence(tenant_id, type, active);
CREATE INDEX IF NOT EXISTS idx_workload_identities_tenant ON workload_identities(tenant_id);
CREATE TABLE IF NOT EXISTS metric_definitions (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	resource_id TEXT NOT NULL,
	resource_type TEXT NOT NULL,
	provider_metric_name TEXT NOT NULL,
	normalized_signal TEXT,
	unit TEXT,
	aggregations TEXT,
	dimensions TEXT,
	high_cardinality INTEGER NOT NULL DEFAULT 0,
	collection_priority INTEGER NOT NULL DEFAULT 100,
	fetched_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS metric_samples (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	resource_id TEXT NOT NULL,
	metric_name TEXT NOT NULL,
	aggregation TEXT NOT NULL,
	value REAL NOT NULL,
	unit TEXT,
	dimensions TEXT,
	timestamp TEXT NOT NULL,
	collected_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS resource_telemetry (
	resource_id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	status TEXT NOT NULL,
	last_collected_at TEXT,
	last_error TEXT,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS capacity_limits (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	resource_id TEXT NOT NULL,
	name TEXT NOT NULL,
	value REAL NOT NULL,
	unit TEXT NOT NULL,
	kind TEXT NOT NULL,
	source TEXT NOT NULL,
	effective_at TEXT NOT NULL,
	last_verified_at TEXT NOT NULL,
	confidence REAL NOT NULL,
	active INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS capacity_limit_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	limit_id TEXT NOT NULL,
	tenant_id TEXT NOT NULL,
	resource_id TEXT NOT NULL,
	name TEXT NOT NULL,
	value REAL NOT NULL,
	unit TEXT NOT NULL,
	kind TEXT NOT NULL,
	source TEXT NOT NULL,
	recorded_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS quotas (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	scope TEXT NOT NULL,
	name TEXT NOT NULL,
	usage REAL NOT NULL,
	quota_limit REAL NOT NULL,
	unit TEXT,
	utilization REAL NOT NULL,
	remaining REAL NOT NULL,
	status TEXT NOT NULL,
	reset_at TEXT,
	reason TEXT,
	last_seen_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_metric_definitions_resource ON metric_definitions(resource_id);
CREATE INDEX IF NOT EXISTS idx_metric_samples_resource ON metric_samples(resource_id, collected_at);
CREATE INDEX IF NOT EXISTS idx_capacity_limits_resource ON capacity_limits(resource_id, active);
CREATE INDEX IF NOT EXISTS idx_quotas_tenant ON quotas(tenant_id);
CREATE TABLE IF NOT EXISTS normalized_signals (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	resource_id TEXT NOT NULL,
	short_resource_id TEXT NOT NULL,
	workload_id TEXT NOT NULL DEFAULT '',
	signal TEXT NOT NULL,
	value REAL NOT NULL,
	unit TEXT,
	status TEXT NOT NULL,
	reason TEXT,
	source_metric TEXT,
	labels TEXT,
	priority INTEGER NOT NULL DEFAULT 100,
	source_time TEXT NOT NULL,
	processed_time TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_normalized_signals_tenant ON normalized_signals(tenant_id);
CREATE INDEX IF NOT EXISTS idx_normalized_signals_resource ON normalized_signals(resource_id);
CREATE TABLE IF NOT EXISTS health_states (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	subject_id TEXT NOT NULL,
	subject_type TEXT NOT NULL,
	status TEXT NOT NULL,
	reasons TEXT,
	freshness TEXT,
	evaluated_at TEXT NOT NULL,
	profile TEXT
);
CREATE TABLE IF NOT EXISTS observer_events (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	type TEXT NOT NULL,
	subject_id TEXT NOT NULL,
	payload TEXT,
	created_at TEXT NOT NULL,
	dedup_key TEXT NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	published INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_health_states_tenant ON health_states(tenant_id);
CREATE INDEX IF NOT EXISTS idx_observer_events_tenant ON observer_events(tenant_id, published);
CREATE TABLE IF NOT EXISTS provider_accounts (
	id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	name TEXT,
	endpoint_id TEXT,
	attrs TEXT,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_provider_accounts_tenant ON provider_accounts(tenant_id);`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	// Best-effort upgrade for DBs created before ip_address existed.
	_, _ = s.db.Exec(`ALTER TABLE endpoints ADD COLUMN ip_address TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE resources ADD COLUMN metadata TEXT`)
	_, _ = s.db.Exec(`ALTER TABLE resources ADD COLUMN inaccessible INTEGER NOT NULL DEFAULT 0`)
	_, _ = s.db.Exec(`ALTER TABLE resources ADD COLUMN deleted_at TEXT`)
	_, _ = s.db.Exec(`ALTER TABLE workloads ADD COLUMN criticality INTEGER NOT NULL DEFAULT 0`)
	return nil
}
