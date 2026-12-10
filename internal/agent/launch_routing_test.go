package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

const launchSonnet = "anthropic/claude-sonnet-5-5"
const launchSol = "openai-codex/gpt-6.2-sol"

func launchFixture(t *testing.T) (*db.DB, *model.Task, config.Config, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("ANTHROPIC_API_KEY", "must-not-reach-child")
	agentDir := filepath.Join(home, ".pi", "agent")
	testutil.NoError(t, os.MkdirAll(agentDir, 0o700))
	bin := filepath.Join(t.TempDir(), "pi")
	argv := filepath.Join(t.TempDir(), "argv")
	stub := `#!/bin/sh
case " $* " in
  *" --list-models "*) printf 'provider model\nanthropic claude-sonnet-5-5\nopenai-codex gpt-6.2-sol\n';;
  *" auth check "*)
    [ -z "$ANTHROPIC_API_KEY" ] || exit 7
    case " $* " in
      *" --provider anthropic "*) provider=anthropic;;
      *" --provider openai-codex "*) provider=openai-codex;;
      *) exit 8;;
    esac
    printf '{"status":"ready","provider":"%%s","authType":"oauth"}\n' "$provider";;
  *) [ -z "$ANTHROPIC_API_KEY" ] || exit 9; printf '%%s\n' "$@" > %s;;
esac
`
	testutil.NoError(t, os.WriteFile(bin, []byte(fmt.Sprintf(stub, shellQuote(argv))), 0o700))
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, d.Close()) })
	cfg := config.Config{Backends: map[string]config.Backend{"pi": {Command: bin, Model: "static-default"}}, LaunchRouting: config.LaunchRoutingConfig{Policies: []config.LaunchPolicy{{
		Backend: "pi", Targets: []config.LaunchTarget{
			{Model: launchSonnet, OAuthAccount: "default", FiveHourBelow: 80, WeeklyBelow: 80},
			{Model: launchSol, OAuthAccount: "default", WeeklyBelow: 100, AllowUnknown: true},
		},
	}}}}
	task := &model.Task{Project: "p", Name: "route fixture", Backend: "pi", Worktree: t.TempDir(), Prompt: "do it"}
	testutil.NoError(t, d.Add(task))
	return d, task, cfg, argv
}

func fixtureTelemetry(now time.Time, five, week, codex float64) launchrouting.Telemetry {
	obs := func(pct float64) launchrouting.Observation {
		return launchrouting.Observation{Percent: pct, ObservedAt: now.Add(-time.Minute), ResetAt: now.Add(time.Hour), ValidUntil: now.Add(time.Hour)}
	}
	return launchrouting.Telemetry{PublishedAt: now, Quotas: []launchrouting.QuotaReading{
		{Key: launchrouting.QuotaKey{Domain: "claude", Account: "default"}, Windows: map[launchrouting.Window]launchrouting.Observation{launchrouting.FiveHour: obs(five), launchrouting.Weekly: obs(week)}},
		{Key: launchrouting.QuotaKey{Domain: "codex", Account: "default"}, Windows: map[launchrouting.Window]launchrouting.Observation{launchrouting.Weekly: obs(codex)}},
	}}
}

func TestRoutedPiStartAndResume(t *testing.T) {
	d, task, cfg, argv := launchFixture(t)
	now := time.Now()
	testutil.NoError(t, d.PutLaunchTelemetry(fixtureTelemetry(now, 10, 80, 30)))
	// Verifies the hosted launch never touches legacy Ollama prelaunch.
	defer SetPrelaunchForTest(func(context.Context, *model.Task, config.Config) error { return errors.New("unexpected prelaunch") })()
	r := NewRunner(nil)
	t.Cleanup(r.StopAll)
	r.SetLaunchRouter(NewLaunchRouter(d))
	preview, err := PreviewLaunchRoute(d, task, cfg, now)
	testutil.NoError(t, err)
	testutil.Equal(t, preview.State, "preview_auth_unchecked")
	before, err := d.LaunchDecision(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, before.State, "")
	start := func(resume bool) string {
		t.Helper()
		s, err := r.Start(task, cfg, 24, 80, resume)
		testutil.NoError(t, err)
		select {
		case <-s.Done():
		case <-time.After(4 * time.Second):
			t.Fatal("fake Pi did not exit")
		}
		deadline := time.Now().Add(time.Second)
		for (r.Get(task.ID) != nil) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		out, err := os.ReadFile(argv)
		testutil.NoError(t, err)
		return string(out)
	}
	testutil.Contains(t, start(false), "--model\n"+launchSol+"\n")
	got, err := d.LaunchDecision(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.State, "applied")
	testutil.Equal(t, got.Decision.Target.Model, launchSol)
	testutil.Contains(t, launchrouting.Summary(got), "weekly 80%")
	persisted, err := d.Get(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, persisted.Model, "")
	// Simulate rolling back the policy with both models now depleted. An
	// existing conversation is still resumed without injecting the old route.
	cfg.LaunchRouting = config.LaunchRoutingConfig{}
	task.SessionID = "old-transcript"
	out := start(true)
	testutil.Contains(t, out, "--session\nold-transcript\n")
	testutil.Equal(t, strings.Contains(out, "--model"), false)
}

func TestLaunchReservationIsAtomicAndRollsBack(t *testing.T) {
	d, task, cfg, _ := launchFixture(t)
	now := time.Now()
	testutil.NoError(t, d.PutLaunchTelemetry(fixtureTelemetry(now, 10, 10, 100)))
	r := NewLaunchRouter(d)
	r.check = func(_ context.Context, _ piLaunch, c []launchrouting.Candidate) []launchrouting.Target {
		return []launchrouting.Target{c[0].Target, c[1].Target}
	}
	other := *task
	other.ID = ""
	other.Name = "second"
	testutil.NoError(t, d.Add(&other))
	type result struct {
		route *piLaunch
		done  func(bool)
		err   error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, x := range []*model.Task{task, &other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			route, finish, err := r.prepare(t.Context(), x, cfg, false)
			results <- result{route, finish, err}
		}()
	}
	wg.Wait()
	close(results)
	accepted := 0
	for v := range results {
		if v.err != nil {
			testutil.Contains(t, v.err.Error(), "burst limit")
		} else {
			accepted++
			testutil.Equal(t, v.route.model, launchSonnet)
			v.done(false)
		}
	}
	testutil.Equal(t, accepted, 1)
	p, finish, err := r.prepare(t.Context(), task, cfg, false)
	testutil.NoError(t, err)
	testutil.Equal(t, p.model, launchSonnet)
	finish(false)
}

func TestLaunchPreparationDoesNotFallThrough(t *testing.T) {
	d, task, cfg, _ := launchFixture(t)
	now := time.Now()
	testutil.NoError(t, d.PutLaunchTelemetry(fixtureTelemetry(now, 82, 50, 100)))
	r := NewLaunchRouter(d)
	p, _, err := r.prepare(t.Context(), task, cfg, false)
	testutil.Nil(t, p)
	testutil.Contains(t, err.Error(), "no eligible route")
	testutil.Contains(t, err.Error(), "weekly 100%")
	projection, err := d.LaunchDecision(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, projection.State, "")

	standalone := NewResumeOnlyLaunchRouter(d)
	_, _, err = standalone.prepare(t.Context(), task, cfg, false)
	testutil.Contains(t, err.Error(), "start the Argus daemon")

	task.Model = launchSonnet
	p, finish, err := r.prepare(t.Context(), task, cfg, false)
	testutil.NoError(t, err)
	testutil.Nil(t, p) // explicit pin bypasses an otherwise exhausted policy
	finish(true)
	var preflight launchPreflight
	_, cleanup, err := buildCmd(task, cfg, false, &preflight)
	testutil.NoError(t, err)
	if cleanup != nil {
		cleanup()
	}
	testutil.Equal(t, preflight.model, "")

	task.Model = ""
	backend := cfg.Backends["pi"]
	backend.PromptFlag = "--api-key"
	cfg.Backends["pi"] = backend
	_, _, err = r.prepare(t.Context(), task, cfg, false)
	testutil.Contains(t, err.Error(), "no custom prompt flag")
}

func TestNativeReplacementClearsEarlierPiDecisionOnlyOnSuccess(t *testing.T) {
	d, task, cfg, _ := launchFixture(t)
	route := launchrouting.Projection{State: "applied", Decision: launchrouting.Decision{Target: launchrouting.Target{Backend: "pi", Model: launchSonnet}}}
	testutil.NoError(t, d.PutLaunchDecision(task.ID, route))
	cfg.Backends["codex"] = config.Backend{Command: "codex"}
	task.Backend = "codex"
	r := NewLaunchRouter(d)
	for _, tc := range []struct {
		name    string
		success bool
		state   string
	}{{"failed", false, "applied"}, {"succeeded", true, ""}} {
		t.Run(tc.name, func(t *testing.T) {
			p, finish, err := r.prepare(t.Context(), task, cfg, false)
			testutil.NoError(t, err)
			testutil.Nil(t, p)
			finish(tc.success)
			got, err := d.LaunchDecision(task.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, got.State, tc.state)
		})
	}
}

func TestLaunchAuthWarmsAdvisorySettings(t *testing.T) {
	d, _, cfg, _ := launchFixture(t)
	testutil.NoError(t, d.PutLaunchTelemetry(fixtureTelemetry(time.Now(), 20, 79, 100)))
	r := NewLaunchRouter(d)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	r.RefreshLaunchAuth(canceled, cfg)
	rows := LaunchPolicyStatuses(d, cfg, time.Now())
	testutil.Equal(t, len(rows), 1)
	testutil.Contains(t, rows[0].Message, "OAuth not checked")
	r.RefreshLaunchAuth(t.Context(), cfg)
	rows = LaunchPolicyStatuses(d, cfg, time.Now())
	testutil.Equal(t, len(rows), 1)
	testutil.Contains(t, rows[0].Message, launchSonnet)
	testutil.Contains(t, strings.Join(rows[0].Windows, "\n"), "claude weekly 79%")
	cfg.LaunchRouting.Policies = append(cfg.LaunchRouting.Policies, cfg.LaunchRouting.Policies[0])
	r.RefreshLaunchAuth(t.Context(), cfg)
	rows = LaunchPolicyStatuses(d, cfg, time.Now())
	testutil.Equal(t, len(rows), 1)
	testutil.Contains(t, rows[0].Message, "multiple policies")
}

func TestPiStockProviderAndAuthMetadata(t *testing.T) {
	dir := t.TempDir()
	testutil.Equal(t, piStockProviders(dir)["anthropic"], true)
	path := filepath.Join(dir, "models.json")
	testutil.NoError(t, os.WriteFile(path, []byte(`{"providers":{"anthropic":{"baseUrl":"https://example.invalid"},"ollama":{}}}`), 0o600))
	testutil.DeepEqual(t, piStockProviders(dir), map[string]bool{"openai-codex": true})
	testutil.NoError(t, os.WriteFile(path, []byte(`{`), 0o600))
	testutil.Nil(t, piStockProviders(dir))
	for _, tc := range []struct {
		name, auth string
		ready      bool
	}{
		{"oauth", `{"status":"ready","provider":"anthropic","authType":"oauth"}`, true},
		{"key", `{"status":"ready","provider":"anthropic","authType":"api_key"}`, false},
		{"other", `{"status":"ready","provider":"openai-codex","authType":"oauth"}`, false},
		{"unready", `{"status":"not_ready","provider":"anthropic","authType":"oauth"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) { testutil.Equal(t, piOAuthReady([]byte(tc.auth), "anthropic"), tc.ready) })
	}
}
