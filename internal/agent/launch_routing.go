package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/backendkind"
	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

const launchSettle = 5 * time.Minute
const launchHold = 30 * time.Minute

// LaunchRouter is attached only to the PTY owner. Every fresh Start, including
// a managed recycle's eventual Start, uses this same ledger. Direct TUI
// starts with no daemon cannot silently fall back to an unmeasured default.
type LaunchRouter struct {
	database   *db.DB
	resumeOnly bool
	mu         sync.Mutex
	pending    []*launchReservation
	check      func(context.Context, piLaunch, []launchrouting.Candidate) []launchrouting.Target
}

type launchReservation struct {
	quota   launchrouting.QuotaKey
	started time.Time
}

type piLaunch struct {
	executable string
	agentDir   string
	model      string // empty on resume: transcript selection wins
}

func NewLaunchRouter(database *db.DB) *LaunchRouter {
	return &LaunchRouter{database: database, check: checkPiTargets}
}

// NewResumeOnlyLaunchRouter preserves prior routed conversations when the
// standalone TUI has no daemon to publish authoritative launch telemetry.
func NewResumeOnlyLaunchRouter(database *db.DB) *LaunchRouter {
	return &LaunchRouter{database: database, resumeOnly: true}
}

// UsesLaunchPolicy is also the client-side compatibility guard: an old
// supervisor must not silently ignore a policy it cannot enforce.
func UsesLaunchPolicy(task *model.Task, cfg config.Config) bool {
	name := resolvedBackendName(task, cfg)
	for _, p := range cfg.LaunchRouting.Policies {
		if p.Backend == name {
			return true
		}
	}
	return false
}

func launchCandidates(p *config.LaunchPolicy) []launchrouting.Candidate {
	var candidates []launchrouting.Candidate
	for _, t := range p.Targets {
		domain := "claude"
		if strings.HasPrefix(t.Model, "openai-codex/") {
			domain = "codex"
		}
		c := launchrouting.Candidate{Target: launchrouting.Target{
			Backend: p.Backend, Model: t.Model, Quota: launchrouting.QuotaKey{Domain: domain, Account: t.OAuthAccount},
		}}
		if t.FiveHourBelow != 0 {
			c.Gates = append(c.Gates, launchrouting.Gate{Window: launchrouting.FiveHour, Below: t.FiveHourBelow, AllowUnknown: t.AllowUnknown})
		}
		c.Gates = append(c.Gates, launchrouting.Gate{Window: launchrouting.Weekly, Below: t.WeeklyBelow, AllowUnknown: t.AllowUnknown})
		candidates = append(candidates, c)
	}
	return candidates
}

func launchPolicy(task *model.Task, cfg config.Config) (*config.LaunchPolicy, error) {
	if !UsesLaunchPolicy(task, cfg) {
		return nil, nil
	}
	name := resolvedBackendName(task, cfg)
	backend := cfg.Backends[name]
	if strings.TrimSpace(task.Model) != "" {
		return nil, ValidateExplicitModel(name, backend, task.Model)
	}
	if FamilyOf(backend.Command).Kind != backendkind.Pi {
		return nil, fmt.Errorf("launch routing: backend %q must run Pi", name)
	}
	if _, profile := ResolveModel(task, backend, cfg); profile != nil {
		return nil, nil
	}
	if task.Account != "" && task.Account != config.DefaultAccountName {
		return nil, fmt.Errorf("launch routing: a named task account cannot use the default Pi OAuth binding")
	}
	if !plainPiBackend(backend) {
		return nil, fmt.Errorf("launch routing: policy requires a plain Pi executable with no custom prompt flag or backend env_vars")
	}
	return cfg.LaunchRouting.PolicyFor(name)
}

// PreviewLaunchRoute is cache-only. The launch owner may have newer auth or
// usage evidence and may apply a burst reservation; the preview is advisory.
func PreviewLaunchRoute(database *db.DB, task *model.Task, cfg config.Config, now time.Time) (launchrouting.Projection, error) {
	if len(cfg.LaunchRouting.Policies) == 0 {
		return launchrouting.Projection{}, nil
	}
	candidate := *task
	choice := resolveTaskChoiceWith(task.Backend, task.Project, cfg, task.Account, backendtier.ResolveChoicePreview)
	candidate.Backend, candidate.Account = choice.Backend, choice.Account
	if candidate.Account == "" {
		candidate.Account = cfg.ResolveAccount(task.Account, task.Project)
		if task.Account == "" && !cfg.AccountSupports(candidate.Account, cfg.Backends[candidate.Backend].Command) {
			candidate.Account = ""
		}
	}
	p, err := launchPolicy(&candidate, cfg)
	if err != nil || p == nil {
		return launchrouting.Projection{}, err
	}
	telemetry, err := database.LaunchTelemetry()
	if err != nil {
		return launchrouting.Projection{}, err
	}
	auth, err := database.LaunchAuth(p.Backend)
	if err != nil {
		return launchrouting.Projection{}, err
	}
	state := "preview"
	if auth.CheckedAt.IsZero() || auth.CheckedAt.After(now) || now.Sub(auth.CheckedAt) > launchrouting.CacheLifetime {
		state = "preview_auth_unchecked"
	}
	return launchrouting.Projection{Decision: launchrouting.Evaluate(launchCandidates(p), telemetry.Snapshot(auth, now), now), State: state, At: now, Evidence: telemetry.Quotas, TelemetryAt: telemetry.PublishedAt}, nil
}

// LaunchPolicyStatuses uses the same preview contract for policy settings.
func LaunchPolicyStatuses(database *db.DB, cfg config.Config, now time.Time) []launchrouting.PolicyStatus {
	rows := make([]launchrouting.PolicyStatus, 0, len(cfg.LaunchRouting.Policies))
	seen := make(map[string]bool)
	for _, policy := range cfg.LaunchRouting.Policies {
		if seen[policy.Backend] {
			continue
		}
		seen[policy.Backend] = true
		p, err := PreviewLaunchRoute(database, &model.Task{Backend: policy.Backend, Account: config.DefaultAccountName}, cfg, now)
		message := launchrouting.Summary(p)
		if err != nil {
			message = err.Error()
		}
		rows = append(rows, launchrouting.PolicyStatus{Backend: policy.Backend, Message: message, Windows: launchrouting.WindowLines(p, now)})
	}
	return rows
}

func (r *LaunchRouter) prepare(ctx context.Context, task *model.Task, cfg config.Config, resume bool) (*piLaunch, func(bool), error) {
	noop := func(bool) {}
	backendName := resolvedBackendName(task, cfg)
	var p *config.LaunchPolicy
	var err error
	if !resume {
		p, err = launchPolicy(task, cfg)
	}
	if r == nil {
		if err == nil && p != nil {
			err = fmt.Errorf("launch routing: start the Argus daemon to use the Pi policy")
		}
		return nil, noop, err
	}
	if FamilyOf(cfg.Backends[backendName].Command).Kind != backendkind.Pi && err == nil {
		if resume {
			return nil, noop, nil
		}
		return nil, r.trackNativeOrClear(task, cfg, false), nil
	}
	previous, readErr := r.database.LaunchDecision(task.ID)
	if readErr != nil && (p != nil || UsesLaunchPolicy(task, cfg)) {
		return nil, noop, fmt.Errorf("launch routing: could not read last launch")
	}
	wasRouted := previous.State != "failed" && previous.Decision.Target.Backend != "" && previous.Decision.Target.Backend == backendName
	if resume && wasRouted {
		if task.SessionID == "" {
			return nil, noop, ErrResumeUnavailable
		}
		// Do not gate or recheck the prior provider: Pi owns the transcript's
		// current selection, which may differ from the original route.
		launch, err := resolvePiLaunch(cfg.Backends[backendName])
		return launch, noop, err
	}
	if resume || p == nil || err != nil {
		if p == nil && err == nil && !resume {
			return nil, r.trackNativeOrClear(task, cfg, previous.State != ""), nil
		}
		return nil, noop, err
	}
	if r.resumeOnly {
		return nil, noop, fmt.Errorf("launch routing: start the Argus daemon to use the Pi policy")
	}
	launch, err := resolvePiLaunch(cfg.Backends[p.Backend])
	if err != nil {
		return nil, noop, err
	}
	candidates := launchCandidates(p)
	auth := r.checkAndCache(ctx, p.Backend, *launch, candidates)
	if err := ctx.Err(); err != nil {
		return nil, noop, err
	}
	telemetry, err := r.database.LaunchTelemetry()
	if err != nil {
		return nil, noop, fmt.Errorf("launch routing: unable to read daemon quota snapshot")
	}
	now := time.Now()
	snapshot := telemetry.Snapshot(auth, now)
	decision, reservation := r.selectAndReserve(candidates, snapshot, p.UnsettledLimit(), now)
	projection := launchrouting.Projection{Decision: decision, State: "selected", At: now, Evidence: telemetry.Quotas, TelemetryAt: telemetry.PublishedAt}
	msg := launchrouting.Summary(projection)
	uxlog.Log("[launch-routing] task=%s %s", task.ID, msg)
	slog.Info("[launch-routing] launch decision", "task", task.ID, "decision", msg)
	if decision.Target.Backend == "" {
		return nil, noop, fmt.Errorf("launch routing: %s; check Pi OAuth, quota windows and the burst guard, or explicitly pin a model", msg)
	}
	if err := r.database.PutLaunchDecision(task.ID, projection); err != nil {
		r.release(reservation)
		return nil, noop, fmt.Errorf("launch routing: could not persist selection: %w", err)
	}
	launch.model = decision.Target.Model
	return launch, func(success bool) {
		if success {
			projection.State = "applied"
		} else {
			r.release(reservation)
			if wasRouted {
				projection = previous
			} else {
				projection.State = "failed"
			}
		}
		if err := r.database.PutLaunchDecision(task.ID, projection); err != nil {
			slog.Warn("[launch-routing] write launch result failed", "task", task.ID, "error", err)
		}
	}, nil
}

// RefreshLaunchAuth warms the preview cache outside request handling. A launch
// still checks the exact environment immediately before committing.
func (r *LaunchRouter) RefreshLaunchAuth(ctx context.Context, cfg config.Config) {
	if r.resumeOnly {
		return
	}
	for _, p := range cfg.LaunchRouting.Policies {
		if ctx.Err() != nil {
			return
		}
		valid, err := cfg.LaunchRouting.PolicyFor(p.Backend)
		if err != nil || valid == nil {
			continue
		}
		launch, err := resolvePiLaunch(cfg.Backends[p.Backend])
		if err != nil {
			continue
		}
		r.checkAndCache(ctx, p.Backend, *launch, launchCandidates(valid))
	}
}

func (r *LaunchRouter) checkAndCache(ctx context.Context, backend string, launch piLaunch, candidates []launchrouting.Candidate) launchrouting.AuthSnapshot {
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	auth := launchrouting.AuthSnapshot{CheckedAt: time.Now(), Ready: r.check(checkCtx, launch, candidates)}
	uxlog.Log("[launch-routing] auth check backend=%q ready=%d candidates=%d err=%v", backend, len(auth.Ready), len(candidates), checkCtx.Err())
	if ctx.Err() == nil {
		if err := r.database.PutLaunchAuth(backend, auth); err != nil {
			slog.Warn("[launch-routing] write auth readiness cache failed", "backend", backend, "error", err)
		}
	}
	return auth
}

func plainPiBackend(backend config.Backend) bool {
	name := strings.TrimSpace(backend.Command)
	return (name == "pi" || (filepath.IsAbs(name) && filepath.Base(name) == "pi")) &&
		!strings.ContainsAny(name, " \t\r\n") && backend.PromptFlag == "" && len(backend.EnvVars) == 0
}

func resolvePiLaunch(backend config.Backend) (*piLaunch, error) {
	name := strings.TrimSpace(backend.Command)
	// Shell templates, environment overrides and alternate Pi config dirs
	// are not attestable by the stock OAuth check. Reject rather than run
	// that command with a potentially different provider or credential.
	if !plainPiBackend(backend) {
		return nil, fmt.Errorf("launch routing: policy requires a plain Pi executable with no custom prompt flag or backend env_vars")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("launch routing: Pi's default agent directory is unavailable")
	}
	dir := filepath.Join(home, ".pi", "agent")
	if custom := os.Getenv("PI_CODING_AGENT_DIR"); custom != "" && filepath.Clean(custom) != dir {
		return nil, fmt.Errorf("launch routing: Pi's agent directory differs from the attested default")
	}
	exe, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("launch routing: Pi executable not available to the session owner")
	}
	return &piLaunch{executable: exe, agentDir: dir}, nil
}

func checkPiTargets(ctx context.Context, launch piLaunch, candidates []launchrouting.Candidate) []launchrouting.Target {
	allowed := piStockProviders(launch.agentDir)
	if len(allowed) == 0 {
		return nil
	}
	var ready []launchrouting.Target
	base := []string{"--agent-dir", launch.agentDir, "--no-extensions", "--no-approve"}
	list := exec.CommandContext(ctx, launch.executable, append(append([]string(nil), base...), "--list-models")...)
	list.Dir = launch.agentDir
	list.Env = append(piRoutingEnv(os.Environ()), "NO_COLOR=1")
	out, err := list.Output()
	if err != nil {
		return nil
	}
	catalog := piModelIDs(string(out))
	for _, candidate := range candidates {
		t := candidate.Target
		provider, _, _ := strings.Cut(t.Model, "/")
		if !allowed[provider] || !catalog[t.Model] {
			continue
		}
		check := exec.CommandContext(ctx, launch.executable, "--agent-dir", launch.agentDir,
			"auth", "check", "--provider", provider, "--no-refresh", "--json")
		check.Dir = launch.agentDir
		check.Env = list.Env
		if out, err := check.Output(); err == nil && piOAuthReady(out, provider) {
			ready = append(ready, t)
		}
	}
	return ready
}

// The actual exec uses the same authentication inputs as its auth check.
// Strip overrides after backend/sandbox/git env assembly, not before it.
func piRoutingEnv(environ []string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "ANTHROPIC_") || strings.HasPrefix(name, "OPENAI_") || strings.HasPrefix(name, "CODEX_") ||
			name == "CLAUDE_CODE_OAUTH_TOKEN" || name == "PI_CODING_AGENT_DIR" || name == "PI_OFFLINE" {
			continue
		}
		out = append(out, entry)
	}
	return append(out, "PI_OFFLINE=1")
}

func piModelIDs(out string) map[string]bool {
	ids := make(map[string]bool)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && (fields[0] == "anthropic" || fields[0] == "openai-codex") {
			ids[fields[0]+"/"+fields[1]] = true
		}
	}
	return ids
}

func piOAuthReady(data []byte, provider string) bool {
	var result struct{ Status, Provider, AuthType string }
	return json.Unmarshal(data, &result) == nil && result.Status == "ready" && result.Provider == provider && result.AuthType == "oauth"
}

// Custom configuration for either provider could change its endpoint or auth.
// Unrelated models (for example Ollama) are harmless and remain configured.
func piStockProviders(dir string) map[string]bool {
	allowed := map[string]bool{"anthropic": true, "openai-codex": true}
	data, err := os.ReadFile(filepath.Join(dir, "models.json"))
	if os.IsNotExist(err) {
		return allowed
	}
	var models struct{ Providers map[string]json.RawMessage }
	if err != nil || json.Unmarshal(data, &models) != nil {
		return nil
	}
	for provider := range models.Providers {
		delete(allowed, provider)
	}
	return allowed
}

func (r *LaunchRouter) selectAndReserve(candidates []launchrouting.Candidate, s launchrouting.Snapshot, limit int, now time.Time) (launchrouting.Decision, *launchReservation) {
	r.mu.Lock()
	defer r.mu.Unlock()
	counts := make(map[launchrouting.QuotaKey]int)
	kept := r.pending[:0]
	for _, entry := range r.pending {
		if now.Sub(entry.started) >= launchHold || quotaSettled(s.Usage[entry.quota], entry.started, now) {
			continue
		}
		kept = append(kept, entry)
		counts[entry.quota]++
	}
	clear(r.pending[len(kept):])
	r.pending = kept
	s.Busy = make(map[launchrouting.QuotaKey]bool)
	for quota, n := range counts {
		s.Busy[quota] = limit > 0 && n >= limit
	}
	d := launchrouting.Evaluate(candidates, s, now)
	if d.Target.Backend == "" {
		return d, nil
	}
	return d, r.addReservationLocked(d.Target.Quota, now)
}

func quotaSettled(windows map[launchrouting.Window]launchrouting.Observation, since, now time.Time) bool {
	if len(windows) == 0 {
		return false
	}
	for _, w := range windows {
		if w.ObservedAt.Before(since.Add(launchSettle)) || w.ObservedAt.After(now) {
			return false
		}
	}
	return true
}

func (r *LaunchRouter) addReservationLocked(quota launchrouting.QuotaKey, now time.Time) *launchReservation {
	e := &launchReservation{quota: quota, started: now}
	r.pending = append(r.pending, e)
	return e
}

func (r *LaunchRouter) release(entry *launchReservation) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, p := range r.pending {
		if p == entry {
			r.pending[i] = r.pending[len(r.pending)-1]
			r.pending[len(r.pending)-1] = nil
			r.pending = r.pending[:len(r.pending)-1]
			return
		}
	}
}

func (r *LaunchRouter) trackNativeOrClear(task *model.Task, cfg config.Config, hadRoute bool) func(bool) {
	var reservation *launchReservation
	if len(cfg.LaunchRouting.Policies) > 0 && (task.Account == "" || task.Account == config.DefaultAccountName) {
		if backend, err := ResolveBackend(task, cfg); err == nil {
			kind := FamilyOf(backend.Command).Kind
			if (kind == backendkind.Claude || kind == backendkind.Codex) && len(backend.EnvVars) == 0 {
				r.mu.Lock()
				reservation = r.addReservationLocked(launchrouting.QuotaKey{Domain: string(kind), Account: config.DefaultAccountName}, time.Now())
				r.mu.Unlock()
			}
		}
	}
	return func(success bool) {
		if !success && reservation != nil {
			r.release(reservation)
		}
		if success && hadRoute {
			if err := r.database.ClearLaunchDecision(task.ID); err != nil {
				slog.Warn("[launch-routing] clear prior launch failed", "task", task.ID, "error", err)
			}
		}
	}
}
