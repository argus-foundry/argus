package board

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func TestNoticeFallbackForOversizedOpenSummary(t *testing.T) {
	var oversized atomic.Pointer[client.Snapshot]
	s, role := takkFixture(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if snapshot := oversized.Load(); snapshot != nil && r.Method == http.MethodGet && r.URL.Path == "/api/v1/boards/1/items" {
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(snapshot); err != nil {
					t.Errorf("serve oversized snapshot: %v", err)
				}
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	decision, err := s.PostHeraBoardItem(role, "decision", "Decide", "")
	testutil.NoError(t, err)
	_, err = s.AnswerHeraBoardItems(role, []db.HeraBoardAnswer{{
		ItemID: decision.ID, ExpectedUpdatedAt: decision.UpdatedAt, Choice: "other", Note: "Proceed.",
	}})
	testutil.NoError(t, err)
	todo, err := s.PostHeraBoardItem(role, "todo", "Follow up", "")
	testutil.NoError(t, err)
	testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, todo.ID, "done", "Finished."))

	snapshot := &client.Snapshot{}
	for index := range 4000 {
		snapshot.Items = append(snapshot.Items, client.Item{ID: 10000000000000000 + int64(index), Kind: "decision"})
	}
	oversized.Store(snapshot)
	testutil.NoError(t, s.DrainNotices(t.Context()))
	mail, err := s.database.HeraInbox(role)
	testutil.NoError(t, err)
	if len(mail) != 2 {
		t.Fatalf("expected fallback and later work notice, got %d messages", len(mail))
	}
	testutil.Equal(t, mail[0].Body, fmt.Sprintf("Aaron responded on board item #%d; see hera_board_list", decision.ID))
	testutil.Contains(t, mail[1].Body, "Finished.")
	pending, err := s.client.Inbox(t.Context(), client.InboxQuery{})
	testutil.NoError(t, err)
	testutil.Equal(t, len(pending.Notices), 0)
}

func humanClient(t *testing.T, conn *client.Client, listener *httptest.Server, boardID int64) *client.Client {
	t.Helper()
	testutil.NoError(t, conn.SetMembership(t.Context(), boardID, humanPrincipal, true))
	ticket, err := conn.CreateHumanTicket(t.Context(), client.HumanTicketRequest{PrincipalID: humanPrincipal, BoardIDs: []int64{boardID}})
	testutil.NoError(t, err)
	jar, err := cookiejar.New(nil)
	testutil.NoError(t, err)
	browser, err := client.New(listener.URL, "", &http.Client{Jar: jar})
	testutil.NoError(t, err)
	_, err = browser.ExchangeHumanTicket(t.Context(), ticket.Ticket)
	testutil.NoError(t, err)
	session, err := browser.CurrentHumanSession(t.Context())
	testutil.NoError(t, err)
	return browser.WithCSRF(session.CSRF)
}

func TestNoticeGoldenAndReplay(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	role := coordinator(t, database, "notice-test")
	conn, listener := embeddedClient(t)
	takk, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)

	sqlite := sqliteStore{database}
	structure := &db.HeraBoardStructure{Options: []db.HeraBoardOption{
		{ID: "a", Label: "Option A"}, {ID: "b", Label: "Option B"},
	}, Recommended: "a"}
	var sqliteItem, takkItem *db.HeraBoardItem
	for _, store := range []Store{sqlite, takk} {
		i, err := store.PostHeraBoardItem(role, "decision", "Which option?", "", structure)
		testutil.NoError(t, err)
		_, err = store.PostHeraBoardItem(role, "decision", "Another question", "")
		testutil.NoError(t, err)
		_, err = store.PostHeraBoardItem(role, "fyi", "Other FYI", "")
		testutil.NoError(t, err)
		if store == sqlite {
			sqliteItem = i
		} else {
			takkItem = i
		}
	}
	testutil.Equal(t, takkItem.ID, sqliteItem.ID)
	_, err = sqlite.AnswerHeraBoardItems(role, []db.HeraBoardAnswer{{
		ActionID: "decision-1", ItemID: sqliteItem.ID, ExpectedUpdatedAt: sqliteItem.UpdatedAt,
		Choice: "a", Note: "Proceed.",
	}})
	testutil.NoError(t, err)
	b, err := takk.roleBoard(t.Context(), role, false)
	testutil.NoError(t, err)
	human := humanClient(t, conn, listener, b.ID)
	item, err := conn.GetItem(t.Context(), takkItem.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, item.Assignee, administrator)
	result, err := human.Respond(t.Context(), b.ID, []client.Response{{
		ActionID: "decision-1", ItemID: item.ID, ExpectedRevision: item.Revision,
		Action: "answer", Choice: "a", Note: "Proceed.",
	}})
	testutil.NoError(t, err)
	testutil.Equal(t, result.Results[0].Outcome, "resolved")
	inbox, err := conn.Inbox(t.Context(), client.InboxQuery{})
	testutil.NoError(t, err)
	testutil.Equal(t, len(inbox.Notices), 1)
	notice := inbox.Notices[0]
	messages, err := takk.renderNotice(t.Context(), role, b, notice)
	testutil.NoError(t, err)
	testutil.Equal(t, len(messages), 1)
	const golden = "Aaron answered 1 board decisions. Act on these; each is already resolved.\n\n#1 Which option?\n  Choice: Option A (the recommendation)\n  Note: Proceed.\n\nStill open: #2\nStill open FYIs: #3"
	testutil.Equal(t, messages[0].Body, golden)

	// This is the persisted state after a crash between the local transaction
	// and the remote acknowledgment.
	testutil.NoError(t, database.InsertTakkBoardNotice(role, notice.ID, notice.At, messages))
	testutil.NoError(t, takk.DrainNotices(t.Context()))
	testutil.NoError(t, takk.DrainNotices(t.Context()))
	inbox, err = conn.Inbox(t.Context(), client.InboxQuery{})
	testutil.NoError(t, err)
	testutil.Equal(t, len(inbox.Notices), 0)
	mail, err := database.HeraInbox(role)
	testutil.NoError(t, err)
	testutil.Equal(t, len(mail), 2)
	testutil.Equal(t, mail[0].Body, golden)
	testutil.Equal(t, mail[1].Body, mail[0].Body)
	testutil.Equal(t, mail[1].Tldr, mail[0].Tldr)
	testutil.Equal(t, mail[1].SenderName("coord"), "Aaron (board)")
}
