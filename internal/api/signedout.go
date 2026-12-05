package api

import (
	"strings"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/backendkind"
	"github.com/argus-foundry/argus/internal/sanitize"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

// signedOutTicks is how many consecutive ticks a live session must show Claude
// Code's sign-in notice before its account is marked signed out (one frame
// can match while a user is typing /login).
const signedOutTicks = 2

// tickTails memoizes one watcher tick's session tails, so a later pass can
// inspect only tails an earlier pass already read (no extra ring reads).
type tickTails struct {
	read func(string) []byte
	m    map[string][]byte
}

func newTickTails(read func(string) []byte) *tickTails {
	return &tickTails{read: read, m: map[string][]byte{}}
}

func (t *tickTails) tail(id string) []byte {
	if b, ok := t.m[id]; ok {
		return b
	}
	b := t.read(id)
	t.m[id] = b
	return b
}

// peek returns a tail only when this tick already read it.
func (t *tickTails) peek(id string) ([]byte, bool) {
	b, ok := t.m[id]
	return b, ok
}

// hasSignInNotice reports whether a session tail shows Claude Code's sign-in
// notice ("Not logged in · run /login", "Login expired · Please run /login").
// Claude Code paints the footer with cursor moves instead of spaces, so the
// match ignores whitespace after stripping escapes.
func hasSignInNotice(tail []byte) bool {
	if len(tail) == 0 {
		return false
	}
	text := strings.ToLower(sanitize.StripANSI(string(tail)))
	text = strings.Join(strings.Fields(text), "")
	return strings.Contains(text, "run/login")
}

// detectSignedOutSessions marks a running Claude session's account signed out
// once its already-read tail has shown the sign-in notice on signedOutTicks
// consecutive ticks (fix-unreadable-account-routing). Only tails this tick
// already read are inspected.
func (s *Server) detectSignedOutSessions(state *idleWatcherState, running []string, tails *tickTails) {
	next := make(map[string]int, len(state.signedOut))
	for _, id := range running {
		tail, ok := tails.peek(id)
		if !ok {
			if n := state.signedOut[id]; n > 0 {
				next[id] = n // not scanned this tick: keep the streak
			}
			continue
		}
		if !hasSignInNotice(tail) {
			continue
		}
		n := state.signedOut[id] + 1
		next[id] = n
		if n != signedOutTicks {
			continue
		}
		task, err := s.db.Get(id)
		if err != nil || task == nil {
			continue
		}
		cfg := s.db.Config()
		b, ok := cfg.Backends[task.Backend]
		if !ok || backendkind.Of(b.Command) != backendkind.Claude {
			continue
		}
		account := agent.NormalizeAccount(task.Account)
		if account == "default" {
			account = ""
		}
		usagebudget.MarkSignedOut(account, "session "+id)
	}
	state.signedOut = next
}
