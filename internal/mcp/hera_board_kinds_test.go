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
