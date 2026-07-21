package normalize

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/normalize/profiles"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

// SignalPriority ranks signals for global cardinality budget (lower = more critical).
var SignalPriority = map[string]int{
	model.SignalErrors:       1,
	model.SignalSaturation:   2,
	model.SignalLatency:      3,
	model.SignalTraffic:      4,
	model.SignalUtilization:  5,
	model.SignalRemaining:    6,
	model.SignalAvailability: 7,
}

type Budget struct {
	MaxPerResource int
	MaxGlobal      int
}

type Engine struct {
	Store    *store.SQLiteStore
	TenantID string
	Budget   Budget
	Now      func() time.Time
}

type Result struct {
	Resources          int
	Signals            int
	Dropped            int
	CardinalityLimited int
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func (e *Engine) Run() (Result, error) {
	var res Result
	if e.Store == nil {
		return res, fmt.Errorf("store is required")
	}
	now := e.now()
	resources, err := e.Store.ListCollectibleResources(e.TenantID)
	if err != nil {
		return res, err
	}

	var all []model.NormalizedSignal
	limited := map[string]bool{}

	for _, cr := range resources {
		res.Resources++
		samples, err := e.Store.ListLatestMetricSamples(cr.Resource.ID)
		if err != nil {
			continue
		}
		limits, _ := e.Store.ListCapacityLimits(cr.Resource.ID, true)
		profile := profiles.ForResourceType(cr.Resource.Type)
		signals := NormalizeResource(e.TenantID, cr.Resource, profile, samples, limits, now)
		signals = FilterDimensions(signals, profile)
		kept, dropped := ApplyResourceBudget(signals, e.Budget.MaxPerResource)
		if dropped > 0 {
			limited[cr.Resource.ID] = true
			res.Dropped += dropped
			res.CardinalityLimited++
		}
		all = append(all, kept...)
	}

	// External endpoints (SaaS / passive RED) are first-class signal subjects.
	endpoints, err := e.Store.ListEndpoints(e.TenantID, true)
	if err != nil {
		return res, err
	}
	seen := map[string]bool{}
	for _, cr := range resources {
		seen[cr.Resource.ID] = true
	}
	for _, ep := range endpoints {
		if seen[ep.ID] {
			continue
		}
		samples, err := e.Store.ListLatestMetricSamples(ep.ID)
		if err != nil || len(samples) == 0 {
			continue
		}
		res.Resources++
		limits, _ := e.Store.ListCapacityLimits(ep.ID, true)
		subject := EndpointAsResource(ep)
		profile := profiles.ForResourceType(subject.Type)
		signals := NormalizeResource(e.TenantID, subject, profile, samples, limits, now)
		signals = FilterDimensions(signals, profile)
		kept, dropped := ApplyResourceBudget(signals, e.Budget.MaxPerResource)
		if dropped > 0 {
			limited[ep.ID] = true
			res.Dropped += dropped
			res.CardinalityLimited++
		}
		all = append(all, kept...)
	}

	kept, dropped := ApplyGlobalBudget(all, e.Budget.MaxGlobal)
	res.Dropped += dropped
	if err := e.Store.ReplaceNormalizedSignals(e.TenantID, kept, now); err != nil {
		return res, err
	}
	for rid := range limited {
		_ = e.Store.UpsertResourceTelemetry(model.ResourceTelemetry{
			ResourceID: rid, TenantID: e.TenantID,
			Status: model.CardinalityStatusLimited, UpdatedAt: now,
		})
	}
	res.Signals = len(kept)
	return res, nil
}

// EndpointAsResource projects an endpoint into the resource shape used by NormalizeResource.
func EndpointAsResource(ep model.Endpoint) model.CloudResource {
	typ := "generic/https"
	proto := strings.ToLower(ep.Protocol)
	if ep.Type == "generic-tcp" || (proto == "tcp" && ep.Port != 80 && ep.Port != 443) {
		typ = "generic/tcp"
	}
	provider := ep.Provider
	if provider == "" || provider == "external" {
		provider = "external"
	}
	name := ep.Hostname
	if name == "" {
		name = ep.IPAddress
	}
	return model.CloudResource{
		ID: ep.ID, TenantID: ep.TenantID, Provider: provider, ProviderID: name,
		Type: typ, Name: name, Active: ep.Active,
		FirstSeenAt: ep.FirstSeenAt, LastSeenAt: ep.LastSeenAt,
	}
}

// NormalizeResource produces RED/USE/Golden Signals for one resource.
func NormalizeResource(
	tenantID string,
	resource model.CloudResource,
	profile profiles.Profile,
	samples []model.MetricSample,
	limits []model.CapacityLimit,
	now time.Time,
) []model.NormalizedSignal {
	short := model.ShortResourceID(resource.ID)
	if strings.HasPrefix(resource.ID, "ep-") && resource.Name != "" {
		short = resource.Name
	}
	byRole := map[string]model.MetricSample{} // role -> preferred sample
	throttled := false

	for _, s := range samples {
		mm, ok := profile.FindMetric(s.MetricName)
		if !ok {
			// Heuristic fallbacks for ResponseType-based errors on storage.
			if strings.EqualFold(s.MetricName, "Transactions") && hasFailedResponse(s.Dimensions) {
				mm = profiles.MetricMap{Metric: s.MetricName, Signal: "errors", Preferred: true}
			} else {
				continue
			}
		}
		if mm.Signal == "throttled" && s.Value > 0 {
			throttled = true
		}
		scale := mm.UnitScale
		if scale == 0 {
			scale = 1
		}
		scaled := s
		scaled.Value = s.Value * scale
		prev, exists := byRole[mm.Signal]
		if !exists {
			byRole[mm.Signal] = scaled
			continue
		}
		prevMap, _ := profile.FindMetric(prev.MetricName)
		if mm.Preferred && !prevMap.Preferred {
			byRole[mm.Signal] = scaled
		}
	}

	var out []model.NormalizedSignal
	emit := func(signal string, value float64, unit, status, reason, source string, srcTime time.Time, labels map[string]string) {
		if status == "" {
			status = model.SignalStatusOK
		}
		prio := SignalPriority[signal]
		if prio == 0 {
			prio = 100
		}
		out = append(out, model.NormalizedSignal{
			ID: model.NormalizedSignalID(tenantID, resource.ID, signal, "", labels),
			TenantID: tenantID, ResourceID: resource.ID, ShortResourceID: short,
			Signal: signal, Value: value, Unit: unit, Status: status, Reason: reason,
			SourceMetric: source, Labels: labels, Priority: prio,
			SourceTime: srcTime, ProcessedTime: now,
		})
	}

	if s, ok := byRole["traffic"]; ok {
		emit(model.SignalTraffic, s.Value, rateUnit(s.Unit), model.SignalStatusOK, "", s.MetricName, s.Timestamp, filterLabels(s.Dimensions, profile))
	}
	if s, ok := byRole["errors"]; ok {
		emit(model.SignalErrors, s.Value, rateUnit(s.Unit), model.SignalStatusOK, "", s.MetricName, s.Timestamp, filterLabels(s.Dimensions, profile))
	}

	if profile.SupportsLatency {
		if s, ok := byRole["latency"]; ok {
			emit(model.SignalLatency, s.Value, "seconds", model.SignalStatusOK, "", s.MetricName, s.Timestamp, filterLabels(s.Dimensions, profile))
		} else {
			emit(model.SignalLatency, 0, "seconds", model.SignalStatusUnsupported, "no-latency-metric", "", now, nil)
		}
	} else {
		emit(model.SignalLatency, 0, "seconds", model.SignalStatusUnsupported, "profile-no-latency", "", now, nil)
	}

	if s, ok := byRole["availability"]; ok {
		emit(model.SignalAvailability, s.Value, "ratio", model.SignalStatusOK, "", s.MetricName, s.Timestamp, filterLabels(s.Dimensions, profile))
	}

	// USE / saturation
	usageSample, hasUsage := byRole["usage"]
	limitVal, limitName, hasLimit := pickLimit(limits, usageSample.MetricName)
	if hasUsage && hasLimit {
		util := usageSample.Value / limitVal
		emit(model.SignalUtilization, util, "ratio", model.SignalStatusOK, limitName, usageSample.MetricName, usageSample.Timestamp, nil)
		emit(model.SignalRemaining, 1-util, "ratio", model.SignalStatusOK, limitName, usageSample.MetricName, usageSample.Timestamp, nil)
		sat := util
		reason := ""
		if strings.Contains(strings.ToLower(limitName), "snat") && util > 0.8 {
			reason = "snat-capacity"
		}
		emit(model.SignalSaturation, sat, "ratio", model.SignalStatusOK, reason, usageSample.MetricName, usageSample.Timestamp, nil)
	} else if hasUsage && !hasLimit {
		// Percent metrics already utilization-like
		if isPercentMetric(usageSample.MetricName) {
			util := usageSample.Value / 100
			if usageSample.Value <= 1 {
				util = usageSample.Value
			}
			emit(model.SignalUtilization, util, "ratio", model.SignalStatusOK, "", usageSample.MetricName, usageSample.Timestamp, nil)
			emit(model.SignalRemaining, 1-util, "ratio", model.SignalStatusOK, "", usageSample.MetricName, usageSample.Timestamp, nil)
			emit(model.SignalSaturation, util, "ratio", model.SignalStatusOK, "", usageSample.MetricName, usageSample.Timestamp, nil)
		} else {
			emit(model.SignalUtilization, 0, "ratio", model.SignalStatusLimitUnknown, "limit-unknown", usageSample.MetricName, usageSample.Timestamp, nil)
		}
	} else if throttled {
		emit(model.SignalSaturation, 1, "ratio", model.SignalStatusOK, "provider-throttling", "ThrottledRequests", now, nil)
	} else if profile.SupportsSaturation {
		emit(model.SignalSaturation, 0, "ratio", model.SignalStatusUnsupported, "no-capacity-signal", "", now, nil)
	}

	return out
}

// Utilization computes usage/limit; returns false when limit is unknown/zero.
func Utilization(usage, limit float64) (util, remaining float64, ok bool) {
	if limit <= 0 || math.IsNaN(limit) {
		return 0, 0, false
	}
	util = usage / limit
	remaining = 1 - util
	return util, remaining, true
}

func FilterDimensions(signals []model.NormalizedSignal, profile profiles.Profile) []model.NormalizedSignal {
	out := make([]model.NormalizedSignal, 0, len(signals))
	for _, s := range signals {
		if s.Status == model.SignalStatusUnsupported {
			// Never emit a zero-valued latency as an OK series; keep unsupported marker without value export intent.
			s.Labels = nil
			out = append(out, s)
			continue
		}
		if len(s.Labels) > 0 {
			filtered := map[string]string{}
			for k, v := range s.Labels {
				if profile.IsDimensionApproved(k) {
					filtered[k] = v
				}
			}
			s.Labels = filtered
			s.ID = model.NormalizedSignalID(s.TenantID, s.ResourceID, s.Signal, s.WorkloadID, s.Labels)
		}
		out = append(out, s)
	}
	return out
}

func ApplyResourceBudget(signals []model.NormalizedSignal, max int) (kept []model.NormalizedSignal, dropped int) {
	if max <= 0 || len(signals) <= max {
		return signals, 0
	}
	sorted := append([]model.NormalizedSignal(nil), signals...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Priority != sorted[j].Priority {
			return sorted[i].Priority < sorted[j].Priority
		}
		return sorted[i].Signal < sorted[j].Signal
	})
	return sorted[:max], len(sorted) - max
}

func ApplyGlobalBudget(signals []model.NormalizedSignal, max int) (kept []model.NormalizedSignal, dropped int) {
	if max <= 0 || len(signals) <= max {
		return signals, 0
	}
	sorted := append([]model.NormalizedSignal(nil), signals...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Priority != sorted[j].Priority {
			return sorted[i].Priority < sorted[j].Priority
		}
		if sorted[i].ResourceID != sorted[j].ResourceID {
			return sorted[i].ResourceID < sorted[j].ResourceID
		}
		return sorted[i].Signal < sorted[j].Signal
	})
	return sorted[:max], len(sorted) - max
}

// WorkloadViews attaches the same resource signals to each dependent workload (no re-collection).
func WorkloadViews(resourceSignals []model.NormalizedSignal, workloadIDs []string) []model.NormalizedSignal {
	if len(workloadIDs) == 0 {
		return resourceSignals
	}
	var out []model.NormalizedSignal
	for _, wid := range workloadIDs {
		for _, s := range resourceSignals {
			cp := s
			cp.WorkloadID = wid
			cp.ID = model.NormalizedSignalID(s.TenantID, s.ResourceID, s.Signal, wid, s.Labels)
			out = append(out, cp)
		}
	}
	return out
}

func filterLabels(dims map[string]string, profile profiles.Profile) map[string]string {
	if len(dims) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range dims {
		if profile.IsDimensionApproved(k) {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func hasFailedResponse(dims map[string]string) bool {
	for k, v := range dims {
		if strings.EqualFold(k, "ResponseType") && (strings.EqualFold(v, "ClientOtherError") || strings.EqualFold(v, "ServerOtherError") || strings.Contains(strings.ToLower(v), "error")) {
			return true
		}
	}
	return false
}

func pickLimit(limits []model.CapacityLimit, metricHint string) (float64, string, bool) {
	if len(limits) == 0 {
		return 0, "", false
	}
	hint := strings.ToLower(metricHint)
	for _, lim := range limits {
		name := strings.ToLower(lim.Name)
		if strings.Contains(hint, "snat") && strings.Contains(name, "snat") {
			return lim.Value, lim.Name, true
		}
		if strings.Contains(hint, "connection") && strings.Contains(name, "connection") {
			return lim.Value, lim.Name, true
		}
		if strings.Contains(hint, "capacity") || strings.Contains(hint, "storage") {
			if strings.Contains(name, "storage") || strings.Contains(name, "capacity") {
				return lim.Value, lim.Name, true
			}
		}
	}
	// Prefer hard limits.
	for _, lim := range limits {
		if lim.Kind == model.LimitKindHard && lim.Value > 0 {
			return lim.Value, lim.Name, true
		}
	}
	if limits[0].Value > 0 {
		return limits[0].Value, limits[0].Name, true
	}
	return 0, "", false
}

func isPercentMetric(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "percent") || strings.Contains(lower, "percentage") || strings.HasSuffix(lower, "_percent")
}

func rateUnit(u string) string {
	if u == "" || strings.EqualFold(u, "Count") {
		return "count"
	}
	return u
}

// ExportableSignals returns signals suitable for metric backends (excludes unsupported zero latency).
func ExportableSignals(signals []model.NormalizedSignal) []model.NormalizedSignal {
	var out []model.NormalizedSignal
	for _, s := range signals {
		if s.Status == model.SignalStatusUnsupported {
			continue
		}
		if s.Status == model.SignalStatusLimitUnknown {
			continue
		}
		out = append(out, s)
	}
	return out
}
