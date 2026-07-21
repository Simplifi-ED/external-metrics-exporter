package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

func (s *SQLiteStore) FindPod(clusterID, namespace, name string) (model.Pod, error) {
	var p model.Pod
	var active int
	var firstSeen, lastSeen string
	err := s.db.QueryRow(`
SELECT id, tenant_id, cluster_id, namespace, name, uid, workload_id, active, first_seen_at, last_seen_at
FROM pods
WHERE cluster_id=? AND namespace=? AND name=? AND active=1
ORDER BY last_seen_at DESC
LIMIT 1`, clusterID, namespace, name).Scan(
		&p.ID, &p.TenantID, &p.ClusterID, &p.Namespace, &p.Name, &p.UID, &p.WorkloadID, &active,
		&firstSeen, &lastSeen,
	)
	if err != nil {
		return model.Pod{}, err
	}
	p.Active = active == 1
	p.FirstSeenAt = parseTime(firstSeen)
	p.LastSeenAt = parseTime(lastSeen)
	return p, nil
}

func (s *SQLiteStore) UpsertEndpointIP(endpointID, ip string, now time.Time) error {
	if endpointID == "" || ip == "" {
		return fmt.Errorf("endpoint id and ip are required")
	}
	_, err := s.db.Exec(`
INSERT INTO endpoint_ips(endpoint_id, ip_address, active, first_seen_at, last_seen_at)
VALUES(?, ?, 1, ?, ?)
ON CONFLICT(endpoint_id, ip_address) DO UPDATE SET
  active=1,
  last_seen_at=excluded.last_seen_at`,
		endpointID, ip, formatTime(now), formatTime(now),
	)
	return err
}

func (s *SQLiteStore) FindEndpointIDByIP(tenantID, ip string) (string, error) {
	var id string
	err := s.db.QueryRow(`
SELECT e.id
FROM endpoints e
JOIN endpoint_ips ei ON ei.endpoint_id = e.id
WHERE e.tenant_id=? AND ei.ip_address=? AND ei.active=1 AND e.active=1
ORDER BY ei.last_seen_at DESC
LIMIT 1`, tenantID, ip).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *SQLiteStore) ListEndpointIPs(endpointID string) ([]string, error) {
	rows, err := s.db.Query(`
SELECT ip_address FROM endpoint_ips
WHERE endpoint_id=?
ORDER BY first_seen_at ASC`, endpointID)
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

func (s *SQLiteStore) GetDependency(id string) (model.Dependency, error) {
	var d model.Dependency
	var active int
	var firstSeen, lastSeen string
	err := s.db.QueryRow(`
SELECT id, tenant_id, source_id, target_id, source_type, target_type, status, confidence, active, first_seen_at, last_seen_at
FROM dependencies WHERE id=?`, id).Scan(
		&d.ID, &d.TenantID, &d.SourceID, &d.TargetID, &d.SourceType, &d.TargetType, &d.Status, &d.Confidence, &active,
		&firstSeen, &lastSeen,
	)
	if err != nil {
		return model.Dependency{}, err
	}
	d.Active = active == 1
	d.FirstSeenAt = parseTime(firstSeen)
	d.LastSeenAt = parseTime(lastSeen)
	return d, nil
}

func (s *SQLiteStore) ExpireEvidenceByType(tenantID, evidenceType string, olderThan time.Time) error {
	_, err := s.db.Exec(`
UPDATE evidence
SET active=0
WHERE tenant_id=? AND type=? AND active=1 AND last_seen_at < ?`,
		tenantID, evidenceType, formatTime(olderThan),
	)
	return err
}

func (s *SQLiteStore) DeactivateDependenciesWithoutActiveEvidence(tenantID string) error {
	_, err := s.db.Exec(`
UPDATE dependencies
SET active=0
WHERE tenant_id=?
  AND active=1
  AND NOT EXISTS (
    SELECT 1 FROM evidence e
    WHERE e.tenant_id = dependencies.tenant_id
      AND e.subject_id = dependencies.source_id
      AND e.object_id = dependencies.target_id
      AND e.active = 1
  )`, tenantID)
	return err
}
