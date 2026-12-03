package tui

import (
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/transcriptstate"
	"github.com/gdamore/tcell/v2"
)

func TestSettingsAgentChecklist(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "checklist.sqlite")
	d, err := db.Open(path)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, d.Close()) })
	app := New(d, agent.NewRunner(nil), false)
	app.settings.Refresh()
	testutil.False(t, d.Config().UI.AgentChecklist)
	testutil.False(t, app.checklist.enabled.Load())
	for _, key := range []tcell.Key{tcell.KeyEnter, tcell.KeyRight} {
		t.Run(tcell.NewEventKey(key, 0, 0).Name(), func(t *testing.T) {
			selectRowInCategory(t, app.settings, catAppearance, srAgentChecklist, "")
			testutil.True(t, app.settings.HandleKey(tcell.NewEventKey(key, 0, 0)))
			on := key == tcell.KeyEnter
			testutil.Equal(t, app.checklist.enabled.Load(), on)
			saved, found, err := db.ReadConfigValueReadOnly(path, "ui.agent_checklist")
			testutil.NoError(t, err)
			testutil.True(t, found)
			testutil.Equal(t, saved == "true", on)
			app.settings.SetRect(0, 0, 100, 30)
			app.settings.Draw(drawSim(t))
		})
	}
	app.setAgentChecklist(true)
	app.clearAgentZen()
	app.resetTaskChecklist("fixture")
	app.applyTaskChecklist("fixture", []transcriptstate.Step{{Title: "Still visible", Status: transcriptstate.Current}})
	app.resetTaskBoard("fixture")
	app.applyTaskBoard(taskBoardSnapshot{taskID: "fixture", roleID: 1, eligible: true})
	app.applyTaskBoardLayout(nil, 0, 0, 170, 44)
	testutil.True(t, app.taskBoard.open)
	testutil.True(t, app.checklist.open)
	selectRowInCategory(t, app.settings, catAppearance, srTaskBoard, "")
	testutil.True(t, app.settings.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0)))
	app.applyTaskBoardLayout(nil, 0, 0, 170, 44)
	testutil.False(t, app.taskBoard.open)
	testutil.True(t, app.checklist.open)
}
