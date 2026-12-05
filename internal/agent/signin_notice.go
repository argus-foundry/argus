package agent

import "strings"

// signInNoticeRows is how many of the rendered screen's last non-blank rows
// are searched for Claude Code's sign-in notice: the footer, the composer box
// and the last assistant line sit there. Older conversation text quoting the
// notice has scrolled above them.
const signInNoticeRows = 8

// signInNoticePhrases are Claude Code's sign-in notices with whitespace
// removed (it paints them with cursor moves, not spaces): the footer's
// "Not logged in · run /login" and the failed request's "Login expired ·
// Please run /login". Prose that merely mentions "run /login" does not match.
var signInNoticePhrases = []string{"notloggedin·run/login", "loginexpired·pleaserun/login"}

// HasSignInNoticeText is a cheap pre-filter over raw output: whether it
// contains a sign-in notice phrase anywhere. A match still needs SignInNotice
// to confirm it is on the current screen.
func HasSignInNoticeText(text string) bool {
	return containsSignInNotice(text)
}

// SignInNotice reports whether the rendered screen's last rows show Claude
// Code's sign-in notice (fix-unreadable-account-routing D4).
func (v *TailView) SignInNotice() bool {
	if len(v.buf) == 0 || v.renderer == nil {
		return false
	}
	lines := strings.Split(v.rendered(), "\n")
	var bottom []string
	for i := len(lines) - 1; i >= 0 && len(bottom) < signInNoticeRows; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			bottom = append(bottom, lines[i])
		}
	}
	return containsSignInNotice(strings.Join(bottom, "\n"))
}

func containsSignInNotice(text string) bool {
	text = strings.Join(strings.Fields(strings.ToLower(text)), "")
	for _, p := range signInNoticePhrases {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}
