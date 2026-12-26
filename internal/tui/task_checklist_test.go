package tui

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/board/boardtest"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/claudesession"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/transcriptstate"
	"github.com/gdamore/tcell/v2"
)

func TestChecklistVisualSnapshots(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, layout := range []string{"expanded", "shown", "focus"} {
		for _, icons := range []bool{true, false} {
			name := fmt.Sprintf("%s-icons-%t", layout, icons)
			t.Run(name, func(t *testing.T) {
				app := New(testDB(t), agent.NewRunner(nil), false)
				app.setAgentChecklist(true)
				app.resetTaskChecklist("fixture")
				start := time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)
				app.checklist.panel.now = func() time.Time { return start.Add(6 * time.Minute) }
				app.applyTaskChecklist("fixture", []transcriptstate.Step{
					{Title: "Swap vendor names in the table slide", Status: transcriptstate.Done},
					{Title: "Cut the DoorDash narration lines", Status: transcriptstate.Done},
					{Title: "Re-record three narration lines", Status: transcriptstate.Done},
					{Title: "Make the last two slides generic", Status: transcriptstate.Current, Started: start},
					{Title: "Rebuild the video", Status: transcriptstate.Pending},
					{Title: "Push the branch and media", Status: transcriptstate.Pending},
					{Title: "Report to the coordinator", Status: transcriptstate.Pending},
				})
				app.resetTaskBoard("fixture")
				app.applyTaskBoard(taskBoardSnapshot{taskID: "fixture", roleID: 1, eligible: true, items: []*db.HeraBoardItem{
					{ID: 4, Kind: "decision", Subject: "Make the two remaining competitor slides generic?"},
				}})
				app.taskBoard.enabled, app.taskBoard.icons = true, icons
				app.gitPanel.SetStatus(" M audio/final_mix.wav\n M slides/table.html\n A vo/s07c.wav", "", "")
				if layout == "shown" {
					app.toggleChecklistDone()
				}
				sim := drawSim(t)
				sim.SetSize(170, 46)
				if layout == "focus" {
					app.setAgentZen()
					app.agentPanels.SetRect(0, 1, 170, 44)
				} else {
					app.clearAgentZen()
					app.agentPanels.SetRect(28, 1, 142, 44)
				}
				app.agentPanels.Draw(sim)
				testutil.True(t, app.checklist.open)
				testutil.True(t, app.taskBoard.open)
				x, y, w, h := app.checklist.panel.GetRect()
				_, boardY, _, boardH := app.taskBoard.panel.GetRect()
				testutil.Equal(t, y+h, boardY)
				top := 1
				if layout == "focus" {
					testutil.Equal(t, y, top)
					testutil.Equal(t, w, 48)
				} else {
					_, gitY, _, gitH := app.gitPanel.GetRect()
					testutil.Equal(t, gitY, top)
					testutil.True(t, gitY+gitH <= y)
					// Equal halves: Git and Workspace above, checklist then board below.
					testutil.Equal(t, y, top+44/2)
					testutil.Equal(t, w, 60)
				}
				var snapshot, styles strings.Builder
				for sy := top; sy < boardY+boardH; sy++ {
					var row strings.Builder
					for sx := x; sx < x+w; sx++ {
						cell, style, _ := sim.Get(sx, sy)
						row.WriteString(cell)
						fg, bg, attr := style.Decompose()
						fmt.Fprintf(&styles, "%v,%v,%d;", fg, bg, attr)
					}
					snapshot.WriteString(strings.TrimRight(row.String(), " "))
					snapshot.WriteByte('\n')
				}
				fmt.Fprintf(&snapshot, "\nCell styles SHA-256 %x\n", sha256.Sum256([]byte(styles.String())))
				path := filepath.Join("testdata", "checklist-"+name+".golden")
				if os.Getenv("UPDATE_CHECKLIST_GOLDENS") == "1" {
					testutil.NoError(t, os.WriteFile(path, []byte(snapshot.String()), 0o644))
				}
				want, err := os.ReadFile(path)
				testutil.NoError(t, err)
				testutil.Equal(t, snapshot.String(), string(want))
			})
		}
	}
}

func TestSmoke_ClickChecklistAndFollowLivePlan(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	d := testDB(t)
	testutil.NoError(t, d.SetConfigValue("ui.agent_checklist", "true"))
	task := &model.Task{ID: "checklist", Name: "Checklist task", Status: model.StatusComplete, Backend: "claude", SessionID: "session", Worktree: t.TempDir()}
	testutil.NoError(t, d.Add(task))
	store := boardtest.TakkForTUI(t, d, nil)
	home = os.Getenv("HOME")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	_, err := store.PostHeraTaskBoardItem(task.ID, "decision", "Choose layout", "", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	path := filepath.Join(home, ".claude", "projects", claudesession.EncodeProjectDir(task.Worktree), task.SessionID+".jsonl")
	testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	testutil.NoError(t, os.WriteFile(path, nil, 0o600))
	app := New(d, &failedStartRunner{Runner: agent.NewRunner(nil)}, false)
	primeTakkBoard(t, app, d)
	screen, stop := wireApp(t, app)
	defer stop()
	app.tapp.QueueUpdateDraw(func() {
		screen.SetSize(170, 46)
		app.onTaskSelect(task, false)
	})
	app.onTick()
	readUI(t, app.tapp, func() {
		testutil.False(t, app.checklist.open)
		testutil.False(t, app.checklistCanAnimate())
	})
	write := func(plan string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		testutil.NoError(t, err)
		_, err = fmt.Fprintf(f, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"TodoWrite","input":{"todos":%s}}]}}`+"\n", plan)
		testutil.NoError(t, err)
		testutil.NoError(t, f.Close())
		app.onTick()
	}
	write(`[{"content":"Read notes","status":"completed"},{"content":"Build panel","status":"in_progress"}]`)
	var x, y int
	readUI(t, app.tapp, func() {
		testutil.True(t, app.checklist.open)
		testutil.True(t, app.checklistCanAnimate())
		x, y, _, _ = app.checklist.panel.GetRect()
	})
	if t.Failed() {
		return
	}
	testutil.NoError(t, screen.PostEvent(tcell.NewEventMouse(x+3, y+1, tcell.Button1, 0)))
	testutil.NoError(t, screen.PostEvent(tcell.NewEventMouse(x+3, y+1, tcell.ButtonNone, 0)))
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() { testutil.Equal(t, app.agentFocus, focusChecklist) })
	app.tapp.QueueEvent(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	waitForCond(t, app.tapp, "shown completed steps", func() bool { return app.checklist.panel.openDone })
	readUI(t, app.tapp, func() {
		testutil.Equal(t, app.agentFocus, focusChecklist)
		testutil.True(t, app.tapp.GetFocus() == app.agentPane)
		testutil.True(t, app.checklist.unfolded[task.ID])
	})
	app.tapp.QueueUpdateDraw(func() {
		app.resetTaskChecklist("another-task")
		testutil.False(t, app.checklist.panel.openDone)
		app.resetTaskChecklist(task.ID)
		testutil.True(t, app.checklist.panel.openDone)
	})
	app.onTick()
	app.tapp.QueueUpdateDraw(app.focusTaskChecklist)
	app.tapp.QueueEvent(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	waitForCond(t, app.tapp, "folded completed steps", func() bool { return !app.checklist.panel.openDone })
	testutil.NoError(t, d.SetConfigValue("ui.task_board", "false"))
	app.onTick()
	readUI(t, app.tapp, func() {
		testutil.False(t, app.checklistCanAnimate())
		testutil.Contains(t, screenText(screen, 170, 46), "▸ 2/2 Build panel")
		testutil.Equal(t, app.agentFocus, focusTerminal)
		x, y = findScreenText(screen, "▸ 2/2 Build panel")
	})
	screen.InjectMouse(x, y, tcell.Button1, 0)
	screen.InjectMouse(x, y, tcell.ButtonNone, 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() { testutil.True(t, app.tapp.GetFocus() == app.agentPane) })
	write(`[]`)
	readUI(t, app.tapp, func() {
		label, _ := app.checklistChip()
		testutil.Equal(t, label, "")
		testutil.False(t, app.checklist.open)
	})
}

func TestChecklistBlocker(t *testing.T) {
	deferred := time.Now()
	items := []*db.HeraBoardItem{
		{ID: 1, Kind: "decision", Resolved: true},
		{ID: 2, Kind: "decision", DeferredAt: &deferred},
		{ID: 3, Kind: "action"},
		{ID: 4, Kind: "action", Blocking: true, Read: true},
	}
	testutil.Equal(t, checklistBlocker(items), "Action #4")
	testutil.Equal(t, checklistBlocker(items[:3]), "")
	items[3].SentBack = &db.HeraBoardSentBack{Note: "no access"}
	testutil.Equal(t, checklistBlocker(items), "")
}
