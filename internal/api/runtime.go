package api

import (
	"encoding/json"
	"net/http"

	"github.com/omnivya/external-metrics-exporter/internal/metrics"
	runtimeobs "github.com/omnivya/external-metrics-exporter/internal/runtime"
)

type RuntimeIngestHandler struct {
	Processor *runtimeobs.Processor
	Metrics   *metrics.Registry
}

func (h RuntimeIngestHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.Processor == nil {
		http.Error(w, "runtime processor unavailable", http.StatusServiceUnavailable)
		return
	}

	var req runtimeobs.IngestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json body", http.StatusBadRequest)
		return
	}

	result := h.Processor.Ingest(req)
	if h.Metrics != nil {
		h.Metrics.RuntimeEventsAccepted.Add(float64(result.Accepted))
		h.Metrics.RuntimeEventsUnresolved.Add(float64(result.Unresolved))
		h.Metrics.RuntimeEventsErrors.Add(float64(result.Errors))
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
