package mcp

import (
	"encoding/json"
	"testing"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func reviewKind() client.Kind {
	return client.Kind{
		Key: "local/review", Label: "Review", Purpose: "Ask Aaron to review a finished change.",
		Initial: "open", UnreadOnEdit: true,
		States: []client.State{{Key: "open"}, {Key: "resolved", Terminal: true}},
	}
}

func kindKeys(t *testing.T, text string) []string {
	t.Helper()
	var kinds []board.Kind
	testutil.NoError(t, json.Unmarshal([]byte(text), &kinds))
	keys := make([]string, 0, len(kinds))
	for _, k := range kinds {
		keys = append(keys, k.Key)
	}
	return keys
}

func hasKey(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestHeraBoardKindsAndCustomPost(t *testing.T) {
	s, d := testHeraServer(t)
	store, conn := boardtest.Admin(t, d)
	s.SetBoardStore(store)
	seedCoordinator(t, s, d, "kinds", "/wt/kinds")
	call := func(name, args string) ToolCallResult {
		t.Helper()
		return callResult(t, doRequest(t, s, "tools/call", ToolCallParams{Name: name, Arguments: json.RawMessage(args)}))
	}

	// Built-ins plus Argus's task kind, shown as "task"; guidance comes from Takk.
	got := call("hera_board_kinds", `{"cwd":"/wt/kinds"}`)
	testutil.False(t, got.IsError)
	keys := kindKeys(t, got.Content[0].Text)
	for _, want := range []string{"decision", "fyi", "action", "todo", "task"} {
		testutil.True(t, hasKey(keys, want))
	}
	testutil.False(t, hasKey(keys, "local/review"))
	testutil.Contains(t, got.Content[0].Text, "guidance")
	section := board.OrientationKinds(store, 0)
	testutil.Contains(t, section, "Board kinds")
	testutil.Contains(t, section, "- decision (Decision):")
	testutil.Contains(t, section, "- task")

	// A kind the human adds becomes visible and postable once it is on the board.
	_, err := conn.PublishKind(t.Context(), reviewKind())
	testutil.NoError(t, err)
	boards, err := conn.ListBoards(t.Context(), client.BoardListQuery{})
	testutil.NoError(t, err)
	testutil.Equal(t, len(boards.Boards), 1)
	id := boards.Boards[0].ID
	settings, err := conn.GetBoardSettings(t.Context(), id)
	testutil.NoError(t, err)
	_, err = conn.SetBoardSettings(t.Context(), id, client.BoardSettings{Kinds: append(settings.Kinds, "local/review")})
	testutil.NoError(t, err)

	got = call("hera_board_kinds", `{"cwd":"/wt/kinds"}`)
	testutil.True(t, hasKey(kindKeys(t, got.Content[0].Text), "local/review"))
	testutil.Contains(t, got.Content[0].Text, "Ask Aaron to review a finished change.")
	post := call("hera_board_post", `{"cwd":"/wt/kinds","kind":"local/review","subject":"Review the change","body":"Please look"}`)
	testutil.False(t, post.IsError)
	testutil.Contains(t, post.Content[0].Text, "local/review")
	list := call("hera_board_list", `{"cwd":"/wt/kinds","kind":"local/review"}`)
	testutil.False(t, list.IsError)
	testutil.Contains(t, list.Content[0].Text, "Review the change")

	// Taking a kind off the board hides it and rejects a post with Takk's reason.
	var without []string
	for _, k := range settings.Kinds {
		if k != "fyi" {
			without = append(without, k)
		}
	}
	_, err = conn.SetBoardSettings(t.Context(), id, client.BoardSettings{Kinds: without})
	testutil.NoError(t, err)
	got = call("hera_board_kinds", `{"cwd":"/wt/kinds"}`)
	testutil.False(t, hasKey(kindKeys(t, got.Content[0].Text), "fyi"))
	rejected := call("hera_board_post", `{"cwd":"/wt/kinds","kind":"fyi","subject":"Nope","body":"x"}`)
	testutil.True(t, rejected.IsError)
	testutil.Contains(t, rejected.Content[0].Text, "kind")
	testutil.False(t, rejected.Content[0].Text == "board: invalid item or coordinator")

	// A bad option id is refused with the field and the rule, not a bare error.
	badID := call("hera_board_post", `{"cwd":"/wt/kinds","kind":"decision","subject":"Pick","body":"x","options":[{"id":"not ok","label":"One"},{"id":"B","label":"Two"}]}`)
	testutil.True(t, badID.IsError)
	testutil.Contains(t, badID.Content[0].Text, `option id "not ok": must be 1 to 40`)

	// An unknown custom-shaped kind is rejected by Takk, not silently accepted.
	unknown := call("hera_board_post", `{"cwd":"/wt/kinds","kind":"local/nothing","subject":"Nope","body":"x"}`)
	testutil.True(t, unknown.IsError)
}

func TestHeraBoardKindsDisabledBoard(t *testing.T) {
	s, d := testHeraServer(t)
	s.SetBoardStore(board.Disabled(d))
	seedCoordinator(t, s, d, "off", "/wt/off")
	got := callResult(t, doRequest(t, s, "tools/call", ToolCallParams{Name: "hera_board_kinds", Arguments: json.RawMessage(`{"cwd":"/wt/off"}`)}))
	testutil.True(t, got.IsError)
	testutil.Contains(t, got.Content[0].Text, "[board] enabled = false")
}

const kindsResetMarkerKey = "board.kinds_follow_default_reset"

func TestNewBoardsFollowDefaultKindList(t *testing.T) {
	s, d := testHeraServer(t)
	store, conn := boardtest.Admin(t, d)
	s.SetBoardStore(store)
	seedCoordinator(t, s, d, "follow", "/wt/follow")
	got := callResult(t, doRequest(t, s, "tools/call", ToolCallParams{Name: "hera_board_post", Arguments: json.RawMessage(`{"cwd":"/wt/follow","kind":"task","subject":"T","body":"b","task":{"state":"pending"}}`)}))
	testutil.False(t, got.IsError)
	boards, err := conn.ListBoards(t.Context(), client.BoardListQuery{})
	testutil.NoError(t, err)
	testutil.Equal(t, len(boards.Boards), 1)
	settings, err := conn.GetBoardSettings(t.Context(), boards.Boards[0].ID)
	testutil.NoError(t, err)
	testutil.True(t, settings.FollowsDefault) // Argus wrote no explicit list
	testutil.True(t, hasKey(settings.Kinds, board.TaskKind))
}

func TestReconcileKindListsResetsOnlyLegacyBoards(t *testing.T) {
	_, d := testHeraServer(t)
	store, conn := boardtest.Admin(t, d)
	mk := func(key string, kinds []string) int64 {
		b, err := conn.CreateBoard(t.Context(), client.CreateBoardRequest{Name: key, ExternalKey: key})
		testutil.NoError(t, err)
		if kinds != nil {
			_, err = conn.SetBoardSettings(t.Context(), b.ID, client.BoardSettings{Kinds: kinds})
			testutil.NoError(t, err)
		}
		return b.ID
	}
	legacy := mk("argus:role:101", []string{"decision", "fyi", "action", "todo", "argus/task"})
	pinned := mk("argus:role:102", []string{"decision", "argus/task"})
	following := mk("argus:role:103", nil)
	foreign := mk("other:board:1", []string{"decision", "fyi", "action", "todo", "argus/task"})
	follows := func(id int64) bool {
		s, err := conn.GetBoardSettings(t.Context(), id)
		testutil.NoError(t, err)
		return s.FollowsDefault
	}
	testutil.False(t, follows(legacy))

	res, err := board.ReconcileKindLists(t.Context(), store)
	testutil.NoError(t, err)
	testutil.Equal(t, res.Reset, 1)
	testutil.Equal(t, res.Pinned, 1)
	testutil.Equal(t, res.Following, 1)
	testutil.Equal(t, res.Failed, 0)
	testutil.True(t, follows(legacy))
	testutil.False(t, follows(pinned))
	testutil.True(t, follows(following))
	testutil.False(t, follows(foreign)) // not an Argus board: untouched
	marker, err := d.GetConfigValue(kindsResetMarkerKey)
	testutil.NoError(t, err)
	testutil.Equal(t, marker, "done")
	// The reset board still offers the task kind (it is in the default list).
	kinds, err := conn.ListKinds(t.Context(), legacy)
	testutil.NoError(t, err)
	keys := make([]string, 0, len(kinds.Kinds))
	for _, k := range kinds.Kinds {
		keys = append(keys, k.Key)
	}
	testutil.True(t, hasKey(keys, "argus/task"))

	// Recorded: a second pass does nothing.
	again, err := board.ReconcileKindLists(t.Context(), store)
	testutil.NoError(t, err)
	testutil.True(t, again.Skipped)

	// Safe to rerun after a partial failure: with the marker cleared, finished
	// boards count as following and nothing is reset twice.
	testutil.NoError(t, d.SetConfigValue(kindsResetMarkerKey, ""))
	rerun, err := board.ReconcileKindLists(t.Context(), store)
	testutil.NoError(t, err)
	testutil.Equal(t, rerun.Reset, 0)
	testutil.Equal(t, rerun.Following, 2)
	testutil.Equal(t, rerun.Pinned, 1)
}

func TestReconcileKindListsSkippedWhenDisabledOrUnavailable(t *testing.T) {
	_, d := testHeraServer(t)
	res, err := board.ReconcileKindLists(t.Context(), board.Disabled(d))
	testutil.NoError(t, err)
	testutil.True(t, res.Skipped)
	marker, _ := d.GetConfigValue(kindsResetMarkerKey)
	testutil.Equal(t, marker, "")

	store, listener := boardtest.Takk(t, d)
	listener.Close()
	_, err = board.ReconcileKindLists(t.Context(), store)
	testutil.True(t, err != nil)
	marker, _ = d.GetConfigValue(kindsResetMarkerKey)
	testutil.Equal(t, marker, "") // not recorded, so the next start retries
}
