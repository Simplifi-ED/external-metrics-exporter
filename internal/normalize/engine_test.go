package normalize_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/normalize"
	"github.com/omnivya/external-metrics-exporter/internal/normalize/profiles"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestREDNormalizationStorage(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	res := model.CloudResource{
		ID: model.ResourceID("t1", "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"),
		TenantID: "t1", Type: "Microsoft.Storage/storageAccounts", Name: "sa1",
	}
	profile := profiles.ForResourceType(res.Type)
	samples := []model.MetricSample{
		{MetricName: "Transactions", Value: 100, Unit: "Count", Timestamp: now, CollectedAt: now},
		{MetricName: "SuccessE2ELatency", Value: 25, Unit: "Milliseconds", Timestamp: now, CollectedAt: now},
		{MetricName: "SuccessServerLatency", Value: 10, Unit: "Milliseconds", Timestamp: now, CollectedAt: now},
		{MetricName: "Availability", Value: 99.9, Timestamp: now, CollectedAt: now},
	}
	signals := normalize.NormalizeResource("t1", res, profile, samples, nil, now)
	bySignal := indexSignals(signals)

	if bySignal[model.SignalTraffic].Value != 100 {
		t.Fatalf("traffic: %+v", bySignal[model.SignalTraffic])
	}
	lat := bySignal[model.SignalLatency]
	if lat.Status != model.SignalStatusOK || lat.Unit != "seconds" || lat.Value != 0.025 {
		t.Fatalf("preferred latency should be E2E in seconds: %+v", lat)
	}
	if lat.SourceMetric != "SuccessE2ELatency" {
		t.Fatalf("preferred latency source: %s", lat.SourceMetric)
	}
}

func TestUnsupportedLatencyNoZeroExport(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	res := model.CloudResource{
		ID: model.ResourceID("t1", "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Network/loadBalancers/lb1"),
		TenantID: "t1", Type: "Microsoft.Network/loadBalancers", Name: "lb1",
	}
	profile := profiles.ForResourceType(res.Type)
	samples := []model.MetricSample{
		{MetricName: "ByteCount", Value: 1000, Timestamp: now, CollectedAt: now},
	}
	signals := normalize.NormalizeResource("t1", res, profile, samples, nil, now)
	bySignal := indexSignals(signals)
	lat := bySignal[model.SignalLatency]
	if lat.Status != model.SignalStatusUnsupported {
		t.Fatalf("expected unsupported latency: %+v", lat)
	}
	exportable := normalize.ExportableSignals(signals)
	for _, s := range exportable {
		if s.Signal == model.SignalLatency {
			t.Fatal("zero-valued latency must not be exportable")
		}
	}
}

func TestUSEUtilizationAndLimitUnknown(t *testing.T) {
	t.Parallel()
	util, rem, ok := normalize.Utilization(700, 1000)
	if !ok || util < 0.69 || util > 0.71 || rem < 0.29 || rem > 0.31 {
		t.Fatalf("util=%v rem=%v ok=%v", util, rem, ok)
	}
	_, _, ok = normalize.Utilization(10, 0)
	if ok {
		t.Fatal("limit 0 must be unknown")
	}

	now := time.Now().UTC()
	res := model.CloudResource{
		ID: "res-storage", TenantID: "t1", Type: "Microsoft.Storage/storageAccounts", Name: "sa",
	}
	profile := profiles.ForResourceType(res.Type)
	samples := []model.MetricSample{
		{MetricName: "UsedCapacity", Value: 800, Timestamp: now, CollectedAt: now},
	}
	limits := []model.CapacityLimit{{Name: "storage", Value: 1000, Unit: "bytes", Kind: model.LimitKindHard, Active: true}}
	signals := normalize.NormalizeResource("t1", res, profile, samples, limits, now)
	by := indexSignals(signals)
	if by[model.SignalUtilization].Value < 0.79 || by[model.SignalUtilization].Value > 0.81 {
		t.Fatalf("saturation util: %+v", by[model.SignalUtilization])
	}
	if by[model.SignalRemaining].Value < 0.19 || by[model.SignalRemaining].Value > 0.21 {
		t.Fatalf("remaining: %+v", by[model.SignalRemaining])
	}

	signals = normalize.NormalizeResource("t1", res, profile, samples, nil, now)
	by = indexSignals(signals)
	if by[model.SignalUtilization].Status != model.SignalStatusLimitUnknown {
		t.Fatalf("expected limit-unknown: %+v", by[model.SignalUtilization])
	}
}

func TestThrottlingSaturation(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	res := model.CloudResource{ID: "res-sb", TenantID: "t1", Type: "Microsoft.ServiceBus/namespaces", Name: "sb"}
	profile := profiles.ForResourceType(res.Type)
	samples := []model.MetricSample{
		{MetricName: "IncomingMessages", Value: 10, Timestamp: now, CollectedAt: now},
		{MetricName: "ThrottledRequests", Value: 5, Timestamp: now, CollectedAt: now},
	}
	signals := normalize.NormalizeResource("t1", res, profile, samples, nil, now)
	sat := indexSignals(signals)[model.SignalSaturation]
	if sat.Status != model.SignalStatusOK || sat.Reason != "provider-throttling" {
		t.Fatalf("expected throttling saturation: %+v", sat)
	}
}

func TestCardinalityDropsHighCardAndBudgets(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	res := model.CloudResource{ID: "res-sa", TenantID: "t1", Type: "Microsoft.Storage/storageAccounts", Name: "sa"}
	profile := profiles.ForResourceType(res.Type)
	samples := []model.MetricSample{{
		MetricName: "Transactions", Value: 1, Timestamp: now, CollectedAt: now,
		Dimensions: map[string]string{
			"ClientIPAddress": "1.2.3.4",
			"RequestId":       "abc",
			"ApiName":         "GetBlob",
			"ResponseType":    "Success",
		},
	}}
	signals := normalize.NormalizeResource("t1", res, profile, samples, nil, now)
	signals = normalize.FilterDimensions(signals, profile)
	traffic := indexSignals(signals)[model.SignalTraffic]
	if _, ok := traffic.Labels["ClientIPAddress"]; ok {
		t.Fatal("ClientIPAddress must be dropped")
	}
	if _, ok := traffic.Labels["RequestId"]; ok {
		t.Fatal("RequestId must be dropped")
	}
	if traffic.Labels["ApiName"] != "GetBlob" || traffic.Labels["ResponseType"] != "Success" {
		t.Fatalf("approved dims missing: %+v", traffic.Labels)
	}

	// Per-resource budget
	many := make([]model.NormalizedSignal, 0, 10)
	for _, sig := range []string{model.SignalErrors, model.SignalSaturation, model.SignalLatency, model.SignalTraffic, model.SignalUtilization, model.SignalAvailability} {
		many = append(many, model.NormalizedSignal{Signal: sig, Priority: normalize.SignalPriority[sig], Status: model.SignalStatusOK, ResourceID: "r1"})
	}
	kept, dropped := normalize.ApplyResourceBudget(many, 3)
	if dropped != 3 || len(kept) != 3 {
		t.Fatalf("resource budget: kept=%d dropped=%d", len(kept), dropped)
	}
	if kept[0].Signal != model.SignalErrors {
		t.Fatalf("critical signals first: %+v", kept)
	}

	// Global budget preserves critical over lower priority
	global := []model.NormalizedSignal{
		{Signal: model.SignalAvailability, Priority: 7, ResourceID: "a", Status: model.SignalStatusOK},
		{Signal: model.SignalErrors, Priority: 1, ResourceID: "b", Status: model.SignalStatusOK},
		{Signal: model.SignalTraffic, Priority: 4, ResourceID: "c", Status: model.SignalStatusOK},
	}
	kept, dropped = normalize.ApplyGlobalBudget(global, 2)
	if dropped != 1 || kept[0].Signal != model.SignalErrors {
		t.Fatalf("global budget: %+v dropped=%d", kept, dropped)
	}
}

func TestShortResourceIDNotARM(t *testing.T) {
	t.Parallel()
	arm := "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"
	id := model.ResourceID("t1", arm)
	short := model.ShortResourceID(id)
	if short == "" || short == arm || len(short) > 32 {
		t.Fatalf("short id invalid: %q from %q", short, id)
	}
}

func TestGoldenSignalsCompleteAndPartial(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	res := model.CloudResource{ID: "res-agw", TenantID: "t1", Type: "Microsoft.Network/applicationGateways", Name: "agw"}
	profile := profiles.ForResourceType(res.Type)
	samples := []model.MetricSample{
		{MetricName: "TotalRequests", Value: 50, Timestamp: now, CollectedAt: now},
		{MetricName: "FailedRequests", Value: 2, Timestamp: now, CollectedAt: now},
		{MetricName: "ApplicationGatewayTotalTime", Value: 40, Timestamp: now, CollectedAt: now},
		{MetricName: "CurrentConnections", Value: 10, Timestamp: now, CollectedAt: now},
	}
	limits := []model.CapacityLimit{{Name: "connections", Value: 100, Kind: model.LimitKindHard, Active: true}}
	signals := normalize.NormalizeResource("t1", res, profile, samples, limits, now)
	by := indexSignals(signals)
	for _, need := range []string{model.SignalTraffic, model.SignalErrors, model.SignalLatency, model.SignalSaturation} {
		if by[need].Status != model.SignalStatusOK {
			t.Fatalf("expected complete golden %s: %+v", need, by[need])
		}
	}

	// Partial: traffic + errors only on redis without latency sample
	res = model.CloudResource{ID: "res-redis", TenantID: "t1", Type: "Microsoft.Cache/Redis", Name: "r"}
	profile = profiles.ForResourceType(res.Type)
	samples = []model.MetricSample{
		{MetricName: "totalcommandsprocessed", Value: 9, Timestamp: now, CollectedAt: now},
		{MetricName: "errors", Value: 1, Timestamp: now, CollectedAt: now},
	}
	signals = normalize.NormalizeResource("t1", res, profile, samples, nil, now)
	by = indexSignals(signals)
	if by[model.SignalTraffic].Status != model.SignalStatusOK || by[model.SignalErrors].Status != model.SignalStatusOK {
		t.Fatal("traffic/errors required")
	}
	if by[model.SignalLatency].Status != model.SignalStatusUnsupported {
		t.Fatalf("latency unsupported: %+v", by[model.SignalLatency])
	}
}

func TestWorkloadViewsReuseResourceSignals(t *testing.T) {
	t.Parallel()
	base := []model.NormalizedSignal{{
		ID: "x", TenantID: "t1", ResourceID: "res-1", Signal: model.SignalTraffic, Value: 5,
		Status: model.SignalStatusOK, SourceTime: time.Now().UTC(), ProcessedTime: time.Now().UTC(),
	}}
	views := normalize.WorkloadViews(base, []string{"wl-a", "wl-b"})
	if len(views) != 2 {
		t.Fatalf("expected 2 views, got %d", len(views))
	}
	if views[0].Value != views[1].Value || views[0].ResourceID != views[1].ResourceID {
		t.Fatal("views must reuse same resource signal values")
	}
	if views[0].WorkloadID == views[1].WorkloadID {
		t.Fatal("workload ids must differ")
	}
}

func TestEngineEndToEnd(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	pid := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"
	rid := model.ResourceID("tenant-a", pid)
	wid := model.WorkloadID("tenant-a", "c1", "ns", "Deployment", "api")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "tenant-a", ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertCloudResource(model.CloudResource{
		ID: rid, TenantID: "tenant-a", Provider: "azure", ProviderID: pid,
		Type: "Microsoft.Storage/storageAccounts", Name: "sa1", Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, map[string]string{"sku": `{"name":"Standard_LRS"}`}, now)
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("tenant-a", wid, rid), TenantID: "tenant-a",
		SourceID: wid, TargetID: rid, SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusActive, Confidence: 0.7, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID("tenant-a", rid, "Transactions", "Total", now),
		TenantID: "tenant-a", ResourceID: rid, MetricName: "Transactions", Aggregation: "Total",
		Value: 12, Timestamp: now, CollectedAt: now,
	})
	_ = st.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID("tenant-a", rid, "SuccessE2ELatency", "Average", now),
		TenantID: "tenant-a", ResourceID: rid, MetricName: "SuccessE2ELatency", Aggregation: "Average",
		Value: 15, Timestamp: now, CollectedAt: now,
	})

	eng := &normalize.Engine{
		Store: st, TenantID: "tenant-a",
		Budget: normalize.Budget{MaxPerResource: 50, MaxGlobal: 500},
		Now:    func() time.Time { return now },
	}
	res, err := eng.Run()
	if err != nil {
		t.Fatal(err)
	}
	if res.Signals < 2 {
		t.Fatalf("expected signals, got %+v", res)
	}
	list, _ := st.ListNormalizedSignals("tenant-a", rid)
	foundTraffic := false
	for _, s := range list {
		if s.Signal == model.SignalTraffic {
			foundTraffic = true
		}
		if s.SourceTime.IsZero() || s.ProcessedTime.IsZero() {
			t.Fatalf("freshness missing: %+v", s)
		}
		if s.ShortResourceID == "" || s.ShortResourceID == pid {
			t.Fatalf("must use short id, got %q", s.ShortResourceID)
		}
	}
	if !foundTraffic {
		t.Fatalf("traffic missing: %+v", list)
	}
}

func indexSignals(signals []model.NormalizedSignal) map[string]model.NormalizedSignal {
	out := map[string]model.NormalizedSignal{}
	for _, s := range signals {
		out[s.Signal] = s
	}
	return out
}

func TestNormalizeEndpointPassiveRED(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	eid := model.EndpointID("t1", "api.stripe.com", 443, "https")
	_ = st.UpsertEndpoint(model.Endpoint{
		ID: eid, TenantID: "t1", Hostname: "api.stripe.com", Port: 443, Protocol: "https",
		Provider: "stripe", Type: "known-provider", Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID("t1", eid, "request_count", "Total", now),
		TenantID: "t1", ResourceID: eid, MetricName: "request_count", Aggregation: "Total",
		Value: 250, Unit: "count", Timestamp: now, CollectedAt: now,
	})
	_ = st.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID("t1", eid, "error_count", "Total", now),
		TenantID: "t1", ResourceID: eid, MetricName: "error_count", Aggregation: "Total",
		Value: 4, Unit: "count", Timestamp: now, CollectedAt: now,
	})
	_ = st.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID("t1", eid, "duration_seconds", "Average", now),
		TenantID: "t1", ResourceID: eid, MetricName: "duration_seconds", Aggregation: "Average",
		Value: 0.038, Unit: "seconds", Timestamp: now, CollectedAt: now,
	})

	eng := &normalize.Engine{Store: st, TenantID: "t1", Budget: normalize.Budget{MaxPerResource: 100, MaxGlobal: 1000}, Now: func() time.Time { return now }}
	res, err := eng.Run()
	if err != nil {
		t.Fatal(err)
	}
	if res.Signals == 0 {
		t.Fatalf("expected endpoint signals, got %+v", res)
	}
	list, err := st.ListNormalizedSignals("t1", eid)
	if err != nil {
		t.Fatal(err)
	}
	by := indexSignals(list)
	if by[model.SignalTraffic].Value != 250 || by[model.SignalErrors].Value != 4 {
		t.Fatalf("unexpected signals: %+v", by)
	}
	if by[model.SignalLatency].Status != model.SignalStatusOK || by[model.SignalLatency].Value != 0.038 {
		t.Fatalf("latency: %+v", by[model.SignalLatency])
	}
}

