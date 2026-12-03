package db

import (
	"sync"
	"testing"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestTaskBoardLifecycle(t *testing.T) {
	d := heraTestDB(t)
	task := &model.Task{ID: "solo", Name: "Solo task", Worktree: "/wt/solo"}
	testutil.NoError(t, d.Add(task))

	_, err := d.PostHeraTaskBoardItem(task.ID, "fyi", "", "", HeraBoardMetadataPatch{})
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	_, err = d.HeraTaskBoard(task.ID)
	testutil.ErrorIs(t, err, ErrHeraNotFound)
	_, err = d.PostHeraTaskBoardItem(task.ID, HeraBoardKindTask, "Missing state", "Details", HeraBoardMetadataPatch{})
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	_, err = d.HeraTaskBoard(task.ID)
	testutil.ErrorIs(t, err, ErrHeraNotFound)

	var posts sync.WaitGroup
	items := make([]*HeraBoardItem, 2)
	failures := make([]error, len(items))
	for i := range items {
		posts.Go(func() {
			items[i], failures[i] = d.PostHeraTaskBoardItem(task.ID, "decision", "Choose", "Details", HeraBoardMetadataPatch{})
		})
	}
	posts.Wait()
	for _, err := range failures {
		testutil.NoError(t, err)
	}
	role := items[0].RoleID
	testutil.Equal(t, items[1].RoleID, role)
	patch := HeraBoardMetadataPatch{Task: &HeraBoardTaskPatch{State: new(HeraBoardTaskPending)}}
	work, err := d.PostHeraBoardItemWithMetadata(role, HeraBoardKindTask, "Solo work", "Details", patch)
	testutil.NoError(t, err)
	list, err := d.ListHeraOrchestrators(false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(list), 0)
	_, err = d.HeraLiveBindingByTask(task.ID)
	testutil.ErrorIs(t, err, ErrHeraNotFound)
	coordinate, err := d.TaskHoldsLiveHeraCoordinatorBinding(task.ID)
	testutil.NoError(t, err)
	testutil.False(t, coordinate)
	ended, err := d.EndHeraCoordinatorBindingsForTask(task.ID, HeraEndReasonAccepted)
	testutil.NoError(t, err)
	testutil.Equal(t, ended, 0)

	testutil.NoError(t, d.ResolveHeraBoardItem(role, items[1].ID, "human", "Earlier reply"))
	testutil.NoError(t, d.SetArchived(task.ID, true))
	_, err = d.HeraTaskBoard(task.ID)
	testutil.ErrorIs(t, err, ErrHeraNotFound)
	_, err = d.PostHeraTaskBoardItem(task.ID, "fyi", "Too late", "", HeraBoardMetadataPatch{})
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	testutil.NoError(t, d.SetArchived(task.ID, false))
	board, err := d.HeraTaskBoard(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, board.RoleID, role)
	open, err := d.ListHeraBoardItems(role, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(open), 0)
	history, err := d.ListHeraBoardDecideItems(role, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(history), 1)
	testutil.Equal(t, history[0].ID, work.ID)
	testutil.Equal(t, history[0].ResolutionChoice, "dropped")
	testutil.Equal(t, history[0].Task.State, HeraBoardTaskPending)
	mail, err := d.PendingHeraBoardNotices()
	testutil.NoError(t, err)
	testutil.Equal(t, len(mail), 1)
	testutil.NoError(t, d.Delete(task.ID))
	_, err = d.HeraRole(role)
	testutil.ErrorIs(t, err, ErrHeraNotFound)
}

func TestTaskBoardPruneAndArchiveGuard(t *testing.T) {
	d := heraTestDB(t)
	task := &model.Task{ID: "solo", Name: "Solo", Status: model.StatusComplete}
	testutil.NoError(t, d.Add(task))
	item, err := d.PostHeraTaskBoardItem(task.ID, "decision", "Decision", "Context", HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	task.Archived = true
	testutil.NoError(t, d.Update(task))
	_, err = d.AnswerHeraBoardItems(item.RoleID, []HeraBoardAnswer{{ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Choice: "other", Note: "Late"}})
	testutil.ErrorIs(t, err, ErrHeraBoardNotFound)
	testutil.NoError(t, d.SetArchived(task.ID, false))
	pruned, skipped, err := d.PruneCompleted()
	testutil.NoError(t, err)
	testutil.Equal(t, len(pruned), 1)
	testutil.Equal(t, skipped, 0)
	_, err = d.HeraRole(item.RoleID)
	testutil.ErrorIs(t, err, ErrHeraNotFound)
}

func TestTaskBoardPromotion(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new team"
		if existing {
			name = "existing team"
		}
		t.Run(name, func(t *testing.T) {
			d := heraTestDB(t)
			task := &model.Task{ID: "solo", Name: "Solo", Worktree: "/wt/solo"}
			testutil.NoError(t, d.Add(task))
			item, err := d.PostHeraTaskBoardItem(task.ID, "decision", "Decision", "Context", HeraBoardMetadataPatch{})
			testutil.NoError(t, err)
			binding, err := d.HeraTaskBoard(task.ID)
			testutil.NoError(t, err)
			testutil.NoError(t, d.ResolveHeraBoardItem(item.RoleID, item.ID, "human", "Answer"))
			occupied := mkOrch(t, d, "occupied")
			mkRole(t, d, occupied.ID, "coord", HeraKindCoordinator)
			_, _, _, err = d.PromoteHeraTaskBoard(task.ID, "occupied", "", "coord", "Mission")
			testutil.Error(t, err)
			if existing {
				mkOrch(t, d, "team")
			}
			orch, role, upgraded, err := d.PromoteHeraTaskBoard(task.ID, "team", "", "coord", "Mission")
			testutil.NoError(t, err)
			testutil.Equal(t, orch.SoloTaskID, "")
			testutil.Equal(t, role.ID, item.RoleID)
			testutil.Equal(t, upgraded.ID, binding.ID)
			mail, err := d.HeraTaskBoardInbox(task.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, mail.RoleID, item.RoleID)
			notices, err := d.PendingHeraBoardNotices()
			testutil.NoError(t, err)
			testutil.Equal(t, len(notices), 1)
			if existing {
				_, err := d.HeraOrchestrator(binding.OrchestratorID)
				testutil.ErrorIs(t, err, ErrHeraNotFound)
			}
		})
	}
}
