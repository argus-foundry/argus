package hera

import (
	"errors"
	"fmt"
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardSurvivesRecycle(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		d, err := db.OpenInMemory()
		testutil.NoError(t, err)
		t.Cleanup(func() { _ = d.Close() })
		store := boardtest.Open(t, d, backend)
		_, _, role := seedRecycleCoordinator(t, d, "board", "/wt/board", "branch", "mission")
		i, err := store.PostHeraBoardItem(role.ID, "decision", "Choose", "body")
		testutil.NoError(t, err)
		prompt, err := BuildRecycleSeedPrompt(d, role.ID, "", store)
		testutil.NoError(t, err)
		testutil.Contains(t, prompt, fmt.Sprintf("#%d [decision] Choose", i.ID))
		items, err := store.ListHeraBoardItems(role.ID, false)
		testutil.NoError(t, err)
		testutil.Equal(t, items[0].Read, false)
		testutil.NoError(t, store.ResolveHeraBoardItem(role.ID, i.ID, "agent", "done"))
		testutil.Contains(t, BoardSummary(store, role), "no open items")
	})
}

type failedBoardReader struct{}

func (failedBoardReader) ListHeraBoardItems(int64, bool) ([]*db.HeraBoardItem, error) {
	return nil, errors.New("unavailable")
}

func TestBoardSummaryFallbacks(t *testing.T) {
	coord := &db.HeraRole{Kind: db.HeraKindCoordinator}
	testutil.Equal(t, BoardSummary(struct{}{}, coord), "")
	testutil.Contains(t, BoardSummary(failedBoardReader{}, coord), "hera_board_list")
	testutil.Equal(t, BoardSummary(failedBoardReader{}, &db.HeraRole{Kind: db.HeraKindWorker}), "")
}

func TestBoardSummaryAnnotationGuidance(t *testing.T) {
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	for _, store := range []any{d, failedBoardReader{}} {
		t.Run(fmt.Sprintf("%T", store), func(t *testing.T) {
			got := BoardSummary(store, &db.HeraRole{Kind: db.HeraKindCoordinator})
			for _, rule := range []string{"address every annotation", "COMMENT", "DELETION", "suggestion", "fyi-actions", "comment-only decisions remain open"} {
				testutil.Contains(t, got, rule)
			}
		})
	}
}

type failedBoardOutbox struct{}

func (failedBoardOutbox) PendingHeraBoardNotices() ([]*db.HeraMessage, error) {
	return nil, errors.New("unavailable")
}

func TestBoardNoticeOutboxFailure(t *testing.T) {
	// No service may be called when the outbox query fails.
	DeliverBoardNotices(failedBoardOutbox{}, nil)
}
