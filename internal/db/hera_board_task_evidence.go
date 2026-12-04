package db

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/uxlog"
)

const HeraBoardTaskPRFreshness = 5 * time.Minute

type HeraBoardTaskEvidence struct {
	WorkAvailability   string     `json:"work_availability,omitempty"`
	RoleStatus         string     `json:"role_status,omitempty"`
	NodeStatus         string     `json:"node_status,omitempty"`
	PRURL              string     `json:"pr_url,omitempty"`
	PRSource           string     `json:"pr_source,omitempty"`
	PRState            string     `json:"pr_state,omitempty"`
	PRDraft            bool       `json:"pr_draft"`
	PRHeadSHA          string     `json:"pr_head_sha,omitempty"`
	CIState            string     `json:"ci_state,omitempty"`
	ObservedAt         *time.Time `json:"observed_at,omitempty"`
	PRAvailable        bool       `json:"pr_available"`
	Fresh              bool       `json:"fresh"`
	NoCIOverrideActive bool       `json:"no_ci_override_active"`
	NoCIOverrideDetail string     `json:"no_ci_override_detail,omitempty"`
}

// HeraBoardTaskPRObservation describes one lookup of the exact PR and head.
// On a failed lookup the producer may reuse the last known state and head, with
// Available=false and ObservedAt set to the time of the failed attempt.
type HeraBoardTaskPRObservation struct {
	URL        string    `json:"url"`
	State      string    `json:"state"`
	Draft      bool      `json:"draft"`
	HeadSHA    string    `json:"head_sha"`
	CIState    string    `json:"ci_state"`
	ObservedAt time.Time `json:"observed_at"`
	Available  bool      `json:"available"`
}

// HeraBoardTaskObservation is the full evidence payload supplied by the
// producer. A blank DerivedPRURL retains the previous URL for the same work
// link. A nil PR leaves the lookup snapshot intact when the identity matches.
type HeraBoardTaskObservation struct {
	WorkAvailability string
	RoleStatus       string
	NodeStatus       string
	DerivedPRURL     string
	PR               *HeraBoardTaskPRObservation
}

type boardTaskObservation struct {
	WorkAvailability string                     `json:"work_availability,omitempty"`
	RoleStatus       string                     `json:"role_status,omitempty"`
	NodeStatus       string                     `json:"node_status,omitempty"`
	DerivedPRURL     string                     `json:"derived_pr_url,omitempty"`
	PR               HeraBoardTaskPRObservation `json:"pr"`
}

func trackedBoardTaskPR(record boardTaskRecord, observation boardTaskObservation) (url, source string) {
	if record.PRURL != "" {
		return record.PRURL, "explicit"
	}
	if record.Work != nil && observation.DerivedPRURL != "" {
		return observation.DerivedPRURL, "work_link"
	}
	return "", ""
}

func (p HeraBoardTaskPRObservation) fresh(now time.Time) bool {
	age := now.Sub(p.ObservedAt)
	return p.Available && !p.ObservedAt.IsZero() && age >= 0 && age <= HeraBoardTaskPRFreshness
}

func (p HeraBoardTaskPRObservation) noCICandidate(tracked string, now time.Time) bool {
	return tracked != "" && strings.EqualFold(p.URL, tracked) && p.fresh(now) && p.State == "open" && !p.Draft && p.CIState == "none" && p.HeadSHA != ""
}

func (p HeraBoardTaskPRObservation) confirmedMerge(tracked string) bool {
	return tracked != "" && strings.EqualFold(p.URL, tracked) && p.Available && p.State == "merged" && !p.ObservedAt.IsZero()
}

func (p HeraBoardTaskPRObservation) mergeDetail(tracked string) string {
	switch {
	case !strings.EqualFold(p.URL, tracked) || !p.Available:
		return "PR status unverified"
	case p.State == "open":
		return "PR is open"
	case p.State == "closed":
		return "PR is closed without merging"
	default:
		return "merge unverified"
	}
}

func projectBoardTask(record boardTaskRecord, observation boardTaskObservation, now time.Time, resolved bool) *HeraBoardTask {
	tracked, source := trackedBoardTaskPR(record, observation)
	pr := observation.PR
	evidence := HeraBoardTaskEvidence{
		WorkAvailability: observation.WorkAvailability, RoleStatus: observation.RoleStatus, NodeStatus: observation.NodeStatus,
		PRURL: tracked, PRSource: source,
	}
	if tracked != "" {
		evidence.PRState, evidence.CIState = "unknown", "unknown"
		if strings.EqualFold(pr.URL, tracked) {
			evidence.PRState, evidence.PRDraft, evidence.PRHeadSHA, evidence.CIState = pr.State, pr.Draft, pr.HeadSHA, pr.CIState
			if !pr.ObservedAt.IsZero() {
				evidence.ObservedAt = &pr.ObservedAt
			}
			evidence.PRAvailable = pr.Available
			evidence.Fresh = pr.fresh(now)
		}
	}
	if record.Work != nil && evidence.WorkAvailability == "" {
		evidence.WorkAvailability = "unknown"
	}
	if record.Grant != nil {
		switch {
		case !strings.EqualFold(record.Grant.PRURL, tracked):
			evidence.NoCIOverrideDetail = "Tracked PR changed"
		case pr.HeadSHA != "" && record.Grant.HeadSHA != pr.HeadSHA:
			evidence.NoCIOverrideDetail = "PR head changed"
		case !pr.noCICandidate(tracked, now):
			evidence.NoCIOverrideDetail = prReadinessDetail(evidence)
			if evidence.NoCIOverrideDetail == "" {
				evidence.NoCIOverrideDetail = "PR has checks"
			}
		default:
			evidence.NoCIOverrideActive = true
		}
	}
	task := &HeraBoardTask{
		State: record.State, EffectiveState: record.State, Blocker: record.Blocker, WorkLink: record.Work,
		PRURL: record.PRURL, AllowNoCI: record.Grant != nil, Evidence: evidence, record: record, observation: observation,
	}
	if !resolved && record.State == HeraBoardTaskReadyToRelease && tracked != "" && !pr.confirmedMerge(tracked) {
		task.StateDetail = prReadinessDetail(evidence)
		if task.StateDetail != "" {
			task.EffectiveState = HeraBoardTaskInProgress
		}
	}
	return task
}

func prReadinessDetail(e HeraBoardTaskEvidence) string {
	switch {
	case !e.PRAvailable:
		return "PR evidence unavailable"
	case e.PRState != "open":
		return "PR is " + e.PRState
	case !e.Fresh:
		return "PR evidence is stale"
	case e.PRDraft:
		return "PR is a draft"
	case e.PRHeadSHA == "":
		return "PR head is unverified"
	case e.CIState == "passing" || e.NoCIOverrideActive:
		return ""
	case e.CIState == "none":
		return "PR has no checks"
	case e.CIState == "pending":
		return "PR checks are pending"
	case e.CIState == "failing":
		return "PR checks are failing"
	default:
		return "PR checks are unverified"
	}
}

func scanBoardTask(raw, evidence string, now time.Time, resolved bool) (*HeraBoardTask, error) {
	var record boardTaskRecord
	var observation boardTaskObservation
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		return nil, fmt.Errorf("decode board task: %w", err)
	}
	if evidence != "" {
		if err := json.Unmarshal([]byte(evidence), &observation); err != nil {
			return nil, fmt.Errorf("decode board task evidence: %w", err)
		}
	}
	return projectBoardTask(record, observation, now, resolved), nil
}

// ListOpenHeraBoardTasks returns producer snapshots. Commit each refresh
// against the snapshot it started from using UpdateHeraBoardTaskEvidence.
func (d *DB) ListOpenHeraBoardTasks() ([]*HeraBoardItem, error) {
	return d.listHeraBoardItems(`SELECT ` + boardColumns + ` FROM hera_board_items WHERE kind='task' AND resolved=0 AND EXISTS(SELECT 1 FROM hera_roles r JOIN hera_orchestrators o ON o.id=r.orchestrator_id
		WHERE r.id=hera_board_items.role_id AND r.archived_at IS NULL AND r.nuked_at IS NULL
		AND o.archived_at IS NULL AND o.nuked_at IS NULL) ORDER BY id`)
}

// ReadHeraBoardTaskWork observes a work link through its stable role row.
// Planned roles keep that identity after they acquire their first binding.
func (d *DB) ReadHeraBoardTaskWork(ownerID int64, link HeraBoardTaskWorkLink) (HeraBoardTaskObservation, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var sample HeraBoardTaskObservation
	var archived, cancelled, bound bool
	err := d.conn.QueryRow(`SELECT (target.archived_at IS NOT NULL OR target.nuked_at IS NOT NULL),
		target.cancelled_at IS NOT NULL, EXISTS(SELECT 1 FROM hera_bindings WHERE role_id=target.id),
		COALESCE(s.status,'') FROM hera_roles owner JOIN hera_roles target ON target.orchestrator_id=owner.orchestrator_id
		LEFT JOIN hera_role_status s ON s.role_id=target.id WHERE owner.id=? AND target.id=?`, ownerID, link.ID).
		Scan(&archived, &cancelled, &bound, &sample.RoleStatus)
	if errors.Is(err, sql.ErrNoRows) {
		sample.WorkAvailability = "missing"
		return sample, nil
	}
	if err != nil {
		return sample, err
	}
	switch {
	case cancelled:
		sample.WorkAvailability = "cancelled"
	case archived:
		sample.WorkAvailability = "archived"
	default:
		sample.WorkAvailability = "available"
	}
	if link.Kind == HeraBoardTaskLinkPlanNode {
		switch {
		case cancelled:
			sample.NodeStatus = "cancelled"
		case bound:
			sample.NodeStatus = "materialized"
		default:
			sample.NodeStatus = "planned"
		}
	}
	sample.DerivedPRURL, err = readBoardTaskDerivedPR(d.conn, &link)
	return sample, err
}

// UpdateHeraBoardTaskEvidence compares the authored revision and cached
// evidence against the producer's snapshot. A resolved, removed, or
// superseded item is skipped. Only committed changes publish a board event.
func (d *DB) UpdateHeraBoardTaskEvidence(expected *HeraBoardItem, sample HeraBoardTaskObservation) (bool, error) {
	if expected == nil || expected.Task == nil || expected.Kind != HeraBoardKindTask {
		return false, ErrHeraBoardInvalid
	}
	changed := false
	skip := "unchanged"
	err := d.WithTx(func(tx *sql.Tx) error {
		i, err := scanBoard(tx.QueryRow(`SELECT `+boardColumns+` FROM hera_board_items WHERE role_id=? AND id=? AND kind='task' AND resolved=0`, expected.RoleID, expected.ID))
		if errors.Is(err, ErrHeraBoardNotFound) {
			skip = "task closed or removed"
			return nil
		}
		if err != nil {
			return err
		}
		if !i.UpdatedAt.Equal(expected.UpdatedAt) || i.Task.observation != expected.Task.observation {
			skip = "task snapshot superseded"
			return nil
		}
		recorded, err := readBoardTaskDerivedPR(tx, i.Task.WorkLink)
		if err != nil {
			return err
		}
		observed, reason, err := mergeBoardTaskEvidence(i.Task, sample, recorded)
		if err != nil {
			return err
		}
		if reason != "" {
			skip = reason
		}
		if observed == i.Task.observation {
			return nil
		}
		raw, err := json.Marshal(observed)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE hera_board_items SET task_evidence=? WHERE id=?`, string(raw), i.ID)
		changed = err == nil
		return err
	})
	if err == nil && !changed {
		uxlog.Log("[board] task evidence skipped role=%d item=%d reason=%s", expected.RoleID, expected.ID, skip)
		slog.Debug("[board] task evidence skipped", "role", expected.RoleID, "item", expected.ID, "reason", skip)
	} else {
		logBoardTask("evidence", expected.RoleID, expected.ID, changed && err == nil, err)
	}
	if err == nil && changed {
		d.emitBoardChanged(expected.RoleID, expected.ID, "task_evidence")
	}
	return changed && err == nil, err
}

func mergeBoardTaskEvidence(t *HeraBoardTask, sample HeraBoardTaskObservation, recorded string) (boardTaskObservation, string, error) {
	var err error
	var skip string
	observed := t.observation
	if t.WorkLink != nil {
		observed.WorkAvailability, observed.RoleStatus, observed.NodeStatus = sample.WorkAvailability, sample.RoleStatus, sample.NodeStatus
		if sample.DerivedPRURL != "" {
			observed.DerivedPRURL, err = gitutil.ParsePRURL(sample.DerivedPRURL)
			if err != nil {
				return t.observation, "", ErrHeraBoardInvalid
			}
		}
		if recorded != "" && !strings.EqualFold(recorded, observed.DerivedPRURL) {
			return t.observation, "work link PR superseded", nil
		}
	}
	tracked, _ := trackedBoardTaskPR(t.record, observed)
	if !strings.EqualFold(observed.PR.URL, tracked) {
		observed.PR = HeraBoardTaskPRObservation{}
	}
	if sample.PR != nil {
		p := *sample.PR
		p.URL, err = gitutil.ParsePRURL(p.URL)
		if err != nil || !strings.EqualFold(p.URL, tracked) || p.ObservedAt.IsZero() {
			return t.observation, "", ErrHeraBoardInvalid
		}
		p.ObservedAt = p.ObservedAt.UTC()
		if !observed.PR.confirmedMerge(tracked) && p.ObservedAt.After(observed.PR.ObservedAt) {
			observed.PR = p
		} else {
			skip = "PR observation superseded or already merged"
		}
	}
	return observed, skip, nil
}

// PrepareHeraBoardTaskEvidence accepts only a sample for the current authored
// item and the exact observation the producer began with.
func (d *DB) PrepareHeraBoardTaskEvidence(current, expected *HeraBoardItem, sample HeraBoardTaskObservation, now time.Time) (*HeraBoardTask, error) {
	if current.Resolved || current.Task == nil || !current.UpdatedAt.Equal(expected.UpdatedAt) || current.Task.observation != expected.Task.observation {
		return nil, nil
	}
	var next *HeraBoardTask
	err := d.WithTx(func(tx *sql.Tx) error {
		recorded, err := readBoardTaskDerivedPR(tx, current.Task.WorkLink)
		if err != nil {
			return err
		}
		observed, reason, err := mergeBoardTaskEvidence(current.Task, sample, recorded)
		if err != nil {
			return err
		}
		if observed == current.Task.observation {
			uxlog.Log("[board] Task evidence unchanged role=%d item=%d reason=%s", current.RoleID, current.ID, reason)
			return nil
		}
		next = projectBoardTask(current.Task.record, observed, now, false)
		return nil
	})
	return next, err
}

// CompareHeraBoardTasks orders projected Task rows for UI and recovery.
func CompareHeraBoardTasks(a, b *HeraBoardItem) int {
	if a.Resolved && b.Resolved {
		if order := b.UpdatedAt.Compare(a.UpdatedAt); order != 0 {
			return order
		}
	} else if a.Resolved {
		return 1
	} else if b.Resolved {
		return -1
	} else if order := cmp.Compare(boardTaskRank(a.Task.EffectiveState), boardTaskRank(b.Task.EffectiveState)); order != 0 {
		return order
	}
	return cmp.Compare(a.ID, b.ID)
}

func boardTaskRank(state string) int {
	switch state {
	case HeraBoardTaskReadyToRelease:
		return 0
	case HeraBoardTaskInProgress:
		return 1
	case HeraBoardTaskBlocked:
		return 2
	case HeraBoardTaskPending:
		return 3
	default:
		return 4
	}
}
