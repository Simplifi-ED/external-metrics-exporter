package events

import (
	"sync"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

// Bus is a bounded in-memory + durable event buffer with deduplication.
type Bus struct {
	mu       sync.Mutex
	Store    *store.SQLiteStore
	Capacity int
	pending  []model.ObserverEvent
	lastKey  map[string]string // subject -> last published dedup key fragment
	failNext int               // test hook: fail N publishes
}

func NewBus(st *store.SQLiteStore, capacity int) *Bus {
	if capacity <= 0 {
		capacity = 1000
	}
	return &Bus{Store: st, Capacity: capacity, lastKey: map[string]string{}}
}

func (b *Bus) Publish(ev model.ObserverEvent) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	if ev.DedupKey == "" {
		ev.DedupKey = ev.Type + "|" + ev.SubjectID
	}
	// Avoid duplicate state-change for same dedup key still pending/unpublished.
	if prev, ok := b.lastKey[ev.SubjectID+"|"+ev.Type]; ok && prev == ev.DedupKey {
		return nil
	}
	if b.failNext > 0 {
		b.failNext--
		ev.Published = false
		ev.Attempts++
		b.enqueue(ev)
		if b.Store != nil {
			_ = b.Store.UpsertEvent(ev)
		}
		return errUnavailable
	}
	ev.Published = true
	ev.Attempts++
	b.lastKey[ev.SubjectID+"|"+ev.Type] = ev.DedupKey
	b.enqueue(ev)
	if b.Store != nil {
		return b.Store.UpsertEvent(ev)
	}
	return nil
}

var errUnavailable = &busError{msg: "event bus temporarily unavailable"}

type busError struct{ msg string }

func (e *busError) Error() string { return e.msg }

func (b *Bus) enqueue(ev model.ObserverEvent) {
	if len(b.pending) >= b.Capacity {
		// Drop oldest unpublished first, else oldest.
		b.pending = b.pending[1:]
	}
	b.pending = append(b.pending, ev)
}

func (b *Bus) Pending() []model.ObserverEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]model.ObserverEvent, len(b.pending))
	copy(out, b.pending)
	return out
}

func (b *Bus) RetryUnpublished() (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for i := range b.pending {
		if b.pending[i].Published {
			continue
		}
		b.pending[i].Published = true
		b.pending[i].Attempts++
		b.lastKey[b.pending[i].SubjectID+"|"+b.pending[i].Type] = b.pending[i].DedupKey
		if b.Store != nil {
			_ = b.Store.UpsertEvent(b.pending[i])
		}
		n++
	}
	return n, nil
}

// SetFailNext is for tests.
func (b *Bus) SetFailNext(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failNext = n
}
