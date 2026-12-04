package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/argus-foundry/argus/internal/daemon"
)

func runBoardCommand(args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] != "migrate" {
		return errors.New("usage: argus board migrate --db <copy> --takk-dir <dir> [--dry-run] [--allow-live-target]")
	}
	flags := flag.NewFlagSet("argus board migrate", flag.ContinueOnError)
	source := flags.String("db", "", "path to an offline copy of Argus data.sql")
	target := flags.String("takk-dir", "", "path to the local Takk data directory")
	dryRun := flags.Bool("dry-run", false, "print source counts without opening Takk or writing a marker")
	allowLive := flags.Bool("allow-live-target", false, "allow targeting the usual Takk directory while the daemon is stopped")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *source == "" || *target == "" || flags.NArg() != 0 {
		return errors.New("board migrate requires --db and --takk-dir")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	report, err := daemon.RehearseBoardMigration(ctx, *source, *target, *dryRun, *allowLive)
	if err != nil {
		return err
	}
	out := json.NewEncoder(stdout)
	out.SetIndent("", "  ")
	return out.Encode(report)
}

func exitBoardCommand(args []string) {
	if err := runBoardCommand(args, os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(os.Stderr, "board migration: %v\n", err)
		os.Exit(1)
	}
}
