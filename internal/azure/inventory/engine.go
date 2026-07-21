package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/azure"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type Engine struct {
	Store         *store.SQLiteStore
	Querier       azure.Querier
	TenantID      string
	Subscriptions []string
	ResourceTypes []string
}

type RunResult struct {
	Discovered  int
	Deleted     int
	ScopeErrors []azure.ScopeError
}

func (e *Engine) Run(ctx context.Context) (RunResult, error) {
	if e.Store == nil || e.Querier == nil {
		return RunResult{}, fmt.Errorf("store and querier are required")
	}
	types := e.ResourceTypes
	if len(types) == 0 {
		types = azure.SupportedResourceTypes
	}
	now := time.Now().UTC()
	resources, scopeErrs, err := e.Querier.ListResources(ctx, e.Subscriptions, types)
	if err != nil {
		return RunResult{}, err
	}

	seen := make([]string, 0, len(resources))
	for _, r := range resources {
		id := model.ResourceID(e.TenantID, strings.ToLower(r.ID))
		skuJSON, _ := json.Marshal(r.SKU)
		tagsJSON, _ := json.Marshal(r.Tags)
		meta := map[string]string{
			"subscriptionId": r.SubscriptionID,
			"resourceGroup":  r.ResourceGroup,
			"region":         r.Region,
			"sku":            string(skuJSON),
			"tags":           string(tagsJSON),
		}
		if err := e.Store.UpsertCloudResource(model.CloudResource{
			ID:          id,
			TenantID:    e.TenantID,
			Provider:    "azure",
			ProviderID:  r.ID,
			Type:        r.Type,
			Name:        r.Name,
			Active:      true,
			FirstSeenAt: now,
			LastSeenAt:  now,
		}, meta, now); err != nil {
			return RunResult{}, err
		}
		seen = append(seen, id)
	}

	// Only mark missing resources deleted when inventory succeeded for at least one scope.
	deleted := 0
	if len(resources) > 0 || len(scopeErrs) < len(e.Subscriptions) {
		n, err := e.Store.DeactivateMissingResources(e.TenantID, "azure", seen, now)
		if err != nil {
			return RunResult{}, err
		}
		deleted = n
	}

	for _, se := range scopeErrs {
		_ = e.Store.RecordScopeError(e.TenantID, "azure", se.Scope, se.Code, se.Message, now)
	}

	return RunResult{
		Discovered:  len(resources),
		Deleted:     deleted,
		ScopeErrors: scopeErrs,
	}, nil
}
