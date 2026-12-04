package api

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardTaskScopedReadsAndHistory(t *testing.T) {
	s, d, c, hidden, normal := boardRESTFixture(t)
	state := db.HeraBoardTaskDeferred
	pr := "https://github.com/owner/repo/pull/23"
	post := func(role int64, subject string) *db.HeraBoardItem {
		t.Helper()
		item, err := d.PostHeraBoardItemWithMetadata(role, db.HeraBoardKindTask, subject, "Context", db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{
			State: &state, PRURL: db.HeraBoardTaskField[string]{Set: true, Value: &pr},
		}})
		testutil.NoError(t, err)
		return item
	}
	active := post(c.ID, "Open story")
	finished := post(c.ID, "Handed over")
	testutil.NoError(t, d.ResolveHeraBoardWorkItem(c.ID, finished.ID, "dropped", "Parent owns story #12"))
	hiddenTask := post(hidden.ID, "Hidden story")
	testutil.NoError(t, d.ResolveHeraBoardWorkItem(hidden.ID, hiddenTask.ID, "dropped", "Hidden history"))
	testutil.NoError(t, d.ArchiveHeraRole(hidden.ID))
	fyi, err := d.PostHeraBoardItem(c.ID, "fyi", "Old notice", "Body")
	testutil.NoError(t, err)
	testutil.NoError(t, d.ResolveHeraBoardItem(c.ID, fyi.ID, "agent", "Settled"))
	changed, err := d.UpdateHeraBoardTaskEvidence(active, db.HeraBoardTaskObservation{
		PR: &db.HeraBoardTaskPRObservation{URL: pr, State: "open", HeadSHA: "head", CIState: "passing", ObservedAt: time.Now(), Available: true},
	})
	testutil.NoError(t, err)
	testutil.True(t, changed)

	base := fmt.Sprintf("/api/hera/roles/%d/board", c.ID)
	session, _, err := s.decisions.mint(c.ID, true)
	testutil.NoError(t, err)
	for _, tc := range []struct {
		name, query string
		rows        int
	}{
		{"open only", "", 2},
		{"with finished", "?include_finished_tasks=true", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := decideCall(t, s, "GET", base+"/decide-items"+tc.query, "", session)
			testutil.Equal(t, res.Code, 200)
			var response struct {
				Items []*db.HeraBoardItem
				Tasks int
			}
			testutil.NoError(t, json.Unmarshal(res.Body.Bytes(), &response))
			testutil.Equal(t, response.Tasks, 1)
			testutil.Equal(t, len(response.Items), tc.rows)
			testutil.Equal(t, response.Items[0].ID, normal.ID)
			testutil.Nil(t, response.Items[0].Task)
			task := response.Items[1]
			testutil.Equal(t, task.ID, active.ID)
			testutil.Equal(t, task.UpdatedAt.Equal(active.UpdatedAt), true)
			testutil.Equal(t, task.Task.EffectiveState, db.HeraBoardTaskDeferred)
			testutil.Equal(t, task.Task.Evidence.CIState, "passing")
			if tc.rows == 3 {
				testutil.Equal(t, response.Items[2].ID, finished.ID)
				testutil.Equal(t, response.Items[2].ResolutionChoice, "dropped")
				testutil.Equal(t, response.Items[2].ResolutionNote, "Parent owns story #12")
			}
		})
	}
	testutil.Equal(t, decideCall(t, s, "GET", fmt.Sprintf("/api/hera/roles/%d/board/decide-items?include_finished_tasks=true", hidden.ID), "", session).Code, 403)
	testutil.Equal(t, decideCall(t, s, "GET", base+"?include_resolved=true", "", session).Code, 403)
	general := decideCall(t, s, "GET", base+"?include_resolved=true", "", "test-token")
	testutil.Equal(t, general.Code, 200)
	testutil.Contains(t, general.Body.String(), `"unread_count":1`)
	testutil.Contains(t, general.Body.String(), `"tasks":1`)
	testutil.Contains(t, general.Body.String(), `"ci_state":"passing"`)
	counts := decideCall(t, s, "GET", "/api/hera/board/decision-counts", "", "test-token")
	var total struct{ Decisions, Tasks, Total int }
	testutil.NoError(t, json.Unmarshal(counts.Body.Bytes(), &total))
	testutil.DeepEqual(t, total, struct{ Decisions, Tasks, Total int }{1, 1, 1})

	item := fmt.Sprintf("%s/%d", base, active.ID)
	for _, tc := range []struct {
		name, method, path, token, fields string
		status                            int
	}{
		{"read-state", "PUT", item + "/read-state", "test-token", `,"read":false`, 400},
		{"dismiss", "POST", item + "/dismiss", "test-token", "", 400},
		{"defer master", "PUT", item + "/defer", "test-token", `,"deferred":true`, 400},
		{"defer page", "PUT", item + "/defer", session, `,"deferred":true`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"expected_updated_at":%q%s}`, ts(active.UpdatedAt), tc.fields)
			testutil.Equal(t, decideCall(t, s, tc.method, tc.path, body, tc.token).Code, tc.status)
		})
	}
	action := fmt.Sprintf(`{"actions":[{"action_id":"try","item_id":%d,"expected_updated_at":%q,"action":"done"}]}`, active.ID, ts(active.UpdatedAt))
	res := decideCall(t, s, "POST", base+"/fyi-actions", action, session)
	testutil.Equal(t, res.Code, 200)
	testutil.Contains(t, res.Body.String(), `"outcome":"not_found"`)
	items, err := d.ListHeraBoardItems(c.ID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 2)
	testutil.Equal(t, items[1].UpdatedAt.Equal(active.UpdatedAt), true)
	testutil.Nil(t, items[1].DeferredAt)
	testutil.Equal(t, len(mustMsgs(t, d, c.ID)), 0)
}

func TestDecideTaskOrder(t *testing.T) {
	s, d, c, _, normal := boardRESTFixture(t)
	post := func(state string) int64 {
		t.Helper()
		item, err := d.PostHeraBoardItemWithMetadata(c.ID, db.HeraBoardKindTask, state, "Context", db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{State: &state}})
		testutil.NoError(t, err)
		return item.ID
	}
	deferred := post(db.HeraBoardTaskDeferred)
	firstReady := post(db.HeraBoardTaskReadyToRelease)
	progress := post(db.HeraBoardTaskInProgress)
	secondReady := post(db.HeraBoardTaskReadyToRelease)
	done := post(db.HeraBoardTaskPending)
	dropped := post(db.HeraBoardTaskPending)
	testutil.NoError(t, d.ResolveHeraBoardWorkItem(c.ID, done, "done", "Released"))
	testutil.NoError(t, d.ResolveHeraBoardWorkItem(c.ID, dropped, "dropped", "Moved to story #12"))
	session, _, err := s.decisions.mint(c.ID, true)
	testutil.NoError(t, err)
	res := decideCall(t, s, "GET", fmt.Sprintf("/api/hera/roles/%d/board/decide-items?include_finished_tasks=true", c.ID), "", session)
	testutil.Equal(t, res.Code, 200)
	var response struct{ Items []*db.HeraBoardItem }
	testutil.NoError(t, json.Unmarshal(res.Body.Bytes(), &response))
	ids := make([]int64, 0, len(response.Items))
	for _, item := range response.Items {
		ids = append(ids, item.ID)
	}
	testutil.DeepEqual(t, ids, []int64{normal.ID, firstReady, secondReady, progress, deferred, dropped, done})
}

func TestBoardDecisionLinkFocusesFinishedTask(t *testing.T) {
	s, d, c, other, _ := boardRESTFixture(t)
	state := db.HeraBoardTaskPending
	post := func(role int64, subject string) *db.HeraBoardItem {
		t.Helper()
		item, err := d.PostHeraBoardItemWithMetadata(role, db.HeraBoardKindTask, subject, "Context", db.HeraBoardMetadataPatch{
			Task: &db.HeraBoardTaskPatch{State: &state},
		})
		testutil.NoError(t, err)
		testutil.NoError(t, d.ResolveHeraBoardWorkItem(role, item.ID, "done", "Shipped"))
		return item
	}
	finished := post(c.ID, "Finished here")
	otherTask := post(other.ID, "Finished on a different board")
	fyi, err := d.PostHeraBoardItem(c.ID, "fyi", "Old notice", "Body")
	testutil.NoError(t, err)
	testutil.NoError(t, d.ResolveHeraBoardItem(c.ID, fyi.ID, "agent", "Settled"))
	path := fmt.Sprintf("/api/hera/roles/%d/board/decision-link", c.ID)
	for _, tc := range []struct {
		name string
		id   int64
		code int
	}{
		{"finished task", finished.ID, 200},
		{"resolved FYI", fyi.ID, 400},
		{"finished task on another board", otherTask.ID, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := decideCall(t, s, "POST", path, fmt.Sprintf(`{"focus_item_id":%d}`, tc.id), "test-token")
			testutil.Equal(t, res.Code, tc.code)
			if tc.code == 200 {
				var link struct{ Path string }
				testutil.NoError(t, json.Unmarshal(res.Body.Bytes(), &link))
				testutil.Equal(t, link.Path, fmt.Sprintf("/decide?role=%d&focus=%d", c.ID, finished.ID))
			}
		})
	}
}
