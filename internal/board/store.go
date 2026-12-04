package board

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// Store is the board persistence surface. Hera roles and task ownership
// remain in Argus, while items are owned by the selected backend.
type Store interface {
	PostHeraBoardItem(int64, string, string, string, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	PostOrRefreshHeraBoardItem(int64, string, string, string) (*db.HeraBoardItem, error)
	PostHeraBoardItemWithMetadata(int64, string, string, string, db.HeraBoardMetadataPatch, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	UpdateHeraBoardItem(int64, int64, string, string, string, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	UpdateHeraBoardItemWithMetadata(int64, int64, string, string, string, db.HeraBoardMetadataPatch, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	ListHeraBoardItems(int64, bool) ([]*db.HeraBoardItem, error)
	ListHeraBoardDecideItems(int64, bool) ([]*db.HeraBoardItem, error)
	ListHeraBoardItemsForTUI(int64) ([]*db.HeraBoardItem, error)
	ReadHeraBoardItem(int64, int64) error
	ReadHeraBoardItemAt(int64, int64, time.Time) error
	SetHeraBoardItemRead(int64, int64, bool, time.Time) (*db.HeraBoardItem, int, error)
	SetHeraBoardItemDeferred(int64, int64, bool, time.Time) (*db.HeraBoardItem, int, error)
	DismissHeraBoardItem(int64, int64, time.Time, string) (*db.HeraBoardItem, int, error)
	ResolveHeraBoardItem(int64, int64, string, string) error
	ResolveHeraBoardWorkItem(int64, int64, string, string) error
	AnswerHeraBoardItems(int64, []db.HeraBoardAnswer) ([]db.HeraBoardAnswerResult, error)
	FYIHeraBoardItems(int64, []db.HeraBoardFYIAction) ([]db.HeraBoardFYIResult, error)
	HeraBoardFYIReceipt(int64, string) (*db.HeraBoardFYIActionReceipt, error)
	HeraBoardOpenCounts() (map[int64]db.HeraBoardKindCounts, error)
	HeraBoardUnread(int64) (int, string, error)
	PendingHeraBoardNotices() ([]*db.HeraMessage, error)
	ListOpenHeraBoardTasks() ([]*db.HeraBoardItem, error)
	ReadHeraBoardTaskWork(int64, db.HeraBoardTaskWorkLink) (db.HeraBoardTaskObservation, error)
	UpdateHeraBoardTaskEvidence(*db.HeraBoardItem, db.HeraBoardTaskObservation) (bool, error)
	HeraTaskBoard(string) (*db.HeraBinding, error)
	HeraTaskBoardInbox(string) (*db.HeraBinding, error)
	ListHeraTaskBoardOwners() ([]db.HeraTaskBoardOwner, error)
	IsHeraTaskBoardTarget(int64, bool) (bool, error)
	PostHeraTaskBoardItem(string, string, string, string, db.HeraBoardMetadataPatch, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	PromoteHeraTaskBoard(string, string, string, string, string) (*db.HeraOrchestrator, *db.HeraRole, *db.HeraBinding, error)
}

type sqliteStore struct{ *db.DB }

var _ Store = sqliteStore{}
var _ Store = (*takkStore)(nil)

var ErrBoardUnavailable = errors.New("board unavailable")

func unavailable(operation string, err error) error {
	uxlog.Log("[board] Takk %s failed: %v", operation, err)
	return fmt.Errorf("%w: %s: %w", ErrBoardUnavailable, operation, err)
}

// Open selects the configured backend. Startup failures propagate to the
// caller so an unavailable Takk can never silently fall back to legacy data.
func Open(ctx context.Context, database *db.DB, cfg config.BoardConfig) (Store, error) {
	switch cfg.Backend {
	case "", "sqlite":
		return sqliteStore{database}, nil
	case "takk":
		target := takkconn.MigrationTarget(cfg, takkconn.DataDir())
		marker, err := database.BoardMigrationStatus(ctx, target)
		if err != nil {
			return nil, unavailable("read migration status", err)
		}
		if !marker.Done {
			reason := marker.Error
			if reason == "" {
				reason = "legacy board migration has not been verified"
			}
			return nil, unavailable("migration", errors.New(reason))
		}
		conn, endpoint, err := takkconn.OpenWithEndpoint(cfg)
		if err != nil {
			return nil, unavailable("connect", err)
		}
		return NewTakkStore(ctx, database, conn, endpoint.HumanID)
	default:
		return nil, fmt.Errorf("unknown board backend %q", cfg.Backend)
	}
}

// CompareHeraBoardTasks orders Task projections identically on both backends.
func CompareHeraBoardTasks(a, b *db.HeraBoardItem) int {
	return db.CompareHeraBoardTasks(a, b)
}
