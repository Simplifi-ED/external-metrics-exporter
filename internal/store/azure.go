package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

func (s *SQLiteStore) UpsertCloudResource(r model.CloudResource, metadata map[string]string, now time.Time) error {
	active := 0
	if r.Active {
		active = 1
	}
	metaJSON, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	var prevType, prevName, prevMeta string
	_ = s.db.QueryRow(`SELECT type, name, metadata FROM resources WHERE id=?`, r.ID).Scan(&prevType, &prevName, &prevMeta)

	_, err = s.db.Exec(`
INSERT INTO resources(id, tenant_id, provider, provider_id, type, name, metadata, active, first_seen_at, last_seen_at, deleted_at, inaccessible)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, 0)
ON CONFLICT(id) DO UPDATE SET
  type=excluded.type,
  name=excluded.name,
  metadata=excluded.metadata,
  active=1,
  inaccessible=0,
  deleted_at=NULL,
  last_seen_at=excluded.last_seen_at`,
		r.ID, r.TenantID, r.Provider, r.ProviderID, r.Type, r.Name, string(metaJSON), active,
		formatTime(r.FirstSeenAt), formatTime(r.LastSeenAt),
	)
	if err != nil {
		return err
	}

	if prevType != "" && (prevType != r.Type || prevName != r.Name || prevMeta != string(metaJSON)) {
		_, _ = s.db.Exec(`
INSERT INTO resource_history(resource_id, tenant_id, type, name, metadata, recorded_at)
VALUES(?, ?, ?, ?, ?, ?)`,
			r.ID, r.TenantID, prevType, prevName, prevMeta, formatTime(now),
		)
	}
	return nil
}

func (s *SQLiteStore) DeactivateMissingResources(tenantID, provider string, seenIDs []string, now time.Time) (int, error) {
	if len(seenIDs) == 0 {
		res, err := s.db.Exec(`
UPDATE resources SET active=0, deleted_at=?, last_seen_at=?
WHERE tenant_id=? AND provider=? AND active=1 AND inaccessible=0`,
			formatTime(now), formatTime(now), tenantID, provider,
		)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return int(n), nil
	}
	placeholders := make([]string, len(seenIDs))
	args := make([]any, 0, len(seenIDs)+4)
	args = append(args, formatTime(now), formatTime(now), tenantID, provider)
	for i, id := range seenIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	query := fmt.Sprintf(`
UPDATE resources SET active=0, deleted_at=?, last_seen_at=?
WHERE tenant_id=? AND provider=? AND active=1 AND inaccessible=0 AND id NOT IN (%s)`, join(placeholders))
	res, err := s.db.Exec(query, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *SQLiteStore) MarkResourceInaccessible(tenantID, providerID string, now time.Time) error {
	_, err := s.db.Exec(`
UPDATE resources SET inaccessible=1, last_seen_at=?
WHERE tenant_id=? AND provider_id=?`, formatTime(now), tenantID, providerID)
	return err
}

func (s *SQLiteStore) RecordScopeError(tenantID, provider, scope, code, message string, now time.Time) error {
	_, err := s.db.Exec(`
INSERT INTO scope_errors(tenant_id, provider, scope, code, message, recorded_at)
VALUES(?, ?, ?, ?, ?, ?)`,
		tenantID, provider, scope, code, message, formatTime(now),
	)
	return err
}

func (s *SQLiteStore) ListScopeErrors(tenantID string) ([]map[string]string, error) {
	rows, err := s.db.Query(`
SELECT provider, scope, code, message, recorded_at
FROM scope_errors WHERE tenant_id=?
ORDER BY recorded_at DESC LIMIT 100`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]string
	for rows.Next() {
		var provider, scope, code, message, recorded string
		if err := rows.Scan(&provider, &scope, &code, &message, &recorded); err != nil {
			return nil, err
		}
		out = append(out, map[string]string{
			"provider": provider, "scope": scope, "code": code, "message": message, "recordedAt": recorded,
		})
	}
	return out, rows.Err()
}

func (s *SQLiteStore) UpsertRelation(rel model.Relation) error {
	active := 0
	if rel.Active {
		active = 1
	}
	attrs, _ := json.Marshal(rel.Attributes)
	_, err := s.db.Exec(`
INSERT INTO relations(id, tenant_id, source_id, target_id, type, attributes, active, first_seen_at, last_seen_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  attributes=excluded.attributes,
  active=excluded.active,
  last_seen_at=excluded.last_seen_at`,
		rel.ID, rel.TenantID, rel.SourceID, rel.TargetID, rel.Type, string(attrs), active,
		formatTime(rel.FirstSeenAt), formatTime(rel.LastSeenAt),
	)
	return err
}

func (s *SQLiteStore) ListRelationsByType(tenantID, relationType string) ([]model.Relation, error) {
	rows, err := s.db.Query(`
SELECT id, tenant_id, source_id, target_id, type, attributes, active, first_seen_at, last_seen_at
FROM relations WHERE tenant_id=? AND type=? AND active=1`, tenantID, relationType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Relation
	for rows.Next() {
		var rel model.Relation
		var active int
		var attrs, firstSeen, lastSeen string
		if err := rows.Scan(&rel.ID, &rel.TenantID, &rel.SourceID, &rel.TargetID, &rel.Type, &attrs, &active, &firstSeen, &lastSeen); err != nil {
			return nil, err
		}
		rel.Active = active == 1
		rel.FirstSeenAt = parseTime(firstSeen)
		rel.LastSeenAt = parseTime(lastSeen)
		if attrs != "" {
			_ = json.Unmarshal([]byte(attrs), &rel.Attributes)
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) ListUnresolvedEndpointIPs(tenantID string) ([]string, error) {
	rows, err := s.db.Query(`
SELECT DISTINCT ei.ip_address
FROM endpoint_ips ei
JOIN endpoints e ON e.id = ei.endpoint_id
WHERE e.tenant_id=? AND ei.active=1
  AND NOT EXISTS (
    SELECT 1 FROM endpoint_ip_resolutions r
    WHERE r.tenant_id=? AND r.ip_address=ei.ip_address AND r.active=1
  )`, tenantID, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}
		out = append(out, ip)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) MarkEndpointIPResolved(tenantID, ip, resourceID string, now time.Time) error {
	_, err := s.db.Exec(`
INSERT INTO endpoint_ip_resolutions(tenant_id, ip_address, resource_id, active, first_seen_at, last_seen_at)
VALUES(?, ?, ?, 1, ?, ?)
ON CONFLICT(tenant_id, ip_address) DO UPDATE SET
  resource_id=excluded.resource_id,
  active=1,
  last_seen_at=excluded.last_seen_at`,
		tenantID, ip, resourceID, formatTime(now), formatTime(now),
	)
	return err
}

func (s *SQLiteStore) ListEndpointIDsByIP(tenantID, ip string) ([]string, error) {
	rows, err := s.db.Query(`
SELECT e.id
FROM endpoints e
JOIN endpoint_ips ei ON ei.endpoint_id=e.id
WHERE e.tenant_id=? AND ei.ip_address=? AND e.active=1 AND ei.active=1`, tenantID, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) ListWorkloadIDsForEndpoint(endpointID string) ([]string, error) {
	rows, err := s.db.Query(`
SELECT DISTINCT source_id FROM dependencies
WHERE target_id=? AND source_type=? AND target_type=? AND active=1`,
		endpointID, model.EntityWorkload, model.EntityEndpoint)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) GetResource(id string) (model.CloudResource, error) {
	return s.getResource(id)
}

func (s *SQLiteStore) GetResourceByProviderID(tenantID, providerID string) (model.CloudResource, error) {
	var r model.CloudResource
	var active int
	var firstSeen, lastSeen string
	var deletedAt sql.NullString
	err := s.db.QueryRow(`
SELECT id, tenant_id, provider, provider_id, type, name, active, first_seen_at, last_seen_at, deleted_at
FROM resources WHERE tenant_id=? AND lower(provider_id)=lower(?)`, tenantID, providerID).Scan(
		&r.ID, &r.TenantID, &r.Provider, &r.ProviderID, &r.Type, &r.Name, &active, &firstSeen, &lastSeen, &deletedAt,
	)
	if err != nil {
		return model.CloudResource{}, err
	}
	r.Active = active == 1
	r.FirstSeenAt = parseTime(firstSeen)
	r.LastSeenAt = parseTime(lastSeen)
	return r, nil
}

func (s *SQLiteStore) ListActiveResources(tenantID string) ([]model.CloudResource, error) {
	rows, err := s.db.Query(`
SELECT id, tenant_id, provider, provider_id, type, name, active, first_seen_at, last_seen_at
FROM resources WHERE tenant_id=? AND active=1 ORDER BY name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.CloudResource
	for rows.Next() {
		var r model.CloudResource
		var active int
		var firstSeen, lastSeen string
		if err := rows.Scan(&r.ID, &r.TenantID, &r.Provider, &r.ProviderID, &r.Type, &r.Name, &active, &firstSeen, &lastSeen); err != nil {
			return nil, err
		}
		r.Active = active == 1
		r.FirstSeenAt = parseTime(firstSeen)
		r.LastSeenAt = parseTime(lastSeen)
		out = append(out, r)
	}
	return out, rows.Err()
}
