package db

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestTakkNoticeBatchDedupesBeforeAndAfterRead(t *testing.T) {
	d := heraTestDB(t)
	role := mkRole(t, d, mkOrch(t, d, "notice replay").ID, "coord", HeraKindCoordinator)
	now := time.Now()
	batch := []HeraMessage{{Body: "First feedback", Tldr: "First"}, {Body: "Second feedback", Tldr: "Second"}}
	testutil.ErrorIs(t, d.InsertTakkBoardNotice(role.ID, 0, now, batch), ErrHeraBoardInvalid)
	testutil.Error(t, d.InsertTakkBoardNotice(9999, 23, now, batch))
	found, err := d.HasTakkBoardNotice(23)
	testutil.NoError(t, err)
	testutil.False(t, found)
	testutil.NoError(t, d.InsertTakkBoardNotice(role.ID, 23, now, batch))
	testutil.NoError(t, d.InsertTakkBoardNotice(role.ID, 23, now, batch))
	messages, err := d.HeraInbox(role.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(messages), 2)
	testutil.Equal(t, messages[0].Body, batch[0].Body)
	testutil.Equal(t, messages[1].Body, batch[1].Body)
	for _, message := range messages {
		count, err := d.MarkHeraMessagesRead(role.ID, []int64{message.ID})
		testutil.NoError(t, err)
		testutil.Equal(t, count, 1)
	}
	found, err = d.HasTakkBoardNotice(23)
	testutil.NoError(t, err)
	testutil.True(t, found)
	testutil.NoError(t, d.InsertTakkBoardNotice(role.ID, 23, now, batch))
	unread, err := d.HeraInbox(role.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(unread), 0)
}
