package modal

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestCopyChoiceModal_Decisions(t *testing.T) {
	noFocus := func(tview.Primitive) {}

	t.Run("enter selects name (default cursor)", func(t *testing.T) {
		m := NewCopyChoiceModal("Copy", true, false)
		m.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), noFocus)
		testutil.Equal(t, m.Selected(), CopyName)
		testutil.Equal(t, m.Canceled(), false)
	})

	t.Run("down then enter selects prompt", func(t *testing.T) {
		m := NewCopyChoiceModal("Copy", true, false)
		m.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), noFocus)
		m.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), noFocus)
		testutil.Equal(t, m.Selected(), CopyPrompt)
	})

	t.Run("j/k navigate", func(t *testing.T) {
		m := NewCopyChoiceModal("Copy", true, false)
		m.InputHandler()(tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModNone), noFocus)
		m.InputHandler()(tcell.NewEventKey(tcell.KeyRune, 'k', tcell.ModNone), noFocus)
		m.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), noFocus)
		testutil.Equal(t, m.Selected(), CopyName)
	})

	t.Run("cursor clamps at bounds", func(t *testing.T) {
		m := NewCopyChoiceModal("Copy", true, false)
		// Extra down moves on a 3-item list land (and stay) on the last item.
		for range 5 {
			m.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), noFocus)
		}
		m.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), noFocus)
		testutil.Equal(t, m.Selected(), CopyID)
	})

	t.Run("last row selects id", func(t *testing.T) {
		m := NewCopyChoiceModal("Copy", true, false)
		for range 3 {
			m.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), noFocus)
		}
		m.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), noFocus)
		testutil.Equal(t, m.Selected(), CopyID)
	})
	t.Run("esc cancels", func(t *testing.T) {
		m := NewCopyChoiceModal("Copy", true, false)
		m.InputHandler()(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone), noFocus)
		testutil.Equal(t, m.Canceled(), true)
		testutil.Equal(t, m.Selected(), CopyNone)
	})

	t.Run("ctrl+q cancels", func(t *testing.T) {
		m := NewCopyChoiceModal("Copy", true, false)
		m.InputHandler()(tcell.NewEventKey(tcell.KeyCtrlQ, 0, tcell.ModNone), noFocus)
		testutil.Equal(t, m.Canceled(), true)
	})
}

func TestCopyChoiceModal_PromptUnavailable(t *testing.T) {
	noFocus := func(tview.Primitive) {}
	m := NewCopyChoiceModal("Copy", false, false)

	// Only Name and ID are offered; one down lands on ID, never a prompt.
	m.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), noFocus)
	m.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), noFocus)
	testutil.Equal(t, m.Selected(), CopyID)
}

func TestCopyChoiceModal_DrawNoPanic(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	testutil.NoError(t, sim.Init())
	defer sim.Fini()
	const w, h = 80, 24
	sim.SetSize(w, h)

	m := NewCopyChoiceModal("Copy to clipboard", true, true)
	m.SetRect(0, 0, w, h)
	m.Draw(sim)
	sim.Show()

	rows := strings.Join(screenText(sim, w, h), "\n")
	for _, label := range []string{"❯ Name", "Prompt", "ID", "Directory"} {
		testutil.Contains(t, rows, label)
	}
}

func TestCopyChoiceModal_DrawKeepsDirectoryVisible(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	testutil.NoError(t, sim.Init())
	defer sim.Fini()
	const w, h = 50, 9 // Only three of the four choices fit.
	sim.SetSize(w, h)

	m := NewCopyChoiceModal("Copy to clipboard", true, true)
	m.SetRect(0, 0, w, h)
	for range 3 {
		m.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, 0), func(tview.Primitive) {})
	}
	m.Draw(sim)
	sim.Show()

	testutil.Contains(t, strings.Join(screenText(sim, w, h), "\n"), "❯ Directory")
}

func TestCopyChoiceModal_DrawTinyTerminal(t *testing.T) {
	for _, h := range []int{1, 2, 3, 4, 5, 6, 7, 8} {
		sim := tcell.NewSimulationScreen("UTF-8")
		testutil.NoError(t, sim.Init())
		const w = 40
		sim.SetSize(w, h)
		m := NewCopyChoiceModal("Copy to clipboard", true, true)
		m.SetRect(0, 0, w, h)
		m.Draw(sim) // must not panic at any small height
		sim.Fini()
	}
}
