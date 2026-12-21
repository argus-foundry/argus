package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestHeraBoardReplyImages(t *testing.T) {
	for _, kind := range []string{"decision", "fyi", "action", "todo"} {
		t.Run(kind, func(t *testing.T) {
			testHeraBoardReplyImages(t, kind)
		})
	}
}

func testHeraBoardReplyImages(t *testing.T, kind string) {
	t.Helper()
	s, d := testHeraServer(t)
	store := boardtest.TakkForTUI(t, d, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.URL.Path, "/receipts/") {
				next.ServeHTTP(w, r)
				return
			}
			if strings.Contains(r.URL.Path, "/attachments/") {
				if strings.HasSuffix(r.URL.Path, "/screen") && r.URL.Query().Get("variant") == "agent" {
					w.Header().Set("Content-Type", "image/jpeg")
					_, _ = w.Write([]byte("agent image"))
				} else {
					http.NotFound(w, r)
				}
				return
			}
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)
			if rec.Code != http.StatusOK {
				w.Header().Set("Content-Type", rec.Header().Get("Content-Type"))
				w.WriteHeader(rec.Code)
				_, _ = w.Write(rec.Body.Bytes())
				return
			}
			var receipt map[string]json.RawMessage
			testutil.NoError(t, json.Unmarshal(rec.Body.Bytes(), &receipt))
			receipt["attachments"] = json.RawMessage(`[
				{"id":"deleted","media_type":"image/png","size":123},
				{"id":"screen","media_type":"image/png","size":456}
			]`)
			w.Header().Set("Content-Type", "application/json")
			testutil.NoError(t, json.NewEncoder(w).Encode(receipt))
		})
	})
	s.SetBoardStore(store)
	task := seedCoordinator(t, s, d, "board", "/wt/images")
	b, err := d.HeraLiveBindingByTask(task.ID)
	testutil.NoError(t, err)
	var metadata db.HeraBoardMetadataPatch
	if kind == "action" {
		blocking := true
		metadata.Blocking = &blocking
	}
	i, err := store.PostHeraBoardItemWithMetadata(b.RoleID, kind, "Choose", "body", metadata)
	testutil.NoError(t, err)
	const note = "See screenshot."
	switch kind {
	case "decision":
		_, err = store.AnswerHeraBoardItems(b.RoleID, []db.HeraBoardAnswer{{
			ItemID: i.ID, ExpectedUpdatedAt: i.UpdatedAt, Choice: "other", Note: note,
		}})
	case "fyi":
		_, err = store.FYIHeraBoardItems(b.RoleID, []db.HeraBoardFYIAction{{
			ItemID: i.ID, ExpectedUpdatedAt: i.UpdatedAt, ActionID: "fyi-image", Action: "comment", Note: note,
		}})
	default:
		err = store.ResolveHeraBoardWorkItem(b.RoleID, i.ID, "done", note)
	}
	testutil.NoError(t, err)
	if kind == "fyi" {
		receipt, err := store.HeraBoardFYIReceipt(b.RoleID, "fyi-image")
		testutil.NoError(t, err)
		payload, err := json.Marshal(receipt)
		testutil.NoError(t, err)
		testutil.Contains(t, string(payload), `"attachment_id":"screen"`)
		testutil.Contains(t, string(payload), `"media_type":"image/png","size":456`)
	}
	boardtest.Drain(t, store)
	msgs, err := d.HeraInbox(b.RoleID)
	testutil.NoError(t, err)
	if len(msgs) != 1 {
		t.Fatalf("expected one board notice, got %+v", msgs)
	}
	seedCoordinator(t, s, d, "other", "/wt/other")
	args, err := json.Marshal(map[string]any{"cwd": "/wt/other", "ids": []int64{msgs[0].ID}})
	testutil.NoError(t, err)
	denied := callResult(t, doRequest(t, s, "tools/call", ToolCallParams{Name: "hera_get_messages", Arguments: args}))
	testutil.Equal(t, len(denied.Content), 1)
	testutil.Contains(t, denied.Content[0].Text, "access denied")

	for _, tool := range []string{"hera_inbox", "hera_get_messages"} {
		t.Run(tool, func(t *testing.T) {
			args, err := json.Marshal(map[string]any{"cwd": "/wt/images", "ids": []int64{msgs[0].ID}})
			testutil.NoError(t, err)
			got := callResult(t, doRequest(t, s, "tools/call", ToolCallParams{Name: tool, Arguments: args}))
			testutil.False(t, got.IsError)
			if len(got.Content) != 4 {
				t.Fatalf("expected four content blocks, got %+v", got.Content)
			}
			testutil.Contains(t, got.Content[0].Text, note)
			testutil.Contains(t, got.Content[0].Text, "[image attached]")
			testutil.Contains(t, got.Content[1].Text, "image/png, 123 bytes")
			testutil.Contains(t, got.Content[1].Text, "unavailable")
			testutil.Contains(t, got.Content[2].Text, "image/png, 456 bytes")
			image, err := json.Marshal(got.Content[3])
			testutil.NoError(t, err)
			testutil.Equal(t, string(image), `{"type":"image","data":"YWdlbnQgaW1hZ2U=","mimeType":"image/jpeg"}`)
		})
	}
}
