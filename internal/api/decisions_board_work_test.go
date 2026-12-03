package api

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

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
			item, err := d.PostHeraBoardItemWithMetadata(c.ID, state.kind, "Release follow-up", "body", metadata)
			if err != nil {
				t.Fatalf("post work item: %v", err)
			}
			if state.started {
				results, err := d.FYIHeraBoardItems(c.ID, []db.HeraBoardFYIAction{
					{ActionID: "start", ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Action: "start"},
				})
				testutil.NoError(t, err)
				item = results[0].Item
			}
			priorNotices := len(mustMsgs(t, d, c.ID))
			session, _, err := s.decisions.mint(c.ID, true)
			testutil.NoError(t, err)
			endpoint := fmt.Sprintf("/api/hera/roles/%d/board/fyi-actions", c.ID)
			submit := func(action db.HeraBoardFYIAction) db.HeraBoardFYIResult {
				t.Helper()
				body, err := json.Marshal(map[string]any{"actions": []db.HeraBoardFYIAction{action}})
				testutil.NoError(t, err)
				w := decideCall(t, s, "POST", endpoint, string(body), session)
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
			messages := mustMsgs(t, d, c.ID)
			testutil.Equal(t, len(messages), priorNotices+1)
			if len(messages) > priorNotices {
				notice := messages[priorNotices]
				testutil.Equal(t, notice.DeliveryMode, db.HeraDeliveryPending)
				testutil.Contains(t, notice.Body, "Draft a Slack note")
				testutil.Contains(t, notice.Body, "Release follow-up")
			}

			testutil.NoError(t, d.ResolveHeraBoardWorkItem(c.ID, item.ID, "done", ""))
			testutil.DeepEqual(t, submit(comment), accepted)
			comment.ActionID = "late-note"
			closed := submit(comment)
			testutil.Equal(t, closed.Outcome, "invalid")
			testutil.True(t, closed.Item != nil && closed.Item.Resolved)
			testutil.Equal(t, len(mustMsgs(t, d, c.ID)), priorNotices+2)
		})
	}
}

func TestBoardWorkHTTPCountsAndCompletion(t *testing.T) {
	s, d, c, _, decision := boardRESTFixture(t)
	blocking, trigger := false, "after release"
	pending, err := d.PostHeraBoardItemWithMetadata(c.ID, "action", "later", "body", db.HeraBoardMetadataPatch{Blocking: &blocking, Trigger: &trigger})
	testutil.NoError(t, err)
	todo, err := d.PostHeraBoardItemWithMetadata(c.ID, "todo", "team work", "body", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	w := decideCall(t, s, "GET", "/api/hera/board/decision-counts", "", "test-token")
	testutil.Equal(t, w.Code, 200)
	var counts struct{ Decisions, Actions, Todos, Total int }
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &counts))
	testutil.DeepEqual(t, counts, struct{ Decisions, Actions, Todos, Total int }{1, 1, 1, 1})
	session, _, err := s.decisions.mint(c.ID, true)
	testutil.NoError(t, err)
	base := fmt.Sprintf("/api/hera/roles/%d/board", c.ID)
	w = decideCall(t, s, "GET", base+"/decide-items", "", session)
	testutil.Equal(t, w.Code, 200)
	testutil.Contains(t, w.Body.String(), `"trigger_pending":true`)
	testutil.Contains(t, w.Body.String(), `"todos":1`)
	testutil.Contains(t, w.Body.String(), `"actions":1`)
	actions := []db.HeraBoardFYIAction{
		{ActionID: "human_step", ItemID: pending.ID, ExpectedUpdatedAt: pending.UpdatedAt, Action: "done"},
		{ActionID: "team_drop", ItemID: todo.ID, ExpectedUpdatedAt: todo.UpdatedAt, Action: "dropped", Note: "no longer needed"},
	}
	raw, err := json.Marshal(map[string]any{"actions": actions})
	testutil.NoError(t, err)
	for n := 0; n < 2; n++ {
		w = decideCall(t, s, "POST", base+"/fyi-actions", string(raw), session)
		testutil.Equal(t, w.Code, 200)
		var response struct{ Results []db.HeraBoardFYIResult }
		testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		testutil.Equal(t, len(response.Results), 2)
		testutil.Equal(t, response.Results[0].Outcome, "resolved")
		testutil.Equal(t, response.Results[1].Item.ResolutionChoice, "dropped")
	}
	testutil.Equal(t, len(mustMsgs(t, d, c.ID)), 2)
	// Existing dismissal cannot bypass the new completion semantics.
	newAction, err := d.PostHeraBoardItemWithMetadata(c.ID, "action", "step", "body", db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)
	dismiss := fmt.Sprintf(`{"expected_updated_at":%q}`, newAction.UpdatedAt.Format("2006-01-02T15:04:05.999999999Z07:00"))
	w = decideCall(t, s, "POST", fmt.Sprintf("%s/%d/dismiss", base, newAction.ID), dismiss, "test-token")
	testutil.Equal(t, w.Code, 400)
	open, err := d.ListHeraBoardItems(c.ID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(open), 2)
	testutil.Equal(t, open[0].ID, decision.ID)
	linkBody := fmt.Sprintf(`{"focus_item_id":%d}`, newAction.ID)
	testutil.Equal(t, decideCall(t, s, "POST", base+"/decision-link", linkBody, "test-token").Code, 200)
}

func TestBoardTodoStartHTTP(t *testing.T) {
	s, d, c, _, _ := boardRESTFixture(t)
	todo, err := d.PostHeraBoardItem(c.ID, "todo", "team work", "body")
	testutil.NoError(t, err)
	session, _, err := s.decisions.mint(c.ID, true)
	testutil.NoError(t, err)
	base := fmt.Sprintf("/api/hera/roles/%d/board", c.ID)
	raw, err := json.Marshal(map[string]any{"actions": []db.HeraBoardFYIAction{
		{ActionID: "todo-start", ItemID: todo.ID, ExpectedUpdatedAt: todo.UpdatedAt, Action: "start"},
	}})
	testutil.NoError(t, err)
	w := decideCall(t, s, "POST", base+"/fyi-actions", string(raw), session)
	testutil.Equal(t, w.Code, 200)
	testutil.Contains(t, w.Body.String(), `"outcome":"started"`)
	w = decideCall(t, s, "GET", base+"/decide-items", "", session)
	testutil.Equal(t, w.Code, 200)
	testutil.Contains(t, w.Body.String(), `"started_at":"`)
	testutil.Contains(t, w.Body.String(), `"todos":1`)
	testutil.Equal(t, len(mustMsgs(t, d, c.ID)), 1)
}
