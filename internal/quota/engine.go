package quota

import (
	"context"
	"fmt"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type ProviderQuota struct {
	Scope   string
	Name    string
	Usage   float64
	Limit   float64
	Unit    string
	ResetAt *time.Time
}

type Provider interface {
	ListQuotas(ctx context.Context, subscriptions []string) ([]ProviderQuota, error)
}

type Engine struct {
	Store         *store.SQLiteStore
	Provider      Provider
	TenantID      string
	Subscriptions []string
}

type Result struct {
	Updated int
	Unknown int
}

func Evaluate(usage, limit float64) (utilization, remaining float64, status string) {
	if limit <= 0 {
		return 0, 0, model.QuotaStatusUnknown
	}
	utilization = usage / limit
	remaining = 1 - utilization
	if remaining < 0 {
		remaining = 0
	}
	status = model.QuotaStatusOK
	if utilization >= 1 {
		status = model.QuotaStatusCritical
	}
	return utilization, remaining, status
}

func (e *Engine) Run(ctx context.Context, now time.Time) (Result, error) {
	var res Result
	if e.Store == nil {
		return res, fmt.Errorf("store is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if e.Provider == nil {
		res.Unknown++
		return res, nil
	}
	items, err := e.Provider.ListQuotas(ctx, e.Subscriptions)
	if err != nil {
		return res, err
	}
	if len(items) == 0 {
		res.Unknown++
		return res, nil
	}
	for _, item := range items {
		util, rem, status := Evaluate(item.Usage, item.Limit)
		reason := ""
		if status == model.QuotaStatusCritical {
			reason = "hard-quota-exceeded"
		}
		q := model.Quota{
			ID: model.QuotaID(e.TenantID, item.Scope, item.Name),
			TenantID: e.TenantID, Scope: item.Scope, Name: item.Name,
			Usage: item.Usage, Limit: item.Limit, Unit: item.Unit,
			Utilization: util, Remaining: rem, Status: status,
			ResetAt: item.ResetAt, Reason: reason, LastSeenAt: now,
		}
		if err := e.Store.UpsertQuota(q); err != nil {
			return res, err
		}
		res.Updated++
	}
	return res, nil
}

// FakeProvider serves static quotas for tests.
type FakeProvider struct {
	Quotas []ProviderQuota
	Err    error
}

func (f *FakeProvider) ListQuotas(context.Context, []string) ([]ProviderQuota, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	return append([]ProviderQuota(nil), f.Quotas...), nil
}
