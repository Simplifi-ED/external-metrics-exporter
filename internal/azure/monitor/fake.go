package monitor

import (
	"context"
	"strings"
	"sync"
)

// FakeClient is an in-memory Azure Monitor client for tests.
type FakeClient struct {
	mu          sync.Mutex
	Definitions map[string][]MetricDef // provider resource ID -> defs
	Samples     map[string][]Sample    // provider resource ID -> samples
	FailDefs    map[string]error
	FailQuery   error
	ThrottleN   int // fail first N QueryBatch calls with ErrThrottled
	QueryCalls  int
	BatchSizes  []int
	PartialFail map[string]error // provider ID -> error in batch result
}

func NewFakeClient() *FakeClient {
	return &FakeClient{
		Definitions: map[string][]MetricDef{},
		Samples:     map[string][]Sample{},
		FailDefs:    map[string]error{},
		PartialFail: map[string]error{},
	}
}

func (f *FakeClient) ListDefinitions(_ context.Context, providerResourceID string) ([]MetricDef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.FailDefs[strings.ToLower(providerResourceID)]; ok {
		return nil, err
	}
	for k, v := range f.Definitions {
		if strings.EqualFold(k, providerResourceID) {
			return append([]MetricDef(nil), v...), nil
		}
	}
	return nil, nil
}

func (f *FakeClient) QueryBatch(_ context.Context, req BatchRequest) (BatchResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.QueryCalls++
	f.BatchSizes = append(f.BatchSizes, len(req.ResourceIDs))
	if f.ThrottleN > 0 {
		f.ThrottleN--
		return BatchResult{}, ErrThrottled
	}
	if f.FailQuery != nil {
		return BatchResult{}, f.FailQuery
	}
	var out BatchResult
	out.Failed = map[string]error{}
	for _, rid := range req.ResourceIDs {
		if err, ok := f.PartialFail[strings.ToLower(rid)]; ok {
			out.Failed[rid] = err
			continue
		}
		for k, samples := range f.Samples {
			if strings.EqualFold(k, rid) {
				out.Samples = append(out.Samples, samples...)
			}
		}
	}
	return out, nil
}
