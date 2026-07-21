package api

import (
	"net/http"
	"strings"

	"github.com/omnivya/external-metrics-exporter/internal/blast"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type QueryHandler struct {
	Store      *store.SQLiteStore
	TenantID   string
	Blast      *blast.Engine
}

func (h QueryHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	tenantID := r.URL.Query().Get("tenantId")
	if tenantID == "" {
		tenantID = h.TenantID
	}
	path := r.URL.Path

	switch {
	case path == "/v1/dependency-health" || strings.HasPrefix(path, "/v1/dependency-health/"):
		subjectID := strings.TrimPrefix(path, "/v1/dependency-health")
		subjectID = strings.Trim(subjectID, "/")
		h.serveHealth(w, tenantID, subjectID)
	case strings.HasPrefix(path, "/v1/blast-radius/"):
		h.serveBlast(w, tenantID, strings.Trim(strings.TrimPrefix(path, "/v1/blast-radius/"), "/"))
	case strings.HasPrefix(path, "/v1/resources/") && strings.HasSuffix(path, "/workloads"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/resources/"), "/workloads")
		id = strings.Trim(id, "/")
		h.serveReverseDeps(w, tenantID, id)
	default:
		http.NotFound(w, r)
	}
}

func (h QueryHandler) serveHealth(w http.ResponseWriter, tenantID, subjectID string) {
	if subjectID == "" {
		list, err := h.Store.ListHealthStates(tenantID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, list)
		return
	}
	state, err := h.Store.GetHealthState(tenantID, subjectID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if state.ID == "" && state.Status == "" {
		http.Error(w, "health not found", http.StatusNotFound)
		return
	}
	if state.TenantID != "" && state.TenantID != tenantID {
		http.Error(w, "cross-tenant access rejected", http.StatusForbidden)
		return
	}
	writeJSON(w, state)
}

func (h QueryHandler) serveBlast(w http.ResponseWriter, tenantID, resourceID string) {
	if h.Blast == nil {
		h.Blast = &blast.Engine{Store: h.Store, TenantID: tenantID}
	}
	eng := *h.Blast
	eng.TenantID = tenantID
	out, err := eng.ForResource(resourceID)
	if err != nil {
		if strings.Contains(err.Error(), "cross-tenant") {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	writeJSON(w, out)
}

func (h QueryHandler) serveReverseDeps(w http.ResponseWriter, tenantID, resourceID string) {
	res, err := h.Store.GetResource(resourceID)
	if err != nil {
		http.Error(w, "resource not found", http.StatusNotFound)
		return
	}
	if res.TenantID != tenantID {
		http.Error(w, "cross-tenant access rejected", http.StatusForbidden)
		return
	}
	deps, err := h.Store.ListDependenciesTargeting(tenantID, resourceID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	type item struct {
		Dependency any `json:"dependency"`
		Workload   any `json:"workload,omitempty"`
	}
	var out []item
	for _, d := range deps {
		it := item{Dependency: d}
		if d.SourceType == "workload" {
			if wl, err := h.Store.GetWorkload(d.SourceID); err == nil {
				it.Workload = wl
			}
		}
		out = append(out, it)
	}
	writeJSON(w, out)
}

type EventsHandler struct {
	Store    *store.SQLiteStore
	TenantID string
}

func (h EventsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	tenantID := r.URL.Query().Get("tenantId")
	if tenantID == "" {
		tenantID = h.TenantID
	}
	unpublished := r.URL.Query().Get("unpublished") == "true"
	list, err := h.Store.ListEvents(tenantID, unpublished)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, list)
}
