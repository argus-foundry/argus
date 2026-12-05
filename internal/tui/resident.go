package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	heramodel "github.com/argus-foundry/argus/internal/hera/model"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/tui/modal"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/usagebudget"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// residentReturn generalizes the agent-view cross-tab hop. Snapshots are UI
// goroutine owned and recorded AFTER switchTab, which clears prior hops.
type residentReturn struct {
	tab            widget.Tab
	mode           viewMode
	taskID         string
	zen            bool
	agentFocus     agentFocus
	hera           *hera.ReturnSnapshot
	category       settingsCategory
	plugin         pluginKey
	settingsFocus  settingsFocus
	cursor, scroll int
	crossReturn    *residentReturn
	listTaskID     string
	railViewing    bool
}

// refreshResidentTab runs on the UI goroutine alongside keymap/config refresh.
// The resident is local-only until add-resident-web exposes a REST surface. It
// maintains display labels and bounces a viewer back to Tasks when the
// resident is disabled: the resident session itself is bound by the shared
// HeraPage in resident mode (enterResidentView), never by this function.
func (a *App) refreshResidentTab() {
	_, local := a.db.(*db.DB)
	cfg := a.db.Config().Resident
	label := residentTabLabel(local, cfg)
	a.heraPage.SetResidentTitle(cfg.Name)
	// The marker is folded into this single label write so the tick can never
	// clobber it; the stored attention state is applied by applyResidentState.
	a.header.SetTabLabel(widget.TabResident, a.residentLabelWithMarker(label))
	if a.header.ActiveTab() != widget.TabResident {
		return
	}
	if label == "" {
		uxlog.Log("[resident] disabled while viewed; returning to Tasks")
		a.switchTab(widget.TabTasks)
	}
}

// enterResidentView points the shared HeraPage at the standing team and shows
// it: resident row = the resident conversation pane, worker rows = the worker
// pane, `i` = the resident's inbox. The tab always opens with the rail focused.
// UI goroutine only.
func (a *App) enterResidentView() {
	a.heraPage.SetResidentMode(true)
	if !a.heraPage.ResidentMode() {
		// No resident reader (remote/bare page): never show the Projects view
		// under the resident tab's name.
		uxlog.Log("[resident] resident view unavailable; returning to Tasks")
		a.switchTab(widget.TabTasks)
		return
	}
	// Open on the resident conversation (typing goes straight to its PTY, as
	// the tab always did); ctrl+alt+← reaches the team rail.
	a.heraPage.Machine().SetRegion(hera.FocusCoord)
	a.statusbar.SetHeraFocus(int(hera.FocusCoord))
	a.heraPage.SetResidentTitle(a.db.Config().Resident.Name)
	a.heraPage.CoordPane().SetPlaceholderNote(a.residentSt.reason)
	a.pages.SwitchToPage("hera")
	a.tapp.SetFocus(a.heraPage)
}

func (a *App) residentInputBlocked() bool {
	return a.residentModalBlocked() || a.residentTextInputBlocked()
}

// residentModalBlocked reports a modal or non-list mode owning the keyboard.
func (a *App) residentModalBlocked() bool {
	return a.mode != modeTaskList && a.mode != modeAgent
}

// residentTextInputBlocked reports a focused text field on the list modes.
func (a *App) residentTextInputBlocked() bool {
	if a.mode != modeTaskList {
		return false
	}
	switch a.header.ActiveTab() {
	case widget.TabTasks:
		return a.tasklist.Filtering()
	case widget.TabSettings:
		return a.settings.IsEditing()
	case widget.TabHera, widget.TabResident:
		return a.heraPage.RailFiltering()
	default:
		return false
	}
}

func (a *App) toggleResident() {
	if a.residentInputBlocked() {
		uxlog.Log("[resident] toggle skipped: modal or text input")
		return
	}
	if a.header.ActiveTab() == widget.TabResident {
		// Return directly to the origin: restoreResidentReturn makes the single
		// switchTab to the target, so there is no detour through Tasks (which
		// would persist/sync twice and flash the wrong tab).
		ret := a.residentReturn
		if ret == nil || !a.restoreResidentReturn(ret) {
			uxlog.Log("[resident] return target missing; using Tasks")
			a.switchTab(widget.TabTasks)
		}
		return
	}
	a.refreshResidentTab()
	if a.header.TabLabel(widget.TabResident) == "" {
		uxlog.Log("[resident] toggle skipped: disabled or unavailable")
		return
	}
	ret := &residentReturn{tab: a.header.ActiveTab(), mode: a.mode, taskID: a.agentState.TaskID,
		zen: a.agentZen, agentFocus: a.agentFocus, crossReturn: a.agentCrossReturn,
		category: a.settings.category, plugin: a.settings.activePlugin, settingsFocus: a.settings.focus,
		cursor: a.settings.cursor, scroll: a.settings.scrollOff, railViewing: a.tasksRailViewing}
	if task := a.tasklist.SelectedTask(); task != nil {
		ret.listTaskID = task.ID
	}
	if ret.tab == widget.TabHera {
		ret.hera = a.heraPage.CaptureReturn()
	}
	a.switchTab(widget.TabResident)
	a.residentReturn = ret
	uxlog.Log("[resident] opened from tab=%d mode=%d task=%s", ret.tab, ret.mode, ret.taskID)
}

// restoreResidentReturn leaves the resident tab for the recorded origin with
// one switchTab. False means the target vanished (nothing was switched for an
// agent-view target; a tab target may already be showing) and the caller falls
// back to Tasks.
func (a *App) restoreResidentReturn(ret *residentReturn) bool {
	if ret.mode == modeAgent || ret.railViewing {
		task, err := a.db.Get(ret.taskID)
		if err != nil || task == nil {
			return false
		}
		a.switchTab(widget.TabTasks)
		a.bindTaskAgent(task, false, ret.mode == modeAgent)
		if ret.zen {
			a.setAgentZen()
		} else {
			a.clearAgentZen()
		}
		a.agentFocus = ret.agentFocus
		a.updateFocusIndicators()
		if ret.railViewing && ret.mode == modeTaskList {
			a.focusTasksRail()
		}
	} else {
		a.switchTab(ret.tab)
		switch ret.tab {
		case widget.TabHera:
			if !a.heraPage.RestoreReturn(ret.hera) {
				return false
			}
		case widget.TabSettings:
			a.settings.activePlugin = ret.plugin
			a.settings.setCategory(ret.category)
			if ret.category == catPlugin && a.settings.activePluginSection() == nil {
				return false
			}
			a.settings.setFocus(ret.settingsFocus)
			a.settings.cursor, a.settings.scrollOff = ret.cursor, ret.scroll
		case widget.TabTasks:
			if ret.listTaskID != "" {
				a.tasklist.SelectByID(ret.listTaskID)
			}
		}
	}
	a.agentCrossReturn = ret.crossReturn
	uxlog.Log("[resident] restored tab=%d mode=%d task=%s", ret.tab, ret.mode, ret.taskID)
	return true
}

func (a *App) markResidentViewed() {
	fn := a.residentMarkViewedFn
	if fn == nil {
		c := a.daemonClient
		if c == nil {
			return
		}
		fn = c.ResidentMarkViewed
	}
	go func() {
		if err := fn(); err != nil {
			uxlog.Log("[resident] mark viewed failed: %v", err)
		} else {
			uxlog.Log("[resident] marked viewed")
		}
	}()
}

// residentPollInterval bounds how often the UI tick asks the daemon for the
// resident's unread/waiting state.
const residentPollInterval = 2 * time.Second

// residentAttention is the UI-goroutine-owned copy of the daemon state that
// drives the tab-label marker and the rail box.
type residentAttention struct {
	unread, waiting  bool
	boardUnread      int
	boardUnavailable bool
	preview          string
	reason           string // daemon's "why isn't it running"; empty when healthy
}

// residentLabelWithMarker appends the marker to the tab label. The marker is
// withheld while the resident tab itself is showing (viewing clears it) and
// when the label is empty (disabled hides everything).
func (a *App) residentLabelWithMarker(label string) string {
	if label == "" || a.header.ActiveTab() == widget.TabResident {
		return label
	}
	if m := widget.ResidentMarker(a.residentSt.unread || a.residentSt.boardUnread > 0, a.residentSt.waiting); m != "" {
		return label + " " + m
	}
	return label
}

// pollResidentState runs on the UI tick: it fetches the daemon state on a
// background goroutine (single flight, never on the UI goroutine or in Draw)
// and delivers via QueueUpdateDraw.
func (a *App) pollResidentState() {
	fn := a.residentStateFn
	if fn == nil {
		c := a.daemonClient
		if c == nil {
			return
		}
		fn = c.ResidentState
	}
	if a.residentPollPending ||
		time.Since(a.residentPolledAt) < residentPollInterval {
		return
	}
	a.residentPollPending = true
	a.residentPolledAt = time.Now()
	go func() {
		resp, err := fn()
		boardUnread, boardErr := a.readResidentBoardUnread()
		a.tapp.QueueUpdateDraw(func() {
			a.residentPollPending = false
			a.residentSt.boardUnavailable = boardErr != nil
			if boardErr != nil {
				a.residentSt.boardUnread = 0
				uxlog.Log("[board] resident attention poll failed: %v", boardErr)
			} else {
				if a.residentSt.boardUnread != boardUnread {
					uxlog.Log("[board] resident attention unread=%d", boardUnread)
				}
				a.residentSt.boardUnread = boardUnread
			}
			if err != nil {
				uxlog.Log("[resident] state poll failed: %v", err)
				a.refreshResidentLabelOnly()
				a.syncResidentBox()
				return
			}
			a.applyResidentState(resp)
		})
	}()
}

// readResidentBoardUnread runs off the UI goroutine and uses binding-based
// standing-team identity, never the generic orchestrator list (which hides it).
func (a *App) readResidentBoardUnread() (int, error) {
	d, ok := a.db.(*db.DB)
	if !ok {
		return 0, nil
	}
	orchs, err := d.ListResidentOrchestrators(false)
	if err != nil {
		return 0, err
	}
	unread := 0
	for _, o := range orchs {
		roles, err := d.ListHeraRoles(o.ID, false)
		if err != nil {
			return 0, err
		}
		for _, r := range roles {
			if r.Kind != db.HeraKindCoordinator {
				continue
			}
			items, err := a.readBoardItems(r.ID)
			if errors.Is(err, board.ErrBoardDisabled) {
				return 0, nil // deliberately off: no unread, and no outage marker
			}
			if err != nil {
				return 0, err
			}
			for _, item := range items {
				if heramodel.BoardAttention(item) {
					unread++
				}
			}
		}
	}
	return unread, nil
}

// pollResidentUnread refreshes the resident view's unread-mail counts (the
// per-worker "✉N" rail tags and the resident pane title) while that view is
// showing. The role list is snapshotted on the UI goroutine; the per-role
// queries run on one single-flight goroutine and the result is applied via
// QueueUpdateDraw, never in Draw. Counts are Hera inbox plus task messages.
func (a *App) pollResidentUnread() {
	if a.header.ActiveTab() != widget.TabResident || !a.heraPage.ResidentMode() ||
		a.residentUnreadPending || time.Since(a.residentUnreadAt) < residentPollInterval {
		return
	}
	d, ok := a.db.(*db.DB)
	if !ok {
		return
	}
	type ref struct {
		roleID int64
		taskID string
	}
	var refs []ref
	m := a.heraPage.Rail().Model()
	m.AnnotateRoles(func(rv *heramodel.RoleView) {
		if rv.TaskID != "" && rv.RoleID != 0 {
			refs = append(refs, ref{rv.RoleID, rv.TaskID})
		}
	})
	a.residentUnreadPending = true
	a.residentUnreadAt = time.Now()
	go func() {
		counts := map[string]int{}
		for _, r := range refs {
			n := 0
			if msgs, err := d.HeraInbox(r.roleID); err == nil {
				n += len(msgs)
			}
			if c, err := d.UnreadCount(r.taskID); err == nil {
				n += c
			}
			if n > 0 {
				counts[r.taskID] = n
			}
		}
		a.tapp.QueueUpdateDraw(func() {
			a.residentUnreadPending = false
			if !a.heraPage.ResidentMode() {
				uxlog.Log("[resident] unread poll result dropped: view left")
				return
			}
			a.heraPage.SetUnread(counts)
			if len(counts) > 0 {
				uxlog.Log("[resident] unread counts roles=%d", len(counts))
			}
		})
	}()
}

// applyResidentState stores the daemon state and refreshes the box and label.
// While the resident tab is focused an unread reply is acked immediately so a
// reply arriving mid-watch never leaves a stale marker.
func (a *App) applyResidentState(resp daemon.ResidentStateResp) {
	a.heraPage.SetResidentTimers(resp.TimerCount, resp.NextTimerAt)
	viewing := a.header.ActiveTab() == widget.TabResident
	unread := resp.Unread
	if viewing && unread {
		uxlog.Log("[resident] reply arrived while viewing; acking")
		a.markResidentViewed()
		unread = false
	}
	// The daemon reports prerequisite reasons even while the session runs; only
	// a not-running resident has anything to explain.
	reason := ""
	if !resp.Running {
		reason = sanitizeResidentReason(resp.Reason)
	}
	next := residentAttention{unread: unread, boardUnread: a.residentSt.boardUnread, boardUnavailable: a.residentSt.boardUnavailable, waiting: resp.Waiting, preview: resp.LastReply,
		reason: reason}
	if next != a.residentSt {
		uxlog.Log("[resident] attention state unread=%v waiting=%v reason=%q", next.unread, next.waiting, next.reason)
	}
	a.residentSt = next
	a.settings.SetResidentReason(next.reason)
	a.settings.SetResidentRunningWorkers(resp.RunningWorkers)
	if a.heraPage.ResidentMode() {
		a.heraPage.CoordPane().SetPlaceholderNote(next.reason)
	}
	a.refreshResidentTab()
	a.syncResidentBox()
}

// syncResidentBox pushes the stored state into the rail box, suppressed while
// the resident tab is showing or the resident is disabled.
func (a *App) syncResidentBox() {
	name := a.header.TabLabel(widget.TabResident)
	suppressed := a.header.ActiveTab() == widget.TabResident
	if name == "" {
		suppressed = true
	} else {
		name = a.db.Config().Resident.Name
	}
	st := a.residentSt
	a.residentBox.Set(name, st.unread || st.boardUnread > 0, st.waiting, st.preview, suppressed, st.boardUnavailable)
}

// refreshResidentLabelOnly re-derives display labels (including the header
// marker) after a tab change, without touching the pane attachment.
func (a *App) refreshResidentLabelOnly() {
	_, local := a.db.(*db.DB)
	cfg := a.db.Config().Resident
	label := residentTabLabel(local, cfg)
	a.heraPage.SetResidentTitle(cfg.Name)
	a.header.SetTabLabel(widget.TabResident, a.residentLabelWithMarker(label))
}

// residentTabLabel is the single rule for the resident tab's label: shown only
// locally, when enabled, and when the name is valid — an invalid name (too
// long, control bytes) must never reach the header.
func residentTabLabel(local bool, cfg config.ResidentConfig) string {
	if local && cfg.Enabled && config.ValidResidentName(cfg.Name) == nil {
		return cfg.Name
	}
	return ""
}

// runResidentAccountMove moves the standing resident through the daemon (the
// only place that can serialize with its ensure loop). The move runs off the
// UI thread; the result is a status-bar notice.
func (a *App) runResidentAccountMove(t *model.Task, target string, force bool) {
	fn := a.residentMoveFn
	if fn == nil {
		c := a.daemonClient
		if c == nil {
			a.statusbar.SetError("Move account needs the daemon")
			return
		}
		fn = func(account string, force bool) (daemon.ResidentMoveAccountResp, error) {
			return c.ResidentMoveAccount(account, force)
		}
	}
	a.statusbar.SetInfo(fmt.Sprintf("Moving %s to %s…", t.Name, target))
	uxlog.Log("[account] resident move requested target=%s force=%t", target, force)
	go func() {
		resp, err := fn(target, force)
		a.tapp.QueueUpdateDraw(func() {
			a.statusbar.ClearInfo()
			if err != nil {
				uxlog.Log("[account] resident move failed: %v", err)
				msg := strings.TrimPrefix(err.Error(), agent.ErrAccount.Error()+": ")
				a.statusbar.SetError("Move account failed: " + msg)
				return
			}
			note := fmt.Sprintf("Moved %s: %s → %s", t.Name, resp.From, resp.To)
			if !resp.Resumed {
				note += " (no transcript; started fresh)"
			}
			if resp.Unknown {
				note += " (restart pending; the daemon will finish it)"
			}
			uxlog.Log("[account] resident move done %s→%s resumed=%t started=%t", resp.From, resp.To, resp.Resumed, resp.Started)
			a.flashNotice(note)
		})
	}()
}

// openResidentAccounts opens the ordered account-list editor for Settings ->
// Resident -> Accounts. Usage readings may be a daemon RPC, so they are read
// off the UI thread; the modal is shown back on it.
func (a *App) openResidentAccounts() {
	if a.residentAccountsModal != nil || a.mode == modeResidentAccounts {
		return
	}
	cfg := a.db.Config()
	go func() {
		usage := agent.AccountUsage(cfg)
		now := time.Now()
		entries := residentAccountEntries(cfg, usage, now)
		a.tapp.QueueUpdateDraw(func() {
			if a.residentAccountsModal != nil {
				return
			}
			a.residentAccountsPrev, _ = a.pages.GetFrontPage()
			a.residentAccountsModal = modal.NewAccountListModal("Resident accounts (first with budget wins)", config.AutoAccountEntry, entries)
			a.mode = modeResidentAccounts
			a.pages.AddPage("residentaccounts", a.residentAccountsModal, true, true)
			a.pages.SwitchToPage("residentaccounts")
			a.tapp.SetFocus(a.residentAccountsModal)
			uxlog.Log("[resident] accounts editor open entries=%d", len(entries))
		})
	}()
}

// residentAccountEntries builds the editor rows: the configured list first (in
// order, checked), then every other Claude-capable account, then <auto>.
func residentAccountEntries(cfg config.Config, usage map[string]usagebudget.Reading, now time.Time) []modal.AccountListEntry {
	known := cfg.AccountNamesFor("claude")
	isKnown := map[string]bool{}
	for _, n := range known {
		isKnown[n] = true
	}
	detail := func(name string) string {
		r, ok := usage[name]
		if !ok {
			return ""
		}
		five, week := usagebudget.LiveWindows(r, now)
		return usageDetail(windowPct(five), windowPct(week))
	}
	var out []modal.AccountListEntry
	listed := map[string]bool{}
	for _, n := range cfg.Resident.Accounts {
		n = strings.TrimSpace(n)
		if n == "" {
			n = config.DefaultAccountName
		}
		if listed[n] || (n != config.AutoAccountEntry && !isKnown[n]) {
			continue
		}
		listed[n] = true
		if n == config.AutoAccountEntry {
			continue // appended last below
		}
		out = append(out, modal.AccountListEntry{Name: n, Detail: detail(n), Checked: true})
	}
	if len(cfg.Resident.Accounts) == 0 {
		out = append(out, modal.AccountListEntry{Name: config.DefaultAccountName, Detail: detail(config.DefaultAccountName), Checked: true})
		listed[config.DefaultAccountName] = true
	}
	for _, n := range known {
		if !listed[n] {
			out = append(out, modal.AccountListEntry{Name: n, Detail: detail(n)})
		}
	}
	return append(out, modal.AccountListEntry{Name: config.AutoAccountEntry, Label: "<auto>", Detail: "any account, most headroom", Checked: listed[config.AutoAccountEntry]})
}

func (a *App) handleResidentAccountsKey(event *tcell.EventKey) {
	m := a.residentAccountsModal
	m.InputHandler()(event, func(tview.Primitive) {})
	switch {
	case m.Canceled():
		uxlog.Log("[resident] accounts editor canceled")
		a.closeResidentAccounts()
	case m.Saved():
		list := m.Selected()
		a.closeResidentAccounts()
		uxlog.Log("[resident] accounts editor saved list=%v", list)
		a.settings.SaveResidentAccounts(list)
	}
}

func (a *App) closeResidentAccounts() {
	a.mode = modeTaskList
	a.residentAccountsModal = nil
	a.pages.RemovePage("residentaccounts")
	prev := a.residentAccountsPrev
	a.residentAccountsPrev = ""
	if prev == "residentaccounts" {
		prev = ""
	}
	a.restorePageFocus(prev)
}
