package migrate

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/board/migrate/migrationtest"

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
	local := time.Local
	time.Local = time.FixedZone("rehearsal", -7*60*60)
	t.Cleanup(func() { time.Local = local })
	ctx := t.Context()
	database := migrationDB(t)
	role := migrationRole(t, database, "Team")
	const longBody = 64 << 10
	created := time.Now().UTC().Add(-time.Minute)
	resolved := created.Add(time.Second)
	put := func(item db.HeraBoardItem) *db.HeraBoardItem {
		item.RoleID, item.CreatedAt = role.ID, created
		got, err := migrationtest.Put(database, item)
		testutil.NoError(t, err)
		return got
	}
	decision := put(db.HeraBoardItem{Kind: "decision", Subject: "Decide", Body: strings.Repeat("x", longBody),
		Structured: &db.HeraBoardStructure{Options: []db.HeraBoardOption{{ID: "one", Label: "One"}, {ID: "two", Label: "Two"}}, Recommended: "two", Reason: "Preserves history"},
		Resolved:   true, ResolvedBy: "human", ResolutionChoice: "other", ResolutionNote: "Use a third approach", UpdatedAt: resolved})
	fyi := put(db.HeraBoardItem{Kind: "fyi", Subject: "Background", Body: "Details", Resolved: true, ResolvedBy: "human",
		ResolutionNote: "Recorded", UpdatedAt: resolved})
	action := put(db.HeraBoardItem{Kind: "action", Subject: "Release", Body: "Build it", Read: true, DeferredAt: &resolved,
		Trigger: "after approval", TriggerPending: true, Command: "make release"})
	todo := put(db.HeraBoardItem{Kind: "todo", Subject: "Schedule", Body: "Do later", StartedAt: &resolved, UpdatedAt: resolved})
	pr := "https://github.com/argus-foundry/argus/pull/1"
	authored := json.RawMessage(fmt.Sprintf(`{"state":"in_progress","pr_url":%q}`, pr))
	evidence := json.RawMessage(fmt.Sprintf(`{"pr":{"url":%q,"head_sha":"abcdef","state":"open","ci_state":"passing","available":true,"observed_at":%q}}`, pr, created.Format(time.RFC3339Nano)))
	projected, err := db.ProjectStoredBoardTask(authored, evidence, resolved, true)
	testutil.NoError(t, err)
	task := put(db.HeraBoardItem{Kind: "task", Subject: "Ship", Resolved: true, ResolvedBy: "agent", ResolutionChoice: "dropped",
		ResolutionNote: "Moved to another release", UpdatedAt: resolved, Task: projected})
	saveReceipt := func(item *db.HeraBoardItem, actionID, action, outcome, choice, note, quote, comment string) {
		receipt := db.HeraBoardFYIActionReceipt{RoleID: role.ID, Outcome: outcome, CreatedAt: resolved, Item: item,
			HeraBoardFYIAction: db.HeraBoardFYIAction{ActionID: actionID, ItemID: item.ID, Action: action, ExpectedUpdatedAt: created, Choice: choice, Note: note}}
		if quote != "" {
			receipt.Annotations = []db.HeraBoardAnnotation{{AnnotationID: "legacy-note", Type: "COMMENT", StartPath: "body", EndPath: "body",
				EndOffset: len(quote), SelectedTextHash: fmt.Sprintf("%x", sha256.Sum256([]byte(quote))), Quote: quote, Comment: comment}}
			receipt.AnnotationOutcomes = []db.HeraBoardAnnotationOutcome{{AnnotationID: "legacy-note", Outcome: "applied"}}
		}
		testutil.NoError(t, migrationtest.Receipt(database, receipt))
	}
	saveReceipt(decision, "other-answer", "answer", "resolved", "other", "Use a third approach", decision.Body[:4], "Keep the full record")
	saveReceipt(fyi, "seen-fyi", "comment_and_dismiss", "resolved", "", "Recorded", fyi.Body, "Keep this detail")
	saveReceipt(todo, "started-todo", "start", "started", "", "", "", "")
	testutil.NoError(t, database.Add(&model.Task{ID: "solo", Name: "Standalone", Status: model.StatusInProgress}))
	solo, err := migrationtest.Solo(database, "solo", "decision", "Approve run", "Full tool input")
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
	before := legacyTableChecksums(t, database)
	preview, err := Inspect(ctx, database)
	testutil.NoError(t, err)
	msgCount := messageCount(t, database)
	conn := migrationClient(t, nil)
	var migrationLog bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&migrationLog, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	report, err := Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	testutil.Contains(t, migrationLog.String(), `level=INFO msg="[board] migration verified" target=test-target boards=2 items=6 retained=6 deleted_at_source=0 native=0 receipts=3`)
	testutil.Equal(t, report.LargestItemBytes > longBody, true)
	preview.LargestItemBytes = report.LargestItemBytes
	testutil.DeepEqual(t, preview, report)
	testutil.Equal(t, report.Items, 6)
	testutil.Equal(t, report.Receipts, 3)
	testutil.Equal(t, len(report.Boards), 2)
	testutil.DeepEqual(t, report.Boards[0].ByKind, map[string]Counts{
		"decision": {Resolved: 1}, "fyi": {Resolved: 1}, "action": {Deferred: 1}, "todo": {Open: 1}, "task": {Resolved: 1},
	})
	testutil.DeepEqual(t, report.Boards[1].ByKind, map[string]Counts{"decision": {Open: 1}})
	destBoards, err := conn.ListBoards(ctx, client.BoardListQuery{})
	testutil.NoError(t, err)
	testutil.Equal(t, len(destBoards.Boards), 2)

	got, err := conn.GetItem(ctx, decision.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.Body, decision.Body)
	testutil.Equal(t, got.Choice, "other")
	testutil.Equal(t, got.Note, "Use a third approach")
	testutil.Equal(t, got.ResolvedBy, "human")
	testutil.Equal(t, got.ResolvedByRole, client.Human)
	testutil.Equal(t, got.UpdatedBy, "argus-human")
	testutil.Equal(t, got.UpdatedByPrincipal, "argus-human")
	testutil.Equal(t, got.Outcome, "answer")
	testutil.Equal(t, got.KindVersion, 2)
	testutil.Equal(t, got.Assignee, "argus")
	testutil.Equal(t, got.CreatedAt.Equal(decision.CreatedAt), true)
	testutil.Equal(t, got.UpdatedAt.Equal(resolved), true)
	testutil.Equal(t, got.CreatedAt.Location(), time.UTC)
	testutil.Equal(t, got.UpdatedAt.Location(), time.UTC)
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
	testutil.Equal(t, r.OriginalUpdatedAt.Equal(created), true)
	testutil.Equal(t, r.Item.ID, fyi.ID)
	testutil.Equal(t, r.Item.Terminal, true)
	testutil.Equal(t, r.Annotations[0].Quote, fyi.Body)
	testutil.Equal(t, r.Annotations[0].Comment, "Keep this detail")
	testutil.Equal(t, r.AnnotationOutcomes[0].Outcome, "applied")
	r, err = conn.GetReceipt(ctx, got.BoardID, "other-answer", "argus-human")
	testutil.NoError(t, err)
	testutil.Equal(t, r.Choice, "other")
	testutil.Equal(t, r.At.Equal(resolved), true)
	testutil.Equal(t, r.At.Location(), time.UTC)
	testutil.Equal(t, r.PrincipalID, "argus-human")
	testutil.Equal(t, r.Actor, "argus-human")
	testutil.Equal(t, r.RelayedBy, "argus")
	testutil.Equal(t, r.Annotations[0].Comment, "Keep the full record")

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
	testutil.Equal(t, got.KindVersion, 4)
	testutil.Equal(t, got.StartedAt.Equal(*todo.StartedAt), true)

	got, err = conn.GetItem(ctx, task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.Outcome, "dropped")
	testutil.Equal(t, got.Note, "Moved to another release")
	testutil.Contains(t, string(got.Fields["task_data"]), pr)
	testutil.Contains(t, string(got.Fields["task_observation"]), "abcdef")
	testutil.DeepEqual(t, got.Fields["task_data"], legacy.Items[4].TaskData)
	testutil.DeepEqual(t, got.Fields["task_observation"], legacy.Items[4].TaskEvidence)

	got, err = conn.GetItem(ctx, solo.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.Read, solo.Read)
	testutil.Equal(t, got.AttentionUnread, true)
	soloBoard, err := conn.GetBoard(ctx, got.BoardID)
	testutil.NoError(t, err)
	testutil.Equal(t, soloBoard.ExternalKey, fmt.Sprintf("argus:task:%d", solo.RoleID))
	testutil.Equal(t, soloBoard.Title, "Standalone")
	testutil.Equal(t, soloBoard.Hidden, false)

	rolesByKey := make(map[string]int64)
	for _, b := range destBoards.Boards {
		rolesByKey[b.ExternalKey] = b.ID
	}
	teamID := rolesByKey[fmt.Sprintf("argus:role:%d", role.ID)]
	for n, tc := range []struct {
		kind, outcome, state string
		boardID              int64
		version              int
		unread               bool
	}{
		{"decision", "answer", "resolved", teamID, 2, false},
		{"fyi", "comment_and_dismiss", "resolved", teamID, 2, false},
		{"action", "", "open", teamID, 2, false},
		{"todo", "", "started", teamID, 4, false},
		{"argus/task", "dropped", "resolved", teamID, 1, false},
		{"decision", "", "open", soloBoard.ID, 2, true},
	} {
		t.Run(tc.kind+"/"+tc.state, func(t *testing.T) {
			row := legacy.Items[n].HeraBoardItem
			got, err := conn.GetItem(ctx, row.ID)
			testutil.NoError(t, err)
			// Kind fields are checked against their source values above.
			got.Fields = nil
			testutil.DeepEqual(t, got, expectedHistoricalItem(row, tc.boardID, tc.kind, tc.version, tc.state, tc.outcome, tc.unread))
		})
	}
	for _, sourceReceipt := range legacy.Receipts {
		t.Run(sourceReceipt.ActionID, func(t *testing.T) {
			got, err := conn.GetReceipt(ctx, teamID, sourceReceipt.ActionID, "argus-human")
			testutil.NoError(t, err)
			item := *sourceReceipt.Item
			kind, version, state, outcome := item.Kind, 2, "resolved", sourceReceipt.Action
			if kind == "todo" {
				version, state, outcome = 4, "started", ""
			}
			testutil.DeepEqual(t, got.Item.Fields, fieldsForReceipt(t, item))
			got.Item.Fields = nil
			expected := client.Receipt{
				ActionID: sourceReceipt.ActionID, OriginalRevision: 1, OriginalUpdatedAt: sourceReceipt.ExpectedUpdatedAt.UTC(),
				Action: sourceReceipt.Action, Result: sourceReceipt.Outcome, Choice: sourceReceipt.Choice, Note: sourceReceipt.Note,
				Item:        expectedHistoricalItem(item, teamID, kind, version, state, outcome, false),
				PrincipalID: "argus-human", Actor: "argus-human", RelayedBy: "argus", At: sourceReceipt.CreatedAt.UTC(),
			}
			for _, annotation := range sourceReceipt.Annotations {
				expected.Annotations = append(expected.Annotations, client.Annotation(annotation))
			}
			for _, annotation := range sourceReceipt.AnnotationOutcomes {
				expected.AnnotationOutcomes = append(expected.AnnotationOutcomes, client.AnnotationOutcome(annotation))
			}
			testutil.DeepEqual(t, got, expected)
		})
	}

	marker, err := database.BoardMigrationStatus(ctx, testTarget)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, true)
	var recorded Report
	testutil.NoError(t, json.Unmarshal(marker.Counts, &recorded))
	testutil.DeepEqual(t, recorded, report)

	beforeItems := destinationItems(t, conn, legacy.Items)
	again, err := Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	testutil.DeepEqual(t, again, report)
	unchanged, err := database.ReadLegacyBoards(ctx)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, unchanged, legacy)
	testutil.DeepEqual(t, legacyTableChecksums(t, database), before)
	testutil.DeepEqual(t, destinationItems(t, conn, legacy.Items), beforeItems)
	againBoards, err := conn.ListBoards(ctx, client.BoardListQuery{})
	testutil.NoError(t, err)
	testutil.DeepEqual(t, againBoards, destBoards)
	testutil.Equal(t, messageCount(t, database), msgCount)
	notices, err := conn.Inbox(ctx, client.InboxQuery{})
	testutil.NoError(t, err)
	testutil.Equal(t, len(notices.Notices), 0)
}

func expectedHistoricalItem(row db.HeraBoardItem, boardID int64, kind string, version int, state, outcome string, unread bool) client.Item {
	var resolver client.Role
	editor := "argus"
	switch row.ResolvedBy {
	case "human":
		resolver, editor = client.Human, "argus-human"
	case "agent":
		resolver = client.Agent
	}
	var deferred, started *time.Time
	if row.DeferredAt != nil {
		t := row.DeferredAt.UTC()
		deferred = &t
	}
	if row.StartedAt != nil {
		t := row.StartedAt.UTC()
		started = &t
	}
	return client.Item{
		ID: row.ID, BoardID: boardID, Kind: kind, KindVersion: version, State: state, Terminal: row.Resolved,
		Subject: row.Subject, Body: row.Body, Read: row.Read, AttentionUnread: unread, Revision: 1,
		CreatedAt: row.CreatedAt.UTC(), UpdatedAt: row.UpdatedAt.UTC(), DeferredAt: deferred, StartedAt: started,
		Author: "argus", AuthorPrincipal: "argus", Assignee: "argus", UpdatedBy: editor, UpdatedByPrincipal: editor,
		Outcome: outcome, Choice: row.ResolutionChoice, Note: row.ResolutionNote, ResolvedBy: row.ResolvedBy, ResolvedByRole: resolver,
	}
}

func fieldsForReceipt(t *testing.T, item db.HeraBoardItem) map[string]json.RawMessage {
	t.Helper()
	switch item.Kind {
	case "decision":
		raw, err := json.Marshal(item.Structured)
		testutil.NoError(t, err)
		return map[string]json.RawMessage{"options": raw}
	case "todo":
		return map[string]json.RawMessage{"trigger_pending": json.RawMessage("false")}
	}
	return nil
}

func destinationItems(t *testing.T, conn *client.Client, rows []db.LegacyBoardItem) []client.Item {
	t.Helper()
	out := make([]client.Item, 0, len(rows))
	for _, row := range rows {
		i, err := conn.GetItem(t.Context(), row.ID)
		testutil.NoError(t, err)
		out = append(out, i)
	}
	return out
}

func legacyTableChecksums(t *testing.T, database *db.DB) [][sha256.Size]byte {
	t.Helper()
	var sums [][sha256.Size]byte
	testutil.NoError(t, database.WithTx(func(tx *sql.Tx) error {
		for _, query := range []string{
			"SELECT * FROM hera_board_items ORDER BY id",
			"SELECT * FROM hera_board_fyi_receipts ORDER BY role_id,action_id",
		} {
			hash := sha256.New()
			rows, err := tx.Query(query)
			if err != nil {
				return err
			}
			cols, err := rows.Columns()
			if err != nil {
				_ = rows.Close()
				return err
			}
			for rows.Next() {
				values, args := make([]any, len(cols)), make([]any, len(cols))
				for n := range values {
					args[n] = &values[n]
				}
				if err := rows.Scan(args...); err != nil {
					_ = rows.Close()
					return err
				}
				if err := json.NewEncoder(hash).Encode(values); err != nil {
					_ = rows.Close()
					return err
				}
			}
			if err := rows.Err(); err != nil {
				return err
			}
			_ = rows.Close()
			sums = append(sums, [sha256.Size]byte(hash.Sum(nil)))
		}
		return nil
	}))
	return sums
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
		item, err := migrationtest.Post(database, role.ID, "fyi", fmt.Sprintf("Item %d", i), strings.Repeat("\"", 64<<10))
		testutil.NoError(t, err)
		last = item
	}
	var imports atomic.Int32
	conn := migrationClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/kinds") && r.Method == http.MethodGet && imports.Load() >= 2 {
				// An upgraded service can still import its pinned old version.
				_ = json.NewEncoder(w).Encode(client.KindList{Kinds: []client.Kind{{Key: "fyi", Version: 999, Initial: "open"}}})
				return
			}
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
	testutil.Contains(t, string(marker.Definitions), `"fyi":{"version":2`)
	_, err = conn.GetItem(ctx, 1)
	testutil.NoError(t, err)
	_, err = conn.GetItem(ctx, last.ID)
	testutil.Equal(t, err != nil, true)

	report, err := Run(ctx, database, conn, testTarget, "")
	testutil.NoError(t, err)
	testutil.Equal(t, report.Items, 18)
	resumed, err := conn.GetItem(ctx, last.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, resumed.KindVersion, 2)
	err = migrationtest.EditBody(database, last.ID, "changed source")
	testutil.NoError(t, err)
	_, err = Run(ctx, database, conn, testTarget, "")
	testutil.Contains(t, err.Error(), fmt.Sprintf("import item %d:", last.ID))
	marker, err = database.BoardMigrationStatus(ctx, testTarget)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, false)
	testutil.Contains(t, marker.Error, "(conflict)")
}

func TestVerifyCountsRejectsMissingImport(t *testing.T) {
	database := migrationDB(t)
	role := migrationRole(t, database, "Wrong counts")
	item, err := migrationtest.Post(database, role.ID, "fyi", "Expected item", "")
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
	role := migrationRole(t, database, "Legacy")
	row, err := migrationtest.Post(database, role.ID, "fyi", "Legacy item", "")
	testutil.NoError(t, err)
	b, err := conn.CreateBoard(t.Context(), client.CreateBoardRequest{Name: "Other board", ExternalKey: fmt.Sprintf("argus:role:%d", role.ID)})
	testutil.NoError(t, err)
	i, err := conn.PostItem(t.Context(), b.ID, client.PostInput{Kind: "fyi", Subject: "Existing", Assignee: assignee})
	testutil.NoError(t, err)
	testutil.Equal(t, i.ID, row.ID)
	_, err = Run(t.Context(), database, conn, testTarget, "")
	testutil.Contains(t, err.Error(), fmt.Sprintf("already contains item %d", i.ID))
	got, err := conn.GetBoard(t.Context(), b.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got, b)
	kinds, err := conn.ListKinds(t.Context(), b.ID)
	testutil.NoError(t, err)
	for _, k := range kinds.Kinds {
		testutil.Equal(t, k.Key != taskKind, true)
	}
}

func TestMigrationRejectsSourceEditsDuringImport(t *testing.T) {
	database := migrationDB(t)
	role := migrationRole(t, database, "Changing history")
	item, err := migrationtest.Post(database, role.ID, "fyi", "Expected item", "")
	testutil.NoError(t, err)
	conn := migrationClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/items/import" {
				if err := migrationtest.EditBody(database, item.ID, "concurrent edit"); err != nil {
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
	var largest int
	err := importBatches(t.Context(), nil, []client.ImportItem{item}, &largest, nil)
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

// Takk stores an open todo pinned to an older definition at version 4.
func TestMigrationAcceptsRepinnedOpenTodo(t *testing.T) {
	database := migrationDB(t)
	role := migrationRole(t, database, "Old todo")
	todo, err := migrationtest.Post(database, role.ID, "todo", "Story", "body")
	testutil.NoError(t, err)
	conn := migrationClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, "/kinds") || r.Method != http.MethodGet {
				next.ServeHTTP(w, r)
				return
			}
			recorded := httptest.NewRecorder()
			next.ServeHTTP(recorded, r)
			var list client.KindList
			testutil.NoError(t, json.Unmarshal(recorded.Body.Bytes(), &list))
			for n := range list.Kinds {
				if list.Kinds[n].Key == "todo" {
					list.Kinds[n].Version = 3
				}
			}
			_ = json.NewEncoder(w).Encode(list)
		})
	})
	_, err = Run(t.Context(), database, conn, testTarget, "")
	testutil.NoError(t, err)
	got, err := conn.GetItem(t.Context(), todo.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.KindVersion, 4)
}
