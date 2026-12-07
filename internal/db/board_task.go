package db

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/argus-foundry/argus/internal/gitutil"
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
			return next, fmt.Errorf("%w: task.blocker: a blocked task needs a kind (aaron, external, waiting_turn or stuck) and a one-line detail of at most 240 bytes", ErrHeraBoardInvalid)
		}
	case HeraBoardTaskPending, HeraBoardTaskInProgress, HeraBoardTaskReadyToRelease, HeraBoardTaskDeferred:
		if p.Blocker.Set && next.Blocker != nil {
			return next, fmt.Errorf("%w: task.blocker: only a blocked task takes a blocker, not state %q", ErrHeraBoardInvalid, next.State)
		}
		next.Blocker = nil
	default:
		return next, fmt.Errorf("%w: task.state %q: must be pending, in_progress, blocked, ready_to_release or deferred", ErrHeraBoardInvalid, next.State)
	}
	return next, nil
}

// CheckBoardTaskContent rejects authored fields a task does not take.
func CheckBoardTaskContent(subject, body string, p HeraBoardMetadataPatch, structure []*HeraBoardStructure) error {
	if len(structure) != 0 {
		return fmt.Errorf("%w: options: not allowed on a task", ErrHeraBoardInvalid)
	}
	if p.Blocking != nil || p.Trigger != nil || p.TriggerPending != nil || p.Command != nil {
		return fmt.Errorf("%w: blocking, trigger, trigger_pending and command: not allowed on a task", ErrHeraBoardInvalid)
	}
	return CheckBoardText(subject, body)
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
		return fmt.Errorf("%w: task.work_link: needs a positive id and kind role or plan_node", ErrHeraBoardInvalid)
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
		return fmt.Errorf("%w: role %d: not an active coordinator, so it cannot own a task", ErrHeraBoardInvalid, roleID)
	}
	return err
}

func encodeBoardTask(record boardTaskRecord, observation boardTaskObservation) (string, string, error) {
	data, err := json.Marshal(record)
	if err != nil {
		return "", "", err
	}
	evidence, err := json.Marshal(observation)
	return string(data), string(evidence), err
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
