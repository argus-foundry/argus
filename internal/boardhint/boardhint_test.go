package boardhint

import (
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

var now = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func ago(m float64) time.Time { return now.Add(-time.Duration(m * float64(time.Minute))) }

func TestDecide(t *testing.T) {
	for name, tc := range map[string]struct {
		h    History
		want string
	}{
		"question":                {History{Question: "Merge it?", AwaySince: ago(1)}, TriggerUnanswered},
		"question beats hinted":   {History{Question: "Merge it?", Hinted: true}, TriggerUnanswered},
		"away third turn":         {History{AutomatedTurns: 2, AwaySince: ago(10)}, TriggerAway},
		"second turn":             {History{AutomatedTurns: 1, AwaySince: ago(10)}, ""},
		"person active":           {History{AutomatedTurns: 20, AwaySince: ago(1)}, ""},
		"exactly the threshold":   {History{AutomatedTurns: 2, AwaySince: ago(5)}, ""},
		"once per streak":         {History{AutomatedTurns: 4, AwaySince: ago(20), Hinted: true}, ""},
		"already posted":          {History{Question: "Merge it?", Posted: true}, ""},
		"turn running":            {History{Question: "Merge it?", Running: true}, ""},
		"nothing read, no signal": {History{AutomatedTurns: 9}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h, ok := Decide(tc.h, now, 3, 5)
			testutil.Equal(t, h.Trigger, tc.want)
			testutil.Equal(t, ok, tc.want != "")
		})
	}
}

func TestDecideText(t *testing.T) {
	h, _ := Decide(History{Question: "Merge it?"}, now, 3, 5)
	testutil.Equal(t, h.Text, `Consider using the Argus board if it makes sense to do so. Your question "Merge it?" got no reply.`)
	h, _ = Decide(History{AutomatedTurns: 2, AwaySince: ago(10)}, now, 3, 5)
	testutil.Equal(t, h.Text, "Consider using the Argus board if it makes sense to do so. No message from the user in 3 turns (10 minutes).")
}

// The quoted question is typed into a terminal.
func TestQuoteIsTerminalSafe(t *testing.T) {
	got := quote("Run \x1b[31m\"this\"\x03\r\n<now>\u202e?")
	testutil.Equal(t, got, "Run [31mthis now?")
	long := quote(strings.Repeat("é", 200))
	testutil.Equal(t, len([]rune(long)), 100)
}

func TestTrailingQuestion(t *testing.T) {
	for in, want := range map[string]string{
		"I can merge it.\n\nShould I merge it now?": "Should I merge it now?",
		"**Merge it?**":  "Merge it?",
		"Done. Merge? ":  "Merge?",
		"合并吗？":           "合并吗？",
		"Is it? It was.": "",
		"":               "",
	} {
		testutil.Equal(t, trailingQuestion(in), want)
	}
}

func TestIsArgusNotice(t *testing.T) {
	for _, s := range []string{
		"[argus] hi", "  [hera from coord] msg #1", "text\n[argus-delivery:hera:7]\n",
		"draft\nArgus notice: the user may have left unsent text in this composer.",
	} {
		testutil.True(t, IsArgusNotice(s))
	}
	for _, s := range []string{"hello", "what does [argus-delivery: mean?", "see [argus] notes"} {
		testutil.False(t, IsArgusNotice(s))
	}
}
