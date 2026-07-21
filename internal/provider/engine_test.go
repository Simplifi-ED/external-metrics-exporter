package provider_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/provider"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestMatchKnownAndGenericProviders(t *testing.T) {
	t.Parallel()
	reg := provider.DefaultRegistry()
	ctx := context.Background()

	stripe, ok := reg.Match(ctx, model.Endpoint{Hostname: "api.stripe.com", Port: 443, Protocol: "https"})
	if !ok || stripe.Name() != "stripe" {
		t.Fatalf("expected stripe adapter, got ok=%v name=%v", ok, nameOr(stripe))
	}

	generic, ok := reg.Match(ctx, model.Endpoint{Hostname: "api.vendor.example", Port: 443, Protocol: "https"})
	if !ok || generic.Name() != "generic-https" {
		t.Fatalf("expected generic-https, got ok=%v name=%v", ok, nameOr(generic))
	}

	tcp, ok := reg.Match(ctx, model.Endpoint{Hostname: "db.vendor.example", Port: 5432, Protocol: "tcp"})
	if !ok || tcp.Name() != "generic-tcp" {
		t.Fatalf("expected generic-tcp, got ok=%v name=%v", ok, nameOr(tcp))
	}
}

func TestClassifyAndCollectAdapters(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	ep := model.Endpoint{
		ID: model.EndpointID("t1", "api.stripe.com", 443, "https"),
		TenantID: "t1", Hostname: "api.stripe.com", Port: 443, Protocol: "https",
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	}
	if err := st.UpsertEndpoint(ep); err != nil {
		t.Fatal(err)
	}

	stripe := provider.NewKnownDomainAdapter("stripe", []string{"api.stripe.com"})
	stripe.SetMockData(
		[]provider.UsageMetric{{Name: "api_calls", Value: 42, Unit: "count", Timestamp: now}},
		[]model.CapacityLimit{{Name: "requests_per_day", Value: 1000, Unit: "count"}},
		&provider.ProviderHealth{Status: "healthy"},
	)
	reg := provider.NewRegistry(stripe, provider.NewGenericHTTPS())
	eng := &provider.Engine{Store: st, Registry: reg, TenantID: "t1", Now: func() time.Time { return now }}

	match, err := eng.ClassifyEndpoints(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if match.Known != 1 {
		t.Fatalf("expected 1 known match, got %+v", match)
	}
	got, err := st.GetEndpoint(ep.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != "stripe" || got.Type != "known-provider" {
		t.Fatalf("unexpected endpoint: %+v", got)
	}

	coll, err := eng.CollectAdapters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if coll.Collected < 1 {
		t.Fatalf("expected usage collected, got %+v", coll)
	}
	samples, err := st.ListLatestMetricSamples(ep.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) == 0 {
		t.Fatal("expected metric samples from provider usage")
	}
}

func TestAdapterFailureIsolation(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()

	failing := provider.NewKnownDomainAdapter("stripe", []string{"api.stripe.com"})
	failing.SetFailAPI(true)
	okAdapter := provider.NewKnownDomainAdapter("github", []string{"api.github.com"})
	okAdapter.SetMockData(
		[]provider.UsageMetric{{Name: "api_calls", Value: 1, Unit: "count", Timestamp: now}},
		nil,
		&provider.ProviderHealth{Status: "healthy"},
	)
	_ = st.UpsertProviderAccount("t1", "stripe:api.stripe.com", "stripe", "api.stripe.com", "e1", nil, now)
	_ = st.UpsertProviderAccount("t1", "github:api.github.com", "github", "api.github.com", "e2", nil, now)

	eng := &provider.Engine{
		Store: st, Registry: provider.NewRegistry(failing, okAdapter), TenantID: "t1",
		Now: func() time.Time { return now },
	}
	res, err := eng.CollectAdapters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Errors == 0 {
		t.Fatal("expected errors from failing adapter")
	}
	if res.Collected == 0 {
		t.Fatal("expected healthy adapter to still collect")
	}
}

func TestPassiveREDAndRateLimitHeaders(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	eng := &provider.Engine{Store: st, Registry: provider.DefaultRegistry(), TenantID: "t1", Now: func() time.Time { return now }}

	if err := eng.IngestPassiveRED(provider.PassiveRED{
		Hostname: "api.vendor.example", Requests: 100, Errors: 2, DurationS: 0.05, HasLatency: true, ObservedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	eid := model.EndpointID("t1", "api.vendor.example", 443, "https")
	ep, err := st.GetEndpoint(eid)
	if err != nil {
		t.Fatal(err)
	}
	if ep.Type != "generic-https" {
		t.Fatalf("expected generic-https endpoint, got %q", ep.Type)
	}
	samples, err := st.ListLatestMetricSamples(eid)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) < 2 {
		t.Fatalf("expected RED samples, got %d", len(samples))
	}

	info := provider.ExtractRateLimitHeaders(map[string]string{
		"X-RateLimit-Limit":     "1000",
		"X-RateLimit-Remaining": "750",
		"X-RateLimit-Reset":     "1700000000",
	})
	if !info.HasLimit || info.Limit != 1000 || !info.HasRemaining || info.Remaining != 750 || info.ResetAt == nil {
		t.Fatalf("unexpected rate limit parse: %+v", info)
	}
	if err := eng.ApplyRateLimit("api.vendor.example", info); err != nil {
		t.Fatal(err)
	}
	quotas, err := st.ListQuotas("t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(quotas) != 1 || quotas[0].Limit != 1000 {
		t.Fatalf("expected rate-limit quota, got %+v", quotas)
	}
}

func TestCapabilitiesDeclareUnsupportedQuota(t *testing.T) {
	t.Parallel()
	a := provider.NewGenericHTTPS()
	if a.Capabilities().Quota {
		t.Fatal("generic https must declare quota unsupported")
	}
}

func nameOr(a provider.Adapter) string {
	if a == nil {
		return "<nil>"
	}
	return a.Name()
}
