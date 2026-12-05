package agent

import "strings"

// signInNoticeRows is how many of the rendered screen's last non-blank rows
// are searched for Claude Code's sign-in notice: the footer, the composer box
// and the last assistant line sit there. Older conversation text quoting the
// notice has scrolled above them.
const signInNoticeRows = 8

// signInNoticeMaxLen bounds a notice row (whitespace removed). Claude Code's
// notices are short status lines ("Not logged in · run /login", "Login
// expired · Please run /login", "Invalid API key · Please run /login"); a
// longer row is prose that happens to mention /login.
const signInNoticeMaxLen = 120

// HasSignInNoticeText is a cheap pre-filter over raw output: whether it
// mentions "run /login" at all (whitespace ignored). Raw output positions text
// with cursor moves, not newlines, so it has no reliable rows to apply the
// notice's shape to; SignInNotice confirms the shape on the rendered screen.
func HasSignInNoticeText(text string) bool {
	return strings.Contains(strings.Join(strings.Fields(strings.ToLower(text)), ""), "run/login")
}

// SignInNotice reports whether the rendered screen's last rows show Claude
// Code's sign-in notice (fix-unreadable-account-routing D4).
func (v *TailView) SignInNotice() bool {
	if len(v.buf) == 0 || v.renderer == nil {
		return false
	}
	lines := strings.Split(v.rendered(), "\n")
	seen := 0
	for i := len(lines) - 1; i >= 0 && seen < signInNoticeRows; i-- {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		seen++
		if signInNoticeLine(lines[i]) {
			return true
		}
	}
	return false
}

// signInNoticeLine matches the notice by its shape, not its full wording: a
// short status row in which a "·" separator is followed directly by
// "run /login" or "Please run /login". Claude Code paints it with cursor moves
// instead of spaces, so whitespace is ignored. Prose that mentions /login, or
// describes the separator and the command with other words between them, does
// not match.
func signInNoticeLine(line string) bool {
	s := strings.Join(strings.Fields(strings.ToLower(line)), "")
	if len(s) > signInNoticeMaxLen {
		return false
	}
	for rest := s; ; {
		dot := strings.Index(rest, "·")
		if dot < 0 {
			return false
		}
		rest = rest[dot+len("·"):]
		if strings.HasPrefix(rest, "run/login") || strings.HasPrefix(rest, "pleaserun/login") {
			return true
		}
	}
}
