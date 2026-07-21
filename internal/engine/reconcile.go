package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/k8s"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

const (
	declaredConfidence = 0.30
	storageConfidence  = 0.80
)

type Discoverer interface {
	ListWorkloads(ctx context.Context) ([]k8s.WorkloadRecord, error)
	ListPods(ctx context.Context) ([]k8s.PodRecord, error)
	k8s.ConfigMapGetter
	k8s.VolumeGetter
}

type Engine struct {
	Store       *store.SQLiteStore
	TenantID    string
	ClusterID   string
	ClusterName string
	Confidence  *ConfidenceEngine
}

func (e *Engine) Run(ctx context.Context, d Discoverer) error {
	if e.Store == nil {
		return fmt.Errorf("store is required")
	}
	now := time.Now().UTC()
	if err := e.Store.UpsertCluster(e.TenantID, e.ClusterID, e.ClusterName, now); err != nil {
		return fmt.Errorf("upsert cluster: %w", err)
	}

	records, err := d.ListWorkloads(ctx)
	if err != nil {
		return fmt.Errorf("list workloads: %w", err)
	}
	ownerIndex := k8s.BuildOwnerIndex(records)

	seenWorkloads := make([]string, 0)
	workloadByKey := map[string]k8s.WorkloadRecord{}
	for _, rec := range records {
		workloadByKey[k8s.WorkloadKey(rec.Namespace, rec.Kind, rec.Name)] = rec
		if !k8s.IsPrimaryWorkloadKind(rec.Kind) {
			continue
		}
		wid := model.WorkloadID(e.TenantID, e.ClusterID, rec.Namespace, rec.Kind, rec.Name)
		if err := e.Store.UpsertWorkload(model.Workload{
			ID:          wid,
			TenantID:    e.TenantID,
			ClusterID:   e.ClusterID,
			Namespace:   rec.Namespace,
			Name:        rec.Name,
			Kind:        rec.Kind,
			UID:         rec.UID,
			Active:      true,
			FirstSeenAt: now,
			LastSeenAt:  now,
		}); err != nil {
			return err
		}
		seenWorkloads = append(seenWorkloads, wid)

		analysis, err := k8s.AnalyzePodTemplate(rec.Template, rec.Namespace, d, d)
		if err != nil {
			return err
		}
		var saGetter k8s.ServiceAccountGetter
		if g, ok := d.(k8s.ServiceAccountGetter); ok {
			saGetter = g
		}
		if err := e.persistAnalysis(wid, rec.Namespace, now, analysis, saGetter); err != nil {
			return err
		}
	}

	pods, err := d.ListPods(ctx)
	if err != nil {
		return fmt.Errorf("list pods: %w", err)
	}
	for _, pod := range pods {
		owner, ok := k8s.ResolvePodWorkload(pod.Owner, ownerIndex)
		if !ok || !k8s.IsPrimaryWorkloadKind(owner.Kind) {
			continue
		}
		wid := model.WorkloadID(e.TenantID, e.ClusterID, pod.Namespace, owner.Kind, owner.Name)
		if err := e.Store.UpsertPod(model.Pod{
			ID:          model.PodID(e.TenantID, e.ClusterID, pod.Namespace, pod.Name),
			TenantID:    e.TenantID,
			ClusterID:   e.ClusterID,
			Namespace:   pod.Namespace,
			Name:        pod.Name,
			UID:         pod.UID,
			WorkloadID:  wid,
			Active:      true,
			FirstSeenAt: now,
			LastSeenAt:  now,
		}); err != nil {
			return err
		}
	}

	if err := e.Store.DeactivateMissingWorkloads(e.TenantID, e.ClusterID, seenWorkloads, now); err != nil {
		return fmt.Errorf("deactivate workloads: %w", err)
	}
	return nil
}

func (e *Engine) persistAnalysis(workloadID, namespace string, now time.Time, analysis k8s.TemplateAnalysis, saGetter k8s.ServiceAccountGetter) error {
	clientID := ""
	attrs := map[string]string{}
	if saGetter != nil && analysis.ServiceAccountName != "" {
		annotations, err := saGetter.GetServiceAccount(namespace, analysis.ServiceAccountName)
		if err != nil {
			attrs["reason"] = "serviceaccount-lookup-failed"
		} else {
			clientID = annotations["azure.workload.identity/client-id"]
		}
	} else if analysis.ServiceAccountName == "" {
		attrs["reason"] = "missing-service-account"
	}
	if err := e.Store.UpsertWorkloadIdentity(model.WorkloadIdentity{
		WorkloadID:     workloadID,
		TenantID:       e.TenantID,
		Namespace:      namespace,
		ServiceAccount: analysis.ServiceAccountName,
		ClientID:       clientID,
		Status:         model.IdentityStatusUnresolved,
		Attributes:     attrs,
		FirstSeenAt:    now,
		LastSeenAt:     now,
	}); err != nil {
		return err
	}

	for _, ref := range analysis.SecretRefs {
		if err := e.Store.UpsertSecretReference(model.SecretReference{
			TenantID:   e.TenantID,
			WorkloadID: workloadID,
			Namespace:  ref.Namespace,
			SecretName: ref.SecretName,
			KeyName:    ref.KeyName,
		}); err != nil {
			return err
		}
	}

	for _, host := range analysis.HostCandidates {
		if err := e.linkEndpointDependency(workloadID, now, host, model.EvidenceDeclared, declaredConfidence); err != nil {
			return err
		}
	}

	for _, mount := range analysis.StorageMounts {
		if mount.ProviderID == "" {
			continue
		}
		rid := model.ResourceID(e.TenantID, mount.ProviderID)
		if err := e.Store.UpsertResource(model.CloudResource{
			ID:          rid,
			TenantID:    e.TenantID,
			Provider:    "azure",
			ProviderID:  mount.ProviderID,
			Type:        mount.ResourceType,
			Name:        mount.ResourceName,
			Active:      true,
			FirstSeenAt: now,
			LastSeenAt:  now,
		}); err != nil {
			return err
		}
		if err := e.linkResourceDependency(workloadID, rid, now, model.EvidenceStorageMounted, storageConfidence, map[string]string{
			"driver":    mount.Driver,
			"claim":     mount.ClaimName,
			"volume":    mount.VolumeName,
			"namespace": namespace,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) linkEndpointDependency(workloadID string, now time.Time, host k8s.HostCandidate, evidenceType string, confidence float64) error {
	hostname, port, protocol := model.CanonicalizeEndpoint(host.Hostname, host.Port, host.Protocol)
	eid := model.EndpointID(e.TenantID, hostname, port, protocol)
	provider, kind := k8s.ClassifyEndpoint(hostname, protocol, port)
	// Soft hints from connection strings / key names — never override Azure (or other cloud) classification.
	if isGenericProvider(provider) {
		if host.Provider != "" && host.Provider != "https" && host.Provider != "tcp" {
			provider = host.Provider
		}
		if host.Kind != "" && host.Kind != "https" && host.Kind != "tcp" && host.Kind != "external" {
			kind = host.Kind
			if isGenericProvider(provider) {
				provider = host.Kind
			}
		}
	}
	if kind == "" || kind == "https" {
		kind = "external"
	}
	if provider == "" || provider == "https" {
		provider = "generic-https"
	}
	if err := e.Store.UpsertEndpoint(model.Endpoint{
		ID:          eid,
		TenantID:    e.TenantID,
		Hostname:    hostname,
		Port:        port,
		Protocol:    protocol,
		Provider:    provider,
		Type:        kind,
		Active:      true,
		FirstSeenAt: now,
		LastSeenAt:  now,
	}); err != nil {
		return err
	}
	attrs := map[string]string{"source": host.Source}
	if kind != "" && kind != "external" {
		attrs["connectionKind"] = kind
	}
	return e.linkDependency(workloadID, eid, model.EntityEndpoint, evidenceType, confidence, now, attrs)
}

func isGenericProvider(p string) bool {
	switch p {
	case "", "generic-https", "generic-tcp", "https", "tcp", "external":
		return true
	default:
		return false
	}
}

func (e *Engine) linkResourceDependency(workloadID, resourceID string, now time.Time, evidenceType string, confidence float64, attrs map[string]string) error {
	return e.linkDependency(workloadID, resourceID, model.EntityResource, evidenceType, confidence, now, attrs)
}

func (e *Engine) linkDependency(workloadID, targetID, targetType, evidenceType string, confidence float64, now time.Time, attrs map[string]string) error {
	did := model.DependencyID(e.TenantID, workloadID, targetID)
	dep := model.Dependency{
		ID:          did,
		TenantID:    e.TenantID,
		SourceID:    workloadID,
		TargetID:    targetID,
		SourceType:  model.EntityWorkload,
		TargetType:  targetType,
		Status:      model.DepStatusCandidate,
		Confidence:  confidence,
		Active:      true,
		FirstSeenAt: now,
		LastSeenAt:  now,
	}
	if err := e.Store.UpsertDependency(dep); err != nil {
		return err
	}
	evid := model.EvidenceID(e.TenantID, evidenceType, workloadID, targetID, "kubernetes")
	if err := e.Store.UpsertEvidence(model.Evidence{
		ID:          evid,
		TenantID:    e.TenantID,
		Type:        evidenceType,
		Source:      "kubernetes",
		SubjectID:   workloadID,
		ObjectID:    targetID,
		Attributes:  attrs,
		Confidence:  confidence,
		Active:      true,
		FirstSeenAt: now,
		LastSeenAt:  now,
	}); err != nil {
		return err
	}
	if e.Confidence != nil {
		_, err := e.Confidence.Apply(dep, now)
		return err
	}
	return nil
}
