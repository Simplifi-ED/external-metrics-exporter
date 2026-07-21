package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

type GenericHTTPS struct{}

func NewGenericHTTPS() *GenericHTTPS { return &GenericHTTPS{} }

func (a *GenericHTTPS) Name() string { return "generic-https" }

func (a *GenericHTTPS) Match(_ context.Context, endpoint model.Endpoint) (bool, error) {
	if endpoint.Hostname == "" {
		return false, nil
	}
	return isHTTPSEndpoint(endpoint) || endpoint.Protocol == "" || endpoint.Port == 443, nil
}

func (a *GenericHTTPS) Capabilities() Capabilities {
	return Capabilities{Match: true, DiscoverAccount: false, FetchUsage: false, FetchLimits: false, FetchHealth: false, Quota: false}
}

func (a *GenericHTTPS) DiscoverAccount(context.Context, model.Endpoint) (*Account, error) {
	return nil, fmt.Errorf("discover account unsupported")
}

func (a *GenericHTTPS) FetchUsage(context.Context, Account) ([]UsageMetric, error) {
	return nil, fmt.Errorf("usage unsupported")
}

func (a *GenericHTTPS) FetchLimits(context.Context, Account) ([]model.CapacityLimit, error) {
	return nil, fmt.Errorf("limits unsupported")
}

func (a *GenericHTTPS) FetchHealth(context.Context, Account) (*ProviderHealth, error) {
	return nil, fmt.Errorf("health unsupported")
}

type GenericTCP struct{}

func NewGenericTCP() *GenericTCP { return &GenericTCP{} }

func (a *GenericTCP) Name() string { return "generic-tcp" }

func (a *GenericTCP) Match(_ context.Context, endpoint model.Endpoint) (bool, error) {
	if endpoint.Hostname == "" && endpoint.IPAddress == "" {
		return false, nil
	}
	return isTCPEndpoint(endpoint), nil
}

func (a *GenericTCP) Capabilities() Capabilities {
	return Capabilities{Match: true, Quota: false}
}

func (a *GenericTCP) DiscoverAccount(context.Context, model.Endpoint) (*Account, error) {
	return nil, fmt.Errorf("discover account unsupported")
}

func (a *GenericTCP) FetchUsage(context.Context, Account) ([]UsageMetric, error) {
	return nil, fmt.Errorf("usage unsupported")
}

func (a *GenericTCP) FetchLimits(context.Context, Account) ([]model.CapacityLimit, error) {
	return nil, fmt.Errorf("limits unsupported")
}

func (a *GenericTCP) FetchHealth(context.Context, Account) (*ProviderHealth, error) {
	return nil, fmt.Errorf("health unsupported")
}

// KnownDomainAdapter matches hostnames to a named SaaS provider.
type KnownDomainAdapter struct {
	name    string
	domains []string
	caps    Capabilities
	usage   []UsageMetric
	limits  []model.CapacityLimit
	health  *ProviderHealth
	failAPI bool
}

func NewKnownDomainAdapter(name string, domains []string) *KnownDomainAdapter {
	return &KnownDomainAdapter{
		name: name, domains: domains,
		caps: Capabilities{Match: true, DiscoverAccount: true, FetchUsage: true, FetchLimits: true, FetchHealth: true, Quota: true},
	}
}

func (a *KnownDomainAdapter) Name() string { return a.name }

func (a *KnownDomainAdapter) Match(_ context.Context, endpoint model.Endpoint) (bool, error) {
	return hostMatches(endpoint.Hostname, a.domains), nil
}

func (a *KnownDomainAdapter) Capabilities() Capabilities { return a.caps }

func (a *KnownDomainAdapter) SetCapabilities(c Capabilities) { a.caps = c }

func (a *KnownDomainAdapter) SetMockData(usage []UsageMetric, limits []model.CapacityLimit, health *ProviderHealth) {
	a.usage, a.limits, a.health = usage, limits, health
}

func (a *KnownDomainAdapter) SetFailAPI(v bool) { a.failAPI = v }

func (a *KnownDomainAdapter) DiscoverAccount(_ context.Context, endpoint model.Endpoint) (*Account, error) {
	if !a.caps.DiscoverAccount {
		return nil, fmt.Errorf("discover account unsupported")
	}
	return &Account{
		ID: a.name + ":" + strings.ToLower(endpoint.Hostname),
		Provider: a.name, Name: endpoint.Hostname,
		Attrs: map[string]string{"hostname": endpoint.Hostname},
	}, nil
}

func (a *KnownDomainAdapter) FetchUsage(context.Context, Account) ([]UsageMetric, error) {
	if a.failAPI {
		return nil, fmt.Errorf("provider api unavailable")
	}
	if !a.caps.FetchUsage {
		return nil, fmt.Errorf("usage unsupported")
	}
	return append([]UsageMetric(nil), a.usage...), nil
}

func (a *KnownDomainAdapter) FetchLimits(context.Context, Account) ([]model.CapacityLimit, error) {
	if a.failAPI {
		return nil, fmt.Errorf("provider api unavailable")
	}
	if !a.caps.FetchLimits || !a.caps.Quota {
		return nil, fmt.Errorf("limits unsupported")
	}
	return append([]model.CapacityLimit(nil), a.limits...), nil
}

func (a *KnownDomainAdapter) FetchHealth(context.Context, Account) (*ProviderHealth, error) {
	if a.failAPI {
		return nil, fmt.Errorf("provider api unavailable")
	}
	if !a.caps.FetchHealth {
		return nil, fmt.Errorf("health unsupported")
	}
	if a.health == nil {
		return &ProviderHealth{Status: "unknown"}, nil
	}
	cp := *a.health
	return &cp, nil
}
