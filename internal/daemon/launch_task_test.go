package daemon

import (
	"net"
	"net/rpc"
	"net/rpc/jsonrpc"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestInferLaunchProject(t *testing.T) {
	base := t.TempDir()
	checkout := filepath.Join(base, "repo")
	nested := filepath.Join(checkout, "nested")
	worktree := filepath.Join(base, "worktree")
	sibling := filepath.Join(base, "repo-other")
	for _, dir := range []string{nested, worktree, sibling} {
		testutil.NoError(t, os.MkdirAll(dir, 0o700))
	}
	link := filepath.Join(base, "link")
	testutil.NoError(t, os.Symlink(checkout, link))
	worktreeAlias := filepath.Join(base, "worktree-link")
	testutil.NoError(t, os.Symlink(worktree, worktreeAlias))
	stale := filepath.Join(base, "missing")

	for _, tc := range []struct {
		name, cwd, project, wantErr string
		extra                       map[string]config.Project
		tasks                       []*model.Task
	}{
		{name: "checkout", cwd: checkout, project: "parent"},
		{name: "subdirectory", cwd: nested, project: "parent"},
		{name: "deepest wins", cwd: nested, project: "child", extra: map[string]config.Project{"child": {Path: nested}}},
		{name: "deeper match settles tie", cwd: nested, project: "child", extra: map[string]config.Project{"alias": {Path: link}, "child": {Path: nested}}},
		{name: "false prefix", cwd: sibling, wantErr: "not in a configured Argus project"},
		{name: "symlinked project root", cwd: worktree, project: "linked", extra: map[string]config.Project{"linked": {Path: worktreeAlias}}},
		{name: "same root different projects", cwd: checkout, extra: map[string]config.Project{"alias": {Path: link}}, wantErr: "matches multiple Argus projects"},
		{name: "recorded worktree", cwd: worktree, project: "parent", tasks: []*model.Task{{Worktree: worktree, Project: "parent"}}},
		{name: "same worktree same project", cwd: worktree, project: "parent", tasks: []*model.Task{{Worktree: worktree, Project: "parent"}, {Worktree: worktree, Project: "parent"}}},
		{name: "removed worktree project", cwd: worktree, tasks: []*model.Task{{Worktree: worktree, Project: "removed"}}, wantErr: "not in a configured Argus project"},
		{name: "missing root", cwd: sibling, extra: map[string]config.Project{"missing": {Path: stale}}, wantErr: "not in a configured Argus project"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projects := map[string]config.Project{"parent": {Path: checkout}, "empty": {}}
			for key, proj := range tc.extra {
				projects[key] = proj
			}
			cwd, err := filepath.EvalSymlinks(tc.cwd)
			testutil.NoError(t, err)
			project, err := inferLaunchProject(cwd, projects, tc.tasks)
			testutil.Equal(t, project, tc.project)
			if tc.wantErr == "" {
				testutil.NoError(t, err)
			} else {
				testutil.Error(t, err)
				testutil.Contains(t, err.Error(), tc.wantErr)
				testutil.Contains(t, err.Error(), "-p <project>")
			}
		})
	}
}

func TestRPCLaunchTask(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d, _ := testDaemon(t)
	repo := t.TempDir()
	nested := filepath.Join(repo, "docs")
	testutil.NoError(t, os.Mkdir(nested, 0o700))
	mustGit(t, repo, "init", "-q")
	mustGit(t, repo, "-c", "user.email=test@example.com", "-c", "user.name=Test", "commit", "--allow-empty", "-qm", "init")
	// Argus appends the task prompt to the backend command. Have the shell
	// take those extra arguments instead of passing them to sleep.
	testutil.NoError(t, d.db.SetBackend("test", config.Backend{Command: "sh -c 'exec sleep 30'"}))
	testutil.NoError(t, d.db.SetConfigValue("defaults.backend", "test"))
	testutil.NoError(t, d.db.SetProject("dotfiles", config.Project{Path: repo, Branch: "HEAD"}))
	alias := filepath.Join(t.TempDir(), "alias")
	testutil.NoError(t, os.Symlink(nested, alias))

	srv := rpc.NewServer()
	testutil.NoError(t, srv.RegisterName("Daemon", &RPCService{daemon: d, sessionCore: d.sessionCore}))
	local, remote := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.ServeCodec(jsonrpc.NewServerCodec(remote))
	}()
	c := jsonrpc.NewClient(local)
	t.Cleanup(func() { _ = c.Close(); <-done })

	for _, tc := range []struct {
		name    string
		req     LaunchTaskReq
		wantErr string
	}{
		{"blank prompt", LaunchTaskReq{Prompt: " \t", Cwd: repo}, "prompt must not be blank"},
		{"unknown override", LaunchTaskReq{Prompt: "prompt", Project: "typo", Cwd: repo}, `project "typo" is not configured`},
		{"outside project", LaunchTaskReq{Prompt: "prompt", Cwd: t.TempDir()}, "use -p <project>"},
		{"relative directory", LaunchTaskReq{Prompt: "prompt", Cwd: "."}, "absolute current directory"},
		{"missing directory", LaunchTaskReq{Prompt: "prompt", Cwd: filepath.Join(repo, "missing")}, "cannot resolve current directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resp LaunchTaskResp
			err := c.Call("Daemon.LaunchTask", &tc.req, &resp)
			testutil.Error(t, err)
			testutil.Contains(t, err.Error(), tc.wantErr)
			tasks, err := d.db.TasksChecked()
			testutil.NoError(t, err)
			testutil.Equal(t, len(tasks), 0)
		})
	}

	var worktree string
	for _, tc := range []struct {
		name       string
		req        LaunchTaskReq
		inWorktree bool
	}{
		{"infer through symlink", LaunchTaskReq{Prompt: "add scrawl to Brewfile", Cwd: alias}, false},
		{"infer from task worktree", LaunchTaskReq{Prompt: "inspect dependencies"}, true},
		{"explicit skips cwd", LaunchTaskReq{Prompt: "verify Brewfile", Project: "dotfiles", Cwd: "invalid"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.inWorktree {
				testutil.NotEqual(t, worktree, "")
				tc.req.Cwd = worktree
			}
			var resp LaunchTaskResp
			testutil.NoError(t, c.Call("Daemon.LaunchTask", &tc.req, &resp))
			testutil.NotEqual(t, resp.ID, "")
			t.Cleanup(func() {
				testutil.NoError(t, d.runner.Stop(resp.ID))
				deadline := time.Now().Add(5 * time.Second)
				for len(d.runner.Running()) > 0 && time.Now().Before(deadline) {
					time.Sleep(10 * time.Millisecond)
				}
				testutil.Equal(t, len(d.runner.Running()), 0)
			})
			testutil.Equal(t, resp.Project, "dotfiles")
			task, err := d.db.Get(resp.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, task.Project, "dotfiles")
			testutil.Equal(t, task.Prompt, tc.req.Prompt)
			testutil.Equal(t, task.Name, model.GenerateNameFromPrompt(tc.req.Prompt))
			testutil.Equal(t, task.Backend, "test")
			testutil.Equal(t, task.Status, model.StatusInProgress)
			testutil.NotNil(t, d.runner.Get(resp.ID))
			worktree = task.Worktree
		})
	}

	t.Run("supervisor may still start", func(t *testing.T) {
		d.runner = ambiguousLaunchRunner{d.runner}
		req := LaunchTaskReq{Prompt: "check style", Project: "dotfiles"}
		var resp LaunchTaskResp
		err := c.Call("Daemon.LaunchTask", &req, &resp)
		testutil.Error(t, err)
		testutil.Contains(t, err.Error(), "task launch outcome unknown")
		testutil.Contains(t, err.Error(), "check the Argus task list before retrying")
		task, err := d.db.FindByNameProject(model.GenerateNameFromPrompt(req.Prompt), req.Project)
		testutil.NoError(t, err)
		testutil.NotNil(t, task)
		testutil.Equal(t, task.Status, model.StatusPending)
		_, err = os.Stat(task.Worktree)
		testutil.NoError(t, err)
	})
}

type ambiguousLaunchRunner struct{ agent.SessionRunner }

func (ambiguousLaunchRunner) Start(*model.Task, config.Config, uint16, uint16, bool) (agent.SessionHandle, error) {
	return nil, agent.ErrStartAmbiguous
}
