// Package launchrouting evaluates ordered launch policies against a snapshot.
// It does not check credentials, fetch usage, reserve capacity, or start agents.
package launchrouting

import (
	"math"
	"time"
)

// QuotaKey identifies a shared quota independently of the CLI spending it.
// Account is the canonical probe identity, not the CLI account argument.
type QuotaKey struct {
	Domain  string `json:"domain"`
	Account string `json:"account"`
}

type Window string

const (
	FiveHour Window = "five_hour"
	Weekly   Window = "weekly"
)

// Observation describes one measured window. ValidUntil is the source's trust
// deadline, independent of any provider reset. It is required even when the
// reset is unknown, e.g. a bounded Codex depletion hold.
type Observation struct {
	Percent    float64   `json:"percent"`
	ObservedAt time.Time `json:"observed_at"`
	ResetAt    time.Time `json:"reset_at"`
	ValidUntil time.Time `json:"valid_until"`
	Source     string    `json:"source"`
}

// Target is a concrete backend and exact provider/model qualified by quota.
// It contains no secret or credential path.
type Target struct {
	Backend string   `json:"backend"`
	Model   string   `json:"model"`
	Quota   QuotaKey `json:"quota"`
}

// Gate accepts a window strictly below Below. AllowUnknown permits missing,
// expired or stale observations with an explanation; never invalid data or a
// current reading at/above the threshold.
type Gate struct {
	Window       Window
	Below        int
	AllowUnknown bool
}

type Candidate struct {
	Target Target
	Gates  []Gate
}

// Snapshot must be treated as immutable while evaluating. Ready means the
// caller has verified the exact target and its credential/quota binding.
type Snapshot struct {
	Ready map[Target]bool
	Usage map[QuotaKey]map[Window]Observation
	// Busy marks quota identities blocked by the launch owner's burst guard.
	Busy map[QuotaKey]bool
}

type Reason string

const (
	TargetUnavailable Reason = "target_unavailable"
	BurstLimit        Reason = "burst_limit"
	InvalidGate       Reason = "invalid_gate"
	Missing           Reason = "missing"
	Expired           Reason = "expired"
	Stale             Reason = "stale"
	Invalid           Reason = "invalid_reading"
	AtThreshold       Reason = "at_threshold"
)

type Finding struct {
	Target Target `json:"target"`
	Window Window `json:"window,omitempty"`
	Reason Reason `json:"reason"`
}

type Decision struct {
	// A zero Target with no Backend means no eligible target.
	Target   Target    `json:"target"`
	Findings []Finding `json:"findings,omitempty"`
}

// Evaluate returns the first eligible candidate and an ordered explanation of
// the candidates examined, including degraded readings on an eligible target.
// The caller supplies candidates already constrained by user pins and roles.
func Evaluate(candidates []Candidate, snapshot Snapshot, now time.Time) Decision {
	var result Decision
	for _, candidate := range candidates {
		target := candidate.Target
		if target.Backend == "" || !snapshot.Ready[target] {
			result.Findings = append(result.Findings, Finding{Target: target, Reason: TargetUnavailable})
			continue
		}
		eligible := true
		for _, gate := range candidate.Gates {
			if gate.Below < 1 || gate.Below > 100 || (gate.Window != FiveHour && gate.Window != Weekly) {
				result.Findings = append(result.Findings, Finding{target, gate.Window, InvalidGate})
				eligible = false
				continue
			}
			obs, present := snapshot.Usage[target.Quota][gate.Window]
			reason := observationReason(obs, present, gate.Below, now)
			if reason == "" {
				continue
			}
			result.Findings = append(result.Findings, Finding{target, gate.Window, reason})
			if !gate.AllowUnknown || (reason != Missing && reason != Stale && reason != Expired) {
				eligible = false
			}
		}
		if eligible && snapshot.Busy[target.Quota] {
			result.Findings = append(result.Findings, Finding{Target: target, Reason: BurstLimit})
			eligible = false
		}
		if eligible {
			result.Target = target
			break
		}
	}
	return result
}

func observationReason(obs Observation, present bool, below int, now time.Time) Reason {
	switch {
	case !present:
		return Missing
	case obs.ObservedAt.IsZero() || obs.ObservedAt.After(now) || !obs.ValidUntil.After(obs.ObservedAt) ||
		math.IsNaN(obs.Percent) || math.IsInf(obs.Percent, 0) || obs.Percent < 0:
		return Invalid
	case !obs.ResetAt.IsZero() && !now.Before(obs.ResetAt):
		return Expired
	case !now.Before(obs.ValidUntil):
		return Stale
	case obs.Percent >= float64(below):
		return AtThreshold
	default:
		return ""
	}
}
