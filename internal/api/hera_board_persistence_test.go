package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardPersistenceFailures(t *testing.T) {
	for _, op := range []struct{ method, action string }{{"PUT", "defer"}, {"PUT", "read-state"}, {"POST", "dismiss"}} {
		t.Run(op.action, func(t *testing.T) {
			s, d, c, _, _ := boardRESTFixture(t)
			var reject atomic.Bool
			store := boardtest.TakkForTUI(t, d, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if reject.Load() && (r.Method == http.MethodPatch || r.Method == http.MethodPost) {
						http.Error(w, "write failed", http.StatusServiceUnavailable)
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			s.SetBoardStore(store)
			item, err := store.PostHeraBoardItem(c.ID, "decision", "Pick", "original body")
			testutil.NoError(t, err)
			sink := &boardSink{}
			prev := events.SetSink(sink)
			t.Cleanup(func() { events.SetSink(prev) })
			reject.Store(true)
			body := fmt.Sprintf(`{"deferred":true,"read":true,"expected_updated_at":%q,"note":"stop"}`, ts(item.UpdatedAt))
			rr := doBoard(s, op.method, fmt.Sprintf("/api/hera/roles/%d/board/%d/%s", c.ID, item.ID, op.action), body)
			testutil.Equal(t, rr.Code, 503)
			testutil.Equal(t, codeOf(t, rr), "board_write_failed")
			testutil.Equal(t, sink.count(), 0)
			rows, err := store.ListHeraBoardItems(c.ID, true)
			testutil.NoError(t, err)
			testutil.DeepEqual(t, rows, []*db.HeraBoardItem{item})
			boardtest.Drain(t, store)
			testutil.Equal(t, len(mustMsgs(t, d, c.ID)), 0)
		})
	}
}

func TestBoardMutationFullItem(t *testing.T) {
	s, _, c, _, expected := boardRESTFixture(t)
	for _, tc := range []struct {
		name, method, action string
		read                 bool
	}{
		{"read", "PUT", "read-state", true},
		{"unread", "PUT", "read-state", false},
		{"dismiss", "POST", "dismiss", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"read":%t,"expected_updated_at":%q,"note":"original note"}`, tc.read, ts(expected.UpdatedAt))
			rr := doBoard(s, tc.method, fmt.Sprintf("/api/hera/roles/%d/board/%d/%s", c.ID, expected.ID, tc.action), body)
			testutil.Equal(t, rr.Code, 200)
			var response struct {
				Item   db.HeraBoardItem `json:"item"`
				Unread int              `json:"unread_count"`
			}
			testutil.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
			testutil.Equal(t, response.Item.ID, expected.ID)
			testutil.Equal(t, response.Item.RoleID, c.ID)
			testutil.Equal(t, response.Item.Kind, expected.Kind)
			testutil.Equal(t, response.Item.Subject, expected.Subject)
			testutil.Equal(t, response.Item.Body, expected.Body)
			testutil.Equal(t, response.Item.CreatedAt.Equal(expected.CreatedAt), true)
			testutil.Equal(t, response.Item.Read, tc.read)
			testutil.Equal(t, response.Item.Resolved, tc.action == "dismiss")
			if tc.action == "dismiss" {
				testutil.Equal(t, response.Item.ResolvedBy, "human")
				testutil.Equal(t, response.Item.ResolutionNote, "original note")
				stored, err := s.board.ListHeraBoardItems(c.ID, true)
				testutil.NoError(t, err)
				testutil.Equal(t, response.Item.UpdatedAt.Equal(stored[0].UpdatedAt), true)
				testutil.Equal(t, response.Item.UpdatedAt.Before(expected.UpdatedAt), false)
				testutil.Equal(t, response.Unread, 0)
			} else {
				testutil.Equal(t, response.Item.ResolvedBy, "")
				testutil.Equal(t, response.Item.ResolutionNote, "")
				testutil.Equal(t, response.Item.UpdatedAt.Equal(expected.UpdatedAt), true)
				wantUnread := 1
				if tc.read {
					wantUnread = 0
				}
				testutil.Equal(t, response.Unread, wantUnread)
			}
		})
	}
}
