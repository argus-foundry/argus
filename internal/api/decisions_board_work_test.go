package api

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/board/boardtest"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardWorkCommentHTTP(t *testing.T) {
	for _, state := range []struct {
		name    string
		kind    string
		started bool
	}{
		{name: "action", kind: "action"},
		{name: "todo", kind: "todo"},
		{name: "started todo", kind: "todo", started: true},
	} {
		t.Run(state.name, func(t *testing.T) {
			s, d, c, _, _ := boardRESTFixture(t)
			metadata := db.HeraBoardMetadataPatch{}
			if state.kind == "action" {
				blocking := false
				metadata.Blocking = &blocking
			}
			item, err := s.board.PostHeraBoardItemWithMetadata(c.ID, state.kind, "Release follow-up", "body", metadata)
			if err != nil {
				t.Fatalf("post work item: %v", err)
			}
			if state.started {
				results, err := s.board.FYIHeraBoardItems(c.ID, []db.HeraBoardFYIAction{
					{ActionID: "start", ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Action: "start"},
				})
				testutil.NoError(t, err)
				item = results[0].Item
			}
			boardtest.Drain(t, s.board)
			priorNotices := len(mustMsgs(t, d, c.ID))

			endpoint := fmt.Sprintf("/api/hera/roles/%d/board/fyi-actions", c.ID)
			submit := func(action db.HeraBoardFYIAction) db.HeraBoardFYIResult {
				t.Helper()
				body, err := json.Marshal(map[string]any{"actions": []db.HeraBoardFYIAction{action}})
				testutil.NoError(t, err)
				w := decideCall(t, s, "POST", endpoint, string(body), "test-token")
				testutil.Equal(t, w.Code, 200)
				var response struct{ Results []db.HeraBoardFYIResult }
				testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
				testutil.Equal(t, len(response.Results), 1)
				return response.Results[0]
			}
			comment := db.HeraBoardFYIAction{ActionID: "note", ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Action: "comment", Note: "Draft a Slack note"}
			blank := comment
			blank.Note = " \n "
			testutil.Equal(t, submit(blank).Outcome, "invalid")
			stale := comment
			stale.ExpectedUpdatedAt = item.UpdatedAt.Add(-time.Second)
			testutil.Equal(t, submit(stale).Outcome, "conflict")
			accepted := submit(comment)
			testutil.Equal(t, accepted.Outcome, "commented")
			testutil.DeepEqual(t, accepted.Item, item)
			boardtest.Drain(t, s.board)
			messages := mustMsgs(t, d, c.ID)
			testutil.Equal(t, len(messages), priorNotices+1)
			if len(messages) > priorNotices {
				notice := messages[priorNotices]
				testutil.Equal(t, notice.DeliveryMode, db.HeraDeliveryPending)
				testutil.Contains(t, notice.Body, "Draft a Slack note")
				testutil.Contains(t, notice.Body, "Release follow-up")
			}

			testutil.NoError(t, s.board.ResolveHeraBoardWorkItem(c.ID, item.ID, "done", ""))
			testutil.DeepEqual(t, submit(comment), accepted)
			comment.ActionID = "late-note"
			closed := submit(comment)
			testutil.Equal(t, closed.Outcome, "invalid")
			testutil.True(t, closed.Item != nil && closed.Item.Resolved)
			boardtest.Drain(t, s.board)
			testutil.Equal(t, len(mustMsgs(t, d, c.ID)), priorNotices+2)
		})
	}
}

func TestBoardWorkHTTPCountsAndCompletion(t *testing.T) {
	s, d, c, _, decision := boardRESTFixture(t)
	blocking, trigger := false, "after release"
	pending, err := s.board.PostHeraBoardItemWithMetadata(c.ID, "action", "later", "body", db.HeraBoardMetadataPatch{Blocking: &blocking, Trigger: &trigger})
	testutil.NoError(t, err)
	todo, err := s.board.PostHeraBoardItemWithMetadata(c.ID, "todo", "team work", "body", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	w := decideCall(t, s, "GET", "/api/hera/board/decision-counts", "", "test-token")
	testutil.Equal(t, w.Code, 200)
	var counts struct{ Decisions, Actions, Todos, Total int }
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &counts))
	testutil.DeepEqual(t, counts, struct{ Decisions, Actions, Todos, Total int }{1, 1, 1, 1})

	base := fmt.Sprintf("/api/hera/roles/%d/board", c.ID)
	w = decideCall(t, s, "GET", base+"/decide-items", "", "test-token")
	testutil.Equal(t, w.Code, 200)
	testutil.Contains(t, w.Body.String(), `"trigger_pending":true`)
	testutil.Contains(t, w.Body.String(), `"todos":1`)
	testutil.Contains(t, w.Body.String(), `"actions":0`)
	actions := []db.HeraBoardFYIAction{
		{ActionID: "human_step", ItemID: pending.ID, ExpectedUpdatedAt: pending.UpdatedAt, Action: "done"},
		{ActionID: "team_drop", ItemID: todo.ID, ExpectedUpdatedAt: todo.UpdatedAt, Action: "dropped", Note: "no longer needed"},
	}
	raw, err := json.Marshal(map[string]any{"actions": actions})
	testutil.NoError(t, err)
	for n := 0; n < 2; n++ {
		w = decideCall(t, s, "POST", base+"/fyi-actions", string(raw), "test-token")
		testutil.Equal(t, w.Code, 200)
		var response struct{ Results []db.HeraBoardFYIResult }
		testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		testutil.Equal(t, len(response.Results), 2)
		testutil.Equal(t, response.Results[0].Outcome, "resolved")
		testutil.Equal(t, response.Results[1].Item.ResolutionChoice, "dropped")
	}
	boardtest.Drain(t, s.board)
	testutil.Equal(t, len(mustMsgs(t, d, c.ID)), 2)
	// Existing dismissal cannot bypass the new completion semantics.
	newAction, err := s.board.PostHeraBoardItemWithMetadata(c.ID, "action", "step", "body", db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)
	dismiss := fmt.Sprintf(`{"expected_updated_at":%q}`, newAction.UpdatedAt.Format("2006-01-02T15:04:05.999999999Z07:00"))
	w = decideCall(t, s, "POST", fmt.Sprintf("%s/%d/dismiss", base, newAction.ID), dismiss, "test-token")
	testutil.Equal(t, w.Code, 400)
	open, err := s.board.ListHeraBoardItems(c.ID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(open), 2)
	testutil.Equal(t, open[0].ID, decision.ID)
	linkBody := fmt.Sprintf(`{"focus_item_id":%d}`, newAction.ID)
	testutil.Equal(t, decideCall(t, s, "POST", base+"/decision-link", linkBody, "test-token").Code, 200)
}

func TestBoardTodoStartHTTP(t *testing.T) {
	s, d, c, _, _ := boardRESTFixture(t)
	todo, err := s.board.PostHeraBoardItem(c.ID, "todo", "team work", "body")
	testutil.NoError(t, err)

	base := fmt.Sprintf("/api/hera/roles/%d/board", c.ID)
	raw, err := json.Marshal(map[string]any{"actions": []db.HeraBoardFYIAction{
		{ActionID: "todo-start", ItemID: todo.ID, ExpectedUpdatedAt: todo.UpdatedAt, Action: "start"},
	}})
	testutil.NoError(t, err)
	w := decideCall(t, s, "POST", base+"/fyi-actions", string(raw), "test-token")
	testutil.Equal(t, w.Code, 200)
	testutil.Contains(t, w.Body.String(), `"outcome":"started"`)
	w = decideCall(t, s, "GET", base+"/decide-items", "", "test-token")
	testutil.Equal(t, w.Code, 200)
	testutil.Contains(t, w.Body.String(), `"started_at":"`)
	testutil.Contains(t, w.Body.String(), `"todos":1`)
	boardtest.Drain(t, s.board)
	testutil.Equal(t, len(mustMsgs(t, d, c.ID)), 1)
}

func TestBoardSentBackActionIsNotCountedAsAnAction(t *testing.T) {
	s, _, c, _, _ := boardRESTFixture(t)
	blocking := true
	item, err := s.board.PostHeraBoardItemWithMetadata(c.ID, "action", "grant", "body", db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)
	raw, err := json.Marshal(map[string]any{"actions": []db.HeraBoardFYIAction{
		{ActionID: "back", ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Action: "send_back", Note: "no access"},
	}})
	testutil.NoError(t, err)
	base := fmt.Sprintf("/api/hera/roles/%d/board", c.ID)
	w := decideCall(t, s, "POST", base+"/fyi-actions", string(raw), "test-token")
	testutil.Equal(t, w.Code, 200)
	testutil.Contains(t, w.Body.String(), `"sent_back"`)

	w = decideCall(t, s, "GET", "/api/hera/board/decision-counts", "", "test-token")
	testutil.Contains(t, w.Body.String(), `"returned":1`)
	w = decideCall(t, s, "GET", base+"/decide-items", "", "test-token")
	testutil.Contains(t, w.Body.String(), `"actions":0`)
	testutil.Contains(t, w.Body.String(), `"note":"no access"`)
}

func TestDecideItemCountsSkipSentBackTodosAndPendingActions(t *testing.T) {
	s, _, c, _, _ := boardRESTFixture(t)
	blocking, trigger := false, "after the release"
	_, err := s.board.PostHeraBoardItemWithMetadata(c.ID, "action", "later", "body",
		db.HeraBoardMetadataPatch{Blocking: &blocking, Trigger: &trigger})
	testutil.NoError(t, err)
	todo, err := s.board.PostHeraBoardItem(c.ID, "todo", "story", "body")
	testutil.NoError(t, err)
	_, err = s.board.PostHeraBoardItem(c.ID, "todo", "kept", "body")
	testutil.NoError(t, err)
	raw, err := json.Marshal(map[string]any{"actions": []db.HeraBoardFYIAction{
		{ActionID: "back", ItemID: todo.ID, ExpectedUpdatedAt: todo.UpdatedAt, Action: "send_back", Note: "not now"},
	}})
	testutil.NoError(t, err)
	base := fmt.Sprintf("/api/hera/roles/%d/board", c.ID)
	w := decideCall(t, s, "POST", base+"/fyi-actions", string(raw), "test-token")
	testutil.Contains(t, w.Body.String(), `"sent_back"`)

	w = decideCall(t, s, "GET", base+"/decide-items", "", "test-token")
	testutil.Equal(t, w.Code, 200)
	var got struct {
		Actions int                 `json:"actions"`
		Todos   int                 `json:"todos"`
		Items   []*db.HeraBoardItem `json:"items"`
	}
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	testutil.Equal(t, got.Actions, 0)
	testutil.Equal(t, got.Todos, 1)
	testutil.Equal(t, len(got.Items), 4) // plus the fixture's decision
}
