package privacy_test

import (
	"testing"

	"github.com/omnivya/external-metrics-exporter/internal/privacy"
)

func TestParseConnectionStrings(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw      string
		wantHost string
		wantPort int
		wantKind string
		wantProto string
	}{
		{"postgres://user:secret@pg.prod.example.com:5432/app", "pg.prod.example.com", 5432, "postgresql", "postgres"},
		{"postgresql://pg.prod.example.com/app", "pg.prod.example.com", 5432, "postgresql", "postgres"},
		{"mysql://db.prod.example.com:3306/shop", "db.prod.example.com", 3306, "mysql", "mysql"},
		{"mongodb://mongo.prod.example.com:27017/app", "mongo.prod.example.com", 27017, "mongodb", "mongodb"},
		{"mongodb+srv://cluster0.abc.mongodb.net/app", "cluster0.abc.mongodb.net", 27017, "mongodb", "mongodb"},
		{"redis://cache.prod.example.com:6379/0", "cache.prod.example.com", 6379, "redis", "redis"},
		{"amqp://guest:guest@rabbit.prod.example.com:5672/", "rabbit.prod.example.com", 5672, "amqp", "amqp"},
		{"jdbc:postgresql://pg.prod.example.com:5432/app", "pg.prod.example.com", 5432, "postgresql", "postgres"},
		{"Server=tcp:sql.prod.example.com,1433;Database=app;User ID=u;Password=p", "sql.prod.example.com", 1433, "sqlserver", "sqlserver"},
		{"Data Source=sql.prod.example.com;Initial Catalog=app;Password=x", "sql.prod.example.com", 1433, "sqlserver", "sqlserver"},
	}
	for _, tc := range cases {
		c, err := privacy.ParseConnectionString(tc.raw)
		if err != nil {
			t.Fatalf("%q: %v", tc.raw, err)
		}
		if c.Hostname != tc.wantHost || c.Port != tc.wantPort || c.Kind != tc.wantKind || c.Protocol != tc.wantProto {
			t.Fatalf("%q => %+v want host=%s port=%d kind=%s proto=%s", tc.raw, c, tc.wantHost, tc.wantPort, tc.wantKind, tc.wantProto)
		}
		// Credentials must never appear in structured fields.
		if c.Hostname == "user" || c.Hostname == "secret" || c.Hostname == "guest" {
			t.Fatalf("must not retain credentials as hostname: %+v", c)
		}
	}
}
