package blast_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/blast"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestBlastRadiusDirectTransitiveAndReject(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	rid := model.ResourceID("t1", "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa")
	wlB := model.WorkloadID("t1", "c1", "ns", "Deployment", "b")
	wlA := model.WorkloadID("t1", "c1", "ns", "Deployment", "a")
	wlRejected := model.WorkloadID("t1", "c2", "ns", "Deployment", "rej")

	_ = st.UpsertCloudResource(model.CloudResource{
		ID: rid, TenantID: "t1", Provider: "azure", ProviderID: "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa",
		Type: "Microsoft.Storage/storageAccounts", Name: "sa", Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, nil, now)
	_ = st.UpsertWorkload(model.Workload{ID: wlB, TenantID: "t1", ClusterID: "c1", Namespace: "ns", Name: "b", Kind: "Deployment", Criticality: 1, Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertWorkload(model.Workload{ID: wlA, TenantID: "t1", ClusterID: "c1", Namespace: "ns", Name: "a", Kind: "Deployment", Criticality: 5, Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertWorkload(model.Workload{ID: wlRejected, TenantID: "t1", ClusterID: "c2", Namespace: "ns", Name: "rej", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})

	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("t1", wlB, rid), TenantID: "t1", SourceID: wlB, TargetID: rid,
		SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusActive, Confidence: 0.8, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("t1", wlA, wlB), TenantID: "t1", SourceID: wlA, TargetID: wlB,
		SourceType: model.EntityWorkload, TargetType: model.EntityWorkload,
		Status: model.DepStatusActive, Confidence: 0.6, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("t1", wlRejected, rid), TenantID: "t1", SourceID: wlRejected, TargetID: rid,
		SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusRejected, Confidence: 0, Active: false, FirstSeenAt: now, LastSeenAt: now,
	})

	eng := &blast.Engine{Store: st, TenantID: "t1"}
	out, err := eng.ForResource(rid)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Direct) != 1 || out.Direct[0].WorkloadName != "b" {
		t.Fatalf("direct: %+v", out.Direct)
	}
	if out.Direct[0].Confidence != 0.8 {
		t.Fatal("confidence missing")
	}
	if len(out.Transitive) != 1 || out.Transitive[0].WorkloadName != "a" {
		t.Fatalf("transitive: %+v", out.Transitive)
	}
	if out.Transitive[0].Criticality != 5 {
		t.Fatal("criticality missing")
	}
	for _, item := range append(out.Direct, out.Transitive...) {
		if item.WorkloadName == "rej" {
			t.Fatal("rejected must be excluded")
		}
	}
	if len(out.Clusters) != 1 || out.Clusters[0] != "c1" {
		t.Fatalf("clusters: %+v", out.Clusters)
	}
}
