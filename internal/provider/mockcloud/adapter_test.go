package mockcloud_test

import (
	"context"
	"errors"
	"testing"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/provider"
	"github.com/omnivya/external-metrics-exporter/internal/provider/mockcloud"
)

func TestMatch(t *testing.T) {
	a := mockcloud.New()
	cases := []struct {
		host string
		want bool
	}{
		{"api.mockcloud.test", true},
		{"MOCKCLOUD.TEST", true},
		{"api.stripe.com", false},
		{"", false},
	}
	for _, tc := range cases {
		ok, err := a.Match(context.Background(), model.Endpoint{Hostname: tc.host, Protocol: "https", Port: 443})
		if err != nil {
			t.Fatalf("host %q: %v", tc.host, err)
		}
		if ok != tc.want {
			t.Fatalf("host %q: got %v want %v", tc.host, ok, tc.want)
		}
	}
}

func TestDiscoverAndFetch(t *testing.T) {
	a := mockcloud.New()
	ep := model.Endpoint{Hostname: "db.mockcloud.test", Protocol: "https", Port: 443}
	acct, err := a.DiscoverAccount(context.Background(), ep)
	if err != nil || acct == nil {
		t.Fatalf("discover: %v %#v", err, acct)
	}
	if acct.Provider != "mockcloud" || acct.ID == "" {
		t.Fatalf("unexpected account: %#v", acct)
	}

	usage, err := a.FetchUsage(context.Background(), *acct)
	if err != nil {
		t.Fatal(err)
	}
	if len(usage) < 3 {
		t.Fatalf("expected demo usage metrics, got %d", len(usage))
	}

	limits, err := a.FetchLimits(context.Background(), *acct)
	if err != nil || len(limits) == 0 {
		t.Fatalf("limits: %v %#v", err, limits)
	}
	h, err := a.FetchHealth(context.Background(), *acct)
	if err != nil || h == nil || h.Status == "" {
		t.Fatalf("health: %v %#v", err, h)
	}
}

func TestErrorInjection(t *testing.T) {
	a := mockcloud.New()
	client, ok := a.Client.(*mockcloud.StaticClient)
	if !ok {
		t.Fatal("expected StaticClient")
	}
	acct, err := a.DiscoverAccount(context.Background(), model.Endpoint{Hostname: "x.mockcloud.test"})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		mode string
		want error
	}{
		{"temporary", mockcloud.ErrTemporary},
		{"ratelimit", mockcloud.ErrRateLimited},
	}
	for _, tc := range cases {
		client.SetFailMode(tc.mode)
		_, err := a.FetchUsage(context.Background(), *acct)
		if !errors.Is(err, tc.want) {
			t.Fatalf("mode %s: got %v want %v", tc.mode, err, tc.want)
		}
	}
	client.SetFailMode("")
	if _, err := a.FetchUsage(context.Background(), *acct); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryPrefersMockcloud(t *testing.T) {
	reg := provider.NewRegistry(mockcloud.New(), provider.NewGenericHTTPS())
	ep := model.Endpoint{Hostname: "pay.mockcloud.test", Protocol: "https", Port: 443}
	ad, ok := reg.Match(context.Background(), ep)
	if !ok || ad.Name() != "mockcloud" {
		t.Fatalf("got %#v ok=%v", ad, ok)
	}
}

func TestCapabilities(t *testing.T) {
	c := mockcloud.New().Capabilities()
	if !c.Match || !c.FetchUsage || !c.Quota {
		t.Fatalf("unexpected caps: %#v", c)
	}
}
