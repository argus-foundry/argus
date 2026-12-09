package launchrouting

import (
	"fmt"
	"strings"
	"time"
)

// Telemetry is the cache handoff from the daemon to the PTY owner. There are no
// credentials here. Each observation retains the upstream validity boundary.
type Telemetry struct {
	PublishedAt time.Time      `json:"published_at"`
	Quotas      []QuotaReading `json:"quotas,omitempty"`
}

type QuotaReading struct {
	Key     QuotaKey               `json:"key"`
	Windows map[Window]Observation `json:"windows"`
}

// AuthSnapshot records only which exact targets passed the owner's checks. A
// preview can report uncertainty without initiating an auth check itself.
type AuthSnapshot struct {
	CheckedAt time.Time `json:"checked_at"`
	Ready     []Target  `json:"ready"`
}

const CacheLifetime = 15 * time.Minute

func (t Telemetry) Snapshot(a AuthSnapshot, now time.Time) Snapshot {
	s := Snapshot{Ready: make(map[Target]bool), Usage: make(map[QuotaKey]map[Window]Observation)}
	if recent(a.CheckedAt, now) {
		for _, target := range a.Ready {
			s.Ready[target] = true
		}
	}
	if recent(t.PublishedAt, now) {
		for _, reading := range t.Quotas {
			s.Usage[reading.Key] = reading.Windows
		}
	}
	return s
}

func recent(at, now time.Time) bool {
	return !at.IsZero() && !at.After(now) && now.Sub(at) <= CacheLifetime
}

// Projection is the common preview/applied DTO. ObservedModel is deliberately
// absent unless a separate runtime observation is available.
type Projection struct {
	Decision      Decision       `json:"decision"`
	State         string         `json:"state"`
	At            time.Time      `json:"at"`
	ObservedModel string         `json:"observed_model,omitempty"`
	Message       string         `json:"message,omitempty"`
	Evidence      []QuotaReading `json:"evidence,omitempty"`
	TelemetryAt   time.Time      `json:"telemetry_at"`
}

// WindowLines distinguishes cached percentages from usable observations.
func WindowLines(p Projection, now time.Time) []string {
	var lines []string
	for _, q := range p.Evidence {
		for _, name := range []Window{FiveHour, Weekly} {
			o, ok := q.Windows[name]
			if !ok && q.Key.Domain == "codex" && name == FiveHour {
				continue
			}
			label := q.Key.Domain + " " + string(name)
			reason := observationReason(o, ok, 100, now)
			if !recent(p.TelemetryAt, now) && ok {
				reason = Stale
			}
			if reason == "" || reason == AtThreshold {
				lines = append(lines, fmt.Sprintf("%s %.0f%% · read %s ago", label, o.Percent, now.Sub(o.ObservedAt).Round(time.Second)))
			} else {
				lines = append(lines, label+" · "+strings.ReplaceAll(string(reason), "_", " "))
			}
		}
	}
	return lines
}

// PolicyStatus is the read-only settings row for one opted-in backend.
type PolicyStatus struct {
	Backend string   `json:"backend"`
	Message string   `json:"message"`
	Windows []string `json:"windows,omitempty"`
}

// Summary is a compact, safe explanation for PTY errors and the TUI.
func Summary(p Projection) string {
	out := "no eligible route"
	if target := p.Decision.Target; target.Model != "" {
		out = target.Backend + " → " + target.Model
	}
	if p.State == "preview_auth_unchecked" {
		return "Pi OAuth not checked yet; verified at launch"
	}
	var reasons []string
	for _, f := range p.Decision.Findings {
		detail := strings.ReplaceAll(string(f.Reason), "_", " ")
		if f.Window != "" {
			detail = string(f.Window) + " " + detail
		}
		if f.Reason == AtThreshold {
			for _, e := range p.Evidence {
				if e.Key == f.Target.Quota {
					if obs, ok := e.Windows[f.Window]; ok {
						detail = fmt.Sprintf("%s %.0f%% at/above threshold", f.Window, obs.Percent)
					}
				}
			}
		}
		reasons = append(reasons, f.Target.Model+": "+detail)
	}
	if len(reasons) > 0 {
		out += " (" + strings.Join(reasons, "; ") + ")"
	}
	return out
}
