package api

import (
	"net/http"
	"strings"

	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type ResourcesHandler struct {
	Store    *store.SQLiteStore
	TenantID string
}

func (h ResourcesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/resources"), "/")
	tenantID := r.URL.Query().Get("tenantId")
	if tenantID == "" {
		tenantID = h.TenantID
	}

	switch {
	case path == "":
		resources, err := h.Store.ListActiveResources(tenantID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, resources)
	case path == "scope-errors":
		errs, err := h.Store.ListScopeErrors(tenantID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, errs)
	default:
		resource, err := h.Store.GetResource(path)
		if err != nil {
			http.Error(w, "resource not found", http.StatusNotFound)
			return
		}
		if resource.TenantID != tenantID {
			http.Error(w, "cross-tenant access rejected", http.StatusForbidden)
			return
		}
		writeJSON(w, resource)
	}
}
