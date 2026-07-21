package model

import "time"

const (
	EntityWorkload   = "workload"
	EntityPod        = "pod"
	EntityEndpoint   = "endpoint"
	EntityResource   = "resource"
	EntityDependency = "dependency"

	EvidenceDeclared                = "declared"
	EvidenceAuthorized              = "authorized"
	EvidenceDNSObserved             = "dns-observed"
	EvidenceNetworkObserved         = "network-observed"
	EvidenceTraceObserved           = "trace-observed"
	EvidenceStorageMounted          = "storage-mounted"
	EvidencePrivateEndpointResolved = "private-endpoint-resolved"
	EvidenceProviderConfirmed       = "provider-confirmed"
	EvidenceManuallyConfirmed       = "manually-confirmed"
	EvidenceManuallyRejected        = "manually-rejected"

	DepStatusWeak      = "weak"
	DepStatusCandidate = "candidate"
	DepStatusActive    = "active"
	DepStatusConfirmed = "confirmed"
	DepStatusRejected  = "rejected"
	DepStatusInactive  = "inactive"

	IdentityStatusResolved   = "resolved"
	IdentityStatusUnresolved = "unresolved"
)

type Workload struct {
	ID          string     `json:"id"`
	TenantID    string     `json:"tenantId"`
	ClusterID   string     `json:"clusterId"`
	Namespace   string     `json:"namespace"`
	Name        string     `json:"name"`
	Kind        string     `json:"kind"`
	UID         string     `json:"uid,omitempty"`
	Criticality int        `json:"criticality,omitempty"`
	Active      bool       `json:"active"`
	FirstSeenAt time.Time  `json:"firstSeenAt"`
	LastSeenAt  time.Time  `json:"lastSeenAt"`
	DeletedAt   *time.Time `json:"deletedAt,omitempty"`
}

type Pod struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenantId"`
	ClusterID   string    `json:"clusterId"`
	Namespace   string    `json:"namespace"`
	Name        string    `json:"name"`
	UID         string    `json:"uid"`
	WorkloadID  string    `json:"workloadId"`
	Active      bool      `json:"active"`
	FirstSeenAt time.Time `json:"firstSeenAt"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
}

type Endpoint struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenantId"`
	Hostname    string    `json:"hostname,omitempty"`
	IPAddress   string    `json:"ipAddress,omitempty"`
	Port        int       `json:"port,omitempty"`
	Protocol    string    `json:"protocol,omitempty"`
	Provider    string    `json:"provider,omitempty"`
	Type        string    `json:"type,omitempty"`
	Active      bool      `json:"active"`
	FirstSeenAt time.Time `json:"firstSeenAt"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
}

type CloudResource struct {
	ID         string    `json:"id"`
	TenantID   string    `json:"tenantId"`
	Provider   string    `json:"provider"`
	ProviderID string    `json:"providerId"`
	Type       string    `json:"type"`
	Name       string    `json:"name"`
	Active     bool      `json:"active"`
	FirstSeenAt time.Time `json:"firstSeenAt"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
}

type Dependency struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"tenantId"`
	SourceID   string     `json:"sourceId"`
	TargetID   string     `json:"targetId"`
	SourceType string     `json:"sourceType"`
	TargetType string     `json:"targetType"`
	Status     string     `json:"status"`
	Confidence float64    `json:"confidence"`
	Active     bool       `json:"active"`
	FirstSeenAt time.Time `json:"firstSeenAt"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
}

type Evidence struct {
	ID          string            `json:"id"`
	TenantID    string            `json:"tenantId"`
	Type        string            `json:"type"`
	Source      string            `json:"source"`
	SubjectID   string            `json:"subjectId"`
	ObjectID    string            `json:"objectId"`
	Attributes  map[string]string `json:"attributes,omitempty"`
	Confidence  float64           `json:"confidence"`
	Active      bool              `json:"active"`
	FirstSeenAt time.Time         `json:"firstSeenAt"`
	LastSeenAt  time.Time         `json:"lastSeenAt"`
}

type SecretReference struct {
	TenantID    string `json:"tenantId"`
	WorkloadID  string `json:"workloadId"`
	Namespace   string `json:"namespace"`
	SecretName  string `json:"secretName"`
	KeyName     string `json:"keyName"`
}

type WorkloadDependencyView struct {
	Dependency Dependency `json:"dependency"`
	Target     any        `json:"target"`
	Evidence   []Evidence `json:"evidence"`
}

type Relation struct {
	ID          string            `json:"id"`
	TenantID    string            `json:"tenantId"`
	SourceID    string            `json:"sourceId"`
	TargetID    string            `json:"targetId"`
	Type        string            `json:"type"`
	Attributes  map[string]string `json:"attributes,omitempty"`
	Active      bool              `json:"active"`
	FirstSeenAt time.Time         `json:"firstSeenAt"`
	LastSeenAt  time.Time         `json:"lastSeenAt"`
}

// WorkloadIdentity binds a Kubernetes ServiceAccount to an Azure Managed Identity.
type WorkloadIdentity struct {
	WorkloadID        string            `json:"workloadId"`
	TenantID          string            `json:"tenantId"`
	Namespace         string            `json:"namespace"`
	ServiceAccount    string            `json:"serviceAccount"`
	ClientID          string            `json:"clientId,omitempty"`
	ManagedIdentityID string            `json:"managedIdentityId,omitempty"`
	PrincipalID       string            `json:"principalId,omitempty"`
	Status            string            `json:"status"`
	Attributes        map[string]string `json:"attributes,omitempty"`
	FirstSeenAt       time.Time         `json:"firstSeenAt"`
	LastSeenAt        time.Time         `json:"lastSeenAt"`
}

const (
	TelemetryStatusOK          = "ok"
	TelemetryStatusUnsupported = "unsupported"
	TelemetryStatusError       = "error"
	TelemetryStatusUnknown     = "unknown"

	LimitKindHard = "hard"
	LimitKindSoft = "soft"

	QuotaStatusOK      = "ok"
	QuotaStatusUnknown = "unknown"
	QuotaStatusCritical = "critical"
)

type MetricDefinition struct {
	ID                 string    `json:"id"`
	TenantID           string    `json:"tenantId"`
	ResourceID         string    `json:"resourceId"`
	ResourceType       string    `json:"resourceType"`
	ProviderMetricName string    `json:"providerMetricName"`
	NormalizedSignal   string    `json:"normalizedSignal,omitempty"`
	Unit               string    `json:"unit,omitempty"`
	Aggregations       []string  `json:"aggregations,omitempty"`
	Dimensions         []string  `json:"dimensions,omitempty"`
	HighCardinality    bool      `json:"highCardinality"`
	CollectionPriority int       `json:"collectionPriority"`
	FetchedAt          time.Time `json:"fetchedAt"`
	ExpiresAt          time.Time `json:"expiresAt"`
}

type MetricSample struct {
	ID           string            `json:"id"`
	TenantID     string            `json:"tenantId"`
	ResourceID   string            `json:"resourceId"`
	MetricName   string            `json:"metricName"`
	Aggregation  string            `json:"aggregation"`
	Value        float64           `json:"value"`
	Unit         string            `json:"unit,omitempty"`
	Dimensions   map[string]string `json:"dimensions,omitempty"`
	Timestamp    time.Time         `json:"timestamp"`
	CollectedAt  time.Time         `json:"collectedAt"`
	AgeSeconds   float64           `json:"ageSeconds,omitempty"`
}

type ResourceTelemetry struct {
	ResourceID      string    `json:"resourceId"`
	TenantID        string    `json:"tenantId"`
	Status          string    `json:"status"`
	LastCollectedAt time.Time `json:"lastCollectedAt,omitempty"`
	LastError       string    `json:"lastError,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type CapacityLimit struct {
	ID             string    `json:"id"`
	TenantID       string    `json:"tenantId"`
	ResourceID     string    `json:"resourceId"`
	Name           string    `json:"name"`
	Value          float64   `json:"value"`
	Unit           string    `json:"unit"`
	Kind           string    `json:"kind"`
	Source         string    `json:"source"`
	EffectiveAt    time.Time `json:"effectiveAt"`
	LastVerifiedAt time.Time `json:"lastVerifiedAt"`
	Confidence     float64   `json:"confidence"`
	Active         bool      `json:"active"`
}

type Quota struct {
	ID          string     `json:"id"`
	TenantID    string     `json:"tenantId"`
	Scope       string     `json:"scope"`
	Name        string     `json:"name"`
	Usage       float64    `json:"usage"`
	Limit       float64    `json:"limit"`
	Unit        string     `json:"unit,omitempty"`
	Utilization float64    `json:"utilization"`
	Remaining   float64    `json:"remaining"`
	Status      string     `json:"status"`
	ResetAt     *time.Time `json:"resetAt,omitempty"`
	Reason      string     `json:"reason,omitempty"`
	LastSeenAt  time.Time  `json:"lastSeenAt"`
}

const (
	SignalTraffic      = "traffic"
	SignalErrors       = "errors"
	SignalLatency      = "latency"
	SignalSaturation   = "saturation"
	SignalUtilization  = "utilization"
	SignalRemaining    = "capacity_remaining"
	SignalAvailability = "availability"

	SignalStatusOK           = "ok"
	SignalStatusUnsupported  = "unsupported"
	SignalStatusLimitUnknown = "limit-unknown"

	CardinalityStatusOK      = "ok"
	CardinalityStatusLimited = "cardinality-limited"
)

// NormalizedSignal is a profile-mapped RED/USE/Golden Signal.
type NormalizedSignal struct {
	ID              string            `json:"id"`
	TenantID        string            `json:"tenantId"`
	ResourceID      string            `json:"resourceId"`
	ShortResourceID string            `json:"shortResourceId"`
	WorkloadID      string            `json:"workloadId,omitempty"`
	Signal          string            `json:"signal"`
	Value           float64           `json:"value"`
	Unit            string            `json:"unit,omitempty"`
	Status          string            `json:"status"`
	Reason          string            `json:"reason,omitempty"`
	SourceMetric    string            `json:"sourceMetric,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
	Priority        int               `json:"priority"`
	SourceTime      time.Time         `json:"sourceTime"`
	ProcessedTime   time.Time         `json:"processedTime"`
}

const (
	HealthHealthy  = "healthy"
	HealthDegraded = "degraded"
	HealthCritical = "critical"
	HealthUnknown  = "unknown"

	EventDependencyDiscovered = "observer.dependency.discovered"
	EventDependencyConfirmed  = "observer.dependency.confirmed"
	EventDependencyInactive   = "observer.dependency.inactive"
	EventDependencyRejected   = "observer.dependency.rejected"
	EventHealthChanged        = "observer.health.changed"
)

type HealthReason struct {
	Signal          string  `json:"signal"`
	Value           float64 `json:"value"`
	Threshold       float64 `json:"threshold"`
	ThresholdSource string  `json:"thresholdSource"`
	Severity        string  `json:"severity"` // warning|critical
	Message         string  `json:"message,omitempty"`
}

type HealthState struct {
	ID            string         `json:"id"`
	TenantID      string         `json:"tenantId"`
	SubjectID     string         `json:"subjectId"` // resource or dependency id
	SubjectType   string         `json:"subjectType"`
	Status        string         `json:"status"`
	Reasons       []HealthReason `json:"reasons,omitempty"`
	Freshness     time.Time      `json:"freshness"`
	EvaluatedAt   time.Time      `json:"evaluatedAt"`
	Profile       string         `json:"profile,omitempty"`
}

type Threshold struct {
	Signal   string  `json:"signal"`
	Warning  float64 `json:"warning"`
	Critical float64 `json:"critical"`
	Source   string  `json:"source"` // global|type|tenant
	HigherIsWorse bool `json:"higherIsWorse"`
}

type BlastRadiusItem struct {
	WorkloadID   string  `json:"workloadId"`
	WorkloadName string  `json:"workloadName,omitempty"`
	Namespace    string  `json:"namespace,omitempty"`
	Kind         string  `json:"kind,omitempty"`
	ClusterID    string  `json:"clusterId,omitempty"`
	TenantID     string  `json:"tenantId"`
	Relation     string  `json:"relation"` // direct|transitive
	Confidence   float64 `json:"confidence"`
	Criticality  int     `json:"criticality"`
	DependencyID string  `json:"dependencyId,omitempty"`
}

type BlastRadius struct {
	ResourceID string            `json:"resourceId"`
	TenantID   string            `json:"tenantId"`
	Direct     []BlastRadiusItem `json:"direct"`
	Transitive []BlastRadiusItem `json:"transitive"`
	Clusters   []string          `json:"clusters,omitempty"`
}

type ObserverEvent struct {
	ID        string            `json:"id"`
	TenantID  string            `json:"tenantId"`
	Type      string            `json:"type"`
	SubjectID string            `json:"subjectId"`
	Payload   map[string]string `json:"payload,omitempty"`
	CreatedAt time.Time         `json:"createdAt"`
	DedupKey  string            `json:"dedupKey"`
	Attempts  int               `json:"attempts"`
	Published bool              `json:"published"`
}

type ProviderAccount struct {
	ID         string            `json:"id"`
	Provider   string            `json:"provider"`
	Name       string            `json:"name,omitempty"`
	EndpointID string            `json:"endpointId,omitempty"`
	Attrs      map[string]string `json:"attrs,omitempty"`
}
