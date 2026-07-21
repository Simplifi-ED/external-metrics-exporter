package identity

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/azure"
	"github.com/omnivya/external-metrics-exporter/internal/engine"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

const (
	annotationClientID = "azure.workload.identity/client-id"
)

type Engine struct {
	Store      *store.SQLiteStore
	Querier    azure.Querier
	TenantID   string
	ClusterID  string
	Confidence *engine.ConfidenceEngine
}

type Result struct {
	Resolved   int
	Unresolved int
	Authorized int
	Errors     int
}

func (e *Engine) Run(ctx context.Context) (Result, error) {
	var res Result
	if e.Store == nil || e.Querier == nil {
		return res, fmt.Errorf("store and querier are required")
	}
	now := time.Now().UTC()
	identities, err := e.Store.ListWorkloadIdentities(e.TenantID)
	if err != nil {
		return res, err
	}
	for _, wi := range identities {
		if err := e.resolveOne(ctx, wi, now, &res); err != nil {
			res.Errors++
			continue
		}
	}
	return res, nil
}

func (e *Engine) resolveOne(ctx context.Context, wi model.WorkloadIdentity, now time.Time, res *Result) error {
	clientID := strings.TrimSpace(wi.ClientID)
	if clientID == "" {
		wi.Status = model.IdentityStatusUnresolved
		if wi.Attributes == nil {
			wi.Attributes = map[string]string{}
		}
		wi.Attributes["reason"] = "missing-client-id"
		wi.LastSeenAt = now
		_ = e.Store.UpsertWorkloadIdentity(wi)
		res.Unresolved++
		return nil
	}

	mi, err := e.Querier.ResolveManagedIdentityByClientID(ctx, clientID)
	if err != nil {
		return err
	}
	if mi == nil || mi.ID == "" {
		wi.Status = model.IdentityStatusUnresolved
		if wi.Attributes == nil {
			wi.Attributes = map[string]string{}
		}
		wi.Attributes["reason"] = "managed-identity-not-found"
		wi.LastSeenAt = now
		_ = e.Store.UpsertWorkloadIdentity(wi)
		res.Unresolved++
		return nil
	}

	fics, err := e.Querier.ListFederatedCredentials(ctx, mi.ID)
	if err != nil {
		return err
	}
	expectedSubject := fmt.Sprintf("system:serviceaccount:%s:%s", wi.Namespace, wi.ServiceAccount)
	matched := false
	for _, fic := range fics {
		if strings.EqualFold(strings.TrimSpace(fic.Subject), expectedSubject) {
			matched = true
			break
		}
	}
	if !matched && len(fics) > 0 {
		// FIC list present but no subject match — still associate MI if client-id matches,
		// but mark unresolved for incomplete federation.
		wi.ManagedIdentityID = mi.ID
		wi.PrincipalID = mi.PrincipalID
		wi.Status = model.IdentityStatusUnresolved
		if wi.Attributes == nil {
			wi.Attributes = map[string]string{}
		}
		wi.Attributes["reason"] = "federated-credential-subject-mismatch"
		wi.Attributes["expectedSubject"] = expectedSubject
		wi.LastSeenAt = now
		_ = e.Store.UpsertWorkloadIdentity(wi)
		res.Unresolved++
		return nil
	}
	if !matched && len(fics) == 0 {
		wi.ManagedIdentityID = mi.ID
		wi.PrincipalID = mi.PrincipalID
		wi.Status = model.IdentityStatusUnresolved
		if wi.Attributes == nil {
			wi.Attributes = map[string]string{}
		}
		wi.Attributes["reason"] = "federated-credential-missing"
		wi.LastSeenAt = now
		_ = e.Store.UpsertWorkloadIdentity(wi)
		res.Unresolved++
		return nil
	}

	wi.ManagedIdentityID = mi.ID
	wi.PrincipalID = mi.PrincipalID
	wi.Status = model.IdentityStatusResolved
	if wi.Attributes == nil {
		wi.Attributes = map[string]string{}
	}
	delete(wi.Attributes, "reason")
	wi.Attributes["managedIdentityName"] = mi.Name
	wi.LastSeenAt = now
	if err := e.Store.UpsertWorkloadIdentity(wi); err != nil {
		return err
	}
	res.Resolved++

	if mi.PrincipalID == "" {
		return nil
	}
	assignments, err := e.Querier.ListRoleAssignments(ctx, mi.PrincipalID)
	if err != nil {
		return err
	}
	for _, ra := range assignments {
		n, err := e.recordRoleAssignment(wi, ra, now)
		if err != nil {
			res.Errors++
			continue
		}
		res.Authorized += n
	}
	return nil
}

func (e *Engine) recordRoleAssignment(wi model.WorkloadIdentity, ra azure.RoleAssignment, now time.Time) (int, error) {
	targets, err := e.expandScope(ra.Scope)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, target := range targets {
		if target.TenantID != "" && target.TenantID != e.TenantID {
			continue // cross-tenant rejected
		}
		attrs := map[string]string{
			"roleName":         ra.RoleName,
			"roleDefinitionId": ra.RoleDefinitionID,
			"scope":            ra.Scope,
			"principalId":      ra.PrincipalID,
		}
		if err := e.linkAuthorized(wi.WorkloadID, target, now, attrs); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (e *Engine) expandScope(scope string) ([]model.CloudResource, error) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return nil, nil
	}
	lower := strings.ToLower(scope)
	// Exact resource scope.
	if strings.Contains(lower, "/providers/") {
		res, err := e.Store.GetResourceByProviderID(e.TenantID, scope)
		if err == nil {
			return []model.CloudResource{res}, nil
		}
		// Unknown resource — create a stub so authorization candidates still exist.
		rid := model.ResourceID(e.TenantID, scope)
		name := scope[strings.LastIndex(scope, "/")+1:]
		typ := resourceTypeFromID(scope)
		stub := model.CloudResource{
			ID: rid, TenantID: e.TenantID, Provider: "azure", ProviderID: scope,
			Type: typ, Name: name, Active: true, FirstSeenAt: time.Now().UTC(), LastSeenAt: time.Now().UTC(),
		}
		_ = e.Store.UpsertResource(stub)
		return []model.CloudResource{stub}, nil
	}

	active, err := e.Store.ListActiveResources(e.TenantID)
	if err != nil {
		return nil, err
	}
	var out []model.CloudResource
	for _, r := range active {
		pid := strings.ToLower(r.ProviderID)
		if strings.HasPrefix(pid, lower) || strings.HasPrefix(lower, pid) {
			out = append(out, r)
			continue
		}
		// Subscription / RG inheritance: scope is prefix of provider ID.
		if strings.HasPrefix(pid, lower+"/") {
			out = append(out, r)
		}
	}
	return out, nil
}

func (e *Engine) linkAuthorized(workloadID string, target model.CloudResource, now time.Time, attrs map[string]string) error {
	if target.TenantID != e.TenantID {
		return fmt.Errorf("cross-tenant relationship rejected")
	}
	weight := engine.WeightFor(model.EvidenceAuthorized)
	did := model.DependencyID(e.TenantID, workloadID, target.ID)
	dep := model.Dependency{
		ID: did, TenantID: e.TenantID, SourceID: workloadID, TargetID: target.ID,
		SourceType: model.EntityWorkload, TargetType: model.EntityResource,
		Status: model.DepStatusCandidate, Confidence: weight, Active: true,
		FirstSeenAt: now, LastSeenAt: now,
	}
	if err := e.Store.UpsertDependency(dep); err != nil {
		return err
	}
	evid := model.EvidenceID(e.TenantID, model.EvidenceAuthorized, workloadID, target.ID, "azure-rbac")
	if err := e.Store.UpsertEvidence(model.Evidence{
		ID: evid, TenantID: e.TenantID, Type: model.EvidenceAuthorized, Source: "azure-rbac",
		SubjectID: workloadID, ObjectID: target.ID, Attributes: attrs,
		Confidence: weight, Active: true, FirstSeenAt: now, LastSeenAt: now,
	}); err != nil {
		return err
	}
	if e.Confidence != nil {
		_, err := e.Confidence.Apply(dep, now)
		return err
	}
	return nil
}

func resourceTypeFromID(id string) string {
	parts := strings.Split(strings.Trim(id, "/"), "/")
	for i, p := range parts {
		if strings.EqualFold(p, "providers") && i+2 < len(parts) {
			return parts[i+1] + "/" + parts[i+2]
		}
	}
	return "unknown"
}

// ClientIDFromAnnotations extracts the Workload Identity client id annotation.
func ClientIDFromAnnotations(annotations map[string]string) string {
	if annotations == nil {
		return ""
	}
	return strings.TrimSpace(annotations[annotationClientID])
}
