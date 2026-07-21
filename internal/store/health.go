package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

func (s *SQLiteStore) ListDependenciesTargeting(tenantID, targetID string) ([]model.Dependency, error) {
	rows, err := s.db.Query(`
SELECT id, tenant_id, source_id, target_id, source_type, target_type, status, confidence, active, first_seen_at, last_seen_at
FROM dependencies
WHERE tenant_id=? AND target_id=? AND active=1 AND status != ?
ORDER BY confidence DESC`, tenantID, targetID, model.DepStatusRejected)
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

func (s *SQLiteStore) UpsertHealthState(h model.HealthState) error {
	reasons, _ := json.Marshal(h.Reasons)
	_, err := s.db.Exec(`
INSERT INTO health_states(id, tenant_id, subject_id, subject_type, status, reasons, freshness, evaluated_at, profile)
VALUES(?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  status=excluded.status,
  reasons=excluded.reasons,
  freshness=excluded.freshness,
  evaluated_at=excluded.evaluated_at,
  profile=excluded.profile`,
		h.ID, h.TenantID, h.SubjectID, h.SubjectType, h.Status, string(reasons),
		formatTime(h.Freshness), formatTime(h.EvaluatedAt), h.Profile,
	)
	return err
}

func (s *SQLiteStore) GetHealthState(tenantID, subjectID string) (model.HealthState, error) {
	var h model.HealthState
	var reasons string
	var freshness, evaluated sql.NullString
	err := s.db.QueryRow(`
SELECT id, tenant_id, subject_id, subject_type, status, reasons, freshness, evaluated_at, profile
FROM health_states WHERE tenant_id=? AND subject_id=?`, tenantID, subjectID).Scan(
		&h.ID, &h.TenantID, &h.SubjectID, &h.SubjectType, &h.Status, &reasons, &freshness, &evaluated, &h.Profile,
	)
	if err == sql.ErrNoRows {
		return model.HealthState{TenantID: tenantID, SubjectID: subjectID, Status: ""}, nil
	}
	if err != nil {
		return model.HealthState{}, err
	}
	if reasons != "" {
		_ = json.Unmarshal([]byte(reasons), &h.Reasons)
	}
	if freshness.Valid {
		h.Freshness = parseTime(freshness.String)
	}
	if evaluated.Valid {
		h.EvaluatedAt = parseTime(evaluated.String)
	}
	return h, nil
}

func (s *SQLiteStore) ListHealthStates(tenantID string) ([]model.HealthState, error) {
	rows, err := s.db.Query(`
SELECT id, tenant_id, subject_id, subject_type, status, reasons, freshness, evaluated_at, profile
FROM health_states WHERE tenant_id=? ORDER BY evaluated_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.HealthState
	for rows.Next() {
		var h model.HealthState
		var reasons string
		var freshness, evaluated string
		if err := rows.Scan(
			&h.ID, &h.TenantID, &h.SubjectID, &h.SubjectType, &h.Status, &reasons, &freshness, &evaluated, &h.Profile,
		); err != nil {
			return nil, err
		}
		if reasons != "" {
			_ = json.Unmarshal([]byte(reasons), &h.Reasons)
		}
		h.Freshness = parseTime(freshness)
		h.EvaluatedAt = parseTime(evaluated)
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) UpsertEvent(ev model.ObserverEvent) error {
	payload, _ := json.Marshal(ev.Payload)
	published := 0
	if ev.Published {
		published = 1
	}
	_, err := s.db.Exec(`
INSERT INTO observer_events(id, tenant_id, type, subject_id, payload, created_at, dedup_key, attempts, published)
VALUES(?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  attempts=excluded.attempts,
  published=excluded.published,
  payload=excluded.payload`,
		ev.ID, ev.TenantID, ev.Type, ev.SubjectID, string(payload), formatTime(ev.CreatedAt),
		ev.DedupKey, ev.Attempts, published,
	)
	return err
}

func (s *SQLiteStore) ListEvents(tenantID string, unpublishedOnly bool) ([]model.ObserverEvent, error) {
	query := `
SELECT id, tenant_id, type, subject_id, payload, created_at, dedup_key, attempts, published
FROM observer_events WHERE tenant_id=?`
	if unpublishedOnly {
		query += ` AND published=0`
	}
	query += ` ORDER BY created_at ASC`
	rows, err := s.db.Query(query, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.ObserverEvent
	for rows.Next() {
		var ev model.ObserverEvent
		var payload string
		var created string
		var published int
		if err := rows.Scan(
			&ev.ID, &ev.TenantID, &ev.Type, &ev.SubjectID, &payload, &created, &ev.DedupKey, &ev.Attempts, &published,
		); err != nil {
			return nil, err
		}
		ev.CreatedAt = parseTime(created)
		ev.Published = published == 1
		if payload != "" {
			_ = json.Unmarshal([]byte(payload), &ev.Payload)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) GetResourceMetadataSafe(resourceID string) map[string]string {
	m, err := s.GetResourceMetadata(resourceID)
	if err != nil {
		return map[string]string{}
	}
	return m
}

func (s *SQLiteStore) ListQuotasForExport(tenantID string) ([]model.Quota, error) {
	return s.ListQuotas(tenantID)
}

// Now helper for age calculations in exporters.
func (s *SQLiteStore) ClockNow() time.Time {
	return time.Now().UTC()
}
