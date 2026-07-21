package azure

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/resourcegraph/armresourcegraph"
)

// LiveQuerier is a read-only Azure Resource Graph client using Workload Identity /
// DefaultAzureCredential (no client secret required).
type LiveQuerier struct {
	client *armresourcegraph.Client
}

func NewLiveQuerier(cred azcore.TokenCredential) (*LiveQuerier, error) {
	if cred == nil {
		var err error
		cred, err = azidentity.NewDefaultAzureCredential(nil)
		if err != nil {
			return nil, fmt.Errorf("azure credential: %w", err)
		}
	}
	client, err := armresourcegraph.NewClient(cred, nil)
	if err != nil {
		return nil, fmt.Errorf("resource graph client: %w", err)
	}
	return &LiveQuerier{client: client}, nil
}

func (q *LiveQuerier) AuthMode() string { return "workload-identity" }

func (q *LiveQuerier) ListResources(ctx context.Context, subscriptions []string, resourceTypes []string) ([]Resource, []ScopeError, error) {
	if len(subscriptions) == 0 {
		return nil, nil, nil
	}
	typeFilter := make([]string, 0, len(resourceTypes))
	for _, t := range resourceTypes {
		typeFilter = append(typeFilter, fmt.Sprintf("'%s'", strings.ToLower(t)))
	}
	query := fmt.Sprintf(`
Resources
| where type in~ (%s)
| project id, name, type, location, subscriptionId, resourceGroup, sku, tags
`, strings.Join(typeFilter, ","))

	var out []Resource
	var scopeErrs []ScopeError
	for _, sub := range subscriptions {
		rows, err := q.query(ctx, []string{sub}, query)
		if err != nil {
			scopeErrs = append(scopeErrs, ScopeError{Scope: sub, Message: err.Error(), Code: "inaccessible"})
			continue
		}
		for _, row := range rows {
			out = append(out, mapRowToResource(row))
		}
	}
	return out, scopeErrs, nil
}

func (q *LiveQuerier) ResolvePrivateIP(ctx context.Context, ip string) (*PrivateEndpointChain, error) {
	query := fmt.Sprintf(`
Resources
| where type =~ 'microsoft.network/privateendpoints'
| extend nicIds = properties.networkInterfaces
| mv-expand nicIds
| extend nicId = tostring(nicIds.id)
| join kind=inner (
    Resources
    | where type =~ 'microsoft.network/networkinterfaces'
    | extend ipConfigs = properties.ipConfigurations
    | mv-expand ipConfigs
    | extend privateIP = tostring(ipConfigs.properties.privateIPAddress)
    | where privateIP == '%s'
    | project nicId=id, privateIP
) on $left.nicId == $right.nicId
| extend conn = properties.privateLinkServiceConnections
| mv-expand conn
| project
    privateEndpointId=id,
    networkInterfaceId=nicId,
    ipAddress=privateIP,
    targetResourceId=tostring(conn.properties.privateLinkServiceId),
    targetSubresource=tostring(conn.properties.groupIds[0])
| take 1
`, ip)

	rows, err := q.query(ctx, nil, query)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	row := rows[0]
	chain := &PrivateEndpointChain{
		IPAddress:          strField(row, "ipAddress"),
		NetworkInterfaceID: strField(row, "networkInterfaceId"),
		PrivateEndpointID:  strField(row, "privateEndpointId"),
		TargetResourceID:   strField(row, "targetResourceId"),
		TargetSubresource:  strField(row, "targetSubresource"),
	}
	if chain.TargetResourceID != "" {
		parts := strings.Split(strings.Trim(chain.TargetResourceID, "/"), "/")
		if len(parts) >= 2 {
			chain.TargetResourceName = parts[len(parts)-1]
		}
		for i := 0; i < len(parts)-1; i++ {
			if strings.EqualFold(parts[i], "providers") && i+2 < len(parts) {
				chain.TargetResourceType = parts[i+1] + "/" + parts[i+2]
				break
			}
		}
	}
	return chain, nil
}

func (q *LiveQuerier) ListClusterInfrastructure(ctx context.Context, aksResourceID string) (*ClusterInfra, error) {
	aksResourceID = strings.ToLower(aksResourceID)
	query := fmt.Sprintf(`
Resources
| where id =~ '%s'
| project id, resourceGroup, subscriptionId, location
`, aksResourceID)
	rows, err := q.query(ctx, nil, query)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("aks cluster not found: %s", aksResourceID)
	}
	rg := strField(rows[0], "resourceGroup")
	sub := strField(rows[0], "subscriptionId")

	infra := &ClusterInfra{ClusterResourceID: aksResourceID}
	load := func(typeName string) ([]Resource, error) {
		qstr := fmt.Sprintf(`
Resources
| where subscriptionId =~ '%s' and resourceGroup =~ '%s' and type =~ '%s'
| project id, name, type, location, subscriptionId, resourceGroup, sku, tags
`, sub, rg, typeName)
		rrows, err := q.query(ctx, []string{sub}, qstr)
		if err != nil {
			return nil, err
		}
		out := make([]Resource, 0, len(rrows))
		for _, row := range rrows {
			out = append(out, mapRowToResource(row))
		}
		return out, nil
	}
	if infra.LoadBalancers, err = load("microsoft.network/loadbalancers"); err != nil {
		return nil, err
	}
	if infra.PublicIPs, err = load("microsoft.network/publicipaddresses"); err != nil {
		return nil, err
	}
	if infra.NATGateways, err = load("microsoft.network/natgateways"); err != nil {
		return nil, err
	}
	if infra.AppGateways, err = load("microsoft.network/applicationgateways"); err != nil {
		return nil, err
	}
	// Subnets live under VNets; project nested subnet ids when present in same RG.
	subnetQuery := fmt.Sprintf(`
Resources
| where subscriptionId =~ '%s' and resourceGroup =~ '%s' and type =~ 'microsoft.network/virtualnetworks'
| mv-expand subnet=properties.subnets
| project id=tostring(subnet.id), name=tostring(subnet.name), type='Microsoft.Network/virtualNetworks/subnets', location, subscriptionId, resourceGroup
`, sub, rg)
	srows, err := q.query(ctx, []string{sub}, subnetQuery)
	if err != nil {
		return nil, err
	}
	for _, row := range srows {
		infra.Subnets = append(infra.Subnets, mapRowToResource(row))
	}
	return infra, nil
}

func (q *LiveQuerier) ResolveManagedIdentityByClientID(ctx context.Context, clientID string) (*ManagedIdentity, error) {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return nil, nil
	}
	query := fmt.Sprintf(`
Resources
| where type =~ 'microsoft.managedidentity/userassignedidentities'
| where tostring(properties.clientId) =~ '%s'
| project id, name, type, location, subscriptionId, resourceGroup,
    clientId=tostring(properties.clientId),
    principalId=tostring(properties.principalId)
| take 1
`, clientID)
	rows, err := q.query(ctx, nil, query)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	row := rows[0]
	return &ManagedIdentity{
		ID:             strField(row, "id"),
		Name:           strField(row, "name"),
		ClientID:       strField(row, "clientId"),
		PrincipalID:    strField(row, "principalId"),
		SubscriptionID: strField(row, "subscriptionId"),
		ResourceGroup:  strField(row, "resourceGroup"),
	}, nil
}

func (q *LiveQuerier) ListFederatedCredentials(ctx context.Context, managedIdentityID string) ([]FederatedCredential, error) {
	managedIdentityID = strings.TrimSpace(managedIdentityID)
	if managedIdentityID == "" {
		return nil, nil
	}
	query := fmt.Sprintf(`
Resources
| where type =~ 'microsoft.managedidentity/userassignedidentities/federatedidentitycredentials'
| where id startswith '%s/'
| project id, name,
    issuer=tostring(properties.issuer),
    subject=tostring(properties.subject),
    audience=tostring(properties.audiences[0]),
    parentIdentityId='%s'
`, strings.ToLower(managedIdentityID), managedIdentityID)
	rows, err := q.query(ctx, nil, query)
	if err != nil {
		return nil, err
	}
	out := make([]FederatedCredential, 0, len(rows))
	for _, row := range rows {
		out = append(out, FederatedCredential{
			ID:               strField(row, "id"),
			Name:             strField(row, "name"),
			Issuer:           strField(row, "issuer"),
			Subject:          strField(row, "subject"),
			Audience:         strField(row, "audience"),
			ParentIdentityID: strField(row, "parentIdentityId"),
		})
	}
	return out, nil
}

func (q *LiveQuerier) ListRoleAssignments(ctx context.Context, principalID string) ([]RoleAssignment, error) {
	principalID = strings.TrimSpace(principalID)
	if principalID == "" {
		return nil, nil
	}
	query := fmt.Sprintf(`
AuthorizationResources
| where type =~ 'microsoft.authorization/roleassignments'
| where tostring(properties.principalId) =~ '%s'
| extend roleDefId = tolower(tostring(properties.roleDefinitionId))
| join kind=leftouter (
    AuthorizationResources
    | where type =~ 'microsoft.authorization/roledefinitions'
    | project roleDefId=tolower(id), roleName=tostring(properties.roleName)
) on roleDefId
| project id, principalId=tostring(properties.principalId),
    roleDefinitionId=tostring(properties.roleDefinitionId),
    roleName=coalesce(roleName, ''),
    scope=tostring(properties.scope)
`, principalID)
	rows, err := q.query(ctx, nil, query)
	if err != nil {
		return nil, err
	}
	out := make([]RoleAssignment, 0, len(rows))
	for _, row := range rows {
		out = append(out, RoleAssignment{
			ID:               strField(row, "id"),
			PrincipalID:      strField(row, "principalId"),
			RoleDefinitionID: strField(row, "roleDefinitionId"),
			RoleName:         strField(row, "roleName"),
			Scope:            strField(row, "scope"),
		})
	}
	return out, nil
}

func (q *LiveQuerier) query(ctx context.Context, subscriptions []string, query string) ([]map[string]any, error) {
	req := armresourcegraph.QueryRequest{
		Query: &query,
	}
	if len(subscriptions) > 0 {
		subs := make([]*string, len(subscriptions))
		for i := range subscriptions {
			subs[i] = &subscriptions[i]
		}
		req.Subscriptions = subs
	}
	resp, err := q.client.Resources(ctx, req, nil)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(resp.Data)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		// Resource Graph sometimes returns {columns,rows}; handle table shape.
		var table struct {
			Columns []struct {
				Name string `json:"name"`
			} `json:"columns"`
			Rows [][]any `json:"rows"`
		}
		if err2 := json.Unmarshal(raw, &table); err2 != nil {
			return nil, err
		}
		for _, row := range table.Rows {
			m := map[string]any{}
			for i, col := range table.Columns {
				if i < len(row) {
					m[col.Name] = row[i]
				}
			}
			rows = append(rows, m)
		}
	}
	return rows, nil
}

func mapRowToResource(row map[string]any) Resource {
	r := Resource{
		ID:             strField(row, "id"),
		Name:           strField(row, "name"),
		Type:           strField(row, "type"),
		Region:         strField(row, "location"),
		SubscriptionID: strField(row, "subscriptionId"),
		ResourceGroup:  strField(row, "resourceGroup"),
		SKU:            mapStringMap(row["sku"]),
		Tags:           mapStringMap(row["tags"]),
	}
	return r
}

func strField(row map[string]any, key string) string {
	v, ok := row[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

func mapStringMap(v any) map[string]string {
	out := map[string]string{}
	raw, err := json.Marshal(v)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}
