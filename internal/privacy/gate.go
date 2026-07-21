package privacy

import (
	"fmt"
	"regexp"
)

var (
	keyValueSecretRe = regexp.MustCompile(`(?i)(password|passwd|token|secret|apikey|api_key)\s*[:=]\s*([^\s,;]+)`)
	bearerRe         = regexp.MustCompile(`(?i)bearer\s+[a-z0-9\-\._~\+/]+=*`)
)

type Gate struct {
	mode string
}

func NewGate(mode string) (*Gate, error) {
	if mode == "" {
		return nil, fmt.Errorf("privacy mode is required")
	}
	return &Gate{mode: mode}, nil
}

func (g *Gate) Mode() string {
	return g.mode
}

func (g *Gate) Redact(text string) string {
	out := keyValueSecretRe.ReplaceAllString(text, "$1=[REDACTED]")
	out = bearerRe.ReplaceAllString(out, "Bearer [REDACTED]")
	return out
}

func (g *Gate) RejectIfSensitive(text string) error {
	if g.mode != "strict" {
		return nil
	}
	redacted := g.Redact(text)
	if redacted != text {
		return fmt.Errorf("privacy strict mode: sensitive value detected")
	}
	return nil
}
