package k8s_test

import (
	"testing"

	"github.com/omnivya/external-metrics-exporter/internal/k8s"
)

func TestInferConnectionFromKey(t *testing.T) {
	t.Parallel()
	cases := []struct {
		key      string
		wantKind string
		wantRole string
	}{
		{"DATABASE_URL", "postgresql", "url"},
		{"POSTGRES_URI", "postgresql", "url"},
		{"POSTGRES_HOST", "postgresql", "host"},
		{"MONGO_URI", "mongodb", "url"},
		{"MONGODB_CONNECTION_STRING", "mongodb", "url"},
		{"MYSQL_HOST", "mysql", "host"},
		{"SQLSERVER_CONNECTION_STRING", "sqlserver", "url"},
		{"REDIS_URL", "redis", "url"},
		{"RABBITMQ_URL", "amqp", "url"},
		{"DB_PASSWORD", "postgresql", "credential"},
		{"MONGO_PASSWORD", "mongodb", "credential"},
		{"VERSION", "", "unknown"},
	}
	for _, tc := range cases {
		h := k8s.InferConnectionFromKey(tc.key)
		if h.Kind != tc.wantKind || h.Role != tc.wantRole {
			t.Fatalf("%s => kind=%q role=%q want kind=%q role=%q", tc.key, h.Kind, h.Role, tc.wantKind, tc.wantRole)
		}
	}
}

func TestExtractStandardDBURLs(t *testing.T) {
	t.Parallel()
	cands := k8s.ExtractHostnames("postgres://u:p@pg.prod.example.com:5432/app", "env:DATABASE_URL")
	if len(cands) != 1 {
		t.Fatalf("got %#v", cands)
	}
	if cands[0].Hostname != "pg.prod.example.com" || cands[0].Port != 5432 || cands[0].Kind != "postgresql" {
		t.Fatalf("unexpected: %+v", cands[0])
	}
	cands = k8s.ExtractHostnames("Server=tcp:sql.prod.example.com,1433;Password=secret", "env:SQLSERVER_CONNECTION_STRING")
	if len(cands) != 1 || cands[0].Kind != "sqlserver" || cands[0].Hostname != "sql.prod.example.com" {
		t.Fatalf("ado.net: %+v", cands)
	}
}

func TestClassifyEndpointPorts(t *testing.T) {
	t.Parallel()
	p, k := k8s.ClassifyEndpoint("db.example.com", "", 5432)
	if p != "postgresql" || k != "postgresql" {
		t.Fatalf("got %s/%s", p, k)
	}
	p, k = k8s.ClassifyEndpoint("x.database.windows.net", "", 0)
	if p != "azure-sql" || k != "sqlserver" {
		t.Fatalf("azure sql: %s/%s", p, k)
	}
}
