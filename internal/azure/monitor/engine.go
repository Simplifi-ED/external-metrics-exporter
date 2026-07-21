package monitor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

var ErrThrottled = errors.New("azure monitor throttled")

type MetricDef struct {
	Name         string
	Unit         string
	Aggregations []string
	Dimensions   []string
}

type Sample struct {
	ResourceID  string
	MetricName  string
	Aggregation string
	Value       float64
	Unit        string
	Timestamp   time.Time
	Dimensions  map[string]string
}

type BatchRequest struct {
	SubscriptionID string
	Region         string
	ResourceIDs    []string
	MetricNames    []string
	Aggregations   []string
	StartTime      time.Time
	EndTime        time.Time
}

type BatchResult struct {
	Samples []Sample
	Failed  map[string]error // provider resource ID -> error
}

// Client is the Azure Monitor read surface (definitions + batch query).
type Client interface {
	ListDefinitions(ctx context.Context, providerResourceID string) ([]MetricDef, error)
	QueryBatch(ctx context.Context, req BatchRequest) (BatchResult, error)
}

type MetricsSink interface {
	IncDefinitionsFetched(n float64)
	IncDefinitionsCacheHit(n float64)
	IncCollectionSuccess(n float64)
	IncCollectionFailure(n float64)
	IncThrottled(n float64)
}

type Engine struct {
	Store              *store.SQLiteStore
	Client             Client
	TenantID           string
	DefinitionTTL      time.Duration
	Lookback           time.Duration
	BatchSize          int
	MaxRetries         int
	Metrics            MetricsSink
	Sleep              func(time.Duration) // injectable for tests
	Now                func() time.Time
}

type DefinitionResult struct {
	Refreshed   int
	Cached      int
	Unsupported int
	Errors      int
}

type CollectionResult struct {
	Collected int
	Skipped   int
	Failed    int
	Throttled int
	Batches   int
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func (e *Engine) sleep(d time.Duration) {
	if e.Sleep != nil {
		e.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (e *Engine) DiscoverDefinitions(ctx context.Context) (DefinitionResult, error) {
	var res DefinitionResult
	if e.Store == nil || e.Client == nil {
		return res, fmt.Errorf("store and client are required")
	}
	ttl := e.DefinitionTTL
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	now := e.now()
	resources, err := e.Store.ListCollectibleResources(e.TenantID)
	if err != nil {
		return res, err
	}
	for _, cr := range resources {
		cached, err := e.Store.ListMetricDefinitions(cr.Resource.ID, now)
		if err != nil {
			res.Errors++
			continue
		}
		if len(cached) > 0 {
			res.Cached++
			if e.Metrics != nil {
				e.Metrics.IncDefinitionsCacheHit(1)
			}
			continue
		}
		defs, err := e.Client.ListDefinitions(ctx, cr.Resource.ProviderID)
		if err != nil {
			res.Errors++
			_ = e.Store.UpsertResourceTelemetry(model.ResourceTelemetry{
				ResourceID: cr.Resource.ID, TenantID: e.TenantID,
				Status: model.TelemetryStatusError, LastError: err.Error(), UpdatedAt: now,
			})
			continue
		}
		if len(defs) == 0 {
			res.Unsupported++
			_ = e.Store.UpsertResourceTelemetry(model.ResourceTelemetry{
				ResourceID: cr.Resource.ID, TenantID: e.TenantID,
				Status: model.TelemetryStatusUnsupported, UpdatedAt: now,
			})
			continue
		}
		stored := make([]model.MetricDefinition, 0, len(defs))
		for _, d := range defs {
			stored = append(stored, model.MetricDefinition{
				ID: model.MetricDefinitionID(e.TenantID, cr.Resource.ID, d.Name),
				TenantID: e.TenantID, ResourceID: cr.Resource.ID, ResourceType: cr.Resource.Type,
				ProviderMetricName: d.Name, Unit: d.Unit, Aggregations: d.Aggregations, Dimensions: d.Dimensions,
				CollectionPriority: 100, FetchedAt: now, ExpiresAt: now.Add(ttl),
			})
		}
		if err := e.Store.UpsertMetricDefinitions(stored); err != nil {
			res.Errors++
			continue
		}
		_ = e.Store.UpsertResourceTelemetry(model.ResourceTelemetry{
			ResourceID: cr.Resource.ID, TenantID: e.TenantID,
			Status: model.TelemetryStatusOK, UpdatedAt: now,
		})
		res.Refreshed++
		if e.Metrics != nil {
			e.Metrics.IncDefinitionsFetched(1)
		}
	}
	return res, nil
}

func (e *Engine) Collect(ctx context.Context) (CollectionResult, error) {
	var res CollectionResult
	if e.Store == nil || e.Client == nil {
		return res, fmt.Errorf("store and client are required")
	}
	batchSize := e.BatchSize
	if batchSize <= 0 {
		batchSize = 50
	}
	lookback := e.Lookback
	if lookback <= 0 {
		lookback = 5 * time.Minute
	}
	now := e.now()
	end := now
	start := now.Add(-lookback)

	resources, err := e.Store.ListCollectibleResources(e.TenantID)
	if err != nil {
		return res, err
	}

	type keyed struct {
		sub, region string
		items       []store.CollectibleResource
	}
	groups := map[string]*keyed{}
	for _, cr := range resources {
		sub := cr.Metadata["subscriptionId"]
		region := cr.Metadata["region"]
		if sub == "" {
			sub = subscriptionFromID(cr.Resource.ProviderID)
		}
		key := sub + "|" + strings.ToLower(region)
		g, ok := groups[key]
		if !ok {
			g = &keyed{sub: sub, region: region}
			groups[key] = g
		}
		g.items = append(g.items, cr)
	}

	for _, g := range groups {
		for _, chunk := range chunkResources(g.items, batchSize) {
			res.Batches++
			if err := e.collectBatch(ctx, g.sub, g.region, chunk, start, end, &res); err != nil {
				// Partial failures are recorded inside collectBatch; cycle continues.
				continue
			}
		}
	}
	return res, nil
}

func (e *Engine) collectBatch(ctx context.Context, sub, region string, items []store.CollectibleResource, start, end time.Time, res *CollectionResult) error {
	now := e.now()
	resourceIDs := make([]string, 0, len(items))
	byProvider := map[string]store.CollectibleResource{}
	metricNames := map[string]struct{}{}
	aggregations := map[string]struct{}{}

	for _, cr := range items {
		defs, err := e.Store.ListMetricDefinitions(cr.Resource.ID, now)
		if err != nil || len(defs) == 0 {
			// Try refresh once for expired cache.
			defsAll, _ := e.Store.ListAllMetricDefinitions(cr.Resource.ID)
			if len(defsAll) == 0 {
				res.Skipped++
				continue
			}
			defs = defsAll
		}
		resourceIDs = append(resourceIDs, cr.Resource.ProviderID)
		byProvider[strings.ToLower(cr.Resource.ProviderID)] = cr
		for _, d := range defs {
			metricNames[d.ProviderMetricName] = struct{}{}
			for _, a := range d.Aggregations {
				aggregations[a] = struct{}{}
			}
		}
	}
	if len(resourceIDs) == 0 {
		return nil
	}

	req := BatchRequest{
		SubscriptionID: sub,
		Region:         region,
		ResourceIDs:    resourceIDs,
		MetricNames:    keys(metricNames),
		Aggregations:   keys(aggregations),
		StartTime:      start,
		EndTime:        end,
	}

	maxRetries := e.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 5
	}
	var result BatchResult
	var err error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		result, err = e.Client.QueryBatch(ctx, req)
		if err == nil {
			break
		}
		if errors.Is(err, ErrThrottled) {
			res.Throttled++
			if e.Metrics != nil {
				e.Metrics.IncThrottled(1)
			}
			backoff := time.Duration(math.Pow(2, float64(attempt))) * time.Second
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			e.sleep(backoff)
			continue
		}
		break
	}
	if err != nil {
		for _, cr := range items {
			res.Failed++
			if e.Metrics != nil {
				e.Metrics.IncCollectionFailure(1)
			}
			_ = e.Store.UpsertResourceTelemetry(model.ResourceTelemetry{
				ResourceID: cr.Resource.ID, TenantID: e.TenantID,
				Status: model.TelemetryStatusError, LastError: err.Error(), UpdatedAt: now,
			})
		}
		return err
	}

	for _, sample := range result.Samples {
		cr, ok := byProvider[strings.ToLower(sample.ResourceID)]
		if !ok {
			continue
		}
		ts := sample.Timestamp
		if ts.IsZero() {
			ts = end
		}
		_ = e.Store.UpsertMetricSample(model.MetricSample{
			ID: model.MetricSampleID(e.TenantID, cr.Resource.ID, sample.MetricName, sample.Aggregation, ts),
			TenantID: e.TenantID, ResourceID: cr.Resource.ID,
			MetricName: sample.MetricName, Aggregation: sample.Aggregation,
			Value: sample.Value, Unit: sample.Unit, Dimensions: sample.Dimensions,
			Timestamp: ts, CollectedAt: now,
		})
		_ = e.Store.UpsertResourceTelemetry(model.ResourceTelemetry{
			ResourceID: cr.Resource.ID, TenantID: e.TenantID,
			Status: model.TelemetryStatusOK, LastCollectedAt: now, UpdatedAt: now,
		})
		res.Collected++
		if e.Metrics != nil {
			e.Metrics.IncCollectionSuccess(1)
		}
	}

	for providerID, failErr := range result.Failed {
		cr, ok := byProvider[strings.ToLower(providerID)]
		if !ok {
			continue
		}
		res.Failed++
		if e.Metrics != nil {
			e.Metrics.IncCollectionFailure(1)
		}
		_ = e.Store.UpsertResourceTelemetry(model.ResourceTelemetry{
			ResourceID: cr.Resource.ID, TenantID: e.TenantID,
			Status: model.TelemetryStatusError, LastError: failErr.Error(), UpdatedAt: now,
		})
		// Independent retry for failed resource.
		single := BatchRequest{
			SubscriptionID: sub, Region: region,
			ResourceIDs: []string{providerID},
			MetricNames: req.MetricNames, Aggregations: req.Aggregations,
			StartTime: start, EndTime: end,
		}
		retry, retryErr := e.Client.QueryBatch(ctx, single)
		if retryErr != nil {
			continue
		}
		for _, sample := range retry.Samples {
			ts := sample.Timestamp
			if ts.IsZero() {
				ts = end
			}
			_ = e.Store.UpsertMetricSample(model.MetricSample{
				ID: model.MetricSampleID(e.TenantID, cr.Resource.ID, sample.MetricName, sample.Aggregation, ts),
				TenantID: e.TenantID, ResourceID: cr.Resource.ID,
				MetricName: sample.MetricName, Aggregation: sample.Aggregation,
				Value: sample.Value, Unit: sample.Unit, Dimensions: sample.Dimensions,
				Timestamp: ts, CollectedAt: now,
			})
			_ = e.Store.UpsertResourceTelemetry(model.ResourceTelemetry{
				ResourceID: cr.Resource.ID, TenantID: e.TenantID,
				Status: model.TelemetryStatusOK, LastCollectedAt: now, LastError: "", UpdatedAt: now,
			})
			res.Collected++
			res.Failed--
			if e.Metrics != nil {
				e.Metrics.IncCollectionSuccess(1)
			}
		}
	}
	return nil
}

func chunkResources(items []store.CollectibleResource, size int) [][]store.CollectibleResource {
	if size <= 0 {
		size = 50
	}
	var out [][]store.CollectibleResource
	for i := 0; i < len(items); i += size {
		end := i + size
		if end > len(items) {
			end = len(items)
		}
		out = append(out, items[i:end])
	}
	return out
}

func keys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func subscriptionFromID(id string) string {
	parts := strings.Split(strings.Trim(id, "/"), "/")
	for i, p := range parts {
		if strings.EqualFold(p, "subscriptions") && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return ""
}

// BuildBatches is exported for tests asserting batch size limits.
func BuildBatches(items []store.CollectibleResource, batchSize int) [][]store.CollectibleResource {
	return chunkResources(items, batchSize)
}
