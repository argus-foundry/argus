package board

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

// Store is the board persistence surface. Hera roles and task ownership
// remain in Argus, while items are owned by the selected backend.
type Store interface {
	HeraBoardRailUnread(int64) (int, string, error)
	RequestResidentApproval(db.ApprovalCall, time.Time) (*db.ResidentApproval, bool, error)
	DecideResidentApproval(int64, time.Time, string, bool, time.Time) error
	SweepResidentApprovals(string, time.Time) (int, error)
	ArchiveHeraUnit(db.ArchiveUnitInput) (string, error)
	SettleHandoff(string, db.HandoffOutcome, string) (bool, error)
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

func SQLite(database *db.DB) Store { return sqliteStore{database} }

// ForServer preserves the startup failure on the board surface while other
// daemon features continue to use local state.
func ForServer(ctx context.Context, database *db.DB, cfg config.BoardConfig, startupErr error) Store {
	if cfg.Backend == "takk" {
		database.UseExternalBoard()
	}
	if startupErr == nil {
		var store Store
		store, startupErr = Open(ctx, database, cfg)
		if startupErr == nil {
			return store
		}
	}
	uxlog.Log("[board] startup unavailable: %v", startupErr)
	conn, _ := client.New("http://127.0.0.1", "", &http.Client{Transport: failedTransport{startupErr}})
	s := newTakkStore(database, conn, "")
	s.attentionErr = unavailable("start", startupErr)
	return s
}

type failedTransport struct{ err error }

func (t failedTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, t.err }

var _ Store = sqliteStore{}
var _ Store = (*takkStore)(nil)

var ErrBoardUnavailable = errors.New("board unavailable")

func unavailable(operation string, err error) error {
	uxlog.Log("[board] Takk %s failed: %v", operation, err)
	return boardUnavailable(operation, err)
}

func boardUnavailable(operation string, err error) error {
	return fmt.Errorf("%w: %s: %w", ErrBoardUnavailable, operation, err)
}

// Open selects the configured backend. Startup failures propagate to the
// caller so an unavailable Takk can never silently fall back to legacy data.
func Open(ctx context.Context, database *db.DB, cfg config.BoardConfig) (Store, error) {
	switch cfg.Backend {
	case "", "sqlite":
		return SQLite(database), nil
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
