package store

import (
	"encoding/json"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

func (s *SQLiteStore) ReplaceNormalizedSignals(tenantID string, signals []model.NormalizedSignal, now time.Time) error {
	_, err := s.db.Exec(`DELETE FROM normalized_signals WHERE tenant_id=? AND workload_id=''`, tenantID)
	if err != nil {
		return err
	}
	for _, sig := range signals {
		if err := s.upsertNormalizedSignal(sig); err != nil {
			return err
		}
	}
	_ = now
	return nil
}

func (s *SQLiteStore) upsertNormalizedSignal(sig model.NormalizedSignal) error {
	labels, _ := json.Marshal(sig.Labels)
	_, err := s.db.Exec(`
INSERT INTO normalized_signals(
  id, tenant_id, resource_id, short_resource_id, workload_id, signal, value, unit, status, reason,
  source_metric, labels, priority, source_time, processed_time
) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  value=excluded.value,
  unit=excluded.unit,
  status=excluded.status,
  reason=excluded.reason,
  source_metric=excluded.source_metric,
  labels=excluded.labels,
  priority=excluded.priority,
  source_time=excluded.source_time,
  processed_time=excluded.processed_time`,
		sig.ID, sig.TenantID, sig.ResourceID, sig.ShortResourceID, sig.WorkloadID, sig.Signal, sig.Value, sig.Unit,
		sig.Status, sig.Reason, sig.SourceMetric, string(labels), sig.Priority,
		formatTime(sig.SourceTime), formatTime(sig.ProcessedTime),
	)
	return err
}

func (s *SQLiteStore) ListNormalizedSignals(tenantID, resourceID string) ([]model.NormalizedSignal, error) {
	query := `
SELECT id, tenant_id, resource_id, short_resource_id, workload_id, signal, value, unit, status, reason,
       source_metric, labels, priority, source_time, processed_time
FROM normalized_signals WHERE tenant_id=?`
	args := []any{tenantID}
	if resourceID != "" {
		query += ` AND resource_id=?`
		args = append(args, resourceID)
	}
	query += ` ORDER BY priority ASC, signal ASC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NormalizedSignal
	for rows.Next() {
		var sig model.NormalizedSignal
		var labels string
		var src, proc string
		if err := rows.Scan(
			&sig.ID, &sig.TenantID, &sig.ResourceID, &sig.ShortResourceID, &sig.WorkloadID, &sig.Signal, &sig.Value, &sig.Unit,
			&sig.Status, &sig.Reason, &sig.SourceMetric, &labels, &sig.Priority, &src, &proc,
		); err != nil {
			return nil, err
		}
		sig.SourceTime = parseTime(src)
		sig.ProcessedTime = parseTime(proc)
		if labels != "" && labels != "null" {
			_ = json.Unmarshal([]byte(labels), &sig.Labels)
		}
		out = append(out, sig)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) ListWorkloadIDsForResource(resourceID string) ([]string, error) {
	rows, err := s.db.Query(`
SELECT DISTINCT source_id FROM dependencies
WHERE target_id=? AND active=1 AND source_type=? AND status IN (?, ?)`,
		resourceID, model.EntityWorkload, model.DepStatusActive, model.DepStatusConfirmed,
	)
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
