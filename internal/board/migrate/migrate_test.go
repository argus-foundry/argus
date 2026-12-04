package migrate

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
	"github.com/argus-foundry/takk/embed"
)

const testTarget = "test-target"

func migrationDB(t *testing.T) *db.DB {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	database, err := db.Open(filepath.Join(t.TempDir(), "data.sql"))
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	return database
}

func migrationRole(t *testing.T, database *db.DB, name string) *db.HeraRole {
	t.Helper()
	orch, err := database.CreateHeraOrchestrator(name, "")
	testutil.NoError(t, err)
	role, err := database.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator})
	testutil.NoError(t, err)
	return role
}

func migrationClient(t *testing.T, wrap func(http.Handler) http.Handler) *client.Client {
	t.Helper()
	server, err := embed.New(t.Context(), embed.Options{DataDir: t.TempDir(), Settings: embed.Settings{AllowOverride: true}})
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, server.Close()) })
	auth, err := server.Bootstrap(t.Context(), embed.BootstrapOptions{AdministratorID: "argus", HumanID: "argus-human", HumanName: "Aaron"})
	testutil.NoError(t, err)
	var handler http.Handler = server
	if wrap != nil {
		handler = wrap(handler)
	}
	listener := httptest.NewServer(handler)
	t.Cleanup(listener.Close)
	conn, err := client.New(listener.URL, auth.AdministratorToken, listener.Client())
	testutil.NoError(t, err)
	return conn
}

func TestMigrationPreservesHistory(t *testing.T) {
	ctx := t.Context()
	database := migrationDB(t)
	role := migrationRole(t, database, "Team")
	const longBody = 64 << 10
	decision, err := database.PostHeraBoardItem(role.ID, "decision", "Decide", strings.Repeat("x", longBody),
		&db.HeraBoardStructure{Options: []db.HeraBoardOption{{ID: "one", Label: "One"}, {ID: "two", Label: "Two"}}})
	testutil.NoError(t, err)
	answer, err := database.AnswerHeraBoardItems(role.ID, []db.HeraBoardAnswer{{
		ActionID: "other-answer", ItemID: decision.ID, ExpectedUpdatedAt: decision.UpdatedAt, Choice: "other", Note: "Use a third approach",
	}})
	testutil.NoError(t, err)
	testutil.Equal(t, answer[0].Outcome, "resolved")

	fyi, err := database.PostHeraBoardItem(role.ID, "fyi", "Background", "Details")
	testutil.NoError(t, err)
	fyiResult, err := database.FYIHeraBoardItems(role.ID, []db.HeraBoardFYIAction{{
		ActionID: "seen-fyi", ItemID: fyi.ID, ExpectedUpdatedAt: fyi.UpdatedAt, Action: "comment_and_dismiss", Note: "Recorded",
	}})
	testutil.NoError(t, err)
	testutil.Equal(t, fyiResult[0].Outcome, "resolved")

	trigger, command := "after approval", "make release"
	blocking := false
	action, err := database.PostHeraBoardItemWithMetadata(role.ID, "action", "Release", "Build it",
		db.HeraBoardMetadataPatch{Blocking: &blocking, Trigger: &trigger, Command: &command})
	testutil.NoError(t, err)
	action, _, err = database.SetHeraBoardItemRead(role.ID, action.ID, true, action.UpdatedAt)
	testutil.NoError(t, err)
	action, _, err = database.SetHeraBoardItemDeferred(role.ID, action.ID, true, action.UpdatedAt)
	testutil.NoError(t, err)

	todo, err := database.PostHeraBoardItem(role.ID, "todo", "Schedule", "Do later")
	testutil.NoError(t, err)
	todoResult, err := database.FYIHeraBoardItems(role.ID, []db.HeraBoardFYIAction{{
		ActionID: "started-todo", ItemID: todo.ID, ExpectedUpdatedAt: todo.UpdatedAt, Action: "start",
	}})
	testutil.NoError(t, err)
	testutil.Equal(t, todoResult[0].Outcome, "started")

	state, pr := db.HeraBoardTaskInProgress, "https://github.com/argus-foundry/argus/pull/1"
	task, err := database.PostHeraBoardItemWithMetadata(role.ID, "task", "Ship", "", db.HeraBoardMetadataPatch{
		Task: &db.HeraBoardTaskPatch{State: &state, PRURL: db.HeraBoardTaskField[string]{Set: true, Value: &pr}},
	})
	testutil.NoError(t, err)
	_, err = database.UpdateHeraBoardTaskEvidence(task, db.HeraBoardTaskObservation{PR: &db.HeraBoardTaskPRObservation{
		URL: pr, Available: true, HeadSHA: "abcdef", State: "open", CIState: "passing", ObservedAt: time.Now(),
	}})
	testutil.NoError(t, err)
	testutil.NoError(t, database.ResolveHeraBoardWorkItem(role.ID, task.ID, "dropped", "Moved to another release"))

	testutil.NoError(t, database.Add(&model.Task{ID: "solo", Name: "Standalone", Status: model.StatusInProgress}))
	solo, err := database.PostHeraTaskBoardItem("solo", "decision", "Approve run", "Full tool input", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	testutil.NoError(t, database.WithTx(func(tx *sql.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		_, err := tx.Exec(`INSERT INTO resident_approvals(board_id,role_id,identity,launch,created_at,state,expires_at)
			VALUES(?,?,'identity','launch',?,'pending',?)`, solo.ID, solo.RoleID, now, "")
		return err
	}))
	hidden := migrationRole(t, database, "Hidden")
	testutil.NoError(t, database.ArchiveHeraOrchestrator(hidden.OrchestratorID))

	legacy, err := database.ReadLegacyBoards(ctx)
	testutil.NoError(t, err)
	preview, err := Inspect(ctx, database)
	testutil.NoError(t, err)
	msgCount := messageCount(t, database)
	conn := migrationClient(t, nil)
	report, err := Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	testutil.DeepEqual(t, preview, report)
	testutil.Equal(t, report.Items, 6)
	testutil.Equal(t, report.Receipts, 3)
	testutil.Equal(t, len(report.Boards), 3)
	testutil.DeepEqual(t, report.Boards[0].ByKind, map[string]Counts{
		"decision": {Resolved: 1}, "fyi": {Resolved: 1}, "action": {Deferred: 1}, "todo": {Open: 1}, "task": {Resolved: 1},
	})
	testutil.DeepEqual(t, report.Boards[1].ByKind, map[string]Counts{"decision": {Open: 1}})
	testutil.Equal(t, report.Boards[2].RoleID, hidden.ID)

	got, err := conn.GetItem(ctx, decision.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.Body, decision.Body)
	testutil.Equal(t, got.Choice, "other")
	testutil.Equal(t, got.Note, "Use a third approach")
	testutil.Equal(t, got.ResolvedBy, "human")
	testutil.Equal(t, got.Outcome, "answer")
	testutil.Equal(t, got.KindVersion, 2)
	testutil.Equal(t, got.Assignee, "argus")
	testutil.Equal(t, got.CreatedAt.Equal(decision.CreatedAt), true)
	testutil.Equal(t, got.UpdatedAt.Equal(answer[0].Item.UpdatedAt), true)
	var options db.HeraBoardStructure
	testutil.NoError(t, json.Unmarshal(got.Fields["options"], &options))
	testutil.DeepEqual(t, options, *decision.Structured)

	got, err = conn.GetItem(ctx, fyi.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.Outcome, "comment_and_dismiss")
	testutil.Equal(t, got.KindVersion, 2)
	r, err := conn.GetReceipt(ctx, got.BoardID, "seen-fyi", "argus-human")
	testutil.NoError(t, err)
	testutil.Equal(t, r.Note, "Recorded")
	testutil.Equal(t, r.OriginalUpdatedAt.Equal(fyi.UpdatedAt), true)
	testutil.Equal(t, r.Item.ID, fyi.ID)
	testutil.Equal(t, r.Item.Terminal, true)
	r, err = conn.GetReceipt(ctx, got.BoardID, "other-answer", "argus-human")
	testutil.NoError(t, err)
	testutil.Equal(t, r.Choice, "other")

	got, err = conn.GetItem(ctx, action.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.DeferredAt.Equal(*action.DeferredAt), true)
	testutil.Equal(t, got.Read, true)
	testutil.Equal(t, string(got.Fields["command"]), `"make release"`)
	testutil.Equal(t, string(got.Fields["trigger"]), `"after approval"`)
	testutil.Equal(t, string(got.Fields["trigger_pending"]), "true")
	testutil.Equal(t, string(got.Fields["blocking"]), "false")

	got, err = conn.GetItem(ctx, todo.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.State, "started")
	testutil.Equal(t, got.KindVersion, 3)
	testutil.Equal(t, got.StartedAt.Equal(*todoResult[0].Item.StartedAt), true)

	got, err = conn.GetItem(ctx, task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.Outcome, "dropped")
	testutil.Equal(t, got.Note, "Moved to another release")
	testutil.Contains(t, string(got.Fields["task_data"]), pr)
	testutil.Contains(t, string(got.Fields["task_observation"]), "abcdef")

	got, err = conn.GetItem(ctx, solo.ID)
	testutil.NoError(t, err)
	soloBoard, err := conn.GetBoard(ctx, got.BoardID)
	testutil.NoError(t, err)
	testutil.Equal(t, soloBoard.ExternalKey, fmt.Sprintf("argus:task:%d", solo.RoleID))
	testutil.Equal(t, soloBoard.Title, "Standalone")
	testutil.Equal(t, soloBoard.Hidden, false)

	marker, err := database.BoardMigrationStatus(ctx, testTarget)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, true)
	var recorded Report
	testutil.NoError(t, json.Unmarshal(marker.Counts, &recorded))
	testutil.DeepEqual(t, recorded, report)

	again, err := Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	testutil.DeepEqual(t, again, report)
	unchanged, err := database.ReadLegacyBoards(ctx)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, unchanged, legacy)
	testutil.Equal(t, messageCount(t, database), msgCount)
	notices, err := conn.Inbox(ctx, client.InboxQuery{})
	testutil.NoError(t, err)
	testutil.Equal(t, len(notices.Notices), 0)
}

func messageCount(t *testing.T, database *db.DB) int {
	t.Helper()
	var count int
	testutil.NoError(t, database.WithTx(func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT COUNT(*) FROM hera_messages").Scan(&count)
	}))
	return count
}

func TestMigrationResumesAfterFailedBatchAndRejectsChangedSource(t *testing.T) {
	database := migrationDB(t)
	role := migrationRole(t, database, "Long items")
	var last *db.HeraBoardItem
	for i := range 18 {
		item, err := database.PostHeraBoardItem(role.ID, "fyi", fmt.Sprintf("Item %d", i), strings.Repeat("\"", 64<<10))
		testutil.NoError(t, err)
		last = item
	}
	var imports atomic.Int32
	conn := migrationClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/items/import" && imports.Add(1) == 2 {
				http.Error(w, "temporary failure", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	ctx := t.Context()
	_, err := Run(ctx, database, conn, testTarget, "")
	testutil.Contains(t, err.Error(), "HTTP 503")
	marker, err := database.BoardMigrationStatus(ctx, testTarget)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, false)
	testutil.Contains(t, marker.Error, "HTTP 503")
	_, err = conn.GetItem(ctx, 1)
	testutil.NoError(t, err)
	_, err = conn.GetItem(ctx, last.ID)
	testutil.Equal(t, err != nil, true)

	report, err := Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	testutil.Equal(t, report.Items, 18)
	updated, err := database.UpdateHeraBoardItem(role.ID, last.ID, last.Kind, last.Subject, "changed source")
	testutil.NoError(t, err)
	_, err = Run(ctx, database, conn, testTarget, "")
	testutil.Contains(t, err.Error(), fmt.Sprintf("import item %d:", updated.ID))
	marker, err = database.BoardMigrationStatus(ctx, testTarget)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, false)
	testutil.Contains(t, marker.Error, "(conflict)")
}

func TestVerifyCountsRejectsMissingImport(t *testing.T) {
	database := migrationDB(t)
	role := migrationRole(t, database, "Wrong counts")
	item, err := database.PostHeraBoardItem(role.ID, "fyi", "Expected item", "")
	testutil.NoError(t, err)
	conn := migrationClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/items/import" {
				var request struct{ Items []client.ImportItem }
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				// A response that echoes the migrated item without committing it.
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(client.ImportItemsResult{Items: []client.Item{request.Items[0].Item}})
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	_, err = Run(t.Context(), database, conn, testTarget, "")
	testutil.Contains(t, err.Error(), fmt.Sprintf("count mismatch for role %d kind %s", role.ID, item.Kind))
}

func TestMigrationRejectsForeignItems(t *testing.T) {
	database := migrationDB(t)
	conn := migrationClient(t, nil)
	b, err := conn.CreateBoard(t.Context(), client.CreateBoardRequest{Name: "Other board"})
	testutil.NoError(t, err)
	i, err := conn.PostItem(t.Context(), b.ID, client.PostInput{Kind: "fyi", Subject: "Existing", Assignee: assignee})
	testutil.NoError(t, err)
	_, err = Run(t.Context(), database, conn, testTarget, "")
	testutil.Contains(t, err.Error(), fmt.Sprintf("already contains item %d", i.ID))
}

func TestMigrationRejectsSourceEditsDuringImport(t *testing.T) {
	database := migrationDB(t)
	role := migrationRole(t, database, "Changing history")
	item, err := database.PostHeraBoardItem(role.ID, "fyi", "Expected item", "")
	testutil.NoError(t, err)
	conn := migrationClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/items/import" {
				if _, err := database.UpdateHeraBoardItem(role.ID, item.ID, item.Kind, item.Subject, "concurrent edit"); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	})
	_, err = Run(t.Context(), database, conn, testTarget, "")
	testutil.Contains(t, err.Error(), "legacy board history changed during migration")
}

func TestMigrationRejectsOversizedItemEnvelope(t *testing.T) {
	item := client.ImportItem{Item: client.Item{ID: 7}}
	for range 32 {
		item.Receipts = append(item.Receipts, client.ImportReceipt{Receipt: client.Receipt{
			Item: client.Item{ID: item.ID, Body: strings.Repeat("x", 64<<10)},
		}})
	}
	err := importBatches(t.Context(), nil, []client.ImportItem{item})
	testutil.Contains(t, err.Error(), "item 7 and its historical receipts exceed")
}

func TestVerifyCountsRejectsUnexpectedDestinationData(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	conn := migrationClient(t, nil)
	ctx := t.Context()
	b, err := conn.CreateBoard(ctx, client.CreateBoardRequest{Name: "Unexpected items"})
	testutil.NoError(t, err)
	_, err = conn.PostItem(ctx, b.ID, client.PostInput{Kind: "fyi", Subject: "Extra item", Assignee: assignee})
	testutil.NoError(t, err)
	for _, tc := range []struct {
		name   string
		boards map[int64]client.Board
		report Report
		want   string
	}{
		{"foreign board", nil, Report{}, "unexpected items on Takk board"},
		{"foreign kind", map[int64]client.Board{1: b}, Report{Boards: []BoardCounts{{RoleID: 1}}}, "unexpected Takk kinds"},
		{"missing board", nil, Report{Boards: []BoardCounts{{RoleID: 2}}}, "for role 2 is missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyCounts(ctx, conn, tc.boards, tc.report)
			testutil.Contains(t, err.Error(), tc.want)
		})
	}
}
