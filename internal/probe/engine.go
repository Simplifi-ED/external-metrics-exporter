package probe

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/provider"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

// Engine actively probes discovered external endpoints to produce RED samples.
// This is the credential-free collection path for third-party HTTPS/TCP deps.
type Engine struct {
	Store         *store.SQLiteStore
	TenantID      string
	Timeout       time.Duration
	MaxConcurrent int
	HTTPClient    *http.Client
	Dial          func(ctx context.Context, network, address string) (net.Conn, error)
	Now           func() time.Time
}

type Result struct {
	Probed   int
	OK       int
	Failed   int
	Skipped  int
	Samples  int
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func (e *Engine) timeout() time.Duration {
	if e.Timeout > 0 {
		return e.Timeout
	}
	return 5 * time.Second
}

func (e *Engine) concurrency() int {
	if e.MaxConcurrent > 0 {
		return e.MaxConcurrent
	}
	return 8
}

func (e *Engine) httpClient() *http.Client {
	if e.HTTPClient != nil {
		return e.HTTPClient
	}
	return &http.Client{
		Timeout: e.timeout(),
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			DisableKeepAlives:   true,
			MaxIdleConnsPerHost: 1,
		},
		// Do not follow redirects into unexpected hosts; still counts as success.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

// Run probes active endpoints and writes metric samples (request/error/latency).
func (e *Engine) Run(ctx context.Context) (Result, error) {
	var res Result
	if e.Store == nil {
		return res, fmt.Errorf("store required")
	}
	endpoints, err := e.Store.ListEndpoints(e.TenantID, true)
	if err != nil {
		return res, err
	}

	sem := make(chan struct{}, e.concurrency())
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, ep := range endpoints {
		if !probeable(ep) || !e.hasAppDependency(ep.ID) {
			res.Skipped++
			continue
		}
		ep := ep
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			sample, ok := e.probeOne(ctx, ep)
			mu.Lock()
			defer mu.Unlock()
			res.Probed++
			if ok {
				res.OK++
			} else {
				res.Failed++
			}
			if sample {
				res.Samples++
			}
		}()
	}
	wg.Wait()
	return res, nil
}

func (e *Engine) hasAppDependency(endpointID string) bool {
	wids, err := e.Store.ListWorkloadIDsForEndpoint(endpointID)
	if err != nil || len(wids) == 0 {
		// No graph edge yet: still probe declared-only endpoints that look external.
		return true
	}
	for _, wid := range wids {
		wl, err := e.Store.GetWorkload(wid)
		if err != nil {
			continue
		}
		if !isSystemNamespace(wl.Namespace) {
			return true
		}
	}
	return false
}

func isSystemNamespace(ns string) bool {
	switch strings.ToLower(ns) {
	case "kube-system", "kube-public", "kube-node-lease", "local-path-storage", "observability":
		return true
	default:
		return false
	}
}

func probeable(ep model.Endpoint) bool {
	if ep.Hostname == "" && ep.IPAddress == "" {
		return false
	}
	h := strings.ToLower(ep.Hostname)
	if strings.HasSuffix(h, ".svc") || strings.HasSuffix(h, ".cluster.local") || strings.HasSuffix(h, ".local") {
		return false
	}
	if strings.HasSuffix(h, ".arpa") {
		return false
	}
	return true
}

func (e *Engine) probeOne(ctx context.Context, ep model.Endpoint) (wrote bool, ok bool) {
	now := e.now()
	timeout := e.timeout()
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var (
		latency   time.Duration
		errCount  float64
		headers   map[string]string
		probeErr  error
	)

	start := time.Now()
	switch {
	case isHTTP(ep):
		latency, headers, probeErr = e.probeHTTP(pctx, ep)
	default:
		latency, probeErr = e.probeTCP(pctx, ep)
	}
	if probeErr != nil {
		errCount = 1
		ok = false
	} else {
		ok = true
	}
	if latency <= 0 {
		latency = time.Since(start)
	}

	rid := ep.ID
	_ = e.Store.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID(e.TenantID, rid, "request_count", "Total", now),
		TenantID: e.TenantID, ResourceID: rid, MetricName: "request_count", Aggregation: "Total",
		Value: 1, Unit: "count", Timestamp: now, CollectedAt: now,
		Dimensions: map[string]string{"source": "probe"},
	})
	_ = e.Store.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID(e.TenantID, rid, "error_count", "Total", now),
		TenantID: e.TenantID, ResourceID: rid, MetricName: "error_count", Aggregation: "Total",
		Value: errCount, Unit: "count", Timestamp: now, CollectedAt: now,
		Dimensions: map[string]string{"source": "probe"},
	})
	_ = e.Store.UpsertMetricSample(model.MetricSample{
		ID: model.MetricSampleID(e.TenantID, rid, "duration_seconds", "Average", now),
		TenantID: e.TenantID, ResourceID: rid, MetricName: "duration_seconds", Aggregation: "Average",
		Value: latency.Seconds(), Unit: "seconds", Timestamp: now, CollectedAt: now,
		Dimensions: map[string]string{"source": "probe"},
	})
	if len(headers) > 0 {
		info := provider.ExtractRateLimitHeaders(headers)
		_ = (&provider.Engine{Store: e.Store, TenantID: e.TenantID, Now: e.Now}).ApplyRateLimitOnEndpoint(ep, info)
	}
	// Touch endpoint last-seen on successful reachability.
	if ok {
		ep.LastSeenAt = now
		ep.Active = true
		_ = e.Store.UpsertEndpoint(ep)
	}
	return true, ok
}

func isHTTP(ep model.Endpoint) bool {
	p := strings.ToLower(ep.Protocol)
	return p == "https" || p == "http" || ep.Port == 443 || ep.Port == 80
}

func (e *Engine) probeHTTP(ctx context.Context, ep model.Endpoint) (time.Duration, map[string]string, error) {
	scheme := "https"
	if strings.EqualFold(ep.Protocol, "http") || ep.Port == 80 {
		scheme = "http"
	}
	host := ep.Hostname
	if host == "" {
		host = ep.IPAddress
	}
	port := ep.Port
	if port <= 0 {
		if scheme == "http" {
			port = 80
		} else {
			port = 443
		}
	}
	url := fmt.Sprintf("%s://%s/", scheme, net.JoinHostPort(host, strconv.Itoa(port)))
	// JoinHostPort with hostname already including brackets is fine; for default ports prefer bare host.
	if (scheme == "https" && port == 443) || (scheme == "http" && port == 80) {
		url = fmt.Sprintf("%s://%s/", scheme, host)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "omnivya-external-metrics-exporter/probe")
	start := time.Now()
	resp, err := e.httpClient().Do(req)
	latency := time.Since(start)
	if err != nil {
		// Some hosts reject HEAD; retry once with GET (still no body retention).
		req2, err2 := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err2 != nil {
			return latency, nil, err
		}
		req2.Header.Set("User-Agent", "omnivya-external-metrics-exporter/probe")
		start = time.Now()
		resp, err = e.httpClient().Do(req2)
		latency = time.Since(start)
		if err != nil {
			return latency, nil, err
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	headers := map[string]string{}
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			headers[k] = vals[0]
		}
	}
	if resp.StatusCode >= 500 {
		return latency, headers, fmt.Errorf("http %d", resp.StatusCode)
	}
	return latency, headers, nil
}

func (e *Engine) probeTCP(ctx context.Context, ep model.Endpoint) (time.Duration, error) {
	host := ep.Hostname
	if host == "" {
		host = ep.IPAddress
	}
	port := ep.Port
	if port <= 0 {
		return 0, fmt.Errorf("tcp port required")
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dial := e.Dial
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	start := time.Now()
	conn, err := dial(ctx, "tcp", addr)
	latency := time.Since(start)
	if err != nil {
		return latency, err
	}
	_ = conn.Close()
	return latency, nil
}
