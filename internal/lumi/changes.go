package lumi

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// FileChange is one changed path with its line counts.
type FileChange struct {
	Path      string `json:"path"`
	Status    string `json:"status,omitempty"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// Changes summarizes a worktree against its base branch.
type Changes struct {
	Branch      string       `json:"branch,omitempty"`
	Base        string       `json:"base,omitempty"`
	Commits     int          `json:"commits_ahead"`
	Committed   []FileChange `json:"committed_files,omitempty"`
	Uncommitted []FileChange `json:"uncommitted_files,omitempty"`
	Additions   int          `json:"additions"`
	Deletions   int          `json:"deletions"`
}

// GitRunner runs git in dir and returns stdout. A seam so tests need no repo.
type GitRunner func(ctx context.Context, dir string, args ...string) (string, error)

// ExecGit is the real GitRunner.
func ExecGit(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	return string(out), err
}

// WorktreeChanges summarizes what a task changed: commits ahead of base plus
// uncommitted edits. Failures to resolve a base degrade to the uncommitted
// view rather than erroring.
func WorktreeChanges(ctx context.Context, run GitRunner, dir, branch, baseHint string) (Changes, error) {
	if run == nil {
		run = ExecGit
	}
	c := Changes{Branch: branch}
	status, err := run(ctx, dir, "status", "--porcelain")
	if err != nil {
		return c, fmt.Errorf("git status: %w", err)
	}
	stats := map[string][2]int{}
	if out, err := run(ctx, dir, "diff", "--numstat", "HEAD"); err == nil {
		stats = parseNumstat(out)
	}
	for _, line := range strings.Split(strings.TrimRight(status, "\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[3:])
		if i := strings.Index(path, " -> "); i >= 0 {
			path = path[i+4:]
		}
		st := stats[path]
		c.Uncommitted = append(c.Uncommitted, FileChange{Path: path, Status: strings.TrimSpace(line[:2]), Additions: st[0], Deletions: st[1]})
		c.Additions += st[0]
		c.Deletions += st[1]
	}
	c.Base = resolveBase(ctx, run, dir, baseHint)
	if c.Base != "" {
		if out, err := run(ctx, dir, "rev-list", "--count", c.Base+"..HEAD"); err == nil {
			c.Commits, _ = strconv.Atoi(strings.TrimSpace(out))
		}
		if out, err := run(ctx, dir, "diff", "--numstat", c.Base+"...HEAD"); err == nil {
			for path, st := range parseNumstat(out) {
				c.Committed = append(c.Committed, FileChange{Path: path, Additions: st[0], Deletions: st[1]})
				c.Additions += st[0]
				c.Deletions += st[1]
			}
			sortFiles(c.Committed)
		}
	}
	sortFiles(c.Uncommitted)
	return c, nil
}

func sortFiles(fs []FileChange) {
	for i := 1; i < len(fs); i++ {
		for j := i; j > 0 && fs[j].Path < fs[j-1].Path; j-- {
			fs[j], fs[j-1] = fs[j-1], fs[j]
		}
	}
}

func resolveBase(ctx context.Context, run GitRunner, dir, hint string) string {
	cands := []string{}
	if hint != "" {
		cands = append(cands, hint, "origin/"+hint)
	}
	if out, err := run(ctx, dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		cands = append(cands, strings.TrimSpace(out))
	}
	cands = append(cands, "origin/master", "origin/main", "master", "main")
	for _, ref := range cands {
		if ref == "" {
			continue
		}
		if _, err := run(ctx, dir, "rev-parse", "--verify", "--quiet", ref); err == nil {
			return ref
		}
	}
	return ""
}

func parseNumstat(out string) map[string][2]int {
	m := map[string][2]int{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 {
			continue
		}
		a, _ := strconv.Atoi(f[0])
		d, _ := strconv.Atoi(f[1])
		m[f[2]] = [2]int{a, d}
	}
	return m
}

// Speak renders the changes as one or two plain sentences.
func (c Changes) Speak() string {
	files := map[string]bool{}
	for _, f := range c.Committed {
		files[f.Path] = true
	}
	for _, f := range c.Uncommitted {
		files[f.Path] = true
	}
	if len(files) == 0 {
		return "No changes yet."
	}
	s := fmt.Sprintf("%d %s changed, %d added and %d removed.", len(files), plural(len(files), "file", "files"), c.Additions, c.Deletions)
	if c.Commits > 0 {
		s += fmt.Sprintf(" %d %s ahead of %s.", c.Commits, plural(c.Commits, "commit", "commits"), c.Base)
	}
	if n := len(c.Uncommitted); n > 0 {
		s += fmt.Sprintf(" %d uncommitted.", n)
	}
	return s
}

// Speak renders a feed as a short spoken summary.
func (f Feed) Speak() string {
	if len(f.Events) == 0 {
		return "No activity yet."
	}
	var last, tool string
	for i := len(f.Events) - 1; i >= 0 && (last == "" || tool == ""); i-- {
		e := f.Events[i]
		if last == "" && e.Kind == KindAssistantText {
			last = clip(firstSentence(e.Text), 140)
		}
		if tool == "" && e.Kind == KindToolCall {
			tool = e.Text
		}
	}
	var parts []string
	if last != "" {
		parts = append(parts, "Last said: "+last)
	}
	if tool != "" {
		parts = append(parts, "last action: "+clip(tool, 80))
	}
	if n := len(f.FilesChanged); n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s edited", n, plural(n, "file", "files")))
	}
	for i := len(f.Events) - 1; i >= 0; i-- {
		if o := f.Events[i].Outcome; o != "" {
			parts = append(parts, strings.ReplaceAll(o, "_", " "))
			break
		}
	}
	if len(parts) == 0 {
		return "Working."
	}
	s := strings.Join(parts, "; ")
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func firstSentence(s string) string {
	for i, r := range s {
		if (r == '.' || r == '!' || r == '?') && i > 20 {
			return s[:i]
		}
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
