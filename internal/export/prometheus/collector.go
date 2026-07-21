package promexport

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/normalize"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

var depLabels = []string{
	"tenant_id", "cluster", "namespace", "workload", "workload_kind",
	"dependency_id", "dependency_type", "dependency_provider", "region", "resource_id",
}

// Collector exports normalized dependency signals as Prometheus gauges.
type Collector struct {
	Store    *store.SQLiteStore
	TenantID string

	requests    *prometheus.Desc
	errors      *prometheus.Desc
	latency     *prometheus.Desc
	utilization *prometheus.Desc
	saturation  *prometheus.Desc
	remaining   *prometheus.Desc
	quotaRemain *prometheus.Desc
	health      *prometheus.Desc
	sampleAge   *prometheus.Desc
}

func NewCollector(st *store.SQLiteStore, tenantID string) *Collector {
	return &Collector{
		Store: st, TenantID: tenantID,
		requests:    prometheus.NewDesc("omnivya_dependency_requests_total", "Normalized dependency traffic/request count", depLabels, nil),
		errors:      prometheus.NewDesc("omnivya_dependency_errors_total", "Normalized dependency error count", depLabels, nil),
		latency:     prometheus.NewDesc("omnivya_dependency_latency_seconds", "Normalized dependency latency in seconds", depLabels, nil),
		utilization: prometheus.NewDesc("omnivya_dependency_utilization_ratio", "Normalized dependency utilization ratio", depLabels, nil),
		saturation:  prometheus.NewDesc("omnivya_dependency_saturation_ratio", "Normalized dependency saturation ratio", depLabels, nil),
		remaining:   prometheus.NewDesc("omnivya_dependency_capacity_remaining", "Normalized remaining capacity ratio", depLabels, nil),
		quotaRemain: prometheus.NewDesc("omnivya_dependency_quota_remaining_ratio", "Provider quota remaining ratio", []string{
			"tenant_id", "scope", "quota_name", "resource_id", "dependency_provider",
		}, nil),
		health:      prometheus.NewDesc("omnivya_dependency_health", "Dependency health (0 unknown, 1 healthy, 2 degraded, 3 critical)", depLabels, nil),
		sampleAge:   prometheus.NewDesc("omnivya_dependency_sample_age_seconds", "Age of the underlying sample used for the signal", depLabels, nil),
	}
}

func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.requests
	ch <- c.errors
	ch <- c.latency
	ch <- c.utilization
	ch <- c.saturation
	ch <- c.remaining
	ch <- c.quotaRemain
	ch <- c.health
	ch <- c.sampleAge
}

func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	if c.Store == nil {
		return
	}
	now := time.Now().UTC()
	signals, err := c.Store.ListNormalizedSignals(c.TenantID, "")
	if err != nil {
		return
	}
	exportable := normalize.ExportableSignals(signals)

	byResource := map[string][]model.NormalizedSignal{}
	for _, s := range exportable {
		byResource[s.ResourceID] = append(byResource[s.ResourceID], s)
	}

	for resourceID, sigs := range byResource {
		labelBase, workloads, ok := c.resolveSubject(resourceID)
		if !ok {
			continue
		}
		if len(workloads) == 0 {
			workloads = []string{""}
		}
		health, _ := c.Store.GetHealthState(c.TenantID, resourceID)
		healthVal := healthValue(health.Status)

		for _, wid := range workloads {
			wlName, ns, kind, cluster := "", "", "", ""
			depID := model.DependencyID(c.TenantID, wid, resourceID)
			if wid != "" {
				if wl, err := c.Store.GetWorkload(wid); err == nil {
					wlName, ns, kind, cluster = wl.Name, wl.Namespace, wl.Kind, wl.ClusterID
				}
			}
			labels := []string{
				c.TenantID, cluster, ns, wlName, kind, depID,
				labelBase.depType, labelBase.provider, labelBase.region, labelBase.resourceID,
			}

			var maxAge float64
			for _, s := range sigs {
				age := now.Sub(s.SourceTime).Seconds()
				if age < 0 {
					age = 0
				}
				if age > maxAge {
					maxAge = age
				}
				switch s.Signal {
				case model.SignalTraffic:
					ch <- prometheus.MustNewConstMetric(c.requests, prometheus.GaugeValue, s.Value, labels...)
				case model.SignalErrors:
					ch <- prometheus.MustNewConstMetric(c.errors, prometheus.GaugeValue, s.Value, labels...)
				case model.SignalLatency:
					ch <- prometheus.MustNewConstMetric(c.latency, prometheus.GaugeValue, s.Value, labels...)
				case model.SignalUtilization:
					ch <- prometheus.MustNewConstMetric(c.utilization, prometheus.GaugeValue, s.Value, labels...)
				case model.SignalSaturation:
					ch <- prometheus.MustNewConstMetric(c.saturation, prometheus.GaugeValue, s.Value, labels...)
				case model.SignalRemaining:
					ch <- prometheus.MustNewConstMetric(c.remaining, prometheus.GaugeValue, s.Value, labels...)
				}
			}
			ch <- prometheus.MustNewConstMetric(c.sampleAge, prometheus.GaugeValue, maxAge, labels...)
			ch <- prometheus.MustNewConstMetric(c.health, prometheus.GaugeValue, healthVal, labels...)
		}
	}

	quotas, _ := c.Store.ListQuotas(c.TenantID)
	for _, q := range quotas {
		resourceID, provider := c.resolveQuotaSubject(q.Scope)
		ch <- prometheus.MustNewConstMetric(
			c.quotaRemain, prometheus.GaugeValue, q.Remaining,
			c.TenantID, q.Scope, q.Name, resourceID, provider,
		)
	}
}

// resolveQuotaSubject turns an opaque quota scope (endpoint/resource id or raw
// subscription key) into dashboard-friendly labels.
func (c *Collector) resolveQuotaSubject(scope string) (resourceID, provider string) {
	if scope == "" {
		return "", ""
	}
	if ep, err := c.Store.GetEndpoint(scope); err == nil {
		resourceID = ep.Hostname
		if resourceID == "" {
			resourceID = ep.IPAddress
		}
		if resourceID == "" {
			resourceID = model.ShortResourceID(scope)
		}
		provider = ep.Provider
		if provider == "" {
			provider = "external"
		}
		return resourceID, provider
	}
	if res, err := c.Store.GetResource(scope); err == nil {
		resourceID = res.Name
		if resourceID == "" {
			resourceID = model.ShortResourceID(res.ID)
		}
		provider = res.Provider
		if provider == "" {
			provider = "azure"
		}
		return resourceID, provider
	}
	// Azure subscription / raw scopes stay as-is.
	return scope, ""
}

type subjectLabels struct {
	depType    string
	provider   string
	region     string
	resourceID string
}

func (c *Collector) resolveSubject(resourceID string) (subjectLabels, []string, bool) {
	if res, err := c.Store.GetResource(resourceID); err == nil {
		meta := c.Store.GetResourceMetadataSafe(resourceID)
		provider := res.Provider
		if provider == "" {
			provider = "azure"
		}
		workloads, _ := c.Store.ListWorkloadIDsForResource(resourceID)
		return subjectLabels{
			depType: res.Type, provider: provider, region: meta["region"],
			resourceID: model.ShortResourceID(resourceID),
		}, workloads, true
	}
	ep, err := c.Store.GetEndpoint(resourceID)
	if err != nil {
		return subjectLabels{}, nil, false
	}
	provider := ep.Provider
	if provider == "" {
		provider = "external"
	}
	depType := ep.Type
	if depType == "" {
		depType = "endpoint"
	}
	short := ep.Hostname
	if short == "" {
		short = model.ShortResourceID(resourceID)
	}
	workloads, _ := c.Store.ListWorkloadIDsForEndpoint(resourceID)
	return subjectLabels{
		depType: depType, provider: provider, region: "",
		resourceID: short,
	}, workloads, true
}

func healthValue(status string) float64 {
	switch status {
	case model.HealthHealthy:
		return 1
	case model.HealthDegraded:
		return 2
	case model.HealthCritical:
		return 3
	default:
		return 0
	}
}
