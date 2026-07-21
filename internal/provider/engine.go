package provider

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type Engine struct {
	Store    *store.SQLiteStore
	Registry *Registry
	TenantID string
	Now      func() time.Time
}

type MatchResult struct {
	Matched   int
	Generic   int
	Known     int
	Collected int
	Errors    int
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

// ClassifyEndpoints assigns provider identity to active endpoints.
func (e *Engine) ClassifyEndpoints(ctx context.Context) (MatchResult, error) {
	var res MatchResult
	if e.Store == nil || e.Registry == nil {
		return res, fmt.Errorf("store and registry required")
	}
	endpoints, err := e.Store.ListEndpoints(e.TenantID, true)
	if err != nil {
		return res, err
	}
	now := e.now()
	for _, ep := range endpoints {
		adapter, ok := e.Registry.Match(ctx, ep)
		if !ok {
			if ep.Type == "" {
				ep.Type = "generic-https"
				ep.Provider = "external"
				_ = e.Store.UpsertEndpoint(ep)
			}
			res.Generic++
			continue
		}
		ep.Provider = adapter.Name()
		if adapter.Name() == "generic-https" || adapter.Name() == "generic-tcp" {
			ep.Type = adapter.Name()
			res.Generic++
		} else {
			ep.Type = "known-provider"
			res.Known++
		}
		ep.LastSeenAt = now
		if err := e.Store.UpsertEndpoint(ep); err != nil {
			res.Errors++
			continue
		}
		res.Matched++

		if !adapter.Capabilities().DiscoverAccount {
			continue
		}
		acct, err := adapter.DiscoverAccount(ctx, ep)
		if err != nil || acct == nil {
			continue
		}
		_ = e.Store.UpsertProviderAccount(e.TenantID, acct.ID, acct.Provider, acct.Name, ep.ID, acct.Attrs, now)
	}
	return res, nil
}

// CollectAdapters runs usage/limits/health for accounts; failures are isolated.
func (e *Engine) CollectAdapters(ctx context.Context) (MatchResult, error) {
	var res MatchResult
	if e.Store == nil || e.Registry == nil {
		return res, fmt.Errorf("store and registry required")
	}
	accounts, err := e.Store.ListProviderAccounts(e.TenantID)
	if err != nil {
		return res, err
	}
	now := e.now()
	for _, raw := range accounts {
		acct := AccountFromModel(raw)
		var adapter Adapter
		for _, a := range e.Registry.All() {
			if a.Name() == acct.Provider {
				adapter = a
				break
			}
		}
		if adapter == nil {
			continue
		}
		caps := adapter.Capabilities()
		rid := raw.EndpointID
		if rid == "" {
			rid = acct.ID
		}
		if caps.FetchUsage {
			usage, err := adapter.FetchUsage(ctx, acct)
			if err != nil {
				res.Errors++
			} else {
				for _, u := range usage {
					_ = e.Store.UpsertMetricSample(model.MetricSample{
						ID: model.MetricSampleID(e.TenantID, rid, u.Name, "raw", now),
						TenantID: e.TenantID, ResourceID: rid, MetricName: u.Name, Aggregation: "raw",
						Value: u.Value, Unit: u.Unit, Timestamp: now, CollectedAt: now,
					})
				}
				res.Collected++
			}
		}
		if caps.FetchLimits && caps.Quota {
			limits, err := adapter.FetchLimits(ctx, acct)
			if err != nil {
				res.Errors++
			} else if len(limits) > 0 {
				for i := range limits {
					limits[i].TenantID = e.TenantID
					limits[i].ResourceID = rid
					limits[i].Active = true
					if limits[i].ID == "" {
						limits[i].ID = model.CapacityLimitID(e.TenantID, rid, limits[i].Name, "provider-api")
					}
					limits[i].Source = "provider-api"
					limits[i].LastVerifiedAt = now
					if limits[i].EffectiveAt.IsZero() {
						limits[i].EffectiveAt = now
					}
				}
				_ = e.Store.ReplaceCapacityLimits(e.TenantID, rid, limits, now)
			}
		} else if !caps.Quota {
			// capability declared unavailable — nothing to do
		}
		if caps.FetchHealth {
			if _, err := adapter.FetchHealth(ctx, acct); err != nil {
				res.Errors++
			}
		}
	}
	return res, nil
}

// PassiveRED holds request/error/duration samples derived from runtime/OTEL metadata.
type PassiveRED struct {
	Hostname  string
	Requests  float64
	Errors    float64
	DurationS float64
	HasLatency bool
	ObservedAt time.Time
}

func (e *Engine) IngestPassiveRED(red PassiveRED) error {
	if e.Store == nil {
		return fmt.Errorf("store required")
	}
	now := red.ObservedAt
	if now.IsZero() {
		now = e.now()
	}
	host, port, proto := model.CanonicalizeEndpoint(red.Hostname, 443, "https")
	if host == "" {
		return fmt.Errorf("hostname required")
	}
	eid := model.EndpointID(e.TenantID, host, port, proto)
	ep, err := e.Store.GetEndpoint(eid)
	if err != nil {
		ep = model.Endpoint{
			ID: eid, TenantID: e.TenantID, Hostname: host, Port: port, Protocol: proto,
			Provider: "external", Type: "generic-https", Active: true, FirstSeenAt: now, LastSeenAt: now,
		}
		if err := e.Store.UpsertEndpoint(ep); err != nil {
			return err
		}
	}
	_ = ep
	rid := eid
	_ = e.Store.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID(e.TenantID, rid, "request_count", "Total", now),
		TenantID: e.TenantID, ResourceID: rid, MetricName: "request_count", Aggregation: "Total",
		Value: red.Requests, Unit: "count", Timestamp: now, CollectedAt: now,
	})
	_ = e.Store.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID(e.TenantID, rid, "error_count", "Total", now),
		TenantID: e.TenantID, ResourceID: rid, MetricName: "error_count", Aggregation: "Total",
		Value: red.Errors, Unit: "count", Timestamp: now, CollectedAt: now,
	})
	if red.HasLatency {
		_ = e.Store.UpsertMetricSample(model.MetricSample{
			ID: model.MetricSampleID(e.TenantID, rid, "duration_seconds", "Average", now),
			TenantID: e.TenantID, ResourceID: rid, MetricName: "duration_seconds", Aggregation: "Average",
			Value: red.DurationS, Unit: "seconds", Timestamp: now, CollectedAt: now,
		})
	}
	return nil
}

// RateLimitInfo extracted from HTTP response metadata.
type RateLimitInfo struct {
	Limit     float64
	Remaining float64
	ResetAt   *time.Time
	HasLimit  bool
	HasRemaining bool
}

// ExtractRateLimitHeaders parses common rate-limit header conventions.
func ExtractRateLimitHeaders(headers map[string]string) RateLimitInfo {
	get := func(keys ...string) string {
		for _, k := range keys {
			for hk, hv := range headers {
				if strings.EqualFold(hk, k) {
					return strings.TrimSpace(hv)
				}
			}
		}
		return ""
	}
	var info RateLimitInfo
	if v := get("X-RateLimit-Limit", "RateLimit-Limit", "X-Rate-Limit-Limit"); v != "" {
		// RateLimit-Limit may be "100, 100;w=60"
		v = strings.Split(v, ",")[0]
		v = strings.Split(v, ";")[0]
		if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			info.Limit, info.HasLimit = n, true
		}
	}
	if v := get("X-RateLimit-Remaining", "RateLimit-Remaining", "X-Rate-Limit-Remaining"); v != "" {
		v = strings.Split(v, ",")[0]
		if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			info.Remaining, info.HasRemaining = n, true
		}
	}
	if v := get("X-RateLimit-Reset", "RateLimit-Reset", "X-Rate-Limit-Reset"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			var t time.Time
			if n > 1_000_000_000_000 {
				t = time.UnixMilli(n).UTC()
			} else if n > 1_000_000_000 {
				t = time.Unix(n, 0).UTC()
			} else {
				t = time.Now().UTC().Add(time.Duration(n) * time.Second)
			}
			info.ResetAt = &t
		}
	}
	return info
}

func (e *Engine) ApplyRateLimit(endpointHostname string, info RateLimitInfo) error {
	return e.ApplyRateLimitOnEndpoint(model.Endpoint{Hostname: endpointHostname, Port: 443, Protocol: "https"}, info)
}

// ApplyRateLimitOnEndpoint records rate-limit quota against the concrete endpoint
// identity (avoids collapsing http:80 and https:443 into one opaque scope).
func (e *Engine) ApplyRateLimitOnEndpoint(ep model.Endpoint, info RateLimitInfo) error {
	if e.Store == nil || !info.HasLimit {
		return nil
	}
	now := e.now()
	eid := strings.TrimSpace(ep.ID)
	host := strings.TrimSpace(ep.Hostname)
	if eid == "" {
		// Prefer an already-discovered endpoint for this hostname (any port/proto).
		if host != "" {
			if eps, err := e.Store.ListEndpoints(e.TenantID, false); err == nil {
				for _, existing := range eps {
					if strings.EqualFold(existing.Hostname, host) {
						eid = existing.ID
						host = existing.Hostname
						break
					}
				}
			}
		}
	}
	if eid == "" {
		h, port, proto := model.CanonicalizeEndpoint(host, ep.Port, ep.Protocol)
		eid = model.EndpointID(e.TenantID, h, port, proto)
		host = h
	}
	q := model.Quota{
		ID: model.QuotaID(e.TenantID, eid, "rate-limit"),
		TenantID: e.TenantID, Scope: eid, Name: "rate-limit",
		Limit: info.Limit, Unit: "requests", Status: model.QuotaStatusOK, LastSeenAt: now,
	}
	if info.HasRemaining {
		q.Usage = info.Limit - info.Remaining
		if q.Limit > 0 {
			q.Utilization = q.Usage / q.Limit
			q.Remaining = info.Remaining / q.Limit
		}
	}
	if info.ResetAt != nil {
		q.ResetAt = info.ResetAt
	}
	return e.Store.UpsertQuota(q)
}
