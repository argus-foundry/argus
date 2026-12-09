package wizard

import (
	"context"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/argus-foundry/argus/internal/onboarding"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// Options configure Run. Screen is a test seam (a SimulationScreen); nil
// opens the real terminal.
type Options struct {
	Screen tcell.Screen
	// AfterDraw (test seam) is called on the UI goroutine after every draw, the
	// only race-free moment to read a SimulationScreen.
	AfterDraw func(tcell.Screen)
}

// Run shows the wizard full-screen and blocks until it completes, the user
// quits, or ctx is cancelled. The engine runs on its own goroutine and talks to
// the tview goroutine only through QueueUpdateDraw.
func Run(ctx context.Context, steps []onboarding.Step, d onboarding.Deps, opt Options) (onboarding.Result, error) {
	app := tview.NewApplication()
	if opt.Screen != nil {
		app.SetScreen(opt.Screen)
	}
	v := newView()
	app.SetRoot(v, true)
	if opt.AfterDraw != nil {
		app.SetAfterDrawFunc(opt.AfterDraw)
	}
	// The wizard has no text inputs (so no paste handling is needed) and one
	// global key table, so dispatch every key here. Returning nil also stops
	// tview's own Ctrl+C handling: quit is a declared binding instead.
	app.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		if name := keyName(ev); name != "" {
			v.handleKey(name)
		}
		return nil
	})

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopped := make(chan struct{})
	ui := &tviewUI{app: app, v: v, stopped: stopped}

	var (
		res    onboarding.Result
		runErr error
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		res, runErr = onboarding.Run(ctx, steps, ui, d)
		ui.queue(app.Stop) // gives up if app.Run already returned (Stop on a dead screen panics)
	}()

	appErr := app.Run()
	close(stopped)
	cancel() // unblock the engine if the app ended first
	<-done
	if appErr != nil && !res.Completed {
		uxlog.Log("[onboarding] screen error: %v", appErr)
		return res, appErr
	}
	return res, runErr
}

type tviewUI struct {
	app     *tview.Application
	v       *view
	stopped chan struct{} // closed once app.Run has returned
}

// queue runs f on the tview goroutine and redraws, returning once it ran. It
// gives up when the app has stopped: tview's QueueUpdate blocks forever on a
// dead application (a screen that failed to start would otherwise hang us).
func (u *tviewUI) queue(f func()) {
	fin := make(chan struct{})
	go func() {
		u.app.QueueUpdateDraw(f)
		close(fin)
	}()
	select {
	case <-fin:
	case <-u.stopped:
	}
}

func (u *tviewUI) Show(ctx context.Context, s onboarding.Screen) (onboarding.Action, error) {
	ch := make(chan onboarding.Action, 1)
	u.queue(func() {
		u.v.setScreen(s, func(a onboarding.Action) { ch <- a })
	})
	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (u *tviewUI) Busy(msg string) {
	u.queue(func() { u.v.setBusy(msg) })
}
