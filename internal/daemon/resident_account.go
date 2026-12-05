package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

// Automatic account switch tuning (add-resident-account-switch). Vars so tests
// can shorten them.
var (
	// residentSwitchConfirmTicks is how many consecutive ticks (about 10s) the
	// depleted-and-idle condition must hold before the resident is moved.
	residentSwitchConfirmTicks = 2
	// residentSwitchCooldown is the minimum gap between automatic switches. It
	// is persisted (db.ResidentLastAutoSwitch) so a daemon bounce keeps it.
	residentSwitchCooldown = 10 * time.Minute
)

// residentMover is the slice of the session runner a resident account move
// needs (agent.SessionRunner satisfies it).
type residentMover interface {
	Get(taskID string) agent.SessionHandle
	KickRerender(task *model.Task, cfg config.Config, rows, cols uint16) error
	Recycle(task *model.Task, cfg config.Config, rows, cols uint16) error
	HasPendingRestart(taskID string) bool
}

// storedResidentAccount maps an account name to the stored form ("" = default).
func storedResidentAccount(name string) string {
	if name == config.DefaultAccountName {
		return ""
	}
	return name
}

// effectiveResidentAccount is the account a (re)start runs on. A start that
// resumes an existing conversation (task.SessionID set) keeps task.Account here:
// start() has already re-picked it through the move core (repickAtRestart), which
// copies the transcript so the conversation follows. Only a fresh start with no
// conversation yet picks per resident.accounts. Returned in stored form
// ("" = default).
func (m *residentManager) effectiveResidentAccount(task *model.Task, cfg config.Config, _ string) string {
	if task.SessionID != "" {
		return task.Account
	}
	cur := ""
	if task.Account != "" {
		cur = agent.NormalizeAccount(task.Account)
	}
	picked, notes := agent.ResidentStartAccount(cfg, cur, agent.AccountUsage(cfg), m.now())
	for _, n := range notes {
		residentLog("[resident] accounts list: %s", n)
	}
	return storedResidentAccount(picked)
}

// MoveAccount is the manual resident account move (RPC). It refuses a busy
// session unless force is set. A manual move is a one-time escape hatch: the
// restart it performs does not re-pick (persisted manual_move_pending flag), but
// the next restart or recycle does.
func (m *residentManager) MoveAccount(account string, force bool) (agent.AccountMoveResult, error) {
	cfg := m.cfgFn()
	if !cfg.Resident.Enabled {
		return agent.AccountMoveResult{}, errors.New("the resident is not enabled")
	}
	if m.mover == nil {
		return agent.AccountMoveResult{}, errors.New("account moves are not available")
	}
	task, err := m.db.ResidentTask()
	if err != nil {
		return agent.AccountMoveResult{}, err
	}
	if task == nil {
		return agent.AccountMoveResult{}, errors.New("the resident has not started yet")
	}
	by := db.OverrideByManual
	if strings.TrimSpace(account) == agent.AutoMoveTarget {
		by = db.OverrideByFollow
	}
	// Persist "this move's own restart must not re-pick" before the move, so a
	// daemon bounce or a long restart backoff cannot lose it.
	if err := m.db.SetMeta(task.ID, db.ResidentMetaNamespace, db.MetaKeyManualMovePending, "1"); err != nil {
		return agent.AccountMoveResult{}, fmt.Errorf("record manual move: %w", err)
	}
	_, res, err := agent.MoveResidentAccount(m.db, m.mover, agent.AccountMoveInput{TaskID: task.ID, Account: account, Force: force}, agent.ResidentMoveOpts{By: by, Cfg: &cfg})
	m.mu.Lock()
	m.switchTicks = 0
	m.mu.Unlock()
	if err != nil && !errors.Is(err, agent.ErrAccountMoveRestartUnknown) {
		residentLog("[resident] manual account move to %q refused: %v", account, err)
		m.clearManualPending(task.ID)
		return res, err
	}
	// A dead or crash-looping resident launches on the picked account promptly
	// instead of waiting out the restart backoff.
	m.mu.Lock()
	m.failures = 0
	m.nextAttempt = time.Time{}
	m.mu.Unlock()
	residentLog("[resident] manual account move %s to %s by=%s resumed=%t started=%t", res.From, res.To, by, res.Resumed, res.Started)
	return res, err
}

// setSwitchTicks updates the tick-loop counter under the manager mutex (MoveAccount
// runs on the RPC goroutine).
func (m *residentManager) setSwitchTicks(n int) {
	m.mu.Lock()
	m.switchTicks = n
	m.mu.Unlock()
}

func (m *residentManager) bumpSwitchTicks() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.switchTicks++
	return m.switchTicks
}

// noneUsableEpisode reads the persisted "board item posted" flag once, then
// serves it from memory.
func (m *residentManager) noneUsableEpisode(taskID string) bool {
	m.mu.Lock()
	loaded, v := m.noneLoaded, m.noneEligible
	m.mu.Unlock()
	if loaded {
		return v
	}
	posted := m.metaValues(taskID)[db.MetaKeyNoneUsablePosted] == "1"
	m.mu.Lock()
	m.noneLoaded, m.noneEligible = true, posted
	m.mu.Unlock()
	return posted
}

// setNoneUsableEpisode records the episode flag in memory and, when it changed,
// in task_meta.
func (m *residentManager) setNoneUsableEpisode(taskID string, posted bool) {
	was := m.noneUsableEpisode(taskID)
	m.mu.Lock()
	m.noneEligible = posted
	m.mu.Unlock()
	if was == posted {
		return
	}
	val := "0"
	if posted {
		val = "1"
	}
	if err := m.db.SetMeta(taskID, db.ResidentMetaNamespace, db.MetaKeyNoneUsablePosted, val); err != nil {
		residentLog("[resident] persisting none-usable episode flag failed: %v", err)
	}
}

// maybeAutoSwitch moves the RUNNING resident along its resident.accounts list:
// off a depleted account to the next usable one (urgent), or onto the list when
// its account is no longer allowed. It never moves a healthy session back up to
// a preferred account that recovered: that happens only at the next restart
// (repickAtRestart / repickForRecycle). It runs from tick with a live session.
// See the resident-agent spec. The rate-limit menu's needs-input state does not
// block an URGENT move; the off-list move also needs a quiet session (no pending
// prompt, no unsent draft).
func (m *residentManager) maybeAutoSwitch(task *model.Task, cfg config.Config, sess agent.SessionHandle) {
	if !cfg.Resident.AutoSwitchAccount || m.mover == nil {
		m.setSwitchTicks(0)
		m.setNoneUsableEpisode(task.ID, false)
		return
	}
	now := m.now()
	cur := agent.NormalizeAccount(task.Account)
	// A manual pick only exempts the running session from the off-list rule, and
	// only while the resident is still on the account the human picked.
	manual := m.manualHold(task.ID, cur)
	usage := agent.AccountUsage(cfg)
	dec := agent.DecideResidentAccount(cfg, cur, manual, usage, now)
	if dec.Target == "" && !dec.NoneUsable {
		m.setSwitchTicks(0)
		m.setNoneUsableEpisode(task.ID, false)
		return
	}
	if manual && (dec.Reason == agent.ResidentMoveSignedOut || dec.Reason == agent.ResidentMoveDuplicate) && m.holdForRecheck(task.ID, cur, cfg) {
		m.setSwitchTicks(0)
		return
	}
	quiet := dec.Urgent || dec.NoneUsable || (!m.waiting(task.ID) && !m.hasDraft(sess))
	if !quiet || !m.sessionIdle(task.ID, sess, now) || m.runner.HasPendingRestart(task.ID) || m.recycling(task.ID) || agent.AccountMoveInFlight(task.ID) {
		m.setSwitchTicks(0)
		return
	}
	if m.bumpSwitchTicks() < residentSwitchConfirmTicks {
		return
	}
	if last := m.db.ResidentLastAutoSwitch(task.ID); !last.IsZero() && now.Sub(last) < residentSwitchCooldown {
		return
	}
	if dec.NoneUsable {
		if !m.noneUsableEpisode(task.ID) {
			m.setNoneUsableEpisode(task.ID, true)
			residentLog("[resident] auto switch from %s refused: every account in resident.accounts is depleted, signed out, or sharing another account's login (%s)", cur, usageSummary(usage[cur], now))
			m.postBoard(task, "fyi",
				fmt.Sprintf("%s cannot run on any listed account", cfg.Resident.Name),
				fmt.Sprintf("Account %s cannot run turns (%s) and every other account in resident.accounts is depleted, signed out, or sharing another account's login too. It will move automatically as soon as one recovers.", cur, usageSummary(usage[cur], now)))
		}
		return
	}
	_, res, err := agent.MoveResidentAccount(m.db, m.mover, agent.AccountMoveInput{TaskID: task.ID, Account: dec.Target, Force: true}, agent.ResidentMoveOpts{By: db.OverrideByAuto, Cfg: &cfg})
	if err != nil && !errors.Is(err, agent.ErrAccountMoveRestartUnknown) {
		residentLog("[resident] auto switch %s -> %s (%s) failed: %v", cur, dec.Target, dec.Reason, err)
		return
	}
	m.setSwitchTicks(0)
	m.setNoneUsableEpisode(task.ID, false)
	residentLog("[resident] auto switched account %s to %s reason=%s (%s) resumed=%t started=%t restartErr=%v", res.From, res.To, dec.Reason, usageSummary(usage[cur], now), res.Resumed, res.Started, err)
	conv := "Your conversation carried over."
	if !res.Resumed {
		conv = "Your conversation did not carry over."
	}
	m.announceMove(task, cfg, dec.Reason, res.From, res.To, usage[cur], now, conv, true)
}

// announceMove tells Solo (an [argus] turn, when send is set) and the human (an
// fyi board item) about an automatic account move. conv is the sentence about
// whether the conversation came along.
func (m *residentManager) announceMove(task *model.Task, cfg config.Config, reason, from, to string, rd usagebudget.Reading, now time.Time, conv string, send bool) {
	text, subject, body := residentMoveNotice(cfg, reason, from, to, rd, now, conv)
	if send {
		if serr := m.Send(text, fmt.Sprintf("account-switch-%d", now.UnixNano())); serr != nil {
			residentLog("[resident] account switch notice to resident failed: %v", serr)
		}
	}
	m.postBoard(task, "fyi", subject, body)
}

// residentMoveNotice words the notice for a move reason. text is the turn for
// Solo (or a seed-prompt paragraph); subject and body are the board item.
func residentMoveNotice(cfg config.Config, reason, from, to string, rd usagebudget.Reading, now time.Time, conv string) (text, subject, body string) {
	name := cfg.Resident.Name
	when := now.Format(time.RFC822)
	switch reason {
	case agent.ResidentMoveDepleted:
		text = fmt.Sprintf("You were switched from account %s to %s because %s hit its usage limit. %s Continue whatever you were doing.", from, to, from, conv)
		subject = fmt.Sprintf("%s switched accounts: %s to %s", name, from, to)
		body = fmt.Sprintf("%s hit its usage limit (%s), so %s was moved to %s at %s. %s", from, usageSummary(rd, now), name, to, when, conv)
	case agent.ResidentMoveSignedOut:
		text = fmt.Sprintf("You were switched from account %s to %s because %s is signed out. %s Continue whatever you were doing.", from, to, from, conv)
		subject = fmt.Sprintf("%s switched accounts: %s to %s", name, from, to)
		body = fmt.Sprintf("%s is signed out of Claude Code, so %s was moved to %s at %s. Run /login for %s to use it again. %s", from, name, to, when, from, conv)
	case agent.ResidentMoveDuplicate:
		text = fmt.Sprintf("You were switched from account %s to %s because %s is signed in to the same Claude login as another account. %s Continue whatever you were doing.", from, to, from, conv)
		subject = fmt.Sprintf("%s switched accounts: %s to %s", name, from, to)
		other := agent.AccountDuplicateOf(from)
		if other == "" {
			// The identity check changed between the decision and this notice.
			other = "another account"
		}
		body = fmt.Sprintf("%s is signed in to the same Claude login as %s, so %s was moved to %s at %s. Run /login for %s with its own account to use it again. %s", from, other, name, to, when, from, conv)
	case agent.ResidentMoveBackUp:
		text = fmt.Sprintf("On restart you were moved from account %s back to %s, your preferred account, because it has usage available again. %s Continue whatever you were doing.", from, to, conv)
		subject = fmt.Sprintf("%s moved back to %s", name, to)
		body = fmt.Sprintf("%s has usage available again, so %s was moved from %s back to it at %s as part of a restart. %s", to, name, from, when, conv)
	default:
		text = fmt.Sprintf("You were moved from account %s to %s because %s is no longer in your account list. %s Continue whatever you were doing.", from, to, from, conv)
		subject = fmt.Sprintf("%s moved accounts: %s to %s", name, from, to)
		body = fmt.Sprintf("%s is no longer in resident.accounts, so %s was moved to %s at %s. %s", from, name, to, when, conv)
	}
	return text, subject, body
}

// manualHold reports whether the resident's account was chosen by a manual move
// and it is still on that account. It only exempts the RUNNING session from the
// off-list move (so the human's escape hatch is not undone seconds later); a
// restart re-picks regardless.
func (m *residentManager) manualHold(taskID, cur string) bool {
	ov, ok, err := m.db.ResidentAccountOverride(taskID)
	return err == nil && ok && ov.By == db.OverrideByManual && ov.Account == cur
}

// holdForRecheck reports whether the automatic switch must wait because the
// account the human just moved the resident onto is flagged signed out or
// duplicate, and that flag has not been re-checked since the move. The first
// call starts the re-check in the background; once it finishes, the next
// decision uses the fresh health (fix-unreadable-account-routing).
func (m *residentManager) holdForRecheck(taskID, cur string, cfg config.Config) bool {
	ov, ok, err := m.db.ResidentAccountOverride(taskID)
	if err != nil || !ok {
		return false
	}
	key := ov.At + "|" + cur
	m.mu.Lock()
	switch key {
	case m.recheckDone:
		m.mu.Unlock()
		return false
	case m.recheckRunning:
		m.mu.Unlock()
		return true
	}
	m.recheckRunning = key
	recheck := m.recheck
	ctx := m.bgCtx
	m.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	if recheck == nil {
		recheck = usagebudget.RecheckAccount
	}
	residentLog("[resident] %s was picked by hand but is flagged unusable; re-checking it before any automatic switch", cur)
	// No outer deadline: the probe caps itself at 45s, and waiting behind a
	// scheduled round's probes must not burn the re-check's budget. It stops
	// with the daemon (bgCtx).
	go func() {
		recheck(ctx, cfg, cur)
		m.finishRecheck(key)
		state := string(usagebudget.AccountHealth(storedResidentAccount(cur)).State)
		if state == "" {
			state = "ok"
		}
		residentLog("[resident] re-check of %s finished: health %s", cur, state)
	}()
	return true
}

// finishRecheck records that the re-check for key finished. Only the current
// move's re-check records its result: a stale one finishing late must not
// clobber a newer move's state.
func (m *residentManager) finishRecheck(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.recheckRunning == key {
		m.recheckRunning, m.recheckDone = "", key
	}
}

// clearManualPending drops the persisted own-restart flag.
func (m *residentManager) clearManualPending(taskID string) {
	if err := m.db.SetMeta(taskID, db.ResidentMetaNamespace, db.MetaKeyManualMovePending, "0"); err != nil {
		residentLog("[resident] clearing manual move flag failed: %v", err)
	}
}

// takeManualPending reports whether the restart now beginning is the one a manual
// move itself caused, and consumes the flag (exactly once).
func (m *residentManager) takeManualPending(taskID string) bool {
	if m.metaValues(taskID)[db.MetaKeyManualMovePending] != "1" {
		return false
	}
	m.clearManualPending(taskID)
	return true
}

// beginRestart is the restart-time bookkeeping every start and recycle runs once
// before it picks an account. It consumes the manual-move flag and reports
// whether this restart is the manual move's own (which must not re-pick). Any
// OTHER restart ends a manual pick's exemption from the off-list rule, even when
// the re-pick stays put, so a manual pick of an off-list account can never pin
// Solo there after a later restart.
func (m *residentManager) beginRestart(task *model.Task) (own bool) {
	if m.takeManualPending(task.ID) {
		return true
	}
	if m.manualHold(task.ID, agent.NormalizeAccount(task.Account)) {
		if err := m.db.ClearResidentAccountOverride(task.ID); err != nil {
			residentLog("[resident] clearing manual marker at restart failed: %v", err)
		}
	}
	return false
}

// restartDecision is the restart-time re-pick for a resident with a conversation
// or a recycle in front of it. A move-up is allowed only when the automatic
// switch cooldown is not running, which also keeps a move's own restart from
// bouncing the resident again. Disabled auto-switch re-picks nothing.
func (m *residentManager) restartDecision(task *model.Task, cfg config.Config) agent.ResidentDecision {
	if !cfg.Resident.AutoSwitchAccount || m.mover == nil {
		return agent.ResidentDecision{}
	}
	now := m.now()
	cur := agent.NormalizeAccount(task.Account)
	last := m.db.ResidentLastAutoSwitch(task.ID)
	allowUp := last.IsZero() || now.Sub(last) >= residentSwitchCooldown
	dec := agent.DecideResidentRestartAccount(cfg, cur, allowUp, agent.AccountUsage(cfg), now)
	if dec.Target == cur {
		return agent.ResidentDecision{}
	}
	return dec
}

// repickAtRestart re-evaluates the account when a resuming resident starts
// (cold start, restart after an exit or crash): a better account is reached
// through the move core, which copies the transcript, so the conversation
// resumes there. The row is updated in place; a failed move keeps the current
// account.
func (m *residentManager) repickAtRestart(task *model.Task, cfg config.Config) {
	dec := m.restartDecision(task, cfg)
	if dec.Target == "" {
		return
	}
	cur := agent.NormalizeAccount(task.Account)
	now := m.now()
	_, res, err := agent.MoveResidentAccount(m.db, m.mover, agent.AccountMoveInput{TaskID: task.ID, Account: dec.Target, Force: true}, agent.ResidentMoveOpts{By: db.OverrideByAuto, Cfg: &cfg})
	if err != nil && !errors.Is(err, agent.ErrAccountMoveRestartUnknown) {
		residentLog("[resident] restart re-pick %s -> %s (%s) failed, staying: %v", cur, dec.Target, dec.Reason, err)
		return
	}
	fresh, ferr := m.db.ResidentTask()
	if ferr != nil || fresh == nil {
		residentLog("[resident] reload resident after restart re-pick failed: %v", ferr)
		return
	}
	task.Account, task.SessionID = fresh.Account, fresh.SessionID
	m.setSwitchTicks(0)
	m.setNoneUsableEpisode(task.ID, false)
	residentLog("[resident] restart re-pick moved %s to %s reason=%s resumed=%t", cur, dec.Target, dec.Reason, res.Resumed)
	conv := "Your conversation carried over."
	if !res.Resumed {
		conv = "Your conversation did not carry over."
	}
	m.announceMove(task, cfg, dec.Reason, cur, dec.Target, agent.AccountUsage(cfg)[cur], now, conv, true)
}

// repickForRecycle re-evaluates the account when the resident is recycled. A
// recycle starts a brand-new conversation, so there is no transcript to copy:
// the account is just set (marker by=auto, cooldown stamped) on the task the
// recycle is about to relaunch. It returns a paragraph for the new session's seed
// prompt (it cannot be sent as a turn: the outgoing session is about to be
// killed) and posts the board item. Empty means the account did not change.
func (m *residentManager) repickForRecycle(task *model.Task) string {
	cfg := m.cfgFn()
	if m.beginRestart(task) {
		return ""
	}
	dec := m.restartDecision(task, cfg)
	if dec.Target == "" || !residentAccountUsable(cfg, task.Backend, storedResidentAccount(dec.Target)) {
		return ""
	}
	cur := agent.NormalizeAccount(task.Account)
	ov := db.ResidentAccountOverride{Account: dec.Target, By: db.OverrideByAuto}
	if err := m.db.SetResidentAccountMove(task.ID, storedResidentAccount(dec.Target), task.SessionID, ov); err != nil {
		residentLog("[resident] recycle re-pick %s -> %s failed, staying: %v", cur, dec.Target, err)
		return ""
	}
	task.Account = storedResidentAccount(dec.Target)
	now := m.now()
	residentLog("[resident] recycle re-pick moved %s to %s reason=%s", cur, dec.Target, dec.Reason)
	conv := "This is a fresh session, so there is no earlier conversation to carry over."
	text, _, _ := residentMoveNotice(cfg, dec.Reason, cur, dec.Target, agent.AccountUsage(cfg)[cur], now, conv)
	m.announceMove(task, cfg, dec.Reason, cur, dec.Target, agent.AccountUsage(cfg)[cur], now, conv, false)
	return "[argus] " + text
}

// sessionIdle reports whether the resident is parked: raw output quiet, or (for
// a session that keeps repainting while it waits, e.g. Claude Code's "Continuing
// automatically ... Esc to cancel" usage-limit wait) its emulated screen stable
// with no working affordance. Force is passed to the move only after this
// check, so the move's own busy refusal (raw idle only) cannot block a switch
// off a limit-parked session.
func (m *residentManager) sessionIdle(taskID string, sess agent.SessionHandle, now time.Time) bool {
	if cs, ok := sess.(agent.ContentIdleSession); ok {
		return m.idleTracker.IsIdle(taskID, cs, now)
	}
	return sess.IsIdle()
}

// postBoard puts an item on the resident coordinator's human board; failures
// are logged, never fatal (the switch itself already happened).
func (m *residentManager) postBoard(task *model.Task, kind, subject, body string) {
	orch, err := m.db.EnsureResidentOrchestrator(task.ID)
	if err != nil {
		residentLog("[resident] board post skipped: orchestrator: %v", err)
		return
	}
	roles, err := m.db.ListHeraRolesByKind(orch.ID, db.HeraKindCoordinator)
	if err != nil || len(roles) == 0 {
		residentLog("[resident] board post skipped: coordinator role (err=%v)", err)
		return
	}
	// System notices repeat (every depletion episode, every move); refresh an
	// open item with the same subject instead of stacking duplicates.
	if _, err := m.board.PostOrRefreshHeraBoardItem(roles[0].ID, kind, subject, body); err != nil {
		residentLog("[resident] board post failed: %v", err)
	}
}

func usageSummary(r usagebudget.Reading, now time.Time) string {
	five, week := usagebudget.LiveWindows(r, now)
	var parts []string
	if five != nil {
		parts = append(parts, fmt.Sprintf("5-hour %.0f%%", five.Percentage))
	}
	if week != nil {
		parts = append(parts, fmt.Sprintf("weekly %.0f%%", week.Percentage))
	}
	if len(parts) == 0 {
		return "no live reading"
	}
	return strings.Join(parts, ", ")
}

// hasDraft reports an unsent composer draft on the resident's screen. Unknown
// (not Claude's composer, or no marker on screen) reads as no draft, so it can
// never block a move forever.
func (m *residentManager) hasDraft(sess agent.SessionHandle) bool {
	if m.draftFn != nil {
		return m.draftFn(sess)
	}
	cs, ok := sess.(agent.ContentIdleSession)
	if !ok {
		return false
	}
	cols, rows := cs.PTYSize()
	tail := agent.SubstantiveTail(cs.RecentOutputTail, 64*1024, agent.NeedsInputMaxExpandBytes)
	m.draftMu.Lock()
	defer m.draftMu.Unlock()
	draft, found := m.draftView.InputDraft(tail, cols, rows)
	return found && strings.TrimSpace(draft) != ""
}

// residentAccountUsable is the check BuildCmd applies at spawn: the stored
// account must exist and support the resident's backend, or the spawn is refused
// (never silently run on another login).
func residentAccountUsable(cfg config.Config, backend, stored string) bool {
	b, ok := cfg.Backends[backend]
	return ok && cfg.ValidateAccount(stored) == nil && cfg.AccountSupports(stored, b.Command)
}

// recoverInvalidAccount handles a resuming resident whose stored account was
// removed from config.toml or lost its Claude login directory: BuildCmd would
// refuse every spawn forever, and the tick only runs for a live session. It
// moves the resident onto the list's first usable account through the normal
// move core (transcript copy, marker with by=auto, cooldown stamp), then tells
// Solo and posts a board item. When the old account's storage can no longer be
// resolved the conversation cannot be copied; Solo starts fresh on the new
// account and is told so. Returns false when the start must be abandoned.
func (m *residentManager) recoverInvalidAccount(task *model.Task, cfg config.Config, backend string) bool {
	from := agent.NormalizeAccount(task.Account)
	target, notes := agent.ResidentStartAccount(cfg, "", agent.AccountUsage(cfg), m.now())
	for _, n := range notes {
		residentLog("[resident] accounts list: %s", n)
	}
	if !residentAccountUsable(cfg, backend, storedResidentAccount(target)) {
		m.postNoneUsableOnce(task, cfg, fmt.Sprintf("account %s is gone and no account in resident.accounts can run the resident", from))
		m.failStart(fmt.Sprintf("account %q is no longer valid and no listed account can run the resident", from))
		return false
	}
	residentLog("[resident] stored account %s is no longer valid; moving to %s", from, target)
	carried := false
	_, res, err := agent.MoveResidentAccount(m.db, m.mover, agent.AccountMoveInput{TaskID: task.ID, Account: target, Force: true}, agent.ResidentMoveOpts{By: db.OverrideByAuto, Cfg: &cfg})
	switch {
	case err == nil || errors.Is(err, agent.ErrAccountMoveRestartUnknown):
		carried = res.Resumed
	default:
		// The old account's storage is unresolvable, so the transcript cannot be
		// copied: persist the new account with no conversation and start fresh.
		residentLog("[resident] move off invalid account %s failed (%v); starting fresh on %s", from, err, target)
		ov := db.ResidentAccountOverride{Account: target, By: db.OverrideByAuto}
		if perr := m.db.SetResidentAccountMove(task.ID, storedResidentAccount(target), "", ov); perr != nil {
			m.failStart(fmt.Sprintf("persist account recovery: %v", perr))
			return false
		}
	}
	fresh, err := m.db.ResidentTask()
	if err != nil || fresh == nil {
		m.failStart(fmt.Sprintf("reload resident after account recovery: %v", err))
		return false
	}
	task.Account, task.SessionID = fresh.Account, fresh.SessionID
	text := fmt.Sprintf("You were moved from account %s to %s because %s is no longer a valid Claude account. ", from, target, from)
	body := fmt.Sprintf("Account %s is no longer valid (removed from config or no Claude login), so %s was moved to %s at %s. ", from, cfg.Resident.Name, target, m.now().Format(time.RFC822))
	if carried {
		text += "Your conversation carried over. Continue whatever you were doing."
		body += "The conversation carried over."
	} else {
		text += "Your previous conversation could not be carried over, so you are starting fresh: reread your memory folder for open loops and continue."
		body += "The old account's storage was unavailable, so the conversation could NOT be carried over; Solo restarted fresh."
	}
	residentLog("[resident] recovered from invalid account %s -> %s carried=%t", from, target, carried)
	if serr := m.Send(text, fmt.Sprintf("account-recover-%d", m.now().UnixNano())); serr != nil {
		residentLog("[resident] account recovery notice to resident failed: %v", serr)
	}
	m.postBoard(task, "fyi", fmt.Sprintf("%s moved accounts: %s to %s", cfg.Resident.Name, from, target), body)
	return true
}

// postNoneUsableOnce posts the "nothing can run the resident" decision item once
// per episode (persisted flag shared with the depleted case).
func (m *residentManager) postNoneUsableOnce(task *model.Task, cfg config.Config, why string) {
	if m.noneUsableEpisode(task.ID) {
		return
	}
	m.setNoneUsableEpisode(task.ID, true)
	m.postBoard(task, "decision", fmt.Sprintf("%s cannot start: no usable account", cfg.Resident.Name), why+". Fix resident.accounts or the account config; it will restart automatically.")
}
