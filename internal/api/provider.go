package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/provider"
)

type ProviderTelemetryHandler struct {
	Engine    *provider.Engine
	Normalize func() // optional: refresh normalized signals so Prometheus exports promptly
}

type passiveREDRequest struct {
	Hostname   string    `json:"hostname"`
	Requests   float64   `json:"requests"`
	Errors     float64   `json:"errors"`
	DurationS  float64   `json:"durationSeconds"`
	HasLatency bool      `json:"hasLatency"`
	ObservedAt time.Time `json:"observedAt"`
}

type rateLimitRequest struct {
	Hostname string            `json:"hostname"`
	Headers  map[string]string `json:"headers"`
}

func (h ProviderTelemetryHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Engine == nil {
		http.Error(w, "provider engine unavailable", http.StatusServiceUnavailable)
		return
	}
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/passive-red"):
		var req passiveREDRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json body", http.StatusBadRequest)
			return
		}
		if err := h.Engine.IngestPassiveRED(provider.PassiveRED{
			Hostname: req.Hostname, Requests: req.Requests, Errors: req.Errors,
			DurationS: req.DurationS, HasLatency: req.HasLatency, ObservedAt: req.ObservedAt,
		}); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if h.Normalize != nil {
			h.Normalize()
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"accepted"}`))
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/rate-limit"):
		var req rateLimitRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json body", http.StatusBadRequest)
			return
		}
		info := provider.ExtractRateLimitHeaders(req.Headers)
		if err := h.Engine.ApplyRateLimit(req.Hostname, info); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(info)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}
