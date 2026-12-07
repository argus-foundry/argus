package db

import (
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardInvalidErrorsNameTheirCause(t *testing.T) {
	d, err := OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, d.Close()) })
	yes, text := true, "later"
	work := func(kind string, p HeraBoardMetadataPatch) error {
		_, err := MergeBoardWorkMetadata(kind, nil, p)
		return err
	}
	state := func(s string, b *HeraBoardTaskBlocker) error {
		p := &HeraBoardTaskPatch{State: &s}
		p.Blocker.Set, p.Blocker.Value = b != nil, b
		_, err := mergeBoardTaskState(boardTaskRecord{}, p)
		return err
	}
	good := HeraBoardFYIAction{ActionID: "a", ItemID: 1, Action: "comment"}
	envelope := func(change func(*HeraBoardFYIAction)) error {
		next := HeraBoardFYIAction{ActionID: "b", ItemID: 2, Action: "comment"}
		change(&next)
		return CheckFYIEnvelope([]HeraBoardFYIAction{good, next})
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"kind", CheckBoardContent("nope", "S", ""), `kind "nope": must be`},
		{"blank subject", CheckBoardContent("fyi", " ", ""), "subject: required"},
		{"long subject", CheckBoardText(strings.Repeat("x", 241), ""), "subject: at most 240 bytes"},
		{"subject newline", CheckBoardText("a\nb", ""), "subject: control characters"},
		{"long body", CheckBoardText("S", strings.Repeat("x", 64*1024+1)), "body: at most 64 KiB"},
		{"task options", CheckBoardTaskContent("S", "", HeraBoardMetadataPatch{}, []*HeraBoardStructure{{}}), "options: not allowed on a task"},
		{"task blocking", CheckBoardTaskContent("S", "", HeraBoardMetadataPatch{Blocking: &yes}, nil), "not allowed on a task"},
		{"task subject", CheckBoardTaskContent("", "", HeraBoardMetadataPatch{}, nil), "subject: required"},
		{"blocking", work("todo", HeraBoardMetadataPatch{Blocking: &yes}), "blocking and command: only an action"},
		{"trigger", work("fyi", HeraBoardMetadataPatch{Trigger: &text}), "trigger and trigger_pending: only an action or todo"},
		{"action blocking", work("action", HeraBoardMetadataPatch{}), "blocking: required on a new action"},
		{"long trigger", work("todo", HeraBoardMetadataPatch{Trigger: new(string(make([]byte, 1025)))}), "trigger: at most 1024 bytes"},
		{"blank command", work("action", HeraBoardMetadataPatch{Blocking: &yes, Command: new(" ")}), "command: at most 16 KiB"},
		{"pending without trigger", work("todo", HeraBoardMetadataPatch{TriggerPending: &yes}), "trigger_pending: needs a trigger"},
		{"pending blocking", work("action", HeraBoardMetadataPatch{Blocking: &yes, Trigger: &text, TriggerPending: &yes}), "trigger_pending: a blocking action"},
		{"unknown state", state("nope", nil), `task.state "nope": must be`},
		{"blocked without blocker", state(HeraBoardTaskBlocked, nil), "task.blocker: a blocked task needs"},
		{"blocker while pending", state(HeraBoardTaskPending, &HeraBoardTaskBlocker{}), "task.blocker: only a blocked task"},
		{"resolution", CheckBoardTaskResolution("nope", ""), `outcome "nope": a task resolves`},
		{"dropped without note", CheckBoardTaskResolution("dropped", " "), "note: required when dropping"},
		{"resolution encoding", CheckBoardTaskResolution("done", "\xff"), "note: must be valid UTF-8"},
		{"no actions", CheckFYIEnvelope(nil), "actions: need 1 to 16, got 0"},
		{"action id", envelope(func(a *HeraBoardFYIAction) { a.ActionID = "no spaces" }), `action_id "no spaces"`},
		{"repeated action", envelope(func(a *HeraBoardFYIAction) { a.ActionID = "a" }), `action_id "a": repeated`},
		{"repeated item", envelope(func(a *HeraBoardFYIAction) { a.ItemID = 1 }), "item_id 1: repeated"},
		{"long note", envelope(func(a *HeraBoardFYIAction) { a.Note = strings.Repeat("x", 4097) }), "note: at most 4096 bytes"},
		{"dismiss note", envelope(func(a *HeraBoardFYIAction) { a.Action, a.Note = "dismiss", "x" }), "note: not allowed with dismiss"},
		{"notice", d.InsertTakkBoardNotice(1, 0, time.Now(), nil), "notice: needs a positive id"},
		{"task board", func() error { _, err := d.EnsureHeraTaskBoard("absent", func(int64) error { return nil }); return err }(), `task "absent": cannot own a task board`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.ErrorIs(t, tc.err, ErrHeraBoardInvalid)
			testutil.Contains(t, tc.err.Error(), tc.want)
		})
	}
}
