package profiles

import "strings"

// MetricMap maps a provider metric name to a normalized signal role.
type MetricMap struct {
	Metric     string
	Signal     string // traffic|errors|latency|availability|usage|throttled
	Preferred  bool   // preferred source when multiple match
	UnitScale  float64 // multiply raw value (e.g. ms -> s = 0.001)
}

// Profile defines RED/USE/Golden Signal mapping and cardinality rules for a resource type.
type Profile struct {
	Name               string
	ResourceTypes      []string
	ApprovedDimensions []string
	DeniedDimensions   []string
	Metrics            []MetricMap
	SupportsLatency    bool
	SupportsSaturation bool
}

var highCardDefaults = []string{
	"ClientIPAddress", "ClientIP", "ClientAddress",
	"RequestId", "RequestID", "request_id", "CorrelationId", "correlation_id",
	"TraceId", "SpanId", "UserAgent", "CallerIPAddress",
}

func All() []Profile {
	return []Profile{
		storage(),
		loadBalancer(),
		keyVault(),
		postgres(),
		sql(),
		redis(),
		serviceBus(),
		eventHubs(),
		cosmos(),
		natGateway(),
		appGateway(),
		genericHTTPS(),
		genericTCP(),
	}
}

func ForResourceType(resourceType string) Profile {
	rt := strings.ToLower(resourceType)
	for _, p := range All() {
		for _, t := range p.ResourceTypes {
			if strings.ToLower(t) == rt {
				return p
			}
		}
	}
	return genericHTTPS()
}

func (p Profile) IsDimensionApproved(name string) bool {
	if IsHighCardinalityDimension(name) {
		return false
	}
	for _, d := range p.DeniedDimensions {
		if strings.EqualFold(d, name) {
			return false
		}
	}
	if len(p.ApprovedDimensions) == 0 {
		return true
	}
	for _, d := range p.ApprovedDimensions {
		if strings.EqualFold(d, name) {
			return true
		}
	}
	return false
}

func IsHighCardinalityDimension(name string) bool {
	for _, d := range highCardDefaults {
		if strings.EqualFold(d, name) {
			return true
		}
	}
	lower := strings.ToLower(name)
	if strings.Contains(lower, "requestid") || strings.Contains(lower, "request_id") {
		return true
	}
	if strings.Contains(lower, "clientip") {
		return true
	}
	return false
}

func storage() Profile {
	return Profile{
		Name: "azure-storage",
		ResourceTypes: []string{"Microsoft.Storage/storageAccounts"},
		ApprovedDimensions: []string{"ApiName", "APIName", "ResponseType", "GeoType", "Authentication", "TransactionType"},
		SupportsLatency: true, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "Transactions", Signal: "traffic", Preferred: true},
			{Metric: "SuccessE2ELatency", Signal: "latency", Preferred: true, UnitScale: 0.001},
			{Metric: "SuccessServerLatency", Signal: "latency", UnitScale: 0.001},
			{Metric: "Availability", Signal: "availability", Preferred: true},
			{Metric: "UsedCapacity", Signal: "usage", Preferred: true},
		},
	}
}

func loadBalancer() Profile {
	return Profile{
		Name: "azure-load-balancer",
		ResourceTypes: []string{"Microsoft.Network/loadBalancers"},
		ApprovedDimensions: []string{"BackendIPAddress", "FrontendIPAddress", "ProtocolType", "Direction"},
		SupportsLatency: false, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "ByteCount", Signal: "traffic", Preferred: true},
			{Metric: "PacketCount", Signal: "traffic"},
			{Metric: "VipAvailability", Signal: "availability", Preferred: true},
			{Metric: "DipAvailability", Signal: "availability"},
			{Metric: "SnatConnectionCount", Signal: "usage", Preferred: true},
			{Metric: "AllocatedSnatPorts", Signal: "usage"},
			{Metric: "UsedSnatPorts", Signal: "usage"},
		},
	}
}

func keyVault() Profile {
	return Profile{
		Name: "azure-key-vault",
		ResourceTypes: []string{"Microsoft.KeyVault/vaults"},
		ApprovedDimensions: []string{"ActivityType", "ActivityName", "StatusCode", "StatusCodeClass"},
		SupportsLatency: true, SupportsSaturation: false,
		Metrics: []MetricMap{
			{Metric: "ServiceApiHit", Signal: "traffic", Preferred: true},
			{Metric: "ServiceApiResult", Signal: "errors"},
			{Metric: "ServiceApiLatency", Signal: "latency", Preferred: true, UnitScale: 0.001},
		},
	}
}

func postgres() Profile {
	return Profile{
		Name: "azure-postgres",
		ResourceTypes: []string{"Microsoft.DBforPostgreSQL/flexibleServers", "Microsoft.DBforPostgreSQL/servers"},
		ApprovedDimensions: []string{"ServerName", "DatabaseName"},
		SupportsLatency: false, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "connections_succeeded", Signal: "traffic", Preferred: true},
			{Metric: "connections_failed", Signal: "errors", Preferred: true},
			{Metric: "cpu_percent", Signal: "usage", Preferred: true},
			{Metric: "memory_percent", Signal: "usage"},
			{Metric: "storage_percent", Signal: "usage"},
			{Metric: "active_connections", Signal: "usage"},
		},
	}
}

func sql() Profile {
	return Profile{
		Name: "azure-sql",
		ResourceTypes: []string{"Microsoft.Sql/servers", "Microsoft.Sql/managedInstances"},
		ApprovedDimensions: []string{"DatabaseResourceId", "ResourceId"},
		SupportsLatency: false, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "connection_successful", Signal: "traffic", Preferred: true},
			{Metric: "connection_failed", Signal: "errors", Preferred: true},
			{Metric: "cpu_percent", Signal: "usage", Preferred: true},
			{Metric: "storage_percent", Signal: "usage"},
			{Metric: "deadlock", Signal: "errors"},
		},
	}
}

func redis() Profile {
	return Profile{
		Name: "azure-redis",
		ResourceTypes: []string{"Microsoft.Cache/Redis", "Microsoft.Cache/redis"},
		ApprovedDimensions: []string{"ShardId", "Port"},
		SupportsLatency: true, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "totalcommandsprocessed", Signal: "traffic", Preferred: true},
			{Metric: "errors", Signal: "errors", Preferred: true},
			{Metric: "cacheLatency", Signal: "latency", Preferred: true, UnitScale: 0.001},
			{Metric: "connectedclients", Signal: "usage", Preferred: true},
			{Metric: "usedmemorypercentage", Signal: "usage"},
			{Metric: "serverLoad", Signal: "usage"},
		},
	}
}

func serviceBus() Profile {
	return Profile{
		Name: "azure-servicebus",
		ResourceTypes: []string{"Microsoft.ServiceBus/namespaces"},
		ApprovedDimensions: []string{"EntityName", "OperationResult"},
		SupportsLatency: false, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "IncomingMessages", Signal: "traffic", Preferred: true},
			{Metric: "OutgoingMessages", Signal: "traffic"},
			{Metric: "ServerErrors", Signal: "errors", Preferred: true},
			{Metric: "UserErrors", Signal: "errors"},
			{Metric: "ThrottledRequests", Signal: "throttled", Preferred: true},
			{Metric: "ActiveConnections", Signal: "usage"},
		},
	}
}

func eventHubs() Profile {
	return Profile{
		Name: "azure-eventhubs",
		ResourceTypes: []string{"Microsoft.EventHub/namespaces"},
		ApprovedDimensions: []string{"EntityName", "OperationResult"},
		SupportsLatency: false, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "IncomingMessages", Signal: "traffic", Preferred: true},
			{Metric: "OutgoingMessages", Signal: "traffic"},
			{Metric: "ServerErrors", Signal: "errors", Preferred: true},
			{Metric: "UserErrors", Signal: "errors"},
			{Metric: "ThrottledRequests", Signal: "throttled", Preferred: true},
		},
	}
}

func cosmos() Profile {
	return Profile{
		Name: "azure-cosmos",
		ResourceTypes: []string{"Microsoft.DocumentDB/databaseAccounts"},
		ApprovedDimensions: []string{"DatabaseName", "CollectionName", "RegionName", "StatusCode"},
		SupportsLatency: true, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "TotalRequests", Signal: "traffic", Preferred: true},
			{Metric: "TotalRequestUnits", Signal: "traffic"},
			{Metric: "ServiceAvailability", Signal: "availability", Preferred: true},
			{Metric: "ServerSideLatency", Signal: "latency", Preferred: true, UnitScale: 0.001},
			{Metric: "NormalizedRUConsumption", Signal: "usage", Preferred: true},
		},
	}
}

func natGateway() Profile {
	return Profile{
		Name: "azure-nat-gateway",
		ResourceTypes: []string{"Microsoft.Network/natGateways"},
		ApprovedDimensions: []string{"Protocol", "Direction"},
		SupportsLatency: false, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "ByteCount", Signal: "traffic", Preferred: true},
			{Metric: "PacketCount", Signal: "traffic"},
			{Metric: "SNATConnectionCount", Signal: "usage", Preferred: true},
			{Metric: "TotalConnectionCount", Signal: "usage"},
		},
	}
}

func appGateway() Profile {
	return Profile{
		Name: "azure-app-gateway",
		ResourceTypes: []string{"Microsoft.Network/applicationGateways"},
		ApprovedDimensions: []string{"BackendServer", "BackendPool", "HttpStatusGroup", "Listener"},
		SupportsLatency: true, SupportsSaturation: true,
		Metrics: []MetricMap{
			{Metric: "TotalRequests", Signal: "traffic", Preferred: true},
			{Metric: "FailedRequests", Signal: "errors", Preferred: true},
			{Metric: "BackendResponseStatus", Signal: "errors"},
			{Metric: "ApplicationGatewayTotalTime", Signal: "latency", Preferred: true, UnitScale: 0.001},
			{Metric: "CurrentConnections", Signal: "usage"},
			{Metric: "Throughput", Signal: "usage"},
		},
	}
}

func genericHTTPS() Profile {
	return Profile{
		Name: "generic-https",
		ResourceTypes: []string{"generic/https"},
		ApprovedDimensions: []string{"OperationName", "ResponseType", "StatusCode"},
		SupportsLatency: true, SupportsSaturation: false,
		Metrics: []MetricMap{
			{Metric: "request_count", Signal: "traffic", Preferred: true},
			{Metric: "error_count", Signal: "errors", Preferred: true},
			{Metric: "duration_seconds", Signal: "latency", Preferred: true, UnitScale: 1},
			{Metric: "duration_ms", Signal: "latency", UnitScale: 0.001},
		},
	}
}

func genericTCP() Profile {
	return Profile{
		Name: "generic-tcp",
		ResourceTypes: []string{"generic/tcp"},
		ApprovedDimensions: []string{"Port", "Protocol"},
		SupportsLatency: false, SupportsSaturation: false,
		Metrics: []MetricMap{
			{Metric: "connection_count", Signal: "traffic", Preferred: true},
			{Metric: "connection_errors", Signal: "errors", Preferred: true},
		},
	}
}

// FindMetric returns the best matching MetricMap for a provider metric name.
func (p Profile) FindMetric(name string) (MetricMap, bool) {
	var match MetricMap
	found := false
	for _, m := range p.Metrics {
		if strings.EqualFold(m.Metric, name) {
			if !found || m.Preferred {
				match = m
				found = true
			}
		}
	}
	return match, found
}
