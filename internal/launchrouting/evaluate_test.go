package launchrouting

import (
	"math"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestEvaluate(t *testing.T) {
	now := time.Unix(100000, 0)
	claude := QuotaKey{Domain: "claude", Account: "default"}
	other := QuotaKey{Domain: "claude", Account: "personal"}
	codex := QuotaKey{Domain: "codex", Account: "default"}
	sonnet := Target{Backend: "pi", Model: "anthropic/claude-sonnet-5-5", Quota: claude}
	sol := Target{Backend: "pi", Model: "openai-codex/gpt-6.2-sol", Quota: codex}
	candidates := []Candidate{
		{Target: sonnet, Gates: []Gate{{Window: FiveHour, Below: 80}, {Window: Weekly, Below: 80}}},
		{Target: sol, Gates: []Gate{{Window: Weekly, Below: 100, AllowUnknown: true}}},
	}
	obs := func(pct float64) Observation {
		return Observation{Percent: pct, ObservedAt: now.Add(-time.Minute), ResetAt: now.Add(time.Hour), ValidUntil: now.Add(30 * time.Minute)}
	}
	for _, tc := range []struct {
		name  string
		alter func(Snapshot)
		want  Target
		trace []Finding
	}{
		{name: "both under", want: sonnet},
		{name: "5h at 80", alter: func(s Snapshot) { s.Usage[claude][FiveHour] = obs(80) }, want: sol,
			trace: []Finding{{sonnet, FiveHour, AtThreshold}}},
		{name: "week over and unknown codex", alter: func(s Snapshot) {
			s.Usage[claude][Weekly] = obs(81)
			delete(s.Usage, codex)
		}, want: sol, trace: []Finding{{sonnet, Weekly, AtThreshold}, {sol, Weekly, Missing}}},
		{name: "missing not zero", alter: func(s Snapshot) { delete(s.Usage[claude], Weekly) }, want: sol,
			trace: []Finding{{sonnet, Weekly, Missing}}},
		{name: "explicit measured zero", alter: func(s Snapshot) { s.Usage[claude][Weekly] = obs(0) }, want: sonnet},
		{name: "exact reset", alter: func(s Snapshot) {
			o := obs(20)
			o.ResetAt = now
			s.Usage[claude][FiveHour] = o
		}, want: sol, trace: []Finding{{sonnet, FiveHour, Expired}}},
		{name: "independent freshness", alter: func(s Snapshot) {
			o := obs(20)
			o.ValidUntil = now
			s.Usage[claude][Weekly] = o
		}, want: sol, trace: []Finding{{sonnet, Weekly, Stale}}},
		{name: "different account cannot satisfy gates", alter: func(s Snapshot) {
			s.Usage[other] = s.Usage[claude]
			delete(s.Usage, claude)
		}, want: sol, trace: []Finding{{sonnet, FiveHour, Missing}, {sonnet, Weekly, Missing}}},
		{name: "unverified credential with good quota", alter: func(s Snapshot) { delete(s.Ready, sonnet) }, want: sol,
			trace: []Finding{{sonnet, "", TargetUnavailable}}},
		{name: "depleted fallback", alter: func(s Snapshot) {
			s.Usage[claude][FiveHour] = obs(99)
			s.Usage[codex][Weekly] = obs(100)
		}, trace: []Finding{{sonnet, FiveHour, AtThreshold}, {sol, Weekly, AtThreshold}}},
		{name: "depleted fallback with no reset", alter: func(s Snapshot) {
			delete(s.Ready, sonnet)
			o := obs(100)
			o.ResetAt = time.Time{}
			s.Usage[codex][Weekly] = o
		}, trace: []Finding{{sonnet, "", TargetUnavailable}, {sol, Weekly, AtThreshold}}},
		{name: "fallback missing credential", alter: func(s Snapshot) {
			delete(s.Ready, sonnet)
			delete(s.Ready, sol)
		}, trace: []Finding{{sonnet, "", TargetUnavailable}, {sol, "", TargetUnavailable}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Snapshot{
				Ready: map[Target]bool{sonnet: true, sol: true},
				Usage: map[QuotaKey]map[Window]Observation{
					claude: {FiveHour: obs(20), Weekly: obs(79)}, codex: {Weekly: obs(90)},
				},
			}
			if tc.alter != nil {
				tc.alter(s)
			}
			got := Evaluate(candidates, s, now)
			testutil.Equal(t, got.Target, tc.want)
			testutil.DeepEqual(t, got.Findings, tc.trace)
		})
	}
}

func TestObservationRejectsInvalidValues(t *testing.T) {
	now := time.Unix(10000, 0)
	good := Observation{Percent: 0, ObservedAt: now.Add(-time.Minute), ValidUntil: now.Add(time.Minute)}
	for _, tc := range []struct {
		name  string
		alter func(*Observation)
	}{
		{"nan", func(o *Observation) { o.Percent = math.NaN() }},
		{"negative", func(o *Observation) { o.Percent = -1 }},
		{"infinite", func(o *Observation) { o.Percent = math.Inf(1) }},
		{"future", func(o *Observation) { o.ObservedAt = now.Add(time.Second) }},
		{"unmeasured", func(o *Observation) { o.ObservedAt = time.Time{} }},
		{"unbounded", func(o *Observation) { o.ValidUntil = time.Time{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := good
			tc.alter(&o)
			testutil.Equal(t, observationReason(o, true, 80, now), Invalid)
		})
	}
}

func TestInvalidGateIsNotAnUnknownReading(t *testing.T) {
	target := Target{Backend: "pi", Model: "openai-codex/gpt-6.2-sol"}
	decision := Evaluate([]Candidate{{Target: target, Gates: []Gate{{Window: Weekly, Below: 0, AllowUnknown: true}}}}, Snapshot{
		Ready: map[Target]bool{target: true},
	}, time.Unix(10000, 0))
	testutil.Equal(t, decision.Target, Target{})
	testutil.DeepEqual(t, decision.Findings, []Finding{{target, Weekly, InvalidGate}})
}
