package db

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/uxlog"
)

const (
	HeraBoardKindTask = "task"

	HeraBoardTaskPending        = "pending"
	HeraBoardTaskInProgress     = "in_progress"
	HeraBoardTaskBlocked        = "blocked"
	HeraBoardTaskReadyToRelease = "ready_to_release"
	HeraBoardTaskDeferred       = "deferred"
	HeraBoardTaskDone           = "done"

	HeraBoardTaskLinkRole     = "role"
	HeraBoardTaskLinkPlanNode = "plan_node"
)

type HeraBoardTask struct {
	State          string                 `json:"state"`
	EffectiveState string                 `json:"effective_state"`
	StateDetail    string                 `json:"state_detail,omitempty"`
	Blocker        *HeraBoardTaskBlocker  `json:"blocker,omitempty"`
	WorkLink       *HeraBoardTaskWorkLink `json:"work_link,omitempty"`
	PRURL          string                 `json:"pr_url,omitempty"`
	AllowNoCI      bool                   `json:"allow_no_ci"`
	Evidence       HeraBoardTaskEvidence  `json:"evidence"`

	record      boardTaskRecord
	observation boardTaskObservation
}

type HeraBoardTaskBlocker struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

type HeraBoardTaskWorkLink struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
}

// HeraBoardTaskField distinguishes omission (leave the existing field alone)
// from explicit null (clear the field).
type HeraBoardTaskField[T any] struct {
	Set   bool
	Value *T
}

func (f *HeraBoardTaskField[T]) UnmarshalJSON(raw []byte) error {
	f.Set = true
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(&f.Value)
}

type HeraBoardTaskPatch struct {
	State     *string                                   `json:"state"`
	Blocker   HeraBoardTaskField[HeraBoardTaskBlocker]  `json:"blocker"`
	WorkLink  HeraBoardTaskField[HeraBoardTaskWorkLink] `json:"work_link"`
	PRURL     HeraBoardTaskField[string]                `json:"pr_url"`
	AllowNoCI *bool                                     `json:"allow_no_ci"`
}

type boardTaskRecord struct {
	State   string                 `json:"state"`
	Blocker *HeraBoardTaskBlocker  `json:"blocker,omitempty"`
	Work    *HeraBoardTaskWorkLink `json:"work_link,omitempty"`
	PRURL   string                 `json:"pr_url,omitempty"`
	Grant   *boardTaskGrant        `json:"no_ci_grant,omitempty"`
}

type boardTaskGrant struct {
	PRURL   string `json:"pr_url"`
	HeadSHA string `json:"head_sha"`
}

func validBoardTaskBlocker(b *HeraBoardTaskBlocker) bool {
	if b == nil || len(b.Detail) > 240 || !utf8.ValidString(b.Detail) || strings.TrimSpace(b.Detail) == "" {
		return false
	}
	if strings.ContainsFunc(b.Detail, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) {
		return false
	}
	switch b.Kind {
	case "aaron", "external", "waiting_turn", "stuck":
		return true
	}
	return false
}

func mergeBoardTaskState(next boardTaskRecord, p *HeraBoardTaskPatch) (boardTaskRecord, error) {
	if p.State != nil {
		next.State = *p.State
	}
	if p.Blocker.Set {
		next.Blocker = p.Blocker.Value
	}
	switch next.State {
	case HeraBoardTaskBlocked:
		if !validBoardTaskBlocker(next.Blocker) {
			return next, ErrHeraBoardInvalid
		}
	case HeraBoardTaskPending, HeraBoardTaskInProgress, HeraBoardTaskReadyToRelease, HeraBoardTaskDeferred:
		if p.Blocker.Set && next.Blocker != nil {
			return next, ErrHeraBoardInvalid
		}
		next.Blocker = nil
	default:
		return next, ErrHeraBoardInvalid
	}
	return next, nil
}

func ValidBoardTaskContent(subject, body string, p HeraBoardMetadataPatch, structure []*HeraBoardStructure) bool {
	return ValidBoardText(subject, body) && len(structure) == 0 && p.Blocking == nil && p.Trigger == nil && p.TriggerPending == nil && p.Command == nil
}

func mergeBoardTask(tx *sql.Tx, roleID int64, before *HeraBoardTask, p *HeraBoardTaskPatch, now time.Time) (boardTaskRecord, boardTaskObservation, error) {
	var next boardTaskRecord
	var observed boardTaskObservation
	if before != nil {
		next, observed = before.record, before.observation
	}
	if p == nil {
		p = &HeraBoardTaskPatch{}
	}
	next, err := mergeBoardTaskState(next, p)
	if err != nil {
		return next, observed, err
	}
	oldWork, oldPR := next.Work, next.PRURL
	if p.WorkLink.Set {
		next.Work = p.WorkLink.Value
	}
	if p.PRURL.Set {
		next.PRURL = ""
		if p.PRURL.Value != nil {
			var err error
			next.PRURL, err = gitutil.ParsePRURL(*p.PRURL.Value)
			if err != nil {
				return next, observed, fmt.Errorf("%w: %w", ErrHeraBoardInvalid, err)
			}
		}
	}
	workChanged := !reflect.DeepEqual(oldWork, next.Work)
	if workChanged {
		if err := validateBoardTaskWork(tx, roleID, next.Work); err != nil {
			return next, observed, err
		}
		observed.WorkAvailability, observed.RoleStatus, observed.NodeStatus, observed.DerivedPRURL = "", "", "", ""
	}
	if next.PRURL == "" || workChanged {
		recorded, err := readBoardTaskDerivedPR(tx, next.Work)
		if err != nil {
			return next, observed, err
		}
		if recorded != "" {
			observed.DerivedPRURL = recorded
		}
	}
	tracked, _ := trackedBoardTaskPR(next, observed)
	if !strings.EqualFold(observed.PR.URL, tracked) {
		observed.PR = HeraBoardTaskPRObservation{}
	}
	if workChanged || oldPR != next.PRURL || next.State != HeraBoardTaskReadyToRelease || (p.AllowNoCI != nil && !*p.AllowNoCI) {
		next.Grant = nil
	}
	if p.AllowNoCI != nil && *p.AllowNoCI {
		if next.State != HeraBoardTaskReadyToRelease || !observed.PR.noCICandidate(tracked, now) {
			return next, observed, fmt.Errorf("%w: allow_no_ci requires ready_to_release and fresh open non-draft PR evidence with no checks on the current head", ErrHeraBoardInvalid)
		}
		next.Grant = &boardTaskGrant{PRURL: tracked, HeadSHA: observed.PR.HeadSHA}
	}
	return next, observed, nil
}

// Read the bound task's recorded PR inside the authoring/settlement transaction
// so a newly linked PR cannot slip past the Done or override checks before the
// next evidence poll. Keep a prior discovery when the record is unavailable.
func readBoardTaskDerivedPR(tx interface {
	QueryRow(string, ...any) *sql.Row
}, work *HeraBoardTaskWorkLink) (string, error) {
	if work == nil {
		return "", nil
	}
	var raw string
	err := tx.QueryRow(`SELECT COALESCE(p.url,m.value,'') FROM hera_bindings b
		LEFT JOIN task_pr_links p ON p.task_id=b.argus_task_id
		LEFT JOIN task_meta m ON m.task_id=b.argus_task_id AND m.namespace='pr' AND m.key='url'
		WHERE b.role_id=? ORDER BY (b.ended_at IS NULL) DESC,b.id DESC LIMIT 1`, work.ID).Scan(&raw)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	url, _ := gitutil.ParsePRURL(raw)
	return url, nil
}

func validateBoardTaskWork(tx *sql.Tx, roleID int64, link *HeraBoardTaskWorkLink) error {
	if link == nil {
		return nil
	}
	if link.ID <= 0 || (link.Kind != HeraBoardTaskLinkRole && link.Kind != HeraBoardTaskLinkPlanNode) {
		return ErrHeraBoardInvalid
	}
	// Plan nodes are durable worker role IDs, retained on materialization.
	var scoped bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM hera_roles owner JOIN hera_roles target
		ON target.orchestrator_id=owner.orchestrator_id WHERE owner.id=? AND target.id=?
		AND (?='role' OR target.kind='worker'))`, roleID, link.ID, link.Kind).Scan(&scoped)
	if err == nil && !scoped {
		return fmt.Errorf("%w: work link must belong to the owning orchestrator", ErrHeraBoardInvalid)
	}
	return err
}

func boardTaskOwner(tx *sql.Tx, roleID int64) error {
	var active bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM hera_roles r JOIN hera_orchestrators o ON o.id=r.orchestrator_id
		WHERE r.id=? AND r.kind='coordinator' AND r.archived_at IS NULL AND r.nuked_at IS NULL
		AND o.archived_at IS NULL AND o.nuked_at IS NULL)`, roleID).Scan(&active)
	if err == nil && !active {
		return ErrHeraBoardInvalid
	}
	return err
}

func (d *DB) writeHeraBoardTask(roleID, id int64, subject, body string, p HeraBoardMetadataPatch, structure []*HeraBoardStructure) (*HeraBoardItem, bool, error) {
	var item *HeraBoardItem
	var changed bool
	err := d.WithTx(func(tx *sql.Tx) error {
		var err error
		item, changed, err = writeBoardTaskTx(tx, roleID, id, subject, body, p, structure)
		return err
	})
	logBoardTask("write", roleID, id, changed && err == nil, err)
	return item, changed && err == nil, err
}

func writeBoardTaskTx(tx *sql.Tx, roleID, id int64, subject, body string, p HeraBoardMetadataPatch, structure []*HeraBoardStructure) (*HeraBoardItem, bool, error) {
	if !ValidBoardTaskContent(subject, body, p, structure) {
		return nil, false, ErrHeraBoardInvalid
	}
	var item *HeraBoardItem
	if err := boardTaskOwner(tx, roleID); err != nil {
		return nil, false, err
	}
	now := time.Now()
	var before *HeraBoardTask
	if id != 0 {
		var err error
		item, err = scanBoard(tx.QueryRow(`SELECT `+boardColumns+` FROM hera_board_items WHERE role_id=? AND id=?`, roleID, id))
		if err != nil {
			return nil, false, err
		}
		if item.Kind != HeraBoardKindTask {
			return nil, false, ErrHeraBoardInvalid
		}
		if item.Resolved {
			return nil, false, ErrHeraBoardResolved
		}
		before = item.Task
		now = nextBoardRevision(item.UpdatedAt)
	}
	next, observed, err := mergeBoardTask(tx, roleID, before, p.Task, time.Now())
	if err != nil {
		return nil, false, err
	}
	if before != nil && reflect.DeepEqual(before.record, next) && item.Subject == subject && item.Body == body {
		return item, false, nil
	}
	record, evidence, err := encodeBoardTask(next, observed)
	if err != nil {
		return nil, false, err
	}
	if before == nil {
		res, err := tx.Exec(`INSERT INTO hera_board_items(role_id,kind,subject,body,created_at,updated_at,is_read,task_data,task_evidence)
			VALUES(?,'task',?,?,?,?,1,?,?)`, roleID, subject, body, formatTime(now), formatTime(now), record, evidence)
		if err != nil {
			return nil, false, err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return nil, false, err
		}
	} else if _, err := tx.Exec(`UPDATE hera_board_items SET subject=?,body=?,updated_at=?,task_data=?,task_evidence=? WHERE id=?`, subject, body, formatTime(now), record, evidence, id); err != nil {
		return nil, false, err
	}
	item, err = scanBoard(tx.QueryRow(`SELECT `+boardColumns+` FROM hera_board_items WHERE id=?`, id))
	return item, err == nil, err
}

func encodeBoardTask(record boardTaskRecord, observation boardTaskObservation) (string, string, error) {
	data, err := json.Marshal(record)
	if err != nil {
		return "", "", err
	}
	evidence, err := json.Marshal(observation)
	return string(data), string(evidence), err
}

func resolveBoardTask(tx *sql.Tx, i *HeraBoardItem, outcome, note string) (bool, error) {
	if !ValidBoardTaskResolution(outcome, note) {
		return false, ErrHeraBoardInvalid
	}
	if i.Resolved {
		if i.ResolutionChoice == outcome {
			return false, nil
		}
		return false, ErrHeraBoardResolved
	}
	if err := boardTaskOwner(tx, i.RoleID); err != nil {
		return false, err
	}
	task, observed, err := settleBoardTask(tx, i.Task, outcome)
	if err != nil {
		return false, err
	}
	raw, evidence, err := encodeBoardTask(task, observed)
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(`UPDATE hera_board_items SET resolved=1,resolved_by='agent',resolution_choice=?,resolution_note=?,updated_at=?,task_data=?,task_evidence=? WHERE id=?`,
		outcome, note, formatTime(nextBoardRevision(i.UpdatedAt)), raw, evidence, i.ID)
	return err == nil, err
}

func settleBoardTask(tx *sql.Tx, before *HeraBoardTask, outcome string) (boardTaskRecord, boardTaskObservation, error) {
	task := before.record
	observed := before.observation
	if outcome == "done" {
		if task.PRURL == "" {
			recorded, err := readBoardTaskDerivedPR(tx, task.Work)
			if err != nil {
				return task, observed, err
			}
			if recorded != "" {
				observed.DerivedPRURL = recorded
			}
		}
		if pr, _ := trackedBoardTaskPR(task, observed); pr != "" && !observed.PR.confirmedMerge(pr) {
			return task, observed, fmt.Errorf("%w: cannot finish a task until its tracked PR is confirmed merged (%s)", ErrHeraBoardInvalid, observed.PR.mergeDetail(pr))
		}
		task.State, task.Blocker = HeraBoardTaskDone, nil
	}
	task.Grant = nil
	return task, observed, nil
}

func logBoardTask(op string, roleID, id int64, changed bool, err error) {
	uxlog.Log("[board] task %s role=%d item=%d changed=%v err=%v", op, roleID, id, changed, err)
	slog.Debug("[board] task "+op, "role", roleID, "item", id, "changed", changed, "err", err)
}
