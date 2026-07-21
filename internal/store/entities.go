package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

func (s *SQLiteStore) UpsertCluster(tenantID, clusterID, name string, now time.Time) error {
	_, err := s.db.Exec(`
INSERT INTO clusters(id, tenant_id, name, active, first_seen_at, last_seen_at)
VALUES(?, ?, ?, 1, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  name=excluded.name,
  active=1,
  last_seen_at=excluded.last_seen_at`,
		clusterID, tenantID, name, formatTime(now), formatTime(now),
	)
	return err
}

func (s *SQLiteStore) UpsertWorkload(w model.Workload) error {
	deletedAt := ""
	if w.DeletedAt != nil {
		deletedAt = formatTime(*w.DeletedAt)
	}
	active := 0
	if w.Active {
		active = 1
	}
	_, err := s.db.Exec(`
INSERT INTO workloads(id, tenant_id, cluster_id, namespace, name, kind, uid, criticality, active, first_seen_at, last_seen_at, deleted_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))
ON CONFLICT(id) DO UPDATE SET
  uid=excluded.uid,
  criticality=excluded.criticality,
  active=excluded.active,
  last_seen_at=excluded.last_seen_at,
  deleted_at=CASE WHEN excluded.active=1 THEN NULL ELSE COALESCE(workloads.deleted_at, excluded.deleted_at) END`,
		w.ID, w.TenantID, w.ClusterID, w.Namespace, w.Name, w.Kind, w.UID, w.Criticality, active,
		formatTime(w.FirstSeenAt), formatTime(w.LastSeenAt), deletedAt,
	)
	return err
}

func (s *SQLiteStore) UpsertPod(p model.Pod) error {
	active := 0
	if p.Active {
		active = 1
	}
	_, err := s.db.Exec(`
INSERT INTO pods(id, tenant_id, cluster_id, namespace, name, uid, workload_id, active, first_seen_at, last_seen_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  workload_id=excluded.workload_id,
  active=excluded.active,
  last_seen_at=excluded.last_seen_at`,
		p.ID, p.TenantID, p.ClusterID, p.Namespace, p.Name, p.UID, p.WorkloadID, active,
		formatTime(p.FirstSeenAt), formatTime(p.LastSeenAt),
	)
	return err
}

func (s *SQLiteStore) UpsertEndpoint(e model.Endpoint) error {
	active := 0
	if e.Active {
		active = 1
	}
	_, err := s.db.Exec(`
INSERT INTO endpoints(id, tenant_id, hostname, ip_address, port, protocol, provider, type, active, first_seen_at, last_seen_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  hostname=CASE WHEN excluded.hostname != '' THEN excluded.hostname ELSE endpoints.hostname END,
  ip_address=CASE WHEN excluded.ip_address != '' THEN excluded.ip_address ELSE endpoints.ip_address END,
  port=CASE WHEN excluded.port != 0 THEN excluded.port ELSE endpoints.port END,
  protocol=CASE WHEN excluded.protocol != '' THEN excluded.protocol ELSE endpoints.protocol END,
  provider=CASE WHEN excluded.provider != '' THEN excluded.provider ELSE endpoints.provider END,
  type=CASE WHEN excluded.type != '' THEN excluded.type ELSE endpoints.type END,
  active=excluded.active,
  last_seen_at=excluded.last_seen_at`,
		e.ID, e.TenantID, e.Hostname, e.IPAddress, e.Port, e.Protocol, e.Provider, e.Type, active,
		formatTime(e.FirstSeenAt), formatTime(e.LastSeenAt),
	)
	return err
}

func (s *SQLiteStore) UpsertResource(r model.CloudResource) error {
	return s.UpsertCloudResource(r, nil, r.LastSeenAt)
}

func (s *SQLiteStore) UpsertDependency(d model.Dependency) error {
	if d.TenantID == "" {
		return fmt.Errorf("dependency tenant_id is required")
	}
	active := 0
	if d.Active {
		active = 1
	}
	_, err := s.db.Exec(`
INSERT INTO dependencies(id, tenant_id, source_id, target_id, source_type, target_type, status, confidence, active, first_seen_at, last_seen_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  status=excluded.status,
  confidence=excluded.confidence,
  active=excluded.active,
  last_seen_at=excluded.last_seen_at`,
		d.ID, d.TenantID, d.SourceID, d.TargetID, d.SourceType, d.TargetType, d.Status, d.Confidence, active,
		formatTime(d.FirstSeenAt), formatTime(d.LastSeenAt),
	)
	return err
}

func (s *SQLiteStore) UpsertEvidence(ev model.Evidence) error {
	active := 0
	if ev.Active {
		active = 1
	}
	attrs, err := json.Marshal(ev.Attributes)
	if err != nil {
		return fmt.Errorf("marshal evidence attributes: %w", err)
	}
	_, err = s.db.Exec(`
INSERT INTO evidence(id, tenant_id, type, source, subject_id, object_id, attributes, confidence, active, first_seen_at, last_seen_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  attributes=excluded.attributes,
  confidence=excluded.confidence,
  active=excluded.active,
  last_seen_at=excluded.last_seen_at`,
		ev.ID, ev.TenantID, ev.Type, ev.Source, ev.SubjectID, ev.ObjectID, string(attrs), ev.Confidence, active,
		formatTime(ev.FirstSeenAt), formatTime(ev.LastSeenAt),
	)
	return err
}

func (s *SQLiteStore) UpsertSecretReference(ref model.SecretReference) error {
	_, err := s.db.Exec(`
INSERT INTO secret_refs(tenant_id, workload_id, namespace, secret_name, key_name)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(tenant_id, workload_id, namespace, secret_name, key_name) DO NOTHING`,
		ref.TenantID, ref.WorkloadID, ref.Namespace, ref.SecretName, ref.KeyName,
	)
	return err
}

func (s *SQLiteStore) DeactivateMissingWorkloads(tenantID, clusterID string, seenIDs []string, now time.Time) error {
	if len(seenIDs) == 0 {
		_, err := s.db.Exec(`
UPDATE workloads SET active=0, deleted_at=?, last_seen_at=?
WHERE tenant_id=? AND cluster_id=? AND active=1`,
			formatTime(now), formatTime(now), tenantID, clusterID,
		)
		return err
	}
	placeholders := make([]string, len(seenIDs))
	args := make([]any, 0, len(seenIDs)+4)
	args = append(args, formatTime(now), formatTime(now), tenantID, clusterID)
	for i, id := range seenIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	query := fmt.Sprintf(`
UPDATE workloads SET active=0, deleted_at=?, last_seen_at=?
WHERE tenant_id=? AND cluster_id=? AND active=1 AND id NOT IN (%s)`,
		join(placeholders),
	)
	_, err := s.db.Exec(query, args...)
	return err
}

func (s *SQLiteStore) GetWorkload(id string) (model.Workload, error) {
	var w model.Workload
	var active int
	var firstSeen, lastSeen string
	var deletedAt sql.NullString
	err := s.db.QueryRow(`
SELECT id, tenant_id, cluster_id, namespace, name, kind, uid, COALESCE(criticality,0), active, first_seen_at, last_seen_at, deleted_at
FROM workloads WHERE id=?`, id).Scan(
		&w.ID, &w.TenantID, &w.ClusterID, &w.Namespace, &w.Name, &w.Kind, &w.UID, &w.Criticality, &active,
		&firstSeen, &lastSeen, &deletedAt,
	)
	if err != nil {
		return model.Workload{}, err
	}
	w.Active = active == 1
	w.FirstSeenAt = parseTime(firstSeen)
	w.LastSeenAt = parseTime(lastSeen)
	if deletedAt.Valid {
		t := parseTime(deletedAt.String)
		w.DeletedAt = &t
	}
	return w, nil
}

func (s *SQLiteStore) ListWorkloads(tenantID string, activeOnly bool) ([]model.Workload, error) {
	query := `
SELECT id, tenant_id, cluster_id, namespace, name, kind, uid, COALESCE(criticality,0), active, first_seen_at, last_seen_at, deleted_at
FROM workloads WHERE tenant_id=?`
	if activeOnly {
		query += " AND active=1"
	}
	query += " ORDER BY namespace, name"
	rows, err := s.db.Query(query, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Workload
	for rows.Next() {
		var w model.Workload
		var active int
		var firstSeen, lastSeen string
		var deletedAt sql.NullString
		if err := rows.Scan(
			&w.ID, &w.TenantID, &w.ClusterID, &w.Namespace, &w.Name, &w.Kind, &w.UID, &w.Criticality, &active,
			&firstSeen, &lastSeen, &deletedAt,
		); err != nil {
			return nil, err
		}
		w.Active = active == 1
		w.FirstSeenAt = parseTime(firstSeen)
		w.LastSeenAt = parseTime(lastSeen)
		if deletedAt.Valid {
			t := parseTime(deletedAt.String)
			w.DeletedAt = &t
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) ListWorkloadDependencies(workloadID string) ([]model.WorkloadDependencyView, error) {
	rows, err := s.db.Query(`
SELECT d.id, d.tenant_id, d.source_id, d.target_id, d.source_type, d.target_type, d.status, d.confidence, d.active, d.first_seen_at, d.last_seen_at
FROM dependencies d
WHERE d.source_id=? AND d.active=1 AND d.status != ?
ORDER BY d.last_seen_at DESC`, workloadID, model.DepStatusRejected)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var deps []model.Dependency
	for rows.Next() {
		var d model.Dependency
		var active int
		var firstSeen, lastSeen string
		if err := rows.Scan(
			&d.ID, &d.TenantID, &d.SourceID, &d.TargetID, &d.SourceType, &d.TargetType, &d.Status, &d.Confidence, &active,
			&firstSeen, &lastSeen,
		); err != nil {
			return nil, err
		}
		d.Active = active == 1
		d.FirstSeenAt = parseTime(firstSeen)
		d.LastSeenAt = parseTime(lastSeen)
		deps = append(deps, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Close the cursor before nested queries (MaxOpenConns=1).
	_ = rows.Close()

	var out []model.WorkloadDependencyView
	for _, d := range deps {
		view := model.WorkloadDependencyView{Dependency: d}
		switch d.TargetType {
		case model.EntityEndpoint:
			ep, err := s.getEndpoint(d.TargetID)
			if err == nil {
				view.Target = ep
			}
		case model.EntityResource:
			res, err := s.getResource(d.TargetID)
			if err == nil {
				view.Target = res
			}
		}
		evidence, err := s.listEvidenceForDependency(d.TenantID, d.SourceID, d.TargetID)
		if err != nil {
			return nil, err
		}
		view.Evidence = evidence
		out = append(out, view)
	}
	return out, nil
}

func (s *SQLiteStore) getEndpoint(id string) (model.Endpoint, error) {
	var e model.Endpoint
	var active int
	var firstSeen, lastSeen string
	err := s.db.QueryRow(`
SELECT id, tenant_id, hostname, ip_address, port, protocol, provider, type, active, first_seen_at, last_seen_at
FROM endpoints WHERE id=?`, id).Scan(
		&e.ID, &e.TenantID, &e.Hostname, &e.IPAddress, &e.Port, &e.Protocol, &e.Provider, &e.Type, &active,
		&firstSeen, &lastSeen,
	)
	if err != nil {
		return model.Endpoint{}, err
	}
	e.Active = active == 1
	e.FirstSeenAt = parseTime(firstSeen)
	e.LastSeenAt = parseTime(lastSeen)
	return e, nil
}

func (s *SQLiteStore) GetEndpoint(id string) (model.Endpoint, error) {
	return s.getEndpoint(id)
}

func (s *SQLiteStore) getResource(id string) (model.CloudResource, error) {
	var r model.CloudResource
	var active int
	var firstSeen, lastSeen string
	err := s.db.QueryRow(`
SELECT id, tenant_id, provider, provider_id, type, name, active, first_seen_at, last_seen_at
FROM resources WHERE id=?`, id).Scan(
		&r.ID, &r.TenantID, &r.Provider, &r.ProviderID, &r.Type, &r.Name, &active,
		&firstSeen, &lastSeen,
	)
	if err != nil {
		return model.CloudResource{}, err
	}
	r.Active = active == 1
	r.FirstSeenAt = parseTime(firstSeen)
	r.LastSeenAt = parseTime(lastSeen)
	return r, nil
}

func (s *SQLiteStore) listEvidenceForDependency(tenantID, subjectID, objectID string) ([]model.Evidence, error) {
	return s.ListEvidenceForPair(tenantID, subjectID, objectID)
}

func (s *SQLiteStore) ListEvidenceForPair(tenantID, subjectID, objectID string) ([]model.Evidence, error) {
	rows, err := s.db.Query(`
SELECT id, tenant_id, type, source, subject_id, object_id, attributes, confidence, active, first_seen_at, last_seen_at
FROM evidence
WHERE tenant_id=? AND subject_id=? AND object_id=? AND active=1`, tenantID, subjectID, objectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Evidence
	for rows.Next() {
		var ev model.Evidence
		var active int
		var attrs string
		var firstSeen, lastSeen string
		if err := rows.Scan(
			&ev.ID, &ev.TenantID, &ev.Type, &ev.Source, &ev.SubjectID, &ev.ObjectID, &attrs, &ev.Confidence, &active,
			&firstSeen, &lastSeen,
		); err != nil {
			return nil, err
		}
		ev.Active = active == 1
		ev.FirstSeenAt = parseTime(firstSeen)
		ev.LastSeenAt = parseTime(lastSeen)
		if attrs != "" {
			_ = json.Unmarshal([]byte(attrs), &ev.Attributes)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) ListDependencies(tenantID string, activeOnly bool) ([]model.Dependency, error) {
	query := `
SELECT id, tenant_id, source_id, target_id, source_type, target_type, status, confidence, active, first_seen_at, last_seen_at
FROM dependencies WHERE tenant_id=?`
	if activeOnly {
		query += ` AND active=1 AND status != '` + model.DepStatusRejected + `'`
	}
	rows, err := s.db.Query(query, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Dependency
	for rows.Next() {
		var d model.Dependency
		var active int
		var firstSeen, lastSeen string
		if err := rows.Scan(
			&d.ID, &d.TenantID, &d.SourceID, &d.TargetID, &d.SourceType, &d.TargetType, &d.Status, &d.Confidence, &active,
			&firstSeen, &lastSeen,
		); err != nil {
			return nil, err
		}
		d.Active = active == 1
		d.FirstSeenAt = parseTime(firstSeen)
		d.LastSeenAt = parseTime(lastSeen)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) DeactivateEvidenceType(tenantID, subjectID, objectID, evidenceType string) error {
	_, err := s.db.Exec(`
UPDATE evidence SET active=0
WHERE tenant_id=? AND subject_id=? AND object_id=? AND type=? AND active=1`,
		tenantID, subjectID, objectID, evidenceType,
	)
	return err
}

func (s *SQLiteStore) UpsertWorkloadIdentity(wi model.WorkloadIdentity) error {
	attrs, err := json.Marshal(wi.Attributes)
	if err != nil {
		return fmt.Errorf("marshal identity attributes: %w", err)
	}
	_, err = s.db.Exec(`
INSERT INTO workload_identities(
  workload_id, tenant_id, namespace, service_account, client_id, managed_identity_id, principal_id, status, attributes, first_seen_at, last_seen_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(workload_id) DO UPDATE SET
  service_account=excluded.service_account,
  client_id=excluded.client_id,
  managed_identity_id=excluded.managed_identity_id,
  principal_id=excluded.principal_id,
  status=excluded.status,
  attributes=excluded.attributes,
  last_seen_at=excluded.last_seen_at`,
		wi.WorkloadID, wi.TenantID, wi.Namespace, wi.ServiceAccount, wi.ClientID, wi.ManagedIdentityID, wi.PrincipalID,
		wi.Status, string(attrs), formatTime(wi.FirstSeenAt), formatTime(wi.LastSeenAt),
	)
	return err
}

func (s *SQLiteStore) ListWorkloadIdentities(tenantID string) ([]model.WorkloadIdentity, error) {
	rows, err := s.db.Query(`
SELECT workload_id, tenant_id, namespace, service_account, client_id, managed_identity_id, principal_id, status, attributes, first_seen_at, last_seen_at
FROM workload_identities WHERE tenant_id=?`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.WorkloadIdentity
	for rows.Next() {
		var wi model.WorkloadIdentity
		var attrs string
		var firstSeen, lastSeen string
		if err := rows.Scan(
			&wi.WorkloadID, &wi.TenantID, &wi.Namespace, &wi.ServiceAccount, &wi.ClientID, &wi.ManagedIdentityID, &wi.PrincipalID,
			&wi.Status, &attrs, &firstSeen, &lastSeen,
		); err != nil {
			return nil, err
		}
		wi.FirstSeenAt = parseTime(firstSeen)
		wi.LastSeenAt = parseTime(lastSeen)
		if attrs != "" {
			_ = json.Unmarshal([]byte(attrs), &wi.Attributes)
		}
		out = append(out, wi)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) GetWorkloadIdentity(workloadID string) (model.WorkloadIdentity, error) {
	var wi model.WorkloadIdentity
	var attrs string
	var firstSeen, lastSeen string
	err := s.db.QueryRow(`
SELECT workload_id, tenant_id, namespace, service_account, client_id, managed_identity_id, principal_id, status, attributes, first_seen_at, last_seen_at
FROM workload_identities WHERE workload_id=?`, workloadID).Scan(
		&wi.WorkloadID, &wi.TenantID, &wi.Namespace, &wi.ServiceAccount, &wi.ClientID, &wi.ManagedIdentityID, &wi.PrincipalID,
		&wi.Status, &attrs, &firstSeen, &lastSeen,
	)
	if err != nil {
		return model.WorkloadIdentity{}, err
	}
	wi.FirstSeenAt = parseTime(firstSeen)
	wi.LastSeenAt = parseTime(lastSeen)
	if attrs != "" {
		_ = json.Unmarshal([]byte(attrs), &wi.Attributes)
	}
	return wi, nil
}

func (s *SQLiteStore) ListSecretReferences(workloadID string) ([]model.SecretReference, error) {
	rows, err := s.db.Query(`
SELECT tenant_id, workload_id, namespace, secret_name, key_name
FROM secret_refs WHERE workload_id=?`, workloadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.SecretReference
	for rows.Next() {
		var ref model.SecretReference
		if err := rows.Scan(&ref.TenantID, &ref.WorkloadID, &ref.Namespace, &ref.SecretName, &ref.KeyName); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(raw string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, raw)
	}
	return t
}

func join(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += ","
		}
		out += p
	}
	return out
}
