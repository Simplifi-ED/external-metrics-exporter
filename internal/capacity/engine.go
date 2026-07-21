package capacity

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

// CatalogEntry describes a static SKU capacity limit.
type CatalogEntry struct {
	ResourceType string
	SKU          string
	Name         string
	Value        float64
	Unit         string
	Kind         string
	Confidence   float64
}

// DefaultCatalog covers common Azure SKUs used in MVP scenarios.
var DefaultCatalog = []CatalogEntry{
	{ResourceType: "Microsoft.Storage/storageAccounts", SKU: "Standard_LRS", Name: "ingress", Value: 60 * 1024 * 1024 * 1024, Unit: "bytes/s", Kind: model.LimitKindHard, Confidence: 0.7},
	{ResourceType: "Microsoft.Storage/storageAccounts", SKU: "Standard_LRS", Name: "egress", Value: 120 * 1024 * 1024 * 1024, Unit: "bytes/s", Kind: model.LimitKindHard, Confidence: 0.7},
	{ResourceType: "Microsoft.Storage/storageAccounts", SKU: "Premium_LRS", Name: "ingress", Value: 25 * 1024 * 1024 * 1024, Unit: "bytes/s", Kind: model.LimitKindHard, Confidence: 0.7},
	{ResourceType: "Microsoft.Cache/Redis", SKU: "Standard", Name: "connections", Value: 20000, Unit: "count", Kind: model.LimitKindHard, Confidence: 0.8},
	{ResourceType: "Microsoft.Cache/Redis", SKU: "Premium", Name: "connections", Value: 40000, Unit: "count", Kind: model.LimitKindHard, Confidence: 0.8},
	{ResourceType: "Microsoft.DBforPostgreSQL/flexibleServers", SKU: "Standard_D4s_v3", Name: "vcores", Value: 4, Unit: "count", Kind: model.LimitKindHard, Confidence: 0.9},
	{ResourceType: "Microsoft.DBforPostgreSQL/flexibleServers", SKU: "Standard_D4s_v3", Name: "memory", Value: 16 * 1024 * 1024 * 1024, Unit: "bytes", Kind: model.LimitKindHard, Confidence: 0.9},
	{ResourceType: "Microsoft.Network/loadBalancers", SKU: "Standard", Name: "snat-ports", Value: 64000, Unit: "count", Kind: model.LimitKindHard, Confidence: 0.75},
}

type Engine struct {
	Store    *store.SQLiteStore
	TenantID string
	Catalog  []CatalogEntry
	// SoftLimits are operator thresholds applied in addition to hard catalog limits.
	SoftLimits []CatalogEntry
	// QuotaOverrides returns provider quota values keyed by limit name; these take precedence.
	QuotaOverrides func(resourceID string) map[string]float64
}

type Result struct {
	Enriched int
	Unknown  int
}

func (e *Engine) Run(now time.Time) (Result, error) {
	var res Result
	if e.Store == nil {
		return res, fmt.Errorf("store is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	catalog := e.Catalog
	if len(catalog) == 0 {
		catalog = DefaultCatalog
	}
	resources, err := e.Store.ListCollectibleResources(e.TenantID)
	if err != nil {
		return res, err
	}
	for _, cr := range resources {
		sku := skuName(cr.Metadata)
		entries := lookupCatalog(catalog, cr.Resource.Type, sku)
		for _, soft := range e.SoftLimits {
			if typeMatch(soft.ResourceType, cr.Resource.Type) {
				soft.Kind = model.LimitKindSoft
				entries = append(entries, soft)
			}
		}
		if len(entries) == 0 {
			res.Unknown++
			continue
		}

		var overrides map[string]float64
		if e.QuotaOverrides != nil {
			overrides = e.QuotaOverrides(cr.Resource.ID)
		}

		stored := make([]model.CapacityLimit, 0, len(entries))
		for _, entry := range entries {
			kind := entry.Kind
			if kind == "" {
				kind = model.LimitKindHard
			}
			source := "catalog"
			value := entry.Value
			conf := entry.Confidence
			if conf <= 0 {
				conf = 0.7
			}
			if kind == model.LimitKindSoft {
				source = "operator"
			}
			if overrides != nil {
				if v, ok := overrides[entry.Name]; ok {
					value = v
					source = "provider-quota"
					conf = 0.95
				}
			}
			stored = append(stored, model.CapacityLimit{
				ID:             model.CapacityLimitID(e.TenantID, cr.Resource.ID, entry.Name, source),
				TenantID:       e.TenantID,
				ResourceID:     cr.Resource.ID,
				Name:           entry.Name,
				Value:          value,
				Unit:           entry.Unit,
				Kind:           kind,
				Source:         source,
				EffectiveAt:    now,
				LastVerifiedAt: now,
				Confidence:     conf,
				Active:         true,
			})
		}
		if err := e.Store.ReplaceCapacityLimits(e.TenantID, cr.Resource.ID, stored, now); err != nil {
			return res, err
		}
		res.Enriched++
	}
	return res, nil
}

func skuName(meta map[string]string) string {
	raw := meta["sku"]
	if raw == "" {
		return ""
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return raw
	}
	if name := m["name"]; name != "" {
		return name
	}
	return m["Name"]
}

func lookupCatalog(catalog []CatalogEntry, resourceType, sku string) []CatalogEntry {
	var out []CatalogEntry
	for _, e := range catalog {
		if !typeMatch(e.ResourceType, resourceType) {
			continue
		}
		if sku != "" && !strings.EqualFold(e.SKU, sku) && !strings.HasPrefix(strings.ToLower(sku), strings.ToLower(e.SKU)) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func typeMatch(a, b string) bool {
	return strings.EqualFold(a, b)
}
