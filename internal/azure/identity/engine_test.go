package identity_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/azure"
	"github.com/omnivya/external-metrics-exporter/internal/azure/identity"
	"github.com/omnivya/external-metrics-exporter/internal/engine"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestResolveServiceAccountToManagedIdentityAndRBAC(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := time.Now().UTC()
	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "api")
	_ = st.UpsertWorkload(model.Workload{
		ID: wid, TenantID: "tenant-a", ClusterID: "cluster-a", Namespace: "application",
		Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertWorkloadIdentity(model.WorkloadIdentity{
		WorkloadID: wid, TenantID: "tenant-a", Namespace: "application",
		ServiceAccount: "workload-identity", ClientID: "client-123",
		Status: model.IdentityStatusUnresolved, FirstSeenAt: now, LastSeenAt: now,
	})

	saID := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"
	_ = st.UpsertResource(model.CloudResource{
		ID: model.ResourceID("tenant-a", saID), TenantID: "tenant-a", Provider: "azure",
		ProviderID: saID, Type: "Microsoft.Storage/storageAccounts", Name: "sa1",
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	})

	miID := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/mi1"
	fake := azure.NewFakeQuerier()
	fake.IdentitiesByClient["client-123"] = azure.ManagedIdentity{
		ID: miID, Name: "mi1", ClientID: "client-123", PrincipalID: "principal-1",
	}
	fake.FederatedByMI[miID] = []azure.FederatedCredential{{
		ID: miID + "/federatedIdentityCredentials/fic1",
		Subject: "system:serviceaccount:application:workload-identity",
		ParentIdentityID: miID,
	}}
	fake.RoleAssignments["principal-1"] = []azure.RoleAssignment{{
		ID: "/subscriptions/sub/providers/Microsoft.Authorization/roleAssignments/ra1",
		PrincipalID: "principal-1",
		RoleDefinitionID: "/subscriptions/sub/providers/Microsoft.Authorization/roleDefinitions/reader",
		RoleName: "Storage Blob Data Reader",
		Scope: saID,
	}}

	conf := &engine.ConfidenceEngine{Store: st}
	eng := &identity.Engine{Store: st, Querier: fake, TenantID: "tenant-a", ClusterID: "cluster-a", Confidence: conf}
	res, err := eng.Run(context.Background())
	if err != nil {
		t.Fatalf("identity run: %v", err)
	}
	if res.Resolved != 1 {
		t.Fatalf("expected resolved=1, got %+v", res)
	}
	if res.Authorized < 1 {
		t.Fatalf("expected authorized>=1, got %+v", res)
	}

	wi, err := st.GetWorkloadIdentity(wid)
	if err != nil {
		t.Fatal(err)
	}
	if wi.Status != model.IdentityStatusResolved || wi.ManagedIdentityID != miID {
		t.Fatalf("unexpected identity: %+v", wi)
	}

	deps, _ := st.ListWorkloadDependencies(wid)
	if len(deps) != 1 {
		t.Fatalf("expected 1 dep, got %d", len(deps))
	}
	if deps[0].Dependency.Status != model.DepStatusCandidate {
		t.Fatalf("RBAC-only must stay candidate, got %s", deps[0].Dependency.Status)
	}
	if len(deps[0].Evidence) == 0 || deps[0].Evidence[0].Type != model.EvidenceAuthorized {
		t.Fatalf("expected authorized evidence, got %+v", deps[0].Evidence)
	}
	if deps[0].Evidence[0].Attributes["roleName"] != "Storage Blob Data Reader" {
		t.Fatalf("role name not preserved: %+v", deps[0].Evidence[0].Attributes)
	}
}

func TestUnresolvedIncompleteAnnotations(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := time.Now().UTC()
	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "api")
	_ = st.UpsertWorkloadIdentity(model.WorkloadIdentity{
		WorkloadID: wid, TenantID: "tenant-a", Namespace: "application",
		ServiceAccount: "incomplete-sa", ClientID: "",
		Status: model.IdentityStatusUnresolved, FirstSeenAt: now, LastSeenAt: now,
	})
	fake := azure.NewFakeQuerier()
	eng := &identity.Engine{Store: st, Querier: fake, TenantID: "tenant-a"}
	res, err := eng.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Unresolved != 1 {
		t.Fatalf("expected unresolved=1, got %+v", res)
	}
}

func TestSubscriptionScopeStaysCandidate(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := time.Now().UTC()
	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "api")
	_ = st.UpsertWorkload(model.Workload{
		ID: wid, TenantID: "tenant-a", ClusterID: "cluster-a", Namespace: "application",
		Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertWorkloadIdentity(model.WorkloadIdentity{
		WorkloadID: wid, TenantID: "tenant-a", Namespace: "application",
		ServiceAccount: "wi", ClientID: "client-xyz",
		Status: model.IdentityStatusUnresolved, FirstSeenAt: now, LastSeenAt: now,
	})
	sa1 := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1"
	sa2 := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.KeyVault/vaults/kv1"
	_ = st.UpsertResource(model.CloudResource{ID: model.ResourceID("tenant-a", sa1), TenantID: "tenant-a", Provider: "azure", ProviderID: sa1, Type: "Microsoft.Storage/storageAccounts", Name: "sa1", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertResource(model.CloudResource{ID: model.ResourceID("tenant-a", sa2), TenantID: "tenant-a", Provider: "azure", ProviderID: sa2, Type: "Microsoft.KeyVault/vaults", Name: "kv1", Active: true, FirstSeenAt: now, LastSeenAt: now})

	miID := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/mi1"
	fake := azure.NewFakeQuerier()
	fake.IdentitiesByClient["client-xyz"] = azure.ManagedIdentity{ID: miID, Name: "mi1", ClientID: "client-xyz", PrincipalID: "p1"}
	fake.FederatedByMI[miID] = []azure.FederatedCredential{{
		Subject: "system:serviceaccount:application:wi", ParentIdentityID: miID,
	}}
	fake.RoleAssignments["p1"] = []azure.RoleAssignment{{
		PrincipalID: "p1", RoleName: "Reader", Scope: "/subscriptions/sub",
	}}

	conf := &engine.ConfidenceEngine{Store: st}
	eng := &identity.Engine{Store: st, Querier: fake, TenantID: "tenant-a", Confidence: conf}
	res, err := eng.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Authorized < 2 {
		t.Fatalf("expected subscription expansion, got %+v", res)
	}
	deps, _ := st.ListWorkloadDependencies(wid)
	for _, d := range deps {
		if d.Dependency.Status == model.DepStatusConfirmed {
			t.Fatal("subscription RBAC must not confirm without additional evidence")
		}
	}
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
