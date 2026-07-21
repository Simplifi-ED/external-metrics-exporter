package k8s

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/omnivya/external-metrics-exporter/internal/privacy"
)

var (
	hostnameRe = regexp.MustCompile(`(?i)\b([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+)\b`)
	numericLabelRe = regexp.MustCompile(`^\d+$`)
	azureHosts = []string{
		".blob.core.windows.net",
		".file.core.windows.net",
		".queue.core.windows.net",
		".table.core.windows.net",
		".postgres.database.azure.com",
		".database.windows.net",
		".database.azure.com",
		".redis.cache.windows.net",
		".servicebus.windows.net",
		".vault.azure.net",
		".azurecr.io",
		".documents.azure.com",
	}
	fileSuffixes = map[string]struct{}{
		"db": {}, "yaml": {}, "yml": {}, "json": {}, "toml": {}, "md": {},
		"txt": {}, "log": {}, "conf": {}, "cfg": {}, "ini": {}, "go": {},
		"py": {}, "js": {}, "ts": {}, "sql": {}, "pem": {}, "crt": {},
		"key": {}, "lock": {}, "sum": {}, "mod": {}, "wasm": {},
	}
)

type HostCandidate struct {
	Hostname string
	Port     int
	Protocol string
	Source   string
	Provider string // optional classification hint
	Kind     string // postgresql, mysql, mongodb, ...
}

func ExtractHostnames(text, source string) []HostCandidate {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	var out []HostCandidate
	seen := map[string]struct{}{}

	add := func(c HostCandidate) {
		key := strings.ToLower(c.Hostname) + "|" + strings.ToLower(c.Protocol) + "|" + itoa(c.Port)
		if c.Protocol == "" && c.Port == 0 {
			key = strings.ToLower(c.Hostname)
		}
		if _, ok := seen[key]; ok {
			return
		}
		if !isExternalHost(c.Hostname) {
			return
		}
		seen[key] = struct{}{}
		if c.Provider == "" || c.Kind == "" {
			p, k := ClassifyEndpoint(c.Hostname, c.Protocol, c.Port)
			if c.Provider == "" {
				c.Provider = p
			}
			if c.Kind == "" {
				c.Kind = k
			}
		}
		out = append(out, c)
	}

	// Prefer structured parse when the value itself is a connection string
	// (not a multi-line document that merely contains one).
	if looksLikeConnectionValue(text) {
		if c, err := privacy.ParseConnectionString(text); err == nil {
			add(HostCandidate{
				Hostname: c.Hostname,
				Port:     c.Port,
				Protocol: c.Protocol,
				Source:   source,
				Kind:     c.Kind,
				Provider: c.Kind,
			})
			return out
		}
	}

	if strings.Contains(text, "://") {
		if ep, err := privacy.ExtractEndpoint(text); err == nil {
			add(HostCandidate{
				Hostname: ep.Hostname,
				Port:     ep.Port,
				Protocol: ep.Protocol,
				Source:   source,
			})
		}
	}

	for _, match := range hostnameRe.FindAllString(text, -1) {
		host := strings.ToLower(strings.TrimSuffix(match, "."))
		add(HostCandidate{Hostname: host, Source: source})
	}
	return out
}

func looksLikeConnectionValue(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" || strings.Contains(t, "\n") {
		return false
	}
	lower := strings.ToLower(t)
	if strings.Contains(t, "://") || strings.HasPrefix(lower, "jdbc:") {
		return true
	}
	return strings.Contains(lower, "server=") || strings.Contains(lower, "data source=")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func isExternalHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || strings.Contains(host, "/") {
		return false
	}
	if strings.HasSuffix(host, ".svc") || strings.HasSuffix(host, ".svc.cluster.local") {
		return false
	}
	if strings.HasSuffix(host, ".cluster.local") || strings.HasSuffix(host, ".local") {
		return false
	}
	for _, suffix := range azureHosts {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}

	parts := strings.Split(host, ".")
	if len(parts) < 2 {
		return false
	}

	// Reject floats / version-like / IP-like values: 0.80, 1.2.3, 10.0.0.1
	allNumeric := true
	for _, part := range parts {
		if part == "" || strings.HasPrefix(part, "-") || strings.HasSuffix(part, "-") {
			return false
		}
		if !numericLabelRe.MatchString(part) {
			allNumeric = false
		}
	}
	if allNumeric {
		return false
	}

	tld := parts[len(parts)-1]
	if _, bad := fileSuffixes[tld]; bad {
		return false
	}
	if numericLabelRe.MatchString(tld) {
		return false
	}
	if !hasLetter(tld) || len(tld) < 2 {
		return false
	}

	// Require at least one alphabetic character in a non-TLD label
	// (avoids "123.com" noise from opaque tokens while keeping "x.com").
	hasAlphaLabel := false
	for _, part := range parts[:len(parts)-1] {
		if hasLetter(part) {
			hasAlphaLabel = true
			break
		}
	}
	return hasAlphaLabel
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func EndpointProvider(hostname string) string {
	p, _ := ClassifyEndpoint(hostname, "", 0)
	return p
}
