package boardhint

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

// Rows shaped like a Codex rollout's.
func row(m float64, typ string, payload map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"timestamp": ago(m).Format(time.RFC3339Nano), "type": typ, "payload": payload})
	return string(raw)
}

func event(m float64, typ string) string { return row(m, "event_msg", map[string]any{"type": typ}) }

func item(m float64, it map[string]any) string {
	return row(m, "event_msg", map[string]any{"type": "item_completed", "item": it})
}

func user(m float64, text string) string {
	return item(m, map[string]any{"type": "UserMessage", "content": []any{map[string]any{"type": "text", "text": text}}})
}

func says(m float64, text string) string {
	return item(m, map[string]any{"type": "AgentMessage", "content": []any{map[string]any{"type": "Text", "text": text}}})
}

func mcp(m float64, tool, status string, isError bool) string {
	return item(m, map[string]any{"type": "McpToolCall", "server": "argus", "tool": tool, "status": status,
		"arguments": map[string]any{}, "result": map[string]any{"isError": isError}})
}

func command(m float64) string {
	return item(m, map[string]any{"type": "CommandExecution", "status": "completed"})
}

func call(m float64, name, id, args string) string {
	return row(m, "response_item", map[string]any{"type": "function_call", "name": name, "call_id": id, "arguments": args})
}

func output(m float64, id, out string) string {
	return row(m, "response_item", map[string]any{"type": "function_call_output", "call_id": id, "output": out})
}

func read(t *testing.T, rows ...string) History {
	t.Helper()
	s := strings.Join(rows, "\n") + "\n"
	h, err := ReadCodex(strings.NewReader(s), int64(len(s)))
	testutil.NoError(t, err)
	return h
}

const doorbell = "[hera from coord] msg #1 — check · read: hera_inbox"

func TestReadCodex(t *testing.T) {
	asked := []string{user(9, "fix it"), says(8, "I can merge. Merge it now?")}
	t.Run("unanswered question survives a doorbell", func(t *testing.T) {
		h := read(t, append(asked, user(1, doorbell))...)
		testutil.Equal(t, h.Question, "Merge it now?")
		testutil.True(t, h.AwaySince.Equal(ago(9)))
		testutil.False(t, h.Running)
	})
	t.Run("the person answering clears it", func(t *testing.T) {
		h := read(t, append(asked, user(2, "yes"))...)
		testutil.Equal(t, h.Question, "")
		testutil.True(t, h.AwaySince.Equal(ago(2)))
	})
	t.Run("a later reply replaces it", func(t *testing.T) {
		h := read(t, append(asked, user(2, doorbell), says(1, "Build passed."))...)
		testutil.Equal(t, h.Question, "")
		testutil.Equal(t, h.AutomatedTurns, 1)
	})
	t.Run("narration before a command is not the reply", func(t *testing.T) {
		testutil.Equal(t, read(t, user(9, "go"), says(8, "Is it there?"), command(7)).Question, "")
		testutil.Equal(t, read(t, user(9, "go"), says(8, "Is it there?"), mcp(7, "hera_inbox", "completed", false)).Question, "")
	})
	t.Run("counts automated turns and one hint per streak", func(t *testing.T) {
		h := read(t, user(30, "go"), says(29, "Started."),
			user(20, doorbell), command(20),
			user(10, doorbell+" (Consider using the Argus board if it makes sense to do so. x)"), says(10, "Noted."))
		testutil.Equal(t, h.AutomatedTurns, 2)
		testutil.True(t, h.Hinted)
	})
	t.Run("board writes", func(t *testing.T) {
		testutil.True(t, read(t, user(9, "go"), mcp(8, "hera_board_post", "completed", false)).Posted)
		testutil.True(t, read(t, user(9, "go"), mcp(8, "hera_board_update", "completed", false)).Posted)
		testutil.False(t, read(t, user(9, "go"), mcp(8, "hera_board_post", "completed", true)).Posted)
		testutil.False(t, read(t, user(9, "go"), mcp(8, "hera_board_post", "failed", false)).Posted)
		testutil.False(t, read(t, user(9, "go"), mcp(8, "hera_board_list", "completed", false)).Posted)
		testutil.False(t, read(t, mcp(9, "hera_board_post", "completed", false), user(8, "go")).Posted)
	})
	t.Run("turn state", func(t *testing.T) {
		testutil.True(t, read(t, event(2, "task_started")).Running)
		testutil.False(t, read(t, event(2, "task_started"), event(1, "task_complete")).Running)
	})
	t.Run("interrupt is the person", func(t *testing.T) {
		h := read(t, asked[0], asked[1], row(2, "event_msg", map[string]any{"type": "turn_aborted", "reason": "interrupted"}))
		testutil.Equal(t, h.Question, "")
		testutil.True(t, h.AwaySince.Equal(ago(2)))
	})
	t.Run("question tool", func(t *testing.T) {
		start := []string{user(9, "go"), call(8, "request_user_input", "q1", `{"questions":[{"question":"Which DB?"}]}`)}
		testutil.Equal(t, read(t, start...).Question, "Which DB?")
		testutil.Equal(t, read(t, append(start, output(7, "q1", `{"answers":{"db":"sqlite"}}`))...).Question, "")
		async := call(8, "request_user_input_async", "q2", `{"questions":[{"title":"Ship it?"}]}`)
		testutil.Equal(t, read(t, user(9, "go"), async, output(7, "q2", `{"accepted":true}`), command(6)).Question, "Ship it?")
		testutil.Equal(t, read(t, call(8, "request_user_input", "q3", `not json`)).Question, "")
	})
	t.Run("no person message ages from the first row", func(t *testing.T) {
		h := read(t, user(40, "[argus] timer"), "not json", says(39, "ok"))
		testutil.True(t, h.AwaySince.Equal(ago(40)))
		testutil.Equal(t, h.AutomatedTurns, 1)
	})
	t.Run("empty", func(t *testing.T) {
		h, err := ReadCodex(strings.NewReader(""), 0)
		testutil.NoError(t, err)
		testutil.True(t, h.AwaySince.IsZero())
	})
}

func TestReadCodexReadsOnlyTheTail(t *testing.T) {
	s := user(30, "go") + "\n" + strings.Repeat("x", codexTail) + "\n" + user(1, doorbell) + "\n" + says(1, "Merge?") + "\n"
	h, err := ReadCodex(strings.NewReader(s), int64(len(s)))
	testutil.NoError(t, err)
	testutil.Equal(t, h.Question, "Merge?")
	testutil.True(t, h.AwaySince.Equal(ago(1)))
}
