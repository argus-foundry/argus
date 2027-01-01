package notify

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/testutil"
)

// codexSession models Codex's input box: the first swallow Enters become new
// lines, a later one moves the text to the history. Every write redraws.
type codexSession struct {
	mu      sync.Mutex
	swallow int
	hideBox bool // the box never shows what was typed
	box     string
	history string
	writes  []string
}

func (s *codexSession) IsIdle() bool        { return true }
func (s *codexSession) PTYSize() (int, int) { return 100, 24 }
func (s *codexSession) TotalWritten() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return uint64(len(s.writes))
}

func (s *codexSession) RecentOutputTail(int) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	box := s.box
	if s.hideBox {
		box = "[Pasted Content]"
	}
	out := "\x1b[?2026h\x1b[2J\x1b[2;1H› " + s.history + "\x1b[10;1H› "
	for i, l := range strings.Split(box, "\n") {
		out += fmt.Sprintf("\x1b[%d;3H%s", 10+i, l)
	}
	return []byte(out + "\x1b[?25h\x1b[?2026l")
}

func (s *codexSession) WriteInput(p []byte, _ agentview.InputOrigin) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := string(p)
	s.writes = append(s.writes, w)
	switch {
	case w == "\x15":
	case w != "\r":
		s.box += strings.TrimSuffix(strings.TrimPrefix(w, pasteStart), pasteEnd)
	case s.swallow > 0:
		s.swallow--
		s.box += "\n"
	default:
		s.history, s.box = strings.TrimSpace(s.box), ""
	}
	return len(p), nil
}

func codexNotifier(s *codexSession) *Notifier {
	n := newTestNotifier(AdaptRunner(func(string) SessionHandleIface { return s }), fakeNoFocus{})
	n.SetPasteRoute(func(id string) bool { return id == "cx" })
	return n
}

const doorbell = "[hera from coord] msg #7 — review"

func TestPasteDelivery(t *testing.T) {
	oldTimeouts := submitAckTimeouts
	submitAckTimeouts = [...]time.Duration{60 * time.Millisecond, 60 * time.Millisecond, 60 * time.Millisecond}
	t.Cleanup(func() { submitAckTimeouts = oldTimeouts })
	pasted := pasteStart + doorbell + pasteEnd

	for name, tc := range map[string]struct {
		session *codexSession
		passes  int
		writes  []string
		state   DeliveryState
	}{
		"first enter submits": {
			&codexSession{}, 1, []string{"\x15", pasted, "\r"}, StateSubmitted,
		},
		"enter that became a new line is retried": {
			&codexSession{swallow: 1}, 1, []string{"\x15", pasted, "\r", "\r"}, StateSubmitted,
		},
		"stuck message is not reported submitted": {
			&codexSession{swallow: 99}, 1, []string{"\x15", pasted, "\r", "\r", "\r"}, StatePending,
		},
		"a later pass sends enter without retyping": {
			&codexSession{swallow: 3}, 2, []string{"\x15", pasted, "\r", "\r", "\r", "\r"}, StateSubmitted,
		},
		"unseen text falls back to output": {
			&codexSession{hideBox: true}, 1, []string{"\x15", pasted, "\r"}, StateSubmitted,
		},
	} {
		t.Run(name, func(t *testing.T) {
			n := codexNotifier(tc.session)
			n.ReliableNotify("cx", doorbell, "d1", NotifyOpts{})
			for range tc.passes {
				n.Reconcile(time.Now())
			}
			testutil.DeepEqual(t, tc.session.writes, tc.writes)
			testutil.Equal(t, n.DeliveryState("cx", "d1"), tc.state)
		})
	}

	t.Run("gives up at the attempt limit", func(t *testing.T) {
		s := &codexSession{swallow: 99}
		n := codexNotifier(s)
		n.ReliableNotify("cx", doorbell, "d1", NotifyOpts{})
		for range 5 {
			n.Reconcile(time.Now())
		}
		testutil.Equal(t, strings.Count(strings.Join(s.writes, ""), "\r"), maxTotalSubmitAttempts)
		testutil.Equal(t, n.DeliveryState("cx", "d1"), DeliveryState(""))
	})
	t.Run("other backends get raw text", func(t *testing.T) {
		s := &codexSession{}
		n := codexNotifier(s)
		n.ReliableNotify("cl", doorbell, "d1", NotifyOpts{})
		n.Reconcile(time.Now())
		testutil.DeepEqual(t, s.writes, []string{"\x15", doorbell, "\r"})
	})
}

func TestBracketedPaste_TextCannotEndIt(t *testing.T) {
	testutil.Equal(t, bracketedPaste("a"+pasteEnd+"\rb"), pasteStart+"a[201~\rb"+pasteEnd)
}
