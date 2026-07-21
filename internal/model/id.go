package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

func WorkloadID(tenantID, clusterID, namespace, kind, name string) string {
	return hashID("wl", tenantID, clusterID, namespace, strings.ToLower(kind), name)
}

func PodID(tenantID, clusterID, namespace, name string) string {
	return hashID("pod", tenantID, clusterID, namespace, name)
}

func EndpointID(tenantID, hostname string, port int, protocol string) string {
	host, port, protocol := CanonicalizeEndpoint(hostname, port, protocol)
	return hashID("ep", tenantID, host, fmt.Sprintf("%d", port), protocol)
}

func EndpointIDFromIP(tenantID, ip string, port int, protocol string) string {
	_, port, protocol = CanonicalizeEndpoint("", port, protocol)
	return hashID("ep", tenantID, "ip", ip, fmt.Sprintf("%d", port), protocol)
}

// CanonicalizeEndpoint collapses equivalent host/port/protocol forms so declared
// (https:443), DNS (port unknown), and runtime flows (tcp:443) share one identity.
func CanonicalizeEndpoint(hostname string, port int, protocol string) (string, int, string) {
	host := strings.ToLower(strings.TrimSpace(hostname))
	proto := strings.ToLower(strings.TrimSpace(protocol))
	switch proto {
	case "tls", "ssl":
		proto = "https"
	case "postgresql":
		proto = "postgres"
	case "mariadb":
		proto = "mysql"
	case "mssql":
		proto = "sqlserver"
	case "mongodb+srv":
		proto = "mongodb"
	case "rediss":
		proto = "redis"
	}

	if port <= 0 {
		switch proto {
		case "http":
			return host, 80, "http"
		case "postgres":
			return host, 5432, "postgres"
		case "mysql":
			return host, 3306, "mysql"
		case "mongodb":
			return host, 27017, "mongodb"
		case "sqlserver":
			return host, 1433, "sqlserver"
		case "redis":
			return host, 6379, "redis"
		case "amqp":
			return host, 5672, "amqp"
		case "amqps":
			return host, 5671, "amqps"
		case "https", "tcp", "":
			// Hostname known but port unknown (DNS): default to https/443 so it
			// merges with declared HTTPS endpoints.
			return host, 443, "https"
		default:
			return host, 0, proto
		}
	}

	if port == 443 && (proto == "" || proto == "tcp" || proto == "https") {
		return host, 443, "https"
	}
	if port == 80 && (proto == "" || proto == "tcp" || proto == "http") {
		return host, 80, "http"
	}
	// Well-known DB/broker ports: normalize protocol even when scheme was missing.
	switch port {
	case 5432:
		if proto == "" || proto == "tcp" || proto == "http" || proto == "https" {
			proto = "postgres"
		}
	case 3306:
		if proto == "" || proto == "tcp" || proto == "http" || proto == "https" {
			proto = "mysql"
		}
	case 27017:
		if proto == "" || proto == "tcp" || proto == "http" || proto == "https" {
			proto = "mongodb"
		}
	case 1433:
		if proto == "" || proto == "tcp" || proto == "http" || proto == "https" {
			proto = "sqlserver"
		}
	case 6379, 6380:
		if proto == "" || proto == "tcp" || proto == "http" || proto == "https" {
			proto = "redis"
		}
	case 5672:
		if proto == "" || proto == "tcp" {
			proto = "amqp"
		}
	case 5671:
		if proto == "" || proto == "tcp" {
			proto = "amqps"
		}
	}
	// Non-web ports: ignore http(s) scheme noise from connection strings.
	if port != 80 && port != 443 && (proto == "http" || proto == "https") {
		proto = "tcp"
	}
	if proto == "" {
		proto = "tcp"
	}
	return host, port, proto
}

func ResourceID(tenantID, providerID string) string {
	return hashID("res", tenantID, providerID)
}

func DependencyID(tenantID, sourceID, targetID string) string {
	return hashID("dep", tenantID, sourceID, targetID)
}

func EvidenceID(tenantID, evidenceType, subjectID, objectID, source string) string {
	return hashID("ev", tenantID, evidenceType, subjectID, objectID, source)
}

func RelationID(tenantID, relationType, sourceID, targetID string) string {
	return hashID("rel", tenantID, relationType, sourceID, targetID)
}

func MetricDefinitionID(tenantID, resourceID, metricName string) string {
	return hashID("mdef", tenantID, resourceID, metricName)
}

func MetricSampleID(tenantID, resourceID, metricName, aggregation string, ts time.Time) string {
	return hashID("msamp", tenantID, resourceID, metricName, aggregation, ts.UTC().Format(time.RFC3339Nano))
}

func CapacityLimitID(tenantID, resourceID, name, source string) string {
	return hashID("clim", tenantID, resourceID, name, source)
}

func QuotaID(tenantID, scope, name string) string {
	return hashID("quota", tenantID, scope, name)
}

func NormalizedSignalID(tenantID, resourceID, signal, workloadID string, labels map[string]string) string {
	parts := []string{tenantID, resourceID, signal, workloadID}
	if labels != nil {
		keys := make([]string, 0, len(labels))
		for k := range labels {
			keys = append(keys, k)
		}
		// deterministic label fingerprint
		for i := 0; i < len(keys); i++ {
			for j := i + 1; j < len(keys); j++ {
				if keys[j] < keys[i] {
					keys[i], keys[j] = keys[j], keys[i]
				}
			}
		}
		for _, k := range keys {
			parts = append(parts, k+"="+labels[k])
		}
	}
	return hashID("nsig", parts...)
}

func HealthStateID(tenantID, subjectID string) string {
	return hashID("health", tenantID, subjectID)
}

func EventID(tenantID, eventType, dedupKey string) string {
	return hashID("evt", tenantID, eventType, dedupKey)
}

// ShortResourceID returns the stable short id already used as the internal resource key.
func ShortResourceID(resourceID string) string {
	if resourceID == "" {
		return ""
	}
	if i := strings.LastIndex(resourceID, "-"); i > 0 && i+1 < len(resourceID) {
		return resourceID[i+1:]
	}
	if len(resourceID) > 16 {
		return resourceID[:16]
	}
	return resourceID
}

func hashID(prefix string, parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return prefix + "-" + hex.EncodeToString(h[:8])
}
