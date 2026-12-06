package tui

import (
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// The local TUI runs nuke cleanup itself, so it must install the guard too.
func TestNewWiresRemoteBranchKeeper(t *testing.T) {
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	orch, err := d.CreateHeraOrchestrator("o", "master")
	testutil.NoError(t, err)
	task := &model.Task{Name: "ho", Status: model.StatusInReview, Branch: "argus/ho"}
	testutil.NoError(t, d.Add(task))
	role, _, err := d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{
		OrchestratorID: orch.ID, Name: "ho", Kind: db.HeraKindWorker, ArgusProject: "p",
	}, task.ID, "")
	testutil.NoError(t, err)
	_, err = d.ArchiveHeraUnit(db.ArchiveUnitInput{RoleID: role.ID, Kind: db.ArchiveKindHandedOff})
	testutil.NoError(t, err)
	agent.SetRemoteBranchKeeper(nil)
	t.Cleanup(func() { agent.SetRemoteBranchKeeper(nil) })
	New(d, agent.NewRunner(nil), false)
	res := agent.CleanupTaskGit("", "argus/ho", t.TempDir())
	testutil.Equal(t, res.RemoteBranch, agent.CleanupKept)
}
