package probe_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/normalize"
	"github.com/omnivya/external-metrics-exporter/internal/probe"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func TestProbeHTTPSWritesREDSamples(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Limit", "100")
		w.Header().Set("X-RateLimit-Remaining", "90")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)

	st, err := store.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	eid := model.EndpointID("t1", host, port, "http")
	_ = st.UpsertEndpoint(model.Endpoint{
		ID: eid, TenantID: "t1", Hostname: host, Port: port, Protocol: "http",
		Provider: "external", Type: "generic-https", Active: true, FirstSeenAt: now, LastSeenAt: now,
	})

	eng := &probe.Engine{
		Store: st, TenantID: "t1", Timeout: 2 * time.Second, MaxConcurrent: 2,
		HTTPClient: srv.Client(),
		Now:        func() time.Time { return now },
	}
	res, err := eng.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Probed != 1 || res.OK != 1 || res.Samples != 1 {
		t.Fatalf("unexpected probe result: %+v", res)
	}
	samples, err := st.ListLatestMetricSamples(eid)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) < 3 {
		t.Fatalf("expected RED samples, got %d", len(samples))
	}
	quotas, err := st.ListQuotas("t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(quotas) != 1 || quotas[0].Limit != 100 {
		t.Fatalf("expected rate-limit quota from headers, got %+v", quotas)
	}

	norm := &normalize.Engine{
		Store: st, TenantID: "t1",
		Budget: normalize.Budget{MaxPerResource: 100, MaxGlobal: 1000},
		Now:    func() time.Time { return now },
	}
	nres, err := norm.Run()
	if err != nil {
		t.Fatal(err)
	}
	if nres.Signals == 0 {
		t.Fatal("expected normalized signals from probe samples")
	}
}
