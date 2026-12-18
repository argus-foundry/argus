package mcp

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestSoloBoardMCP(t *testing.T) {
	s, d := testHeraServer(t)
	s.SetBoardStore(boardtest.Open(t, d))
	task := addHeraTestTask(t, d, "/wt/solo")
	call := func(name, args string) ToolCallResult {
		t.Helper()
		return callResult(t, doRequest(t, s, "tools/call", ToolCallParams{Name: name, Arguments: json.RawMessage(args)}))
	}
	list := call("hera_board_list", `{"cwd":"/wt/solo"}`)
	testutil.False(t, list.IsError)
	testutil.Equal(t, list.Content[0].Text, "[]")
	work := call("hera_board_post", `{"cwd":"/wt/solo","scope":"task","kind":"task","subject":"Ship","body":"Context","task":{"state":"pending"}}`)
	testutil.False(t, work.IsError)
	var taskItem db.HeraBoardItem
	testutil.NoError(t, json.Unmarshal([]byte(work.Content[0].Text), &taskItem))
	testutil.Equal(t, taskItem.Task.State, db.HeraBoardTaskPending)
	testutil.True(t, taskItem.Read)
	update := call("hera_board_update", fmt.Sprintf(`{"cwd":"/wt/solo","scope":"task","id":%d,"kind":"task","subject":"Ship","body":"Updated","task":{"state":"in_progress"}}`, taskItem.ID))
	testutil.False(t, update.IsError)
	testutil.Contains(t, call("hera_board_list", `{"cwd":"/wt/solo","scope":"task","kind":"task"}`).Content[0].Text, "in_progress")
	resolve := call("hera_board_resolve", fmt.Sprintf(`{"cwd":"/wt/solo","scope":"task","id":%d,"outcome":"done"}`, taskItem.ID))
	testutil.False(t, resolve.IsError)
	post := call("hera_board_post", `{"cwd":"/wt/solo","kind":"decision","subject":"Choose","body":"Context"}`)
	testutil.False(t, post.IsError)
	testutil.Contains(t, call("hera_spawn_worker", `{"cwd":"/wt/solo","prompt":"Work"}`).Content[0].Text, "not bound")
	var item db.HeraBoardItem
	testutil.NoError(t, json.Unmarshal([]byte(post.Content[0].Text), &item))
	testutil.NoError(t, s.board.ResolveHeraBoardItem(item.RoleID, item.ID, "human", "Answer"))
	boardtest.Drain(t, s.board)
	testutil.Contains(t, call("hera_inbox", `{"cwd":"/wt/solo","scope":"task"}`).Content[0].Text, "Aaron (board)")
	promote := call("hera_new_orchestrator", `{"cwd":"/wt/solo","name":"now-team","coordinator_role_name":"coord"}`)
	testutil.False(t, promote.IsError)
	binding, err := d.HeraLiveBindingByTask(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, binding.RoleID, item.RoleID)
	testutil.Contains(t, call("hera_board_list", `{"cwd":"/wt/solo","include_resolved":true}`).Content[0].Text, "Choose")
}

func TestMCPBoardOutageReportsUnavailable(t *testing.T) {
	s, database := testHeraServer(t)
	task := seedCoordinator(t, s, database, "outage", "/wt/outage")
	store, listener := boardtest.Takk(t, database)
	s.SetBoardStore(store)
	binding, err := database.HeraLiveBindingByTask(task.ID)
	testutil.NoError(t, err)
	_, err = store.PostHeraBoardItem(binding.RoleID, "fyi", "Before outage", "")
	testutil.NoError(t, err)
	listener.Close()
	result := callResult(t, s.toolHeraBoard(1, json.RawMessage(`{"cwd":"/wt/outage"}`), "list"))
	testutil.True(t, result.IsError)
	testutil.Contains(t, result.Content[0].Text, "board unavailable")
	result = callResult(t, s.toolHeraBoard(1, json.RawMessage(`{"cwd":"/wt/outage","kind":"fyi","subject":"during outage","body":""}`), "post"))
	testutil.True(t, result.IsError)
	testutil.Contains(t, result.Content[0].Text, "board unavailable")
	result = callResult(t, s.toolHeraJoin(1, json.RawMessage(`{"cwd":"/wt/outage"}`)))
	testutil.False(t, result.IsError)
	testutil.Contains(t, result.Content[0].Text, "Board unavailable")
}

func TestHeraBoardTools(t *testing.T) {
	s, d := testHeraServer(t)
	s.SetBoardStore(boardtest.Open(t, d))
	task := seedCoordinator(t, s, d, "board", "/wt/board")
	b, err := d.HeraLiveBindingByTask(task.ID)
	testutil.NoError(t, err)
	call := func(name string, args string) ToolCallResult {
		t.Helper()
		return callResult(t, doRequest(t, s, "tools/call", ToolCallParams{Name: name, Arguments: json.RawMessage(args)}))
	}
	post := call("hera_board_post", `{"cwd":"/wt/board","kind":"decision","subject":"Choose rollout","body":"Context"}`)
	testutil.Equal(t, post.IsError, false)
	items, err := s.board.ListHeraBoardItems(b.RoleID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	id := items[0].ID
	_, _, err = s.board.SetHeraBoardItemDeferred(b.RoleID, id, true, items[0].UpdatedAt)
	testutil.NoError(t, err)
	testutil.NoError(t, s.board.ReadHeraBoardItem(b.RoleID, id))
	update := call("hera_board_update", fmt.Sprintf(`{"cwd":"/wt/board","id":%d,"kind":"decision","subject":"Choose rollout","body":"Updated"}`, id))
	testutil.Equal(t, update.IsError, false)
	list := call("hera_board_list", `{"cwd":"/wt/board"}`)
	testutil.Equal(t, list.IsError, false)
	testutil.Contains(t, list.Content[0].Text, "Updated")
	var listed []*db.HeraBoardItem
	testutil.NoError(t, json.Unmarshal([]byte(list.Content[0].Text), &listed))
	testutil.Equal(t, len(listed), 1)
	testutil.Equal(t, listed[0].DeferredAt != nil, true)
	testutil.Equal(t, listed[0].Read, false)
	for _, tool := range []string{"hera_join", "hera_status"} {
		t.Run(tool, func(t *testing.T) {
			got := call(tool, `{"cwd":"/wt/board","status":"working"}`)
			testutil.Contains(t, got.Content[0].Text, fmt.Sprintf("#%d", id))
			testutil.Contains(t, got.Content[0].Text, "Choose rollout")
		})
	}
	worker := addHeraTestTask(t, d, "/wt/worker")
	role, _, err := d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{OrchestratorID: b.OrchestratorID, Name: "worker", Kind: db.HeraKindWorker}, worker.ID, worker.Worktree)
	testutil.NoError(t, err)
	testutil.Equal(t, role.Kind, db.HeraKindWorker)
	for _, verb := range []string{"post", "update", "resolve", "list"} {
		t.Run("worker_"+verb, func(t *testing.T) {
			got := call("hera_board_"+verb, fmt.Sprintf(`{"cwd":"/wt/worker","id":%d,"kind":"fyi","subject":"bad","body":"x"}`, id))
			testutil.Equal(t, got.IsError, true)
			testutil.Contains(t, got.Content[0].Text, "coordinator binding")
		})
	}
	resolved := call("hera_board_resolve", fmt.Sprintf(`{"cwd":"/wt/board","id":%d,"note":"Settled"}`, id))
	testutil.Equal(t, resolved.IsError, false)
	all, err := s.board.ListHeraBoardItems(b.RoleID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, all[0].ResolvedBy, "agent")
	testutil.Equal(t, all[0].ResolutionNote, "Settled")
}

func TestHeraBoardUpdateChangeOptions(t *testing.T) {
	s, database := testHeraServer(t)
	store, upstream := boardtest.Admin(t, database)
	s.SetBoardStore(store)
	task := seedCoordinator(t, s, database, "changes", "/wt/changes")
	binding, err := database.HeraLiveBindingByTask(task.ID)
	testutil.NoError(t, err)
	item, err := store.PostHeraBoardItem(binding.RoleID, "decision", "Choose rollout", "Draft")
	testutil.NoError(t, err)
	update := func(fields string) ToolCallResult {
		t.Helper()
		args := fmt.Sprintf(`{"cwd":"/wt/changes","id":%d,%s}`, item.ID, fields)
		return callResult(t, s.toolHeraBoard(1, json.RawMessage(args), "update"))
	}
	read := func() string {
		t.Helper()
		wire, err := upstream.GetItem(t.Context(), item.ID)
		testutil.NoError(t, err)
		raw, err := json.Marshal(wire)
		testutil.NoError(t, err)
		return string(raw)
	}
	answer := func() {
		t.Helper()
		items, err := store.ListHeraBoardItems(binding.RoleID, false)
		testutil.NoError(t, err)
		if len(items) != 1 {
			t.Fatalf("want one open decision, got %d", len(items))
		}
		result, err := store.AnswerHeraBoardItems(binding.RoleID, []db.HeraBoardAnswer{
			{ItemID: item.ID, ExpectedUpdatedAt: items[0].UpdatedAt, Choice: "other", Note: "Earlier answer"},
		})
		testutil.NoError(t, err)
		testutil.Equal(t, result[0].Outcome, "resolved")
	}
	const edit = `"kind":"decision","subject":"Choose rollout","body":"Revised"`
	for _, tc := range []struct{ name, extra, errorText string }{
		{"oversized note", fmt.Sprintf(`,"change_note":%q`, strings.Repeat("x", 481)), "change_note"},
		{"open decision cannot reopen", `,"reopen_answered":true`, "reopen_answered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := update(edit + tc.extra)
			testutil.True(t, result.IsError)
			testutil.Contains(t, result.Content[0].Text, tc.errorText)
		})
	}
	answer()
	testutil.True(t, update(edit).IsError)
	result := update(edit + `,"reopen_answered":true,"change_note":"Schedule changed"`)
	testutil.False(t, result.IsError)
	testutil.Contains(t, read(), `"terminal":false`)
	testutil.Contains(t, read(), `"stale":true`)
	testutil.Contains(t, read(), "Earlier answer")
	answer()
	partial := update(`"subject":"Incomplete edit","redact_previous":true`)
	testutil.True(t, partial.IsError)
	testutil.Contains(t, partial.Content[0].Text, "supply kind, subject and body")
	testutil.False(t, update(`"redact_previous":true`).IsError)
	testutil.Contains(t, read(), `"change_redacted":true`)
	testutil.Contains(t, read(), `"terminal":true`)
	testutil.Contains(t, read(), `"body":"Revised"`)
	testutil.False(t, update(`"kind":"decision","subject":"Choose rollout","body":"Final","reopen_answered":true,"redact_previous":true`).IsError)
	testutil.Contains(t, read(), `"body":"Final"`)
	testutil.Contains(t, read(), `"change_redacted":true`)
}

// Embedding only HeraStore deliberately hides the optional board capability.
type boardUnavailableStore struct{ HeraStore }

func TestHeraBoardToolErrors(t *testing.T) {
	s, d := testHeraServer(t)
	s.SetBoardStore(boardtest.Open(t, d))
	seedCoordinator(t, s, d, "board", "/wt/board")
	for _, tc := range []struct{ name, args, want string }{
		{"invalid JSON", `{`, "invalid board arguments"},
		{"missing cwd", `{}`, "cwd is required"},
		{"unbound", `{"cwd":"/wt/missing"}`, "no task matches cwd"},
		{"invalid kind", `{"cwd":"/wt/board","kind":"bad","subject":"s","body":"b"}`, "invalid item"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := callResult(t, s.toolHeraBoard(1, json.RawMessage(tc.args), "post"))
			testutil.Equal(t, got.IsError, true)
			testutil.Contains(t, got.Content[0].Text, tc.want)
		})
	}
	s.SetBoardStore(nil)
	got := callResult(t, s.toolHeraBoard(1, json.RawMessage(`{"cwd":"/wt/board"}`), "list"))
	testutil.Equal(t, got.IsError, true)
	testutil.Contains(t, got.Content[0].Text, "board store unavailable")
	s.heraStore = nil
	s.heraSvc = nil
	got = callResult(t, s.toolHeraBoard(1, json.RawMessage(`{"cwd":"/wt/board"}`), "list"))
	testutil.Equal(t, got.IsError, true)
	testutil.Contains(t, got.Content[0].Text, "hera not configured")
}

func TestHeraBoardDismissalInboxSender(t *testing.T) {
	s, d := testHeraServer(t)
	s.SetBoardStore(boardtest.Open(t, d))
	task := seedCoordinator(t, s, d, "board", "/wt/board")
	b, err := d.HeraLiveBindingByTask(task.ID)
	testutil.NoError(t, err)
	i, err := s.board.PostHeraBoardItem(b.RoleID, "decision", "Choose", "body")
	testutil.NoError(t, err)
	testutil.NoError(t, s.board.ResolveHeraBoardItem(b.RoleID, i.ID, "human", ""))
	boardtest.Drain(t, s.board)
	got := callResult(t, doRequest(t, s, "tools/call", ToolCallParams{Name: "hera_inbox", Arguments: json.RawMessage(`{"cwd":"/wt/board"}`)}))
	testutil.False(t, got.IsError)
	testutil.Contains(t, got.Content[0].Text, "from: Aaron (board)")
	testutil.False(t, strings.Contains(got.Content[0].Text, "from: coord"))
}

func TestHeraBoardStructuredTools(t *testing.T) {
	s, d := testHeraServer(t)
	s.SetBoardStore(boardtest.Open(t, d))
	task := seedCoordinator(t, s, d, "structured", "/wt/structured")
	b, err := d.HeraLiveBindingByTask(task.ID)
	testutil.NoError(t, err)
	call := func(verb, args string) ToolCallResult {
		t.Helper()
		return callResult(t, s.toolHeraBoard(1, json.RawMessage(args), verb))
	}
	result := call("post", `{"cwd":"/wt/structured","kind":"decision","subject":"Choose","body":"Situation","options":[{"id":"retry","label":"Retry"},{"id":"wait","label":"Wait"}],"recommended":"retry","reason":"Faster"}`)
	testutil.Equal(t, result.IsError, false)
	items, err := s.board.ListHeraBoardItems(b.RoleID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	testutil.Equal(t, items[0].Structured.Recommended, "retry")
	result = call("update", fmt.Sprintf(`{"cwd":"/wt/structured","id":%d,"kind":"decision","subject":"Choose","body":"Situation","recommended":"wait","reason":"Safer"}`, items[0].ID))
	testutil.Equal(t, result.IsError, false)
	result = call("update", fmt.Sprintf(`{"cwd":"/wt/structured","id":%d,"kind":"decision","subject":"Choose","body":"Situation","recommended":"missing"}`, items[0].ID))
	testutil.Equal(t, result.IsError, true)
	for _, tc := range []struct {
		name, fields string
		plain        bool
	}{{"omit", "", false}, {"clear", `,"options":[]`, true}} {
		t.Run(tc.name, func(t *testing.T) {
			result := call("update", fmt.Sprintf(`{"cwd":"/wt/structured","id":%d,"kind":"decision","subject":"Choose","body":"Updated"%s}`, items[0].ID, tc.fields))
			testutil.Equal(t, result.IsError, false)
			current, err := s.board.ListHeraBoardItems(b.RoleID, false)
			testutil.NoError(t, err)
			testutil.Equal(t, current[0].Structured == nil, tc.plain)
		})
	}
}

func TestBoardToolSchemaMatchesDecode(t *testing.T) {
	fields := map[string]bool{}
	typ := reflect.TypeFor[boardToolParams]()
	for n := range typ.NumField() {
		fields[typ.Field(n).Tag.Get("json")] = true
	}
	for _, tool := range boardToolDefs() {
		t.Run(tool.Name, func(t *testing.T) {
			properties := tool.InputSchema.(map[string]interface{})["properties"].(map[string]interface{})
			for name := range fields {
				_, present := properties[name]
				updateOnly := name == "change_note" || name == "reopen_answered" || name == "redact_previous"
				testutil.Equal(t, present, !updateOnly || tool.Name == "hera_board_update")
			}
			for name := range properties {
				testutil.True(t, fields[name])
			}
		})
	}
}

func TestBoardMCPDisabled(t *testing.T) {
	s, d := testHeraServer(t)
	s.SetBoardStore(board.Disabled(d))
	addHeraTestTask(t, d, "/wt/solo")
	for _, tc := range []struct{ name, args string }{
		{"hera_board_list", `{"cwd":"/wt/solo"}`},
		{"hera_board_post", `{"cwd":"/wt/solo","scope":"task","kind":"task","subject":"Ship","body":"Context","task":{"state":"pending"}}`},
	} {
		res := callResult(t, doRequest(t, s, "tools/call", ToolCallParams{Name: tc.name, Arguments: json.RawMessage(tc.args)}))
		testutil.True(t, res.IsError)
		testutil.Contains(t, res.Content[0].Text, "disabled in config ([board] enabled = false)")
	}
}
