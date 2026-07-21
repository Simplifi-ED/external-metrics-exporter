package engine

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestScoreAntiDoubleCounting(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	score := Score([]model.Evidence{
		{Type: model.EvidenceDNSObserved, Confidence: 0.40, Active: true, LastSeenAt: now},
		{Type: model.EvidenceDNSObserved, Confidence: 0.40, Active: true, LastSeenAt: now},
		{Type: model.EvidenceDeclared, Confidence: 0.30, Active: true, LastSeenAt: now},
	}, nil)
	if score != 0.70 {
		t.Fatalf("expected 0.70, got %v", score)
	}
}

func TestClassifyThresholds(t *testing.T) {
	t.Parallel()
	th := DefaultThresholds()
	if Classify(0.90, th) != model.DepStatusConfirmed {
		t.Fatal("expected confirmed")
	}
	if Classify(0.60, th) != model.DepStatusActive {
		t.Fatal("expected active")
	}
	if Classify(0.25, th) != model.DepStatusCandidate {
		t.Fatal("expected candidate")
	}
	if Classify(0.10, th) != model.DepStatusWeak {
		t.Fatal("expected weak")
	}
	if Classify(-1, th) != model.DepStatusRejected {
		t.Fatal("expected rejected")
	}
}

func TestRBACOnlyRemainsCandidate(t *testing.T) {
	t.Parallel()
	st := openConfidenceStore(t)
	now := time.Now().UTC()
	wid := model.WorkloadID("t1", "c1", "ns", "Deployment", "api")
	rid := model.ResourceID("t1", "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "t1", ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertResource(model.CloudResource{ID: rid, TenantID: "t1", Provider: "azure", ProviderID: "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa", Type: "Microsoft.Storage/storageAccounts", Name: "sa", Active: true, FirstSeenAt: now, LastSeenAt: now})
	did := model.DependencyID("t1", wid, rid)
	dep := model.Dependency{ID: did, TenantID: "t1", SourceID: wid, TargetID: rid, SourceType: model.EntityWorkload, TargetType: model.EntityResource, Status: model.DepStatusCandidate, Active: true, FirstSeenAt: now, LastSeenAt: now}
	_ = st.UpsertDependency(dep)
	_ = st.UpsertEvidence(model.Evidence{
		ID: model.EvidenceID("t1", model.EvidenceAuthorized, wid, rid, "azure-rbac"),
		TenantID: "t1", Type: model.EvidenceAuthorized, Source: "azure-rbac",
		SubjectID: wid, ObjectID: rid, Confidence: 0.20, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})

	eng := &ConfidenceEngine{Store: st}
	out, err := eng.Apply(dep, now)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != model.DepStatusCandidate {
		t.Fatalf("expected candidate, got %s conf=%v", out.Status, out.Confidence)
	}
}

func TestCombinedEvidenceActive(t *testing.T) {
	t.Parallel()
	st := openConfidenceStore(t)
	now := time.Now().UTC()
	wid := model.WorkloadID("t1", "c1", "ns", "Deployment", "api")
	eid := model.EndpointID("t1", "sa.blob.core.windows.net", 443, "https")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "t1", ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertEndpoint(model.Endpoint{ID: eid, TenantID: "t1", Hostname: "sa.blob.core.windows.net", Port: 443, Protocol: "https", Active: true, FirstSeenAt: now, LastSeenAt: now})
	did := model.DependencyID("t1", wid, eid)
	dep := model.Dependency{ID: did, TenantID: "t1", SourceID: wid, TargetID: eid, SourceType: model.EntityWorkload, TargetType: model.EntityEndpoint, Active: true, FirstSeenAt: now, LastSeenAt: now}
	_ = st.UpsertDependency(dep)
	for _, typ := range []string{model.EvidenceDeclared, model.EvidenceAuthorized, model.EvidenceDNSObserved} {
		_ = st.UpsertEvidence(model.Evidence{
			ID: model.EvidenceID("t1", typ, wid, eid, "test"),
			TenantID: "t1", Type: typ, Source: "test", SubjectID: wid, ObjectID: eid,
			Confidence: WeightFor(typ), Active: true, FirstSeenAt: now, LastSeenAt: now,
		})
	}
	eng := &ConfidenceEngine{Store: st}
	out, err := eng.Apply(dep, now)
	if err != nil {
		t.Fatal(err)
	}
	if out.Confidence < 0.50 {
		t.Fatalf("expected >= active threshold, got %v", out.Confidence)
	}
	if out.Status != model.DepStatusConfirmed && out.Status != model.DepStatusActive {
		t.Fatalf("expected active/confirmed, got %s", out.Status)
	}
}

func TestManualRejectSticks(t *testing.T) {
	t.Parallel()
	st := openConfidenceStore(t)
	now := time.Now().UTC()
	wid := model.WorkloadID("t1", "c1", "ns", "Deployment", "api")
	eid := model.EndpointID("t1", "bad.example.com", 443, "https")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "t1", ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertEndpoint(model.Endpoint{ID: eid, TenantID: "t1", Hostname: "bad.example.com", Port: 443, Protocol: "https", Active: true, FirstSeenAt: now, LastSeenAt: now})
	did := model.DependencyID("t1", wid, eid)
	dep := model.Dependency{ID: did, TenantID: "t1", SourceID: wid, TargetID: eid, SourceType: model.EntityWorkload, TargetType: model.EntityEndpoint, Active: true, FirstSeenAt: now, LastSeenAt: now}
	_ = st.UpsertDependency(dep)
	_ = st.UpsertEvidence(model.Evidence{
		ID: model.EvidenceID("t1", model.EvidenceNetworkObserved, wid, eid, "runtime"),
		TenantID: "t1", Type: model.EvidenceNetworkObserved, Source: "runtime",
		SubjectID: wid, ObjectID: eid, Confidence: 0.60, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})

	eng := &ConfidenceEngine{Store: st}
	out, err := eng.Override("t1", did, "reject", now)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != model.DepStatusRejected {
		t.Fatalf("expected rejected, got %s", out.Status)
	}
	views, _ := st.ListWorkloadDependencies(wid)
	for _, v := range views {
		if v.Dependency.ID == did {
			t.Fatal("rejected dependency must not appear in active views")
		}
	}
}

func TestReactivateWithNewEvidence(t *testing.T) {
	t.Parallel()
	st := openConfidenceStore(t)
	now := time.Now().UTC()
	wid := model.WorkloadID("t1", "c1", "ns", "Deployment", "api")
	eid := model.EndpointID("t1", "svc.example.com", 443, "https")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "t1", ClusterID: "c1", Namespace: "ns", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertEndpoint(model.Endpoint{ID: eid, TenantID: "t1", Hostname: "svc.example.com", Port: 443, Protocol: "https", Active: true, FirstSeenAt: now, LastSeenAt: now})
	did := model.DependencyID("t1", wid, eid)
	dep := model.Dependency{
		ID: did, TenantID: "t1", SourceID: wid, TargetID: eid,
		SourceType: model.EntityWorkload, TargetType: model.EntityEndpoint,
		Status: model.DepStatusInactive, Confidence: 0, Active: false, FirstSeenAt: now, LastSeenAt: now,
	}
	_ = st.UpsertDependency(dep)
	_ = st.UpsertEvidence(model.Evidence{
		ID: model.EvidenceID("t1", model.EvidenceNetworkObserved, wid, eid, "runtime"),
		TenantID: "t1", Type: model.EvidenceNetworkObserved, Source: "runtime",
		SubjectID: wid, ObjectID: eid, Confidence: 0.60, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	eng := &ConfidenceEngine{Store: st}
	out, err := eng.Apply(dep, now)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != model.DepStatusActive || !out.Active {
		t.Fatalf("expected reactivated active, got status=%s active=%v", out.Status, out.Active)
	}
}

func TestCrossTenantOverrideRejected(t *testing.T) {
	t.Parallel()
	st := openConfidenceStore(t)
	now := time.Now().UTC()
	wid := model.WorkloadID("t1", "c1", "ns", "Deployment", "api")
	eid := model.EndpointID("t1", "svc.example.com", 443, "https")
	did := model.DependencyID("t1", wid, eid)
	_ = st.UpsertDependency(model.Dependency{
		ID: did, TenantID: "t1", SourceID: wid, TargetID: eid,
		SourceType: model.EntityWorkload, TargetType: model.EntityEndpoint,
		Status: model.DepStatusCandidate, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	eng := &ConfidenceEngine{Store: st}
	if _, err := eng.Override("other-tenant", did, "reject", now); err == nil {
		t.Fatal("expected cross-tenant rejection")
	}
}

func openConfidenceStore(t *testing.T) *store.SQLiteStore {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}
