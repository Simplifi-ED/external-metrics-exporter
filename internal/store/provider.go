package store

import (
	"encoding/json"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

func (s *SQLiteStore) ListEndpoints(tenantID string, activeOnly bool) ([]model.Endpoint, error) {
	query := `
SELECT id, tenant_id, hostname, ip_address, port, protocol, provider, type, active, first_seen_at, last_seen_at
FROM endpoints WHERE tenant_id=?`
	if activeOnly {
		query += ` AND active=1`
	}
	query += ` ORDER BY hostname`
	rows, err := s.db.Query(query, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Endpoint
	for rows.Next() {
		var e model.Endpoint
		var active int
		var firstSeen, lastSeen string
		if err := rows.Scan(
			&e.ID, &e.TenantID, &e.Hostname, &e.IPAddress, &e.Port, &e.Protocol, &e.Provider, &e.Type, &active,
			&firstSeen, &lastSeen,
		); err != nil {
			return nil, err
		}
		e.Active = active == 1
		e.FirstSeenAt = parseTime(firstSeen)
		e.LastSeenAt = parseTime(lastSeen)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) UpsertProviderAccount(tenantID, id, providerName, name, endpointID string, attrs map[string]string, now time.Time) error {
	raw, _ := json.Marshal(attrs)
	_, err := s.db.Exec(`
INSERT INTO provider_accounts(id, tenant_id, provider, name, endpoint_id, attrs, first_seen_at, last_seen_at)
VALUES(?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
  name=excluded.name,
  endpoint_id=excluded.endpoint_id,
  attrs=excluded.attrs,
  last_seen_at=excluded.last_seen_at`,
		id, tenantID, providerName, name, endpointID, string(raw), formatTime(now), formatTime(now),
	)
	return err
}

func (s *SQLiteStore) ListProviderAccounts(tenantID string) ([]model.ProviderAccount, error) {
	rows, err := s.db.Query(`
SELECT id, provider, name, COALESCE(endpoint_id,''), attrs FROM provider_accounts WHERE tenant_id=?`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.ProviderAccount
	for rows.Next() {
		var a model.ProviderAccount
		var attrs string
		if err := rows.Scan(&a.ID, &a.Provider, &a.Name, &a.EndpointID, &attrs); err != nil {
			return nil, err
		}
		if attrs != "" {
			_ = json.Unmarshal([]byte(attrs), &a.Attrs)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
