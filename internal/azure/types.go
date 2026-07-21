package azure

import (
	"context"
	"time"
)

// SupportedResourceTypes is the initial allowlist from the product spec.
var SupportedResourceTypes = []string{
	"microsoft.storage/storageaccounts",
	"microsoft.network/loadbalancers",
	"microsoft.network/publicipaddresses",
	"microsoft.network/privateendpoints",
	"microsoft.network/privatednszones",
	"microsoft.network/virtualnetworks",
	"microsoft.network/natgateways",
	"microsoft.network/applicationgateways",
	"microsoft.network/networkinterfaces",
	"microsoft.keyvault/vaults",
	"microsoft.dbforpostgresql/flexibleservers",
	"microsoft.sql/servers",
	"microsoft.sql/managedinstances",
	"microsoft.cache/redis",
	"microsoft.servicebus/namespaces",
	"microsoft.eventhub/namespaces",
	"microsoft.documentdb/databaseaccounts",
	"microsoft.managedidentity/userassignedidentities",
	"microsoft.containerservice/managedclusters",
	"microsoft.operationalinsights/workspaces",
	"microsoft.containerregistry/registries",
}

type ScopeError struct {
	Scope   string `json:"scope"`
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
}

type Resource struct {
	ID             string            `json:"id"`
	Type           string            `json:"type"`
	Name           string            `json:"name"`
	SubscriptionID string            `json:"subscriptionId"`
	ResourceGroup  string            `json:"resourceGroup"`
	Region         string            `json:"region"`
	SKU            map[string]string `json:"sku,omitempty"`
	Tags           map[string]string `json:"tags,omitempty"`
}

type PrivateEndpointChain struct {
	IPAddress          string `json:"ipAddress"`
	NetworkInterfaceID string `json:"networkInterfaceId"`
	PrivateEndpointID  string `json:"privateEndpointId"`
	TargetResourceID   string `json:"targetResourceId"`
	TargetSubresource  string `json:"targetSubresource,omitempty"`
	TargetResourceType string `json:"targetResourceType,omitempty"`
	TargetResourceName string `json:"targetResourceName,omitempty"`
}

type ClusterInfra struct {
	ClusterResourceID string     `json:"clusterResourceId"`
	LoadBalancers     []Resource `json:"loadBalancers,omitempty"`
	PublicIPs         []Resource `json:"publicIps,omitempty"`
	Subnets           []Resource `json:"subnets,omitempty"`
	NATGateways       []Resource `json:"natGateways,omitempty"`
	AppGateways       []Resource `json:"appGateways,omitempty"`
}

type ManagedIdentity struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	ClientID       string `json:"clientId"`
	PrincipalID    string `json:"principalId"`
	SubscriptionID string `json:"subscriptionId,omitempty"`
	ResourceGroup  string `json:"resourceGroup,omitempty"`
}

type FederatedCredential struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Issuer           string `json:"issuer"`
	Subject          string `json:"subject"`
	Audience         string `json:"audience,omitempty"`
	ParentIdentityID string `json:"parentIdentityId"`
}

type RoleAssignment struct {
	ID               string `json:"id"`
	PrincipalID      string `json:"principalId"`
	RoleDefinitionID string `json:"roleDefinitionId"`
	RoleName         string `json:"roleName,omitempty"`
	Scope            string `json:"scope"`
}

// Querier is the read-only Azure access surface used by discovery.
// Implementations must not perform write operations.
type Querier interface {
	ListResources(ctx context.Context, subscriptions []string, resourceTypes []string) ([]Resource, []ScopeError, error)
	ResolvePrivateIP(ctx context.Context, ip string) (*PrivateEndpointChain, error)
	ListClusterInfrastructure(ctx context.Context, aksResourceID string) (*ClusterInfra, error)
	ResolveManagedIdentityByClientID(ctx context.Context, clientID string) (*ManagedIdentity, error)
	ListFederatedCredentials(ctx context.Context, managedIdentityID string) ([]FederatedCredential, error)
	ListRoleAssignments(ctx context.Context, principalID string) ([]RoleAssignment, error)
	AuthMode() string
}

type InventoryResult struct {
	Resources   []Resource   `json:"resources"`
	ScopeErrors []ScopeError `json:"scopeErrors,omitempty"`
	CompletedAt time.Time    `json:"completedAt"`
}
