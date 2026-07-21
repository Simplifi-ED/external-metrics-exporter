package quota_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/quota"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestEvaluateUtilization(t *testing.T) {
	t.Parallel()
	util, rem, status := quota.Evaluate(8000, 10000)
	if util < 0.799 || util > 0.801 || rem < 0.199 || rem > 0.201 || status != model.QuotaStatusOK {
		t.Fatalf("got util=%v rem=%v status=%s", util, rem, status)
	}
	_, _, status = quota.Evaluate(10, 0)
	if status != model.QuotaStatusUnknown {
		t.Fatalf("expected unknown, got %s", status)
	}
}

func TestQuotaDiscoveryAndExhaustion(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	reset := now.Add(24 * time.Hour)
	eng := &quota.Engine{
		Store: st, TenantID: "tenant-a", Subscriptions: []string{"sub"},
		Provider: &quota.FakeProvider{Quotas: []quota.ProviderQuota{
			{Scope: "/subscriptions/sub", Name: "StorageAccounts", Usage: 8000, Limit: 10000, Unit: "count", ResetAt: &reset},
			{Scope: "/subscriptions/sub", Name: "PublicIPs", Usage: 100, Limit: 100, Unit: "count"},
		}},
	}
	res, err := eng.Run(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 2 {
		t.Fatalf("expected 2 quotas, got %+v", res)
	}
	list, _ := st.ListQuotas("tenant-a")
	var foundOK, foundCritical bool
	for _, q := range list {
		if q.Name == "StorageAccounts" {
			foundOK = q.Utilization > 0.79 && q.Utilization < 0.81 && q.Remaining > 0.19 && q.Remaining < 0.21 && q.ResetAt != nil
		}
		if q.Name == "PublicIPs" {
			foundCritical = q.Status == model.QuotaStatusCritical && q.Reason == "hard-quota-exceeded"
		}
	}
	if !foundOK || !foundCritical {
		t.Fatalf("unexpected quotas: %+v", list)
	}
}

func TestUnknownQuota(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	eng := &quota.Engine{Store: st, TenantID: "tenant-a", Provider: &quota.FakeProvider{}}
	res, err := eng.Run(context.Background(), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if res.Unknown != 1 {
		t.Fatalf("expected unknown, got %+v", res)
	}
}
