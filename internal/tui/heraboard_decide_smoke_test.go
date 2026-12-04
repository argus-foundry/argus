package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/gdamore/tcell/v2"
)

func TestSmoke_BoardNumberAnswersDecision(t *testing.T) {
	boardtest.Each(t, smokeBoardNumberAnswersDecision)
}

func smokeBoardNumberAnswersDecision(t *testing.T, backend string) {
	t.Setenv("HOME", t.TempDir())
	d := testDBWithConfig(t, "[board]\nbackend = \""+backend+"\"\n")
	store := board.SQLite(d)
	if backend == "takk" {
		store = boardtest.TakkForTUI(t, d, nil)
	}
	oid := seedHeraOrch(t, d, "number-keys")
	coord := seedHeraBoundRole(t, d, oid, "coord", db.HeraKindCoordinator, "tc")
	item, err := store.PostHeraBoardItem(coord.ID, "decision", "Next step", "Body", &db.HeraBoardStructure{
		Options: []db.HeraBoardOption{{ID: "wait", Label: "Wait"}, {ID: "send", Label: "Send the referral ask"}},
	})
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)
	sim, stop := wireApp(t, app)
	defer stop()
	if backend == "takk" {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go app.runTakkBoardFeed(ctx, d, nil)
	}
	sim.SetSize(180, 52)
	readUI(t, app.tapp, func() {
		app.switchTab(widget.TabHera)
		app.heraPage.Refresh()
		testutil.True(t, app.heraPage.SelectOrch(oid))
		app.heraPage.Machine().SetRegion(hera.FocusAgent)
	})
	waitForCond(t, app.tapp, "board ready to answer", func() bool {
		m := app.heraPage.Rail().Model()
		return m.OrchByID(oid).CoordRole().BoardUnread == 1
	})
	sim.InjectKey(tcell.KeyRune, '2', 0)
	wantNotice := fmt.Sprintf("Answered #%d: Send the referral ask", item.ID)
	waitForCond(t, app.tapp, "answer confirmation", func() bool {
		return strings.Contains(screenText(sim, 180, 52), wantNotice)
	})
	waitForCond(t, app.tapp, "answer published without a periodic tick", func() bool {
		m := app.heraPage.Rail().Model()
		return m.OrchByID(oid).CoordRole().BoardUnread == 0
	})
	items, err := store.ListHeraBoardItems(coord.ID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	testutil.Equal(t, items[0].ResolutionChoice, "send")
}

func TestSmoke_BoardDecideFYIAndEmpty(t *testing.T) {
	for _, hasFYI := range []bool{false, true} {
		name := "empty"
		if hasFYI {
			name = "fyi"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			d := testDB(t)
			o, err := d.CreateHeraOrchestrator("launch", "")
			testutil.NoError(t, err)
			c, err := d.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: o.ID, Name: "coord", Kind: db.HeraKindCoordinator})
			testutil.NoError(t, err)
			var focus int64
			if hasFYI {
				i, e := d.PostHeraBoardItem(c.ID, "fyi", "Notice", "Body")
				testutil.NoError(t, e)
				focus = i.ID
			}
			p := hera.NewHeraPage(d)
			p.Refresh()
			testutil.Equal(t, p.SelectOrch(o.ID), true)
			// Empty boards are explicitly opened with the same existing board toggle.
			p.Machine().SetRegion(hera.FocusAgent)
			app, _, _ := simApp(t)
			app.SetRoot(p, true).SetFocus(p)
			results := make(chan [2]int64, 1)
			p.OnBoardDecide = func(role, id int64) { results <- [2]int64{role, id} }
			stop := runApp(t, app)
			defer stop()
			if !hasFYI {
				app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'p', 0))
			}
			app.QueueEvent(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
			app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'o', 0))
			select {
			case got := <-results:
				testutil.DeepEqual(t, got, [2]int64{c.ID, focus})
			case <-time.After(uiTimeout):
				t.Fatal("browser launch callback missing")
			}
		})
	}
}
