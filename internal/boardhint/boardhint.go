// Package boardhint decides whether a turn the person did not start deserves a
// "consider the board" hint, for backends with no mod engine. It is the Go
// counterpart of internal/bridgemod/mod/argus-hint/hooks/hint.ts, which
// Claude sessions use: change the rules in both.
package boardhint

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Triggers of a Hint.
const (
	TriggerUnanswered = "unanswered"
	TriggerAway       = "away"
)

// History is what a session record says happened since the person last spoke.
type History struct {
	// AwaySince is when the person last spoke, else the first row read; zero
	// when nothing was read.
	AwaySince time.Time
	// AutomatedTurns counts finished or running turns the person did not start.
	AutomatedTurns int
	// Question is what the agent's last reply asked, when it asked something.
	Question string
	// Posted: the agent wrote to the board since the person last spoke.
	Posted bool
	// Hinted: a hint was already given since the person last spoke.
	Hinted bool
	// Running: a turn is in progress, so a delivery does not start one.
	Running bool
}

// Hint is one reminder to attach.
type Hint struct {
	Trigger     string
	Text        string
	Turns       int
	AwayMinutes int
}

// Matches the mod's NOTICE patterns: text Argus typed, which CLIs record as
// the person's.
var notices = []*regexp.Regexp{
	regexp.MustCompile(`^\s*(\[argus\]|\[hera from )`),
	regexp.MustCompile(`(?m)^\[argus-delivery:[^\]\n]+\]\s*$`),
	regexp.MustCompile(`Argus notice: the user may have left unsent text in this composer\.`),
}

// IsArgusNotice reports whether Argus, not the person, originated text.
func IsArgusNotice(text string) bool {
	for _, p := range notices {
		if p.MatchString(text) {
			return true
		}
	}
	return false
}

// Decide applies the triggers to a delivery that would start a turn.
func Decide(h History, now time.Time, turns, awayMinutes int) (Hint, bool) {
	if h.Running || h.Posted {
		return Hint{}, false
	}
	turn := h.AutomatedTurns + 1
	var away time.Duration
	if !h.AwaySince.IsZero() {
		away = now.Sub(h.AwaySince)
	}
	hint := func(trigger, reason string) (Hint, bool) {
		return Hint{
			Trigger: trigger, Turns: turn, AwayMinutes: int(away.Minutes()),
			Text: "Consider using the Argus board if it makes sense to do so. " + reason,
		}, true
	}
	if h.Question != "" {
		return hint(TriggerUnanswered, fmt.Sprintf(`Your question "%s" got no reply.`, quote(h.Question)))
	}
	if !h.Hinted && turn >= turns && away > time.Duration(awayMinutes)*time.Minute {
		return hint(TriggerAway, fmt.Sprintf("No message from the user in %d turns (%d minutes).", turn, int(away.Minutes())))
	}
	return Hint{}, false
}

var (
	trailingMarkup = regexp.MustCompile("[\\s*_`\"'”’)\\]]+$")
	sentenceEnd    = regexp.MustCompile(`\n|[.!?]\s+`)
	leadingMarkup  = regexp.MustCompile("^[\\s>#*_`-]+")
)

// trailingQuestion returns the closing sentence of a reply that ends with a
// question mark, else "".
func trailingQuestion(text string) string {
	t := trailingMarkup.ReplaceAllString(text, "")
	if !strings.HasSuffix(t, "?") && !strings.HasSuffix(t, "？") {
		return ""
	}
	if all := sentenceEnd.FindAllStringIndex(t, -1); len(all) > 0 {
		t = t[all[len(all)-1][1]:]
	}
	return leadingMarkup.ReplaceAllString(t, "")
}

// quote makes the agent's question safe to type into a terminal on one line:
// no control or format characters (an escape sequence would be executed by the
// terminal), no quotes or angle brackets, at most 100 runes.
func quote(question string) string {
	plain := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == '<' || r == '>' || r == '"' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, question)
	runes := []rune(strings.Join(strings.Fields(plain), " "))
	if len(runes) > 100 {
		return string(runes[:99]) + "…"
	}
	return string(runes)
}
