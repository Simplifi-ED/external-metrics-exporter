package privacy

import "testing"

func TestRedact(t *testing.T) {
	t.Parallel()
	g, err := NewGate("strict")
	if err != nil {
		t.Fatalf("new gate: %v", err)
	}
	out := g.Redact("token=abc123 password=hello Bearer xyz")
	if out == "token=abc123 password=hello Bearer xyz" {
		t.Fatalf("expected redaction")
	}
}

func TestRejectIfSensitive(t *testing.T) {
	t.Parallel()
	g, _ := NewGate("strict")
	if err := g.RejectIfSensitive("password=hunter2"); err == nil {
		t.Fatalf("expected strict rejection")
	}
}

func TestExtractEndpoint(t *testing.T) {
	t.Parallel()
	ep, err := ExtractEndpoint("https://user:pass@storage-account.blob.core.windows.net:443/path")
	if err != nil {
		t.Fatalf("extract endpoint: %v", err)
	}
	if ep.Hostname != "storage-account.blob.core.windows.net" {
		t.Fatalf("unexpected hostname: %s", ep.Hostname)
	}
	if ep.Port != 443 {
		t.Fatalf("unexpected port: %d", ep.Port)
	}
	if ep.Protocol != "https" {
		t.Fatalf("unexpected protocol: %s", ep.Protocol)
	}
}
