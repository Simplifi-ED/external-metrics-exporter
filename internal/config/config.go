package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server      ServerConfig      `yaml:"server"`
	Kubernetes  KubernetesConfig  `yaml:"kubernetes"`
	Discovery   DiscoveryConfig   `yaml:"discovery"`
	Runtime     RuntimeConfig     `yaml:"runtime"`
	Confidence  ConfidenceConfig  `yaml:"confidence"`
	Collection  CollectionConfig  `yaml:"collection"`
	Cardinality CardinalityConfig `yaml:"cardinality"`
	Providers   ProvidersConfig   `yaml:"providers"`
	Export      ExportConfig      `yaml:"export"`
	Store       StoreConfig       `yaml:"store"`
	Privacy     PrivacyConfig     `yaml:"privacy"`
}

type ServerConfig struct {
	HTTPAddress    string `yaml:"httpAddress"`
	MetricsAddress string `yaml:"metricsAddress"`
}

type KubernetesConfig struct {
	Enabled     bool   `yaml:"enabled"`
	TenantID    string `yaml:"tenantId"`
	ClusterID   string `yaml:"clusterId"`
	ClusterName string `yaml:"clusterName"`
	Kubeconfig  string `yaml:"kubeconfig"`
	InCluster   bool   `yaml:"inCluster"`
}

type DiscoveryConfig struct {
	KubernetesInterval       time.Duration `yaml:"kubernetesInterval"`
	CloudInventoryInterval   time.Duration `yaml:"cloudInventoryInterval"`
	MetricDefinitionInterval time.Duration `yaml:"metricDefinitionInterval"`
	PrivateEndpointInterval  time.Duration `yaml:"privateEndpointInterval"`
	IdentityInterval         time.Duration `yaml:"identityInterval"`
}

type RuntimeConfig struct {
	DNSEvidenceTTL         time.Duration `yaml:"dnsEvidenceTTL"`
	NetworkEvidenceTTL     time.Duration `yaml:"networkEvidenceTTL"`
	DependencyInactiveAfter time.Duration `yaml:"dependencyInactiveAfter"`
}

type ConfidenceConfig struct {
	ConfirmedThreshold float64 `yaml:"confirmedThreshold"`
	ActiveThreshold    float64 `yaml:"activeThreshold"`
	CandidateThreshold float64 `yaml:"candidateThreshold"`
}

type CollectionConfig struct {
	Interval   time.Duration `yaml:"interval"`
	Lookback   time.Duration `yaml:"lookback"`
	BatchSize  int           `yaml:"batchSize"`
	MaxRetries int           `yaml:"maxRetries"`
}

type CardinalityConfig struct {
	MaxSeriesPerResource int `yaml:"maxSeriesPerResource"`
	MaxSeriesGlobal      int `yaml:"maxSeriesGlobal"`
	MaxDimensionValues   int `yaml:"maxDimensionValues"`
}

type ProvidersConfig struct {
	Azure    AzureProviderConfig    `yaml:"azure"`
	External ExternalProviderConfig `yaml:"external"`
}

type ProviderEnabled struct {
	Enabled bool `yaml:"enabled"`
}

type ExternalProviderConfig struct {
	Enabled bool        `yaml:"enabled"`
	Probe   ProbeConfig `yaml:"probe"`
}

type ProbeConfig struct {
	Enabled       bool          `yaml:"enabled"`
	Timeout       time.Duration `yaml:"timeout"`
	MaxConcurrent int           `yaml:"maxConcurrent"`
}

type AzureProviderConfig struct {
	Enabled             bool     `yaml:"enabled"`
	Subscriptions       []string `yaml:"subscriptions"`
	UseWorkloadIdentity bool     `yaml:"useWorkloadIdentity"`
	AKSResourceID       string   `yaml:"aksResourceId"`
}

type ExportConfig struct {
	Prometheus ProviderEnabled `yaml:"prometheus"`
	OTLP       OTLPConfig      `yaml:"otlp"`
	Events     ProviderEnabled `yaml:"events"`
}

type OTLPConfig struct {
	Enabled      bool   `yaml:"enabled"`
	Endpoint     string `yaml:"endpoint"`
	MaxQueueSize int    `yaml:"maxQueueSize"`
}

type StoreConfig struct {
	Path string `yaml:"path"`
}

type PrivacyConfig struct {
	Mode string `yaml:"mode"`
}

func Load(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) applyDefaults() {
	if !c.Providers.External.Enabled {
		return
	}
	if c.Providers.External.Probe.Timeout <= 0 {
		c.Providers.External.Probe.Timeout = 5 * time.Second
	}
	if c.Providers.External.Probe.MaxConcurrent <= 0 {
		c.Providers.External.Probe.MaxConcurrent = 8
	}
}

func (c Config) Validate() error {
	if c.Server.HTTPAddress == "" {
		return fmt.Errorf("server.httpAddress is required")
	}
	if c.Server.MetricsAddress == "" {
		return fmt.Errorf("server.metricsAddress is required")
	}
	if c.Store.Path == "" {
		return fmt.Errorf("store.path is required")
	}
	if c.Privacy.Mode == "" {
		return fmt.Errorf("privacy.mode is required")
	}
	if c.Collection.BatchSize <= 0 {
		return fmt.Errorf("collection.batchSize must be > 0")
	}
	if c.Kubernetes.Enabled {
		if c.Kubernetes.TenantID == "" {
			return fmt.Errorf("kubernetes.tenantId is required when kubernetes.enabled=true")
		}
		if c.Kubernetes.ClusterID == "" {
			return fmt.Errorf("kubernetes.clusterId is required when kubernetes.enabled=true")
		}
		if c.Kubernetes.ClusterName == "" {
			return fmt.Errorf("kubernetes.clusterName is required when kubernetes.enabled=true")
		}
	}
	return nil
}
