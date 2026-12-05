package db

import (
	"errors"
	"testing"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestTaskBoardOwnerLifecycle(t *testing.T) {
	d := testDB(t)
	task := &model.Task{ID: "solo", Name: "Solo task", Worktree: "/wt/solo"}
	testutil.NoError(t, d.Add(task))
	failed := errors.New("Takk unavailable")
	_, err := d.EnsureHeraTaskBoard(task.ID, func(int64) error { return failed })
	testutil.ErrorIs(t, err, failed)
	_, err = d.HeraTaskBoard(task.ID)
	testutil.ErrorIs(t, err, ErrHeraNotFound)
	var provisioned int64
	binding, err := d.EnsureHeraTaskBoard(task.ID, func(roleID int64) error { provisioned = roleID; return nil })
	testutil.NoError(t, err)
	testutil.Equal(t, binding.RoleID, provisioned)
	again, err := d.EnsureHeraTaskBoard(task.ID, func(int64) error { return failed })
	testutil.NoError(t, err)
	testutil.Equal(t, again.ID, binding.ID)
	owners, err := d.ListHeraTaskBoardOwners()
	testutil.NoError(t, err)
	testutil.DeepEqual(t, owners, []HeraTaskBoardOwner{{RoleID: provisioned, TaskID: task.ID, Name: task.Name}})
	for _, tc := range []struct {
		name string
		id   int64
		orch bool
	}{
		{"role", binding.RoleID, false}, {"orchestrator", binding.OrchestratorID, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := d.IsHeraTaskBoardTarget(tc.id, tc.orch)
			testutil.NoError(t, err)
			testutil.True(t, ok)
		})
	}
	testutil.NoError(t, d.SetArchived(task.ID, true))
	_, err = d.HeraTaskBoardInbox(task.ID)
	testutil.ErrorIs(t, err, ErrHeraNotFound)
	_, err = d.EnsureHeraTaskBoard(task.ID, func(int64) error { return failed })
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	testutil.NoError(t, d.SetArchived(task.ID, false))
	revived, err := d.HeraTaskBoardInbox(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, revived.ID, binding.ID)
	testutil.Equal(t, revived.WorktreePath, task.Worktree)
}

func TestTaskBoardPromotionKeepsIdentity(t *testing.T) {
	for _, mode := range []string{"rename own orchestrator", "adopt empty team", "reject occupied team"} {
		t.Run(mode, func(t *testing.T) {
			d := testDB(t)
			task := &model.Task{ID: "solo", Name: "Solo"}
			testutil.NoError(t, d.Add(task))
			before, err := d.EnsureHeraTaskBoard(task.ID, func(int64) error { return nil })
			testutil.NoError(t, err)
			_, _, _, err = d.PromoteHeraTaskBoard(task.ID, soloBoardNamePrefix+"reserved", "", "coord", "")
			testutil.Contains(t, err.Error(), "reserved")
			var existing *HeraOrchestrator
			if mode != "rename own orchestrator" {
				existing = mkOrch(t, d, "team")
				if mode == "reject occupied team" {
					mkRole(t, d, existing.ID, "coord", HeraKindCoordinator)
				}
			}
			orch, role, binding, err := d.PromoteHeraTaskBoard(task.ID, "team", "master", "coord", "Keep this history")
			if mode == "reject occupied team" {
				testutil.Contains(t, err.Error(), "already has a coordinator")
				stillSolo, err := d.HeraTaskBoard(task.ID)
				testutil.NoError(t, err)
				testutil.Equal(t, stillSolo.ID, before.ID)
				return
			}
			testutil.NoError(t, err)
			testutil.Equal(t, orch.Name, "team")
			testutil.Equal(t, role.ID, before.RoleID)
			testutil.Equal(t, binding.ID, before.ID)
			if existing != nil {
				testutil.Equal(t, orch.ID, existing.ID)
				_, err = d.HeraOrchestrator(before.OrchestratorID)
				testutil.ErrorIs(t, err, ErrHeraNotFound)
			}
			_, err = d.HeraTaskBoard(task.ID)
			testutil.ErrorIs(t, err, ErrHeraNotFound)
			inbox, err := d.HeraTaskBoardInbox(task.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, inbox.ID, before.ID)
		})
	}
}
