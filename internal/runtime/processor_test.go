package runtimeobs_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	runtimeobs "github.com/omnivya/external-metrics-exporter/internal/runtime"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestDNSObservationCreatesEvidence(t *testing.T) {
	t.Parallel()
	st, proc, wid := setupRuntime(t)

	result := proc.Ingest(runtimeobs.IngestRequest{
		DNS: []runtimeobs.DNSEvent{{
			Namespace: "application",
			Pod:       "api-workload-pod",
			Hostname:  "service.example.com",
			IPs:       []string{"10.0.10.12"},
		}},
	})
	if result.Accepted != 1 || result.Unresolved != 0 {
		t.Fatalf("unexpected ingest result: %+v", result)
	}

	deps, err := st.ListWorkloadDependencies(wid)
	if err != nil || len(deps) != 1 {
		t.Fatalf("expected 1 dependency, got %d err=%v", len(deps), err)
	}
	if deps[0].Evidence[0].Type != model.EvidenceDNSObserved {
		t.Fatalf("expected dns-observed, got %s", deps[0].Evidence[0].Type)
	}
	ep := deps[0].Target.(model.Endpoint)
	ips, err := st.ListEndpointIPs(ep.ID)
	if err != nil || len(ips) != 1 || ips[0] != "10.0.10.12" {
		t.Fatalf("expected IP association, got %#v err=%v", ips, err)
	}
}

func TestDNSAndNetworkCorrelation(t *testing.T) {
	t.Parallel()
	st, proc, wid := setupRuntime(t)

	_ = proc.Ingest(runtimeobs.IngestRequest{
		DNS: []runtimeobs.DNSEvent{{
			Namespace: "application",
			Pod:       "api-workload-pod",
			Hostname:  "service.example.com",
			IPs:       []string{"10.0.10.12"},
		}},
		Flows: []runtimeobs.FlowEvent{{
			Namespace: "application",
			Pod:       "api-workload-pod",
			DstIP:     "10.0.10.12",
			DstPort:   443,
			Protocol:  "tcp",
		}},
	})

	deps, err := st.ListWorkloadDependencies(wid)
	if err != nil || len(deps) != 1 {
		t.Fatalf("expected one aggregated dependency, got %d", len(deps))
	}
	if len(deps[0].Evidence) != 2 {
		t.Fatalf("expected dns+network evidence, got %d", len(deps[0].Evidence))
	}
	if deps[0].Dependency.Status != model.DepStatusActive {
		t.Fatalf("network evidence should promote active, got %s", deps[0].Dependency.Status)
	}
	types := map[string]bool{}
	for _, ev := range deps[0].Evidence {
		types[ev.Type] = true
	}
	if !types[model.EvidenceDNSObserved] || !types[model.EvidenceNetworkObserved] {
		t.Fatalf("missing evidence types: %#v", types)
	}
}

func TestMultipleIPsAssociated(t *testing.T) {
	t.Parallel()
	st, proc, wid := setupRuntime(t)
	_ = proc.Ingest(runtimeobs.IngestRequest{
		DNS: []runtimeobs.DNSEvent{{
			Namespace: "application",
			Pod:       "api-workload-pod",
			Hostname:  "multi.example.com",
			IPs:       []string{"10.0.1.1", "10.0.1.2"},
		}},
	})
	deps, _ := st.ListWorkloadDependencies(wid)
	ep := deps[0].Target.(model.Endpoint)
	ips, _ := st.ListEndpointIPs(ep.ID)
	if len(ips) != 2 {
		t.Fatalf("expected 2 IPs, got %#v", ips)
	}
}

func TestReplicaAggregation(t *testing.T) {
	t.Parallel()
	st, proc, wid := setupRuntime(t)
	now := time.Now().UTC()
	_ = st.UpsertPod(model.Pod{
		ID: model.PodID("tenant-a", "cluster-a", "application", "api-workload-pod-b"),
		TenantID: "tenant-a", ClusterID: "cluster-a", Namespace: "application",
		Name: "api-workload-pod-b", UID: "pod-b", WorkloadID: wid, Active: true,
		FirstSeenAt: now, LastSeenAt: now,
	})

	_ = proc.Ingest(runtimeobs.IngestRequest{
		Flows: []runtimeobs.FlowEvent{
			{Namespace: "application", Pod: "api-workload-pod", DstIP: "10.0.20.15", DstPort: 443, Protocol: "tcp"},
			{Namespace: "application", Pod: "api-workload-pod-b", DstIP: "10.0.20.15", DstPort: 443, Protocol: "tcp"},
		},
	})
	deps, _ := st.ListWorkloadDependencies(wid)
	if len(deps) != 1 {
		t.Fatalf("expected workload-level aggregation to one dependency, got %d", len(deps))
	}
}

func TestUnresolvedFlowCounted(t *testing.T) {
	t.Parallel()
	_, proc, _ := setupRuntime(t)
	result := proc.Ingest(runtimeobs.IngestRequest{
		Flows: []runtimeobs.FlowEvent{{
			Namespace: "application",
			Pod:       "unknown-pod",
			DstIP:     "10.0.20.15",
			DstPort:   443,
			Protocol:  "tcp",
		}},
	})
	if result.Unresolved != 1 || result.Accepted != 0 {
		t.Fatalf("expected unresolved event, got %+v", result)
	}
}

func TestFirstSeenPreserved(t *testing.T) {
	t.Parallel()
	st, proc, wid := setupRuntime(t)
	t1 := time.Date(2026, 7, 16, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(10 * time.Minute)

	_ = proc.Ingest(runtimeobs.IngestRequest{
		Flows: []runtimeobs.FlowEvent{{
			Namespace: "application", Pod: "api-workload-pod",
			DstIP: "10.0.20.15", DstPort: 443, Protocol: "tcp", ObservedAt: t1,
		}},
	})
	_ = proc.Ingest(runtimeobs.IngestRequest{
		Flows: []runtimeobs.FlowEvent{{
			Namespace: "application", Pod: "api-workload-pod",
			DstIP: "10.0.20.15", DstPort: 443, Protocol: "tcp", ObservedAt: t2,
		}},
	})

	deps, _ := st.ListWorkloadDependencies(wid)
	if !deps[0].Dependency.FirstSeenAt.Equal(t1) {
		t.Fatalf("firstSeen must stay %s, got %s", t1, deps[0].Dependency.FirstSeenAt)
	}
	if !deps[0].Dependency.LastSeenAt.Equal(t2) {
		t.Fatalf("lastSeen must update to %s, got %s", t2, deps[0].Dependency.LastSeenAt)
	}
}

func TestExpireStaleDNSEvidence(t *testing.T) {
	t.Parallel()
	st, proc, wid := setupRuntime(t)
	proc.DNSEvidenceTTL = 1 * time.Hour

	old := time.Now().UTC().Add(-2 * time.Hour)
	_ = proc.Ingest(runtimeobs.IngestRequest{
		DNS: []runtimeobs.DNSEvent{{
			Namespace: "application", Pod: "api-workload-pod",
			Hostname: "stale.example.com", IPs: []string{"10.0.9.9"}, ObservedAt: old,
		}},
	})
	if err := proc.ExpireStale(time.Now().UTC()); err != nil {
		t.Fatalf("expire: %v", err)
	}
	deps, _ := st.ListWorkloadDependencies(wid)
	if len(deps) != 0 {
		t.Fatalf("expired dependency must not appear in active view, got %d", len(deps))
	}
}

func setupRuntime(t *testing.T) (*store.SQLiteStore, *runtimeobs.Processor, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Now().UTC()
	wid := model.WorkloadID("tenant-a", "cluster-a", "application", "Deployment", "api-workload")
	_ = st.UpsertCluster("tenant-a", "cluster-a", "cluster-a", now)
	_ = st.UpsertWorkload(model.Workload{
		ID: wid, TenantID: "tenant-a", ClusterID: "cluster-a",
		Namespace: "application", Name: "api-workload", Kind: "Deployment",
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.UpsertPod(model.Pod{
		ID: model.PodID("tenant-a", "cluster-a", "application", "api-workload-pod"),
		TenantID: "tenant-a", ClusterID: "cluster-a", Namespace: "application",
		Name: "api-workload-pod", UID: "pod-a", WorkloadID: wid, Active: true,
		FirstSeenAt: now, LastSeenAt: now,
	})

	proc := &runtimeobs.Processor{
		Store:              st,
		TenantID:           "tenant-a",
		ClusterID:          "cluster-a",
		ActiveThreshold:    0.50,
		DNSEvidenceTTL:     time.Hour,
		NetworkEvidenceTTL: 30 * time.Minute,
	}
	return st, proc, wid
}
