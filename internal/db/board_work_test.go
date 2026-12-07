package db

import (
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func boardBool(v bool) *bool { return &v }

func boardText(v string) *string { return &v }

func TestBoardWorkValidationLimitsAndClearing(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    HeraBoardMetadataPatch
	}{
		{"long trigger", HeraBoardMetadataPatch{Blocking: boardBool(false), Trigger: boardText(strings.Repeat("é", 513))}},
		{"long command", HeraBoardMetadataPatch{Blocking: boardBool(false), Command: boardText(strings.Repeat("é", 8193))}},
		{"invalid trigger utf8", HeraBoardMetadataPatch{Blocking: boardBool(false), Trigger: boardText("\xff")}},
		{"invalid command utf8", HeraBoardMetadataPatch{Blocking: boardBool(false), Command: boardText("\xff")}},
		{"blank trigger", HeraBoardMetadataPatch{Blocking: boardBool(false), Trigger: boardText("  ")}},
		{"todo command", HeraBoardMetadataPatch{Command: boardText("step")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := "action"
			if tc.name == "todo command" {
				kind = "todo"
			}
			_, err := MergeBoardWorkMetadata(kind, nil, tc.p)
			testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
		})
	}

	prior := &HeraBoardItem{Kind: "action", Trigger: "after release", Command: "step"}
	merged, err := MergeBoardWorkMetadata("action", prior, HeraBoardMetadataPatch{Trigger: boardText(""), TriggerPending: boardBool(false), Command: boardText("")})
	testutil.NoError(t, err)
	testutil.Equal(t, merged.Trigger, "")
	testutil.Equal(t, merged.Command, "")
	testutil.False(t, merged.TriggerPending)
}

func TestBoardAttentionAndWorkTransitions(t *testing.T) {
	blocking, trigger, command := false, "After the release", "make release"
	draft, err := MergeBoardWorkMetadata("action", nil, HeraBoardMetadataPatch{Blocking: &blocking, Trigger: &trigger, Command: &command})
	testutil.NoError(t, err)
	testutil.True(t, draft.TriggerPending)
	testutil.Equal(t, draft.Command, command)
	_, err = MergeBoardWorkMetadata("action", nil, HeraBoardMetadataPatch{})
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	_, err = MergeBoardWorkMetadata("decision", nil, HeraBoardMetadataPatch{Trigger: &trigger})
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	// On a blocking action the trigger only describes it: stored, never pending.
	stuck, err := MergeBoardWorkMetadata("action", nil, HeraBoardMetadataPatch{Blocking: new(true), Trigger: &trigger})
	testutil.NoError(t, err)
	testutil.False(t, stuck.TriggerPending)
	testutil.Equal(t, stuck.Trigger, trigger)
	_, err = MergeBoardWorkMetadata("action", nil, HeraBoardMetadataPatch{Blocking: new(true), Trigger: &trigger, TriggerPending: new(true)})
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	for _, tc := range []struct {
		name      string
		item      HeraBoardItem
		attention bool
	}{
		{"read", HeraBoardItem{Kind: "decision", Read: true}, false},
		{"resolved", HeraBoardItem{Kind: "fyi", Resolved: true}, false},
		{"deferred", HeraBoardItem{Kind: "decision", DeferredAt: new(time.Now())}, false},
		{"pending trigger", HeraBoardItem{Kind: "action", TriggerPending: true}, false},
		{"team task", HeraBoardItem{Kind: HeraBoardKindTask}, false},
		{"todo", HeraBoardItem{Kind: "todo"}, false},
		{"ready action", HeraBoardItem{Kind: "action", Blocking: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) { testutil.Equal(t, tc.item.AttentionUnread(), tc.attention) })
	}
	testutil.True(t, BoardHumanWorkAction("todo", "start"))
	testutil.False(t, BoardHumanWorkAction("action", "start"))
	testutil.True(t, BoardWorkOutcome("todo", "dropped"))
	testutil.False(t, BoardWorkOutcome("action", "dropped"))
	body, _ := RenderBoardWorkNotice(&HeraBoardItem{ID: 9, Kind: "action", Subject: "Progress"}, "comment", "Use the new build")
	testutil.Contains(t, body, "(still open)")
	body, _ = RenderBoardWorkNotice(&HeraBoardItem{ID: 9, Kind: "todo", ResolvedBy: "agent"}, "dropped", "")
	testutil.Contains(t, body, "Coordinator dropped")
}
