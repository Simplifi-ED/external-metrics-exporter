package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

func TestSetGetState(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "observer.db")

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.SetState("booted_at", "now"); err != nil {
		t.Fatalf("set state: %v", err)
	}
	got, err := st.GetState("booted_at")
	if err != nil {
		t.Fatalf("get state: %v", err)
	}
	if got != "now" {
		t.Fatalf("unexpected state value: %s", got)
	}
}

func TestListWorkloadDependenciesNestedQueries(t *testing.T) {
	t.Parallel()
	st, err := Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	wid := model.WorkloadID("t1", "c1", "demo-apps", "Deployment", "checkout-api")
	eid := model.EndpointID("t1", "api.stripe.com", 443, "https")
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
		Status: model.DepStatusActive, Confidence: 0.7, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertEvidence(model.Evidence{
		ID: model.EvidenceID("t1", "declared", wid, eid, "env:STRIPE_API"), TenantID: "t1", Type: "declared", Source: "env:STRIPE_API",
		SubjectID: wid, ObjectID: eid, Confidence: 0.3, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})

	views, err := st.ListWorkloadDependencies(wid)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 {
		t.Fatalf("expected 1 dep, got %d", len(views))
	}
	if len(views[0].Evidence) != 1 {
		t.Fatalf("expected evidence, got %#v", views[0].Evidence)
	}
	ep, ok := views[0].Target.(model.Endpoint)
	if !ok || ep.Hostname != "api.stripe.com" {
		t.Fatalf("expected endpoint target, got %#v", views[0].Target)
	}
}
