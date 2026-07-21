package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/config"
)

type HealthResponse struct {
	Status     string              `json:"status"`
	StartedAt  string              `json:"startedAt"`
	Now        string              `json:"now"`
	Privacy    string              `json:"privacy"`
	Discovery  config.DiscoveryConfig `json:"discovery"`
	Collection config.CollectionConfig `json:"collection"`
}

func HealthHandler(startedAt time.Time, cfg config.Config, dbReady func() bool) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		status := "ok"
		if !dbReady() {
			status = "degraded"
		}

		out := HealthResponse{
			Status:     status,
			StartedAt:  startedAt.UTC().Format(time.RFC3339),
			Now:        time.Now().UTC().Format(time.RFC3339),
			Privacy:    cfg.Privacy.Mode,
			Discovery:  cfg.Discovery,
			Collection: cfg.Collection,
		}

		w.Header().Set("Content-Type", "application/json")
		if status != "ok" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(out)
	}
}
