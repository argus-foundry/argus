package daemon

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestPollBoardTaskEvidence(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		t.Setenv("HOME", t.TempDir())
		d, _ := testDaemon(t)
		d.board = boardtest.Open(t, d.db, backend)
		orch, err := d.db.CreateHeraOrchestrator("board-evidence", "")
		testutil.NoError(t, err)
		coord, err := d.db.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator})
		testutil.NoError(t, err)
		node, err := d.db.CreateHeraPlannedRole(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "node"})
		testutil.NoError(t, err)
		const pr = "https://github.com/owner/repo/pull/3"
		linked, err := d.board.PostHeraBoardItemWithMetadata(coord.ID, db.HeraBoardKindTask, "Ship node", "Body", db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{
			State: new(db.HeraBoardTaskReadyToRelease),
			WorkLink: db.HeraBoardTaskField[db.HeraBoardTaskWorkLink]{Set: true, Value: &db.HeraBoardTaskWorkLink{
				Kind: db.HeraBoardTaskLinkPlanNode, ID: node.ID,
			}},
		}})
		testutil.NoError(t, err)
		read := func() *db.HeraBoardTask {
			t.Helper()
			rows, err := d.board.ListHeraBoardItems(coord.ID, false)
			testutil.NoError(t, err)
			testutil.Equal(t, rows[0].ID, linked.ID)
			testutil.Equal(t, rows[0].UpdatedAt, linked.UpdatedAt)
			return rows[0].Task
		}
		poll := func() { d.pollBoardTaskEvidence(context.Background()) }
		d.prEvidenceFetch = func(context.Context, []string) (map[string]gitutil.PREvidence, error) {
			t.Fatal("a planned node without a PR should not query GitHub")
			return nil, nil
		}
		poll()
		testutil.Equal(t, read().Evidence.NodeStatus, "planned")

		_, err = d.board.PostHeraBoardItemWithMetadata(coord.ID, db.HeraBoardKindTask, "Same PR", "Body", db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{
			State: new(db.HeraBoardTaskPending), PRURL: db.HeraBoardTaskField[string]{Set: true, Value: new("https://github.com/OWNER/REPO/pull/3")},
		}})
		testutil.NoError(t, err)
		seedTask(t, d.db, "worker", "work", false)
		_, err = d.db.CreateHeraBinding(db.CreateHeraBindingInput{RoleID: node.ID, ArgusTaskID: "worker", WorktreePath: "/tmp/wt/worker"})
		testutil.NoError(t, err)
		testutil.NoError(t, d.db.SetManualPR("worker", pr))
		testutil.NoError(t, d.db.UpsertHeraRoleStatus(node.ID, db.HeraStatusDone))
		result := gitutil.PREvidence{State: "open", HeadSHA: "new", CIState: "passing", ObservedAt: time.Now().Add(-6 * time.Minute)}
		var fetches int
		d.prEvidenceFetch = func(_ context.Context, urls []string) (map[string]gitutil.PREvidence, error) {
			fetches++
			testutil.DeepEqual(t, urls, []string{pr})
			if result.State == "" {
				return nil, errors.New("GitHub unavailable")
			}
			return map[string]gitutil.PREvidence{pr: result}, nil
		}
		poll()
		got := read()
		testutil.Equal(t, got.Evidence.NodeStatus, "materialized")
		testutil.Equal(t, got.Evidence.RoleStatus, "done")
		testutil.Equal(t, got.Evidence.PRURL, pr)
		testutil.False(t, got.Evidence.Fresh)
		testutil.Equal(t, got.StateDetail, "PR evidence is stale")
		result.ObservedAt = time.Time{}
		poll()
		testutil.Equal(t, read().EffectiveState, db.HeraBoardTaskReadyToRelease)
		testutil.NoError(t, os.WriteFile(d.prDisableFlagPath, nil, 0o600))
		testutil.NoError(t, d.db.UpsertHeraRoleStatus(node.ID, db.HeraStatusFailed))
		poll()
		testutil.Equal(t, fetches, 2)
		testutil.Equal(t, read().Evidence.RoleStatus, "failed")
		testutil.Equal(t, read().EffectiveState, db.HeraBoardTaskReadyToRelease)
		testutil.NoError(t, os.Remove(d.prDisableFlagPath))
		testutil.NoError(t, d.db.UpsertHeraRoleStatus(node.ID, db.HeraStatusDone))
		result = gitutil.PREvidence{State: "open", HeadSHA: "next", CIState: "pending"}
		poll()
		testutil.Equal(t, read().EffectiveState, db.HeraBoardTaskInProgress)
		testutil.Equal(t, read().Evidence.PRHeadSHA, "next")
		result = gitutil.PREvidence{}
		testutil.NoError(t, d.db.ArchiveHeraRole(node.ID))
		cleared, err := d.db.ClearManualPR("worker")
		testutil.NoError(t, err)
		testutil.True(t, cleared)
		poll()
		got = read()
		testutil.Equal(t, got.Evidence.WorkAvailability, "archived")
		testutil.Equal(t, got.Evidence.RoleStatus, "done")
		testutil.Equal(t, got.Evidence.PRURL, pr)
		testutil.Equal(t, got.Evidence.PRHeadSHA, "next")
		testutil.False(t, got.Evidence.PRAvailable)
		testutil.ErrorIs(t, d.board.ResolveHeraBoardWorkItem(coord.ID, linked.ID, "done", ""), db.ErrHeraBoardInvalid)

		result = gitutil.PREvidence{State: "merged", HeadSHA: "next", CIState: "passing"}
		poll()
		testutil.Equal(t, read().EffectiveState, db.HeraBoardTaskReadyToRelease)
		poll()
		testutil.Equal(t, fetches, 5)
		testutil.NoError(t, d.board.ResolveHeraBoardWorkItem(coord.ID, linked.ID, "done", "Released"))
	})
}
