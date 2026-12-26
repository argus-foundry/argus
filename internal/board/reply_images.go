package board

import (
	"context"

	"github.com/argus-foundry/argus/internal/db"
)

// ReadReplyImage resolves a reference from an already-authorized Hera message.
func ReadReplyImage(ctx context.Context, store Store, ref db.BoardReplyAttachment) ([]byte, string, error) {
	takk, ok := store.(*takkStore)
	if !ok {
		return nil, "", ErrBoardUnavailable
	}
	if takk.disabled {
		return nil, "", ErrBoardDisabled
	}
	return takk.client.GetAgentReplyImage(ctx, ref.BoardID, ref.PrincipalID, ref.ActionID, ref.AttachmentID)
}
