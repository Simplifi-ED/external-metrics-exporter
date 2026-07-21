package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
)

const (
	armScope     = "https://management.azure.com/.default"
	metricsAPI   = "2023-10-01"
	defsAPI      = "2024-02-01"
)

// LiveClient calls Azure Monitor metric definitions and metrics batch APIs.
type LiveClient struct {
	cred   azcore.TokenCredential
	client *http.Client
}

func NewLiveClient(cred azcore.TokenCredential) (*LiveClient, error) {
	if cred == nil {
		var err error
		cred, err = azidentity.NewDefaultAzureCredential(nil)
		if err != nil {
			return nil, fmt.Errorf("azure credential: %w", err)
		}
	}
	return &LiveClient{cred: cred, client: &http.Client{Timeout: 60 * time.Second}}, nil
}

func (c *LiveClient) ListDefinitions(ctx context.Context, providerResourceID string) ([]MetricDef, error) {
	u := fmt.Sprintf("https://management.azure.com%s/providers/Microsoft.Insights/metricDefinitions?api-version=%s",
		providerResourceID, defsAPI)
	body, status, err := c.do(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusTooManyRequests {
		return nil, ErrThrottled
	}
	if status >= 400 {
		return nil, fmt.Errorf("metric definitions HTTP %d: %s", status, truncate(string(body), 200))
	}
	var resp struct {
		Value []struct {
			Name struct {
				Value string `json:"value"`
			} `json:"name"`
			Unit                 string `json:"unit"`
			PrimaryAggregationType string `json:"primaryAggregationType"`
			SupportedAggregationTypes []string `json:"supportedAggregationTypes"`
			Dimensions           []struct {
				Value string `json:"value"`
			} `json:"dimensions"`
		} `json:"value"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	out := make([]MetricDef, 0, len(resp.Value))
	for _, v := range resp.Value {
		aggs := v.SupportedAggregationTypes
		if len(aggs) == 0 && v.PrimaryAggregationType != "" {
			aggs = []string{v.PrimaryAggregationType}
		}
		dims := make([]string, 0, len(v.Dimensions))
		for _, d := range v.Dimensions {
			dims = append(dims, d.Value)
		}
		out = append(out, MetricDef{
			Name: v.Name.Value, Unit: v.Unit, Aggregations: aggs, Dimensions: dims,
		})
	}
	return out, nil
}

func (c *LiveClient) QueryBatch(ctx context.Context, req BatchRequest) (BatchResult, error) {
	if req.SubscriptionID == "" || len(req.ResourceIDs) == 0 {
		return BatchResult{}, nil
	}
	// Per-resource query (batch API varies by region); keep cycle resilient.
	var out BatchResult
	out.Failed = map[string]error{}
	metricFilter := strings.Join(req.MetricNames, ",")
	agg := "Average"
	if len(req.Aggregations) > 0 {
		agg = req.Aggregations[0]
	}
	for _, rid := range req.ResourceIDs {
		q := url.Values{}
		q.Set("api-version", metricsAPI)
		q.Set("timespan", req.StartTime.UTC().Format(time.RFC3339)+"/"+req.EndTime.UTC().Format(time.RFC3339))
		q.Set("interval", "PT1M")
		q.Set("aggregation", agg)
		if metricFilter != "" {
			q.Set("metricnames", metricFilter)
		}
		u := fmt.Sprintf("https://management.azure.com%s/providers/Microsoft.Insights/metrics?%s", rid, q.Encode())
		body, status, err := c.do(ctx, http.MethodGet, u, nil)
		if err != nil {
			out.Failed[rid] = err
			continue
		}
		if status == http.StatusTooManyRequests {
			return BatchResult{}, ErrThrottled
		}
		if status >= 400 {
			out.Failed[rid] = fmt.Errorf("metrics HTTP %d", status)
			continue
		}
		samples, err := parseMetricResponse(rid, body)
		if err != nil {
			out.Failed[rid] = err
			continue
		}
		out.Samples = append(out.Samples, samples...)
	}
	return out, nil
}

func parseMetricResponse(resourceID string, body []byte) ([]Sample, error) {
	var resp struct {
		Value []struct {
			Name struct {
				Value string `json:"value"`
			} `json:"name"`
			Unit   string `json:"unit"`
			Timeseries []struct {
				Data []struct {
					TimeStamp time.Time `json:"timeStamp"`
					Average   *float64  `json:"average"`
					Total     *float64  `json:"total"`
					Maximum   *float64  `json:"maximum"`
					Minimum   *float64  `json:"minimum"`
					Count     *float64  `json:"count"`
				} `json:"data"`
			} `json:"timeseries"`
		} `json:"value"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	var out []Sample
	for _, m := range resp.Value {
		for _, series := range m.Timeseries {
			for i := len(series.Data) - 1; i >= 0; i-- {
				pt := series.Data[i]
				var val float64
				var agg string
				switch {
				case pt.Total != nil:
					val, agg = *pt.Total, "Total"
				case pt.Average != nil:
					val, agg = *pt.Average, "Average"
				case pt.Maximum != nil:
					val, agg = *pt.Maximum, "Maximum"
				case pt.Minimum != nil:
					val, agg = *pt.Minimum, "Minimum"
				case pt.Count != nil:
					val, agg = *pt.Count, "Count"
				default:
					continue
				}
				out = append(out, Sample{
					ResourceID: resourceID, MetricName: m.Name.Value, Aggregation: agg,
					Value: val, Unit: m.Unit, Timestamp: pt.TimeStamp,
				})
				break // latest point only
			}
		}
	}
	return out, nil
}

func (c *LiveClient) do(ctx context.Context, method, rawURL string, body io.Reader) ([]byte, int, error) {
	tok, err := c.cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{armScope}})
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+tok.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return b, resp.StatusCode, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
