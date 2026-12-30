package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// assistantHook records the last request a fake webhook received.
type assistantHook struct {
	auth   string
	body   map[string]any
	status int
}

func assistantServer(t *testing.T, secret string) (*Server, *assistantHook) {
	t.Helper()
	hook := &assistantHook{status: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hook.auth = r.Header.Get("Authorization")
		hook.body = nil
		_ = json.NewDecoder(r.Body).Decode(&hook.body)
		w.WriteHeader(hook.status)
	}))
	t.Cleanup(srv.Close)
	s, tasks, _, _ := testServerWithMessaging()
	tasks.tasks = append(tasks.tasks, &model.Task{ID: "asst1", Name: "fix-thing", Project: "argus", Branch: "argus/fix", Worktree: "/tmp/wt-asst"})
	s.SetAssistants(&fakeTodoConfigStore{cfg: config.Config{Assistants: config.AssistantsConfig{
		Default: "lumi",
		Targets: map[string]config.AssistantTarget{"lumi": {WebhookURL: srv.URL, Secret: secret}},
	}}})
	return s, hook
}

func callAssistant(t *testing.T, s *Server, args map[string]any) (string, bool) {
	t.Helper()
	resp := doRequest(t, s, "tools/call", map[string]any{"name": "assistant_note_send", "arguments": args})
	testutil.NoError(t, respErr(resp))
	raw, err := json.Marshal(resp.Result)
	testutil.NoError(t, err)
	var res ToolCallResult
	testutil.NoError(t, json.Unmarshal(raw, &res))
	return res.Content[0].Text, res.IsError
}

func listsAssistantTool(t *testing.T, s *Server) bool {
	t.Helper()
	raw, err := json.Marshal(doRequest(t, s, "tools/list", nil).Result)
	testutil.NoError(t, err)
	return strings.Contains(string(raw), `"assistant_note_send"`)
}

func TestAssistantNoteSend(t *testing.T) {
	s, hook := assistantServer(t, "fake-token")
	testutil.True(t, listsAssistantTool(t, s))

	t.Run("task metadata and default", func(t *testing.T) {
		text, isErr := callAssistant(t, s, map[string]any{"message": "done", "id": "asst1", "title": "T", "category": "c", "links": []string{"https://example.invalid"}})
		testutil.True(t, !isErr)
		testutil.Contains(t, text, `"lumi"`)
		testutil.Equal(t, hook.auth, "Bearer fake-token")
		for k, want := range map[string]any{"agent": "lumi", "message": "done", "project": "argus", "task_id": "asst1",
			"task_name": "fix-thing", "branch": "argus/fix", "status": "pending", "title": "T", "category": "c"} {
			testutil.Equal(t, hook.body[k], want)
		}
		testutil.True(t, hook.body["timestamp"] != "")
	})

	t.Run("fallback forwards agent; unmatched cwd omits metadata", func(t *testing.T) {
		_, isErr := callAssistant(t, s, map[string]any{"message": "m", "agent": "grok", "cwd": "/nowhere"})
		testutil.True(t, !isErr)
		testutil.Equal(t, hook.body["agent"], any("grok"))
		_, has := hook.body["task_id"]
		testutil.True(t, !has)
	})

	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing message", map[string]any{}, "message is required"},
		{"unknown id", map[string]any{"message": "m", "id": "nope"}, "task not found"},
		{"too large", map[string]any{"message": strings.Repeat("a", maxAssistantMessageBytes+1)}, "exceeds"},
		{"long title", map[string]any{"message": "m", "title": strings.Repeat("a", 201)}, "characters"},
		{"too many links", map[string]any{"message": "m", "links": make([]string, 21)}, "entries"},
		{"blank link", map[string]any{"message": "m", "links": []string{" "}}, "non-empty"},
		{"links not array", map[string]any{"message": "m", "links": "x"}, "invalid arguments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, isErr := callAssistant(t, s, tc.args)
			testutil.True(t, isErr)
			testutil.Contains(t, text, tc.want)
		})
	}

	t.Run("non-2xx", func(t *testing.T) {
		hook.status = http.StatusBadGateway
		text, isErr := callAssistant(t, s, map[string]any{"message": "m"})
		testutil.True(t, isErr)
		testutil.Contains(t, text, "HTTP 502")
	})
}

func TestAssistantNoteSend_SecretReference(t *testing.T) {
	t.Setenv("ARGUS_TEST_ASSISTANT_TOKEN", "fake-from-env")
	s, hook := assistantServer(t, "env://ARGUS_TEST_ASSISTANT_TOKEN")
	_, isErr := callAssistant(t, s, map[string]any{"message": "m"})
	testutil.True(t, !isErr)
	testutil.Equal(t, hook.auth, "Bearer fake-from-env")

	s, _ = assistantServer(t, "env://ARGUS_TEST_ASSISTANT_UNSET")
	text, isErr := callAssistant(t, s, map[string]any{"message": "m"})
	testutil.True(t, isErr)
	testutil.Contains(t, text, "could not resolve")
}

func TestAssistantNoteSend_Unconfigured(t *testing.T) {
	s := testServer()
	testutil.True(t, !listsAssistantTool(t, s))
	text, isErr := callAssistant(t, s, map[string]any{"message": "m"})
	testutil.True(t, isErr)
	testutil.Contains(t, text, "no assistant webhook is configured")
}
