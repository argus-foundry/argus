package board

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardStoreInvalidErrorsNameTheirCause(t *testing.T) {
	s, role := takkFixture(t)
	post := func(kind, subject string) *db.HeraBoardItem {
		i, err := s.PostHeraBoardItem(role, kind, subject, "")
		testutil.NoError(t, err)
		return i
	}
	decision := post("decision", "Choose")
	yes, pending := true, db.HeraBoardTaskPending
	task, err := s.PostHeraBoardItemWithMetadata(role, db.HeraBoardKindTask, "Track", "",
		db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{State: &pending}})
	testutil.NoError(t, err)
	action, err := s.PostHeraBoardItemWithMetadata(role, "action", "Do it", "", db.HeraBoardMetadataPatch{Blocking: &yes})
	testutil.NoError(t, err)

	second := func(_ any, err error) error { return err }
	third := func(_ any, _ int, err error) error { return err }
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"subject", second(s.PostHeraBoardItem(role, "fyi", "", "")), "subject: required"},
		{"refresh subject", second(s.PostOrRefreshHeraBoardItem(role, "fyi", "", "")), "subject: required"},
		{"item id", second(s.UpdateHeraBoardItem(role, 0, "fyi", "S", "")), "item_id: must be positive"},
		{"to task", second(s.UpdateHeraBoardItem(role, decision.ID, db.HeraBoardKindTask, "S", "")), "a decision item cannot become a task"},
		{"from task", second(s.UpdateHeraBoardItem(role, task.ID, "fyi", "S", "")), "a task cannot change kind"},
		{"task fields", second(s.PostHeraBoardItemWithMetadata(role, "fyi", "S", "", db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{}})), "task: only kind task"},
		{"owner", second(s.PostHeraBoardItem(role+1000, "fyi", "S", "")), "not an active coordinator"},
		{"task board subject", second(s.PostHeraTaskBoardItem("absent", "fyi", "", "", db.HeraBoardMetadataPatch{})), "subject: required"},
		{"task board task", second(s.PostHeraTaskBoardItem("absent", db.HeraBoardKindTask, "", "", db.HeraBoardMetadataPatch{})), "subject: required"},
		{"read revision", third(s.SetHeraBoardItemRead(role, decision.ID, true, time.Time{})), "expected_updated_at: required"},
		{"read task", third(s.SetHeraBoardItemRead(role, task.ID, true, task.UpdatedAt)), "a task has no read or deferred state"},
		{"dismiss revision", third(s.DismissHeraBoardItem(role, decision.ID, time.Time{}, "")), "expected_updated_at: required"},
		{"answers", second(s.AnswerHeraBoardItems(role, nil)), "answers: need 1 to 16"},
		{"fyi actions", second(s.FYIHeraBoardItems(role, nil)), "actions: need 1 to 16"},
		{"outcome", s.ResolveHeraBoardWorkItem(role, decision.ID, "", ""), "outcome: required"},
		{"work note", s.ResolveHeraBoardWorkItem(role, decision.ID, "done", "\xff"), "note: at most 4096 bytes"},
		{"resolver", s.ResolveHeraBoardItem(role, decision.ID, "worker", ""), `resolved_by "worker"`},
		{"long note", s.ResolveHeraBoardItem(role, decision.ID, "agent", string(make([]byte, 64*1024+1))), "note: at most 64 KiB"},
		{"wrong outcome", s.ResolveHeraBoardWorkItem(role, decision.ID, "done", ""), `not valid for kind "decision"`},
		{"human task", s.ResolveHeraBoardItem(role, task.ID, "human", ""), "only the owning agent"},
		{"dropped note", s.ResolveHeraBoardWorkItem(role, task.ID, "dropped", ""), "note: required when dropping"},
		{"human action", s.ResolveHeraBoardItem(role, action.ID, "human", ""), "not a dismissal"},
		{"evidence", second(s.UpdateHeraBoardTaskEvidence(nil, db.HeraBoardTaskObservation{})), "evidence: needs an existing task item"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.ErrorIs(t, tc.err, db.ErrHeraBoardInvalid)
			testutil.Contains(t, tc.err.Error(), tc.want)
		})
	}
}

func TestPresetFieldsKeepOptionIDCase(t *testing.T) {
	out, err := presetFields("decision", nil, db.HeraBoardMetadataPatch{}, []*db.HeraBoardStructure{{
		Options: []db.HeraBoardOption{{ID: "A", Label: "One"}, {ID: "B", Label: "Two"}}, Recommended: "A",
	}})
	testutil.NoError(t, err)
	testutil.Contains(t, string(out["options"]), `"id":"A"`)
	testutil.Contains(t, string(out["options"]), `"recommended":"A"`)
}
