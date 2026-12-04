package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestSmoke_WorkspaceFilter(t *testing.T) {
	for _, tc := range []struct {
		name string
		rail string
		key  rune
	}{
		{name: "classic", rail: "false", key: '/'},
		{name: "rail with rebind", rail: "true", key: ';'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()
			cmd := exec.Command("git", "init", "-q", dir)
			testutil.NoError(t, cmd.Run())
			testutil.NoError(t, os.MkdirAll(filepath.Join(dir, "nested", "sub"), 0o755))
			const match = "nested/sub/q1?.txt"
			for _, path := range []string{"a.txt", match, "nested/sub/q0.txt"} {
				testutil.NoError(t, os.WriteFile(filepath.Join(dir, path), []byte("content\n"), 0o644))
			}
			config := "[ui]\ntasks_rail = " + tc.rail + "\n"
			if tc.key != '/' {
				config += "[keybindings.filepanel]\nfilter = ';'\n"
			}
			d := testDBWithConfig(t, config)
			task := &model.Task{ID: "ws-filter", Name: "Workspace filter", Status: model.StatusComplete, Worktree: dir}
			testutil.NoError(t, d.Add(task))
			app := New(d, agent.NewRunner(nil), false)
			sim, stop := wireApp(t, app)
			defer stop()
			app.tapp.QueueUpdateDraw(func() {
				sim.SetSize(160, 35)
				app.onTaskSelect(task, false)
				app.clearAgentZen()
			})
			waitForCond(t, app.tapp, "initial Git status", func() bool { return app.filePanel.FileCount() == 2 })

			sess := &recordingWriteSession{fakeKickSession: &fakeKickSession{alive: true}}
			app.tapp.QueueUpdateDraw(func() { app.agentPane.SetSession(sess) })
			sim.InjectKey(tcell.KeyRune, '/', 0)
			syncUI(t, app.tapp)
			readUI(t, app.tapp, func() {
				testutil.False(t, app.filePanel.EditingFileFilter())
				testutil.DeepEqual(t, sess.writes, [][]byte{[]byte("/")})
				app.agentPane.SetSession(nil)
			})
			sim.InjectKey(tcell.KeyRight, 0, tcell.ModAlt) // Cmd+Right: focus Workspace.
			syncUI(t, app.tapp)
			sim.InjectKey(tcell.KeyRune, tc.key, 0)
			sim.InjectKey(tcell.KeyRune, 'q', 0)
			syncUI(t, app.tapp)
			readUI(t, app.tapp, func() {
				testutil.True(t, app.filePanel.EditingFileFilter())
				var focus tview.Primitive = app.filePanel
				if tc.rail == "true" {
					focus = app.tasksRailPage
				}
				testutil.Equal(t, app.tapp.GetFocus(), focus)
			})
			waitForCond(t, app.tapp, "typed search can select a collapsed child", func() bool {
				f := app.filePanel.SelectedFile()
				return f != nil && f.Path == "nested/sub/q0.txt"
			})
			app.tapp.QueueEvent(tcell.NewEventPaste(true))
			for _, r := range "1?.txt NESTED/" {
				app.tapp.QueueEvent(tcell.NewEventKey(tcell.KeyRune, r, 0))
			}
			app.tapp.QueueEvent(tcell.NewEventPaste(false))
			// Enter confirms the query and cannot also open a diff.
			app.tapp.QueueEvent(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
			waitForCond(t, app.tapp, "paste and nested file match", func() bool {
				f := app.filePanel.SelectedFile()
				return !app.filePanel.EditingFileFilter() && f != nil && f.Path == match
			})
			readUI(t, app.tapp, func() { testutil.False(t, app.agentPane.InDiffMode()) })

			// A subsequent status refresh must refresh collapsed children too.
			const newMatch = "nested/sub/new-q1?.txt"
			testutil.NoError(t, os.Rename(filepath.Join(dir, match), filepath.Join(dir, newMatch)))
			readUI(t, app.tapp, app.refreshAgentGitStatus)
			waitForCond(t, app.tapp, "confirmed filter sees refreshed collapsed children", func() bool {
				f := app.filePanel.SelectedFile()
				return f != nil && f.Path == newMatch
			})
			sim.InjectKey(tcell.KeyEnter, 0, 0)
			waitForCond(t, app.tapp, "filtered file opens a diff", app.agentPane.InDiffMode)
			sim.InjectKey(tcell.KeyEscape, 0, 0) // Close diff.
			syncUI(t, app.tapp)
			readUI(t, app.tapp, func() {
				var focus tview.Primitive = app.agentPane
				if tc.rail == "true" {
					focus = app.tasksRailPage
				}
				testutil.Equal(t, app.tapp.GetFocus(), focus)
			})
			sim.InjectKey(tcell.KeyRight, 0, tcell.ModAlt) // Focus Workspace again.
			sim.InjectKey(tcell.KeyEscape, 0, 0)           // Clear the confirmed query.
			syncUI(t, app.tapp)
			readUI(t, app.tapp, func() {
				testutil.False(t, app.filePanel.HasFileQuery())
				testutil.Equal(t, app.agentFocus, focusFiles)
				testutil.DeepEqual(t, app.filePanel.SelectedFile(), &gitutil.ChangedFile{Path: "a.txt", Status: "??"})
				app.applyWorkspaceDiff(app.workspaceGit, gitutil.FileDiffMsg{
					TaskID: task.ID, FilePath: newMatch, Diff: "@@ -0,0 +1 @@\n+content\n",
				})
				testutil.False(t, app.agentPane.InDiffMode())
			})
			app.tapp.QueueUpdateDraw(func() {
				// Simulate a stale response after rebinding the very same task ID.
				oldWatch := app.workspaceGit
				app.filePanel.BeginFileFilter()
				app.filePanel.HandleFileFilterKey(tcell.NewEventKey(tcell.KeyRune, 'a', 0))
				app.onTaskSelect(&model.Task{ID: task.ID, Name: task.Name, Status: task.Status}, false)
				oldWatch.loadingUntracked = true
				app.applyWorkspaceUntracked(oldWatch, task.ID, []gitutil.ChangedFile{{Path: match}}, nil)
				testutil.True(t, oldWatch.loadingUntracked)
				testutil.False(t, app.filePanel.HasFileQuery())
				testutil.False(t, app.filePanel.EditingFileFilter())
			})
		})
	}
}
