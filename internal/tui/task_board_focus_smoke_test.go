package tui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/transcriptstate"
	"github.com/gdamore/tcell/v2"
)

// Every way focus can leave the task board must drop its focused border and
// footer, and its item keys must stop acting.
func TestSmoke_TaskBoardFocusLeaves(t *testing.T) {
	key := func(k tcell.Key, mod tcell.ModMask) func(*App, tcell.SimulationScreen) {
		return func(_ *App, s tcell.SimulationScreen) { s.InjectKey(k, 0, mod) }
	}
	click := func(rect func(*App) (int, int, int, int)) func(*App, tcell.SimulationScreen) {
		return func(app *App, s tcell.SimulationScreen) {
			var x, y int
			app.tapp.QueueUpdate(func() {
				rx, ry, rw, rh := rect(app)
				x, y = rx+rw/2, ry+rh/2
			})
			s.InjectMouse(x, y, tcell.Button1, 0)
			s.InjectMouse(x, y, tcell.ButtonNone, 0)
		}
	}
	clickList := click(func(a *App) (int, int, int, int) { return a.tasklist.GetRect() })
	clickPane := click(func(a *App) (int, int, int, int) { return a.agentPane.GetRect() })
	clickFiles := click(func(a *App) (int, int, int, int) { return a.filePanel.GetRect() })
	clickGit := click(func(a *App) (int, int, int, int) { return a.gitPanel.GetRect() })
	clickChecklist := click(func(a *App) (int, int, int, int) { return a.checklist.panel.GetRect() })

	tests := []struct {
		name      string
		rail      bool
		zoom      bool
		checklist bool
		leave     []func(*App, tcell.SimulationScreen)
		want      agentFocus
		wantMode  viewMode
	}{
		{name: "rail zoomed pane-left to tasks rail", rail: true, zoom: true, leave: []func(*App, tcell.SimulationScreen){key(tcell.KeyLeft, tcell.ModCtrl|tcell.ModAlt)}, want: focusTerminal, wantMode: modeTaskList},
		{name: "rail ctrl+q to tasks rail", rail: true, leave: []func(*App, tcell.SimulationScreen){key(tcell.KeyCtrlQ, tcell.ModCtrl)}, want: focusTerminal, wantMode: modeTaskList},
		{name: "rail click tasks rail", rail: true, leave: []func(*App, tcell.SimulationScreen){clickList}, want: focusTerminal, wantMode: modeTaskList},
		{name: "rail pane-left to files", rail: true, leave: []func(*App, tcell.SimulationScreen){key(tcell.KeyLeft, tcell.ModCtrl|tcell.ModAlt)}, want: focusFiles, wantMode: modeAgent},
		{name: "rail esc to terminal", rail: true, leave: []func(*App, tcell.SimulationScreen){key(tcell.KeyEscape, 0)}, want: focusTerminal, wantMode: modeAgent},
		{name: "rail click agent pane", rail: true, leave: []func(*App, tcell.SimulationScreen){clickPane}, want: focusTerminal, wantMode: modeAgent},
		{name: "rail click files", rail: true, leave: []func(*App, tcell.SimulationScreen){clickFiles}, want: focusFiles, wantMode: modeAgent},
		{name: "rail click git", rail: true, leave: []func(*App, tcell.SimulationScreen){clickGit}, want: focusTerminal, wantMode: modeAgent},
		{name: "rail pane-left to checklist", rail: true, checklist: true, leave: []func(*App, tcell.SimulationScreen){key(tcell.KeyLeft, tcell.ModCtrl|tcell.ModAlt)}, want: focusChecklist, wantMode: modeAgent},
		{name: "rail click checklist", rail: true, checklist: true, leave: []func(*App, tcell.SimulationScreen){clickChecklist}, want: focusChecklist, wantMode: modeAgent},
		{name: "rail next task", rail: true, leave: []func(*App, tcell.SimulationScreen){key(tcell.KeyDown, tcell.ModCtrl|tcell.ModAlt)}, want: focusTerminal, wantMode: modeAgent},
		{name: "classic next task", leave: []func(*App, tcell.SimulationScreen){key(tcell.KeyDown, tcell.ModCtrl|tcell.ModAlt)}, want: focusTerminal, wantMode: modeAgent},
		{name: "classic click git", leave: []func(*App, tcell.SimulationScreen){clickGit}, want: focusTerminal, wantMode: modeAgent},
		{name: "classic click agent pane", leave: []func(*App, tcell.SimulationScreen){clickPane}, want: focusTerminal, wantMode: modeAgent},
		{name: "classic click files", leave: []func(*App, tcell.SimulationScreen){clickFiles}, want: focusFiles, wantMode: modeAgent},
		{name: "classic pane-left to files", leave: []func(*App, tcell.SimulationScreen){key(tcell.KeyLeft, tcell.ModCtrl|tcell.ModAlt)}, want: focusFiles, wantMode: modeAgent},
		{name: "classic exit and re-enter", leave: []func(*App, tcell.SimulationScreen){
			key(tcell.KeyCtrlQ, tcell.ModCtrl), key(tcell.KeyEnter, 0),
		}, want: focusTerminal, wantMode: modeAgent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			d := testDB(t)
			testutil.NoError(t, d.SetConfigValue("ui.tasks_rail", strconv.FormatBool(tt.rail)))
			var tasks []*model.Task
			sessions := map[string]agent.SessionHandle{}
			for _, id := range []string{"solo-stuck", "solo-two"} {
				task := &model.Task{ID: id, Name: id, Project: "p", Status: model.StatusInProgress}
				testutil.NoError(t, d.Add(task))
				tasks = append(tasks, task)
				sessions[id] = &recordingWriteSession{fakeKickSession: &fakeKickSession{alive: true}}
			}
			store := boardtest.TakkForTUI(t, d, nil)
			var roles []int64
			for _, task := range tasks {
				item, err := store.PostHeraTaskBoardItem(task.ID, "fyi", "Heads up", "Body", db.HeraBoardMetadataPatch{})
				testutil.NoError(t, err)
				roles = append(roles, item.RoleID)
			}
			app := New(d, &bounceTestRunner{Runner: agent.NewRunner(nil), sessions: sessions}, false)
			primeTakkBoard(t, app, d)
			screen, stop := wireApp(t, app)
			defer stop()
			frame := func() string {
				w, h := screen.Size()
				return screenText(screen, w, h)
			}
			borderStyle := func() tcell.Style {
				x, y, _, _ := app.taskBoard.panel.GetRect()
				_, style, _ := screen.Get(x, y)
				return style
			}
			app.tapp.QueueUpdateDraw(func() {
				screen.SetSize(170, 46)
				app.tasklist.SelectByID(tasks[0].ID)
				app.onTaskSelect(tasks[0], false)
				if tt.zoom {
					app.setAgentZen()
				} else {
					app.clearAgentZen()
				}
				if tt.checklist {
					app.checklist.enabled.Store(true)
					app.checklist.panel.steps = []transcriptstate.Step{{Title: "Build panel"}}
				}
			})
			waitForCond(t, app.tapp, "board drawn unfocused", func() bool {
				return app.taskBoard.open && strings.Contains(frame(), "⌘→ focus board") && app.checklist.open == tt.checklist
			})
			var unfocused tcell.Style
			readUI(t, app.tapp, func() { unfocused = borderStyle() })

			app.tapp.QueueUpdateDraw(app.focusTaskBoard)
			waitForCond(t, app.tapp, "board focused", func() bool {
				return strings.Contains(frame(), "esc terminal") && borderStyle() != unfocused
			})

			for _, step := range tt.leave {
				step(app, screen)
				syncUI(t, app.tapp)
			}
			app.tapp.QueueUpdateDraw(func() {})
			syncUI(t, app.tapp)
			readUI(t, app.tapp, func() {
				testutil.Equal(t, app.agentFocus, tt.want)
				testutil.Equal(t, app.mode, tt.wantMode)
				testutil.False(t, app.taskBoard.panel.Focused)
				testutil.Equal(t, borderStyle(), unfocused)
				text := frame()
				testutil.Contains(t, text, "⌘→ focus board")
				testutil.False(t, strings.Contains(text, "esc terminal"))
				testutil.Equal(t, app.checklist.panel.focused, tt.want == focusChecklist)
			})

			screen.InjectKey(tcell.KeyRune, 'x', 0)
			syncUI(t, app.tapp)
			for _, role := range roles {
				items, err := store.ListHeraBoardItems(role, false)
				testutil.NoError(t, err)
				testutil.Equal(t, len(items), 1)
			}
		})
	}
}
