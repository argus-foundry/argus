package mcp

import (
	"context"
	"fmt"
	"time"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
)

const heraReplyImageTimeout = 4 * time.Second

// heraMessageResult adds text/image pairs after the existing tool payload.
// Callers pass only messages already checked against their inbox or subtree.
func (s *Server) heraMessageResult(id any, body string, messages []*db.HeraMessage) *Response {
	result := ToolCallResult{Content: []Content{{Type: "text", Text: body}}}
	ctx, cancel := context.WithTimeout(s.shutdownCtx, heraReplyImageTimeout)
	defer cancel()
	seen := make(map[int64]bool)
	for _, message := range messages {
		if len(message.BoardAttachments) == 0 || seen[message.ID] {
			continue
		}
		seen[message.ID] = true
		for _, ref := range message.BoardAttachments {
			label := fmt.Sprintf("Board item #%d, Hera message #%d — image %d attached (%s, %d bytes)",
				ref.ItemID, message.ID, ref.Position+1, ref.MediaType, ref.Size)
			image, mimeType, err := board.ReadReplyImage(ctx, s.board, ref)
			if err != nil {
				uxlog.Log("[board] reply image unavailable board=%d item=%d message=%d position=%d: %v",
					ref.BoardID, ref.ItemID, message.ID, ref.Position, err)
				result.Content = append(result.Content, Content{Type: "text", Text: label + " — image unavailable."})
				continue
			}
			uxlog.Log("[board] reply image loaded board=%d item=%d message=%d position=%d bytes=%d",
				ref.BoardID, ref.ItemID, message.ID, ref.Position, len(image))
			result.Content = append(result.Content,
				Content{Type: "text", Text: label},
				Content{Type: "image", Data: image, MIMEType: mimeType})
		}
	}
	return &Response{JSONRPC: "2.0", ID: id, Result: result}
}
