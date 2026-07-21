package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type MetricsHandler struct {
	Store    *store.SQLiteStore
	TenantID string
}

func (h MetricsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	// /v1/resources/{id}/metrics | /capacity | /telemetry
	path := strings.TrimPrefix(r.URL.Path, "/v1/resources/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	resourceID := parts[0]
	action := parts[1]
	tenantID := r.URL.Query().Get("tenantId")
	if tenantID == "" {
		tenantID = h.TenantID
	}
	res, err := h.Store.GetResource(resourceID)
	if err != nil {
		http.Error(w, "resource not found", http.StatusNotFound)
		return
	}
	if res.TenantID != tenantID {
		http.Error(w, "cross-tenant access rejected", http.StatusForbidden)
		return
	}

	switch action {
	case "metrics":
		samples, err := h.Store.ListLatestMetricSamples(resourceID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defs, _ := h.Store.ListAllMetricDefinitions(resourceID)
		writeJSON(w, map[string]any{
			"resourceId":  resourceID,
			"definitions": defs,
			"samples":     samples,
			"queriedAt":   time.Now().UTC(),
		})
	case "capacity":
		limits, err := h.Store.ListCapacityLimits(resourceID, true)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, limits)
	case "telemetry":
		tel, err := h.Store.GetResourceTelemetry(resourceID)
		if err != nil {
			http.Error(w, "telemetry not found", http.StatusNotFound)
			return
		}
		writeJSON(w, tel)
	default:
		http.NotFound(w, r)
	}
}

type QuotasHandler struct {
	Store    *store.SQLiteStore
	TenantID string
}

func (h QuotasHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	tenantID := r.URL.Query().Get("tenantId")
	if tenantID == "" {
		tenantID = h.TenantID
	}
	list, err := h.Store.ListQuotas(tenantID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, list)
}
