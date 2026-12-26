package board

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

// Store is the board persistence surface. Hera roles and task ownership
// remain in Argus, while items are owned by Takk.
type Store interface {
	HeraBoardRailUnread(int64) (int, string, error)
	HeraBoardRailBlockers(int64) int
	RequestResidentApproval(db.ApprovalCall, time.Time) (*db.ResidentApproval, bool, error)
	DecideResidentApproval(int64, time.Time, string, bool, time.Time) error
	SweepResidentApprovals(string, time.Time) (int, error)
	ArchiveBoardSnapshot() (db.ArchiveBoardSnapshot, error)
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
	HeraBoardKinds(int64) ([]Kind, error)
	HeraTaskBoard(string) (*db.HeraBinding, error)
	HeraTaskBoardInbox(string) (*db.HeraBinding, error)
	ListHeraTaskBoardOwners() ([]db.HeraTaskBoardOwner, error)
	IsHeraTaskBoardTarget(int64, bool) (bool, error)
	PostHeraTaskBoardItem(string, string, string, string, db.HeraBoardMetadataPatch, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	PromoteHeraTaskBoard(string, string, string, string, string) (*db.HeraOrchestrator, *db.HeraRole, *db.HeraBinding, error)
}

// ForServer preserves the startup failure on the board surface while other
// daemon features continue to use local state.
func ForServer(ctx context.Context, database *db.DB, cfg config.BoardConfig, startupErr error) Store {
	if !cfg.BoardEnabled() {
		return Disabled(database)
	}
	if startupErr == nil {
		var store Store
		store, startupErr = Open(ctx, database, cfg)
		if startupErr == nil {
			return store
		}
		if cfg.URL != "" {
			slog.Warn("[board] external Takk unavailable", "err", startupErr)
		}
	}
	return Unavailable(database, startupErr)
}

// Unavailable preserves local lifecycle operations when no board connection is configured.
func Unavailable(database *db.DB, err error) Store {
	conn, _ := client.New("http://127.0.0.1", "", &http.Client{Transport: failedTransport{err}})
	s := newTakkStore(database, conn, "")
	s.attentionErr = boardUnavailable("start", err)
	return s
}

// ErrBoardDisabled is the deliberate "[board] enabled = false" state. It is
// distinct from an outage: nothing is broken and nothing retries. It also
// satisfies errors.Is(err, ErrBoardUnavailable), so every consumer that already
// degrades on an unavailable board degrades the same way; consumers that can
// say more check for it first.
var ErrBoardDisabled = fmt.Errorf("%w: disabled in config ([board] enabled = false)", ErrBoardUnavailable)

// Disabled is the board store when the board is switched off. Board reads and
// writes fail with ErrBoardDisabled; local lifecycle operations still work.
func Disabled(database *db.DB) Store {
	s := Unavailable(database, ErrBoardDisabled).(*takkStore)
	s.disabled = true
	return s
}

// IsDisabled reports whether store is the disabled-board store.
func IsDisabled(store Store) bool {
	s, ok := store.(*takkStore)
	return ok && s.disabled
}

type failedTransport struct{ err error }

func (t failedTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, t.err }

var _ Store = (*takkStore)(nil)

var ErrBoardUnavailable = errors.New("board unavailable")

func unavailable(operation string, err error) error {
	if errors.Is(err, ErrBoardDisabled) {
		return err // deliberate, so neither wrapped nor logged per call
	}
	uxlog.Log("[board] Takk %s failed: %v", operation, err)
	return boardUnavailable(operation, err)
}

func boardUnavailable(operation string, err error) error {
	if errors.Is(err, ErrBoardDisabled) {
		return err
	}
	return fmt.Errorf("%w: %s: %w", ErrBoardUnavailable, operation, err)
}

// Open opens the verified Takk endpoint.
func Open(ctx context.Context, database *db.DB, cfg config.BoardConfig) (Store, error) {
	target := takkconn.MigrationTarget(cfg, takkconn.DataDir())
	marker, err := database.BoardMigrationStatus(ctx, target)
	if err != nil {
		return nil, boardUnavailable("read migration status", err)
	}
	if !marker.Done {
		reason := marker.Error
		if reason == "" {
			reason = "legacy board migration has not been verified"
		}
		return nil, boardUnavailable("migration", errors.New(reason))
	}
	conn, endpoint, err := takkconn.OpenWithEndpoint(cfg)
	if err != nil {
		return nil, boardUnavailable("connect", err)
	}
	store, err := NewTakkStore(ctx, database, conn, endpoint.HumanID)
	if err != nil {
		return nil, err
	}
	// One-time, idempotent: boards Argus pinned before Takk v0.11.0 start
	// following the default kind list. A failure is logged and retried next start.
	if _, err := ReconcileKindLists(ctx, store); err != nil {
		slog.Warn("[board] kind list reconciliation failed", "err", err)
	}
	return store, nil
}

// CompareHeraBoardTasks orders Task projections.
func CompareHeraBoardTasks(a, b *db.HeraBoardItem) int {
	return db.CompareHeraBoardTasks(a, b)
}
