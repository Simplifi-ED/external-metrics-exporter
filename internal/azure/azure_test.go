package azure_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/azure"
	"github.com/omnivya/external-metrics-exporter/internal/azure/cluster"
	"github.com/omnivya/external-metrics-exporter/internal/azure/inventory"
	"github.com/omnivya/external-metrics-exporter/internal/azure/privateendpoint"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestInventoryDiscoversAndDeletes(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	fake := azure.NewFakeQuerier()
	fake.ResourcesBySub["sub-a"] = []azure.Resource{{
		ID: "/subscriptions/sub-a/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1",
		Type: "Microsoft.Storage/storageAccounts", Name: "sa1",
		SubscriptionID: "sub-a", ResourceGroup: "rg", Region: "westeurope",
		SKU: map[string]string{"name": "Standard_LRS"},
	}}
	fake.ResourcesBySub["sub-b"] = []azure.Resource{{
		ID: "/subscriptions/sub-b/resourceGroups/rg/providers/Microsoft.KeyVault/vaults/kv1",
		Type: "Microsoft.KeyVault/vaults", Name: "kv1",
		SubscriptionID: "sub-b", ResourceGroup: "rg", Region: "westeurope",
	}}
	fake.ScopeFailures["sub-c"] = azure.ScopeError{Scope: "sub-c", Message: "forbidden", Code: "AuthorizationFailed"}

	eng := &inventory.Engine{
		Store: st, Querier: fake, TenantID: "tenant-a",
		Subscriptions: []string{"sub-a", "sub-b", "sub-c"},
	}
	res, err := eng.Run(context.Background())
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	if res.Discovered != 2 {
		t.Fatalf("expected 2 resources, got %d", res.Discovered)
	}
	if len(res.ScopeErrors) != 1 {
		t.Fatalf("expected 1 scope error, got %d", len(res.ScopeErrors))
	}
	active, _ := st.ListActiveResources("tenant-a")
	if len(active) != 2 {
		t.Fatalf("expected 2 active resources")
	}

	// Second run without sa1 -> deleted
	fake.ResourcesBySub["sub-a"] = nil
	res, err = eng.Run(context.Background())
	if err != nil {
		t.Fatalf("inventory2: %v", err)
	}
	if res.Deleted < 1 {
		t.Fatalf("expected deleted resource")
	}
}

func TestPrivateEndpointResolutionTopology(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := time.Now().UTC()
	wid := model.WorkloadID("tenant-a", "cluster-a", "app", "Deployment", "api")
	eid := model.EndpointID("tenant-a", "sa.blob.core.windows.net", 443, "https")
	_ = st.UpsertWorkload(model.Workload{ID: wid, TenantID: "tenant-a", ClusterID: "cluster-a", Namespace: "app", Name: "api", Kind: "Deployment", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertEndpoint(model.Endpoint{ID: eid, TenantID: "tenant-a", Hostname: "sa.blob.core.windows.net", Port: 443, Protocol: "https", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertEndpointIP(eid, "10.0.20.15", now)
	_ = st.UpsertDependency(model.Dependency{
		ID: model.DependencyID("tenant-a", wid, eid), TenantID: "tenant-a",
		SourceID: wid, TargetID: eid, SourceType: model.EntityWorkload, TargetType: model.EntityEndpoint,
		Status: model.DepStatusActive, Confidence: 0.6, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})

	fake := azure.NewFakeQuerier()
	fake.IPChains["10.0.20.15"] = azure.PrivateEndpointChain{
		IPAddress: "10.0.20.15",
		NetworkInterfaceID: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Network/networkInterfaces/nic1",
		PrivateEndpointID: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Network/privateEndpoints/pe1",
		TargetResourceID: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/sa1",
		TargetSubresource: "blob",
		TargetResourceType: "Microsoft.Storage/storageAccounts",
		TargetResourceName: "sa1",
	}

	eng := &privateendpoint.Engine{Store: st, Querier: fake, TenantID: "tenant-a"}
	res, err := eng.Run(context.Background())
	if err != nil {
		t.Fatalf("pe resolve: %v", err)
	}
	if res.Resolved != 1 {
		t.Fatalf("expected resolved=1, got %+v", res)
	}

	rels, _ := st.ListRelationsByType("tenant-a", "PRIVATE_ENDPOINT_TARGETS_RESOURCE")
	if len(rels) != 1 {
		t.Fatalf("expected PE target relation")
	}
	deps, _ := st.ListWorkloadDependencies(wid)
	found := false
	for _, d := range deps {
		for _, ev := range d.Evidence {
			if ev.Type == model.EvidencePrivateEndpointResolved {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("expected private-endpoint-resolved evidence on workload")
	}
}

func TestUnresolvedPrivateIPKept(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := time.Now().UTC()
	eid := model.EndpointID("tenant-a", "unknown.example.com", 0, "")
	_ = st.UpsertEndpoint(model.Endpoint{ID: eid, TenantID: "tenant-a", Hostname: "unknown.example.com", Active: true, FirstSeenAt: now, LastSeenAt: now})
	_ = st.UpsertEndpointIP(eid, "10.0.99.99", now)

	eng := &privateendpoint.Engine{Store: st, Querier: azure.NewFakeQuerier(), TenantID: "tenant-a"}
	res, err := eng.Run(context.Background())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Unresolved != 1 {
		t.Fatalf("expected unresolved, got %+v", res)
	}
	ep, err := st.GetEndpoint(eid)
	if err != nil || !ep.Active {
		t.Fatalf("endpoint must remain registered")
	}
}

func TestClusterInfrastructureDiscovery(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	fake := azure.NewFakeQuerier()
	aks := "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.ContainerService/managedClusters/aks1"
	fake.ClusterInfra[aks] = azure.ClusterInfra{
		ClusterResourceID: aks,
		LoadBalancers: []azure.Resource{{ID: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Network/loadBalancers/lb1", Type: "Microsoft.Network/loadBalancers", Name: "lb1", SubscriptionID: "sub", ResourceGroup: "rg"}},
		PublicIPs: []azure.Resource{{ID: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Network/publicIPAddresses/pip1", Type: "Microsoft.Network/publicIPAddresses", Name: "pip1", SubscriptionID: "sub", ResourceGroup: "rg"}},
		Subnets: []azure.Resource{{ID: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Network/virtualNetworks/vnet/subnets/nodes", Type: "Microsoft.Network/virtualNetworks/subnets", Name: "nodes", SubscriptionID: "sub", ResourceGroup: "rg"}},
		NATGateways: []azure.Resource{{ID: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Network/natGateways/nat1", Type: "Microsoft.Network/natGateways", Name: "nat1", SubscriptionID: "sub", ResourceGroup: "rg"}},
		AppGateways: []azure.Resource{{ID: "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.Network/applicationGateways/agw1", Type: "Microsoft.Network/applicationGateways", Name: "agw1", SubscriptionID: "sub", ResourceGroup: "rg"}},
	}

	eng := &cluster.Engine{
		Store: st, Querier: fake, TenantID: "tenant-a", ClusterID: "cluster-a", AKSResourceID: aks,
	}
	res, err := eng.Run(context.Background())
	if err != nil {
		t.Fatalf("cluster infra: %v", err)
	}
	if res.Resources < 5 {
		t.Fatalf("expected cluster resources, got %d", res.Resources)
	}
	lbs, _ := st.ListRelationsByType("tenant-a", "CLUSTER_USES_LOAD_BALANCER")
	if len(lbs) != 1 {
		t.Fatalf("expected LB association")
	}
	nats, _ := st.ListRelationsByType("tenant-a", "CLUSTER_EGRESS_VIA_NAT_GATEWAY")
	if len(nats) != 1 {
		t.Fatalf("expected NAT egress association")
	}
}

func TestAuthModeWorkloadIdentity(t *testing.T) {
	t.Parallel()
	fake := azure.NewFakeQuerier()
	if fake.AuthMode() != "workload-identity" {
		t.Fatalf("expected workload-identity auth mode")
	}
}

func openStore(t *testing.T) *store.SQLiteStore {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "azure.db"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}
