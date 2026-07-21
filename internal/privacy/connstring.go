package privacy

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Connection describes a network endpoint extracted from a connection string.
// Credentials (userinfo) are never retained.
type Connection struct {
	Protocol string // postgres, mysql, mongodb, sqlserver, redis, amqp, https, ...
	Hostname string
	Port     int
	Kind     string // postgresql, mysql, mongodb, sqlserver, redis, amqp, https, tcp
}

var (
	adoServerRe = regexp.MustCompile(`(?i)(?:Server|Data\s+Source|Address|Addr|Network\s+Address)\s*=\s*(?:tcp:)?([^;,]+)`)
	adoPortRe   = regexp.MustCompile(`(?i)(?:Port)\s*=\s*(\d+)`)
	hostPortRe  = regexp.MustCompile(`^([^,:]+)(?:,(\d+))?$`)
)

// Endpoint is the historical shape returned by ExtractEndpoint.
type Endpoint struct {
	Protocol string `json:"protocol"`
	Hostname string `json:"hostname"`
	Port     int    `json:"port"`
}

// ExtractEndpoint keeps the historical API: scheme://host[:port]/... only.
func ExtractEndpoint(connectionString string) (Endpoint, error) {
	c, err := ParseConnectionString(connectionString)
	if err != nil {
		return Endpoint{}, err
	}
	return Endpoint{Protocol: c.Protocol, Hostname: c.Hostname, Port: c.Port}, nil
}

// ParseConnectionString extracts host/port/protocol from common DB and broker URLs
// without retaining credentials. Supports URI schemes, jdbc:*, and ADO.NET-style
// key=value strings (SQL Server).
func ParseConnectionString(raw string) (Connection, error) {
	conn := strings.TrimSpace(raw)
	if conn == "" {
		return Connection{}, fmt.Errorf("empty connection string")
	}

	lower := strings.ToLower(conn)
	switch {
	case strings.HasPrefix(lower, "jdbc:"):
		return parseJDBC(conn[5:])
	case looksLikeADONet(conn):
		return parseADONet(conn)
	case strings.Contains(conn, "://"):
		return parseURI(conn)
	default:
		return Connection{}, fmt.Errorf("unrecognized connection string format")
	}
}

func parseURI(conn string) (Connection, error) {
	u, err := url.Parse(conn)
	if err != nil {
		return Connection{}, fmt.Errorf("parse connection string: %w", err)
	}
	host := u.Hostname()
	if host == "" {
		return Connection{}, fmt.Errorf("connection string hostname is required")
	}
	port := 0
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil {
			return Connection{}, fmt.Errorf("invalid port: %w", err)
		}
	}
	proto := strings.ToLower(u.Scheme)
	kind := KindFromProtocol(proto)
	if port == 0 {
		port = DefaultPort(proto)
	}
	return Connection{Protocol: normalizeProtocol(proto), Hostname: strings.ToLower(host), Port: port, Kind: kind}, nil
}

func parseJDBC(rest string) (Connection, error) {
	rest = strings.TrimSpace(rest)
	lower := strings.ToLower(rest)
	// jdbc:postgresql://host:5432/db
	// jdbc:mysql://host:3306/db
	// jdbc:sqlserver://host:1433;databaseName=db
	if strings.Contains(rest, "://") {
		return parseURI(rest)
	}
	// Rare: jdbc:postgresql:host:5432/db
	if strings.HasPrefix(lower, "postgresql:") || strings.HasPrefix(lower, "mysql:") {
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) == 2 {
			return parseURI(parts[0] + "://" + parts[1])
		}
	}
	return Connection{}, fmt.Errorf("unsupported jdbc connection string")
}

func looksLikeADONet(conn string) bool {
	lower := strings.ToLower(conn)
	return strings.Contains(lower, "server=") ||
		strings.Contains(lower, "data source=") ||
		(strings.Contains(lower, "initial catalog=") && strings.Contains(lower, "="))
}

func parseADONet(conn string) (Connection, error) {
	m := adoServerRe.FindStringSubmatch(conn)
	if m == nil {
		return Connection{}, fmt.Errorf("ado.net connection string missing Server/Data Source")
	}
	hostPart := strings.TrimSpace(m[1])
	host := hostPart
	port := 0
	if hm := hostPortRe.FindStringSubmatch(hostPart); hm != nil {
		host = hm[1]
		if hm[2] != "" {
			port, _ = strconv.Atoi(hm[2])
		}
	}
	if port == 0 {
		if pm := adoPortRe.FindStringSubmatch(conn); pm != nil {
			port, _ = strconv.Atoi(pm[1])
		}
	}
	if port == 0 {
		port = 1433
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return Connection{}, fmt.Errorf("ado.net hostname is required")
	}
	return Connection{Protocol: "sqlserver", Hostname: host, Port: port, Kind: "sqlserver"}, nil
}

func normalizeProtocol(proto string) string {
	switch strings.ToLower(proto) {
	case "postgresql":
		return "postgres"
	case "mariadb":
		return "mysql"
	case "mssql":
		return "sqlserver"
	case "mongodb+srv":
		return "mongodb"
	case "rediss":
		return "redis"
	default:
		return strings.ToLower(proto)
	}
}

// KindFromProtocol maps a URI scheme to a stable dependency kind label.
func KindFromProtocol(proto string) string {
	switch normalizeProtocol(proto) {
	case "postgres":
		return "postgresql"
	case "mysql":
		return "mysql"
	case "mongodb":
		return "mongodb"
	case "sqlserver":
		return "sqlserver"
	case "redis":
		return "redis"
	case "amqp", "amqps":
		return "amqp"
	case "http", "https":
		return "https"
	default:
		return "tcp"
	}
}

// DefaultPort returns the conventional port for a protocol, or 0 if unknown.
func DefaultPort(proto string) int {
	switch normalizeProtocol(proto) {
	case "postgres":
		return 5432
	case "mysql":
		return 3306
	case "mongodb":
		return 27017
	case "sqlserver":
		return 1433
	case "redis":
		return 6379
	case "amqp":
		return 5672
	case "amqps":
		return 5671
	case "http":
		return 80
	case "https":
		return 443
	default:
		return 0
	}
}
