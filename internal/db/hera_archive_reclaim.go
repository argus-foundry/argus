package db

import (
	"fmt"
	"slices"
)

// HeraArchiveReclaimCandidate identifies a task by its durable archive record.
type HeraArchiveReclaimCandidate struct {
	ArchiveRecord
	OrchestratorID int64
	RoleName       string
}

// HeraArchiveReclaimCandidates includes archived descendants whose links still
// establish ownership. A restorable role may still hold its own binding.
func (d *DB) HeraArchiveReclaimCandidates(rootID, roleID int64) ([]HeraArchiveReclaimCandidate, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.heraArchiveReclaimCandidates(rootID, roleID)
}

func (d *DB) heraArchiveReclaimCandidates(rootID, roleID int64) ([]HeraArchiveReclaimCandidate, error) {
	scope, err := d.heraSubtreeOrchIDs(rootID, true)
	if err != nil {
		return nil, err
	}
	rows, err := d.conn.Query(`SELECT a.id, a.role_id, a.task_id, a.kind, a.tip_sha, a.settle_note, a.branch,
		r.orchestrator_id, r.name
		FROM hera_archive_records a
		JOIN hera_roles r ON r.id=a.role_id
		JOIN tasks t ON t.id=a.task_id
		WHERE a.id=(SELECT MAX(newer.id) FROM hera_archive_records newer WHERE newer.task_id=a.task_id)
		  AND a.id=(SELECT MAX(newer.id) FROM hera_archive_records newer WHERE newer.role_id=a.role_id)
		  AND r.kind IN ('worker','freelance') AND r.archived_at IS NOT NULL
		  AND r.nuked_at IS NULL AND r.cancelled_at IS NULL AND r.pinned_at IS NULL
		  AND t.archived=1 AND t.pinned=0 AND t.kind='' AND t.branch!=''
		  AND (r.id=? OR ?=0)
		  AND NOT EXISTS (SELECT 1 FROM hera_bindings b WHERE b.argus_task_id=t.id
		    AND b.ended_at IS NULL AND b.role_id!=r.id)
		ORDER BY COALESCE((SELECT m.value FROM task_meta m WHERE m.task_id=t.id
		  AND m.namespace='hera_archive_reclaim' AND m.key='attempted'), ''), a.id`, roleID, roleID)
	if err != nil {
		return nil, fmt.Errorf("list archive reclaim candidates: %w", err)
	}
	defer rows.Close()
	var candidates []HeraArchiveReclaimCandidate
	for rows.Next() {
		var c HeraArchiveReclaimCandidate
		if err := rows.Scan(&c.ID, &c.RoleID, &c.TaskID, &c.Kind, &c.TipSHA, &c.SettleNote, &c.Branch, &c.OrchestratorID, &c.RoleName); err != nil {
			return nil, err
		}
		if slices.Contains(scope, c.OrchestratorID) {
			candidates = append(candidates, c)
		}
	}
	return candidates, rows.Err()
}

// PruneHeraArchivedTask retires the archived role's own binding and prunes its
// task in the same transaction, after its session and Git resources are gone.
func (d *DB) PruneHeraArchivedTask(rootID int64, candidate HeraArchiveReclaimCandidate) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	current, err := d.heraArchiveReclaimCandidates(rootID, candidate.RoleID)
	if err != nil || len(current) != 1 || current[0].ID != candidate.ID {
		return false, err
	}
	pruned, _, err := d.pruneTasksLocked([]string{candidate.TaskID}, false, candidate.RoleID)
	return len(pruned) == 1, err
}
