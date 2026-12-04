package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/argus-foundry/argus/internal/browserproc"
	"github.com/argus-foundry/argus/internal/browserruntime"
)

func runBrowserInspectCommand(args []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	record, err := inspectBrowserCommand(ctx, args, os.Getenv(browserruntime.PolicyEnv), os.Getppid())
	if err != nil {
		fmt.Fprintf(os.Stderr, "managed browser identity unavailable; owned browser was not verified reason=%s\n", browserproc.InspectionFailureStage(err))
		os.Exit(1)
	}
	if record != nil {
		if json.NewEncoder(os.Stdout).Encode(record) != nil {
			os.Exit(1)
		}
	}
}

func inspectBrowserCommand(ctx context.Context, args []string, policyPath string, ownerPID int) (*browserproc.OwnershipRecord, error) {
	flags := flag.NewFlagSet("inspect-owned", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	job := flags.String("job-id", "", "")
	headed := flags.Bool("headed", false, "")
	empty := flags.Bool("check-empty", false, "")
	closeOwned := flags.Bool("close", false, "")
	if flags.Parse(args) != nil || flags.NArg() != 0 || *job == "" || len(*job) > 128 || filepath.Base(*job) != *job || *job == "." || *job == ".." || (*empty && *closeOwned) {
		return nil, browserproc.ErrOwnedInspection
	}
	p, err := browserruntime.ReadPolicy(policyPath)
	if err != nil {
		return nil, browserproc.ErrOwnedInspection
	}
	selected, err := browserruntime.Executable(p, *headed)
	if err != nil {
		return nil, browserproc.ErrOwnedInspection
	}
	full, err := browserruntime.Executable(p, true)
	if err != nil {
		return nil, browserproc.ErrOwnedInspection
	}
	shell, err := browserruntime.Executable(p, false)
	if err != nil {
		return nil, browserproc.ErrOwnedInspection
	}
	r := browserproc.InspectRequest{TaskID: p.TaskID, Generation: p.Generation, JobID: *job, OwnerPID: ownerPID, Executable: selected, Executables: []string{full, shell}, Worktree: p.Worktree, Headed: *headed, CheckEmpty: *empty}
	if *closeOwned {
		return nil, browserproc.CloseOwned(ctx, r, p.OwnershipDir)
	}
	record, err := browserproc.InspectOwned(ctx, r)
	if err != nil {
		return nil, err
	}
	if *empty {
		return nil, nil
	}
	return &record, nil
}
