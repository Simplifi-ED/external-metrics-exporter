package mockcloud_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/provider"
	"github.com/omnivya/external-metrics-exporter/internal/provider/mockcloud"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

// Integration-style test: mockcloud through Registry + Engine against SQLite (no network).
func TestEngineCollectMockcloud(t *testing.T) {
	db := filepath.Join(t.TempDir(), "t.db")
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Date(2026, 7, 21, 12, 0, 0, 0, time.UTC)
	ep := model.Endpoint{
		ID: model.EndpointID("t1", "api.mockcloud.test", 443, "https"),
		TenantID: "t1", Hostname: "api.mockcloud.test", Port: 443, Protocol: "https",
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	}
	if err := st.UpsertEndpoint(ep); err != nil {
		t.Fatal(err)
	}

	reg := provider.WithMockcloud(provider.NewRegistry(provider.NewGenericHTTPS()), mockcloud.New())
	eng := &provider.Engine{Store: st, Registry: reg, TenantID: "t1", Now: func() time.Time { return now }}

	ctx := context.Background()
	if _, err := eng.ClassifyEndpoints(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := eng.CollectAdapters(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Collected < 1 {
		t.Fatalf("expected collected usage, got %+v", res)
	}
}
