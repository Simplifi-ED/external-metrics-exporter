package privateendpoint

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/azure"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

const peConfidence = 0.70

type Engine struct {
	Store    *store.SQLiteStore
	Querier  azure.Querier
	TenantID string
}

type RunResult struct {
	Resolved   int
	Unresolved int
	Errors     int
}

func (e *Engine) Run(ctx context.Context) (RunResult, error) {
	if e.Store == nil || e.Querier == nil {
		return RunResult{}, fmt.Errorf("store and querier are required")
	}
	ips, err := e.Store.ListUnresolvedEndpointIPs(e.TenantID)
	if err != nil {
		return RunResult{}, err
	}
	now := time.Now().UTC()
	var out RunResult
	for _, ip := range ips {
		chain, err := e.Querier.ResolvePrivateIP(ctx, ip)
		if err != nil {
			out.Errors++
			_ = e.Store.RecordScopeError(e.TenantID, "azure-private-endpoint", ip, "resolve_error", err.Error(), now)
			continue
		}
		if chain == nil || chain.TargetResourceID == "" {
			out.Unresolved++
			continue
		}
		if err := e.persistChain(ip, *chain, now); err != nil {
			out.Errors++
			continue
		}
		out.Resolved++
	}
	return out, nil
}

func (e *Engine) ResolveIP(ctx context.Context, ip string) (*azure.PrivateEndpointChain, error) {
	return e.Querier.ResolvePrivateIP(ctx, ip)
}

func (e *Engine) persistChain(ip string, chain azure.PrivateEndpointChain, now time.Time) error {
	tenantID := e.TenantID
	nicID := model.ResourceID(tenantID, strings.ToLower(chain.NetworkInterfaceID))
	peID := model.ResourceID(tenantID, strings.ToLower(chain.PrivateEndpointID))
	targetID := model.ResourceID(tenantID, strings.ToLower(chain.TargetResourceID))

	if err := e.Store.UpsertCloudResource(model.CloudResource{
		ID: nicID, TenantID: tenantID, Provider: "azure", ProviderID: chain.NetworkInterfaceID,
		Type: "Microsoft.Network/networkInterfaces", Name: lastSegment(chain.NetworkInterfaceID),
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, map[string]string{"ipAddress": ip}, now); err != nil {
		return err
	}
	if err := e.Store.UpsertCloudResource(model.CloudResource{
		ID: peID, TenantID: tenantID, Provider: "azure", ProviderID: chain.PrivateEndpointID,
		Type: "Microsoft.Network/privateEndpoints", Name: lastSegment(chain.PrivateEndpointID),
		Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, nil, now); err != nil {
		return err
	}
	targetType := chain.TargetResourceType
	if targetType == "" {
		targetType = "Microsoft.Resources/resource"
	}
	targetName := chain.TargetResourceName
	if targetName == "" {
		targetName = lastSegment(chain.TargetResourceID)
	}
	if err := e.Store.UpsertCloudResource(model.CloudResource{
		ID: targetID, TenantID: tenantID, Provider: "azure", ProviderID: chain.TargetResourceID,
		Type: targetType, Name: targetName, Active: true, FirstSeenAt: now, LastSeenAt: now,
	}, map[string]string{"subresource": chain.TargetSubresource}, now); err != nil {
		return err
	}

	ipNodeID := "ip-" + strings.ReplaceAll(ip, ":", "-")
	rels := []model.Relation{
		{ID: model.RelationID(tenantID, "IP_BELONGS_TO_NETWORK_INTERFACE", ipNodeID, nicID), TenantID: tenantID, SourceID: ipNodeID, TargetID: nicID, Type: "IP_BELONGS_TO_NETWORK_INTERFACE"},
		{ID: model.RelationID(tenantID, "BELONGS_TO_PRIVATE_ENDPOINT", nicID, peID), TenantID: tenantID, SourceID: nicID, TargetID: peID, Type: "BELONGS_TO_PRIVATE_ENDPOINT"},
		{ID: model.RelationID(tenantID, "PRIVATE_ENDPOINT_TARGETS_RESOURCE", peID, targetID), TenantID: tenantID, SourceID: peID, TargetID: targetID, Type: "PRIVATE_ENDPOINT_TARGETS_RESOURCE", Attributes: map[string]string{"subresource": chain.TargetSubresource}},
	}
	for _, rel := range rels {
		rel.Active = true
		rel.FirstSeenAt = now
		rel.LastSeenAt = now
		if err := e.Store.UpsertRelation(rel); err != nil {
			return err
		}
	}

	endpointIDs, err := e.Store.ListEndpointIDsByIP(tenantID, ip)
	if err != nil {
		return err
	}
	for _, eid := range endpointIDs {
		_ = e.Store.UpsertRelation(model.Relation{
			ID: model.RelationID(tenantID, "ENDPOINT_RESOLVES_TO_IP", eid, ipNodeID),
			TenantID: tenantID, SourceID: eid, TargetID: ipNodeID, Type: "ENDPOINT_RESOLVES_TO_IP",
			Active: true, FirstSeenAt: now, LastSeenAt: now,
		})
		workloads, err := e.Store.ListWorkloadIDsForEndpoint(eid)
		if err != nil {
			return err
		}
		for _, wid := range workloads {
			if err := e.linkWorkloadToResource(wid, eid, targetID, now, chain); err != nil {
				return err
			}
		}
	}
	return e.Store.MarkEndpointIPResolved(tenantID, ip, targetID, now)
}

func (e *Engine) linkWorkloadToResource(workloadID, endpointID, resourceID string, now time.Time, chain azure.PrivateEndpointChain) error {
	did := model.DependencyID(e.TenantID, workloadID, resourceID)
	if err := e.Store.UpsertDependency(model.Dependency{
		ID: did, TenantID: e.TenantID, SourceID: workloadID, TargetID: resourceID,
		SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusActive, Confidence: peConfidence, Active: true,
		FirstSeenAt: now, LastSeenAt: now,
	}); err != nil {
		return err
	}
	return e.Store.UpsertEvidence(model.Evidence{
		ID: model.EvidenceID(e.TenantID, model.EvidencePrivateEndpointResolved, workloadID, resourceID, "azure"),
		TenantID: e.TenantID, Type: model.EvidencePrivateEndpointResolved, Source: "azure",
		SubjectID: workloadID, ObjectID: resourceID,
		Attributes: map[string]string{
			"endpointId":   endpointID,
			"privateEndpointId": chain.PrivateEndpointID,
			"subresource":  chain.TargetSubresource,
			"ipAddress":    chain.IPAddress,
		},
		Confidence: peConfidence, Active: true, FirstSeenAt: now, LastSeenAt: now,
	})
}

func lastSegment(id string) string {
	parts := strings.Split(strings.Trim(id, "/"), "/")
	if len(parts) == 0 {
		return id
	}
	return parts[len(parts)-1]
}
