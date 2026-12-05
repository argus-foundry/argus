package board

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestResponseEventClaimsRetainRecentReceiptsAtCapacity(t *testing.T) {
	store := &takkStore{responseEvents: make(map[responseEventKey]time.Time)}
	for n := range 4096 {
		store.responseEvents[responseEventKey{boardID: 1, actionID: strconv.Itoa(n)}] = time.Unix(int64(n), 0)
	}
	testutil.True(t, store.claimResponseEvent(1, "new"))
	testutil.False(t, store.claimResponseEvent(1, "4095"))
	testutil.False(t, store.claimResponseEvent(1, "new"))
	testutil.Equal(t, len(store.responseEvents), 4096)
	_, retained := store.responseEvents[responseEventKey{boardID: 1, actionID: "0"}]
	testutil.False(t, retained)
	testutil.True(t, store.claimResponseEvent(2, "new"))
}

type boardEventSink func(model.Event)

func (f boardEventSink) Emit(event model.Event) { f(event) }

func TestTakkAnswerNoticeAndReceiptReplayPublishOneEvent(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	conn, _ := embeddedClient(t)
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	roleID := coordinator(t, database, "answer events")
	role, err := database.HeraRole(roleID)
	testutil.NoError(t, err)
	task := &model.Task{Name: "Answer events", Status: model.StatusInProgress, Worktree: t.TempDir()}
	testutil.NoError(t, database.Add(task))
	_, err = database.CreateHeraBinding(db.CreateHeraBindingInput{
		RoleID: roleID, OrchestratorID: role.OrchestratorID, ArgusTaskID: task.ID, WorktreePath: task.Worktree,
	})
	testutil.NoError(t, err)
	item, err := store.PostHeraBoardItem(roleID, "decision", "Proceed?", "")
	testutil.NoError(t, err)

	var got []model.Event
	prior := events.SetSink(boardEventSink(func(e model.Event) {
		if e.Type == model.EventTypeHeraBoardChanged {
			got = append(got, e)
		}
	}))
	defer events.SetSink(prior)
	answer := []db.HeraBoardAnswer{{
		ActionID: "answer-once", ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Choice: "other", Note: "Proceed",
	}}
	first, err := store.AnswerHeraBoardItems(roleID, answer)
	testutil.NoError(t, err)
	testutil.Equal(t, first[0].Outcome, "resolved")
	inbox, err := database.HeraInbox(roleID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(inbox), 0)

	testutil.NoError(t, store.DrainNotices(t.Context()))
	testutil.NoError(t, store.DrainNotices(t.Context()))
	replay, err := store.AnswerHeraBoardItems(roleID, answer)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, replay, first)
	inbox, err = database.HeraInbox(roleID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(inbox), 1)
	testutil.Equal(t, len(got), 1)
	testutil.Equal(t, got[0].TaskID, task.ID)
}

func exerciseBoardEvents(t *testing.T, s Store, database *db.DB, roleID int64) {
	t.Helper()
	const taskID = "board-events"
	testutil.NoError(t, database.Add(&model.Task{ID: taskID, Name: "Board events", Status: model.StatusInProgress}))
	role, err := database.HeraRole(roleID)
	testutil.NoError(t, err)
	_, err = database.CreateHeraBinding(db.CreateHeraBindingInput{
		RoleID: roleID, OrchestratorID: role.OrchestratorID, ArgusTaskID: taskID,
		WorktreePath: t.TempDir(),
	})
	testutil.NoError(t, err)
	type payload struct {
		ItemID    int64  `json:"item_id"`
		RoleID    int64  `json:"role_id"`
		Unread    int    `json:"unread_count"`
		Operation string `json:"operation"`
	}
	var got []payload
	prior := events.SetSink(boardEventSink(func(e model.Event) {
		if e.Type != model.EventTypeHeraBoardChanged {
			return
		}
		testutil.Equal(t, e.TaskID, taskID)
		var p payload
		testutil.NoError(t, json.Unmarshal(e.Payload, &p))
		got = append(got, p)
	}))
	defer events.SetSink(prior)
	i, err := s.PostHeraBoardItem(roleID, "decision", "Proceed?", "")
	testutil.NoError(t, err)
	testutil.NoError(t, s.ReadHeraBoardItemAt(roleID, i.ID, i.UpdatedAt))
	i, err = s.UpdateHeraBoardItem(roleID, i.ID, i.Kind, i.Subject, "Revised")
	testutil.NoError(t, err)
	_, _, err = s.SetHeraBoardItemDeferred(roleID, i.ID, true, i.UpdatedAt)
	testutil.NoError(t, err)
	_, _, err = s.DismissHeraBoardItem(roleID, i.ID, i.UpdatedAt, "Withdrawn")
	testutil.NoError(t, err)
	want := []payload{
		{i.ID, roleID, 1, "posted"},
		{i.ID, roleID, 0, "read_state"},
		{i.ID, roleID, 1, "updated"},
		{i.ID, roleID, 0, "deferred"},
		{i.ID, roleID, 0, "resolved"},
	}
	if takk, ok := s.(*takkStore); ok {
		testutil.NoError(t, takk.DrainNotices(t.Context()))
		testutil.NoError(t, takk.DrainNotices(t.Context()))
	}
	testutil.DeepEqual(t, got, want)
}
