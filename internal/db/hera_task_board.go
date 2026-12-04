package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/uxlog"
)

const soloBoardNamePrefix = "@task-board/"

// updateTaskBoardArchive shares the task write's transaction across all archive
// entry points. Deletion uses the task → orchestrator foreign key.
func (d *DB) updateTaskBoardArchive(tx *sql.Tx, taskID string, archived bool) error {
	var orchID int64
	err := tx.QueryRow(`SELECT id FROM hera_orchestrators WHERE solo_task_id=?`, taskID).Scan(&orchID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var date any
	if archived {
		date = formatTime(time.Now())
		if d.externalBoard.Load() {
			var roleID int64
			if err := tx.QueryRow(`SELECT id FROM hera_roles WHERE orchestrator_id=? AND kind='coordinator'`, orchID).Scan(&roleID); err != nil {
				return err
			}
			if err := enqueueBoardJob(tx, BoardJob{Op: "archive", RoleID: roleID}); err != nil {
				return err
			}
		} else if _, err := tx.Exec(`UPDATE hera_board_items SET resolved=1,is_read=1,resolved_by='task_archive',
 resolution_choice=CASE WHEN kind='fyi' THEN 'dismissed' ELSE 'dropped' END,
 resolution_note='Task archived', updated_at=?
 WHERE resolved=0 AND role_id IN (SELECT id FROM hera_roles WHERE orchestrator_id=?)`, date, orchID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE hera_bindings SET ended_at=?,end_reason='task_board_archived'
 WHERE orchestrator_id=? AND ended_at IS NULL`, date, orchID); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(`UPDATE hera_bindings SET ended_at=NULL,end_reason=NULL,
 worktree_path=(SELECT worktree FROM tasks WHERE id=?) WHERE orchestrator_id=? AND end_reason='task_board_archived'`, taskID, orchID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE hera_roles SET archived_at=? WHERE orchestrator_id=?`, date, orchID); err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE hera_orchestrators SET archived_at=? WHERE id=?`, date, orchID)
	return err
}

// queuePurgedTaskBoard runs before the task's foreign-key cascade removes the
// solo owner. Takk keeps the item history after its board is hidden.
func (d *DB) queuePurgedTaskBoard(tx *sql.Tx, taskID string) error {
	if !d.externalBoard.Load() {
		return nil
	}
	var roleID int64
	err := tx.QueryRow(`SELECT r.id FROM hera_orchestrators o JOIN hera_roles r ON r.orchestrator_id=o.id
		WHERE o.solo_task_id=? AND r.kind='coordinator'`, taskID).Scan(&roleID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return enqueueBoardJob(tx, BoardJob{Op: "hide", RoleID: roleID})
}

const taskBoardBindings = `SELECT b.id,b.role_id,b.orchestrator_id,b.argus_task_id,b.worktree_path,b.started_at,b.ended_at,b.end_reason
 FROM hera_bindings b JOIN hera_orchestrators o ON o.id=b.orchestrator_id
 JOIN hera_roles r ON r.id=b.role_id JOIN tasks t ON t.id=b.argus_task_id
 WHERE b.ended_at IS NULL AND t.archived=0 AND r.archived_at IS NULL AND o.archived_at IS NULL`

func (d *DB) HeraTaskBoard(taskID string) (*HeraBinding, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return taskBoardBinding(d.conn, taskID)
}

func taskBoardBinding(q rowQuerier, taskID string) (*HeraBinding, error) {
	return scanHeraBinding(q.QueryRow(taskBoardBindings+` AND o.solo_task_id=t.id AND t.id=?`, taskID))
}

// EnsureHeraTaskBoard reserves the stable board role after provisioning its
// external board. The provision callback must not call back into this DB.
func (d *DB) EnsureHeraTaskBoard(taskID string, provision func(roleID int64) error) (*HeraBinding, error) {
	var binding *HeraBinding
	err := d.WithTx(func(tx *sql.Tx) error {
		var err error
		binding, err = taskBoardBinding(tx, taskID)
		if errors.Is(err, ErrHeraNotFound) {
			binding, err = createTaskBoard(tx, taskID)
			if err == nil {
				return provision(binding.RoleID)
			}
		}
		return err
	})
	return binding, err
}

func (d *DB) HeraTaskBoardInbox(taskID string) (*HeraBinding, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return scanHeraBinding(d.conn.QueryRow(taskBoardBindings+` AND (o.solo_task_id=t.id OR r.promoted_task_board=1) AND t.id=?
 ORDER BY o.solo_task_id IS NULL,b.id DESC LIMIT 1`, taskID))
}

type HeraTaskBoardOwner struct {
	RoleID int64
	TaskID string
	Name   string
}

func (d *DB) ListHeraTaskBoardOwners() ([]HeraTaskBoardOwner, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rows, err := d.conn.Query(`SELECT r.id,t.id,t.name FROM hera_orchestrators o
 JOIN tasks t ON t.id=o.solo_task_id JOIN hera_roles r ON r.orchestrator_id=o.id
 JOIN hera_bindings b ON b.role_id=r.id AND b.argus_task_id=t.id AND b.ended_at IS NULL
 WHERE t.archived=0 AND o.archived_at IS NULL AND r.archived_at IS NULL
 ORDER BY t.name COLLATE NOCASE,t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var owners []HeraTaskBoardOwner
	for rows.Next() {
		var owner HeraTaskBoardOwner
		if err := rows.Scan(&owner.RoleID, &owner.TaskID, &owner.Name); err != nil {
			return nil, err
		}
		owners = append(owners, owner)
	}
	return owners, rows.Err()
}

func (d *DB) IsHeraTaskBoardTarget(id int64, orchestrator bool) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var solo bool
	query := `SELECT EXISTS(SELECT 1 FROM hera_roles r JOIN hera_orchestrators o ON o.id=r.orchestrator_id WHERE r.id=? AND o.solo_task_id IS NOT NULL)`
	if orchestrator {
		query = `SELECT EXISTS(SELECT 1 FROM hera_orchestrators WHERE id=? AND solo_task_id IS NOT NULL)`
	}
	err := d.conn.QueryRow(query, id).Scan(&solo)
	return solo, err
}

func guardArchivedTaskBoard(tx *sql.Tx, roleID int64) error {
	var archived bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM hera_roles r JOIN hera_orchestrators o ON o.id=r.orchestrator_id
 WHERE r.id=? AND o.solo_task_id IS NOT NULL AND o.archived_at IS NOT NULL)`, roleID).Scan(&archived)
	if err != nil {
		return err
	}
	if archived {
		return ErrHeraBoardNotFound
	}
	return nil
}

func (d *DB) PostHeraTaskBoardItem(taskID, kind, subject, body string, patch HeraBoardMetadataPatch, structure ...*HeraBoardStructure) (*HeraBoardItem, error) {
	var item *HeraBoardItem
	err := d.WithTx(func(tx *sql.Tx) error {
		binding, err := taskBoardBinding(tx, taskID)
		if errors.Is(err, ErrHeraNotFound) {
			binding, err = createTaskBoard(tx, taskID)
		}
		if err != nil {
			return err
		}
		if kind == HeraBoardKindTask {
			item, _, err = writeBoardTaskTx(tx, binding.RoleID, 0, subject, body, patch, structure)
			return err
		}
		item, err = insertHeraBoardItem(tx, binding.RoleID, kind, subject, body, patch, structure...)
		return err
	})
	if err != nil {
		uxlog.Log("[board] task post task=%s err=%v", taskID, err)
		return nil, err
	}
	if kind == HeraBoardKindTask {
		logBoardTask("write", item.RoleID, item.ID, true, nil)
	}
	d.emitBoardChanged(item.RoleID, item.ID, "posted")
	return item, nil
}

func createTaskBoard(tx *sql.Tx, taskID string) (*HeraBinding, error) {
	var project, worktree string
	err := tx.QueryRow(`SELECT project,worktree FROM tasks t WHERE t.id=? AND t.archived=0 AND t.kind=''
 AND NOT EXISTS (SELECT 1 FROM hera_bindings b JOIN hera_orchestrators o ON o.id=b.orchestrator_id
 WHERE b.ended_at IS NULL AND o.solo_task_id IS NULL AND
       (b.argus_task_id=t.id OR (t.worktree<>'' AND b.worktree_path=t.worktree)))`, taskID).Scan(&project, &worktree)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrHeraBoardInvalid
	}
	if err != nil {
		return nil, err
	}
	now := formatTime(time.Now())
	res, err := tx.Exec(`INSERT INTO hera_orchestrators(name,created_at,solo_task_id) VALUES(?,?,?)`, soloBoardNamePrefix+taskID, now, taskID)
	if err != nil {
		return nil, err
	}
	orchID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	role, err := insertHeraRole(tx, CreateHeraRoleInput{OrchestratorID: orchID, Name: "board", Kind: HeraKindCoordinator, ArgusProject: project}, now)
	if err != nil {
		return nil, err
	}
	return insertHeraBinding(tx, CreateHeraBindingInput{RoleID: role.ID, OrchestratorID: orchID, ArgusTaskID: taskID, WorktreePath: worktree}, now)
}

func (d *DB) PromoteHeraTaskBoard(taskID, name, baseBranch, roleName, prompt string) (*HeraOrchestrator, *HeraRole, *HeraBinding, error) {
	if strings.HasPrefix(name, soloBoardNamePrefix) || name == ResidentOrchestratorName {
		return nil, nil, nil, fmt.Errorf("orchestrator name %q is reserved", name)
	}
	unlock, err := d.lockHeraTaskAdmission(taskID)
	if err != nil {
		return nil, nil, nil, err
	}
	defer unlock()
	var orchID, roleID int64
	err = d.WithTx(func(tx *sql.Tx) error {
		b, err := taskBoardBinding(tx, taskID)
		if err != nil {
			return err
		}
		orchID, roleID = b.OrchestratorID, b.RoleID
		var alreadyCoordinator bool
		err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM hera_bindings b
 JOIN hera_roles r ON r.id=b.role_id JOIN hera_orchestrators o ON o.id=b.orchestrator_id
 WHERE b.argus_task_id=? AND b.ended_at IS NULL AND r.kind='coordinator' AND o.solo_task_id IS NULL)`, taskID).Scan(&alreadyCoordinator)
		if err != nil {
			return err
		}
		if alreadyCoordinator {
			return fmt.Errorf("task is already a team coordinator")
		}
		err = tx.QueryRow(`SELECT id FROM hera_orchestrators WHERE name=? AND archived_at IS NULL AND solo_task_id IS NULL`, name).Scan(&orchID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			orchID = b.OrchestratorID
			if _, err = tx.Exec(`UPDATE hera_orchestrators SET name=?,base_branch=?,solo_task_id=NULL WHERE id=?`, name, baseBranch, orchID); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			var occupied bool
			err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM hera_roles WHERE orchestrator_id=? AND kind='coordinator' AND archived_at IS NULL)`, orchID).Scan(&occupied)
			if err != nil {
				return err
			}
			if occupied {
				return fmt.Errorf("orchestrator %q already has a coordinator", name)
			}
		}
		if _, err := tx.Exec(`UPDATE hera_roles SET orchestrator_id=?,name=?,prompt=?,promoted_task_board=1 WHERE id=?`, orchID, roleName, prompt, roleID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE hera_bindings SET orchestrator_id=? WHERE id=?`, orchID, b.ID); err != nil {
			return err
		}
		if orchID != b.OrchestratorID {
			_, err = tx.Exec(`DELETE FROM hera_orchestrators WHERE id=?`, b.OrchestratorID)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	orch, err := d.HeraOrchestrator(orchID)
	if err != nil {
		return nil, nil, nil, err
	}
	role, err := d.HeraRole(roleID)
	if err != nil {
		return nil, nil, nil, err
	}
	binding, err := d.HeraLiveBindingByRole(roleID)
	if err == nil {
		uxlog.Log("[board] promoted task=%s role=%d orch=%d", taskID, roleID, orchID)
	}
	return orch, role, binding, err
}
