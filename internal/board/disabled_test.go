package board

import (
	"errors"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDisabledStore(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })

	off := false
	store := ForServer(t.Context(), database, config.BoardConfig{Enabled: &off, URL: "http://127.0.0.1:1"}, nil)
	testutil.True(t, IsDisabled(store))
	testutil.Equal(t, IsDisabled(Unavailable(database, ErrBoardUnavailable)), false)

	_, err = store.ListHeraBoardItems(1, false)
	testutil.ErrorIs(t, err, ErrBoardDisabled)
	testutil.ErrorIs(t, err, ErrBoardUnavailable) // every existing degrade path still applies
	testutil.Contains(t, err.Error(), "[board] enabled = false")
	testutil.Equal(t, errors.Is(ErrBoardUnavailable, ErrBoardDisabled), false)

	_, _, err = store.HeraBoardRailUnread(1)
	testutil.ErrorIs(t, err, ErrBoardDisabled)
}

func TestWatchNoticesIdlesWhenDisabled(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	done := make(chan struct{})
	go func() {
		WatchNotices(t.Context(), Disabled(database), time.Millisecond)
		close(done)
	}()
	select {
	case <-done: // returns at once rather than ticking
	case <-time.After(2 * time.Second):
		t.Fatal("WatchNotices kept running for a disabled board")
	}
}
