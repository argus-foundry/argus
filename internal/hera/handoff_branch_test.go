package hera

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// Regression: nuking a handed-off archived role deleted its remote branch,
// which closed the open PR, and pruned the row the PR poller watches.
func TestNukeAfterHandoffKeepsRemoteBranchUntilMerged(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	agent.SetRemoteBranchKeeper(d.HandoffHoldsBranch)
	t.Cleanup(func() { agent.SetRemoteBranchKeeper(nil) })

	const branch = "argus/orch/handed"
	repo := initGitRepo(t, filepath.Join(home, "repo"))
	origin := filepath.Join(home, "origin.git")
	gitRun(t, home, "init", "--bare", origin)
	gitRun(t, repo, "remote", "add", "origin", origin)
	wt := filepath.Join(home, ".argus", "worktrees", "p", "handed")
	gitRun(t, repo, "worktree", "add", "-b", branch, wt)
	gitRun(t, repo, "push", "origin", branch)
	testutil.NoError(t, d.SetProject("p", config.Project{Path: repo}))

	task := &model.Task{Name: "handed", Project: "p", Status: model.StatusInReview, Worktree: wt, Branch: branch}
	testutil.NoError(t, d.Add(task))
	orch, err := d.CreateHeraOrchestrator("orch", "master")
	testutil.NoError(t, err)
	role, _, err := d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{
		OrchestratorID: orch.ID, Name: "handed", Kind: db.HeraKindWorker, ArgusProject: "p",
	}, task.ID, wt)
	testutil.NoError(t, err)
	_, err = d.ArchiveHeraUnit(db.ArchiveUnitInput{RoleID: role.ID, Kind: db.ArchiveKindHandedOff, PRURL: "https://example/pr/1"})
	testutil.NoError(t, err)

	background, err := NukeSingleRole(d, agent.NewRunner(nil), &heramodel.RoleView{RoleID: role.ID, TaskID: task.ID, Live: true})
	testutil.NoError(t, err)
	background()

	_, statErr := os.Stat(wt)
	testutil.True(t, os.IsNotExist(statErr))
	testutil.True(t, gitBranchExists(origin, branch))
	_, err = d.Get(task.ID) // the poller still needs the row
	testutil.NoError(t, err)
	_, skipped, err := d.PruneTasks([]string{task.ID})
	testutil.NoError(t, err)
	testutil.Equal(t, skipped, 1)
	res := agent.CleanupTaskGitContext(context.Background(), "", branch, repo)
	testutil.Equal(t, res.RemoteBranch, agent.CleanupKept)
	testutil.True(t, gitBranchExists(origin, branch))

	settled, err := d.SettleHandoff(task.ID, db.HandoffMerged, "https://example/pr/1")
	testutil.NoError(t, err)
	testutil.True(t, settled)
	sum, err := ReconcileHeraReclaims(d, agent.NewRunner(nil))
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 1)
}
