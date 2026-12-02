package lumi

import (
	"path"
	"regexp"
	"strings"
)

// Approvals fail closed: a tool call counts as safe only when it is recognized
// as read-only or routine, and everything else needs explicit confirmation.
// A false positive costs one confirmed_by_user; a false negative could approve
// something irreversible (delete, force-push, merge, spend, send).

var safeCommands = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "wc": true, "pwd": true, "echo": true, "printf": true,
	"grep": true, "rg": true, "find": true, "sort": true, "uniq": true, "diff": true, "stat": true, "file": true,
	"which": true, "env": true, "date": true, "true": true, "test": true, "[": true, "cd": true, "mkdir": true,
	"go": true, "make": true, "gofmt": true, "goimports": true, "golangci-lint": true, "govulncheck": true,
	"cargo": true, "pytest": true, "jest": true, "tsc": true, "node": true, "sed": true, "awk": true, "jq": true,
	"sleep": true, "tree": true, "basename": true, "dirname": true, "realpath": true, "cp": true, "touch": true,
}

var safeGit = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true, "rev-parse": true, "ls-files": true, "blame": true,
	"fetch": true, "add": true, "commit": true, "remote": true, "describe": true, "grep": true, "config": true,
}

var (
	nestedShellRe = regexp.MustCompile("(\\$\\(|`|\\beval\\b|\\bxargs\\b|\\b(ba|z|da)?sh\\s+-c\\b|\\bpython3?\\s+-c\\b|\\bnode\\s+-e\\b|\\bsudo\\b)")
	redirectRe    = regexp.MustCompile(`(^|[^>&0-9-])>{1,2}[^&]`)
	segmentSplit  = regexp.MustCompile(`&&|\|\||[;|\n]`)
	// gitGlobalFlag is skipped when finding the git subcommand.
	gitGlobalFlag = regexp.MustCompile(`^(-C|-c|--git-dir|--work-tree|--namespace)$`)
	sedInPlaceRe  = regexp.MustCompile(`\bsed\b[^;&|]*\s-i`)
	findDeleteRe  = regexp.MustCompile(`\bfind\b[^;&|]*\s-(delete|exec|execdir|ok)\b`)
)

// DestructiveTool reports why a tool call must be confirmed, or "".
func DestructiveTool(name, bashCmd, summary string) string {
	switch name {
	case "Read", "Grep", "Glob", "Edit", "MultiEdit", "Write", "NotebookEdit", "WebFetch", "WebSearch", "TodoWrite", "Task", "Agent", "Skill", "LS":
		return ""
	case "Bash":
		return destructiveBash(bashCmd)
	}
	if strings.HasPrefix(name, "mcp__") {
		leaf := strings.ToLower(name[strings.LastIndex(name, "__")+2:])
		for _, v := range []string{"list", "get", "read", "search", "query", "describe", "fetch", "find", "view", "status", "whoami"} {
			if strings.HasPrefix(leaf, v) || strings.Contains(leaf, "_"+v) || strings.Contains(leaf, "-"+v) {
				if !strings.Contains(leaf, "delete") && !strings.Contains(leaf, "send") {
					return ""
				}
			}
		}
		return "an external tool that may send, change or delete (" + name + ")"
	}
	return "an unrecognized tool (" + name + ")"
}

func destructiveBash(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return "an empty or unreadable command"
	}
	if nestedShellRe.MatchString(cmd) {
		return "runs a nested shell, substitution or elevated command"
	}
	if redirectRe.MatchString(cmd) {
		return "redirects output into a file"
	}
	if sedInPlaceRe.MatchString(cmd) || findDeleteRe.MatchString(cmd) {
		return "edits or deletes files in place"
	}
	for _, seg := range segmentSplit.Split(cmd, -1) {
		if reason := destructiveSegment(strings.Fields(seg)); reason != "" {
			return reason
		}
	}
	return ""
}

func destructiveSegment(words []string) string {
	for len(words) > 0 && strings.Contains(words[0], "=") && !strings.HasPrefix(words[0], "-") {
		words = words[1:] // leading VAR=value
	}
	if len(words) == 0 {
		return ""
	}
	bin := path.Base(strings.TrimPrefix(words[0], `\`))
	if bin == "git" {
		args := words[1:]
		for len(args) > 0 && (strings.HasPrefix(args[0], "-") || gitGlobalFlag.MatchString(args[0])) {
			skip := 1
			if gitGlobalFlag.MatchString(args[0]) && len(args) > 1 {
				skip = 2
			}
			args = args[skip:]
		}
		if len(args) == 0 || !safeGit[args[0]] {
			return "git " + firstOr(args) + " can rewrite, push, merge or discard work"
		}
		if args[0] == "config" || args[0] == "remote" {
			for _, a := range args[1:] {
				if a == "add" || a == "set-url" || a == "remove" || a == "rm" || a == "--unset" {
					return "changes git configuration"
				}
			}
		}
		return ""
	}
	if bin == "gh" {
		return "a GitHub CLI call can merge, close, publish or delete"
	}
	if safeCommands[bin] {
		return ""
	}
	return "an unrecognized command (" + bin + ")"
}

func firstOr(a []string) string {
	if len(a) == 0 {
		return "(no subcommand)"
	}
	return a[0]
}

var destructiveWords = regexp.MustCompile(`(?i)\b(delet\w*|remov\w*|force[- ]?push\w*|merg\w*|send\w*|pay\w*|purchas\w*|drop\w*|wip\w*|destroy\w*|overwrit\w*|publish\w*|discard\w*|reset)\b`)

// DestructiveText reports why an option label reads as destructive, or "".
func DestructiveText(label string) string {
	if m := destructiveWords.FindString(label); m != "" {
		return "mentions " + strings.ToLower(m)
	}
	return ""
}
