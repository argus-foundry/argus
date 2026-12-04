package mcp

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardTaskTools(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		s, d := testHeraServer(t)
		s.SetBoardStore(boardtest.Open(t, d, backend))
		owner := seedCoordinator(t, s, d, "own", "/wt/own")
		seedCoordinator(t, s, d, "other", "/wt/other")
		binding, err := d.HeraLiveBindingByTask(owner.ID)
		testutil.NoError(t, err)
		call := func(verb, raw string) ToolCallResult {
			t.Helper()
			return callResult(t, s.toolHeraBoard(1, json.RawMessage(raw), verb))
		}
		for _, tc := range []struct{ name, args string }{
			{"other kind", `"kind":"todo","task":{"state":"pending"}`},
			{"task options", `"kind":"task","task":{"state":"pending"},"options":[]`},
			{"unknown field", `"kind":"task","task":{"state":"pending","run_now":true}`},
			{"invalid grant", `"kind":"task","task":{"state":"ready_to_release","allow_no_ci":true}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				res := call("post", `{"cwd":"/wt/own","subject":"Story","body":"Details",`+tc.args+`}`)
				testutil.True(t, res.IsError)
			})
		}
		out := call("post", `{"cwd":"/wt/own","kind":"task","subject":"Story","body":"Details","task":{"state":"blocked","blocker":{"kind":"waiting_turn","detail":"After migration"},"pr_url":"https://github.com/owner/repo/pull/4?x=1"}}`)
		testutil.False(t, out.IsError)
		var row db.HeraBoardItem
		testutil.NoError(t, json.Unmarshal([]byte(out.Content[0].Text), &row))
		testutil.Equal(t, row.Task.PRURL, "https://github.com/owner/repo/pull/4")
		update := func(cwd, task string) ToolCallResult {
			t.Helper()
			return call("update", fmt.Sprintf(`{"cwd":%q,"id":%d,"kind":"task","subject":"Story","body":"Details","task":%s}`, cwd, row.ID, task))
		}
		testutil.True(t, update("/wt/other", `{"pr_url":null}`).IsError)
		testutil.False(t, update("/wt/own", `{"state":"in_progress"}`).IsError)
		list := call("list", `{"cwd":"/wt/own","kind":"task"}`)
		testutil.False(t, list.IsError)
		var rows []db.HeraBoardItem
		testutil.NoError(t, json.Unmarshal([]byte(list.Content[0].Text), &rows))
		testutil.Equal(t, len(rows), 1)
		testutil.Equal(t, rows[0].Task.PRURL, row.Task.PRURL)
		testutil.Nil(t, rows[0].Task.Blocker)
		resolve := fmt.Sprintf(`{"cwd":"/wt/own","id":%d,"outcome":"done"}`, row.ID)
		testutil.True(t, call("resolve", resolve).IsError)
		unchanged, err := s.board.ListHeraBoardItems(binding.RoleID, false)
		testutil.NoError(t, err)
		testutil.Equal(t, unchanged[0].UpdatedAt.Equal(rows[0].UpdatedAt), true)
		testutil.False(t, update("/wt/own", `{"pr_url":null}`).IsError)
		testutil.False(t, call("resolve", resolve).IsError)
		history := call("list", `{"cwd":"/wt/own","kind":"task","include_resolved":true}`)
		testutil.False(t, history.IsError)
		rows = nil
		testutil.NoError(t, json.Unmarshal([]byte(history.Content[0].Text), &rows))
		testutil.Equal(t, len(rows), 1)
		testutil.Equal(t, rows[0].Task.State, db.HeraBoardTaskDone)
		testutil.Equal(t, rows[0].Task.PRURL, "")
	})
}

func TestCoordinatorJoinAndStatusRestoreBoardTasks(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		s, d := testHeraServer(t)
		s.SetBoardStore(boardtest.Open(t, d, backend))
		owner := seedCoordinator(t, s, d, "own", "/wt/own")
		binding, err := d.HeraLiveBindingByTask(owner.ID)
		testutil.NoError(t, err)
		item, err := s.board.PostHeraBoardItemWithMetadata(binding.RoleID, db.HeraBoardKindTask, "Record launch", "Details", db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{
			State: new(db.HeraBoardTaskPending),
		}})
		testutil.NoError(t, err)
		for _, tc := range []struct {
			name string
			call func(interface{}, json.RawMessage) *Response
		}{
			{"join", s.toolHeraJoin},
			{"status", s.toolHeraStatus},
		} {
			t.Run(tc.name, func(t *testing.T) {
				res := callResult(t, tc.call(1, json.RawMessage(`{"cwd":"/wt/own","status":"working"}`)))
				testutil.False(t, res.IsError)
				testutil.Contains(t, res.Content[0].Text, "## Tasks (1 open, 0 omitted)")
				testutil.Contains(t, res.Content[0].Text, fmt.Sprintf(`#%d [pending] "Record launch"`, item.ID))
			})
		}
	})
}
