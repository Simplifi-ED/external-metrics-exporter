package health_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/events"
	"github.com/omnivya/external-metrics-exporter/internal/health"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestHealthStatuses(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	res := model.CloudResource{ID: "res-1", TenantID: "t1", Type: "Microsoft.Storage/storageAccounts", Name: "sa"}
	th := health.ResolveThresholds(res.Type, "t1", nil, nil, nil)

	healthy := health.Evaluate("t1", res, []model.NormalizedSignal{
		{Signal: model.SignalTraffic, Value: 10, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{Signal: model.SignalSaturation, Value: 0.2, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
	}, th, 15*time.Minute, now)
	if healthy.Status != model.HealthHealthy {
		t.Fatalf("expected healthy, got %s", healthy.Status)
	}

	degraded := health.Evaluate("t1", res, []model.NormalizedSignal{
		{Signal: model.SignalSaturation, Value: 0.85, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
	}, th, 15*time.Minute, now)
	if degraded.Status != model.HealthDegraded || len(degraded.Reasons) == 0 {
		t.Fatalf("expected degraded with reasons: %+v", degraded)
	}

	critical := health.Evaluate("t1", res, []model.NormalizedSignal{
		{Signal: model.SignalSaturation, Value: 0.99, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
	}, th, 15*time.Minute, now)
	if critical.Status != model.HealthCritical {
		t.Fatalf("expected critical, got %s", critical.Status)
	}

	unknown := health.Evaluate("t1", res, nil, th, 15*time.Minute, now)
	if unknown.Status != model.HealthUnknown {
		t.Fatalf("expected unknown, got %s", unknown.Status)
	}
}

func TestThresholdHierarchy(t *testing.T) {
	t.Parallel()
	global := []model.Threshold{{Signal: model.SignalLatency, Warning: 1, Critical: 5, Source: "global", HigherIsWorse: true}}
	typeOV := map[string][]model.Threshold{
		"microsoft.storage/storageaccounts": {{Signal: model.SignalLatency, Warning: 0.1, Critical: 0.5, Source: "type", HigherIsWorse: true}},
	}
	tenantOV := []model.Threshold{{Signal: model.SignalLatency, Warning: 0.05, Critical: 0.2, Source: "tenant", HigherIsWorse: true}}

	got := health.ResolveThresholds("Microsoft.Storage/storageAccounts", "t1", global, typeOV, nil)
	if got[model.SignalLatency].Source != "type" || got[model.SignalLatency].Warning != 0.1 {
		t.Fatalf("type should override global: %+v", got[model.SignalLatency])
	}
	got = health.ResolveThresholds("Microsoft.Storage/storageAccounts", "t1", global, typeOV, tenantOV)
	if got[model.SignalLatency].Source != "tenant" || got[model.SignalLatency].Warning != 0.05 {
		t.Fatalf("tenant should win: %+v", got[model.SignalLatency])
	}
}

func TestHealthEvaluatesEndpoints(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	eid := model.EndpointID("t1", "api.mock-payments.example", 80, "http")
	_ = st.UpsertEndpoint(model.Endpoint{
		ID: eid, TenantID: "t1", Hostname: "api.mock-payments.example", Port: 80, Protocol: "http",
		Provider: "generic-https", Type: "external", Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.ReplaceNormalizedSignals("t1", []model.NormalizedSignal{
		{ID: "1", TenantID: "t1", ResourceID: eid, Signal: model.SignalTraffic, Value: 1, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "2", TenantID: "t1", ResourceID: eid, Signal: model.SignalErrors, Value: 0, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "3", TenantID: "t1", ResourceID: eid, Signal: model.SignalLatency, Value: 0.02, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
	}, now)

	eng := &health.Engine{Store: st, TenantID: "t1", Now: func() time.Time { return now }}
	res, err := eng.Run()
	if err != nil {
		t.Fatal(err)
	}
	if res.Evaluated < 1 {
		t.Fatalf("expected endpoint evaluation, got %+v", res)
	}
	h, err := st.GetHealthState("t1", eid)
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != model.HealthHealthy {
		t.Fatalf("expected healthy endpoint, got %s reasons=%+v", h.Status, h.Reasons)
	}
	if h.SubjectType != model.EntityEndpoint {
		t.Fatalf("subject type: %s", h.SubjectType)
	}

	// Probe failure → degraded (errors warning threshold is 1).
	_ = st.ReplaceNormalizedSignals("t1", []model.NormalizedSignal{
		{ID: "1", TenantID: "t1", ResourceID: eid, Signal: model.SignalTraffic, Value: 1, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "2", TenantID: "t1", ResourceID: eid, Signal: model.SignalErrors, Value: 1, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
		{ID: "3", TenantID: "t1", ResourceID: eid, Signal: model.SignalLatency, Value: 0.02, Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now},
	}, now)
	if _, err := eng.Run(); err != nil {
		t.Fatal(err)
	}
	h, _ = st.GetHealthState("t1", eid)
	if h.Status != model.HealthDegraded {
		t.Fatalf("expected degraded on probe error, got %s", h.Status)
	}
}

func TestHealthChangeEventDedup(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	pid := "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"
	rid := model.ResourceID("t1", pid)
	wid := model.WorkloadID("t1", "c1", "ns", "Deployment", "api")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "t1", ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertCloudResource(model.CloudResource{
		ID: rid, TenantID: "t1", Provider: "azure", ProviderID: pid, Type: "Microsoft.Storage/storageAccounts", Name: "sa1",
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, nil, now)
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("t1", wid, rid), TenantID: "t1", SourceID: wid, TargetID: rid,
		SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusActive, Confidence: 0.7, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.ReplaceNormalizedSignals("t1", []model.NormalizedSignal{{
		ID: "s1", TenantID: "t1", ResourceID: rid, Signal: model.SignalSaturation, Value: 0.99,
		Status: model.SignalStatusOK, SourceTime: now, ProcessedTime: now, Priority: 2,
	}}, now)

	bus := events.NewBus(st, 100)
	eng := &health.Engine{Store: st, TenantID: "t1", Bus: bus, Now: func() time.Time { return now }}
	res, err := eng.Run()
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed != 1 {
		t.Fatalf("expected change, got %+v", res)
	}
	res, err = eng.Run()
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed != 0 {
		t.Fatalf("duplicate health change must not fire: %+v", res)
	}
	pending := bus.Pending()
	healthEvents := 0
	for _, ev := range pending {
		if ev.Type == model.EventHealthChanged {
			healthEvents++
		}
	}
	if healthEvents != 1 {
		t.Fatalf("expected 1 health event, got %d", healthEvents)
	}
}
