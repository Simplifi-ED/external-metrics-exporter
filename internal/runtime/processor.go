package runtimeobs

import (
	"fmt"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/k8s"
	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

const (
	dnsConfidence     = 0.40
	networkConfidence = 0.60
)

type Processor struct {
	Store              *store.SQLiteStore
	TenantID           string
	ClusterID          string
	ActiveThreshold    float64
	DNSEvidenceTTL     time.Duration
	NetworkEvidenceTTL time.Duration
	Confidence         interface {
		Apply(dep model.Dependency, now time.Time) (model.Dependency, error)
	}
}

func (p *Processor) ProcessDNS(ev DNSEvent) (unresolved bool, err error) {
	if p.Store == nil {
		return false, fmt.Errorf("store is required")
	}
	tenantID := firstNonEmpty(ev.TenantID, p.TenantID)
	clusterID := firstNonEmpty(ev.ClusterID, p.ClusterID)
	now := ev.ObservedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}

	hostname := strings.ToLower(strings.TrimSpace(ev.Hostname))
	if hostname == "" || ev.Namespace == "" || ev.Pod == "" {
		return true, nil
	}
	if !isUsableHostname(hostname) {
		return true, nil
	}

	pod, err := p.Store.FindPod(clusterID, ev.Namespace, ev.Pod)
	if err != nil || pod.WorkloadID == "" {
		return true, nil
	}

	host, port, proto := model.CanonicalizeEndpoint(hostname, 0, "")
	provider, kind := k8s.ClassifyEndpoint(host, proto, port)
	eid := model.EndpointID(tenantID, host, port, proto)
	if err := p.Store.UpsertEndpoint(model.Endpoint{
		ID:          eid,
		TenantID:    tenantID,
		Hostname:    host,
		Port:        port,
		Protocol:    proto,
		Provider:    provider,
		Type:        kind,
		Active:      true,
		FirstSeenAt: now,
		LastSeenAt:  now,
	}); err != nil {
		return false, err
	}

	for _, ip := range ev.IPs {
		ip = strings.TrimSpace(ip)
		if ip == "" {
			continue
		}
		if err := p.Store.UpsertEndpointIP(eid, ip, now); err != nil {
			return false, err
		}
	}

	return false, p.linkRuntimeDependency(tenantID, pod.WorkloadID, eid, model.EvidenceDNSObserved, dnsConfidence, now, map[string]string{
		"hostname": host,
		"pod":      ev.Namespace + "/" + ev.Pod,
	})
}

func (p *Processor) ProcessFlow(ev FlowEvent) (unresolved bool, err error) {
	if p.Store == nil {
		return false, fmt.Errorf("store is required")
	}
	tenantID := firstNonEmpty(ev.TenantID, p.TenantID)
	clusterID := firstNonEmpty(ev.ClusterID, p.ClusterID)
	now := ev.ObservedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}

	dstIP := strings.TrimSpace(ev.DstIP)
	if dstIP == "" || ev.Namespace == "" || ev.Pod == "" {
		return true, nil
	}

	pod, err := p.Store.FindPod(clusterID, ev.Namespace, ev.Pod)
	if err != nil || pod.WorkloadID == "" {
		return true, nil
	}

	protocol := strings.ToLower(strings.TrimSpace(ev.Protocol))
	if protocol == "" {
		protocol = "tcp"
	}
	_, port, protocol := model.CanonicalizeEndpoint("", ev.DstPort, protocol)
	provider, kind := k8s.ClassifyEndpoint("", protocol, port)

	eid, err := p.Store.FindEndpointIDByIP(tenantID, dstIP)
	if err != nil || eid == "" {
		eid = model.EndpointIDFromIP(tenantID, dstIP, port, protocol)
		if err := p.Store.UpsertEndpoint(model.Endpoint{
			ID:          eid,
			TenantID:    tenantID,
			IPAddress:   dstIP,
			Port:        port,
			Protocol:    protocol,
			Provider:    provider,
			Type:        kind,
			Active:      true,
			FirstSeenAt: now,
			LastSeenAt:  now,
		}); err != nil {
			return false, err
		}
		if err := p.Store.UpsertEndpointIP(eid, dstIP, now); err != nil {
			return false, err
		}
	} else {
		// Enrich existing hostname endpoint with observed port/protocol when available.
		ep, getErr := p.Store.GetEndpoint(eid)
		if getErr == nil {
			if ep.Port == 0 && port > 0 {
				ep.Port = port
			}
			if ep.Protocol == "" {
				ep.Protocol = protocol
			}
			if ep.IPAddress == "" {
				ep.IPAddress = dstIP
			}
			ep.LastSeenAt = now
			ep.Active = true
			_ = p.Store.UpsertEndpoint(ep)
		}
		_ = p.Store.UpsertEndpointIP(eid, dstIP, now)
	}

	return false, p.linkRuntimeDependency(tenantID, pod.WorkloadID, eid, model.EvidenceNetworkObserved, networkConfidence, now, map[string]string{
		"dstIp":    dstIP,
		"dstPort":  fmt.Sprintf("%d", ev.DstPort),
		"protocol": protocol,
		"pod":      ev.Namespace + "/" + ev.Pod,
	})
}

func (p *Processor) Ingest(req IngestRequest) IngestResult {
	var out IngestResult
	for _, ev := range req.DNS {
		unresolved, err := p.ProcessDNS(ev)
		if err != nil {
			out.Errors++
			continue
		}
		if unresolved {
			out.Unresolved++
			continue
		}
		out.Accepted++
	}
	for _, ev := range req.Flows {
		unresolved, err := p.ProcessFlow(ev)
		if err != nil {
			out.Errors++
			continue
		}
		if unresolved {
			out.Unresolved++
			continue
		}
		out.Accepted++
	}
	return out
}

func (p *Processor) ExpireStale(now time.Time) error {
	if p.Store == nil {
		return fmt.Errorf("store is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if p.DNSEvidenceTTL > 0 {
		if err := p.Store.ExpireEvidenceByType(p.TenantID, model.EvidenceDNSObserved, now.Add(-p.DNSEvidenceTTL)); err != nil {
			return err
		}
	}
	if p.NetworkEvidenceTTL > 0 {
		if err := p.Store.ExpireEvidenceByType(p.TenantID, model.EvidenceNetworkObserved, now.Add(-p.NetworkEvidenceTTL)); err != nil {
			return err
		}
	}
	if err := p.Store.DeactivateDependenciesWithoutActiveEvidence(p.TenantID); err != nil {
		return err
	}
	if p.Confidence != nil {
		deps, err := p.Store.ListDependencies(p.TenantID, false)
		if err != nil {
			return err
		}
		for _, dep := range deps {
			if _, err := p.Confidence.Apply(dep, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Processor) linkRuntimeDependency(tenantID, workloadID, endpointID, evidenceType string, confidence float64, now time.Time, attrs map[string]string) error {
	did := model.DependencyID(tenantID, workloadID, endpointID)
	dep := model.Dependency{
		ID:          did,
		TenantID:    tenantID,
		SourceID:    workloadID,
		TargetID:    endpointID,
		SourceType:  model.EntityWorkload,
		TargetType:  model.EntityEndpoint,
		Status:      model.DepStatusCandidate,
		Confidence:  confidence,
		Active:      true,
		FirstSeenAt: now,
		LastSeenAt:  now,
	}
	if err := p.Store.UpsertDependency(dep); err != nil {
		return err
	}

	evid := model.EvidenceID(tenantID, evidenceType, workloadID, endpointID, "runtime")
	if err := p.Store.UpsertEvidence(model.Evidence{
		ID:          evid,
		TenantID:    tenantID,
		Type:        evidenceType,
		Source:      "runtime",
		SubjectID:   workloadID,
		ObjectID:    endpointID,
		Attributes:  attrs,
		Confidence:  confidence,
		Active:      true,
		FirstSeenAt: now,
		LastSeenAt:  now,
	}); err != nil {
		return err
	}
	if p.Confidence != nil {
		_, err := p.Confidence.Apply(dep, now)
		return err
	}
	// Fallback when confidence engine is not wired: promote by single-evidence weight.
	status := model.DepStatusCandidate
	threshold := p.ActiveThreshold
	if threshold <= 0 {
		threshold = 0.50
	}
	if confidence >= threshold {
		status = model.DepStatusActive
	}
	dep.Status = status
	return p.Store.UpsertDependency(dep)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func isUsableHostname(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || strings.Contains(host, "/") {
		return false
	}
	if strings.HasSuffix(host, ".svc") || strings.HasSuffix(host, ".cluster.local") || strings.HasSuffix(host, ".local") {
		return false
	}
	return strings.Contains(host, ".")
}
