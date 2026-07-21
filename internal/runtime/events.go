package runtimeobs

import "time"

// DNSEvent is a privacy-safe DNS observation from eBPF/runtime telemetry.
type DNSEvent struct {
	TenantID  string    `json:"tenantId,omitempty"`
	ClusterID string    `json:"clusterId,omitempty"`
	Namespace string    `json:"namespace"`
	Pod       string    `json:"pod"`
	Hostname  string    `json:"hostname"`
	IPs       []string  `json:"ips,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
}

// FlowEvent is a privacy-safe outbound network connection observation.
type FlowEvent struct {
	TenantID    string    `json:"tenantId,omitempty"`
	ClusterID   string    `json:"clusterId,omitempty"`
	Namespace   string    `json:"namespace"`
	Pod         string    `json:"pod"`
	DstIP       string    `json:"dstIp"`
	DstPort     int       `json:"dstPort"`
	Protocol    string    `json:"protocol"`
	ObservedAt  time.Time `json:"observedAt,omitempty"`
}

// IngestRequest accepts a batch of runtime events.
type IngestRequest struct {
	DNS   []DNSEvent  `json:"dns,omitempty"`
	Flows []FlowEvent `json:"flows,omitempty"`
}

// IngestResult summarizes processing outcome.
type IngestResult struct {
	Accepted   int `json:"accepted"`
	Unresolved int `json:"unresolved"`
	Errors     int `json:"errors"`
}
