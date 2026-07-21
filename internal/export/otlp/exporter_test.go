package otlp_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/export/otlp"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestOTLPExportPreservesAttributes(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	rid := model.ResourceID("t1", "external:api.vendor.example")
	_ = st.ReplaceNormalizedSignals("t1", []model.NormalizedSignal{
		{
			ID: "1", TenantID: "t1", ResourceID: rid, ShortResourceID: model.ShortResourceID(rid),
			WorkloadID: "wl-api", Signal: model.SignalTraffic, Value: 10, Status: model.SignalStatusOK,
			SourceTime: now, ProcessedTime: now,
		},
	}, now)

	sender := &otlp.RecordingSender{}
	exp := otlp.NewExporter(st, "t1", sender, 10, 3)
	if err := exp.Export(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sender.Payloads) != 1 {
		t.Fatalf("expected 1 payload, got %d", len(sender.Payloads))
	}
	var env map[string]any
	if err := json.Unmarshal(sender.Payloads[0], &env); err != nil {
		t.Fatal(err)
	}
	raw := string(sender.Payloads[0])
	for _, want := range []string{"tenant_id", "dependency_id", "workload", "omnivya_dependency_"} {
		if !contains(raw, want) {
			t.Fatalf("payload missing %q: %s", want, raw)
		}
	}
	_ = env
}

func TestOTLPBoundedQueueOnFailure(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	rid := model.ResourceID("t1", "external:api.vendor.example")
	_ = st.ReplaceNormalizedSignals("t1", []model.NormalizedSignal{
		{
			ID: "1", TenantID: "t1", ResourceID: rid, ShortResourceID: model.ShortResourceID(rid),
			Signal: model.SignalTraffic, Value: 1, Status: model.SignalStatusOK,
			SourceTime: now, ProcessedTime: now,
		},
	}, now)

	sender := &otlp.FakeSender{FailN: 1000}
	exp := otlp.NewExporter(st, "t1", sender, 3, 5)
	for i := 0; i < 10; i++ {
		_ = exp.Export(context.Background())
	}
	if exp.QueueLen() > 3 {
		t.Fatalf("queue grew unbounded: %d", exp.QueueLen())
	}
	if exp.QueueLen() != 3 {
		t.Fatalf("expected queue capped at 3, got %d", exp.QueueLen())
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		(func() bool {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		})())
}
