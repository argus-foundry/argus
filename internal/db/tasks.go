package db

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/model"
)

// ErrTaskNotFound is the sentinel returned (wrapped) by every db.* task
// mutation when the target row is missing. Callers use errors.Is(err,
// db.ErrTaskNotFound) instead of grepping the error string — string-matching
// silently breaks on any future rename of the wrapped format. orch and the
// HTTP API both route this to a 404.
var ErrTaskNotFound = errors.New("task not found")

// taskColumns is the canonical column list for task queries. Order MUST
// match scanTask's Scan call and the INSERT/UPDATE statements below.
const taskColumns = `id, name, status, project, branch, prompt, backend, model, worktree, agent_pid, session_id, sandboxed, archived, pinned, base_branch, result, archetype, profile, sandbox_override, account, account_routed, created_at, started_at, ended_at, result_at, kind`

// qualifyColumns prefixes each column in a comma-separated column list with
// "alias." — needed when selecting taskColumns from a query that JOINs tasks
// against other tables sharing column names (e.g. "id", "name"), which
// SQLite otherwise rejects as an ambiguous column reference. Callers with no
// top-level join (a correlated subquery doesn't count) can keep using the
// unqualified taskColumns directly.
func qualifyColumns(alias, columns string) string {
	parts := strings.Split(columns, ", ")
	for i, p := range parts {
		parts[i] = alias + "." + p
	}
	return strings.Join(parts, ", ")
}

// scanner is implemented by both *sql.Row and *sql.Rows.
type scanner interface {
	Scan(dest ...any) error
}

// scanTask reads a task from a row using the canonical column order.
func scanTask(row scanner) (*model.Task, error) {
	return scanTaskExtra(row)
}

// scanTaskExtra reads a task using the canonical column order, plus any extra
// trailing SELECT columns a caller appended after taskColumns (e.g.
// StuckTaskCandidates' correlated-subquery orchestrator name) — extra dest
// pointers are scanned in the same call, in the order they appear in the
// query, so the row is read exactly once.
func scanTaskExtra(row scanner, extra ...any) (*model.Task, error) {
	t := &model.Task{}
	var status, createdAt, startedAt, endedAt, resultAt string
	var sandboxed, archived, pinned, accountRouted int
	dest := []any{&t.ID, &t.Name, &status, &t.Project, &t.Branch, &t.Prompt, &t.Backend, &t.Model, &t.Worktree, &t.AgentPID, &t.SessionID, &sandboxed, &archived, &pinned, &t.BaseBranch, &t.Result, &t.Archetype, &t.Profile, &t.SandboxOverride, &t.Account, &accountRouted, &createdAt, &startedAt, &endedAt, &resultAt, &t.Kind}
	dest = append(dest, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	t.Status, _ = model.ParseStatus(status)
	t.Sandboxed = sandboxed != 0
	t.Archived = archived != 0
	t.Pinned = pinned != 0
	t.AccountRouted = accountRouted != 0
	t.CreatedAt = parseTime(createdAt)
	t.StartedAt = parseTime(startedAt)
	t.EndedAt = parseTime(endedAt)
	t.ResultAt = parseTime(resultAt)
	return t, nil
}

func (d *DB) Tasks() ([]*model.Task, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rows, err := d.conn.Query(`SELECT ` + taskColumns + ` FROM tasks WHERE kind = '' ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("query tasks: %w", err)
	}
	defer rows.Close()

	var tasks []*model.Task
	for rows.Next() {
		if t, err := scanTask(rows); err == nil {
			tasks = append(tasks, t)
		}
	}
	return tasks, nil
}

// TasksChecked is Tasks for callers that act destructively on the result: a
// row that fails to scan, or an iteration error, is returned as an error
// instead of being silently dropped. A partial list can lose an unfinished
// task and make its shared worktree look finished.
func (d *DB) TasksChecked() ([]*model.Task, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rows, err := d.conn.Query(`SELECT ` + taskColumns + ` FROM tasks WHERE kind = '' ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("query tasks: %w", err)
	}
	defer rows.Close()

	var tasks []*model.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks: %w", err)
	}
	return tasks, nil
}

func (d *DB) Add(t *model.Task) error {
	// The resident row is created only by EnsureResidentTask; no generic
	// create path (task_create, REST, TUI, schedules) may mint one.
	if t.IsResident() {
		return fmt.Errorf("%w: cannot create a resident row via Add", ErrResidentProtected)
	}
	if err := d.addLocked(t); err != nil {
		return err
	}
	// Emit AFTER releasing the mutex so the sink's downstream InsertEvent
	// (which re-acquires d.mu) cannot deadlock with our own write.
	events.Emit(model.EventTypeTaskCreated, t.ID, map[string]any{
		"name":    t.Name,
		"project": t.Project,
		"status":  t.Status.String(),
	})
	return nil
}

func (d *DB) addLocked(t *model.Task) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.insertTaskLocked(t)
}

// insertTaskLocked inserts t; the caller holds d.mu.
func (d *DB) insertTaskLocked(t *model.Task) error {
	if t.ID == "" {
		t.ID = generateID()
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now()
	}

	sandboxedInt := 0
	if t.Sandboxed {
		sandboxedInt = 1
	}
	archivedInt := 0
	if t.Archived {
		archivedInt = 1
	}
	pinnedInt := 0
	if t.Pinned {
		pinnedInt = 1
	}
	var resultAt time.Time
	if t.Result != "" {
		resultAt = time.Now()
	}
	_, err := d.conn.Exec(`INSERT INTO tasks (id, name, status, project, branch, prompt, backend, model, worktree, agent_pid, session_id, sandboxed, archived, pinned, base_branch, result, archetype, profile, sandbox_override, account, account_routed, created_at, started_at, ended_at, result_at, kind) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Name, t.Status.String(), t.Project, t.Branch, t.Prompt, t.Backend, t.Model, t.Worktree, t.AgentPID, t.SessionID, sandboxedInt, archivedInt, pinnedInt,
		t.BaseBranch, t.Result, t.Archetype, t.Profile, t.SandboxOverride, t.Account, boolToInt(t.AccountRouted),
		formatTime(t.CreatedAt), formatTime(t.StartedAt), formatTime(t.EndedAt), formatTime(resultAt), t.Kind)
	if err == nil {
		t.ResultAt = resultAt
	}
	return err
}

func (d *DB) Update(t *model.Task) error {
	unlock, err := d.lockHeraTaskAdmission(t.ID)
	if err != nil {
		return err
	}
	defer unlock()
	d.resultMu.Lock()
	defer d.resultMu.Unlock()
	var old *model.Task
	err = d.WithTx(func(tx *sql.Tx) error {
		var err error
		old, err = d.updateTaskTx(tx, t)
		return err
	})
	if err != nil {
		return err
	}
	// Events fire AFTER the lock is released to avoid deadlock with the events
	// sink (which re-acquires d.mu via InsertEvent). Compare against the
	// snapshot captured inside updateLocked.
	if old != nil && old.Status != t.Status {
		events.Emit(model.EventTypeTaskStatusChanged, t.ID, map[string]string{
			"from": old.Status.String(),
			"to":   t.Status.String(),
		})
		if t.Status == model.StatusComplete {
			events.Emit(model.EventTypeTaskCompleted, t.ID, nil)
		}
	}
	// Archive transition: parity with SetArchived so hera and other consumers
	// of `task.archived` see the event regardless of which write path archived
	// the row. HTTP /api/tasks PUT and MCP task_archive both flow through
	// Update; without this they would silently flip the bit and leave any
	// downstream view of "live bindings" stale.
	if old != nil && !old.Archived && t.Archived {
		events.Emit(model.EventTypeTaskArchived, t.ID, nil)
	}
	if old != nil {
		events.EmitTaskUpdated(t.ID, model.ChangedTaskFields(old, t)...)
		if old.Result != t.Result {
			emitFailureChanged(t.ID, old.Result, t.Result, t.ResultAt)
		}
	}
	return nil
}

// ResultAt returns the persisted result observation time, zero when unset.
func (d *DB) ResultAt(id string) time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	var at string
	_ = d.conn.QueryRow(`SELECT result_at FROM tasks WHERE id=?`, id).Scan(&at)
	return parseTime(at)
}

func (d *DB) updateTaskTx(tx *sql.Tx, t *model.Task) (*model.Task, error) {
	// Snapshot the row BEFORE the write so the post-unlock emission sees the
	// transition. A missing row (old=nil) falls through to ErrTaskNotFound
	// below and suppresses events.
	old, _ := scanTask(tx.QueryRow(`SELECT `+taskColumns+` FROM tasks WHERE id=?`, t.ID))
	if err := residentUpdateGuard(old, t); err != nil {
		return old, err
	}
	// Archiving through Update (REST archive, MCP task_archive, raw PUT) must
	// honour the same pending-graduation block as SetArchived.
	if old != nil && !old.Archived && t.Archived {
		if err := graduationPendingGuard(tx, t.ID); err != nil {
			return old, err
		}
		if err := heraRoleLiveGuard(tx, t.ID); err != nil {
			return old, err
		}
	}

	sandboxedInt := 0
	if t.Sandboxed {
		sandboxedInt = 1
	}
	archivedInt := 0
	if t.Archived {
		archivedInt = 1
	}
	pinnedInt := 0
	if t.Pinned {
		pinnedInt = 1
	}
	var resultAt time.Time
	if old != nil {
		resultAt = old.ResultAt
		if old.Result != t.Result {
			resultAt = time.Now()
		}
	}
	res, err := tx.Exec(`UPDATE tasks SET name=?, status=?, project=?, branch=?, prompt=?, backend=?, model=?, worktree=?, agent_pid=?, session_id=?, sandboxed=?, archived=?, pinned=?, base_branch=?, result=?, archetype=?, profile=?, sandbox_override=?, account=?, account_routed=?, created_at=?, started_at=?, ended_at=?, result_at=? WHERE id=?`,
		t.Name, t.Status.String(), t.Project, t.Branch, t.Prompt, t.Backend, t.Model, t.Worktree, t.AgentPID, t.SessionID, sandboxedInt, archivedInt, pinnedInt,
		t.BaseBranch, t.Result, t.Archetype, t.Profile, t.SandboxOverride, t.Account, boolToInt(t.AccountRouted),
		formatTime(t.CreatedAt), formatTime(t.StartedAt), formatTime(t.EndedAt), formatTime(resultAt), t.ID)
	if err != nil {
		return old, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return old, fmt.Errorf("%w: %s", ErrTaskNotFound, t.ID)
	}
	if old != nil && old.Archived != t.Archived {
		if err := d.updateTaskBoardArchive(tx, t.ID, t.Archived); err != nil {
			return old, err
		}
	}
	t.ResultAt = resultAt
	return old, nil
}

// Rename updates only the name column for a task.
// Unlike Update, this does not overwrite other fields, avoiding races with
// concurrent status changes (e.g., agent exit while rename modal is open).
func (d *DB) Rename(id, name string) error {
	oldName, err := d.renameLocked(id, name)
	if err != nil {
		return err
	}
	events.Emit(model.EventTypeTaskRenamed, id, map[string]string{
		"from": oldName,
		"to":   name,
	})
	if oldName != name {
		events.EmitTaskUpdated(id, model.TaskFieldName)
	}
	return nil
}

func (d *DB) renameLocked(id, name string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if gerr := residentGuard(d.conn, id); gerr != nil {
		return "", gerr
	}
	var oldName string
	_ = d.conn.QueryRow(`SELECT name FROM tasks WHERE id=?`, id).Scan(&oldName)

	res, err := d.conn.Exec(`UPDATE tasks SET name=? WHERE id=?`, name, id)
	if err != nil {
		return "", err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return "", fmt.Errorf("%w: %s", ErrTaskNotFound, id)
	}
	return oldName, nil
}

// RenameIfName updates name only if the row's current name still equals
// expected — a compare-and-swap that closes the TOCTOU window between a
// caller's read and write. Returns false (no error) if the row exists but
// the name has changed since expected was observed; returns ErrTaskNotFound
// if the row is gone. Used by the post-creation Haiku rename so a manual
// rename racing the LLM call is preserved.
func (d *DB) RenameIfName(id, expected, newName string) (bool, error) {
	ok, err := d.renameIfNameLocked(id, expected, newName)
	if err != nil {
		return false, err
	}
	if ok {
		events.Emit(model.EventTypeTaskRenamed, id, map[string]string{
			"from": expected,
			"to":   newName,
		})
		if expected != newName {
			events.EmitTaskUpdated(id, model.TaskFieldName)
		}
	}
	return ok, nil
}

func (d *DB) renameIfNameLocked(id, expected, newName string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if gerr := residentGuard(d.conn, id); gerr != nil {
		return false, gerr
	}
	res, err := d.conn.Exec(`UPDATE tasks SET name=? WHERE id=? AND name=?`, newName, id, expected)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		return true, nil
	}
	// Disambiguate "row gone" from "row exists but name differs".
	var exists int
	if err := d.conn.QueryRow(`SELECT 1 FROM tasks WHERE id=?`, id).Scan(&exists); err != nil {
		if err == sql.ErrNoRows {
			return false, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
		}
		return false, err
	}
	return false, nil
}

// SetResult writes the result and projects explicit failures for REST/SSE.
// Other contents stay opaque. Returns an error if the row is missing.
func (d *DB) SetResult(id, result string) error {
	d.resultMu.Lock()
	defer d.resultMu.Unlock()
	changed, prev, at, err := d.setResultLocked(id, result)
	if err != nil {
		return err
	}
	if changed {
		events.EmitTaskUpdated(id, model.TaskFieldResult)
		emitFailureChanged(id, prev, result, at)
	}
	return nil
}

func (d *DB) setResultLocked(id, result string) (changed bool, prev string, at time.Time, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if err := d.conn.QueryRow(`SELECT result FROM tasks WHERE id=?`, id).Scan(&prev); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, "", at, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
		}
		return false, "", at, err
	}
	if prev == result {
		return false, prev, at, nil
	}
	at = time.Now()
	if _, err := d.conn.Exec(`UPDATE tasks SET result=?, result_at=? WHERE id=?`, result, formatTime(at), id); err != nil {
		return false, prev, time.Time{}, err
	}
	return true, prev, at, nil
}

// emitFailureChanged publishes task.failure_changed when a result write moved
// the explicit-failure projection (either side parses as a failure).
func emitFailureChanged(id, prev, cur string, at time.Time) {
	_, wasFailed := model.ParseTaskFailure(prev)
	_, isFailed := model.ParseTaskFailure(cur)
	if !wasFailed && !isFailed {
		return
	}
	events.Emit(model.EventTypeTaskFailureChanged, id, map[string]*model.TaskFailure{
		"failure": model.FailureFromResult(cur, at),
	})
}

// ResultTimes returns the persisted result observation time per task id for
// every task whose result has been written since result_at existed.
func (d *DB) ResultTimes() (map[string]time.Time, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rows, err := d.conn.Query(`SELECT id, result_at FROM tasks WHERE result_at != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck
	out := make(map[string]time.Time)
	for rows.Next() {
		var id, at string
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		out[id] = parseTime(at)
	}
	return out, rows.Err()
}

// SetArchived writes only the archived column (plus the pinned-clearing leg
// of the mutual-exclusivity invariant when archived=true). Used by task
// archival so archiving a pending or in-review task cannot clobber a
// concurrent status flip (e.g. in_progress → in_review on session exit)
// between a caller's Get and Update.
//
// pinned must be cleared when archived flips true because the rest of the
// codebase relies on the invariant "at most one of {Pinned, Archived} is
// true" — see model.Task.SetArchived. A halt cascade reaching a pinned task
// MUST yield a clean archived row, not a (pinned=1, archived=1) Frankenstein
// the task list would render in BOTH the Pinned and Archive sections.
//
// Unarchiving (archived=false) leaves pinned alone — pinning state survives
// a round trip through the archive section.
func (d *DB) SetArchived(id string, archived bool) error {
	unlock, err := d.lockHeraTaskAdmission(id)
	if err != nil {
		return err
	}
	defer unlock()
	return d.setArchived(id, archived)
}

// ArchiveHeraReclaim archives a task whose caller holds the reclaim lock.
func (d *DB) ArchiveHeraReclaim(id string) error {
	return d.setArchived(id, true)
}

func (d *DB) setArchived(id string, archived bool) error {
	// Both statements (tasks UPDATE + on-archive task_messages DELETE) run in
	// one SQLite transaction so a crash between them can't leave an archived
	// row with a queued inbox forever counting against the unread cap.
	var oldArchived, oldPinned int
	err := d.WithTx(func(tx *sql.Tx) error {
		var err error
		if archived {
			if err = heraRoleLiveGuard(tx, id); err != nil {
				return err
			}
		}
		oldArchived, oldPinned, err = d.setArchivedTx(tx, id, archived)
		return err
	})
	if err == nil {
		emitArchivedEvents(id, archived, oldArchived, oldPinned)
	}
	return err
}

// setArchivedTx is the archive write body, usable inside a caller's
// transaction (ArchiveHeraUnit). It returns the prior archived/pinned flags
// for emitArchivedEvents, which the caller runs AFTER commit.
func (d *DB) setArchivedTx(tx *sql.Tx, id string, archived bool) (oldArchived, oldPinned int, err error) {
	if gerr := residentGuard(tx, id); gerr != nil {
		return 0, 0, gerr
	}
	if archived {
		if gerr := graduationPendingGuard(tx, id); gerr != nil {
			return 0, 0, gerr
		}
	}
	if qerr := tx.QueryRow(`SELECT archived, pinned FROM tasks WHERE id=?`, id).Scan(&oldArchived, &oldPinned); qerr != nil && !errors.Is(qerr, sql.ErrNoRows) {
		return 0, 0, qerr
	}
	var res sql.Result
	if archived {
		res, err = tx.Exec(`UPDATE tasks SET archived=1, pinned=0 WHERE id=?`, id)
	} else {
		res, err = tx.Exec(`UPDATE tasks SET archived=0 WHERE id=?`, id)
	}
	if err != nil {
		return 0, 0, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return 0, 0, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
	}
	if (oldArchived != 0) != archived {
		if err := d.updateTaskBoardArchive(tx, id, archived); err != nil {
			return 0, 0, err
		}
	}
	// On archive, drop queued messages so a stale recipient doesn't sit on
	// the unread cap blocking other senders. Unarchive leaves messages
	// alone (there are none — the cleanup ran when the task was archived).
	if archived {
		if _, err := tx.Exec(`DELETE FROM task_messages WHERE from_task_id=? OR to_task_id=?`, id, id); err != nil {
			return 0, 0, err
		}
		if _, err := tx.Exec(`DELETE FROM task_meta WHERE task_id=?`, id); err != nil {
			return 0, 0, err
		}
	}
	return oldArchived, oldPinned, nil
}

func emitArchivedEvents(id string, archived bool, oldArchived, oldPinned int) {
	if archived {
		events.Emit(model.EventTypeTaskArchived, id, nil)
	}
	emitSectionChange(id, oldArchived != 0, oldPinned != 0, archived, pinnedAfterArchive(archived, oldPinned != 0))
}

func pinnedAfterArchive(archived, oldPinned bool) bool {
	return oldPinned && !archived
}

// emitSectionChange publishes task.updated for whichever of archived/pinned
// actually moved, so a no-op toggle stays silent.
func emitSectionChange(id string, oldArchived, oldPinned, newArchived, newPinned bool) {
	var fields []string
	if oldArchived != newArchived {
		fields = append(fields, model.TaskFieldArchived)
	}
	if oldPinned != newPinned {
		fields = append(fields, model.TaskFieldPinned)
	}
	events.EmitTaskUpdated(id, fields...)
}

// SetPinned writes only the pinned column (plus the archived-clearing leg of
// the mutual-exclusivity invariant when pinned=true). Used by the task list's
// pin toggle so a stale in-memory snapshot can't clobber other columns —
// most importantly `name`, which a background autoname (Haiku) rename may have
// just rewritten in the DB. Mirrors model.Task.SetPinned: pinning clears
// archived; unpinning leaves archived alone.
//
// Emits only the shared task.updated invalidation (changed_fields pinned
// and/or archived), and only when a flag actually moved.
func (d *DB) SetPinned(id string, pinned bool) error {
	if pinned {
		if _, err := d.Get(id); err != nil {
			return err
		}
		unlock, err := d.lockHeraTaskAdmission(id)
		if err != nil {
			return err
		}
		defer unlock()
	}
	oldArchived, oldPinned, err := d.setPinnedLocked(id, pinned)
	if err != nil {
		return err
	}
	emitSectionChange(id, oldArchived, oldPinned, oldArchived && !pinned, pinned)
	return nil
}

func (d *DB) setPinnedLocked(id string, pinned bool) (oldArchived, oldPinned bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if gerr := residentGuard(d.conn, id); gerr != nil {
		return false, false, gerr
	}
	var a, p int
	if qerr := d.conn.QueryRow(`SELECT archived, pinned FROM tasks WHERE id=?`, id).Scan(&a, &p); qerr != nil && !errors.Is(qerr, sql.ErrNoRows) {
		return false, false, qerr
	}
	var res sql.Result
	if pinned {
		res, err = d.conn.Exec(`UPDATE tasks SET pinned=1, archived=0 WHERE id=?`, id)
	} else {
		res, err = d.conn.Exec(`UPDATE tasks SET pinned=0 WHERE id=?`, id)
	}
	if err != nil {
		return false, false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return false, false, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
	}
	return a != 0, p != 0, nil
}

// SetStatus writes only the status column and its derived timestamps
// (started_at / ended_at), mirroring model.Task.SetStatus's timestamp rules.
// Used by the task list's manual status-cycle so a stale in-memory snapshot
// can't clobber other columns — most importantly `name`, which a background
// autoname (Haiku) rename may have just rewritten in the DB. Emits the same
// status-changed / completed events as the full-row Update path so downstream
// consumers (hera, idle watcher) see the transition regardless of write path.
func (d *DB) SetStatus(id string, s model.Status) error {
	_, err := d.setStatus(id, s, nil)
	return err
}

func (d *DB) setStatus(id string, s model.Status, expected *model.Status) (bool, error) {
	oldStatus, err := d.setStatusLocked(id, s, expected)
	if err != nil {
		return false, err
	}
	if expected != nil && oldStatus != *expected {
		return false, nil
	}
	if oldStatus != s {
		events.Emit(model.EventTypeTaskStatusChanged, id, map[string]string{
			"from": oldStatus.String(),
			"to":   s.String(),
		})
		if s == model.StatusComplete {
			events.Emit(model.EventTypeTaskCompleted, id, nil)
		}
		events.EmitTaskUpdated(id, model.TaskFieldStatus)
	}
	return oldStatus != s, nil
}

func (d *DB) setStatusLocked(id string, s model.Status, expected *model.Status) (model.Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if gerr := residentGuard(d.conn, id); gerr != nil {
		return model.StatusPending, gerr
	}
	var oldStatusStr, startedStr, endedStr string
	if err := d.conn.QueryRow(`SELECT status, started_at, ended_at FROM tasks WHERE id=?`, id).Scan(&oldStatusStr, &startedStr, &endedStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.StatusPending, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
		}
		return model.StatusPending, err
	}
	oldStatus, _ := model.ParseStatus(oldStatusStr)
	if expected != nil && oldStatus != *expected {
		return oldStatus, nil
	}

	// No-op fast path: a same-status set must not touch the row. Without this,
	// model.SetStatus(Complete) on an already-complete task would re-stamp
	// ended_at to time.Now() and the UPDATE would persist the drift. The caller
	// suppresses the event when oldStatus == s, so returning here is equivalent
	// minus the wasted write.
	if oldStatus == s {
		return oldStatus, nil
	}

	// Reuse model.Task.SetStatus so the started_at/ended_at rules stay in one
	// place (set started_at on first InProgress, stamp ended_at on Complete).
	tmp := &model.Task{Status: oldStatus, StartedAt: parseTime(startedStr), EndedAt: parseTime(endedStr)}
	tmp.SetStatus(s)

	res, err := d.conn.Exec(`UPDATE tasks SET status=?, started_at=?, ended_at=? WHERE id=?`,
		tmp.Status.String(), formatTime(tmp.StartedAt), formatTime(tmp.EndedAt), id)
	if err != nil {
		return oldStatus, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return oldStatus, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
	}
	return oldStatus, nil
}

// FindByNameProject returns the first non-archived task matching (name,
// project), or (nil, nil) if no match. Used by task_create idempotency to
// detect duplicate orchestration sub-tasks before spawning a second worktree.
// Archived tasks are excluded so a stale stack does not block reuse of the
// same slug.
func (d *DB) FindByNameProject(name, project string) (*model.Task, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	row := d.conn.QueryRow(`SELECT `+taskColumns+` FROM tasks WHERE kind='' AND name=? AND project=? AND archived=0 LIMIT 1`, name, project)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (d *DB) Delete(id string) error {
	// Run both DELETEs in one transaction so a crash between them can't
	// leave orphan task_messages rows pointing at a deleted from/to ID
	// (such rows could never be acked, and would still count against the
	// surviving peer's unread cap).
	return d.WithTx(func(tx *sql.Tx) error {
		if err := residentGuard(tx, id); err != nil {
			return err
		}
		if err := graduationPendingGuard(tx, id); err != nil {
			return err
		}
		if err := heraReclaimAdmissionGuard(tx, id); err != nil {
			return err
		}
		if err := d.queuePurgedTaskBoard(tx, id); err != nil {
			return err
		}
		res, err := tx.Exec(`DELETE FROM tasks WHERE id=?`, id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return fmt.Errorf("%w: %s", ErrTaskNotFound, id)
		}
		// SQLite doesn't enforce an FK here because tasks are soft-archivable
		// (we'd need a delete trigger that the archived rows wouldn't fire);
		// this is the app-level equivalent.
		if _, err := tx.Exec(`DELETE FROM task_messages WHERE from_task_id=? OR to_task_id=?`, id, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM task_meta WHERE task_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM task_usage_turns WHERE task_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM task_usage_sessions WHERE task_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM task_pr_links WHERE task_id=?`, id); err != nil {
			return err
		}
		// End every live hera binding for the deleted task. Deletion is the only
		// task lifecycle event that ends bindings — SetArchived deliberately
		// leaves them intact because archive is resumable. There is no FK from
		// hera_bindings.argus_task_id to tasks (argus_task_id is plain TEXT), so
		// this app-level cleanup is what severs the link. Bindings are ended
		// (ended_at stamped), not deleted, so the role's binding history survives.
		// Deleting a resident worker's task from the Tasks list is a human
		// nuke the resident must hear about; record it before the binding ends
		// (the role must still resolve as a live resident worker).
		if err := queueResidentTaskDeleteNotices(tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(
			`UPDATE hera_bindings SET ended_at=?, end_reason=? WHERE argus_task_id=? AND ended_at IS NULL`,
			formatTime(time.Now()), heraEndReasonTaskDeleted, id,
		); err != nil {
			return err
		}
		clearDeadRoleMailAfterEnd(tx, heraEndReasonTaskDeleted)
		return nil
	})
}

func (d *DB) Get(id string) (*model.Task, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	row := d.conn.QueryRow(`SELECT `+taskColumns+` FROM tasks WHERE id=?`, id)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

// PruneCompleted deletes every task with status='complete' and returns them,
// except a task that still holds a live Hera role binding
// (hera_bindings.ended_at IS NULL) — hera_bindings has no foreign key to
// tasks, so deleting such a task's row would leave its Hera role pointing at
// a task that no longer exists instead of properly ending it. skippedHeraBound
// reports how many otherwise-eligible completed tasks were left in place for
// that reason.
func (d *DB) PruneCompleted() (pruned []*model.Task, skippedHeraBound int, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	ids, err := d.taskIDsWhereLocked("status='complete'")
	if err != nil {
		return nil, 0, err
	}
	return d.pruneTasksLocked(ids, false, 0)
}

// PruneTasks deletes exactly the given task IDs, re-verifying at delete time
// that each has no live Hera role binding (`hera_bindings.ended_at IS NULL`)
// — the same guard PruneCompleted has always applied, generalized to an
// explicit candidate set instead of an implicit "all status=complete" query.
// An ID that fails this guard is skipped (counted in skippedHeraBound), not
// deleted. This does NOT independently re-check status/archived — selecting
// the right set of IDs to pass in is the caller's responsibility (e.g. the
// merge-safety review popup's cached, already-reviewed candidate snapshot);
// the live-binding guard is the one invariant every caller shares and that
// is unsafe to skip (see openspec add-merge-safety-review design.md).
func (d *DB) PruneTasks(ids []string) (pruned []*model.Task, skippedHeraBound int, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pruneTasksLocked(ids, false, 0)
}

// PruneHeraReclaimedTask is for reclaim callers after verifying owner
// retirement and removing the worktree. The durable stop must be settled.
func (d *DB) PruneHeraReclaimedTask(id string) (pruned []*model.Task, skippedHeraBound int, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pruneTasksLocked([]string{id}, true, 0)
}

// StuckTaskCandidate pairs a task matching the merge-safety review's
// stuck-task predicate with the name of the Hera orchestrator its most
// recent hera_roles/hera_bindings row belonged to (5a-cleanup-tree-view).
// Orchestrator is empty when the task never held a Hera role at all — a
// plain non-Hera task can still match the stuck-task predicate for unrelated
// reasons. Hera never hard-deletes role/binding/orchestrator rows on archive
// or nuke, so this reaches back through ended, archived, and nuked bindings
// alike; a task that has held roles across more than one orchestrator over
// time resolves to the most recent binding by started_at.
type StuckTaskCandidate struct {
	Task         *model.Task
	Orchestrator string
}

// StuckTaskCandidates returns every task matching the merge-safety review's
// stuck-task predicate (openspec add-merge-safety-review): archived,
// status='in_review', and holding no live Hera role binding
// (hera_bindings.ended_at IS NULL). This is the daemon-side candidate set for
// the global Cleanup action's on-demand classification — a task Hera still
// owns is excluded up front rather than merely relying on PruneTasks' own
// (re-verified) guard at delete time.
//
// Each result also carries the resolved Orchestrator name (5a-cleanup-tree-
// view, see StuckTaskCandidate) via a correlated subquery over
// hera_bindings/hera_roles/hera_orchestrators keyed on the task id, joining
// through hera_roles.orchestrator_id (the role's own NOT NULL FK) rather than
// hera_bindings' denormalized copy, and ordered by hera_bindings.started_at
// DESC so a task with more than one historical binding resolves to the most
// recent orchestrator.
func (d *DB) StuckTaskCandidates() ([]*StuckTaskCandidate, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rows, err := d.conn.Query(`SELECT ` + taskColumns + `,
		(SELECT ho.name FROM hera_bindings hb
		 JOIN hera_roles hr ON hr.id = hb.role_id
		 JOIN hera_orchestrators ho ON ho.id = hr.orchestrator_id
		 WHERE hb.argus_task_id = t.id AND ho.solo_task_id IS NULL
		 ORDER BY hb.started_at DESC LIMIT 1) AS orchestrator_name
		FROM tasks t
		WHERE t.kind='' AND t.archived=1 AND t.status='in_review'
		AND NOT EXISTS (SELECT 1 FROM hera_bindings hb WHERE hb.argus_task_id=t.id AND hb.ended_at IS NULL)
		ORDER BY t.created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("query stuck task candidates: %w", err)
	}
	defer rows.Close()

	var out []*StuckTaskCandidate
	for rows.Next() {
		var orchName sql.NullString
		t, err := scanTaskExtra(rows, &orchName)
		if err != nil {
			continue
		}
		out = append(out, &StuckTaskCandidate{Task: t, Orchestrator: orchName.String})
	}
	return out, rows.Err()
}

// CoordinatorTaskForOrchestrator resolves the argus task most recently bound
// as orchestrator name's coordinator role (add-coordinator-inferred-safety):
// hera_orchestrators (by name) -> hera_roles (kind='coordinator') ->
// hera_bindings, most recent by started_at — mirroring StuckTaskCandidates'
// own correlated-subquery style, including reaching through ended, archived,
// and nuked rows alike (Hera never hard-deletes them).
//
// ok is false, with a nil error, when no such coordinator task row exists —
// e.g. the orchestrator name never resolves, or its coordinator role/binding
// was pruned before this feature existed. Callers MUST treat that as
// "unresolvable" and fail closed, not as an error.
func (d *DB) CoordinatorTaskForOrchestrator(name string) (*model.Task, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	//nolint:gosec // G202: qualifyColumns(taskColumns) is a fixed compile-time column list; name is a bound parameter.
	row := d.conn.QueryRow(`SELECT `+qualifyColumns("t", taskColumns)+`
		FROM tasks t
		JOIN hera_bindings hb ON hb.argus_task_id = t.id
		JOIN hera_roles hr ON hr.id = hb.role_id AND hr.kind = 'coordinator'
		JOIN hera_orchestrators ho ON ho.id = hr.orchestrator_id
		WHERE ho.name = ? AND ho.solo_task_id IS NULL
		ORDER BY hb.started_at DESC LIMIT 1`, name)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("resolve coordinator task for orchestrator %q: %w", name, err)
	}
	return t, true, nil
}

// taskIDsWhereLocked returns the IDs of every task matching the given raw
// SQL WHERE fragment. Callers control the fragment (never user input), so
// this is a plain string concatenation, matching this file's existing
// convention (e.g. the notLiveHeraBound fragment below).
func (d *DB) taskIDsWhereLocked(whereSQL string) ([]string, error) {
	//nolint:gosec // G202: whereSQL is a fixed literal supplied by the caller, never user input.
	q := `SELECT id FROM tasks WHERE kind='' AND (` + whereSQL + `)`
	rows, err := d.conn.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// pruneTasksLocked assumes d.mu is already held. It selects, from exactly
// the given ids, those with no live Hera binding, returns them, and deletes
// them in the same pass every existing caller relies on for atomicity.
func (d *DB) pruneTasksLocked(ids []string, reclaim bool, archivedRoleID int64) (pruned []*model.Task, skippedHeraBound int, err error) {
	if len(ids) == 0 {
		return nil, 0, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	inClause := `kind='' AND id IN (` + strings.Join(placeholders, ",") + `)`
	// A pending graduate is also kept: deleting it would drop the restart intent
	// (see graduationPendingGuard).
	notLiveHeraBound := `hera_reclaim_pid=0 AND id NOT IN (SELECT argus_task_id FROM hera_bindings WHERE ended_at IS NULL AND NOT EXISTS (SELECT 1 FROM hera_orchestrators solo WHERE solo.id=hera_bindings.orchestrator_id AND solo.solo_task_id IS NOT NULL)) AND id NOT IN (SELECT task_id FROM task_meta WHERE namespace='hera' AND key='` + HeraMetaKeyGraduationPendingRestart + `')` +
		// The PR poller watches a handed-off task until its PR settles.
		` AND id NOT IN (` + handoffOpenSQL + `)`
	if !reclaim {
		notLiveHeraBound += ` AND NOT ` + heraReclaimOwnsTaskSQL
	}

	tx, err := d.conn.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	if archivedRoleID != 0 {
		if _, err := tx.Exec(`UPDATE hera_bindings SET ended_at=?, end_reason=?
			WHERE role_id=? AND argus_task_id=? AND ended_at IS NULL`, formatTime(time.Now()), HeraEndReasonAccepted, archivedRoleID, ids[0]); err != nil {
			return nil, 0, err
		}
		notLiveHeraBound += ` AND archived=1 AND pinned=0`
	}

	//nolint:gosec // G202: inClause is a fixed list of `?` literals and notLiveHeraBound is a constant; ids are bound parameters.
	selectQ := `SELECT ` + taskColumns + ` FROM tasks WHERE ` + inClause + ` AND ` + notLiveHeraBound
	rows, err := tx.Query(selectQ, args...)
	if err != nil {
		return nil, 0, err
	}
	for rows.Next() {
		if t, err := scanTask(rows); err == nil {
			pruned = append(pruned, t)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	//nolint:gosec // G202: inClause is a fixed list of `?` literals and notLiveHeraBound is a constant; ids are bound parameters.
	countQ := `SELECT COUNT(*) FROM tasks WHERE ` + inClause + ` AND NOT (` + notLiveHeraBound + `)`
	if err := tx.QueryRow(countQ, args...).Scan(&skippedHeraBound); err != nil {
		return nil, 0, err
	}

	if len(pruned) == 0 {
		return nil, skippedHeraBound, nil
	}

	//nolint:gosec // G202: predicates contain constants and placeholders; IDs are bound.
	deleteLinksQ := `DELETE FROM task_pr_links WHERE task_id IN (SELECT id FROM tasks WHERE ` + inClause + ` AND ` + notLiveHeraBound + `)`
	if _, err := tx.Exec(deleteLinksQ, args...); err != nil {
		return nil, 0, err
	}
	for _, task := range pruned {
		if err := d.queuePurgedTaskBoard(tx, task.ID); err != nil {
			return nil, 0, err
		}
	}
	//nolint:gosec // G202: predicates contain constants and placeholders; IDs are bound.
	deleteQ := `DELETE FROM tasks WHERE ` + inClause + ` AND ` + notLiveHeraBound
	if _, err := tx.Exec(deleteQ, args...); err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return pruned, skippedHeraBound, nil
}

// WorktreePaths returns the set of all non-empty worktree paths currently in the DB.
// Returns an error if the query fails — callers should skip orphan sweep on error
// to avoid treating all worktrees as orphans.
func (d *DB) WorktreePaths() (map[string]bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rows, err := d.conn.Query(`SELECT worktree FROM tasks WHERE worktree != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	paths := make(map[string]bool)
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err == nil {
			paths[p] = true
		}
	}
	return paths, nil
}

// TaskBackendMove is the set of task columns a move to another agent CLI
// rewrites together. It is also the shape returned for rollback.
type TaskBackendMove struct {
	Backend       string
	Model         string
	Account       string
	AccountRouted bool
	SessionID     string
	Prompt        string
}

// SetTaskBackendMove writes the backend-move columns in one statement and
// returns the previous values so a failed restart can restore them. Nothing
// else on the row is touched, so a concurrent status/result write is never
// clobbered (unlike a whole-row Update).
func (d *DB) SetTaskBackendMove(id string, m TaskBackendMove) (TaskBackendMove, error) {
	prev, err := d.setTaskBackendMoveLocked(id, m)
	if err != nil {
		return TaskBackendMove{}, err
	}
	var fields []string
	if prev.Backend != m.Backend || prev.Model != m.Model || prev.SessionID != m.SessionID {
		fields = append(fields, model.TaskFieldRuntime)
	}
	if prev.Account != m.Account || prev.AccountRouted != m.AccountRouted {
		fields = append(fields, model.TaskFieldAccount)
	}
	events.EmitTaskUpdated(id, fields...)
	return prev, nil
}

func (d *DB) setTaskBackendMoveLocked(id string, m TaskBackendMove) (TaskBackendMove, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if gerr := residentGuard(d.conn, id); gerr != nil {
		return TaskBackendMove{}, gerr
	}
	var prev TaskBackendMove
	var routed int
	err := d.conn.QueryRow(`SELECT backend, model, account, account_routed, session_id, prompt FROM tasks WHERE id=?`, id).
		Scan(&prev.Backend, &prev.Model, &prev.Account, &routed, &prev.SessionID, &prev.Prompt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TaskBackendMove{}, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
		}
		return TaskBackendMove{}, err
	}
	prev.AccountRouted = routed != 0
	if _, err := d.conn.Exec(`UPDATE tasks SET backend=?, model=?, account=?, account_routed=?, session_id=?, prompt=? WHERE id=?`,
		m.Backend, m.Model, m.Account, boolToInt(m.AccountRouted), m.SessionID, m.Prompt, id); err != nil {
		return TaskBackendMove{}, err
	}
	return prev, nil
}

// ErrTaskRuntimeChanged means a concurrent edit invalidated the runtime snapshot.
var ErrTaskRuntimeChanged = errors.New("task runtime revision changed")

// TaskRuntimeUpdate is the runtime-settings projection SetTaskRuntime writes.
type TaskRuntimeUpdate struct {
	Expected        *model.Task
	SessionID       *string
	Backend         string
	Model           string
	SandboxOverride string
	Sandboxed       bool
	Prompt          string
}

// SetTaskRuntime conditionally writes runtime settings and an optional discovered
// session ID while preserving unrelated columns.
// It returns the row as it was before the write.
func (d *DB) SetTaskRuntime(id string, u TaskRuntimeUpdate) (*model.Task, error) {
	old, err := d.setTaskRuntimeLocked(id, u)
	if err != nil {
		return nil, err
	}
	cur := *old
	if u.SessionID != nil {
		cur.SessionID = *u.SessionID
	}
	cur.Backend, cur.Model, cur.SandboxOverride, cur.Sandboxed, cur.Prompt = u.Backend, u.Model, u.SandboxOverride, u.Sandboxed, u.Prompt
	fields := model.ChangedTaskFields(old, &cur)
	if old.Prompt != cur.Prompt {
		fields = append(fields, model.TaskFieldRuntime)
	}
	events.EmitTaskUpdated(id, fields...)
	return old, nil
}

func (d *DB) setTaskRuntimeLocked(id string, u TaskRuntimeUpdate) (*model.Task, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.conn.QueryRow(`SELECT `+taskColumns+` FROM tasks WHERE id=?`, id)
	old, err := scanTask(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
		}
		return nil, err
	}
	var sessionID any
	if u.SessionID != nil {
		sessionID = *u.SessionID
	}
	query := `UPDATE tasks SET backend=?, model=?, sandbox_override=?, sandboxed=?, prompt=?, session_id=COALESCE(?, session_id) WHERE id=?`
	args := []any{u.Backend, u.Model, u.SandboxOverride, boolToInt(u.Sandboxed), u.Prompt, sessionID, id}
	if expected := u.Expected; expected != nil {
		query += ` AND backend=? AND model=? AND sandbox_override=? AND prompt=? AND session_id=?`
		args = append(args, expected.Backend, expected.Model, expected.SandboxOverride, expected.Prompt, expected.SessionID)
	}
	result, err := d.conn.Exec(query, args...)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrTaskRuntimeChanged
	}
	return old, nil
}

// TaskWorktreeRow is the minimal task projection `argus doctor` needs to map a
// running dev-stack process back to its task.
type TaskWorktreeRow struct {
	ID       string
	Name     string
	Worktree string
	Status   model.Status
	Archived bool
}

// ReadTaskWorktreesReadOnly lists every task row that has a worktree via a
// read-only open of the database at path (never migrates or writes). A missing
// file yields no rows and no error.
func ReadTaskWorktreesReadOnly(path string) ([]TaskWorktreeRow, error) {
	if _, statErr := os.Stat(path); statErr != nil {
		return nil, nil
	}
	conn, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String()+"?mode=ro&_pragma=busy_timeout(2000)")
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	rows, err := conn.Query(`SELECT id, name, status, archived, worktree FROM tasks WHERE kind = '' AND worktree != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskWorktreeRow
	for rows.Next() {
		var r TaskWorktreeRow
		var status string
		var archived int
		if err := rows.Scan(&r.ID, &r.Name, &status, &archived, &r.Worktree); err != nil {
			return nil, err
		}
		r.Status, _ = model.ParseStatus(status)
		r.Archived = archived != 0
		out = append(out, r)
	}
	return out, rows.Err()
}
