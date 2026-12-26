package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/argus-foundry/argus/internal/api"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/takk/client"
	"github.com/argus-foundry/takk/embed"
)

type takkDecideFixture struct {
	database *db.DB
	store    board.Store
	close    func()
}

func newTakkDecideFixture(database *db.DB, srv *api.Server, home string, port int) (*takkDecideFixture, error) {
	ctx := context.Background()
	takk, err := embed.New(ctx, embed.Options{
		DataDir:               filepath.Join(home, "takk"),
		TrustedOrigins:        []string{fmt.Sprintf("http://127.0.0.1:%d", port)},
		TrustForwardedHeaders: true,
		TaskBoards:            &embed.TaskBoards{Kind: board.TaskKind, ExternalKeyPrefix: board.TaskBoardKeyPrefix},
		LocalFilesBaseURL:     api.LocalFilesBaseURL,
	})
	if err != nil {
		return nil, err
	}
	listener := httptest.NewServer(takk)
	closeFixture := func() {
		listener.Close()
		_ = takk.Close()
	}
	boot, err := takk.Bootstrap(ctx, embed.BootstrapOptions{
		AdministratorID: "argus", HumanID: "argus-human", HumanName: "Aaron",
	})
	if err != nil {
		closeFixture()
		return nil, err
	}
	conn, err := client.New(listener.URL, boot.AdministratorToken, listener.Client())
	if err != nil {
		closeFixture()
		return nil, err
	}
	store, err := board.NewTakkStore(ctx, database, conn, "argus-human")
	if err != nil {
		closeFixture()
		return nil, err
	}
	if err := srv.SetTakkDecide(listener.URL); err != nil {
		closeFixture()
		return nil, err
	}
	srv.SetBoardStore(store)
	return &takkDecideFixture{database: database, store: store, close: closeFixture}, nil
}

func (f *takkDecideFixture) seed(w http.ResponseWriter, r *http.Request) {
	orch, err := f.database.HeraOrchestratorByName("demo-orch")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	role, err := f.database.HeraRoleByName(orch.ID, "coordinator")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if r.URL.Query().Get("items_left") == "1" {
		f.seedItemsLeft(w)
		return
	}
	if r.URL.Query().Get("todo") == "1" {
		item, err := f.store.PostHeraBoardItem(role.ID, "todo", "Write the runbook", "Cover the rollback.")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int64{"role_id": role.ID, "item_id": item.ID})
		return
	}
	if r.URL.Query().Get("action") == "1" {
		blocking := true
		item, err := f.store.PostHeraBoardItemWithMetadata(role.ID, "action", "Grant production access", "Add the deploy key to the host.",
			db.HeraBoardMetadataPatch{Blocking: &blocking})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int64{"role_id": role.ID, "item_id": item.ID})
		return
	}
	body := "Choose whether to ship. See the [release notes](https://example.com/releases)."
	if r.URL.Query().Get("file") == "1" {
		body += "\n\n- ~/test-proj/viewer-report.md\n- ~/test-proj/viewer-page.html\n- ~/test-proj/viewer-shot.png\n- ~/.sketch/staging/foo/report.html"
		body += "\n- `" + filepath.Join(os.Getenv("HOME"), "test-proj", "viewer-note.txt") + "`"
	}
	if r.URL.Query().Get("markdown") == "1" {
		body = "Check the *italic* and _underscored_ words.\n\n" +
			"| Check | Result | Notes |\n|:--|--:|---|\n| build | pass | a-long-unbroken-value-that-needs-the-table-to-scroll-sideways |\n\n" +
			"> [!WARNING]\n> Do not deploy yet.\n\n" +
			"- outer\n  - inner\n    1. innermost\n\n" +
			"<details>\n<summary>Evidence</summary>\n\nHidden evidence line.\n\n</details>\n\n" +
			"See `" + filepath.Join(os.Getenv("HOME"), "test-proj", "viewer-note.txt") + "`"
	}
	item, err := f.store.PostHeraBoardItem(role.ID, "decision", "Approve the release", body, &db.HeraBoardStructure{
		Options: []db.HeraBoardOption{
			{ID: "ship", Label: "Ship", Summary: "Release now"},
			{ID: "wait", Label: "Wait", Summary: "Review first"},
		},
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int64{"role_id": role.ID, "item_id": item.ID})
}

// seedItemsLeft posts one item of each built-in kind on a board of its own, so
// no other test's items are in the count.
func (f *takkDecideFixture) seedItemsLeft(w http.ResponseWriter) {
	orch, err := f.database.CreateHeraOrchestrator(fmt.Sprintf("items-left-%d", time.Now().UnixNano()), "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	role, err := f.database.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "coordinator", Kind: db.HeraKindCoordinator})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	blocking, state := true, "pending"
	ids := map[string]int64{"role_id": role.ID}
	for _, kind := range []string{"decision", "fyi", "action", "todo", db.HeraBoardKindTask} {
		var item *db.HeraBoardItem
		var structure *db.HeraBoardStructure
		patch := db.HeraBoardMetadataPatch{}
		switch kind {
		case "decision":
			structure = &db.HeraBoardStructure{Options: []db.HeraBoardOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}
		case "action":
			patch.Blocking = &blocking
		case db.HeraBoardKindTask:
			patch.Task = &db.HeraBoardTaskPatch{State: &state}
		}
		if structure != nil {
			item, err = f.store.PostHeraBoardItem(role.ID, kind, "Items left "+kind, "", structure)
		} else {
			item, err = f.store.PostHeraBoardItemWithMetadata(role.ID, kind, "Items left "+kind, "", patch)
		}
		if err != nil {
			http.Error(w, kind+": "+err.Error(), http.StatusInternalServerError)
			return
		}
		ids[kind] = item.ID
	}
	trigger := "after the release"
	later := false
	waiting, err := f.store.PostHeraBoardItemWithMetadata(role.ID, "action", "Items left waiting", "",
		db.HeraBoardMetadataPatch{Blocking: &later, Trigger: &trigger})
	if err != nil {
		http.Error(w, "waiting action: "+err.Error(), http.StatusInternalServerError)
		return
	}
	ids["waiting"] = waiting.ID
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ids)
}

// notices delivers pending board receipts and returns the coordinator's unread
// mail, so a browser test can read what the agent was told.
func (f *takkDecideFixture) notices(w http.ResponseWriter, r *http.Request) {
	role, err := strconv.ParseInt(r.URL.Query().Get("role_id"), 10, 64)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	drainer, ok := f.store.(interface{ DrainNotices(context.Context) error })
	if !ok {
		http.Error(w, "board store cannot deliver notices", http.StatusInternalServerError)
		return
	}
	if err := drainer.DrainNotices(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	messages, err := f.database.HeraInbox(role)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(messages)
}
