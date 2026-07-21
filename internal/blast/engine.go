package blast

import (
	"fmt"
	"sort"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type Engine struct {
	Store    *store.SQLiteStore
	TenantID string
}

func (e *Engine) ForResource(resourceID string) (model.BlastRadius, error) {
	out := model.BlastRadius{ResourceID: resourceID, TenantID: e.TenantID}
	if e.Store == nil {
		return out, fmt.Errorf("store is required")
	}
	res, err := e.Store.GetResource(resourceID)
	if err != nil {
		return out, err
	}
	if res.TenantID != e.TenantID {
		return out, fmt.Errorf("cross-tenant access rejected")
	}

	deps, err := e.Store.ListDependenciesTargeting(e.TenantID, resourceID)
	if err != nil {
		return out, err
	}

	clusterSet := map[string]struct{}{}
	seenDirect := map[string]struct{}{}

	for _, d := range deps {
		if d.Status == model.DepStatusRejected || !d.Active {
			continue
		}
		if d.SourceType != model.EntityWorkload {
			// Workload→workload edges handled in transitive pass.
			continue
		}
		wl, err := e.Store.GetWorkload(d.SourceID)
		if err != nil {
			continue
		}
		if wl.TenantID != e.TenantID {
			continue
		}
		item := model.BlastRadiusItem{
			WorkloadID: wl.ID, WorkloadName: wl.Name, Namespace: wl.Namespace, Kind: wl.Kind,
			ClusterID: wl.ClusterID, TenantID: wl.TenantID, Relation: "direct",
			Confidence: d.Confidence, Criticality: wl.Criticality, DependencyID: d.ID,
		}
		out.Direct = append(out.Direct, item)
		seenDirect[wl.ID] = struct{}{}
		clusterSet[wl.ClusterID] = struct{}{}

		// Transitive: workloads that depend on this workload.
		trans, err := e.Store.ListDependenciesTargeting(e.TenantID, wl.ID)
		if err != nil {
			continue
		}
		for _, td := range trans {
			if td.Status == model.DepStatusRejected || !td.Active {
				continue
			}
			if td.SourceType != model.EntityWorkload {
				continue
			}
			if _, ok := seenDirect[td.SourceID]; ok {
				continue
			}
			tw, err := e.Store.GetWorkload(td.SourceID)
			if err != nil || tw.TenantID != e.TenantID {
				continue
			}
			out.Transitive = append(out.Transitive, model.BlastRadiusItem{
				WorkloadID: tw.ID, WorkloadName: tw.Name, Namespace: tw.Namespace, Kind: tw.Kind,
				ClusterID: tw.ClusterID, TenantID: tw.TenantID, Relation: "transitive",
				Confidence: td.Confidence, Criticality: tw.Criticality, DependencyID: td.ID,
			})
			clusterSet[tw.ClusterID] = struct{}{}
		}
	}

	sort.SliceStable(out.Direct, func(i, j int) bool {
		if out.Direct[i].Criticality != out.Direct[j].Criticality {
			return out.Direct[i].Criticality > out.Direct[j].Criticality
		}
		return out.Direct[i].WorkloadName < out.Direct[j].WorkloadName
	})
	sort.SliceStable(out.Transitive, func(i, j int) bool {
		if out.Transitive[i].Criticality != out.Transitive[j].Criticality {
			return out.Transitive[i].Criticality > out.Transitive[j].Criticality
		}
		return out.Transitive[i].WorkloadName < out.Transitive[j].WorkloadName
	})
	for c := range clusterSet {
		if c != "" {
			out.Clusters = append(out.Clusters, c)
		}
	}
	sort.Strings(out.Clusters)
	return out, nil
}
