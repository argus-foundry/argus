package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/claudeenv"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/prereq"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// doctorOpts are the flags `argus doctor` accepts.
type doctorOpts struct {
	prereqsOnly bool
	json        bool
}

// parseDoctorFlags reads `argus doctor [--prereqs] [--json]`. --json implies
// --prereqs because only that section has a machine-readable form.
func parseDoctorFlags(args []string) (doctorOpts, error) {
	var o doctorOpts
	for _, a := range args {
		switch a {
		case "--prereqs":
			o.prereqsOnly = true
		case "--json":
			o.json = true
			o.prereqsOnly = true
		default:
			return o, fmt.Errorf("unknown doctor flag %q (usage: argus doctor [--prereqs] [--json])", a)
		}
	}
	return o, nil
}

// realPrereqProbes wires the engine to the real machine. Child CLIs run with
// the parent-session markers stripped, as at spawn, so a probe launched from
// inside a Claude session reports the user's own login.
func realPrereqProbes() prereq.Probes {
	return prereq.Probes{
		GOOS:     runtime.GOOS,
		LookPath: exec.LookPath,
		Run:      runProbeCmd,
		DaemonReachable: func(ctx context.Context) error {
			var d net.Dialer
			conn, err := d.DialContext(ctx, "unix", daemon.DefaultSocketPath())
			if err != nil {
				return err
			}
			return conn.Close()
		},
	}
}

func runProbeCmd(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = scrubbedEnv(os.Environ())
	cmd.Stdin = nil
	out, err := cmd.Output()
	return string(out), err
}

func scrubbedEnv(environ []string) []string {
	return slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return claudeenv.IsParentSessionMarker(name)
	})
}

// prereqSelection describes every configured backend, in name order. The
// default backend is required; the rest are optional (missing = warn).
func prereqSelection(cfg config.Config) prereq.Selection {
	names := make([]string, 0, len(cfg.Backends))
	for n := range cfg.Backends {
		names = append(names, n)
	}
	slices.Sort(names)
	var sel prereq.Selection
	for _, n := range names {
		b := agent.PrereqBackend(n, cfg.Backends[n].Command)
		b.Optional = n != cfg.Defaults.Backend
		sel.Backends = append(sel.Backends, b)
	}
	return sel
}

// runPrereqs evaluates the catalog and writes it (text or JSON) to w,
// returning whether any check failed.
func runPrereqs(ctx context.Context, w io.Writer, p prereq.Probes, sel prereq.Selection, asJSON bool) (failed bool, err error) {
	rs := runPrereqChecks(ctx, p, sel)
	if asJSON {
		b, jerr := prereq.JSON(rs)
		if jerr != nil {
			return false, jerr
		}
		_, err = fmt.Fprintln(w, string(b))
		return prereq.HasFail(rs), err
	}
	_, err = fmt.Fprint(w, prereq.Render(rs))
	return prereq.HasFail(rs), err
}

// runPrereqChecks evaluates the catalog and logs each outcome. Shared by
// `argus doctor` and the `argus init` wizard.
func runPrereqChecks(ctx context.Context, p prereq.Probes, sel prereq.Selection) []prereq.Result {
	rs := prereq.Run(ctx, p, sel)
	for _, r := range rs {
		uxlog.Log("[prereq] check %s %s", r.ID, r.Status)
	}
	return rs
}
