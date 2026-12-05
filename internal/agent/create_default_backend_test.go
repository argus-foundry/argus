package agent

import (
	"os"
	"testing"

	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestCreateAndStart_UseDefaultBackend(t *testing.T) {
	if testing.Short() {
		t.Skip("creates git worktrees")
	}
	repo := initGitRepo(t)
	d := createTestDB(t, repo)
	testutil.NoError(t, d.SetBackend("project-pin", config.Backend{Command: "echo project"}))
	testutil.NoError(t, d.SetBackend("tier-pick", config.Backend{Command: "echo tier"}))
	testutil.NoError(t, d.SetBackend("next-default", config.Backend{Command: "echo next"}))
	testutil.NoError(t, d.SetProject("proj", config.Project{Path: repo, Branch: "HEAD", Backend: "project-pin"}))
	backendtier.ResetSpawnLedger()
	t.Cleanup(backendtier.ResetSpawnLedger)
	t.Cleanup(backendtier.SetUsageSource(claudeUsage(95, 0)))
	testutil.NoError(t, d.SetBackendTiers([]config.BackendTier{
		{Backend: "claude", Probe: config.ProbeClaudeUsage, ThresholdPct: 80},
		{Backend: "tier-pick", Probe: config.ProbeNone},
		{Backend: "project-pin", Probe: config.ProbeNone},
	}))

	for _, tc := range []struct {
		name, currentDefault, explicit, wantBackend string
		useDefault                                  bool
	}{
		{"concrete", "test", "", "test", true},
		{"updated", "next-default", "", "next-default", true},
		{"dynamic", config.DynamicBackend, "", "tier-pick", true},
		{"ordinary", "test", "", "project-pin", false},
		{"explicit", "test", "next-default", "next-default", true},
		{"explicit dynamic", "test", config.DynamicBackend, "tier-pick", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.NoError(t, d.SetConfigValue(db.ConfigKeyDefaultBackend, tc.currentDefault))
			fr := &fakeRunner{sessionPID: 1}
			task, _, err := CreateAndStart(d, fr, CreateInput{Name: tc.name, Project: "proj", Backend: tc.explicit, UseDefaultBackend: tc.useDefault})
			testutil.NoError(t, err)
			t.Cleanup(func() { RemoveWorktreeAndBranch(task.Worktree, task.Branch, repo) })
			testutil.Equal(t, fr.startedTask.Backend, tc.wantBackend)
			row, err := d.Get(task.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, row.Backend, tc.wantBackend)
		})
	}
}

func TestCreateAndStart_RejectsUnusableDefaultBeforeCreation(t *testing.T) {
	repo := initGitRepo(t)
	d := createTestDB(t, repo)
	testutil.NoError(t, d.SetProject("proj", config.Project{Path: repo, Branch: "HEAD", Backend: "test"}))
	testutil.NoError(t, d.SetAccount("work", config.Account{ClaudeConfigDir: t.TempDir()}))

	for _, tc := range []struct {
		name, currentDefault, account, wantError string
	}{
		{"blank", "", "", "no default backend configured"},
		{"unknown", "missing", "", `backend "missing" not configured`},
		{"incompatible", "codex", "work", `inherited account "work" does not support backend "codex"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.NoError(t, d.SetConfigValue(db.ConfigKeyDefaultBackend, tc.currentDefault))
			fr := &fakeRunner{}
			_, _, err := CreateAndStart(d, fr, CreateInput{
				Name: tc.name, Project: "proj", UseDefaultBackend: true,
				Account: tc.account, InheritedAccount: tc.account != "",
			})
			testutil.Error(t, err)
			testutil.Contains(t, err.Error(), tc.wantError)
			testutil.Equal(t, fr.startCalls, 0)
			rows, err := d.Tasks()
			testutil.NoError(t, err)
			testutil.Equal(t, len(rows), 0)
			_, err = os.Stat(WorktreeDir("proj", ""))
			testutil.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}
