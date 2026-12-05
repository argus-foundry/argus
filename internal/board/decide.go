package board

import (
	"context"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/takk/client"
)

// DecideMintTimeout covers provisioning the whole visible rail on first launch.
const DecideMintTimeout = 30 * time.Second

// MintDecideTicket projects rail metadata into Takk before issuing a browser
// credential. Membership can include hidden boards, so scope the ticket
// explicitly to the boards in this navigation snapshot.
func (s *takkStore) MintDecideTicket(ctx context.Context, rows []heramodel.BoardCoordinator, role, focus int64) (string, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, DecideMintTimeout)
	defer cancel()
	if err := s.syncNavigation(ctx, rows, true); err != nil {
		return "", 0, err
	}
	ids := make([]int64, 0, len(rows))
	var selected int64
	for _, row := range rows {
		boardID := s.cachedBoard(row.RoleID).ID
		ids = append(ids, boardID)
		if row.RoleID == role {
			selected = boardID
		}
	}
	if role != 0 && selected == 0 {
		return "", 0, db.ErrHeraBoardNotFound
	}
	if focus != 0 {
		item, err := s.client.GetItem(ctx, focus)
		if apiCode(err, "not_found") || err == nil && item.BoardID != selected {
			return "", 0, db.ErrHeraBoardNotFound
		}
		if err != nil {
			return "", 0, unavailable("read Decide launch item", err)
		}
	}
	ticket, err := s.client.CreateHumanTicket(ctx, client.HumanTicketRequest{
		PrincipalID: s.humanID,
		BoardIDs:    ids,
		ReturnLink:  &client.ReturnLink{URL: "/", Label: "Back to Argus"},
	})
	if err != nil {
		return "", 0, unavailable("mint Decide ticket", err)
	}
	return ticket.Ticket, selected, nil
}
