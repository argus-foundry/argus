package agent

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"

	"github.com/argus-foundry/argus/internal/prereq"
)

// PrereqHints is a family's contribution to `argus doctor` prerequisite checks.
// Zero value (custom and unprobed families) means: generic install message and
// a sign-in state that can't be checked.
type PrereqHints struct {
	InstallFix string
	LoginFix   string
	// Auth uses the CLI's own status command; it must never read credential
	// files. Nil reports "unknown", which never fails the run.
	Auth prereq.AuthProbe
}

// claudeAuthProbe reads `claude auth status` (JSON, may exit non-zero when
// signed out, so the output is parsed regardless of the exit error).
func claudeAuthProbe(ctx context.Context, run prereq.RunFunc) prereq.AuthResult {
	out, _ := run(ctx, "claude", "auth", "status")
	var a struct {
		LoggedIn bool   `json:"loggedIn"`
		Email    string `json:"email"`
	}
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		return prereq.AuthResult{State: prereq.AuthUnknown, Detail: "claude auth status gave no JSON"}
	}
	if !a.LoggedIn {
		return prereq.AuthResult{State: prereq.AuthSignedOut}
	}
	return prereq.AuthResult{State: prereq.AuthSignedIn, Detail: a.Email}
}

// codexAuthProbe uses the exit code of `codex login status` only.
func codexAuthProbe(ctx context.Context, run prereq.RunFunc) prereq.AuthResult {
	if _, err := run(ctx, "codex", "login", "status"); err != nil {
		if ctx.Err() != nil {
			return prereq.AuthResult{State: prereq.AuthUnknown, Detail: "codex login status timed out"}
		}
		return prereq.AuthResult{State: prereq.AuthSignedOut}
	}
	return prereq.AuthResult{State: prereq.AuthSignedIn}
}

var opencodeCredsRE = regexp.MustCompile(`(\d+) credentials?`)

// opencodeAuthProbe reads the credential count `opencode auth list` prints;
// unrecognized output is unknown rather than a guess.
func opencodeAuthProbe(ctx context.Context, run prereq.RunFunc) prereq.AuthResult {
	out, err := run(ctx, "opencode", "auth", "list")
	if err != nil {
		return prereq.AuthResult{State: prereq.AuthUnknown, Detail: "opencode auth list failed"}
	}
	m := opencodeCredsRE.FindStringSubmatch(out)
	if m == nil {
		return prereq.AuthResult{State: prereq.AuthUnknown, Detail: "unrecognized opencode auth list output"}
	}
	if n, _ := strconv.Atoi(m[1]); n == 0 {
		return prereq.AuthResult{State: prereq.AuthSignedOut}
	}
	return prereq.AuthResult{State: prereq.AuthSignedIn}
}

// PrereqBackend converts a configured backend command into the prerequisite
// engine's description. Custom commands check only the command's first word.
func PrereqBackend(name, command string) prereq.Backend {
	f := FamilyOf(command)
	bins := f.Binaries
	label := f.Label
	if f.IsCustom() {
		bins = nil
		if bin := backendFirstWord(command); bin != "" {
			bins = []string{bin}
		}
		label = name
	}
	return prereq.Backend{
		Name: name, Label: label, Binaries: bins,
		InstallFix: f.Prereq.InstallFix, LoginFix: f.Prereq.LoginFix, Auth: f.Prereq.Auth,
	}
}

func backendFirstWord(command string) string {
	for i, c := range command {
		if c == ' ' || c == '\t' {
			return command[:i]
		}
	}
	return command
}
