package cluster

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/azure"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

type Engine struct {
	Store         *store.SQLiteStore
	Querier       azure.Querier
	TenantID      string
	ClusterID     string
	AKSResourceID string
}

type RunResult struct {
	Resources int
}

func (e *Engine) Run(ctx context.Context) (RunResult, error) {
	if e.Store == nil || e.Querier == nil {
		return RunResult{}, fmt.Errorf("store and querier are required")
	}
	if e.AKSResourceID == "" {
		return RunResult{}, nil
	}
	infra, err := e.Querier.ListClusterInfrastructure(ctx, e.AKSResourceID)
	if err != nil {
		return RunResult{}, err
	}
	now := time.Now().UTC()
	count := 0
	associate := func(resources []azure.Resource, relType string) error {
		for _, r := range resources {
			rid := model.ResourceID(e.TenantID, strings.ToLower(r.ID))
			if err := e.Store.UpsertCloudResource(model.CloudResource{
				ID: rid, TenantID: e.TenantID, Provider: "azure", ProviderID: r.ID,
				Type: r.Type, Name: r.Name, Active: true, FirstSeenAt: now, LastSeenAt: now,
			}, map[string]string{
				"subscriptionId": r.SubscriptionID,
				"resourceGroup":  r.ResourceGroup,
				"region":         r.Region,
			}, now); err != nil {
				return err
			}
			if err := e.Store.UpsertRelation(model.Relation{
				ID: model.RelationID(e.TenantID, relType, e.ClusterID, rid),
				TenantID: e.TenantID, SourceID: e.ClusterID, TargetID: rid, Type: relType,
				Active: true, FirstSeenAt: now, LastSeenAt: now,
			}); err != nil {
				return err
			}
			count++
		}
		return nil
	}

	if err := associate(infra.LoadBalancers, "CLUSTER_USES_LOAD_BALANCER"); err != nil {
		return RunResult{}, err
	}
	if err := associate(infra.PublicIPs, "CLUSTER_USES_PUBLIC_IP"); err != nil {
		return RunResult{}, err
	}
	if err := associate(infra.Subnets, "CLUSTER_USES_SUBNET"); err != nil {
		return RunResult{}, err
	}
	if err := associate(infra.NATGateways, "CLUSTER_USES_NAT_GATEWAY"); err != nil {
		return RunResult{}, err
	}
	if err := associate(infra.AppGateways, "CLUSTER_USES_APPLICATION_GATEWAY"); err != nil {
		return RunResult{}, err
	}

	// LB -> public IP links when both present in the inventory snapshot.
	for _, lb := range infra.LoadBalancers {
		lbID := model.ResourceID(e.TenantID, strings.ToLower(lb.ID))
		for _, pip := range infra.PublicIPs {
			pipID := model.ResourceID(e.TenantID, strings.ToLower(pip.ID))
			_ = e.Store.UpsertRelation(model.Relation{
				ID: model.RelationID(e.TenantID, "LOAD_BALANCER_USES_PUBLIC_IP", lbID, pipID),
				TenantID: e.TenantID, SourceID: lbID, TargetID: pipID, Type: "LOAD_BALANCER_USES_PUBLIC_IP",
				Active: true, FirstSeenAt: now, LastSeenAt: now,
			})
		}
	}
	for _, subnet := range infra.Subnets {
		subnetID := model.ResourceID(e.TenantID, strings.ToLower(subnet.ID))
		for _, nat := range infra.NATGateways {
			natID := model.ResourceID(e.TenantID, strings.ToLower(nat.ID))
			_ = e.Store.UpsertRelation(model.Relation{
				ID: model.RelationID(e.TenantID, "SUBNET_USES_NAT_GATEWAY", subnetID, natID),
				TenantID: e.TenantID, SourceID: subnetID, TargetID: natID, Type: "SUBNET_USES_NAT_GATEWAY",
				Active: true, FirstSeenAt: now, LastSeenAt: now,
			})
			_ = e.Store.UpsertRelation(model.Relation{
				ID: model.RelationID(e.TenantID, "CLUSTER_EGRESS_VIA_NAT_GATEWAY", e.ClusterID, natID),
				TenantID: e.TenantID, SourceID: e.ClusterID, TargetID: natID, Type: "CLUSTER_EGRESS_VIA_NAT_GATEWAY",
				Active: true, FirstSeenAt: now, LastSeenAt: now,
			})
		}
	}

	return RunResult{Resources: count}, nil
}
