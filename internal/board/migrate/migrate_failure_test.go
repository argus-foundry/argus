package migrate

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/argus-foundry/argus/internal/board/migrate/migrationtest"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func TestMigrationRecordsUnavailableTakkStages(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, want string
		skip                     int
	}{
		{"load mapping", http.MethodGet, "/api/v1/boards", "list boards", 0},
		{"provision", http.MethodPost, "/api/v1/boards", "map role to board", 0},
		{"list kinds", http.MethodGet, "/api/v1/boards/1/kinds", "list Takk kinds", 0},
		{"inspect target", http.MethodPost, "/api/v1/boards/counts", "inspect Takk target", 0},
		{"verify counts", http.MethodPost, "/api/v1/boards/counts", "verify Takk board counts", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			database := migrationDB(t)
			role := migrationRole(t, database, "Team")
			item, err := migrationtest.Post(database, role.ID, "fyi", "FYI", "")
			testutil.NoError(t, err)
			var calls atomic.Int32
			conn := migrationClient(t, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == tc.method && r.URL.Path == tc.path && int(calls.Add(1)) == tc.skip+1 {
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			_, err = Run(ctx, database, conn, testTarget, "")
			testutil.Contains(t, err.Error(), tc.want)
			testutil.Contains(t, logs.String(), `level=ERROR msg="[board] migration failed"`)
			marker, err := database.BoardMigrationStatus(ctx, testTarget)
			testutil.NoError(t, err)
			testutil.Equal(t, marker.Done, false)
			testutil.Contains(t, marker.Error, "HTTP 503")
			report, err := Run(ctx, database, conn, testTarget, "")
			testutil.NoError(t, err)
			testutil.Equal(t, report.Items, 1)
			got, err := conn.GetItem(ctx, item.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, got.Subject, item.Subject)
		})
	}
}

func TestImportRejectsInvalidTakkResponse(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"short reply", "returned 0 of 1 items"},
		{"changed reply", "item 7 differs from the legacy snapshot"},
		{"rejected item", "import item 7:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := migrationClient(t, func(http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if tc.name == "rejected item" {
						http.Error(w, "invalid item", http.StatusBadRequest)
						return
					}
					res := client.ImportItemsResult{}
					if tc.name == "changed reply" {
						res.Items = []client.Item{{ID: 7, Body: "changed by target"}}
					}
					_ = json.NewEncoder(w).Encode(res)
				})
			})
			err := importBatch(t.Context(), conn, []client.ImportItem{{Item: client.Item{ID: 7}}}, nil)
			testutil.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestMigrationRejectsMalformedSource(t *testing.T) {
	for _, tc := range []struct{ name, mutation, want string }{
		{"unreadable items", "DROP TABLE hera_board_items", "read Argus board snapshot"},
		{"orphan receipt", "DELETE FROM hera_board_items", "has no matching snapshot"},
		{"bad outcome", `UPDATE hera_board_items SET resolved=1,resolution_choice='unknown' WHERE kind='action'`, "unsupported resolved action choice"},
		{"bad receipt", `UPDATE hera_board_fyi_receipts SET fingerprint='invalid',receipt=json_set(receipt,'$.fingerprint','invalid')`, "decode fingerprint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			database := migrationDB(t)
			role := migrationRole(t, database, "Team")
			fyi, err := migrationtest.Post(database, role.ID, "fyi", "FYI", "")
			testutil.NoError(t, err)
			testutil.NoError(t, migrationtest.Receipt(database, db.HeraBoardFYIActionReceipt{RoleID: role.ID, Outcome: "commented", Item: fyi, CreatedAt: fyi.CreatedAt, HeraBoardFYIAction: db.HeraBoardFYIAction{ActionID: "legacy-receipt", ItemID: fyi.ID, ExpectedUpdatedAt: fyi.UpdatedAt, Action: "comment", Note: "Read"}}))
			_, err = migrationtest.Post(database, role.ID, "action", "Action", "")
			testutil.NoError(t, err)
			testutil.NoError(t, database.WithTx(func(tx *sql.Tx) error {
				_, err := tx.Exec(tc.mutation)
				return err
			}))
			conn := migrationClient(t, nil)
			_, err = Run(ctx, database, conn, testTarget, "")
			testutil.Contains(t, err.Error(), tc.want)
			marker, err := database.BoardMigrationStatus(ctx, testTarget)
			testutil.NoError(t, err)
			testutil.Equal(t, marker.Done, false)
			testutil.Contains(t, marker.Error, tc.want)
		})
	}
}

func TestRecordReturnsMigrationAndMarkerErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "copy.sql")
	database, err := db.Open(path)
	testutil.NoError(t, err)
	testutil.NoError(t, database.Close())
	readOnly, err := db.OpenBoardMigrationCopy(path, true)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, readOnly.Close()) })
	importErr := errors.New("Takk request failed")
	err = Record(t.Context(), readOnly, testTarget, Report{}, importErr)
	testutil.ErrorIs(t, err, importErr)
	testutil.Contains(t, err.Error(), "save board migration marker")
}

func TestMigrationChecksEveryPageOfTargetItems(t *testing.T) {
	database := migrationDB(t)
	role := migrationRole(t, database, "Team")
	for range 21 {
		_, err := migrationtest.Post(database, role.ID, "fyi", "Expected", "")
		testutil.NoError(t, err)
	}
	var failRead atomic.Bool
	conn := migrationClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if failRead.Load() && strings.HasSuffix(r.URL.Path, "/items") && r.URL.Query().Get("after_id") != "" {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	ctx := t.Context()
	_, err := Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	b, err := conn.GetBoard(ctx, 1)
	testutil.NoError(t, err)
	_, err = conn.PostItem(ctx, b.ID, client.PostInput{Kind: "fyi", Subject: "New authored item", Assignee: assignee})
	testutil.NoError(t, err)
	// The native item is counted even though it is beyond the first page.
	report, err := Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	testutil.Equal(t, report.Native, 1)
	testutil.Equal(t, report.Retained, 21)
	failRead.Store(true)
	_, err = Run(ctx, database, conn, testTarget, "")
	testutil.Contains(t, err.Error(), "inspect Takk board 1")
}

func TestMigrationKeepsVerifiedHistoryWhenAllSourceRowsArePurged(t *testing.T) {
	database := migrationDB(t)
	ctx := t.Context()
	task := &model.Task{ID: "solo", Name: "Solo"}
	testutil.NoError(t, database.Add(task))
	item, err := migrationtest.Solo(database, task.ID, "decision", "Check rollout", "")
	testutil.NoError(t, err)
	var missingTarget atomic.Bool
	conn := migrationClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if missingTarget.Load() && r.URL.Path == "/api/v1/boards/counts" {
				_ = json.NewEncoder(w).Encode(client.BoardCountsResult{})
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	_, err = Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	wire, err := conn.GetItem(ctx, item.ID)
	testutil.NoError(t, err)
	_, err = conn.SetAttention(ctx, wire.ID, client.AttentionRequest{
		Read: new(true), AsHuman: "argus-human", ExpectedRevision: wire.Revision,
	})
	testutil.NoError(t, err)
	_, err = Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	testutil.NoError(t, database.Delete(task.ID))
	for range 2 {
		report, err := Run(ctx, database, conn, testTarget, "")
		testutil.NoError(t, err)
		testutil.Equal(t, report.Retained, 0)
		testutil.Equal(t, report.DeletedAtSource, 1)
	}
	wire, err = conn.GetItem(ctx, item.ID)
	testutil.NoError(t, err)
	testutil.True(t, wire.Read)
	missingTarget.Store(true)
	_, err = Run(ctx, database, conn, testTarget, "")
	testutil.Error(t, err)
	testutil.Contains(t, err.Error(), fmt.Sprintf("verified item %d is missing from Takk", item.ID))
}

func TestMigrationRefusesAnImportedIDUnderADifferentOwner(t *testing.T) {
	database := migrationDB(t)
	role := migrationRole(t, database, "Original team")
	item, err := migrationtest.Post(database, role.ID, "fyi", "Keep provenance", "")
	testutil.NoError(t, err)
	ctx := t.Context()
	conn := migrationClient(t, nil)
	_, err = Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	wire, err := conn.GetItem(ctx, item.ID)
	testutil.NoError(t, err)
	foreign := "argus:role:999"
	_, err = conn.UpdateBoard(ctx, wire.BoardID, client.BoardPatch{ExternalKey: &foreign})
	testutil.NoError(t, err)
	_, err = Run(ctx, database, conn, testTarget, "")
	testutil.Error(t, err)
	testutil.Contains(t, err.Error(), fmt.Sprintf("verified item %d moved", item.ID))
	marker, err := database.BoardMigrationStatus(ctx, testTarget)
	testutil.NoError(t, err)
	testutil.False(t, marker.Done)
}

func TestMigrationRejectsUnreadableVerifiedCounts(t *testing.T) {
	database := migrationDB(t)
	ctx := t.Context()
	conn := migrationClient(t, nil)
	_, err := Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	marker, err := database.BoardMigrationStatus(ctx, testTarget)
	testutil.NoError(t, err)
	marker.Counts = []byte(`[]`)
	testutil.NoError(t, database.SetBoardMigrationStatus(ctx, testTarget, marker))
	_, err = NeedsRun(ctx, database, testTarget)
	testutil.Error(t, err)
	testutil.Contains(t, err.Error(), "decode migration counts")
	_, err = Run(ctx, database, conn, testTarget, "")
	testutil.Error(t, err)
	testutil.Contains(t, err.Error(), "decode migration counts")
	marker, err = database.BoardMigrationStatus(ctx, testTarget)
	testutil.NoError(t, err)
	testutil.False(t, marker.Done)
}
