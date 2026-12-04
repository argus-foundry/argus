package daemon

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// LaunchTaskReq requests creation with normal routing defaults. Cwd is the
// calling shell's absolute path and is only consulted when Project is empty.
type LaunchTaskReq struct {
	Prompt  string
	Project string
	Cwd     string
}

type LaunchTaskResp struct {
	ID      string
	Project string
}

// LaunchTask is a daemon-only RPC: the daemon owns the project configuration,
// task database and launch orchestration even when a supervisor owns the PTY.
func (s *RPCService) LaunchTask(req *LaunchTaskReq, resp *LaunchTaskResp) error {
	task, err := s.daemon.launchTask(*req)
	if err != nil {
		uxlog.Log("[cli-launch] failed: %v", err)
		slog.Warn("[cli-launch] failed", "err", err)
		if errors.Is(err, agent.ErrStartAmbiguous) {
			return errors.New("task launch outcome unknown; the task and worktree were preserved; check the Argus task list before retrying")
		}
		return err
	}
	*resp = LaunchTaskResp{ID: task.ID, Project: task.Project}
	uxlog.Log("[cli-launch] started task=%s project=%q", task.ID, task.Project)
	return nil // CreateAndStart already writes the successful launch to daemon.log.
}

func (d *Daemon) launchTask(req LaunchTaskReq) (*model.Task, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("prompt must not be blank")
	}
	projects := d.db.Config().Projects
	project := req.Project
	if project != "" {
		if _, ok := projects[project]; !ok {
			return nil, fmt.Errorf("project %q is not configured; use -p <project> with a configured name", project)
		}
	} else {
		if !filepath.IsAbs(req.Cwd) {
			return nil, errors.New("cannot infer project without an absolute current directory; use -p <project>")
		}
		cwd, err := filepath.EvalSymlinks(req.Cwd)
		if err != nil {
			return nil, fmt.Errorf("cannot resolve current directory; use -p <project>: %w", err)
		}
		tasks, err := d.db.TasksChecked()
		if err != nil {
			return nil, fmt.Errorf("cannot list worktrees for project inference; use -p <project>: %w", err)
		}
		project, err = inferLaunchProject(cwd, projects, tasks)
		if err != nil {
			return nil, err
		}
	}

	return HeadlessCreateTask(d.db, d.runner, HeadlessInput{
		Project:  project,
		Prompt:   req.Prompt,
		Name:     model.GenerateNameFromPrompt(req.Prompt),
		AutoName: true,
	})
}

// inferLaunchProject matches a canonical cwd against all candidate roots.
// Equal-length containing paths must be identical, but may be registered
// under different projects. A deeper match resets any shallower ambiguity.
func inferLaunchProject(cwd string, projects map[string]config.Project, tasks []*model.Task) (string, error) {
	var project string
	var best int
	var ambiguous bool
	match := func(name, path string) {
		if path == "" {
			return
		}
		root, err := filepath.EvalSymlinks(path)
		if err != nil || len(root) < best {
			return
		}
		prefix := strings.TrimSuffix(root, string(filepath.Separator)) + string(filepath.Separator)
		if cwd != root && !strings.HasPrefix(cwd, prefix) {
			return
		}
		if len(root) > best {
			project, best, ambiguous = name, len(root), false
		} else if name != project {
			ambiguous = true
		}
	}
	for name, p := range projects {
		match(name, p.Path)
	}
	for _, task := range tasks {
		if _, ok := projects[task.Project]; ok {
			match(task.Project, task.Worktree)
		}
	}
	if project == "" {
		return "", fmt.Errorf("current directory %q is not in a configured Argus project; use -p <project>", cwd)
	}
	if ambiguous {
		return "", fmt.Errorf("current directory %q matches multiple Argus projects; use -p <project>", cwd)
	}
	return project, nil
}
