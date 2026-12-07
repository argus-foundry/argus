package agent

import (
	"os"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestWithBoardHint_Codex(t *testing.T) {
	fixture := newCodexMoveFixture(t)
	f, err := os.OpenFile(fixture.rollout, os.O_APPEND|os.O_WRONLY, 0)
	testutil.NoError(t, err)
	_, err = f.WriteString(`{"timestamp":"2026-12-06T11:00:00Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","content":[{"type":"Text","text":"Merge it?"}]}}}` + "\n")
	testutil.NoError(t, err)
	testutil.NoError(t, f.Close())
	cfg := fixture.d.Config()
	const doorbell = "[hera from coord] msg #1"

	out, hint, err := WithBoardHint(fixture.task, cfg, doorbell, time.Now())
	testutil.NoError(t, err)
	testutil.Equal(t, hint.Trigger, "unanswered")
	testutil.Equal(t, out, doorbell+` (Consider using the Argus board if it makes sense to do so. Your question "Merge it?" got no reply.)`)

	unchanged := func(name, text string) {
		t.Helper()
		out, hint, _ := WithBoardHint(fixture.task, cfg, text, time.Now())
		testutil.Nil(t, hint)
		testutil.Equal(t, out, text)
	}
	unchanged("the person's text", "please continue")

	off := false
	cfg.Board.Hint.Enabled = &off
	unchanged("disabled", doorbell)
	cfg = fixture.d.Config()

	fixture.task.SessionID = "other-thread"
	unchanged("no rollout", doorbell)

	// Claude takes its hint from the mod.
	claude := *fixture.task
	claude.Backend = "claude"
	got, h, err := WithBoardHint(&claude, cfg, doorbell, time.Now())
	testutil.NoError(t, err)
	testutil.Nil(t, h)
	testutil.Equal(t, got, doorbell)

	claude.Backend = "no-such-backend"
	_, h, err = WithBoardHint(&claude, cfg, doorbell, time.Now())
	testutil.Error(t, err)
	testutil.Nil(t, h)
}
