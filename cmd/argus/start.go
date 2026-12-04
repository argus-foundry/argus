package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/argus-foundry/argus/internal/daemon"
	dclient "github.com/argus-foundry/argus/internal/daemon/client"
)

func startCommand(args []string, out, errOut io.Writer) int {
	var req daemon.LaunchTaskReq
	flags := flag.NewFlagSet("argus start", flag.ContinueOnError)
	// Print help to stdout and diagnostics to stderr ourselves.
	flags.SetOutput(io.Discard)
	const usage = "Usage: argus start [-p|--project <project>] '<prompt>'"
	project := func(value string) error {
		if strings.TrimSpace(value) == "" {
			return errors.New("project name must not be blank")
		}
		req.Project = value
		return nil
	}
	flags.Func("p", "configured project name", project)
	flags.Func("project", "configured project name", project)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = fmt.Fprintln(out, usage)
			return 0
		}
		_, _ = fmt.Fprintf(errOut, "argus start: %v\n%s\n", err, usage)
		return 2
	}
	if flags.NArg() != 1 || strings.TrimSpace(flags.Arg(0)) == "" {
		_, _ = fmt.Fprintf(errOut, "argus start: expected one non-blank prompt argument\n%s\n", usage)
		return 2
	}
	req.Prompt = flags.Arg(0)
	if req.Project == "" {
		cwd, err := os.Getwd()
		if err != nil {
			_, _ = fmt.Fprintf(errOut, "argus start: cannot read current directory; use -p <project>: %v\n", err)
			return 1
		}
		req.Cwd = cwd
	}

	c, err := dclient.Connect(daemon.DefaultSocketPath())
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "argus start: %v; start the local daemon with argus daemon start\n", err)
		return 1
	}
	defer c.Close() //nolint:errcheck // command owns only the RPC connection, not the launched session
	resp, err := c.LaunchTask(req)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "argus start: %v\n", err)
		return 1
	}
	// The task has already launched; a closed stdout must not imply it failed.
	_, _ = fmt.Fprintf(out, "Started task %s in project %q\n", resp.ID, resp.Project)
	return 0
}
