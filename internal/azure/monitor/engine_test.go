package monitor_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/azure/monitor"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestDiscoverDefinitionsAndCache(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	seedActiveResource(t, st, "tenant-a", "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1", "Microsoft.Storage/storageAccounts", "sa1", "westeurope", "sub")

	fake := monitor.NewFakeClient()
	fake.Definitions["/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"] = []monitor.MetricDef{{
		Name: "Transactions", Unit: "Count", Aggregations: []string{"Total", "Average"}, Dimensions: []string{"APIName"},
	}}

	now := time.Date(2026, 7, 18, 10, 0, 0, 0, time.UTC)
	eng := &monitor.Engine{
		Store: st, Client: fake, TenantID: "tenant-a",
		DefinitionTTL: 6 * time.Hour, Now: func() time.Time { return now },
	}
	res, err := eng.DiscoverDefinitions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Refreshed != 1 {
		t.Fatalf("expected refreshed=1, got %+v", res)
	}
	defs, _ := st.ListMetricDefinitions(model.ResourceID("tenant-a", "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"), now)
	if len(defs) != 1 || defs[0].ProviderMetricName != "Transactions" {
		t.Fatalf("unexpected defs: %+v", defs)
	}

	res, err = eng.DiscoverDefinitions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Cached != 1 || res.Refreshed != 0 {
		t.Fatalf("expected cache hit, got %+v", res)
	}

	// Expire cache
	later := now.Add(7 * time.Hour)
	eng.Now = func() time.Time { return later }
	res, err = eng.DiscoverDefinitions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Refreshed != 1 {
		t.Fatalf("expected refresh after TTL, got %+v", res)
	}
}

func TestSkipCandidateOnly(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := time.Now().UTC()
	rid := model.ResourceID("tenant-a", "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/candidate")
	wid := model.WorkloadID("tenant-a", "c1", "ns", "Deployment", "api")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "tenant-a", ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertCloudResource(model.CloudResource{
		ID: rid, TenantID: "tenant-a", Provider: "azure",
		ProviderID: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/candidate",
		Type: "Microsoft.Storage/storageAccounts", Name: "candidate", Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, map[string]string{"subscriptionId": "sub", "region": "westeurope"}, now)
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("tenant-a", wid, rid), TenantID: "tenant-a",
		SourceID: wid, TargetID: rid, SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusCandidate, Confidence: 0.2, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})

	fake := monitor.NewFakeClient()
	fake.Definitions["/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/candidate"] = []monitor.MetricDef{{Name: "Transactions"}}
	eng := &monitor.Engine{Store: st, Client: fake, TenantID: "tenant-a"}
	res, err := eng.DiscoverDefinitions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Refreshed != 0 {
		t.Fatalf("candidate must be skipped, got %+v", res)
	}
}

func TestCollectBatchSizeAndThrottling(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	fake := monitor.NewFakeClient()
	fake.ThrottleN = 1
	slept := 0
	now := time.Date(2026, 7, 18, 12, 0, 0, 0, time.UTC)

	for i := 0; i < 3; i++ {
		pid := fmt.Sprintf("/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa%d", i)
		seedActiveResource(t, st, "tenant-a", pid, "Microsoft.Storage/storageAccounts", fmt.Sprintf("sa%d", i), "westeurope", "sub")
		rid := model.ResourceID("tenant-a", pid)
		_ = st.UpsertMetricDefinitions([]model.MetricDefinition{{
			ID: model.MetricDefinitionID("tenant-a", rid, "Transactions"),
			TenantID: "tenant-a", ResourceID: rid, ResourceType: "Microsoft.Storage/storageAccounts",
			ProviderMetricName: "Transactions", Aggregations: []string{"Total"},
			FetchedAt: now, ExpiresAt: now.Add(time.Hour),
		}})
		fake.Samples[pid] = []monitor.Sample{{
			ResourceID: pid, MetricName: "Transactions", Aggregation: "Total", Value: float64(i), Timestamp: now,
		}}
	}

	eng := &monitor.Engine{
		Store: st, Client: fake, TenantID: "tenant-a",
		BatchSize: 2, Lookback: 5 * time.Minute, MaxRetries: 3,
		Now: func() time.Time { return now },
		Sleep: func(time.Duration) { slept++ },
	}
	res, err := eng.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Throttled < 1 {
		t.Fatalf("expected throttle, got %+v", res)
	}
	if slept < 1 {
		t.Fatal("expected backoff sleep")
	}
	for _, n := range fake.BatchSizes {
		if n > 2 {
			t.Fatalf("batch size exceeded: %d", n)
		}
	}
	if res.Collected < 1 {
		t.Fatalf("expected samples collected, got %+v", res)
	}
}

func TestUnsupportedResource(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	pid := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/empty"
	seedActiveResource(t, st, "tenant-a", pid, "Microsoft.Storage/storageAccounts", "empty", "westeurope", "sub")
	fake := monitor.NewFakeClient()
	eng := &monitor.Engine{Store: st, Client: fake, TenantID: "tenant-a"}
	res, err := eng.DiscoverDefinitions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Unsupported != 1 {
		t.Fatalf("expected unsupported, got %+v", res)
	}
	tel, err := st.GetResourceTelemetry(model.ResourceID("tenant-a", pid))
	if err != nil || tel.Status != model.TelemetryStatusUnsupported {
		t.Fatalf("telemetry: %+v err=%v", tel, err)
	}
}

func TestPreserveLastKnownOnFailure(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	pid := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"
	seedActiveResource(t, st, "tenant-a", pid, "Microsoft.Storage/storageAccounts", "sa1", "westeurope", "sub")
	rid := model.ResourceID("tenant-a", pid)
	now := time.Now().UTC()
	_ = st.UpsertMetricDefinitions([]model.MetricDefinition{{
		ID: model.MetricDefinitionID("tenant-a", rid, "Transactions"),
		TenantID: "tenant-a", ResourceID: rid, ResourceType: "Microsoft.Storage/storageAccounts",
		ProviderMetricName: "Transactions", Aggregations: []string{"Total"},
		FetchedAt: now, ExpiresAt: now.Add(time.Hour),
	}})
	past := now.Add(-2 * time.Minute)
	_ = st.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID("tenant-a", rid, "Transactions", "Total", past),
		TenantID: "tenant-a", ResourceID: rid, MetricName: "Transactions", Aggregation: "Total",
		Value: 42, Timestamp: past, CollectedAt: past,
	})

	fake := monitor.NewFakeClient()
	fake.FailQuery = fmt.Errorf("boom")
	eng := &monitor.Engine{
		Store: st, Client: fake, TenantID: "tenant-a",
		Now: func() time.Time { return now }, Sleep: func(time.Duration) {},
	}
	_, _ = eng.Collect(context.Background())
	samples, err := st.ListLatestMetricSamples(rid)
	if err != nil || len(samples) != 1 || samples[0].Value != 42 {
		t.Fatalf("last known must remain: %+v err=%v", samples, err)
	}
	if samples[0].AgeSeconds < 60 {
		t.Fatalf("age must be exposed, got %v", samples[0].AgeSeconds)
	}
}

func TestBuildBatchesRespectsLimit(t *testing.T) {
	t.Parallel()
	items := make([]store.CollectibleResource, 5)
	batches := monitor.BuildBatches(items, 2)
	if len(batches) != 3 {
		t.Fatalf("expected 3 batches, got %d", len(batches))
	}
	for _, b := range batches {
		if len(b) > 2 {
			t.Fatalf("batch too large: %d", len(b))
		}
	}
}

func seedActiveResource(t *testing.T, st *store.SQLiteStore, tenant, providerID, typ, name, region, sub string) {
	t.Helper()
	now := time.Now().UTC()
	rid := model.ResourceID(tenant, providerID)
	wid := model.WorkloadID(tenant, "c1", "ns", "Deployment", "api")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: tenant, ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertCloudResource(model.CloudResource{
		ID: rid, TenantID: tenant, Provider: "azure", ProviderID: providerID, Type: typ, Name: name,
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, map[string]string{"subscriptionId": sub, "region": region, "sku": `{"name":"Standard_LRS"}`}, now)
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID(tenant, wid, rid), TenantID: tenant,
		SourceID: wid, TargetID: rid, SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusActive, Confidence: 0.6, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
}

func openStore(t *testing.T) *store.SQLiteStore {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}
