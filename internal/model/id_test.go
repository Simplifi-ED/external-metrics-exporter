package model_test

import (
	"testing"

	"github.com/omnivya/external-metrics-exporter/internal/model"
)

func TestCanonicalizeEndpointMergesHTTPSForms(t *testing.T) {
	t.Parallel()
	cases := []struct {
		host              string
		port              int
		proto             string
		wantPort          int
		wantProto         string
		sameAsHTTPS443    bool
	}{
		{"api.stripe.com", 443, "https", 443, "https", true},
		{"api.stripe.com", 443, "tcp", 443, "https", true},
		{"api.stripe.com", 0, "", 443, "https", true},
		{"api.stripe.com", 0, "tcp", 443, "https", true},
		{"demo-pg.postgres.database.azure.com", 5432, "https", 5432, "postgres", false},
		{"demo-pg.postgres.database.azure.com", 5432, "tcp", 5432, "postgres", false},
		{"mongo.prod.example.com", 0, "mongodb", 27017, "mongodb", false},
		{"db.corp.example.com", 1433, "", 1433, "sqlserver", false},
	}
	base := model.EndpointID("t1", "api.stripe.com", 443, "https")
	for _, tc := range cases {
		h, p, proto := model.CanonicalizeEndpoint(tc.host, tc.port, tc.proto)
		if p != tc.wantPort || proto != tc.wantProto {
			t.Fatalf("%s:%d/%s => %d/%s want %d/%s", tc.host, tc.port, tc.proto, p, proto, tc.wantPort, tc.wantProto)
		}
		id := model.EndpointID("t1", h, p, proto)
		if tc.sameAsHTTPS443 && id != base {
			t.Fatalf("expected same id as https:443 for %s:%d/%s", tc.host, tc.port, tc.proto)
		}
		if !tc.sameAsHTTPS443 && tc.host == "demo-pg.postgres.database.azure.com" {
			other := model.EndpointID("t1", tc.host, 5432, "postgres")
			if id != other {
				t.Fatalf("pg https and tcp should merge as postgres: %s vs %s", id, other)
			}
		}
		_ = h
	}
}
