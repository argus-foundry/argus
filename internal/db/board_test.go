package db

import (
	"testing"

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
