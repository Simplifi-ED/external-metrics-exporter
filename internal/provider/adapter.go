package provider

import (
	"context"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

type Capabilities struct {
	Match          bool `json:"match"`
	DiscoverAccount bool `json:"discoverAccount"`
	FetchUsage     bool `json:"fetchUsage"`
	FetchLimits    bool `json:"fetchLimits"`
	FetchHealth    bool `json:"fetchHealth"`
	Quota          bool `json:"quota"`
}

type Account struct {
	ID       string            `json:"id"`
	Provider string            `json:"provider"`
	Name     string            `json:"name,omitempty"`
	Attrs    map[string]string `json:"attrs,omitempty"`
}

func AccountFromModel(a model.ProviderAccount) Account {
	return Account{ID: a.ID, Provider: a.Provider, Name: a.Name, Attrs: a.Attrs}
}

type UsageMetric struct {
	Name      string    `json:"name"`
	Value     float64   `json:"value"`
	Unit      string    `json:"unit,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

type ProviderHealth struct {
	Status  string            `json:"status"`
	Message string            `json:"message,omitempty"`
	Attrs   map[string]string `json:"attrs,omitempty"`
}

// Adapter is the extensibility contract from spec §35.
type Adapter interface {
	Name() string
	Match(ctx context.Context, endpoint model.Endpoint) (bool, error)
	Capabilities() Capabilities
	DiscoverAccount(ctx context.Context, endpoint model.Endpoint) (*Account, error)
	FetchUsage(ctx context.Context, account Account) ([]UsageMetric, error)
	FetchLimits(ctx context.Context, account Account) ([]model.CapacityLimit, error)
	FetchHealth(ctx context.Context, account Account) (*ProviderHealth, error)
}

// Registry holds named adapters; first Match wins for known providers.
type Registry struct {
	adapters []Adapter
}

func NewRegistry(adapters ...Adapter) *Registry {
	return &Registry{adapters: append([]Adapter(nil), adapters...)}
}

func (r *Registry) All() []Adapter {
	return append([]Adapter(nil), r.adapters...)
}

func (r *Registry) Match(ctx context.Context, endpoint model.Endpoint) (Adapter, bool) {
	for _, a := range r.adapters {
		ok, err := a.Match(ctx, endpoint)
		if err != nil || !ok {
			continue
		}
		// Prefer non-generic adapters.
		if a.Name() != "generic-https" && a.Name() != "generic-tcp" {
			return a, true
		}
	}
	for _, a := range r.adapters {
		ok, err := a.Match(ctx, endpoint)
		if err == nil && ok {
			return a, true
		}
	}
	return nil, false
}

// DefaultRegistry returns built-in adapters.
// mockcloud is pedagogical and registered when EME_ENABLE_MOCKCLOUD=1 (see WithMockcloud).
func DefaultRegistry() *Registry {
	return NewRegistry(
		NewKnownDomainAdapter("stripe", []string{"api.stripe.com", "files.stripe.com"}),
		NewKnownDomainAdapter("github", []string{"api.github.com", "github.com"}),
		NewGenericHTTPS(),
		NewGenericTCP(),
	)
}

// WithMockcloud prepends the example mockcloud adapter (no cloud credentials).
func WithMockcloud(r *Registry, a Adapter) *Registry {
	if r == nil {
		return NewRegistry(a)
	}
	return NewRegistry(append([]Adapter{a}, r.All()...)...)
}

func hostMatches(hostname string, domains []string) bool {
	h := strings.ToLower(strings.TrimSpace(hostname))
	h = strings.TrimSuffix(h, ".")
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

func isHTTPSEndpoint(e model.Endpoint) bool {
	p := strings.ToLower(e.Protocol)
	return p == "https" || p == "http" || e.Port == 443 || e.Port == 80
}

func isTCPEndpoint(e model.Endpoint) bool {
	p := strings.ToLower(e.Protocol)
	return p == "tcp" || p == "tls" || (e.Port > 0 && e.Port != 80 && e.Port != 443 && p != "https" && p != "http" && p != "udp")
}
