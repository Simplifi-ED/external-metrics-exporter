package k8s

import "testing"

func TestResolvePodWorkloadViaReplicaSet(t *testing.T) {
	t.Parallel()
	records := []WorkloadRecord{
		{Kind: "Deployment", Name: "api-workload", Namespace: "application"},
		{Kind: "ReplicaSet", Name: "api-workload-rs", Owner: &OwnerRef{Kind: "Deployment", Name: "api-workload"}},
	}
	idx := BuildOwnerIndex(records)
	owner, ok := ResolvePodWorkload(OwnerRef{Kind: "ReplicaSet", Name: "api-workload-rs"}, idx)
	if !ok {
		t.Fatalf("expected owner resolution")
	}
	if owner.Kind != "Deployment" || owner.Name != "api-workload" {
		t.Fatalf("unexpected owner: %+v", owner)
	}
}

func TestIsPrimaryWorkloadKindIgnoresReplicaSet(t *testing.T) {
	t.Parallel()
	if IsPrimaryWorkloadKind("ReplicaSet") {
		t.Fatalf("replicaset must not be primary")
	}
}

func TestExtractAzureHostname(t *testing.T) {
	t.Parallel()
	candidates := ExtractHostnames("storage-account.blob.core.windows.net", "env:test")
	if len(candidates) != 1 {
		t.Fatalf("expected one hostname, got %#v", candidates)
	}
	if candidates[0].Hostname != "storage-account.blob.core.windows.net" {
		t.Fatalf("unexpected hostname: %s", candidates[0].Hostname)
	}
}

func TestRejectConfigFalsePositives(t *testing.T) {
	t.Parallel()
	raw := `
confidence:
  confirmedThreshold: 0.80
  activeThreshold: 0.50
  candidateThreshold: 0.20
store:
  path: /data/observer.db
`
	candidates := ExtractHostnames(raw, "configmap:config.yaml")
	if len(candidates) != 0 {
		t.Fatalf("expected no hostnames from config noise, got %#v", candidates)
	}
}

func TestKeepRealHostsFromConfigNoise(t *testing.T) {
	t.Parallel()
	raw := `
confirmedThreshold: 0.80
path: /data/observer.db
DATABASE_URL: https://database.postgres.database.azure.com:5432/app
`
	candidates := ExtractHostnames(raw, "configmap:config.yaml")
	if len(candidates) != 1 {
		t.Fatalf("expected only azure host, got %#v", candidates)
	}
	if candidates[0].Hostname != "database.postgres.database.azure.com" {
		t.Fatalf("unexpected host: %s", candidates[0].Hostname)
	}
}
