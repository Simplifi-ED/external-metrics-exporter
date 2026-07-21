package health

import (
	"fmt"
	"strings"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/normalize"
	"github.com/omnivya/external-metrics-exporter/internal/normalize/profiles"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

// DefaultGlobal thresholds (higher is worse unless noted).
var DefaultGlobal = []model.Threshold{
	{Signal: model.SignalErrors, Warning: 1, Critical: 10, Source: "global", HigherIsWorse: true},
	{Signal: model.SignalSaturation, Warning: 0.80, Critical: 0.95, Source: "global", HigherIsWorse: true},
	{Signal: model.SignalUtilization, Warning: 0.80, Critical: 0.95, Source: "global", HigherIsWorse: true},
	{Signal: model.SignalLatency, Warning: 0.5, Critical: 2.0, Source: "global", HigherIsWorse: true},
	{Signal: model.SignalAvailability, Warning: 99.0, Critical: 95.0, Source: "global", HigherIsWorse: false},
	{Signal: model.SignalRemaining, Warning: 0.20, Critical: 0.05, Source: "global", HigherIsWorse: false},
}

// TypeOverrides keyed by lowercased resource type substring / profile name.
var TypeOverrides = map[string][]model.Threshold{
	"microsoft.storage/storageaccounts": {
		{Signal: model.SignalLatency, Warning: 0.1, Critical: 0.5, Source: "type", HigherIsWorse: true},
		{Signal: model.SignalAvailability, Warning: 99.5, Critical: 99.0, Source: "type", HigherIsWorse: false},
	},
	"microsoft.network/loadbalancers": {
		{Signal: model.SignalSaturation, Warning: 0.70, Critical: 0.90, Source: "type", HigherIsWorse: true},
	},
	"microsoft.cache/redis": {
		{Signal: model.SignalUtilization, Warning: 0.75, Critical: 0.90, Source: "type", HigherIsWorse: true},
	},
}

type Engine struct {
	Store           *store.SQLiteStore
	TenantID        string
	Global          []model.Threshold
	TypeOverrides   map[string][]model.Threshold
	TenantOverrides map[string][]model.Threshold // signal -> thresholds for this tenant
	StaleAfter      time.Duration
	Bus             EventPublisher
	Now             func() time.Time
}

type EventPublisher interface {
	Publish(ev model.ObserverEvent) error
}

type Result struct {
	Evaluated int
	Changed   int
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
	staleAfter := e.StaleAfter
	if staleAfter <= 0 {
		staleAfter = 15 * time.Minute
	}

	resources, err := e.Store.ListCollectibleResources(e.TenantID)
	if err != nil {
		return res, err
	}
	for _, cr := range resources {
		n, err := e.evaluateSubject(cr.Resource, model.EntityResource, staleAfter, now)
		if err != nil {
			return res, err
		}
		res.Evaluated++
		res.Changed += n
	}

	// Endpoints (probes / passive RED) are first-class health subjects — same as normalize.
	endpoints, err := e.Store.ListEndpoints(e.TenantID, true)
	if err != nil {
		return res, err
	}
	for _, ep := range endpoints {
		resource := normalize.EndpointAsResource(ep)
		n, err := e.evaluateSubject(resource, model.EntityEndpoint, staleAfter, now)
		if err != nil {
			return res, err
		}
		res.Evaluated++
		res.Changed += n
	}
	return res, nil
}

func (e *Engine) evaluateSubject(resource model.CloudResource, subjectType string, staleAfter time.Duration, now time.Time) (changed int, err error) {
	signals, err := e.Store.ListNormalizedSignals(e.TenantID, resource.ID)
	if err != nil {
		return 0, nil
	}
	prev, _ := e.Store.GetHealthState(e.TenantID, resource.ID)
	state := Evaluate(e.TenantID, resource, signals, e.resolveThresholds(resource.Type), staleAfter, now)
	state.SubjectType = subjectType
	if err := e.Store.UpsertHealthState(state); err != nil {
		return 0, err
	}
	if prev.Status == state.Status {
		return 0, nil
	}
	if e.Bus != nil {
		_ = e.Bus.Publish(model.ObserverEvent{
			ID: model.EventID(e.TenantID, model.EventHealthChanged, resource.ID+"|"+prev.Status+"->"+state.Status),
			TenantID: e.TenantID, Type: model.EventHealthChanged, SubjectID: resource.ID,
			DedupKey: resource.ID + "|" + state.Status,
			Payload: map[string]string{
				"from": prev.Status, "to": state.Status, "profile": state.Profile,
				"subjectType": subjectType,
			},
			CreatedAt: now,
		})
	}
	return 1, nil
}

func (e *Engine) resolveThresholds(resourceType string) map[string]model.Threshold {
	out := map[string]model.Threshold{}
	global := e.Global
	if len(global) == 0 {
		global = DefaultGlobal
	}
	for _, t := range global {
		out[t.Signal] = t
	}
	typeMap := e.TypeOverrides
	if typeMap == nil {
		typeMap = TypeOverrides
	}
	rt := strings.ToLower(resourceType)
	for key, list := range typeMap {
		if strings.Contains(rt, strings.ToLower(key)) || strings.EqualFold(rt, key) {
			for _, t := range list {
				out[t.Signal] = t
			}
		}
	}
	for _, t := range e.TenantOverrides[e.TenantID] {
		out[t.Signal] = t
	}
	// Also allow flat tenant overrides without nested key.
	if e.TenantOverrides != nil {
		if list, ok := e.TenantOverrides["*"]; ok {
			for _, t := range list {
				out[t.Signal] = t
			}
		}
	}
	return out
}

// ResolveThresholds is exported for tests of hierarchy.
func ResolveThresholds(resourceType, tenantID string, global []model.Threshold, typeOV map[string][]model.Threshold, tenantOV []model.Threshold) map[string]model.Threshold {
	e := &Engine{TenantID: tenantID, Global: global, TypeOverrides: typeOV, TenantOverrides: map[string][]model.Threshold{tenantID: tenantOV}}
	return e.resolveThresholds(resourceType)
}

func Evaluate(
	tenantID string,
	resource model.CloudResource,
	signals []model.NormalizedSignal,
	thresholds map[string]model.Threshold,
	staleAfter time.Duration,
	now time.Time,
) model.HealthState {
	profile := profiles.ForResourceType(resource.Type)
	state := model.HealthState{
		ID: model.HealthStateID(tenantID, resource.ID),
		TenantID: tenantID, SubjectID: resource.ID, SubjectType: model.EntityResource,
		Status: model.HealthUnknown, EvaluatedAt: now, Profile: profile.Name,
	}

	usable := 0
	var freshest time.Time
	status := model.HealthHealthy
	var reasons []model.HealthReason

	for _, sig := range signals {
		if sig.Status == model.SignalStatusUnsupported || sig.Status == model.SignalStatusLimitUnknown {
			continue
		}
		usable++
		if sig.SourceTime.After(freshest) {
			freshest = sig.SourceTime
		}
		if !sig.ProcessedTime.IsZero() && now.Sub(sig.ProcessedTime) > staleAfter {
			reasons = append(reasons, model.HealthReason{
				Signal: sig.Signal, Value: sig.Value, Severity: "warning",
				Message: "stale-telemetry", ThresholdSource: "freshness",
			})
			if status == model.HealthHealthy {
				status = model.HealthDegraded
			}
			continue
		}
		th, ok := thresholds[sig.Signal]
		if !ok {
			continue
		}
		sev := breach(sig.Value, th)
		if sev == "" {
			continue
		}
		reasons = append(reasons, model.HealthReason{
			Signal: sig.Signal, Value: sig.Value, Threshold: thresholdFor(sev, th),
			ThresholdSource: th.Source, Severity: sev,
			Message: sig.Reason,
		})
		if sev == "critical" {
			status = model.HealthCritical
		} else if status != model.HealthCritical {
			status = model.HealthDegraded
		}
	}

	// Hard quota / capacity rejection markers on saturation reason.
	for _, r := range reasons {
		if r.Severity == "critical" && (r.Signal == model.SignalSaturation || r.Signal == model.SignalAvailability || r.Signal == model.SignalRemaining) {
			status = model.HealthCritical
		}
		if strings.Contains(r.Message, "hard-quota") || r.Message == "provider-throttling" && r.Severity == "critical" {
			status = model.HealthCritical
		}
	}

	if usable == 0 {
		status = model.HealthUnknown
	}
	state.Status = status
	state.Reasons = reasons
	state.Freshness = freshest
	return state
}

func breach(value float64, th model.Threshold) string {
	if th.HigherIsWorse {
		if value >= th.Critical {
			return "critical"
		}
		if value >= th.Warning {
			return "warning"
		}
		return ""
	}
	// lower is worse (availability, remaining)
	if value <= th.Critical {
		return "critical"
	}
	if value <= th.Warning {
		return "warning"
	}
	return ""
}

func thresholdFor(sev string, th model.Threshold) float64 {
	if sev == "critical" {
		return th.Critical
	}
	return th.Warning
}
