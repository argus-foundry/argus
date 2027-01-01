package notify

import (
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
)

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// SetPasteRoute wires the per-task answer to "must text arrive as a bracketed
// paste?" before serving. Such a CLI folds an Enter that closely follows raw
// characters into the text as a new line, so the message is never submitted.
func (n *Notifier) SetPasteRoute(route func(taskID string) bool) { n.pasteRoute = route }

func (n *Notifier) deliversAsPaste(taskID string) bool {
	return n.pasteRoute != nil && n.pasteRoute(taskID)
}

// bracketedPaste wraps text in one paste. Escape bytes are dropped so the text
// cannot end the paste early.
func bracketedPaste(text string) string {
	return pasteStart + strings.ReplaceAll(text, "\x1b", "") + pasteEnd
}

func (n *Notifier) promptBox(sess SessionHandleIface) (string, bool) {
	cols, rows := sess.PTYSize()
	tail := agent.SubstantiveTail(sess.RecentOutputTail, 64*1024, agent.NeedsInputMaxExpandBytes)
	n.screenMu.Lock()
	defer n.screenMu.Unlock()
	return n.screen.PromptBox(tail, cols, rows)
}

// boxHolds reports whether the input box visibly begins with text. A prefix,
// not any match: Enter must never submit something a person typed first.
func (n *Notifier) boxHolds(sess SessionHandleIface, text string) bool {
	box, found := n.promptBox(sess)
	text = compactWhitespace(strings.ReplaceAll(text, "\x1b", ""))
	return found && text != "" && strings.HasPrefix(compactWhitespace(box), text)
}

// waitForBox polls until the box does (or does not) hold text. A box that is
// not visible does not hold it: a caller that saw the message there treats
// that as submitted rather than pressing Enter into whatever replaced it.
func (n *Notifier) waitForBox(sess SessionHandleIface, text string, holds bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for n.boxHolds(sess, text) != holds {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false
		}
		time.Sleep(min(remaining, boxPollInterval))
	}
	return true
}
