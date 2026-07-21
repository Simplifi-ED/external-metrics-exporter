package azure

import (
	"context"
	"fmt"
	"strings"
)

// FakeQuerier is an in-memory Azure querier for unit/kind tests.
type FakeQuerier struct {
	ResourcesBySub     map[string][]Resource
	ScopeFailures      map[string]ScopeError
	IPChains           map[string]PrivateEndpointChain
	ClusterInfra       map[string]ClusterInfra
	IdentitiesByClient map[string]ManagedIdentity
	FederatedByMI      map[string][]FederatedCredential
	RoleAssignments    map[string][]RoleAssignment
	Auth               string
}

func NewFakeQuerier() *FakeQuerier {
	return &FakeQuerier{
		ResourcesBySub:     map[string][]Resource{},
		ScopeFailures:      map[string]ScopeError{},
		IPChains:           map[string]PrivateEndpointChain{},
		ClusterInfra:       map[string]ClusterInfra{},
		IdentitiesByClient: map[string]ManagedIdentity{},
		FederatedByMI:      map[string][]FederatedCredential{},
		RoleAssignments:    map[string][]RoleAssignment{},
		Auth:               "workload-identity",
	}
}

func (f *FakeQuerier) AuthMode() string {
	if f.Auth == "" {
		return "workload-identity"
	}
	return f.Auth
}

func (f *FakeQuerier) ListResources(_ context.Context, subscriptions []string, resourceTypes []string) ([]Resource, []ScopeError, error) {
	allow := map[string]struct{}{}
	for _, t := range resourceTypes {
		allow[strings.ToLower(t)] = struct{}{}
	}
	var out []Resource
	var errs []ScopeError
	for _, sub := range subscriptions {
		if se, ok := f.ScopeFailures[sub]; ok {
			errs = append(errs, se)
			continue
		}
		for _, r := range f.ResourcesBySub[sub] {
			if _, ok := allow[strings.ToLower(r.Type)]; ok || len(allow) == 0 {
				out = append(out, r)
			}
		}
	}
	return out, errs, nil
}

func (f *FakeQuerier) ResolvePrivateIP(_ context.Context, ip string) (*PrivateEndpointChain, error) {
	chain, ok := f.IPChains[ip]
	if !ok {
		return nil, nil
	}
	cp := chain
	return &cp, nil
}

func (f *FakeQuerier) ListClusterInfrastructure(_ context.Context, aksResourceID string) (*ClusterInfra, error) {
	infra, ok := f.ClusterInfra[aksResourceID]
	if !ok {
		return nil, fmt.Errorf("cluster infrastructure not found for %s", aksResourceID)
	}
	cp := infra
	return &cp, nil
}

func (f *FakeQuerier) ResolveManagedIdentityByClientID(_ context.Context, clientID string) (*ManagedIdentity, error) {
	mi, ok := f.IdentitiesByClient[strings.ToLower(clientID)]
	if !ok {
		for k, v := range f.IdentitiesByClient {
			if strings.EqualFold(k, clientID) {
				mi, ok = v, true
				break
			}
		}
	}
	if !ok {
		return nil, nil
	}
	cp := mi
	return &cp, nil
}

func (f *FakeQuerier) ListFederatedCredentials(_ context.Context, managedIdentityID string) ([]FederatedCredential, error) {
	if creds, ok := f.FederatedByMI[strings.ToLower(managedIdentityID)]; ok {
		return append([]FederatedCredential(nil), creds...), nil
	}
	for k, creds := range f.FederatedByMI {
		if strings.EqualFold(k, managedIdentityID) {
			return append([]FederatedCredential(nil), creds...), nil
		}
	}
	return nil, nil
}

func (f *FakeQuerier) ListRoleAssignments(_ context.Context, principalID string) ([]RoleAssignment, error) {
	if ras, ok := f.RoleAssignments[strings.ToLower(principalID)]; ok {
		return append([]RoleAssignment(nil), ras...), nil
	}
	for k, ras := range f.RoleAssignments {
		if strings.EqualFold(k, principalID) {
			return append([]RoleAssignment(nil), ras...), nil
		}
	}
	return nil, nil
}
