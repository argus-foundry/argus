package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"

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
