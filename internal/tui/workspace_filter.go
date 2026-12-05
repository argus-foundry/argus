package tui

import (
	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// One watch per view binding, so even leaving and returning to the same task
// cannot publish a former binding's paths into the new one.
type workspaceGitWatch struct {
	loadingStatus    bool
	loadingUntracked bool
}

func (a *App) editingWorkspaceFilter() bool {
	return a.mode == modeAgent && a.agentFocus == focusFiles &&
		!a.agentPane.InDiffMode() && a.filePanel.EditingFileFilter()
}

func (a *App) refreshWorkspaceFilter(refresh bool) {
	watch, dir, taskID := a.workspaceGit, a.worktreeDir, a.agentState.TaskID
	if watch == nil || dir == "" || watch.loadingUntracked || !a.filePanel.NeedsUntrackedFiles(refresh) {
		return
	}
	watch.loadingUntracked = true
	go func() {
		files, err := gitutil.ListUntrackedFiles(dir)
		a.tapp.QueueUpdateDraw(func() { a.applyWorkspaceUntracked(watch, taskID, files, err) })
	}()
}

func (a *App) applyWorkspaceUntracked(watch *workspaceGitWatch, taskID string, files []gitutil.ChangedFile, err error) {
	if watch != a.workspaceGit {
		uxlog.Log("[workspace-filter] skipped stale untracked files task=%s", taskID)
		return
	}
	watch.loadingUntracked = false
	uxlog.Log("[workspace-filter] untracked files task=%s count=%d error=%v", taskID, len(files), err)
	a.filePanel.SetUntrackedFiles(files, err)
}
