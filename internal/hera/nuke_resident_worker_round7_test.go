package hera

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// An unreadable live-binding list fails closed: before the fix it read as
// "bound elsewhere", skipped the stop and recheck, and still nuked the role
// (ending the only binding user_deleted for the async sweep to reclaim).
func TestNukeResidentWorkerChecked_BindingsUnreadableRefuses(t *testing.T) {
	for _, tc := range []struct {
		name    string
		recheck func(*model.Task) error
	}{
		{"non-force", func(*model.Task) error { return nil }},
		{"force", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := &model.Task{ID: "w", Name: "w", Project: "p", Status: model.StatusInProgress}
			d, _, view := residentWorkerNukeFixture(t, task)
			var events []string
			runner := &recordingNukeRunner{live: map[string]bool{task.ID: true}, events: &events}
			rename := func(from, to string) {
				testutil.NoError(t, d.WithTx(func(tx *sql.Tx) error {
					_, e := tx.Exec(`ALTER TABLE ` + from + ` RENAME TO ` + to)
					return e
				}))
			}
			rename("hera_bindings", "hera_bindings_hidden")
			_, err := NukeResidentWorkerChecked(d, runner, view, ResidentDeleteOptions{Recheck: tc.recheck, Wait: fastStopWait})
			rename("hera_bindings_hidden", "hera_bindings")
			testutil.Error(t, err)
			testutil.Contains(t, err.Error(), "nothing changed")
			testutil.Equal(t, len(events), 0)
			r, rErr := d.HeraRole(view.RoleID)
			testutil.NoError(t, rErr)
			testutil.True(t, r.NukedAt == nil)
			b, bErr := d.HeraLiveBindingByTask(task.ID)
			testutil.NoError(t, bErr)
			testutil.Equal(t, b.RoleID, view.RoleID)
			got, gErr := d.Get(task.ID)
			testutil.NoError(t, gErr)
			testutil.False(t, got.Archived)
			testutil.Equal(t, got.Status, model.StatusInProgress)
		})
	}
}

// Force delete with a presence probe that always fails: the reclaim still
// stops the session (unreadable = present) and defers the prune to the sweep,
// logging it where the daemon can see it (slog).
func TestNukeResidentWorkerChecked_ForcePresenceUnreadableDefersPrune(t *testing.T) {
	logs := captureResidentSlog(t)
	task := &model.Task{ID: "w", Name: "w", Project: "p", Status: model.StatusInProgress}
	d, _, view := residentWorkerNukeFixture(t, task)
	var events []string
	runner := &probingNukeRunner{
		recordingNukeRunner: &recordingNukeRunner{live: map[string]bool{task.ID: true}, events: &events},
		probeErr:            func(bool) error { return errProbe },
	}
	_, err := NukeResidentWorkerChecked(d, runner, view, ResidentDeleteOptions{})
	testutil.NoError(t, err)
	testutil.DeepEqual(t, events, []string{"stop"})
	r, rErr := d.HeraRole(view.RoleID)
	testutil.NoError(t, rErr)
	testutil.True(t, r.NukedAt != nil)
	got, gErr := d.Get(task.ID)
	testutil.NoError(t, gErr) // not pruned
	testutil.True(t, got.Archived)
	testutil.Contains(t, logs.String(), "prune deferred to reclaim sweep task=w")
	testutil.Contains(t, logs.String(), "session presence unreadable task=w")
}

func TestNukeResidentWorkerDefersWorktreeUntilScopedStopSettles(t *testing.T) {
	for _, tc := range []struct {
		name      string
		prelaunch bool
		stopErr   error
	}{
		{"prelaunch owns the slot", true, nil},
		{"stop failed", false, agent.ErrSessionStarting},
		{"stop accepted but owner is still retiring", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worktree := filepath.Join(t.TempDir(), ".argus", "worktrees", "worker")
			testutil.NoError(t, os.MkdirAll(worktree, 0o700))
			task := &model.Task{ID: "w", Name: "Worker", Status: model.StatusInProgress, Worktree: worktree}
			d, _, view := residentWorkerNukeFixture(t, task)
			called := false
			owner := nukeReclaimOwner{
				Runner: agent.NewRunner(nil), pending: &tc.prelaunch,
				stop: func(id string, pid int) error {
					called = true
					testutil.Equal(t, id, task.ID)
					testutil.Equal(t, pid, 42)
					armed, err := d.HeraReclaimStopPID(id)
					testutil.NoError(t, err)
					testutil.Equal(t, armed, pid)
					return tc.stopErr
				},
			}

			followUp, err := NukeResidentWorker(d, owner, view)
			testutil.NoError(t, err)
			followUp()
			testutil.Equal(t, called, !tc.prelaunch)
			got, err := d.Get(task.ID)
			testutil.NoError(t, err)
			testutil.True(t, got.Archived)
			testutil.True(t, agent.DirExists(worktree))
		})
	}
}

func TestNukeResidentWorkerRefusesWhileTaskSessionIsChanging(t *testing.T) {
	task := &model.Task{ID: "w", Name: "Worker", Status: model.StatusInProgress}
	d, _, view := residentWorkerNukeFixture(t, task)
	release, acquired, err := d.TryLockSessionMutation(task.ID)
	testutil.NoError(t, err)
	testutil.True(t, acquired)
	defer release()

	_, err = NukeResidentWorker(d, nil, view)
	testutil.ErrorIs(t, err, ErrHostBusy)
	role, err := d.HeraRole(view.RoleID)
	testutil.NoError(t, err)
	testutil.Nil(t, role.NukedAt)
	_, err = d.HeraLiveBindingByRole(view.RoleID)
	testutil.NoError(t, err)
}

func TestCheckedResidentNukeObservesExitBeforeLocalCallbackFinishes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	task := &model.Task{ID: "local-exit", Name: "Worker", Status: model.StatusInProgress, Worktree: t.TempDir()}
	d, _, view := residentWorkerNukeFixture(t, task)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	runner := agent.NewRunner(func(id string, _ error, _ bool, _ []byte) {
		unlock, err := d.LockSessionMutation(ctx, id)
		if err == nil {
			unlock()
		}
		finished <- err
	})
	t.Cleanup(runner.StopAll)
	cfg := config.Config{Defaults: config.Defaults{Backend: "test"}, Backends: map[string]config.Backend{"test": {Command: "sleep 60"}}}
	_, err := runner.Start(task, cfg, 24, 80, false)
	if err != nil {
		t.Fatal(err)
	}
	checked := false
	_, err = NukeResidentWorkerChecked(d, runner, view, ResidentDeleteOptions{
		Wait: StopWait{Max: 2 * time.Second, Poll: 10 * time.Millisecond},
		Recheck: func(*model.Task) error {
			checked = true
			testutil.True(t, runner.HasSession(task.ID))
			testutil.False(t, runner.HasLiveOrStartingProcess(task.ID))
			return nil
		},
	})
	testutil.NoError(t, err)
	testutil.True(t, checked)
	select {
	case err := <-finished:
		testutil.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("local exit callback did not finish")
	}
}

func TestDeferredResidentReclaimUsesOriginalRemoteTip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := initGitRepo(t, t.TempDir())
	remote := t.TempDir()
	gitRun(t, remote, "init", "--bare")
	gitRun(t, repo, "remote", "add", "origin", remote)
	const branch = "argus/worker"
	worktree := filepath.Join(home, ".argus", "worktrees", "worker")
	gitRun(t, repo, "worktree", "add", "-b", branch, worktree)
	gitRun(t, worktree, "push", "origin", branch)
	task := &model.Task{ID: "w", Name: "Worker", Status: model.StatusInProgress, Project: "p", Worktree: worktree, Branch: branch}
	d, _, view := residentWorkerNukeFixture(t, task)
	t.Setenv("HOME", home)
	testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: repo}))
	starting := true
	owner := nukeReclaimOwner{Runner: agent.NewRunner(nil), pending: &starting}
	_, err := NukeResidentWorker(d, owner, view)
	testutil.NoError(t, err)
	lease, err := d.HeraResidentReclaimLease(task.ID)
	testutil.NoError(t, err)
	if lease == nil || lease.Tip == "" {
		t.Fatal("the deferred claim lacks an origin lease")
	}
	pending, err := d.HasPendingResidentReclaims()
	testutil.NoError(t, err)
	testutil.True(t, pending)
	addGitCommit(t, repo, "successor.txt", "new branch tip\n")
	gitRun(t, repo, "push", "origin", "HEAD:refs/heads/"+branch)

	result, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, result.Pruned, 1)
	testutil.False(t, agent.DirExists(worktree))
	gitRun(t, remote, "show-ref", "--verify", "refs/heads/"+branch)
	pending, err = d.HasPendingResidentReclaims()
	testutil.NoError(t, err)
	testutil.False(t, pending)
}

func TestDeferredResidentReclaimPreservesReusedWorktree(t *testing.T) {
	home := t.TempDir()
	repo := initGitRepo(t, t.TempDir())
	const branch = "argus/worker"
	worktree := filepath.Join(home, ".argus", "worktrees", "worker")
	gitRun(t, repo, "worktree", "add", "-b", branch, worktree)
	task := &model.Task{ID: "original", Name: "Worker", Project: "p", Worktree: worktree, Branch: branch}
	d, _, view := residentWorkerNukeFixture(t, task)
	t.Setenv("HOME", home)
	testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: repo}))
	starting := true
	owner := nukeReclaimOwner{Runner: agent.NewRunner(nil), pending: &starting}
	_, err := NukeResidentWorker(d, owner, view)
	testutil.NoError(t, err)
	gitRun(t, repo, "worktree", "remove", worktree)
	gitRun(t, repo, "worktree", "add", worktree, branch)
	replacement := &model.Task{ID: "replacement", Name: "Replacement", Project: task.Project, Worktree: worktree, Branch: branch}
	testutil.NoError(t, d.Add(replacement))
	addGitCommit(t, worktree, "replacement.txt", "replacement content\n")

	sum, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 1)
	_, err = os.Stat(filepath.Join(worktree, "replacement.txt"))
	testutil.NoError(t, err)
	testutil.True(t, gitBranchExists(repo, branch))
	_, err = d.Get(replacement.ID)
	testutil.NoError(t, err)
}

func TestDeferredResidentReclaimWaitsForFailedLocalBranchDeletion(t *testing.T) {
	const branch = "argus/worker"
	task := &model.Task{ID: "worker", Name: "Worker", Project: "p", Branch: branch}
	d, _, view := residentWorkerNukeFixture(t, task)
	repo := initGitRepo(t, t.TempDir())
	remote := t.TempDir()
	gitRun(t, remote, "init", "--bare")
	gitRun(t, repo, "remote", "add", "origin", remote)
	checkout := filepath.Join(t.TempDir(), "other-checkout")
	gitRun(t, repo, "worktree", "add", "-b", branch, checkout)
	gitRun(t, repo, "push", "origin", branch)
	testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: repo}))
	_, err := NukeResidentWorker(d, nil, view)
	testutil.NoError(t, err)
	lease, err := d.HeraResidentReclaimLease(task.ID)
	testutil.NoError(t, err)
	if lease == nil {
		t.Fatal("failed local cleanup lost the reclaim row")
	}
	testutil.False(t, lease.LocalDone)
	sum, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 0)
	gitRun(t, remote, "show-ref", "--verify", "refs/heads/"+branch)

	gitRun(t, repo, "worktree", "remove", checkout)
	sum, err = ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 1)
	testutil.False(t, gitBranchExists(repo, branch))
	testutil.False(t, gitBranchExists(remote, branch))
}

func TestSettledResidentReclaimPreservesSameTipOwnedOriginRef(t *testing.T) {
	const branch = "argus/worker"
	task := &model.Task{ID: "original", Name: "Worker", Project: "p", Branch: branch}
	d, _, view := residentWorkerNukeFixture(t, task)
	repo := initGitRepo(t, t.TempDir())
	remote := t.TempDir()
	gitRun(t, remote, "init", "--bare")
	gitRun(t, repo, "remote", "add", "origin", remote)
	gitRun(t, repo, "branch", branch)
	gitRun(t, repo, "push", "origin", branch)
	_, _, tip := agent.WorktreeRemoteBranchLease("", branch, repo)
	if tip == "" {
		t.Fatal("fixture lacks an origin branch lease")
	}
	testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: repo}))
	binding, err := d.HeraLiveBindingByRole(view.RoleID)
	testutil.NoError(t, err)
	testutil.NoError(t, d.NukeResidentWorkerBinding(view.RoleID, binding.ID, &db.HeraReclaimLease{
		RepoDir: repo, Branch: branch, Tip: tip, LocalDone: true,
	}))
	newTask := &model.Task{ID: "successor", Name: "Successor", Project: "p", Branch: "argus/successor", BaseBranch: "refs/remotes/origin/" + branch}
	testutil.NoError(t, d.Add(newTask))

	sum, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 1)
	gitRun(t, remote, "show-ref", "--verify", "refs/heads/"+branch)
}

func TestDeferredResidentReclaimFindsUnconfiguredRepositoryFromWorktree(t *testing.T) {
	home := t.TempDir()
	const branch = "argus/worker"
	repo := initGitRepo(t, t.TempDir())
	checkout := filepath.Join(home, ".argus", "worktrees", "worker")
	gitRun(t, repo, "worktree", "add", "-b", branch, checkout)
	task := &model.Task{ID: "worker", Name: "Worker", Worktree: checkout, Branch: branch}
	d, _, view := residentWorkerNukeFixture(t, task)
	t.Setenv("HOME", home)
	starting := true
	owner := nukeReclaimOwner{Runner: agent.NewRunner(nil), pending: &starting}
	_, err := NukeResidentWorker(d, owner, view)
	testutil.NoError(t, err)
	sum, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 1)
	testutil.False(t, agent.DirExists(checkout))
}

func TestLeasedGitTransportCancellationReleasesRepositoryOwnership(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := initGitRepo(t, t.TempDir())
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	git, err := exec.LookPath("git")
	testutil.NoError(t, err)
	bin := t.TempDir()
	marker := filepath.Join(bin, "transport-started")
	script := `#!/bin/sh
if [ "$1" = push ]; then
  printf started > "$ARGUS_TEST_LEASE_MARKER"
  sleep 12 &
  wait
fi
exec "$ARGUS_TEST_REAL_GIT" "$@"
`
	testutil.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700))
	t.Setenv("ARGUS_TEST_REAL_GIT", git)
	t.Setenv("ARGUS_TEST_LEASE_MARKER", marker)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	// Pay macOS's slow first exec of a new script outside the deadline.
	testutil.NoError(t, exec.Command("git", "--version").Run())
	result := make(chan error, 1)
	go func() {
		result <- residentRemoteBranchDeleteOwned(context.Background(), d, ResidentDeleteOptions{RemoteBranchTimeout: 3 * time.Second}, "worker",
			&db.HeraReclaimLease{RepoDir: repo, Branch: "argus/worker", Tip: "1234567"})
	}()
	select {
	case err := <-result:
		testutil.NoError(t, err)
	case <-time.After(8 * time.Second):
		t.Fatal("Git child kept the repository lock past cancellation")
	}
	_, err = os.Stat(marker)
	testutil.NoError(t, err)
	unlock, acquired, err := agent.TryLockTaskGitOwnership(context.Background(), repo)
	testutil.NoError(t, err)
	testutil.True(t, acquired)
	if acquired {
		unlock()
	}
}

func TestDeferredLocalReclaimPreservesLockedWorktreeInOriginalRepository(t *testing.T) {
	home := t.TempDir()
	repo, other := initGitRepo(t, t.TempDir()), initGitRepo(t, t.TempDir())
	const branch = "argus/worker"
	checkout := filepath.Join(home, ".argus", "worktrees", "worker")
	gitRun(t, repo, "worktree", "add", "-b", branch, checkout)
	gitRun(t, repo, "worktree", "lock", checkout)
	gitRun(t, other, "branch", branch)
	task := &model.Task{ID: "worker", Name: "Worker", Project: "p", Worktree: checkout, Branch: branch}
	d, _, view := residentWorkerNukeFixture(t, task)
	t.Setenv("HOME", home)
	testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: other}))
	_, err := NukeResidentWorker(d, nil, view)
	testutil.NoError(t, err)
	testutil.True(t, agent.DirExists(checkout))
	lease, err := d.HeraResidentReclaimLease(task.ID)
	testutil.NoError(t, err)
	if lease == nil {
		t.Fatal("locked worktree lost its pending cleanup record")
	}
	testutil.False(t, lease.LocalDone)
	testutil.True(t, agent.SamePath(repo, lease.RepoDir))

	gitRun(t, repo, "worktree", "unlock", checkout)
	sum, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 1)
	testutil.False(t, agent.DirExists(checkout))
	testutil.True(t, gitBranchExists(other, branch))
}

func TestResidentReclaimKeepsCapturedRepositoryAfterWorktreeReuse(t *testing.T) {
	home := t.TempDir()
	original, other := initGitRepo(t, t.TempDir()), initGitRepo(t, t.TempDir())
	checkout := filepath.Join(home, ".argus", "worktrees", "worker")
	const branch = "argus/worker"
	gitRun(t, original, "worktree", "add", "-b", branch, checkout)
	task := &model.Task{ID: "worker", Name: "Worker", Worktree: checkout}
	d, _, view := residentWorkerNukeFixture(t, task)
	t.Setenv("HOME", home)
	starting := true
	owner := nukeReclaimOwner{Runner: agent.NewRunner(nil), pending: &starting}
	_, err := NukeResidentWorker(d, owner, view)
	testutil.NoError(t, err)
	gitRun(t, original, "worktree", "remove", checkout)
	gitRun(t, other, "worktree", "add", "-b", branch, checkout)

	sum, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 0)
	testutil.True(t, agent.DirExists(checkout))
	testutil.True(t, gitBranchExists(other, branch))
	lease, err := d.HeraResidentReclaimLease(task.ID)
	testutil.NoError(t, err)
	if lease == nil {
		t.Fatal("deferred worker reclaim was lost")
	}
	testutil.True(t, agent.SamePath(lease.RepoDir, original))
	testutil.False(t, lease.LocalDone)
}

func TestResidentReclaimRefusesLeasedPushAfterRepositoryAliasChanges(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	original, other := initGitRepo(t, t.TempDir()), initGitRepo(t, t.TempDir())
	alias := filepath.Join(t.TempDir(), "repository")
	testutil.NoError(t, os.Symlink(original, alias))
	repoID, err := agent.TaskGitRepositoryID(context.Background(), alias)
	testutil.NoError(t, err)
	lease := &db.HeraReclaimLease{RepoDir: alias, RepoID: repoID, Branch: "argus/worker", Tip: "1234567"}
	testutil.NoError(t, os.Remove(alias))
	testutil.NoError(t, os.Symlink(other, alias))
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	called := false
	err = residentRemoteBranchDeleteOwned(context.Background(), d, ResidentDeleteOptions{
		RemoteBranchDelete: func(context.Context, string, string, string) error {
			called = true
			return nil
		},
	}, "worker", lease)
	testutil.Error(t, err)
	testutil.False(t, called)
}

func TestResidentReclaimRefusesLeasedPushAfterCapturedPathChanges(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	original, other := initGitRepo(t, t.TempDir()), initGitRepo(t, t.TempDir())
	repoID, err := agent.TaskGitRepositoryID(context.Background(), original)
	testutil.NoError(t, err)
	lease := &db.HeraReclaimLease{RepoDir: original, RepoID: repoID, Branch: "argus/worker", Tip: "1234567"}
	testutil.NoError(t, os.Rename(original, filepath.Join(t.TempDir(), "moved-repository")))
	testutil.NoError(t, os.Symlink(other, original))
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	called := false
	err = residentRemoteBranchDeleteOwned(context.Background(), d, ResidentDeleteOptions{
		RemoteBranchDelete: func(context.Context, string, string, string) error {
			called = true
			return nil
		},
	}, "worker", lease)
	testutil.Error(t, err)
	testutil.False(t, called)
}

func TestResidentStackReclaimPreservesRemappedRepository(t *testing.T) {
	for _, deferred := range []bool{false, true} {
		name := "immediate follow-up"
		if deferred {
			name = "deferred sweep"
		}
		t.Run(name, func(t *testing.T) {
			task := &model.Task{ID: "worker", Name: "Worker", Project: "p", Branch: "root"}
			d, _, view := residentWorkerNukeFixture(t, task)
			original, other := initGitRepo(t, t.TempDir()), initGitRepo(t, t.TempDir())
			gitRun(t, original, "branch", "root")
			gitRun(t, other, "branch", "root")
			gitRun(t, other, "branch", "child")
			gitRun(t, other, "branch", "tip")
			gitRun(t, other, "update-ref", "refs/remotes/origin/child", "child")
			testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: original}))
			var runner NukeRunner
			if deferred {
				runner = nukeReclaimOwner{Runner: agent.NewRunner(nil), pending: &deferred}
			}
			followUp, err := NukeResidentWorker(d, runner, view)
			testutil.NoError(t, err)
			testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: other}))
			testutil.NoError(t, d.Add(&model.Task{ID: "child", Name: "Child", Project: "p", Branch: "child", BaseBranch: "root"}))
			testutil.NoError(t, d.Add(&model.Task{ID: "tip", Name: "Tip", Project: "p", Branch: "tip", BaseBranch: "child"}))
			if deferred {
				summary, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
				testutil.NoError(t, err)
				testutil.Equal(t, summary.Pruned, 1)
			} else {
				followUp()
			}
			testutil.True(t, gitBranchExists(other, "child"))
		})
	}
}

func TestDeferredResidentReclaimPreservesLinkedStackBaseAfterProjectRemap(t *testing.T) {
	const branch = "argus/worker"
	task := &model.Task{ID: "worker", Name: "Worker", Project: "p", Branch: branch}
	d, _, view := residentWorkerNukeFixture(t, task)
	repo := initGitRepo(t, t.TempDir())
	other := initGitRepo(t, t.TempDir())
	remote := t.TempDir()
	gitRun(t, remote, "init", "--bare")
	gitRun(t, repo, "remote", "add", "origin", remote)
	gitRun(t, repo, "branch", branch)
	gitRun(t, repo, "push", "origin", branch)
	childCheckout := filepath.Join(t.TempDir(), "child")
	gitRun(t, repo, "worktree", "add", "-b", "child", childCheckout, branch)
	testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: repo}))
	testutil.NoError(t, d.Add(&model.Task{ID: "child", Name: "Child", Project: task.Project, Worktree: childCheckout, Branch: "child", BaseBranch: branch}))
	starting := true
	owner := nukeReclaimOwner{Runner: agent.NewRunner(nil), pending: &starting}
	_, err := NukeResidentWorker(d, owner, view)
	testutil.NoError(t, err)
	testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: other}))

	sum, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 1)
	gitRun(t, repo, "show-ref", "--verify", "refs/heads/"+branch)
	gitRun(t, remote, "show-ref", "--verify", "refs/heads/"+branch)
}

func TestDeferredResidentReclaimPreservesRefAfterOriginChanges(t *testing.T) {
	const branch = "argus/worker"
	task := &model.Task{ID: "worker", Name: "Worker", Project: "p", Branch: branch}
	d, _, view := residentWorkerNukeFixture(t, task)
	repo := initGitRepo(t, t.TempDir())
	original, other := t.TempDir(), t.TempDir()
	gitRun(t, original, "init", "--bare")
	gitRun(t, other, "init", "--bare")
	gitRun(t, repo, "remote", "add", "origin", original)
	gitRun(t, repo, "branch", branch)
	gitRun(t, repo, "push", "origin", branch)
	gitRun(t, repo, "push", other, branch)
	testutil.NoError(t, d.SetProject(task.Project, config.Project{Path: repo}))
	starting := true
	owner := nukeReclaimOwner{Runner: agent.NewRunner(nil), pending: &starting}
	_, err := NukeResidentWorker(d, owner, view)
	testutil.NoError(t, err)
	gitRun(t, repo, "remote", "set-url", "origin", other)

	sum, err := ReconcileHeraReclaims(d, &fakeSessionChecker{})
	testutil.NoError(t, err)
	testutil.Equal(t, sum.Pruned, 1)
	gitRun(t, original, "show-ref", "--verify", "refs/heads/"+branch)
	gitRun(t, other, "show-ref", "--verify", "refs/heads/"+branch)
}

func TestResidentReclaimRefusesRepositoryReplacedAtCapturedPath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	original, other := initGitRepo(t, t.TempDir()), initGitRepo(t, t.TempDir())
	repository, err := agent.CaptureTaskGitRepository(context.Background(), original)
	testutil.NoError(t, err)
	lease := &db.HeraReclaimLease{RepoDir: original, RepoID: repository.CommonDir, RepoStamp: repository.Stamp, Branch: "argus/worker", Tip: "1234567"}
	testutil.NoError(t, os.Rename(original, filepath.Join(t.TempDir(), "moved-repository")))
	testutil.NoError(t, os.Rename(other, original))
	replacement, err := agent.CaptureTaskGitRepository(context.Background(), original)
	testutil.NoError(t, err)
	testutil.Equal(t, replacement.CommonDir, repository.CommonDir)

	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	called := false
	err = residentRemoteBranchDeleteOwned(context.Background(), d, ResidentDeleteOptions{
		RemoteBranchDelete: func(context.Context, string, string, string) error {
			called = true
			return nil
		},
	}, "worker", lease)
	testutil.Error(t, err)
	testutil.False(t, called)

	got := StackTasksInRepository(context.Background(), config.Config{}, repository,
		[]*model.Task{{ID: "child", BaseBranch: "argus/worker", Worktree: replacement.Directory}})
	testutil.Equal(t, len(got), 0)
}

// A session that exits on Stop but has not settled by the end of the wait is
// refused ("had not settled"), the recheck never runs, and the worker is left
// resumable. Covers both the wait measured from the Stop call's START (not
// its return) and GiveUpBy capping it.
func TestNukeResidentWorkerChecked_ExitedNotSettledRefuses(t *testing.T) {
	for _, tc := range []struct {
		name      string
		stopTakes time.Duration
		giveUp    time.Duration // after the start; 0 = none
	}{
		// Stop takes 5s; Max (10s from the Stop's start) ends 5s after it
		// returned, before the 6s settle.
		{"slow stop", 5 * time.Second, 0},
		// Instant stop; GiveUpBy ends the wait at 3s, before the 6s settle.
		{"give up by", 0, 3 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := &model.Task{ID: "w", Name: "w", Project: "p", Status: model.StatusInProgress}
			d, _, view := residentWorkerNukeFixture(t, task)
			var events []string
			clk := newFakeStopClock()
			runner := &slowStopRunner{recordingNukeRunner: &recordingNukeRunner{live: map[string]bool{task.ID: true}, events: &events}, clk: clk, stopTakes: tc.stopTakes}
			opts := ResidentDeleteOptions{Clock: clk.clock(),
				Recheck: func(*model.Task) error {
					events = append(events, "recheck")
					return nil
				},
				Wait: StopWait{Max: 10 * time.Second, Settle: 6 * time.Second, Poll: 100 * time.Millisecond}}
			if tc.giveUp > 0 {
				opts.GiveUpBy = clk.Now().Add(tc.giveUp)
			}
			_, err := NukeResidentWorkerChecked(d, runner, view, opts)
			testutil.ErrorIs(t, err, ErrWorkerSessionStillRunning)
			testutil.Contains(t, err.Error(), "had not settled")
			testutil.DeepEqual(t, events, []string{"stop"})
			r, rErr := d.HeraRole(view.RoleID)
			testutil.NoError(t, rErr)
			testutil.True(t, r.NukedAt == nil)
			got, gErr := d.Get(task.ID)
			testutil.NoError(t, gErr)
			testutil.Equal(t, got.Status, model.StatusInReview)
			awaiting, aErr := d.HeraWorkerAwaitingCloseout(task.ID)
			testutil.NoError(t, aErr)
			testutil.False(t, awaiting)
		})
	}
}

// repoLockFix is a resident worker whose worktree directory exists in a
// project with a repo path, so the delete reclaims under the repo lock.
type repoLockFix struct {
	d      *db.DB
	task   *model.Task
	view   *heramodel.RoleView
	repo   string
	runner *recordingNukeRunner
	events *[]string
	opts   ResidentDeleteOptions
	clk    *fakeStopClock
}

func newRepoLockFix(t *testing.T) *repoLockFix {
	t.Helper()
	repo := t.TempDir()
	wt := filepath.Join(t.TempDir(), "wt")
	testutil.NoError(t, os.MkdirAll(wt, 0o755))
	task := &model.Task{ID: "w", Name: "w", Project: "p", Worktree: wt, Status: model.StatusInProgress}
	d, _, view := residentWorkerNukeFixture(t, task)
	testutil.NoError(t, d.SetProject("p", config.Project{Path: repo}))
	events := []string{}
	f := &repoLockFix{d: d, task: task, view: view, repo: repo, events: &events, clk: newFakeStopClock()}
	f.runner = &recordingNukeRunner{live: map[string]bool{task.ID: true}, events: f.events}
	f.opts = ResidentDeleteOptions{Clock: f.clk.clock(), Wait: StopWait{Max: 10 * time.Second, Settle: time.Second, Poll: 100 * time.Millisecond}}
	return f
}

func (f *repoLockFix) nuked(t *testing.T) bool {
	t.Helper()
	r, err := f.d.HeraRole(f.view.RoleID)
	testutil.NoError(t, err)
	return r.NukedAt != nil
}

// Another cleanup holding the repo's lock past MutateBy refuses "host busy"
// before the first change; the resident delete never queues on it after the
// stop.
func TestNukeResidentWorkerChecked_RepoLockBusyBeforeStop(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(map[bool]string{false: "non-force", true: "force"}[force], func(t *testing.T) {
			logs := captureResidentSlog(t)
			f := newRepoLockFix(t)
			unlock, err := agent.LockRepoContext(context.Background(), f.repo)
			testutil.NoError(t, err)
			released := make(chan struct{})
			done := make(chan struct{})
			// Old code would block on the lock after the nuke; release it
			// eventually so a regression fails instead of hanging.
			go func() {
				defer close(done)
				select {
				case <-released:
				case <-time.After(5 * time.Second):
				}
				unlock()
			}()
			if !force {
				f.opts.Recheck = func(*model.Task) error { return nil }
			}
			f.opts.MutateBy = f.clk.Now().Add(2 * time.Second)
			_, err = NukeResidentWorkerChecked(f.d, f.runner, f.view, f.opts)
			close(released)
			<-done
			testutil.ErrorIs(t, err, ErrHostBusy)
			testutil.Contains(t, err.Error(), "held its lock")
			testutil.Equal(t, len(*f.events), 0)
			testutil.False(t, f.nuked(t))
			got, gErr := f.d.Get(f.task.ID)
			testutil.NoError(t, gErr)
			testutil.Equal(t, got.Status, model.StatusInProgress)
			testutil.False(t, got.Archived)
			_, sErr := os.Stat(f.task.Worktree)
			testutil.NoError(t, sErr)
			testutil.Contains(t, logs.String(), "host busy (repo cleanup lock")
		})
	}
}

// The repo lock is held from before the stop through the recheck and the
// local removal, and released before followUp runs.
func TestNukeResidentWorkerChecked_RepoLockHeldAcrossStop(t *testing.T) {
	f := newRepoLockFix(t)
	heldAt := func(what string) {
		if unlock, ok := agent.TryLockRepo(f.repo); ok {
			unlock()
			t.Errorf("repo lock not held at %s", what)
		}
	}
	f.runner.onStop = func(string) { heldAt("the stop") }
	f.opts.Recheck = func(*model.Task) error {
		*f.events = append(*f.events, "recheck")
		heldAt("the recheck")
		return nil
	}
	f.opts.MutateBy = f.clk.Now().Add(time.Minute)
	// reclaimResidentWorkerTask probes session presence just before and just
	// after the local removal; both probes must still see the lock held.
	probes := 0
	runner := &probingNukeRunner{
		recordingNukeRunner: f.runner,
		probeErr: func(bool) error {
			if slices.Contains(*f.events, "recheck") {
				probes++
				heldAt("local removal")
			}
			return nil
		},
	}
	followUp, err := NukeResidentWorkerChecked(f.d, runner, f.view, f.opts)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, *f.events, []string{"stop", "recheck"})
	testutil.True(t, probes >= 2)
	testutil.True(t, f.nuked(t))
	unlock, ok := agent.TryLockRepo(f.repo)
	testutil.True(t, ok) // released before followUp
	unlock()
	followUp()
}
