package mockcloud

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/provider"
)

// ErrTemporary is a retryable provider failure (network blip, 5xx).
var ErrTemporary = errors.New("mockcloud: temporary failure")

// ErrRateLimited signals the contributor pattern for backoff / Retry-After.
var ErrRateLimited = errors.New("mockcloud: rate limited")

// Client is the injectable dependency for tests (fake cloud API).
type Client interface {
	FetchUsage(ctx context.Context, accountID string) ([]provider.UsageMetric, error)
	FetchLimits(ctx context.Context, accountID string) ([]model.CapacityLimit, error)
	FetchHealth(ctx context.Context, accountID string) (*provider.ProviderHealth, error)
}

// StaticClient returns fixed samples; FailMode controls error injection.
type StaticClient struct {
	mu       sync.Mutex
	FailMode string // "", "temporary", "ratelimit"
	Usage    []provider.UsageMetric
	Limits   []model.CapacityLimit
	Health   *provider.ProviderHealth
}

func (c *StaticClient) FetchUsage(context.Context, string) ([]provider.UsageMetric, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.err(); err != nil {
		return nil, err
	}
	out := append([]provider.UsageMetric(nil), c.Usage...)
	return out, nil
}

func (c *StaticClient) FetchLimits(context.Context, string) ([]model.CapacityLimit, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.err(); err != nil {
		return nil, err
	}
	return append([]model.CapacityLimit(nil), c.Limits...), nil
}

func (c *StaticClient) FetchHealth(context.Context, string) (*provider.ProviderHealth, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.err(); err != nil {
		return nil, err
	}
	if c.Health == nil {
		return &provider.ProviderHealth{Status: "healthy"}, nil
	}
	cp := *c.Health
	return &cp, nil
}

func (c *StaticClient) err() error {
	switch c.FailMode {
	case "temporary":
		return ErrTemporary
	case "ratelimit":
		return ErrRateLimited
	default:
		return nil
	}
}

// SetFailMode updates the injected failure mode (tests).
func (c *StaticClient) SetFailMode(mode string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.FailMode = mode
}

// Adapter is a pedagogical provider: matches *.mockcloud.test hostnames.
//
// Extension points for real providers:
//   - Match: hostname / ARN / project heuristics (never Secret values)
//   - DiscoverAccount: stable account/resource id for the dependency graph
//   - Fetch*: call cloud/SaaS APIs via an injected Client
//   - Map native metric names into samples the normalize layer already understands
type Adapter struct {
	Client   Client
	Domains  []string
	now      func() time.Time
}

// New returns a mockcloud adapter with demo metrics (no network).
func New() *Adapter {
	now := time.Now().UTC()
	return &Adapter{
		Domains: []string{"mockcloud.test"},
		Client: &StaticClient{
			Usage: []provider.UsageMetric{
				{Name: "requests", Value: 42, Unit: "count", Timestamp: now},
				{Name: "errors", Value: 1, Unit: "count", Timestamp: now},
				{Name: "latency_seconds", Value: 0.085, Unit: "seconds", Timestamp: now},
				{Name: "utilization_ratio", Value: 0.35, Unit: "ratio", Timestamp: now},
				{Name: "saturation_ratio", Value: 0.20, Unit: "ratio", Timestamp: now},
			},
			Limits: []model.CapacityLimit{
				{Name: "api_requests", Value: 1000, Unit: "count", Kind: "hard", Source: "mockcloud"},
			},
			Health: &provider.ProviderHealth{Status: "healthy", Message: "mockcloud demo"},
		},
		now: func() time.Time { return time.Now().UTC() },
	}
}

func (a *Adapter) Name() string { return "mockcloud" }

func (a *Adapter) Match(_ context.Context, endpoint model.Endpoint) (bool, error) {
	domains := a.Domains
	if len(domains) == 0 {
		domains = []string{"mockcloud.test"}
	}
	h := strings.ToLower(strings.TrimSpace(endpoint.Hostname))
	h = strings.TrimSuffix(h, ".")
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if h == d || strings.HasSuffix(h, "."+d) {
			return true, nil
		}
	}
	return false, nil
}

func (a *Adapter) Capabilities() provider.Capabilities {
	return provider.Capabilities{
		Match: true, DiscoverAccount: true,
		FetchUsage: true, FetchLimits: true, FetchHealth: true, Quota: true,
	}
}

func (a *Adapter) DiscoverAccount(_ context.Context, endpoint model.Endpoint) (*provider.Account, error) {
	host := strings.ToLower(endpoint.Hostname)
	return &provider.Account{
		ID:       "mockcloud:" + host,
		Provider: a.Name(),
		Name:     host,
		Attrs:    map[string]string{"hostname": host, "demo": "true"},
	}, nil
}

func (a *Adapter) FetchUsage(ctx context.Context, account provider.Account) ([]provider.UsageMetric, error) {
	if a.Client == nil {
		return nil, fmt.Errorf("mockcloud: client not configured")
	}
	return a.Client.FetchUsage(ctx, account.ID)
}

func (a *Adapter) FetchLimits(ctx context.Context, account provider.Account) ([]model.CapacityLimit, error) {
	if a.Client == nil {
		return nil, fmt.Errorf("mockcloud: client not configured")
	}
	return a.Client.FetchLimits(ctx, account.ID)
}

func (a *Adapter) FetchHealth(ctx context.Context, account provider.Account) (*provider.ProviderHealth, error) {
	if a.Client == nil {
		return nil, fmt.Errorf("mockcloud: client not configured")
	}
	return a.Client.FetchHealth(ctx, account.ID)
}

// Ensure Adapter satisfies provider.Adapter at compile time.
var _ provider.Adapter = (*Adapter)(nil)
