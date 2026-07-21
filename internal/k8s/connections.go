package k8s

import (
	"regexp"
	"strings"

	"github.com/omnivya/external-metrics-exporter/internal/privacy"
)

// ConnectionHint is inferred from an env / ConfigMap / Secret *key name*
// without reading any secret value.
type ConnectionHint struct {
	Kind     string // postgresql, mysql, mongodb, sqlserver, redis, amqp
	Protocol string // postgres, mysql, ...
	Port     int
	Role     string // url | host | credential | unknown
}

var (
	keySuffixHost = regexp.MustCompile(`(?i)(^|_)(HOST|HOSTNAME|SERVER|ADDR|ADDRESS)$`)
	keySuffixURL  = regexp.MustCompile(`(?i)(^|_)(URL|URI|CONNECTION(_STRING)?|DSN|CONNSTR)$`)
	keyCredential = regexp.MustCompile(`(?i)(PASSWORD|PASSWD|PWD|SECRET|TOKEN|API[_-]?KEY|PRIVATE[_-]?KEY)$`)
)

// InferConnectionFromKey classifies standard connection-related key names
// (DATABASE_URL, MONGO_URI, POSTGRES_HOST, SQLSERVER_CONNECTION_STRING, ...).
func InferConnectionFromKey(key string) ConnectionHint {
	k := strings.TrimSpace(key)
	if k == "" {
		return ConnectionHint{Role: "unknown"}
	}
	upper := strings.ToUpper(k)

	if keyCredential.MatchString(upper) {
		hint := hintFromTokens(upper)
		if hint.Kind == "" {
			hint = genericDBHint(upper)
		}
		hint.Role = "credential"
		return hint
	}

	role := "unknown"
	switch {
	case keySuffixURL.MatchString(upper):
		role = "url"
	case keySuffixHost.MatchString(upper):
		role = "host"
	}

	hint := hintFromTokens(upper)
	hint.Role = role
	if hint.Kind == "" && role != "unknown" {
		hint = mergeHint(hint, genericDBHint(upper))
	}
	return hint
}

func genericDBHint(upper string) ConnectionHint {
	if strings.Contains(upper, "DATABASE") || strings.Contains(upper, "DB_") || upper == "DB" || strings.HasPrefix(upper, "DB") {
		return ConnectionHint{Kind: "postgresql", Protocol: "postgres", Port: 5432}
	}
	return ConnectionHint{}
}

func mergeHint(base, extra ConnectionHint) ConnectionHint {
	if base.Kind == "" {
		base.Kind = extra.Kind
	}
	if base.Protocol == "" {
		base.Protocol = extra.Protocol
	}
	if base.Port == 0 {
		base.Port = extra.Port
	}
	return base
}

func hintFromTokens(upper string) ConnectionHint {
	switch {
	case containsAny(upper, "POSTGRES", "PGHOST", "PGPORT", "PGUSER", "PGDATABASE", "PGSQL"):
		return ConnectionHint{Kind: "postgresql", Protocol: "postgres", Port: 5432}
	case containsAny(upper, "MONGO"):
		return ConnectionHint{Kind: "mongodb", Protocol: "mongodb", Port: 27017}
	case containsAny(upper, "MYSQL", "MARIA"):
		return ConnectionHint{Kind: "mysql", Protocol: "mysql", Port: 3306}
	case containsAny(upper, "SQLSERVER", "MSSQL", "SQL_SERVER"):
		return ConnectionHint{Kind: "sqlserver", Protocol: "sqlserver", Port: 1433}
	case containsAny(upper, "REDIS"):
		return ConnectionHint{Kind: "redis", Protocol: "redis", Port: 6379}
	case containsAny(upper, "AMQP", "RABBIT", "BROKER_URL"):
		return ConnectionHint{Kind: "amqp", Protocol: "amqp", Port: 5672}
	default:
		return ConnectionHint{}
	}
}

func containsAny(s string, tokens ...string) bool {
	for _, t := range tokens {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}

// ClassifyEndpoint returns provider + kind for an endpoint (Azure-aware, then scheme/port).
func ClassifyEndpoint(hostname, protocol string, port int) (provider, kind string) {
	host := strings.ToLower(strings.TrimSpace(hostname))
	proto := strings.ToLower(strings.TrimSpace(protocol))

	if p, k := classifyAzureHost(host); p != "" {
		return p, k
	}

	if proto != "" {
		k := privacy.KindFromProtocol(proto)
		switch k {
		case "postgresql", "mysql", "mongodb", "sqlserver", "redis", "amqp":
			return k, k
		}
	}

	switch port {
	case 5432:
		return "postgresql", "postgresql"
	case 3306:
		return "mysql", "mysql"
	case 27017:
		return "mongodb", "mongodb"
	case 1433:
		return "sqlserver", "sqlserver"
	case 6379, 6380:
		return "redis", "redis"
	case 5672, 5671:
		return "amqp", "amqp"
	}

	if proto == "http" || proto == "https" || port == 80 || port == 443 {
		return "generic-https", "external"
	}
	if proto != "" && proto != "tcp" {
		return "generic-tcp", privacy.KindFromProtocol(proto)
	}
	return "generic-tcp", "external"
}

func classifyAzureHost(host string) (provider, kind string) {
	switch {
	case strings.Contains(host, ".blob.core.windows.net"),
		strings.Contains(host, ".file.core.windows.net"),
		strings.Contains(host, ".queue.core.windows.net"),
		strings.Contains(host, ".table.core.windows.net"):
		return "azure-storage", "azure-storage"
	case strings.Contains(host, ".postgres.database.azure.com"),
		strings.Contains(host, ".database.azure.com"):
		return "azure-postgresql", "postgresql"
	case strings.Contains(host, ".database.windows.net"):
		return "azure-sql", "sqlserver"
	case strings.Contains(host, ".redis.cache.windows.net"):
		return "azure-redis", "redis"
	case strings.Contains(host, ".vault.azure.net"):
		return "azure-keyvault", "external"
	case strings.Contains(host, ".documents.azure.com"):
		return "azure-cosmos", "mongodb"
	case strings.Contains(host, ".servicebus.windows.net"):
		return "azure-servicebus", "amqp"
	default:
		return "", ""
	}
}

// ApplyHint fills missing protocol/port/kind on a host candidate from a key-name hint.
func ApplyHint(c HostCandidate, hint ConnectionHint) HostCandidate {
	if hint.Kind == "" && hint.Protocol == "" {
		return c
	}
	if c.Protocol == "" && hint.Protocol != "" {
		c.Protocol = hint.Protocol
	}
	if c.Port == 0 && hint.Port > 0 {
		c.Port = hint.Port
	}
	if c.Kind == "" && hint.Kind != "" {
		c.Kind = hint.Kind
	}
	if c.Provider == "" && hint.Kind != "" {
		c.Provider = hint.Kind
	}
	return c
}
