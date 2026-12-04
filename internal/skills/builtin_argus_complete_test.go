package skills

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestArgusComplete_InvocationModes(t *testing.T) {
	body, err := builtinFS.ReadFile("builtin/argus-complete/SKILL.md")
	testutil.NoError(t, err)
	modes, gated, found := strings.Cut(string(body), "## Wait for merge\n")
	testutil.True(t, found)
	testutil.Contains(t, modes, "/skill:argus-complete after merged")
	testutil.Contains(t, modes, "without looking up a PR")
	testutil.Contains(t, gated, "only if the command succeeds and prints `MERGED`")
	testutil.Contains(t, modes, "Run `pwd` from the task workspace and save the absolute path as `cwd`")
	testutil.Contains(t, gated, `gh pr list --repo "$REPO" --state all --head "$BRANCH"`)
	testutil.Contains(t, gated, "Accept exactly one result, only if it is not cross-repository and its head commit matches")
	testutil.Contains(t, gated, "suggest providing its exact URL, and leave the task unchanged")
	testutil.Contains(t, gated, "On any other result, timeout, or cancellation, leave the task unchanged")
	testutil.Contains(t, gated, "Call `mcp__argus__task_complete` with the saved `cwd` only; do not pass `id`.")
	testutil.False(t, strings.Contains(string(body), "!`pwd`"))
}

func TestArgusComplete_PRWait(t *testing.T) {
	body, err := builtinFS.ReadFile("builtin/argus-complete/SKILL.md")
	testutil.NoError(t, err)
	_, rest, found := strings.Cut(string(body), "```bash\n")
	testutil.True(t, found)
	script, _, found := strings.Cut(rest, "\n```")
	testutil.True(t, found)

	// Execute the actual documented loop. Replace network calls and let fake
	// sleep advance Bash's clock so even the full deadline elapses instantly.
	const prURL = "https://github.com/acme/widget/pull/42"
	const fake = `
first=$2
next=$3
trap 'SECONDS=1800' USR1
gh() {
  [[ "$#" == 7 && "$1 $2" == 'pr view' && "$3" == 'https://github.com/acme/widget/pull/42' && "$4 $5 $6 $7" == '--json state --jq .state' ]] || return 2
  IFS= read -r n < calls || return 2
  printf '%s\n' "$((n + 1))" > calls
  result=$next
  if [[ $n == 0 ]]; then result=$first; fi
  if [[ $result == ERROR ]]; then
    # A failing command must not authorize completion even if it prints MERGED.
    printf 'MERGED\n'
    return 1
  fi
  if [[ $result == LATE_MERGE ]]; then
    # Bash handles the trap in the parent shell after the in-flight lookup.
    kill -USR1 "$$" || return 2
    result=MERGED
  fi
  printf '%s\n' "$result"
}
sleep() {
  [[ "$*" == 30 ]] || return 2
  SECONDS=$((SECONDS + 30))
}
`
	for _, tc := range []struct {
		name, first, next, output, calls string
		merged                           bool
	}{
		{"already merged", "MERGED", "", "MERGED\n", "1\n", true},
		{"merges while waiting", "OPEN", "MERGED", "MERGED\n", "2\n", true},
		{"closes unmerged", "OPEN", "CLOSED", "PR closed without merging.\n", "2\n", false},
		{"lookup fails", "OPEN", "ERROR", "Could not read PR state.\n", "2\n", false},
		{"unexpected state", "UNKNOWN", "", "Unexpected PR state.\n", "1\n", false},
		{"deadline", "OPEN", "OPEN", "PR still not confirmed merged within the wait window.\n", "60\n", false},
		{"merged response arrives at deadline", "OPEN", "LATE_MERGE", "PR still not confirmed merged within the wait window.\n", "2\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			calls := filepath.Join(dir, "calls")
			testutil.NoError(t, os.WriteFile(calls, []byte("0\n"), 0600))
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "/bin/bash", "-c", fake+script, "pr-wait", prURL, tc.first, tc.next)
			cmd.Dir = dir
			cmd.Env = []string{"HOME=" + dir, "PATH=" + dir}
			out, runErr := cmd.CombinedOutput()
			testutil.Equal(t, runErr == nil, tc.merged)
			testutil.Equal(t, string(out), tc.output)
			count, err := os.ReadFile(calls)
			testutil.NoError(t, err)
			testutil.Equal(t, string(count), tc.calls)
		})
	}
}
