package otlp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/normalize"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

// Sender delivers a marshaled OTLP-compatible payload.
type Sender interface {
	Send(ctx context.Context, payload []byte) error
}

// HTTPSender POSTs JSON to an OTLP/HTTP metrics endpoint.
type HTTPSender struct {
	Endpoint string
	Client   *http.Client
}

func (s *HTTPSender) Send(ctx context.Context, payload []byte) error {
	if s.Endpoint == "" {
		return fmt.Errorf("otlp endpoint required")
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("otlp http %d", resp.StatusCode)
	}
	return nil
}

// Exporter exports normalized signals with a bounded retry queue.
type Exporter struct {
	mu         sync.Mutex
	Store      *store.SQLiteStore
	TenantID   string
	Sender     Sender
	MaxQueue   int
	MaxRetries int
	queue      []queued
}

type queued struct {
	payload  []byte
	attempts int
}

func NewExporter(st *store.SQLiteStore, tenantID string, sender Sender, maxQueue, maxRetries int) *Exporter {
	if maxQueue <= 0 {
		maxQueue = 100
	}
	if maxRetries <= 0 {
		maxRetries = 5
	}
	return &Exporter{Store: st, TenantID: tenantID, Sender: sender, MaxQueue: maxQueue, MaxRetries: maxRetries}
}

func (e *Exporter) QueueLen() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.queue)
}

// Export reads current signals and attempts delivery; failures enqueue with bound.
func (e *Exporter) Export(ctx context.Context) error {
	if e.Store == nil || e.Sender == nil {
		return fmt.Errorf("store and sender required")
	}
	signals, err := e.Store.ListNormalizedSignals(e.TenantID, "")
	if err != nil {
		return err
	}
	payload, err := MarshalSignals(e.TenantID, normalize.ExportableSignals(signals))
	if err != nil {
		return err
	}
	if err := e.Sender.Send(ctx, payload); err != nil {
		e.enqueue(payload)
		return err
	}
	return e.flush(ctx)
}

func (e *Exporter) enqueue(payload []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.queue) >= e.MaxQueue {
		// Drop oldest to keep memory bounded.
		e.queue = e.queue[1:]
	}
	e.queue = append(e.queue, queued{payload: payload})
}

func (e *Exporter) flush(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var remaining []queued
	for _, q := range e.queue {
		if err := e.Sender.Send(ctx, q.payload); err != nil {
			q.attempts++
			if q.attempts < e.MaxRetries {
				remaining = append(remaining, q)
			}
			// exhausted retries: drop (bounded memory)
			continue
		}
	}
	e.queue = remaining
	return nil
}

// Retry drains the bounded queue.
func (e *Exporter) Retry(ctx context.Context) error {
	return e.flush(ctx)
}

type otlpEnvelope struct {
	ResourceMetrics []resourceMetrics `json:"resourceMetrics"`
}

type resourceMetrics struct {
	Resource resource `json:"resource"`
	ScopeMetrics []scopeMetrics `json:"scopeMetrics"`
}

type resource struct {
	Attributes []kv `json:"attributes"`
}

type scopeMetrics struct {
	Metrics []metric `json:"metrics"`
}

type metric struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Gauge       *gauge `json:"gauge,omitempty"`
}

type gauge struct {
	DataPoints []dataPoint `json:"dataPoints"`
}

type dataPoint struct {
	AsDouble   float64 `json:"asDouble"`
	TimeUnixNano string `json:"timeUnixNano"`
	Attributes []kv    `json:"attributes"`
}

type kv struct {
	Key   string `json:"key"`
	Value struct {
		StringValue string `json:"stringValue,omitempty"`
	} `json:"value"`
}

func MarshalSignals(tenantID string, signals []model.NormalizedSignal) ([]byte, error) {
	attrs := []kv{strKV("tenant_id", tenantID), strKV("service.name", "external-metrics-exporter")}
	var metrics []metric
	for _, s := range signals {
		name := "omnivya_dependency_" + s.Signal
		dpAttrs := []kv{
			strKV("tenant_id", s.TenantID),
			strKV("resource_id", s.ShortResourceID),
			strKV("dependency_id", s.ResourceID),
			strKV("signal", s.Signal),
		}
		if s.WorkloadID != "" {
			dpAttrs = append(dpAttrs, strKV("workload", s.WorkloadID))
		}
		ts := s.SourceTime
		if ts.IsZero() {
			ts = s.ProcessedTime
		}
		metrics = append(metrics, metric{
			Name: name,
			Gauge: &gauge{DataPoints: []dataPoint{{
				AsDouble: s.Value,
				TimeUnixNano: fmt.Sprintf("%d", ts.UnixNano()),
				Attributes: dpAttrs,
			}}},
		})
	}
	env := otlpEnvelope{ResourceMetrics: []resourceMetrics{{
		Resource: resource{Attributes: attrs},
		ScopeMetrics: []scopeMetrics{{Metrics: metrics}},
	}}}
	return json.Marshal(env)
}

func strKV(k, v string) kv {
	var out kv
	out.Key = k
	out.Value.StringValue = v
	return out
}

// FakeSender records payloads and can fail on demand.
type FakeSender struct {
	mu       sync.Mutex
	Payloads [][]byte
	FailN    int
}

func (f *FakeSender) Send(context.Context, []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.FailN > 0 {
		f.FailN--
		return fmt.Errorf("otlp backend unavailable")
	}
	return nil
}

func (f *FakeSender) SendRecord(ctx context.Context, payload []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.FailN > 0 {
		f.FailN--
		return fmt.Errorf("otlp backend unavailable")
	}
	f.Payloads = append(f.Payloads, append([]byte(nil), payload...))
	return nil
}

// RecordingSender implements Sender and keeps payloads.
type RecordingSender struct {
	FakeSender
}

func (r *RecordingSender) Send(ctx context.Context, payload []byte) error {
	return r.SendRecord(ctx, payload)
}
