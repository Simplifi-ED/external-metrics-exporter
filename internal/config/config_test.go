package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	t.Parallel()

	raw := `
server:
  httpAddress: ":8080"
  metricsAddress: ":9090"
discovery:
  kubernetesInterval: 2m
  cloudInventoryInterval: 10m
  metricDefinitionInterval: 6h
  privateEndpointInterval: 10m
  identityInterval: 15m
runtime:
  dnsEvidenceTTL: 1h
  networkEvidenceTTL: 30m
  dependencyInactiveAfter: 24h
confidence:
  confirmedThreshold: 0.8
  activeThreshold: 0.5
  candidateThreshold: 0.2
collection:
  interval: 1m
  lookback: 5m
  batchSize: 50
  maxRetries: 5
cardinality:
  maxSeriesPerResource: 5000
  maxSeriesGlobal: 500000
  maxDimensionValues: 100
providers:
  azure:
    enabled: true
  external:
    enabled: true
    probe:
      enabled: true
      timeout: 5s
      maxConcurrent: 8
export:
  prometheus:
    enabled: true
  otlp:
    enabled: false
    endpoint: ""
    maxQueueSize: 100
  events:
    enabled: true
store:
  path: ./data/test.db
privacy:
  mode: strict
`
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Server.HTTPAddress != ":8080" {
		t.Fatalf("unexpected http address: %s", cfg.Server.HTTPAddress)
	}
	if cfg.Privacy.Mode != "strict" {
		t.Fatalf("unexpected privacy mode: %s", cfg.Privacy.Mode)
	}
}
