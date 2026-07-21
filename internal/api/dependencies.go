package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/engine"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type DependenciesHandler struct {
	Store      *store.SQLiteStore
	TenantID   string
	Confidence *engine.ConfidenceEngine
}

type overrideRequest struct {
	Action   string `json:"action"`
	TenantID string `json:"tenantId,omitempty"`
}

func (h DependenciesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1/dependencies")
	path = strings.Trim(path, "/")

	if path == "" {
		tenantID := r.URL.Query().Get("tenantId")
		if tenantID == "" {
			tenantID = h.TenantID
		}
		activeOnly := r.URL.Query().Get("active") != "false"
		deps, err := h.Store.ListDependencies(tenantID, activeOnly)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, deps)
		return
	}

	if strings.HasSuffix(path, "/override") {
		id := strings.TrimSuffix(path, "/override")
		id = strings.Trim(id, "/")
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if h.Confidence == nil {
			http.Error(w, "confidence engine unavailable", http.StatusServiceUnavailable)
			return
		}
		var req overrideRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json body", http.StatusBadRequest)
			return
		}
		tenantID := req.TenantID
		if tenantID == "" {
			tenantID = h.TenantID
		}
		dep, err := h.Confidence.Override(tenantID, id, req.Action, time.Now().UTC())
		if err != nil {
			if strings.Contains(err.Error(), "cross-tenant") {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, dep)
		return
	}

	dep, err := h.Store.GetDependency(path)
	if err != nil {
		http.Error(w, "dependency not found", http.StatusNotFound)
		return
	}
	tenantID := r.URL.Query().Get("tenantId")
	if tenantID == "" {
		tenantID = h.TenantID
	}
	if dep.TenantID != tenantID {
		http.Error(w, "cross-tenant access rejected", http.StatusForbidden)
		return
	}
	writeJSON(w, dep)
}

type IdentitiesHandler struct {
	Store    *store.SQLiteStore
	TenantID string
}

func (h IdentitiesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	tenantID := r.URL.Query().Get("tenantId")
	if tenantID == "" {
		tenantID = h.TenantID
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1/identities")
	path = strings.Trim(path, "/")
	if path != "" {
		wi, err := h.Store.GetWorkloadIdentity(path)
		if err != nil {
			http.Error(w, "identity not found", http.StatusNotFound)
			return
		}
		if wi.TenantID != tenantID {
			http.Error(w, "cross-tenant access rejected", http.StatusForbidden)
			return
		}
		writeJSON(w, wi)
		return
	}
	list, err := h.Store.ListWorkloadIdentities(tenantID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, list)
}