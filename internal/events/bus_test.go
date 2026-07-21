package events_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/events"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestEventDedupAndRetry(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	bus := events.NewBus(st, 10)
	ev := model.ObserverEvent{
		ID: model.EventID("t1", model.EventDependencyDiscovered, "dep-1"),
		TenantID: "t1", Type: model.EventDependencyDiscovered, SubjectID: "dep-1",
		DedupKey: "dep-1|discovered", CreatedAt: time.Now().UTC(),
	}
	if err := bus.Publish(ev); err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(ev); err != nil {
		t.Fatal(err)
	}
	if len(bus.Pending()) != 1 {
		t.Fatalf("dedup failed: %d", len(bus.Pending()))
	}

	bus.SetFailNext(1)
	ev2 := ev
	ev2.ID = model.EventID("t1", model.EventHealthChanged, "res|healthy->degraded")
	ev2.Type = model.EventHealthChanged
	ev2.SubjectID = "res-1"
	ev2.DedupKey = "res-1|degraded"
	if err := bus.Publish(ev2); err == nil {
		t.Fatal("expected temporary failure")
	}
	n, err := bus.RetryUnpublished()
	if err != nil || n < 1 {
		t.Fatalf("retry: n=%d err=%v", n, err)
	}
}
