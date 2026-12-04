package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/argus-foundry/argus/internal/browserruntime"
	"github.com/argus-foundry/argus/internal/db"
)

func runBrowserCommand(args []string) {
	if len(args) > 0 && args[0] == "inspect-owned" {
		runBrowserInspectCommand(args[1:])
		return
	}
	if len(args) == 1 && args[0] == "install" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := browserruntime.Install(ctx, db.DataDir(), os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	cmd, err := browserruntime.Command(db.DataDir(), os.Getenv(browserruntime.PolicyEnv), args, os.Environ())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	executable, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "managed browser helper is unavailable")
		os.Exit(1)
	}
	cmd.Env = append(cmd.Env, "ARGUS_BROWSER_HELPER="+executable)
	// Replace this shim so stdio EOF and termination reach the runtime directly.
	// Command resolves Node via LookPath, validates the policy and embedded entry
	// point, and passes user script paths as argv, never through a shell.
	if err := syscall.Exec(cmd.Path, cmd.Args, cmd.Env); err != nil { // #nosec G702 -- validated executable and argument vector, no shell interpretation
		fmt.Fprintln(os.Stderr, "managed browser runtime could not start")
		os.Exit(1)
	}
}
