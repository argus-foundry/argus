package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// sanitizeBranchName replaces the most common invalid git branch name characters.
// Covers spaces, control chars, the characters forbidden by git-check-ref-format
// (~ ^ : ? * [ ] { } \) plus leading/trailing dots, consecutive dots, @{, AND
// shell-hostile characters that git itself accepts but make the worktree path
// painful to navigate from a terminal: straight + smart quotes, backticks,
// parens, $, |, &, ;, <, >, !, #. These pass git-check-ref-format but break
// `cd`, glob matching, and tool autocompletion in zsh/bash.
//
// `/` is also stripped. git allows slashes in branch names, but the same safe
// name is also used as the worktree directory under wtRoot/<project>/<task>.
// A slash there creates extra path depth (e.g. wtRoot/proj/Rebase-https-/github),
// which the orphan sweeper — fixed at two levels deep — misclassifies the
// parent dir as an orphan and `os.RemoveAll`s it, taking the live worktree
// underneath with it.
var invalidBranchChars = regexp.MustCompile(
	"[[:cntrl:] /~^:?*\\[\\]{}\\\\.`$|&;<>()!#'\"‘’“”]+",
)

// multiDash collapses runs of `-` left over after the invalid-char strip.
// Example: smart quote between two existing dashes ("foo-“-bar" → "foo---bar")
// would otherwise survive because the regex above does not include `-` in its
// character class (intentionally — `-` is the separator we replace with).
var multiDash = regexp.MustCompile(`-+`)

// maxBranchNameLen caps the length of sanitized branch/task names.
const maxBranchNameLen = 30

// SafeName sanitizes an arbitrary user-supplied task name into the same
// branch/worktree-safe slug that auto-derived names pass through inside
// CreateWorktree (sanitizeBranchName). Exported for the new-task form's optional
// name field, which sanitizes a user-typed name before it becomes a task / role
// / orchestrator name.
func SafeName(name string) string { return sanitizeBranchName(name) }

func sanitizeBranchName(name string) string {
	// invalidBranchChars covers ., {, }, /, and others, so the regex+multiDash
	// pass alone subsumes the historical string-level guards (Trim ".", Trim
	// "/", ReplaceAll "..", ReplaceAll "//", ReplaceAll "@{") that this
	// function previously ran. Worked example:
	//   "ref@{0}"   → "ref@-0-" → multiDash → "ref@-0-" → trim → "ref@-0"
	//   "name..x"   → "name--x" → multiDash → "name-x"
	//   "a/b/c"     → "a-b-c"   → multiDash → "a-b-c"
	// Only `@` survives the regex (intentional: it's git-legal), so trailing
	// hyphen trim is the only post-regex pass needed.
	s := invalidBranchChars.ReplaceAllString(name, "-")
	s = multiDash.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "task" // fallback when name is entirely invalid characters
	}
	// Cap length, breaking at a hyphen boundary when possible.
	if len(s) > maxBranchNameLen {
		s = s[:maxBranchNameLen]
		if i := strings.LastIndex(s, "-"); i > 5 {
			s = s[:i]
		}
		s = strings.TrimRight(s, "-.")
	}
	return s
}

// resolveStartPoint checks whether ref is a valid git ref in the given repo.
// If not, it tries origin/<ref> and upstream/<ref> as fallbacks.
// Returns the first valid ref found, or the original ref if none resolve.
func resolveStartPoint(repoDir, ref string) string {
	// HEAD is always valid.
	if ref == "HEAD" {
		return ref
	}
	// Check if the ref exists locally (local branch, tag, etc.).
	if isValidRef(repoDir, ref) {
		return ref
	}
	// Try remote-tracking branches.
	for _, remote := range []string{"upstream", "origin"} {
		candidate := remote + "/" + ref
		if isValidRef(repoDir, candidate) {
			return candidate
		}
	}
	return ref
}

func isValidRef(repoDir, ref string) bool {
	cmd := exec.Command("git", "rev-parse", "--verify", "--quiet", ref)
	cmd.Dir = repoDir
	return cmd.Run() == nil
}

// BranchExistsInProject checks a derived base using worktree start-point
// resolution, refreshing remote refs best-effort before deciding it is absent.
// Explicit user-supplied bases must still go through CreateWorktree unchanged.
func BranchExistsInProject(projectPath, branch string) bool {
	if projectPath == "" || branch == "" {
		return false
	}
	fetchWorktreeRefs(projectPath, branch)
	return isValidRef(projectPath, resolveStartPoint(projectPath, branch)+"^{commit}")
}

func fetchWorktreeRefs(projectPath, branch string) {
	if branch == "HEAD" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "fetch", "--all")
	cmd.Dir = projectPath
	if out, err := cmd.CombinedOutput(); err != nil {
		uxlog.Log("[worktree] git fetch --all failed (continuing): %v: %s", err, strings.TrimSpace(string(out)))
	}
}

// isHeadUnborn reports whether repoDir's currently checked-out branch has
// zero commits (e.g. a freshly `git init`'d repo before its first commit).
// On an unborn branch, HEAD does not resolve to a commit, so it cannot be
// used as a `git worktree add` start point. This says nothing about other
// branches in the same repo, which may well have commits of their own
// (e.g. a sibling task's `argus/<task>` branch) — checking this is only
// meaningful when the caller is about to rely on HEAD specifically.
func isHeadUnborn(repoDir string) bool {
	return !isValidRef(repoDir, "HEAD")
}

// WorktreeDir returns the deterministic worktree path for a task:
// ~/.argus/worktrees/<projectName>/<taskName>
func WorktreeDir(projectName, taskName string) string {
	return filepath.Join(db.DataDir(), "worktrees", projectName, taskName)
}

// CreateWorktree creates a git worktree at the deterministic path with branch
// argus/<taskName>. If the path conflicts with an existing worktree for a
// different task, or the branch name is already a parent of other branches
// (a Hera orchestrator's "argus/<taskName>/..."), appends -1, -2, etc. until
// a free slot is found. Returns
// the worktree path, the final task name (which may have a suffix), and the
// branch name (e.g. "argus/fix-bug").
//
// branchNamespace, when non-empty, namespaces the branch as
// "argus/<namespace>/<candidate>" instead of "argus/<candidate>"
// (add-branch-namespacing; used for hera-managed worker branches). It is
// sanitized independently from the task name via sanitizeBranchName, so a
// namespace containing a "/" or other invalid character can't be mistaken
// for the deliberate separator between the two segments. A leaf branch
// (e.g. "argus/foo") and a namespaced branch requiring the same prefix as a
// directory (e.g. "argus/foo/bar") cannot coexist as git refs. Creating the
// leaf is handled here by suffixing; a leaf blocking the namespace itself is
// resolved by the caller (resolveOrchestratorBranchNamespace), otherwise it
// surfaces as an ordinary git error.
func CreateWorktree(projectPath, projectName, taskName, baseBranch, branchNamespace string) (wtPath, finalName, branchName string, err error) {
	if baseBranch == "" {
		baseBranch = "HEAD"
	}

	// When no explicit base branch was requested (baseBranch defaulted to
	// "HEAD" above) and HEAD itself is unborn — a freshly `git init`'d repo
	// before its first commit — there is no start point to branch from.
	// Detect this up front and create an orphan branch instead (see below).
	// Scoped to the "HEAD" default specifically: an explicit base branch
	// (e.g. a sibling task's already-committed branch, used for git-stacking
	// a brand-new project) is still resolved and honored normally even
	// while the project's own checkout remains unborn.
	emptyRepo := baseBranch == "HEAD" && isHeadUnborn(projectPath)
	if emptyRepo {
		uxlog.Log("[worktree] project has no commits yet (unborn HEAD); creating orphan branch")
	}

	// Fetch all remotes so remote-tracking branches are up to date before
	// we resolve the start point or create the worktree. Skip for HEAD
	// (pure-local, no remote needed) — note emptyRepo implies baseBranch ==
	// "HEAD", so this condition already covers that case too. Timeout
	// prevents blocking the TUI on slow or unreachable networks. NOTE:
	// --prune is intentionally omitted — on macOS case-insensitive
	// filesystems, it deletes origin/HEAD (confusing the symbolic ref with
	// branch "head"), which causes origin/master to be lost on alternating
	// fetches.
	fetchWorktreeRefs(projectPath, baseBranch)

	// Resolve baseBranch to a valid ref. If the local branch doesn't exist,
	// try remote-tracking branches (origin/<branch>, upstream/<branch>).
	// Skipped when emptyRepo: baseBranch is "HEAD" and already confirmed
	// unresolvable, and the orphan path below ignores it entirely.
	if !emptyRepo {
		baseBranch = resolveStartPoint(projectPath, baseBranch)
	}

	// Prune stale worktree references. If a previous worktree directory was
	// deleted without `git worktree remove`, git still locks the branch to
	// the stale entry, causing `git worktree add` to fail.
	pruneCmd := exec.Command("git", "worktree", "prune")
	pruneCmd.Dir = projectPath
	_ = pruneCmd.Run() // best-effort; ignore errors

	// Sanitize the task name for use in branch names and directory paths.
	safeName := sanitizeBranchName(taskName)
	uxlog.Log("[worktree] CreateWorktree: project=%q task=%q safe=%q base=%q", projectName, taskName, safeName, baseBranch)

	// Try the base name first, then -1, -2, ... up to 99.
	candidate := safeName
	for i := 0; i <= 99; i++ {
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d", safeName, i)
		}
		wtDir := WorktreeDir(projectName, candidate)

		// If worktree already exists at this path, skip to next suffix.
		if _, statErr := os.Stat(wtDir); statErr == nil {
			continue
		}

		branch := "argus/" + candidate
		if branchNamespace != "" {
			branch = "argus/" + sanitizeBranchName(branchNamespace) + "/" + candidate
		}
		if branchIsNamespace(projectPath, branch) {
			uxlog.Log("[worktree] branch %q is already a parent of other branches; trying next suffix", branch)
			continue
		}

		// Ensure parent directory exists.
		if mkErr := os.MkdirAll(filepath.Dir(wtDir), 0o755); mkErr != nil {
			return "", "", "", fmt.Errorf("creating worktree parent dir: %w", mkErr)
		}

		var cmd *exec.Cmd
		if emptyRepo {
			// No start point exists yet (unborn HEAD) — create the branch as
			// an orphan instead of basing it on an unresolvable ref.
			cmd = exec.Command("git", "worktree", "add", "--orphan", "-b", branch, wtDir)
		} else {
			cmd = exec.Command("git", "worktree", "add", "-b", branch, wtDir, baseBranch)
		}
		cmd.Dir = projectPath
		if out, cmdErr := cmd.CombinedOutput(); cmdErr != nil {
			uxlog.Log("[worktree] cmd1 failed: %v: %s", cmdErr, strings.TrimSpace(string(out)))

			// git worktree add can exit non-zero due to a post-checkout hook
			// failure even though the worktree was created successfully.
			// Check for a valid worktree (.git file inside) before trying the fallback.
			if isValidWorktreeDir(wtDir) {
				uxlog.Log("[worktree] cmd1 failed but worktree is valid (hook failure?), treating as success")
				return wtDir, candidate, branch, nil
			}

			// If branch already exists, try without -b (attach to existing
			// branch). Also covers a partially-completed --orphan attempt
			// (branch created, worktree dir not): "worktree add <dir> <branch>"
			// needs no start point for an unborn branch either.
			cmd2 := exec.Command("git", "worktree", "add", wtDir, branch)
			cmd2.Dir = projectPath
			if out2, cmdErr2 := cmd2.CombinedOutput(); cmdErr2 != nil {
				uxlog.Log("[worktree] cmd2 failed: %v: %s", cmdErr2, strings.TrimSpace(string(out2)))

				// Check again for partial success from cmd2.
				if isValidWorktreeDir(wtDir) {
					uxlog.Log("[worktree] cmd2 failed but worktree is valid (hook failure?), treating as success")
					return wtDir, candidate, branch, nil
				}
				return "", "", "", fmt.Errorf("git worktree add: %w: %s",
					cmdErr2, cleanGitOutput(out, out2))
			}
			uxlog.Log("[worktree] cmd2 succeeded (reused existing branch)")
		}

		uxlog.Log("[worktree] created: path=%q branch=%q", wtDir, branch)
		return wtDir, candidate, branch, nil
	}

	return "", "", "", fmt.Errorf("could not create worktree: too many name conflicts for %q", taskName)
}

// isValidWorktreeDir checks whether a directory looks like a valid git worktree
// (has a .git file inside). A bare directory without .git is likely a partial
// failure, not a successful worktree creation.
func isValidWorktreeDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// cleanGitOutput combines and cleans git command output for display in a
// single-line error message. Strips "Preparing worktree" boilerplate,
// extracts "fatal:" lines, replaces newlines with spaces.
func cleanGitOutput(outputs ...[]byte) string {
	var combined []byte
	for _, o := range outputs {
		combined = append(combined, o...)
	}
	s := strings.TrimSpace(string(combined))

	// Extract just the fatal error lines if present — they're the useful part.
	var fatals []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "fatal:") {
			fatals = append(fatals, line)
		}
	}
	if len(fatals) > 0 {
		return strings.Join(fatals, "; ")
	}

	// Fall back to the full output with newlines replaced.
	s = strings.ReplaceAll(s, "\n", " ")
	// Collapse multiple spaces.
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return s
}

// branchIsNamespace reports whether local branches already exist beneath
// branch (e.g. "argus/foo/coord-foo" beneath "argus/foo"), which makes branch
// itself impossible to create. Case-insensitive because loose refs live on a
// case-insensitive filesystem on macOS. Fails open: a real problem surfaces
// from `git worktree add`. The pattern must be a glob: git ignores
// --ignore-case when matching a plain path prefix.
func branchIsNamespace(projectPath, branch string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "for-each-ref", "--ignore-case", "--count=1", "--format=%(refname)", "refs/heads/"+branch+"/**")
	cmd.Dir = projectPath
	out, err := cmd.Output()
	if err != nil {
		uxlog.Log("[worktree] branch clash check failed for %q (continuing): %v", branch, err)
		return false
	}
	return len(strings.TrimSpace(string(out))) > 0
}
