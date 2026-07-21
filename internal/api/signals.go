package api

import (
	"net/http"

	"github.com/omnivya/external-metrics-exporter/internal/normalize"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type SignalsHandler struct {
	Store    *store.SQLiteStore
	TenantID string
}

func (h SignalsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	tenantID := r.URL.Query().Get("tenantId")
	if tenantID == "" {
		tenantID = h.TenantID
	}
	resourceID := r.URL.Query().Get("resourceId")
	exportableOnly := r.URL.Query().Get("exportable") == "true"

	list, err := h.Store.ListNormalizedSignals(tenantID, resourceID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if exportableOnly {
		list = normalize.ExportableSignals(list)
	}
	writeJSON(w, list)
}
