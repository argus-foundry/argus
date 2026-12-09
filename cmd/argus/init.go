package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"sync"

	"golang.org/x/term"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/onboarding"
	"github.com/argus-foundry/argus/internal/prereq"
	"github.com/argus-foundry/argus/internal/tui/wizard"
	"github.com/argus-foundry/argus/internal/uxlog"
)

const initUsage = "usage: argus init [--check]"

// initOpts are the flags `argus init` accepts.
type initOpts struct {
	check bool
}

func parseInitFlags(args []string) (initOpts, error) {
	var o initOpts
	for _, a := range args {
		switch a {
		case "--check":
			o.check = true
		default:
			return o, fmt.Errorf("unknown init flag %q (%s)", a, initUsage)
		}
	}
	return o, nil
}

// runInitCommand implements `argus init`: the setup wizard. With --check it
// only prints the prerequisite checks and exits 1 on a required failure, so it
// is usable in scripts. Otherwise it opens the full-screen wizard.
func runInitCommand(args []string) int {
	opts, err := parseInitFlags(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	// config loading logs an INFO line through slog to stderr; init prints only
	// its own output (and the full-screen wizard must never see stray writes).
	routePackageLogs(io.Discard)
	cfg := gatherAccountsConfig()
	probes, sel := realPrereqProbes(), prereqSelection(cfg)

	if opts.check {
		return initCheck(os.Stdout, os.Stderr, probes, sel)
	}

	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) { //nolint:gosec // fds are small ints
		fmt.Fprintln(os.Stderr, "argus init needs an interactive terminal. For scripts, run `argus init --check`.")
		return 2
	}
	// Best effort and silent: on a fresh machine ~/.argus does not exist yet,
	// and init must not create it just to log.
	_ = uxlog.Init(uxlog.Path(db.DataDir()))
	routePackageLogs(uxlog.Writer())
	defer uxlog.Close()
	uxlog.Log("=== argus init starting ===")

	store := &lazyStore{}
	defer store.Close()
	return runWizard(os.Stdout, os.Stderr, onboarding.Deps{
		Check: func(ctx context.Context) []prereq.Result { return runPrereqChecks(ctx, probes, sel) },
		Store: store,
	})
}

// routePackageLogs sends slog and stdlib log output to w instead of the terminal.
func routePackageLogs(w io.Writer) {
	slog.SetDefault(slog.New(slog.NewTextHandler(w, nil)))
	log.SetOutput(w)
}

// initCheck is `argus init --check`: print the checks, exit 1 on a required
// failure (so it is usable in scripts), 2 if the checks could not be printed.
func initCheck(stdout, stderr io.Writer, p prereq.Probes, sel prereq.Selection) int {
	failed, err := runPrereqs(context.Background(), stdout, p, sel, false)
	switch {
	case err != nil:
		_, _ = fmt.Fprintln(stderr, "init:", err)
		return 2
	case failed:
		return 1
	}
	return 0
}

// runWizard runs the full-screen wizard and reports how it ended.
func runWizard(stdout, stderr io.Writer, d onboarding.Deps) int {
	res, err := wizard.Run(context.Background(), onboarding.Steps(), d, wizard.Options{})
	switch {
	case err != nil && !errors.Is(err, context.Canceled):
		_, _ = fmt.Fprintln(stderr, "init:", err)
		return 1
	case res.Completed:
		_, _ = fmt.Fprintln(stdout, "Setup complete. Next: run `argus`.")
	default:
		_, _ = fmt.Fprintln(stdout, "Setup not finished. Run `argus init` again to pick up where you left off.")
	}
	return 0
}

// lazyStore opens the database only when the wizard first writes, so quitting
// early leaves ~/.argus exactly as it was.
type lazyStore struct {
	mu sync.Mutex
	db *db.DB
}

func (s *lazyStore) SetConfigValue(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		d, err := db.Open(db.DefaultPath())
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		s.db = d
	}
	return s.db.SetConfigValue(key, value)
}

func (s *lazyStore) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		_ = s.db.Close()
	}
}
