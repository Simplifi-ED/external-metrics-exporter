package capacity_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/capacity"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestResolveSKULimitsAndHistory(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := time.Now().UTC()
	pid := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"
	rid := model.ResourceID("tenant-a", pid)
	wid := model.WorkloadID("tenant-a", "c1", "ns", "Deployment", "api")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "tenant-a", ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertCloudResource(model.CloudResource{
		ID: rid, TenantID: "tenant-a", Provider: "azure", ProviderID: pid,
		Type: "Microsoft.Storage/storageAccounts", Name: "sa1", Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, map[string]string{"sku": `{"name":"Standard_LRS"}`, "subscriptionId": "sub", "region": "westeurope"}, now)
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("tenant-a", wid, rid), TenantID: "tenant-a",
		SourceID: wid, TargetID: rid, SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusActive, Confidence: 0.6, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})

	eng := &capacity.Engine{
		Store: st, TenantID: "tenant-a",
		SoftLimits: []capacity.CatalogEntry{{
			ResourceType: "Microsoft.Storage/storageAccounts", Name: "ingress-alert", Value: 1e9, Unit: "bytes/s", Kind: model.LimitKindSoft, Confidence: 1,
		}},
	}
	res, err := eng.Run(now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Enriched != 1 {
		t.Fatalf("expected enriched=1, got %+v", res)
	}
	limits, _ := st.ListCapacityLimits(rid, true)
	if len(limits) < 2 {
		t.Fatalf("expected catalog limits, got %+v", limits)
	}
	var hard, soft bool
	for _, lim := range limits {
		if lim.Name == "" || lim.Unit == "" || lim.Source == "" || lim.EffectiveAt.IsZero() || lim.LastVerifiedAt.IsZero() {
			t.Fatalf("incomplete metadata: %+v", lim)
		}
		if lim.Kind == model.LimitKindHard {
			hard = true
		}
		if lim.Kind == model.LimitKindSoft {
			soft = true
		}
	}
	if !hard || !soft {
		t.Fatalf("expected hard and soft limits, got %+v", limits)
	}

	// SKU change -> replace limits, keep history
	_ = st.UpsertCloudResource(model.CloudResource{
		ID: rid, TenantID: "tenant-a", Provider: "azure", ProviderID: pid,
		Type: "Microsoft.Storage/storageAccounts", Name: "sa1", Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, map[string]string{"sku": `{"name":"Premium_LRS"}`, "subscriptionId": "sub", "region": "westeurope"}, now)
	_, err = eng.Run(now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	active, _ := st.ListCapacityLimits(rid, true)
	foundPremium := false
	for _, lim := range active {
		if lim.Name == "ingress" && lim.Value == 25*1024*1024*1024 {
			foundPremium = true
		}
	}
	if !foundPremium {
		t.Fatalf("expected premium ingress limit, got %+v", active)
	}
}

func TestPreferQuotaOverride(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := time.Now().UTC()
	pid := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Cache/Redis/r1"
	rid := model.ResourceID("tenant-a", pid)
	wid := model.WorkloadID("tenant-a", "c1", "ns", "Deployment", "api")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "tenant-a", ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertCloudResource(model.CloudResource{
		ID: rid, TenantID: "tenant-a", Provider: "azure", ProviderID: pid,
		Type: "Microsoft.Cache/Redis", Name: "r1", Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, map[string]string{"sku": `{"name":"Standard"}`}, now)
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("tenant-a", wid, rid), TenantID: "tenant-a",
		SourceID: wid, TargetID: rid, SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusConfirmed, Confidence: 0.9, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})

	eng := &capacity.Engine{
		Store: st, TenantID: "tenant-a",
		QuotaOverrides: func(string) map[string]float64 {
			return map[string]float64{"connections": 12345}
		},
	}
	_, err := eng.Run(now)
	if err != nil {
		t.Fatal(err)
	}
	limits, _ := st.ListCapacityLimits(rid, true)
	for _, lim := range limits {
		if lim.Name == "connections" {
			if lim.Value != 12345 || lim.Source != "provider-quota" {
				t.Fatalf("quota override not applied: %+v", lim)
			}
			return
		}
	}
	t.Fatal("connections limit missing")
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
