package engine

import (
	"fmt"
	"math"
	"time"

	"github.com/omnivya/external-metrics-exporter/internal/model"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

// DefaultEvidenceWeights match spec §9.
var DefaultEvidenceWeights = map[string]float64{
	model.EvidenceDeclared:                0.30,
	model.EvidenceAuthorized:              0.20,
	model.EvidenceDNSObserved:             0.40,
	model.EvidenceNetworkObserved:         0.60,
	model.EvidenceTraceObserved:           0.70,
	model.EvidenceStorageMounted:          0.80,
	model.EvidencePrivateEndpointResolved: 0.70,
	model.EvidenceProviderConfirmed:       0.90,
	model.EvidenceManuallyConfirmed:       1.00,
	model.EvidenceManuallyRejected:        -1.00,
}

type Thresholds struct {
	Confirmed float64
	Active    float64
	Candidate float64
}

func DefaultThresholds() Thresholds {
	return Thresholds{Confirmed: 0.80, Active: 0.50, Candidate: 0.20}
}

// Score combines independent evidence without double-counting the same type.
// Equivalent evidence of one type contributes once (max recorded confidence for that type,
// falling back to the default weight). Manual rejection forces score to -1.
func Score(evidence []model.Evidence, weights map[string]float64) float64 {
	if weights == nil {
		weights = DefaultEvidenceWeights
	}
	bestByType := map[string]float64{}
	rejected := false
	for _, ev := range evidence {
		if !ev.Active {
			continue
		}
		if ev.Type == model.EvidenceManuallyRejected {
			rejected = true
			continue
		}
		w, ok := weights[ev.Type]
		if !ok {
			w = ev.Confidence
		}
		if ev.Confidence > 0 && ev.Confidence < w {
			// Prefer explicit weight; keep higher of weight vs recorded if recorded exceeds default.
			_ = w
		}
		contrib := w
		if ev.Confidence > contrib {
			contrib = ev.Confidence
		}
		if prev, ok := bestByType[ev.Type]; !ok || contrib > prev {
			bestByType[ev.Type] = contrib
		}
	}
	if rejected {
		return -1
	}
	sum := 0.0
	for _, v := range bestByType {
		sum += v
	}
	return math.Min(sum, 1.0)
}

// Classify maps a confidence score to a dependency status.
func Classify(score float64, t Thresholds) string {
	if score < 0 {
		return model.DepStatusRejected
	}
	if t.Confirmed <= 0 {
		t = DefaultThresholds()
	}
	switch {
	case score >= t.Confirmed:
		return model.DepStatusConfirmed
	case score >= t.Active:
		return model.DepStatusActive
	case score >= t.Candidate:
		return model.DepStatusCandidate
	default:
		return model.DepStatusWeak
	}
}

// ConfidenceEngine recalculates dependency scores from stored evidence.
type ConfidenceEngine struct {
	Store      *store.SQLiteStore
	Weights    map[string]float64
	Thresholds Thresholds
}

func (c *ConfidenceEngine) weights() map[string]float64 {
	if c.Weights != nil {
		return c.Weights
	}
	return DefaultEvidenceWeights
}

func (c *ConfidenceEngine) thresholds() Thresholds {
	t := c.Thresholds
	if t.Confirmed <= 0 && t.Active <= 0 && t.Candidate <= 0 {
		return DefaultThresholds()
	}
	if t.Confirmed <= 0 {
		t.Confirmed = 0.80
	}
	if t.Active <= 0 {
		t.Active = 0.50
	}
	if t.Candidate <= 0 {
		t.Candidate = 0.20
	}
	return t
}

// Apply recalculates confidence/status for one dependency from active evidence.
func (c *ConfidenceEngine) Apply(dep model.Dependency, now time.Time) (model.Dependency, error) {
	if c.Store == nil {
		return dep, fmt.Errorf("store is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	evidence, err := c.Store.ListEvidenceForPair(dep.TenantID, dep.SourceID, dep.TargetID)
	if err != nil {
		return dep, err
	}
	score := Score(evidence, c.weights())
	status := Classify(score, c.thresholds())
	active := status != model.DepStatusRejected && len(activeEvidence(evidence)) > 0
	if status == model.DepStatusRejected {
		active = false
	}
	if status == model.DepStatusWeak && !active {
		status = model.DepStatusInactive
	}
	dep.Confidence = math.Max(score, 0)
	if score < 0 {
		dep.Confidence = 0
	}
	dep.Status = status
	dep.Active = active
	dep.LastSeenAt = now
	if err := c.Store.UpsertDependency(dep); err != nil {
		return dep, err
	}
	return dep, nil
}

// ReconcileTenant recalculates all dependencies for a tenant.
func (c *ConfidenceEngine) ReconcileTenant(tenantID string, now time.Time) (updated int, err error) {
	if c.Store == nil {
		return 0, fmt.Errorf("store is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	deps, err := c.Store.ListDependencies(tenantID, false)
	if err != nil {
		return 0, err
	}
	for _, dep := range deps {
		if _, err := c.Apply(dep, now); err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

// Override writes manual confirm/reject evidence and re-scores the dependency.
func (c *ConfidenceEngine) Override(tenantID, dependencyID, action string, now time.Time) (model.Dependency, error) {
	dep, err := c.Store.GetDependency(dependencyID)
	if err != nil {
		return model.Dependency{}, err
	}
	if dep.TenantID != tenantID {
		return model.Dependency{}, fmt.Errorf("cross-tenant override rejected")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var evType string
	var conf float64
	switch action {
	case "confirm":
		evType = model.EvidenceManuallyConfirmed
		conf = 1.0
	case "reject":
		evType = model.EvidenceManuallyRejected
		conf = -1.0
	default:
		return model.Dependency{}, fmt.Errorf("action must be confirm or reject")
	}
	// Clear opposite manual override so the latest wins.
	_ = c.Store.DeactivateEvidenceType(tenantID, dep.SourceID, dep.TargetID, model.EvidenceManuallyConfirmed)
	_ = c.Store.DeactivateEvidenceType(tenantID, dep.SourceID, dep.TargetID, model.EvidenceManuallyRejected)

	evid := model.EvidenceID(tenantID, evType, dep.SourceID, dep.TargetID, "manual")
	if err := c.Store.UpsertEvidence(model.Evidence{
		ID: evid, TenantID: tenantID, Type: evType, Source: "manual",
		SubjectID: dep.SourceID, ObjectID: dep.TargetID,
		Confidence: conf, Active: true, FirstSeenAt: now, LastSeenAt: now,
	}); err != nil {
		return model.Dependency{}, err
	}
	return c.Apply(dep, now)
}

func activeEvidence(evidence []model.Evidence) []model.Evidence {
	var out []model.Evidence
	for _, ev := range evidence {
		if ev.Active && ev.Type != model.EvidenceManuallyRejected {
			out = append(out, ev)
		}
	}
	return out
}

// WeightFor returns the configured weight for an evidence type.
func WeightFor(evidenceType string) float64 {
	if w, ok := DefaultEvidenceWeights[evidenceType]; ok {
		return w
	}
	return 0
}
