package promexport_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	promexport "github.com/omnivya/external-metrics-exporter/internal/export/prometheus"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestPrometheusExposesNormalizedMetrics(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	pid := "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"
	rid := model.ResourceID("t1", pid)
	wid := model.WorkloadID("t1", "c1", "app", "Deployment", "api")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "t1", ClusterID: "c1", Namespace: "app", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertCloudResource(model.CloudResource{
		ID: rid, TenantID: "t1", Provider: "azure", ProviderID: pid, Type: "Microsoft.Storage/storageAccounts", Name: "sa1",
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, map[string]string{"region": "westeurope"}, now)
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("t1", wid, rid), TenantID: "t1", SourceID: wid, TargetID: rid,
		SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusActive, Confidence: 0.7, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.ReplaceNormalizedSignals("t1", []model.NormalizedSignal{
		{ID: "1", TenantID: "t1", ResourceID: rid, ShortResourceID: model.ShortResourceID(rid), Signal: model.SignalTraffic, Value: 10, Status: model.SignalStatusOK, SourceTime: now.Add(-time.Minute), ProcessedTime: now},
		{ID: "2", TenantID: "t1", ResourceID: rid, ShortResourceID: model.ShortResourceID(rid), Signal: model.SignalErrors, Value: 1, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "3", TenantID: "t1", ResourceID: rid, ShortResourceID: model.ShortResourceID(rid), Signal: model.SignalLatency, Value: 0.02, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "4", TenantID: "t1", ResourceID: rid, ShortResourceID: model.ShortResourceID(rid), Signal: model.SignalUtilization, Value: 0.5, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "5", TenantID: "t1", ResourceID: rid, ShortResourceID: model.ShortResourceID(rid), Signal: model.SignalSaturation, Value: 0.5, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "6", TenantID: "t1", ResourceID: rid, ShortResourceID: model.ShortResourceID(rid), Signal: model.SignalRemaining, Value: 0.5, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
	}, now)
	_ = st.UpsertHealthState(model.HealthState{
		ID: model.HealthStateID("t1", rid), TenantID: "t1", SubjectID: rid, SubjectType: model.EntityResource,
		Status: model.HealthHealthy, EvaluatedAt: now,
	})
	_ = st.UpsertQuota(model.Quota{ID: model.QuotaID("t1", "sub", "StorageAccounts"), TenantID: "t1", Scope: "sub", Name: "StorageAccounts", Remaining: 0.2, Status: model.QuotaStatusOK, LastSeenAt: now})
	eidQuota := model.EndpointID("t1", "api.mock-ratelimit.example", 80, "http")
	_ = st.UpsertEndpoint(model.Endpoint{
		ID: eidQuota, TenantID: "t1", Hostname: "api.mock-ratelimit.example", Port: 80, Protocol: "http",
		Provider: "generic-https", Type: "external", Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertQuota(model.Quota{
		ID: model.QuotaID("t1", eidQuota, "rate-limit"), TenantID: "t1", Scope: eidQuota, Name: "rate-limit",
		Remaining: 0.64, Status: model.QuotaStatusOK, LastSeenAt: now,
	})

	reg := prometheus.NewRegistry()
	reg.MustRegister(promexport.NewCollector(st, "t1"))
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	var hasWorkloadLabel bool
	for _, mf := range mfs {
		names[mf.GetName()] = true
		if mf.GetName() == "omnivya_dependency_requests_total" {
			for _, m := range mf.GetMetric() {
				if labelValue(m, "workload") == "api" && labelValue(m, "tenant_id") == "t1" {
					hasWorkloadLabel = true
				}
				if labelValue(m, "resource_id") == pid {
					t.Fatal("must not use full ARM id as label")
				}
			}
		}
		if mf.GetName() == "omnivya_dependency_sample_age_seconds" {
			for _, m := range mf.GetMetric() {
				if m.GetGauge().GetValue() < 30 {
					t.Fatalf("expected age exposed, got %v", m.GetGauge().GetValue())
				}
			}
		}
		if mf.GetName() == "omnivya_dependency_quota_remaining_ratio" {
			var sawNamedRateLimit bool
			for _, m := range mf.GetMetric() {
				if labelValue(m, "quota_name") == "rate-limit" {
					if labelValue(m, "resource_id") != "api.mock-ratelimit.example" {
						t.Fatalf("rate-limit quota missing hostname resource_id, got %q", labelValue(m, "resource_id"))
					}
					if labelValue(m, "dependency_provider") == "" {
						t.Fatal("rate-limit quota missing dependency_provider")
					}
					sawNamedRateLimit = true
				}
			}
			if !sawNamedRateLimit {
				t.Fatal("expected rate-limit quota series with resource_id")
			}
		}
	}
	required := []string{
		"omnivya_dependency_requests_total",
		"omnivya_dependency_errors_total",
		"omnivya_dependency_latency_seconds",
		"omnivya_dependency_utilization_ratio",
		"omnivya_dependency_saturation_ratio",
		"omnivya_dependency_capacity_remaining",
		"omnivya_dependency_quota_remaining_ratio",
		"omnivya_dependency_health",
	}
	for _, n := range required {
		if !names[n] {
			t.Fatalf("missing metric %s in %v", n, keys(names))
		}
	}
	if !hasWorkloadLabel {
		t.Fatal("workload label missing")
	}
}

func labelValue(m *dto.Metric, name string) string {
	for _, l := range m.GetLabel() {
		if l.GetName() == name {
			return l.GetValue()
		}
	}
	return ""
}

func keys(m map[string]bool) string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return strings.Join(out, ",")
}

func TestPrometheusExposesEndpointSignals(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	eid := model.EndpointID("t1", "api.stripe.com", 443, "https")
	wid := model.WorkloadID("t1", "c1", "demo-apps", "Deployment", "checkout-api")
	_ = st.UpsertWorkload(model.Workload{
		ID: wid, TenantID: "t1", ClusterID: "c1", Namespace: "demo-apps", Name: "checkout-api", Kind: "Deployment",
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertEndpoint(model.Endpoint{
		ID: eid, TenantID: "t1", Hostname: "api.stripe.com", Port: 443, Protocol: "https",
		Provider: "stripe", Type: "known-provider", Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("t1", wid, eid), TenantID: "t1", SourceID: wid, TargetID: eid,
		SourceType: model.EntityWorkload, TargetType: model.EntityEndpoint,
		Status: model.DepStatusActive, Confidence: 1, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.ReplaceNormalizedSignals("t1", []model.NormalizedSignal{
		{ID: "1", TenantID: "t1", ResourceID: eid, ShortResourceID: "api.stripe.com", Signal: model.SignalTraffic, Value: 120, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "2", TenantID: "t1", ResourceID: eid, ShortResourceID: "api.stripe.com", Signal: model.SignalErrors, Value: 3, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "3", TenantID: "t1", ResourceID: eid, ShortResourceID: "api.stripe.com", Signal: model.SignalLatency, Value: 0.04, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
	}, now)

	reg := prometheus.NewRegistry()
	reg.MustRegister(promexport.NewCollector(st, "t1"))
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var sawRequests, sawWorkload bool
	for _, mf := range mfs {
		if mf.GetName() != "omnivya_dependency_requests_total" {
			continue
		}
		sawRequests = true
		for _, m := range mf.GetMetric() {
			if labelValue(m, "resource_id") == "api.stripe.com" && labelValue(m, "workload") == "checkout-api" {
				sawWorkload = true
				if m.GetGauge().GetValue() != 120 {
					t.Fatalf("unexpected value %v", m.GetGauge().GetValue())
				}
			}
		}
	}
	if !sawRequests || !sawWorkload {
		t.Fatalf("endpoint signals not exported (requests=%v workload=%v)", sawRequests, sawWorkload)
	}
}

