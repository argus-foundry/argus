package db

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestHeraBoardNoticeSenderName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		from, to int64
		want     string
	}{
		{"board", 1, 1, "Aaron (board)"},
		{"role", 2, 1, "worker"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := &HeraMessage{FromRoleID: tc.from, ToRoleID: tc.to}
			tldr := HeraMessageTLDR{FromRoleID: tc.from, ToRoleID: tc.to}
			testutil.Equal(t, msg.SenderName("worker"), tc.want)
			testutil.Equal(t, tldr.SenderName("worker"), tc.want)
		})
	}
}

func TestHeraBoardItemIsBlocker(t *testing.T) {
	now := time.Now()
	base := func() *HeraBoardItem { return &HeraBoardItem{Kind: "action", Blocking: true} }
	for _, tc := range []struct {
		name string
		edit func(*HeraBoardItem)
		want bool
	}{
		{"unread", func(*HeraBoardItem) {}, true},
		{"read", func(i *HeraBoardItem) { i.Read = true }, true},
		{"pending trigger", func(i *HeraBoardItem) { i.TriggerPending = true }, true},
		{"custom kind", func(i *HeraBoardItem) { i.Kind = "ops/incident" }, true},
		{"not blocking", func(i *HeraBoardItem) { i.Blocking = false }, false},
		{"resolved", func(i *HeraBoardItem) { i.Resolved = true }, false},
		{"deferred", func(i *HeraBoardItem) { i.DeferredAt = &now }, false},
		{"sent back", func(i *HeraBoardItem) { i.SentBack = &HeraBoardSentBack{} }, false},
		{"quiet kind", func(i *HeraBoardItem) { i.KindQuiet = true }, false},
		{"todo", func(i *HeraBoardItem) { i.Kind = "todo" }, false},
		{"task", func(i *HeraBoardItem) { i.Kind = HeraBoardKindTask }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := base()
			tc.edit(i)
			testutil.Equal(t, i.IsBlocker(), tc.want)
		})
	}
	testutil.Equal(t, CountHeraBoardBlockers([]*HeraBoardItem{base(), {Kind: "fyi"}, base()}), 2)
}
