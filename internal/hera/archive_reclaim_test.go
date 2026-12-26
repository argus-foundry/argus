package hera

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

type archiveReclaimOwner struct {
	*agent.Runner
	busy bool
}

func (r *archiveReclaimOwner) CheckReclaimSessionRetired(taskID string) error {
	if r.busy {
		return errors.New("session still running")
	}
	return r.Runner.CheckReclaimSessionRetired(taskID)
}

func TestArchiveReclaimKeepsIneligibleWork(t *testing.T) {
	for _, tc := range []struct {
		name        string
		landed      bool
		squashMerge bool
		dirty       bool
		busy        bool
		handoff     bool
		remoteMoved bool
		shared      bool
		want        string
	}{
		{name: "clean merged", landed: true, want: "reclaimed"},
		{name: "squash merged at current tip", squashMerge: true, want: "reclaimed"},
		{name: "origin moved after squash merge", squashMerge: true, remoteMoved: true, want: "not confirmed landed"},
		{name: "unmerged even with stale archive", want: "not confirmed landed"},
		{name: "dirty", landed: true, dirty: true, want: "dirty"},
		{name: "live owner", landed: true, busy: true, want: "session still running"},
		{name: "handoff", landed: true, handoff: true, want: "waiting for the handed-off PR"},
		{name: "origin moved after merge", landed: true, remoteMoved: true, want: "not confirmed landed"},
		{name: "shared with a live role", landed: true, shared: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			repo := initGitRepo(t, t.TempDir())
			remote := t.TempDir()
			gitRun(t, remote, "init", "--bare")
			gitRun(t, repo, "remote", "add", "origin", remote)
			worktree := filepath.Join(db.DataDir(), "worktrees", "p", "worker")
			const branch = "argus/worker"
			gitRun(t, repo, "worktree", "add", "-b", branch, worktree)
			addGitCommit(t, worktree, "change", "worker change")
			gitRun(t, repo, "push", "origin", branch)
			var mergedHead string
			if tc.landed {
				gitRun(t, repo, "merge", "--ff-only", branch)
			}
			if tc.squashMerge {
				mergedHead = agent.TaskGitBranchTip(context.Background(), repo, branch)
				gitRun(t, repo, "merge", "--squash", branch)
				gitRun(t, repo, "commit", "-m", "squash merge")
			}
			if tc.remoteMoved {
				addGitCommit(t, worktree, "new", "unmerged work on origin")
				gitRun(t, repo, "push", "origin", branch)
				gitRun(t, worktree, "reset", "--hard", "HEAD^")
			}
			stubArchiveMergeLookup(t, mergedHead)
			if tc.dirty {
				testutil.NoError(t, os.WriteFile(filepath.Join(worktree, "untracked"), []byte("keep"), 0o600))
			}
			d, err := db.OpenInMemory()
			testutil.NoError(t, err)
			t.Cleanup(func() { _ = d.Close() })
			orch, err := d.CreateHeraOrchestrator("team", "")
			testutil.NoError(t, err)
			task := &model.Task{ID: "worker", Name: "worker", Project: "p", Worktree: worktree, Branch: branch, Status: model.StatusComplete}
			testutil.NoError(t, d.Add(task))
			role, _, err := d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: task.Name, Kind: db.HeraKindWorker}, task.ID, worktree)
			testutil.NoError(t, err)
			kind := db.ArchiveKindMerged
			if tc.handoff {
				kind = db.ArchiveKindHandedOff
			}
			_, err = d.ArchiveHeraUnit(db.ArchiveUnitInput{RoleID: role.ID, Kind: kind})
			testutil.NoError(t, err)
			if tc.shared {
				other, err := d.CreateHeraOrchestrator("other", "")
				testutil.NoError(t, err)
				_, _, err = d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{OrchestratorID: other.ID, Name: "shared", Kind: db.HeraKindWorker}, task.ID, worktree)
				testutil.NoError(t, err)
			}
			cfg := config.Config{Projects: map[string]config.Project{"p": {Path: repo, Branch: "master"}}}
			owner := &archiveReclaimOwner{Runner: agent.NewRunner(nil), busy: tc.busy}
			out := ReclaimArchivedWorkers(context.Background(), d, cfg, owner, orch.ID, role.ID, "coord")
			if tc.shared {
				testutil.Equal(t, out, "")
			} else {
				testutil.Contains(t, out, tc.want)
			}
			_, getErr := d.Get(task.ID)
			_, statErr := os.Stat(worktree)
			if tc.want == "reclaimed" {
				testutil.ErrorIs(t, getErr, db.ErrTaskNotFound)
				testutil.ErrorIs(t, statErr, os.ErrNotExist)
				testutil.Equal(t, gitBranchExists(repo, "refs/heads/"+branch), false)
				testutil.Equal(t, gitBranchExists(remote, "refs/heads/"+branch), false)
				archive, err := d.ArchiveRecordsForRole(role.ID)
				testutil.NoError(t, err)
				testutil.Equal(t, len(archive), 1)
				_, err = d.HeraLiveBindingByRole(role.ID)
				testutil.ErrorIs(t, err, db.ErrHeraNotFound)
				return
			}
			testutil.NoError(t, getErr)
			testutil.NoError(t, statErr)
			testutil.Equal(t, gitBranchExists(remote, "refs/heads/"+branch), true)
			if tc.handoff {
				testArchiveReclaimHandedOffSweep(t, d, cfg, owner, orch, task)
			}
		})
	}
}

func stubArchiveMergeLookup(t *testing.T, mergedHead string) {
	t.Helper()
	bin := t.TempDir()
	const script = `#!/bin/sh
if [ -z "$ARGUS_TEST_MERGED_HEAD" ]; then exit 1; fi
case "$1" in
  repo) printf '%s\n' 'example/repo' ;;
  api) printf '{"data":{"repo":{"b0":{"nodes":[{"state":"MERGED","baseRefName":"master","createdAt":"2099-01-01T00:00:00Z","headRefOid":"%s"}]}}}}\n' "$ARGUS_TEST_MERGED_HEAD" ;;
  *) exit 1 ;;
esac
`
	testutil.NoError(t, os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o700))
	t.Setenv("ARGUS_TEST_MERGED_HEAD", mergedHead)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func testArchiveReclaimHandedOffSweep(t *testing.T, d *db.DB, cfg config.Config, owner *archiveReclaimOwner, child *db.HeraOrchestrator, task *model.Task) {
	t.Helper()
	settled, err := d.SettleHandoff(task.ID, db.HandoffMerged, "https://example.test/pr/1")
	testutil.NoError(t, err)
	testutil.Equal(t, settled, true)
	parent, err := d.CreateHeraOrchestrator("parent", "")
	testutil.NoError(t, err)
	bridge, err := d.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: parent.ID, Name: "bridge", Kind: db.HeraKindWorker})
	testutil.NoError(t, err)
	outside, err := d.CreateHeraOrchestrator("outside", "")
	testutil.NoError(t, err)
	testutil.NoError(t, d.CreateHeraOrchLink(parent.ID, child.ID, bridge.ID))
	testutil.NoError(t, d.ArchiveHeraOrchestrator(child.ID))
	out := ReclaimArchivedWorkers(context.Background(), d, cfg, owner, outside.ID, 0, "coord")
	testutil.Equal(t, out, "")
	_, err = os.Stat(task.Worktree)
	testutil.NoError(t, err)
	out = ReclaimArchivedWorkers(context.Background(), d, cfg, owner, parent.ID, 0, "coord")
	testutil.Contains(t, out, "**reclaimed**: worker")
	_, err = os.Stat(task.Worktree)
	testutil.ErrorIs(t, err, os.ErrNotExist)
}
