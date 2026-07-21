package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

// CollectibleResource is an Azure resource that is a target of an active/confirmed dependency.
type CollectibleResource struct {
	Resource model.CloudResource
	Metadata map[string]string
	Status   string // dependency status (active|confirmed)
}

func (s *SQLiteStore) GetResourceMetadata(resourceID string) (map[string]string, error) {
	var raw sql.NullString
	err := s.db.QueryRow(`SELECT metadata FROM resources WHERE id=?`, resourceID).Scan(&raw)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if raw.Valid && raw.String != "" {
		_ = json.Unmarshal([]byte(raw.String), &out)
	}
	return out, nil
}

// ListCollectibleResources returns resources linked by active or confirmed dependencies.
// Candidate-only resources are excluded.
func (s *SQLiteStore) ListCollectibleResources(tenantID string) ([]CollectibleResource, error) {
	rows, err := s.db.Query(`
SELECT DISTINCT r.id, r.tenant_id, r.provider, r.provider_id, r.type, r.name, r.active, r.first_seen_at, r.last_seen_at, r.metadata, d.status
FROM resources r
JOIN dependencies d ON d.target_id = r.id AND d.tenant_id = r.tenant_id
WHERE r.tenant_id=? AND r.active=1 AND d.active=1
  AND d.status IN (?, ?)
  AND d.target_type=?
ORDER BY r.name`, tenantID, model.DepStatusActive, model.DepStatusConfirmed, model.EntityResource)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	seen := map[string]struct{}{}
	var out []CollectibleResource
	for rows.Next() {
		var r model.CloudResource
		var active int
		var firstSeen, lastSeen string
		var metaRaw sql.NullString
		var status string
		if err := rows.Scan(
			&r.ID, &r.TenantID, &r.Provider, &r.ProviderID, &r.Type, &r.Name, &active, &firstSeen, &lastSeen, &metaRaw, &status,
		); err != nil {
			return nil, err
		}
		if _, ok := seen[r.ID]; ok {
			continue
		}
		seen[r.ID] = struct{}{}
		r.Active = active == 1
		r.FirstSeenAt = parseTime(firstSeen)
		r.LastSeenAt = parseTime(lastSeen)
		meta := map[string]string{}
		if metaRaw.Valid && metaRaw.String != "" {
			_ = json.Unmarshal([]byte(metaRaw.String), &meta)
		}
		out = append(out, CollectibleResource{Resource: r, Metadata: meta, Status: status})
	}
	return out, rows.Err()
}

func (s *SQLiteStore) UpsertMetricDefinitions(defs []model.MetricDefinition) error {
	for _, d := range defs {
		aggs, _ := json.Marshal(d.Aggregations)
		dims, _ := json.Marshal(d.Dimensions)
		hc := 0
		if d.HighCardinality {
			hc = 1
		}
		_, err := s.db.Exec(`
INSERT INTO metric_definitions(
  id, tenant_id, resource_id, resource_type, provider_metric_name, normalized_signal, unit,
  aggregations, dimensions, high_cardinality, collection_priority, fetched_at, expires_at
) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  unit=excluded.unit,
  aggregations=excluded.aggregations,
  dimensions=excluded.dimensions,
  high_cardinality=excluded.high_cardinality,
  collection_priority=excluded.collection_priority,
  fetched_at=excluded.fetched_at,
  expires_at=excluded.expires_at`,
			d.ID, d.TenantID, d.ResourceID, d.ResourceType, d.ProviderMetricName, d.NormalizedSignal, d.Unit,
			string(aggs), string(dims), hc, d.CollectionPriority, formatTime(d.FetchedAt), formatTime(d.ExpiresAt),
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) ListMetricDefinitions(resourceID string, now time.Time) ([]model.MetricDefinition, error) {
	rows, err := s.db.Query(`
SELECT id, tenant_id, resource_id, resource_type, provider_metric_name, normalized_signal, unit,
       aggregations, dimensions, high_cardinality, collection_priority, fetched_at, expires_at
FROM metric_definitions
WHERE resource_id=? AND expires_at > ?
ORDER BY collection_priority ASC, provider_metric_name ASC`, resourceID, formatTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMetricDefinitions(rows)
}

func (s *SQLiteStore) ListAllMetricDefinitions(resourceID string) ([]model.MetricDefinition, error) {
	rows, err := s.db.Query(`
SELECT id, tenant_id, resource_id, resource_type, provider_metric_name, normalized_signal, unit,
       aggregations, dimensions, high_cardinality, collection_priority, fetched_at, expires_at
FROM metric_definitions
WHERE resource_id=?
ORDER BY collection_priority ASC, provider_metric_name ASC`, resourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMetricDefinitions(rows)
}

func scanMetricDefinitions(rows *sql.Rows) ([]model.MetricDefinition, error) {
	var out []model.MetricDefinition
	for rows.Next() {
		var d model.MetricDefinition
		var aggs, dims string
		var hc int
		var fetched, expires string
		if err := rows.Scan(
			&d.ID, &d.TenantID, &d.ResourceID, &d.ResourceType, &d.ProviderMetricName, &d.NormalizedSignal, &d.Unit,
			&aggs, &dims, &hc, &d.CollectionPriority, &fetched, &expires,
		); err != nil {
			return nil, err
		}
		d.HighCardinality = hc == 1
		d.FetchedAt = parseTime(fetched)
		d.ExpiresAt = parseTime(expires)
		_ = json.Unmarshal([]byte(aggs), &d.Aggregations)
		_ = json.Unmarshal([]byte(dims), &d.Dimensions)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) UpsertMetricSample(sample model.MetricSample) error {
	dims, _ := json.Marshal(sample.Dimensions)
	_, err := s.db.Exec(`
INSERT INTO metric_samples(id, tenant_id, resource_id, metric_name, aggregation, value, unit, dimensions, timestamp, collected_at)
VALUES(?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  value=excluded.value,
  collected_at=excluded.collected_at`,
		sample.ID, sample.TenantID, sample.ResourceID, sample.MetricName, sample.Aggregation, sample.Value, sample.Unit,
		string(dims), formatTime(sample.Timestamp), formatTime(sample.CollectedAt),
	)
	return err
}

func (s *SQLiteStore) ListLatestMetricSamples(resourceID string) ([]model.MetricSample, error) {
	rows, err := s.db.Query(`
SELECT id, tenant_id, resource_id, metric_name, aggregation, value, unit, dimensions, timestamp, collected_at
FROM metric_samples
WHERE resource_id=?
  AND collected_at = (
    SELECT MAX(collected_at) FROM metric_samples s2
    WHERE s2.resource_id = metric_samples.resource_id
      AND s2.metric_name = metric_samples.metric_name
      AND s2.aggregation = metric_samples.aggregation
  )
ORDER BY metric_name, aggregation`, resourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now().UTC()
	var out []model.MetricSample
	for rows.Next() {
		var samp model.MetricSample
		var dims string
		var ts, collected string
		if err := rows.Scan(
			&samp.ID, &samp.TenantID, &samp.ResourceID, &samp.MetricName, &samp.Aggregation, &samp.Value, &samp.Unit, &dims,
			&ts, &collected,
		); err != nil {
			return nil, err
		}
		samp.Timestamp = parseTime(ts)
		samp.CollectedAt = parseTime(collected)
		age := now.Sub(samp.CollectedAt).Seconds()
		if age < 0 {
			age = 0
		}
		samp.AgeSeconds = age
		if dims != "" {
			_ = json.Unmarshal([]byte(dims), &samp.Dimensions)
		}
		out = append(out, samp)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) UpsertResourceTelemetry(t model.ResourceTelemetry) error {
	_, err := s.db.Exec(`
INSERT INTO resource_telemetry(resource_id, tenant_id, status, last_collected_at, last_error, updated_at)
VALUES(?,?,?,?,?,?)
ON CONFLICT(resource_id) DO UPDATE SET
  status=excluded.status,
  last_collected_at=COALESCE(excluded.last_collected_at, resource_telemetry.last_collected_at),
  last_error=excluded.last_error,
  updated_at=excluded.updated_at`,
		t.ResourceID, t.TenantID, t.Status, nullTime(t.LastCollectedAt), t.LastError, formatTime(t.UpdatedAt),
	)
	return err
}

func (s *SQLiteStore) GetResourceTelemetry(resourceID string) (model.ResourceTelemetry, error) {
	var t model.ResourceTelemetry
	var lastCollected, updated sql.NullString
	var lastError sql.NullString
	err := s.db.QueryRow(`
SELECT resource_id, tenant_id, status, last_collected_at, last_error, updated_at
FROM resource_telemetry WHERE resource_id=?`, resourceID).Scan(
		&t.ResourceID, &t.TenantID, &t.Status, &lastCollected, &lastError, &updated,
	)
	if err != nil {
		return model.ResourceTelemetry{}, err
	}
	if lastCollected.Valid {
		t.LastCollectedAt = parseTime(lastCollected.String)
	}
	if lastError.Valid {
		t.LastError = lastError.String
	}
	t.UpdatedAt = parseTime(updated.String)
	return t, nil
}

func (s *SQLiteStore) ReplaceCapacityLimits(tenantID, resourceID string, limits []model.CapacityLimit, now time.Time) error {
	existing, err := s.ListCapacityLimits(resourceID, true)
	if err != nil {
		return err
	}
	for _, prev := range existing {
		_, _ = s.db.Exec(`
INSERT INTO capacity_limit_history(limit_id, tenant_id, resource_id, name, value, unit, kind, source, recorded_at)
VALUES(?,?,?,?,?,?,?,?,?)`,
			prev.ID, prev.TenantID, prev.ResourceID, prev.Name, prev.Value, prev.Unit, prev.Kind, prev.Source, formatTime(now),
		)
	}
	_, err = s.db.Exec(`UPDATE capacity_limits SET active=0 WHERE tenant_id=? AND resource_id=?`, tenantID, resourceID)
	if err != nil {
		return err
	}
	for _, lim := range limits {
		active := 0
		if lim.Active {
			active = 1
		}
		_, err := s.db.Exec(`
INSERT INTO capacity_limits(id, tenant_id, resource_id, name, value, unit, kind, source, effective_at, last_verified_at, confidence, active)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  value=excluded.value,
  unit=excluded.unit,
  kind=excluded.kind,
  source=excluded.source,
  effective_at=excluded.effective_at,
  last_verified_at=excluded.last_verified_at,
  confidence=excluded.confidence,
  active=excluded.active`,
			lim.ID, lim.TenantID, lim.ResourceID, lim.Name, lim.Value, lim.Unit, lim.Kind, lim.Source,
			formatTime(lim.EffectiveAt), formatTime(lim.LastVerifiedAt), lim.Confidence, active,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) ListCapacityLimits(resourceID string, activeOnly bool) ([]model.CapacityLimit, error) {
	query := `
SELECT id, tenant_id, resource_id, name, value, unit, kind, source, effective_at, last_verified_at, confidence, active
FROM capacity_limits WHERE resource_id=?`
	if activeOnly {
		query += ` AND active=1`
	}
	rows, err := s.db.Query(query, resourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.CapacityLimit
	for rows.Next() {
		var lim model.CapacityLimit
		var active int
		var effective, verified string
		if err := rows.Scan(
			&lim.ID, &lim.TenantID, &lim.ResourceID, &lim.Name, &lim.Value, &lim.Unit, &lim.Kind, &lim.Source,
			&effective, &verified, &lim.Confidence, &active,
		); err != nil {
			return nil, err
		}
		lim.Active = active == 1
		lim.EffectiveAt = parseTime(effective)
		lim.LastVerifiedAt = parseTime(verified)
		out = append(out, lim)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) UpsertQuota(q model.Quota) error {
	resetAt := ""
	if q.ResetAt != nil {
		resetAt = formatTime(*q.ResetAt)
	}
	_, err := s.db.Exec(`
INSERT INTO quotas(id, tenant_id, scope, name, usage, quota_limit, unit, utilization, remaining, status, reset_at, reason, last_seen_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  usage=excluded.usage,
  quota_limit=excluded.quota_limit,
  unit=excluded.unit,
  utilization=excluded.utilization,
  remaining=excluded.remaining,
  status=excluded.status,
  reset_at=excluded.reset_at,
  reason=excluded.reason,
  last_seen_at=excluded.last_seen_at`,
		q.ID, q.TenantID, q.Scope, q.Name, q.Usage, q.Limit, q.Unit, q.Utilization, q.Remaining, q.Status,
		nullIfEmpty(resetAt), q.Reason, formatTime(q.LastSeenAt),
	)
	return err
}

func (s *SQLiteStore) ListQuotas(tenantID string) ([]model.Quota, error) {
	rows, err := s.db.Query(`
SELECT id, tenant_id, scope, name, usage, quota_limit, unit, utilization, remaining, status, reset_at, reason, last_seen_at
FROM quotas WHERE tenant_id=? ORDER BY name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Quota
	for rows.Next() {
		var q model.Quota
		var resetAt sql.NullString
		var lastSeen string
		if err := rows.Scan(
			&q.ID, &q.TenantID, &q.Scope, &q.Name, &q.Usage, &q.Limit, &q.Unit, &q.Utilization, &q.Remaining,
			&q.Status, &resetAt, &q.Reason, &lastSeen,
		); err != nil {
			return nil, err
		}
		q.LastSeenAt = parseTime(lastSeen)
		if resetAt.Valid && resetAt.String != "" {
			t := parseTime(resetAt.String)
			q.ResetAt = &t
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return formatTime(t)
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *SQLiteStore) CountMetricDefinitions(resourceID string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM metric_definitions WHERE resource_id=?`, resourceID).Scan(&n)
	return n, err
}
