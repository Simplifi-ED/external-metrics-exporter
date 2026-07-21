package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type WorkloadsHandler struct {
	Store    *store.SQLiteStore
	TenantID string
}

func (h WorkloadsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1/workloads")
	path = strings.Trim(path, "/")

	if path == "" {
		tenantID := r.URL.Query().Get("tenantId")
		if tenantID == "" {
			tenantID = h.TenantID
		}
		activeOnly := r.URL.Query().Get("active") != "false"
		workloads, err := h.Store.ListWorkloads(tenantID, activeOnly)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, workloads)
		return
	}

	if strings.HasSuffix(path, "/dependencies") {
		id := strings.TrimSuffix(path, "/dependencies")
		deps, err := h.Store.ListWorkloadDependencies(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, deps)
		return
	}

	workload, err := h.Store.GetWorkload(path)
	if err != nil {
		http.Error(w, "workload not found", http.StatusNotFound)
		return
	}
	tenantID := r.URL.Query().Get("tenantId")
	if tenantID == "" {
		tenantID = h.TenantID
	}
	if workload.TenantID != tenantID {
		http.Error(w, "cross-tenant access rejected", http.StatusForbidden)
		return
	}
	writeJSON(w, workload)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
