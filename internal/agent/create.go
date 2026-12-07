package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/lastexchange"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// Attachment is a user-uploaded file to be written into the worktree before
// the agent starts. Name is the sanitized filename (no path components); Data
// is the raw bytes. Saved into <worktree>/.context/<name>.
type Attachment struct {
	Name string
	Data []byte
}

// CreateInput describes a new task to create and start.
//
// Only Name and Project are required. With no backend selection, normal
// project and usage routing apply.
// Rows/Cols default to 24/80 — agents auto-resize when the TUI attaches.
type CreateInput struct {
	Name string
	// DisplayName preserves a caller-facing name when Git adds a suffix to
	// the worktree name. Callers that leave it empty use Git's chosen name.
	DisplayName string
	Prompt      string
	Project     string
	Backend     string // optional; empty = normal routing unless UseDefaultBackend
	Model       string // optional; overrides the backend's default model for this task
	Archetype   string // optional; diligence-profile resolution key (add-diligence-profiles)
	Profile     string // optional; per-spawn profile override — overrides the project's bound profile for this one spawn; empty = use project binding
	BaseBranch  string // optional; overrides projCfg.Branch for this task

	// UseDefaultBackend uses the current global default when Backend is
	// empty, bypassing the project backend but preserving dynamic selection.
	UseDefaultBackend bool

	// BranchNamespace optionally namespaces the created branch as
	// "argus/<namespace>/<name>" instead of "argus/<name>"
	// (add-branch-namespacing). Used for hera-managed worker spawns, where it
	// is the spawning orchestrator's name; empty for plain task creation and
	// root hera-coordinator spawns, which keep the flat form.
	BranchNamespace string

	// SandboxOverride is an optional per-task tri-state override of the resolved
	// sandbox setting (add-task-sandbox-override): "" (inherit the project/global
	// setting), "enabled" (force sandboxed), "disabled" (force unsandboxed).
	// Consulted by ResolveSandboxConfig ahead of task.Sandboxed resolution below.
	SandboxOverride string

	// Account optionally selects the account (config.Accounts name) for this
	// task; empty resolves via project/tier/global default. An unknown name, or an
	// explicit one that does not support the resolved backend
	// (config.AccountSupports), is rejected before any worktree is created; a
	// project/global-default-derived account that does not support it falls
	// back to the default account with a log line.
	Account string
	// AccountRouted preserves provenance when a caller has already selected
	// a validated account through a restricted routing policy. It remains
	// validated as a pin here, but children may route instead of inheriting it.
	AccountRouted bool

	// InheritedAccount marks Account as copied from a parent task (hera
	// coordinator, MCP caller) so an unsupported backend error names it.
	InheritedAccount bool

	// AutoName, when true, fires a fire-and-forget backend rename in a
	// background goroutine after the task is fully created. The DB write
	// is race-guarded: it only overwrites Name if the row's current Name
	// still equals the regex-derived slug. Callers should set this only
	// when Name was string-interpolated from Prompt (not user-typed and
	// not a structured slug like "<src>-fork" worth preserving).
	AutoName bool

	// Attachments are written to <worktree>/.context/<name> after worktree
	// creation but before the session starts, and their paths are appended
	// to Prompt so the agent sees them on first turn.
	Attachments []Attachment

	Rows    uint16          // initial PTY rows (0 → recent pane, otherwise 24)
	Cols    uint16          // initial PTY cols (0 → recent pane, otherwise 80)
	PTYRole db.HeraRoleKind // omitted dimensions use this role's recent TUI pane

	// OnWorktreeCreated runs after the worktree exists but before the task
	// row is persisted. Use this for writing per-worktree context files
	// (e.g. fork-task prompts). If it returns an error, the worktree is
	// removed and CreateAndStart returns the error.
	//
	// Runs on the calling goroutine — typically a background goroutine
	// spawned by the TUI. MUST NOT call tview widget methods or mutate
	// any state that assumes the tview main goroutine; those are data
	// races without QueueUpdateDraw.
	OnWorktreeCreated func(wtPath string) error

	// AfterPersist runs after the task row is persisted (task.ID populated)
	// and the session ID is reserved, but BEFORE the agent session starts. It
	// is the hook hera born-bound spawn uses to insert the role+binding while
	// the task exists but is not yet running — so the worker is bound the
	// instant it exists ("born bound").
	//
	// Contract:
	//   - Returns an error → CreateAndStart runs the unwind chain (removing the
	//     persisted row + worktree) and returns the error. No session is started.
	//   - Returns (cleanup, nil) → cleanup (may be nil) is pushed onto the LIFO
	//     compensating stack, so a LATER failure (runner.Start) also reverts the
	//     hook's own side effects. This is what makes the binding write "one
	//     more compensating step" rather than a non-transactional afterthought.
	//
	// Runs on the calling goroutine; same tview-safety caveat as
	// OnWorktreeCreated (no tview widget calls without QueueUpdateDraw).
	AfterPersist func(task *model.Task) (cleanup func(), err error)

	// BeforeStart runs immediately before runner.Start. Used by the TUI to
	// bump its startGen counter so in-flight tick reconciliations see a new
	// generation.
	//
	// Runs on the calling goroutine (background, not tview main). Same
	// tview-safety caveat as OnWorktreeCreated applies.
	BeforeStart func()

	// AfterStart runs immediately after runner.Start returns, whether or
	// not it succeeded — callers must not assume the session is live when
	// this fires. On failure the unwind chain runs next. Used by the TUI
	// to post-bump startGen so ticks that captured runningIDs mid-RPC
	// skip stale reconciliation.
	//
	// Runs on the calling goroutine (background, not tview main). Same
	// tview-safety caveat as OnWorktreeCreated applies.
	AfterStart func()
}

// TaskRouting is the concrete backend/account decision made for a new task.
// A reserved choice contributes to the burst ledger until its spawn succeeds
// or the caller releases it after a failure.
type TaskRouting struct {
	Backend         string
	Account         string
	AccountRouted   bool
	Step            string
	Reason          string
	ReservedBackend string
	ReservedAccount string
}

// ResolveTaskRouting resolves a new task's concrete backend and account before
// persistence. It refreshes configured usage readings and optionally reserves
// the resulting backend/account pair in the burst ledger. Call from a worker
// goroutine: usage refresh may perform process and filesystem I/O.
func ResolveTaskRouting(input CreateInput, cfg config.Config, reserve bool) (TaskRouting, error) {
	if input.Backend == "" && input.UseDefaultBackend {
		input.Backend = cfg.Defaults.Backend
		if input.Backend == "" {
			uxlog.Log("[routing] create rejected: no global default backend configured")
			return TaskRouting{}, fmt.Errorf("no default backend configured")
		}
	}
	if input.Backend != "" && input.Backend != config.DynamicBackend {
		if _, ok := cfg.Backends[input.Backend]; !ok {
			uxlog.Log("[routing] create rejected unknown backend=%q", input.Backend)
			return TaskRouting{}, fmt.Errorf("backend %q not configured", input.Backend)
		}
	}
	if len(cfg.BackendRouting.Tiers) > 0 {
		backendtier.FreshenBeforeSpawn()
	}
	explicitDefault := input.Account == config.DefaultAccountName && !input.AccountRouted
	projectAccount := cfg.ProjectAccounts[input.Project]
	unpinned := input.AccountRouted || (input.Account == "" && (projectAccount == "" || cfg.ValidateAccount(projectAccount) != nil))
	choice := resolveTaskChoice(input.Backend, input.Project, cfg, input.Account, reserve)
	if choice.Backend == "" {
		return TaskRouting{}, fmt.Errorf("no backend configured")
	}
	routing := TaskRouting{
		Backend:       choice.Backend,
		AccountRouted: unpinned,
		Step:          choice.Step,
		Reason:        choice.Reason,
	}
	reserved := reserve && choice.Backend != ""
	if reserved {
		routing.ReservedBackend = choice.Backend
		routing.ReservedAccount = choice.Account
	}
	resolved := false
	defer func() {
		if reserved && !resolved {
			backendtier.ReleaseSpawn(choice.Backend, choice.Account)
		}
	}()
	if err := ValidateExplicitModel(choice.Backend, cfg.Backends[choice.Backend], input.Model); err != nil {
		uxlog.Log("[model] create rejected backend=%q model=%q", choice.Backend, input.Model)
		return TaskRouting{}, err
	}
	if unpinned && choice.Account != "" && cfg.AccountSupports(choice.Account, cfg.Backends[choice.Backend].Command) {
		input.Account = choice.Account
	}
	account, err := resolveTaskAccount(cfg, input, choice.Backend)
	if err != nil {
		return TaskRouting{}, err
	}
	if account == config.DefaultAccountName && !explicitDefault {
		account = ""
	}
	if reserved && !strings.EqualFold(accountLedgerName(account), accountLedgerName(routing.ReservedAccount)) {
		backendtier.ReleaseSpawn(routing.ReservedBackend, routing.ReservedAccount)
		backendtier.RecordSpawn(routing.ReservedBackend, account)
		routing.ReservedAccount = account
	}
	routing.Account = account
	resolved = true
	return routing, nil
}

// ReleaseTaskRouting rolls back a reserved routing choice after persistence or
// session startup fails.
func ReleaseTaskRouting(routing TaskRouting) {
	if routing.ReservedBackend != "" {
		backendtier.ReleaseSpawn(routing.ReservedBackend, routing.ReservedAccount)
	}
}

// ErrAccount marks a task-creation failure caused by the requested account
// (unknown, misconfigured, or unable to run the backend), so API callers can
// answer 400 instead of 500.
var ErrAccount = errors.New("account")

// resolveTaskAccount resolves and validates the account for a new task on the
// named backend. An explicit selection that cannot run the backend is an
// error, including inherited selections. An unsupported project/global
// default falls back to default. Explicit "default" remains a stored pin.
func resolveTaskAccount(cfg config.Config, input CreateInput, backend string) (string, error) {
	explicit := strings.TrimSpace(input.Account)
	account := cfg.ResolveAccount(explicit, input.Project)
	if err := cfg.ValidateAccount(account); err != nil {
		return "", fmt.Errorf("%w: %w", ErrAccount, err)
	}
	command := cfg.Backends[backend].Command
	if !cfg.AccountSupports(account, command) {
		// Explicit and inherited picks fail loudly: silently running a personal
		// coordinator's worker on the default (work) login is the bug this guards.
		if explicit != "" {
			if input.InheritedAccount {
				return "", fmt.Errorf("%w: inherited account %q does not support backend %q (configure it for that tool or pin the backend)", ErrAccount, account, backend)
			}
			return "", fmt.Errorf("%w: account %q does not support backend %q", ErrAccount, account, backend)
		}
		uxlog.Log("[account] create: default-derived account %q does not support backend %q, using default", account, backend)
		return "", nil
	}
	if account == config.DefaultAccountName {
		if explicit == config.DefaultAccountName {
			return config.DefaultAccountName, nil
		}
		return "", nil
	}
	return account, nil
}

// accountLedgerName normalizes a stored account ("" = default) for comparison.
func accountLedgerName(a string) string {
	if a == "" {
		return config.DefaultAccountName
	}
	return a
}

// CreateAndStart is the single entry point for fully-transactional task
// creation. It performs, in order: resolve project config, create worktree,
// run OnWorktreeCreated hook, persist task row, generate session ID, and
// start the agent session. Each side-effecting step registers a compensating
// cleanup that runs in LIFO order if any later step fails — so a failure
// leaves no orphan worktree, no orphan branch, and no orphan DB row behind.
//
// Callers that need to react to the slow worktree step (e.g. show a spinner)
// should invoke CreateAndStart from a goroutine; its steps are mutex-safe and
// do not require the tview main goroutine.
//
// The returned task has Status=InProgress and AgentPID populated. The session
// is live and ready to be attached to a UI pane.
func CreateAndStart(database *db.DB, runner SessionProvider, input CreateInput) (*model.Task, SessionHandle, error) {
	cfg := database.Config()

	projCfg, ok := cfg.Projects[input.Project]
	if !ok {
		return nil, nil, fmt.Errorf("project %q not found in config", input.Project)
	}
	if projCfg.Path == "" {
		return nil, nil, fmt.Errorf("project %q has no path configured", input.Project)
	}

	// Resolve the backend and account before any side effect so a bad account
	// never leaves a worktree behind. The shared resolver also supplies the
	// inline no-worktree path with this same concrete pair.
	routing, err := ResolveTaskRouting(input, cfg, true)
	if err != nil {
		return nil, nil, err
	}
	backend, account, routed := routing.Backend, routing.Account, routing.AccountRouted
	reservedAccount := routing.ReservedAccount
	reserved := routing.ReservedBackend != ""
	spawned := false
	defer func() {
		if reserved && !spawned {
			ReleaseTaskRouting(TaskRouting{ReservedBackend: backend, ReservedAccount: reservedAccount})
			uxlog.Log("[routing] spawn failed; rolled back reservation backend=%q account=%q", backend, reservedAccount)
		}
	}()
	if reserved && !strings.EqualFold(accountLedgerName(account), accountLedgerName(reservedAccount)) {
		uxlog.Log("[routing] reservation moved backend=%q %q→%q (task runs on %q)", backend, reservedAccount, account, account)
		backendtier.ReleaseSpawn(backend, reservedAccount)
		backendtier.RecordSpawn(backend, account)
		reservedAccount = account
	}
	mode := "pinned"
	if routed {
		mode = "auto"
	}
	uxlog.Log("[routing] account decision mode=%s step=%s backend=%q account=%q routed=%t reason=%s", mode, routing.Step, backend, account, routed, routing.Reason)
	slog.Info("[routing] account decision", "mode", mode, "step", routing.Step, "backend", backend, "account", account, "routed", routed, "reason", routing.Reason)

	// Compensating-action stack: each successful side effect appends an undo
	// closure. unwind runs them LIFO. We run cleanups outside any critical
	// section — any cleanup failure is logged but cannot stop the chain.
	// The triggering label ("runner.Start", "OnWorktreeCreated", …) flows
	// into each cleanup via the unwindTrigger closure variable so per-step
	// error logs carry the trigger context.
	var cleanups []func(trigger string)
	var unwindTrigger string
	unwind := func(label string, cause error) {
		slog.Warn("CreateAndStart: unwinding", "trigger", label, "err", cause)
		unwindTrigger = label
		for i := len(cleanups) - 1; i >= 0; i-- {
			func(fn func(string)) {
				defer func() {
					if r := recover(); r != nil {
						slog.Error("CreateAndStart: unwind step panicked", "trigger", unwindTrigger, "recover", r)
					}
				}()
				fn(unwindTrigger)
			}(cleanups[i])
		}
	}

	// Ownership is fenced before the worktree exists and through persistence/unwind.
	unlockOwnership, err := LockTaskGitOwnership(context.Background(), projCfg.Path)
	if err != nil {
		return nil, nil, err
	}
	defer unlockOwnership()

	// Step 1: create worktree. BaseBranch overrides projCfg.Branch when set —
	// the new-task form lets the user pick a custom start point per task.
	baseBranch := input.BaseBranch
	if baseBranch == "" {
		baseBranch = projCfg.Branch
	}
	wtPath, finalName, branchName, err := CreateWorktree(projCfg.Path, input.Project, input.Name, baseBranch, input.BranchNamespace)
	if err != nil {
		return nil, nil, fmt.Errorf("worktree: %w", err)
	}
	repoPath := projCfg.Path
	cleanups = append(cleanups, func(trigger string) {
		slog.Info("CreateAndStart unwind: remove worktree", "trigger", trigger, "path", wtPath, "branch", branchName)
		RemoveWorktreeAndBranch(wtPath, branchName, repoPath)
	})

	// Step 2a: write user-uploaded attachments into <worktree>/.context/.
	// Done before OnWorktreeCreated so fork-context files (which write into
	// the same dir) can't collide with attachment names by chance.
	attachPaths, err := writeAttachments(wtPath, input.Attachments)
	if err != nil {
		unwind("attachments", err)
		return nil, nil, fmt.Errorf("attachments: %w", err)
	}

	// Step 2b: optional per-worktree hook (e.g. fork context files).
	if input.OnWorktreeCreated != nil {
		if err := input.OnWorktreeCreated(wtPath); err != nil {
			unwind("OnWorktreeCreated", err)
			return nil, nil, fmt.Errorf("worktree hook: %w", err)
		}
	}

	// Append attachment paths to the prompt so the agent sees them on the
	// first turn. Done after the hook so any fork-context preamble appears
	// first in the prompt — fork is the established case.
	prompt := input.Prompt
	if len(attachPaths) > 0 {
		prompt = appendAttachmentList(prompt, attachPaths)
	}

	// Step 3: build task and persist. Resolves through the SAME precedence
	// chain ResolveBackend uses (fix-backend-routing-semantics) — explicit >
	// project.Backend > tiered backend-routing resolver > cfg.Defaults.Backend
	// — rather than blindly stamping cfg.Defaults.Backend, which previously
	// made both the project-level override and the tier list unreachable for
	// any task created with no explicit backend.
	displayName := input.DisplayName
	if displayName == "" {
		displayName = finalName
	}
	task := &model.Task{
		Name:            displayName,
		Status:          model.StatusPending,
		Project:         input.Project,
		Prompt:          prompt,
		Backend:         backend,
		Model:           strings.TrimSpace(input.Model),
		Archetype:       strings.TrimSpace(input.Archetype),
		Profile:         strings.TrimSpace(input.Profile),
		Worktree:        wtPath,
		Branch:          branchName,
		BaseBranch:      baseBranch,
		SandboxOverride: strings.TrimSpace(input.SandboxOverride),
		Account:         account,
		AccountRouted:   routed,
	}
	// Persist sandbox state at creation time so the display reflects the
	// setting active when the task was launched, not the current setting.
	task.Sandboxed = IsTaskSandboxed(task, cfg)

	if prepare := FamilyOf(cfg.Backends[backend].Command).TrustWorktree; prepare != nil && cfg.Agents.TrustWorktrees {
		if err := prepare(task, cfg); err != nil {
			uxlog.Log("[trust] seed failed (continuing) worktree=%q account=%q: %v", wtPath, account, err)
			slog.Warn("[trust] seed failed (continuing)", "worktree", wtPath, "account", account, "err", err)
		} else {
			uxlog.Log("[trust] seeded worktree=%q account=%q", wtPath, account)
			slog.Info("[trust] seeded", "worktree", wtPath, "account", account)
		}
	}

	if err := database.Add(task); err != nil {
		unwind("db.Add", err)
		return nil, nil, fmt.Errorf("db add: %w", err)
	}
	// Capture task ID before registering the cleanup so it cannot drift.
	taskID := task.ID
	cleanups = append(cleanups, func(trigger string) {
		if dErr := database.Delete(taskID); dErr != nil {
			slog.Error("CreateAndStart unwind db.Delete failed", "trigger", trigger, "id", taskID, "err", dErr)
		}
	})

	// Step 4: generate session ID for families that pin it at start;
	// capture-style families recover theirs post-exit.
	if sid := FreshSessionID(task, cfg); sid != "" {
		task.SessionID = sid
		if uErr := database.Update(task); uErr != nil {
			slog.Warn("CreateAndStart: persist session ID failed (continuing)", "id", taskID, "err", uErr)
		}
	}

	// Step 4c: optional post-persist hook (hera born-bound binding write). Runs
	// with a live task ID but before the session starts, so the row + worktree
	// are already on the compensating stack and the hook's own cleanup joins
	// that stack — a later runner.Start failure unwinds the binding too.
	if input.AfterPersist != nil {
		cleanup, hookErr := input.AfterPersist(task)
		if hookErr != nil {
			unwind("AfterPersist", hookErr)
			return nil, nil, fmt.Errorf("after-persist hook: %w", hookErr)
		}
		if cleanup != nil {
			cleanups = append(cleanups, func(trigger string) {
				slog.Info("CreateAndStart unwind: after-persist cleanup", "trigger", trigger, "id", taskID)
				cleanup()
			})
		}
	}

	// Step 5: start session.
	rows := input.Rows
	cols := input.Cols
	if rows == 0 || cols == 0 {
		size, sizeErr := database.InitialPTYSize(input.PTYRole, time.Now())
		if sizeErr != nil {
			slog.Warn("[spawn-size] report read failed; using defaults", "task", task.ID, "err", sizeErr)
		} else if size.Valid() {
			if rows == 0 {
				rows = size.Rows
			}
			if cols == 0 {
				cols = size.Cols
			}
			slog.Info("[spawn-size] using reported pane", "task", task.ID, "role", input.PTYRole, "rows", rows, "cols", cols)
		} else {
			slog.Info("[spawn-size] no recent pane report; using defaults", "task", task.ID)
		}
	}
	if rows == 0 {
		rows = DefaultTermRows
	}
	if cols == 0 {
		cols = DefaultTermCols
	}

	if input.BeforeStart != nil {
		input.BeforeStart()
	}
	priorSessionID := task.SessionID
	sess, err := runner.Start(task, cfg, rows, cols, false)
	if input.AfterStart != nil {
		input.AfterStart()
	}
	if err != nil {
		// ErrStartAmbiguous means the caller's wait was abandoned without
		// hearing back from the daemon — NOT that the daemon-side start
		// definitively failed. The daemon may still finish starting this
		// exact task/worktree in the background (see SessionProvider.Start's
		// contract). Unwinding here would delete the worktree and task row
		// out from under it, which is worse than leaving a Pending task the
		// user can retry. Skip the destructive cleanup; leave the row and
		// worktree in place and surface a distinct, non-alarming error
		// instead. KNOWN GAP: nothing here promotes the task back to
		// InProgress on its own if the daemon-side start does succeed — the
		// user has to notice (task still Pending, worktree intact) and
		// retry; see the fix-ambiguous-start-timeout-unwind openspec change
		// and its daemon-rpc.md gotcha for the disclosed follow-up.
		if errors.Is(err, ErrStartAmbiguous) {
			spawned = true // the daemon may still start it; keep the reservation
			slog.Warn("CreateAndStart: start RPC ambiguous, preserving task/worktree", "id", taskID, "err", err)
			return nil, nil, fmt.Errorf("start session: daemon has not confirmed yet — task and worktree preserved, retry manually once the daemon responds: %w", err)
		}
		unwind("runner.Start", err)
		return nil, nil, fmt.Errorf("start session: %w", err)
	}

	spawned = true

	// Step 6: flip to InProgress and record PID. Happens after AfterStart so
	// startGen is already post-bumped by the time any tick can observe the
	// status change.
	task.SetStatus(model.StatusInProgress)
	task.StartedAt = time.Now()
	task.AgentPID = sess.PID()
	committed, uErr := database.RecordInitialSession(taskID, task.AgentPID, priorSessionID, task.SessionID)
	if uErr != nil {
		slog.Warn("CreateAndStart: persist InProgress failed (session is running)", "id", taskID, "err", uErr)
	} else {
		task.Name = committed.Name
		task.Status = committed.Status
		task.Archived = committed.Archived
		task.StartedAt = committed.StartedAt
		task.EndedAt = committed.EndedAt
		task.AgentPID = committed.AgentPID
		task.SessionID = committed.SessionID
	}

	slog.Info("task created and started", "id", taskID, "name", task.Name, "project", input.Project, "pid", sess.PID())

	// Fire-and-forget backend rename. Runs after the task is live so a slow
	// or failing LLM call cannot block task startup. The goroutine is
	// race-guarded — if the user manually renames before the model returns,
	// the rename is skipped.
	if input.AutoName && task.Name == displayName {
		// Without the marker: it would leak into the generated name.
		go runAutoRenameForTask(database, *task, strings.TrimPrefix(input.Prompt, lastexchange.SystemTurnPrefix), cfg)
	}

	return task, sess, nil
}

// AttachmentsDir is the worktree-relative directory where uploaded attachments
// are written. Same dir used by fork-context, which is fine — names are
// disambiguated by the API layer (see SaveAttachments).
const AttachmentsDir = ".context"

// writeAttachments saves each attachment under <wtPath>/.context/<name> and
// returns worktree-relative paths (with leading "./") suitable for embedding
// in a prompt. Names are sanitized by the caller before this is called; we
// still defend with filepath.Base to refuse path traversal.
//
// Within a single batch, duplicate names are auto-suffixed (foo.png,
// foo-1.png, foo-2.png, …) so a client uploading two same-named files
// never silently clobbers the first.
func writeAttachments(wtPath string, atts []Attachment) ([]string, error) {
	if len(atts) == 0 {
		return nil, nil
	}
	dir := filepath.Join(wtPath, AttachmentsDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", dir, err)
	}
	paths := make([]string, 0, len(atts))
	used := make(map[string]bool, len(atts))
	for _, a := range atts {
		name := filepath.Base(a.Name)
		if name == "" || name == "." || name == ".." {
			return nil, fmt.Errorf("invalid attachment name %q", a.Name)
		}
		name = uniqueAttachmentName(used, name)
		used[name] = true
		dst := filepath.Join(dir, name)
		// Name is filepath.Base'd above; dst stays under dir.
		if err := os.WriteFile(dst, a.Data, 0o600); err != nil { //nolint:gosec // path validated
			return nil, fmt.Errorf("write %s: %w", dst, err)
		}
		paths = append(paths, "./"+AttachmentsDir+"/"+name)
	}
	return paths, nil
}

// uniqueAttachmentName returns name unchanged if not already in `used`; else
// suffixes with -1, -2, … before the extension until a free slot is found.
// Caller must add the returned name to `used`.
func uniqueAttachmentName(used map[string]bool, name string) string {
	if !used[name] {
		return name
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		candidate := fmt.Sprintf("%s-%d%s", base, i, ext)
		if !used[candidate] {
			return candidate
		}
	}
	// Fall back to original; the disk-write step will fail or clobber, but
	// at this point the user is on a 1000-collision pathological input.
	return name
}

// appendAttachmentList appends a human-readable list of attachment paths to
// the prompt so the agent sees them on the first turn. Returns the prompt
// unchanged when paths is empty.
func appendAttachmentList(prompt string, paths []string) string {
	if len(paths) == 0 {
		return prompt
	}
	var b strings.Builder
	if prompt != "" {
		b.WriteString(prompt)
		if !strings.HasSuffix(prompt, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("Attached files:\n")
	for _, p := range paths {
		b.WriteString("- ")
		b.WriteString(p)
		b.WriteString("\n")
	}
	return b.String()
}

// FreshSessionID returns the session ID a freshly (re)started task should be
// launched with: a newly minted UUID when the task's resolved backend family
// pins its ID at start (`--session-id`, e.g. Claude), else "" so capture-style
// families (Codex, ...) recover theirs after exit. Shared by CreateAndStart
// step 4 and the recycle restart so the two cannot drift: BuildCmd never mints
// an ID itself, so clearing without re-minting leaves a pin-style session
// running with no resumable ID.
func FreshSessionID(task *model.Task, cfg config.Config) string {
	if resolved, err := ResolveBackend(task, cfg); err == nil && FamilyOf(resolved.Command).PinsSessionID {
		return model.GenerateSessionID()
	}
	return ""
}
