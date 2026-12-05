package db

import (
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestHeraMessagesPageForTask(t *testing.T) {
	d := heraTestDB(t)
	o := mkOrch(t, d, "orch")
	coord := mkRole(t, d, o.ID, "coord", HeraKindCoordinator)
	w := mkRole(t, d, o.ID, "w", HeraKindWorker)
	_, err := d.CreateHeraBinding(CreateHeraBindingInput{RoleID: w.ID, ArgusTaskID: "t1", WorktreePath: "/wt"})
	testutil.NoError(t, err)

	t.Run("empty", func(t *testing.T) {
		msgs, more, err := d.HeraMessagesPageForTask("t1", 10, 0)
		testutil.NoError(t, err)
		testutil.Equal(t, len(msgs), 0)
		testutil.Equal(t, more, false)
	})

	var ids []int64
	for i := 0; i < 5; i++ {
		ids = append(ids, mkMsg(t, d, coord.ID, w.ID, "b", "t", nil).ID)
	}
	_, err = d.conn.Exec(`UPDATE hera_messages SET sent_at='2026-01-01T00:00:00Z'`)
	testutil.NoError(t, err)
	before := snapshotMsgState(t, d)

	t.Run("pages are stable by id despite identical timestamps", func(t *testing.T) {
		p1, more, err := d.HeraMessagesPageForTask("t1", 2, 0)
		testutil.NoError(t, err)
		testutil.Equal(t, more, true)
		testutil.DeepEqual(t, []int64{p1[0].ID, p1[1].ID}, ids[3:5])
		p2, more, err := d.HeraMessagesPageForTask("t1", 2, p1[0].ID)
		testutil.NoError(t, err)
		testutil.Equal(t, more, true)
		testutil.DeepEqual(t, []int64{p2[0].ID, p2[1].ID}, ids[1:3])
		p3, more, err := d.HeraMessagesPageForTask("t1", 2, p2[0].ID)
		testutil.NoError(t, err)
		testutil.Equal(t, more, false)
		testutil.DeepEqual(t, []int64{p3[0].ID}, ids[0:1])
	})
	t.Run("exact fit has no more", func(t *testing.T) {
		_, more, err := d.HeraMessagesPageForTask("t1", 5, 0)
		testutil.NoError(t, err)
		testutil.Equal(t, more, false)
	})
	t.Run("never mutates read or delivery state", func(t *testing.T) {
		testutil.Equal(t, snapshotMsgState(t, d), before)
		n, _ := d.HeraInbox(w.ID)
		testutil.Equal(t, len(n), 5)
	})
}

func snapshotMsgState(t *testing.T, d *DB) string {
	t.Helper()
	rows, err := d.conn.Query(`SELECT id, COALESCE(read_at,''), delivery_mode, COALESCE(delivered_at,'') FROM hera_messages ORDER BY id`)
	testutil.NoError(t, err)
	defer rows.Close()
	out := ""
	for rows.Next() {
		var id int64
		var a, b, c string
		testutil.NoError(t, rows.Scan(&id, &a, &b, &c))
		out += a + "|" + b + "|" + c + ";"
	}
	return out
}
