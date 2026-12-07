package board

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func TestProjectKindsHidesIntegrationFieldsAndNamesTask(t *testing.T) {
	got := ProjectKinds([]client.Kind{
		{Key: "fyi", Label: "FYI", Purpose: "  Info\nfor Aaron "},
		{Key: TaskKind, Label: "Task", Purpose: "Track work.", Fields: []client.Field{
			{Key: "state", Type: client.FieldText, IntegrationOnly: true},
			{Key: "note", Type: client.FieldText, Required: true},
		}},
	})
	testutil.Equal(t, len(got), 2)
	testutil.Equal(t, got[1].Key, "task")
	testutil.Equal(t, len(got[1].Fields), 1)
	testutil.Equal(t, got[1].Fields[0].Key, "note")
}

func TestRenderKindsSectionAndOrientationOmission(t *testing.T) {
	section := RenderKindsSection([]Kind{{Key: "fyi", Label: "FYI", Guidance: "Info\nfor Aaron"}, {Key: "local/review", Label: "Review", Guidance: "Review it."}})
	testutil.Contains(t, section, "Board kinds")
	testutil.Contains(t, section, "hera_board_kinds")
	testutil.Contains(t, section, "- fyi (FYI): Info for Aaron\n")
	testutil.Contains(t, section, "- local/review (Review): Review it.\n")

	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	testutil.Equal(t, OrientationKinds(Disabled(database), 0), "")
	testutil.Equal(t, OrientationKinds(Unavailable(database, ErrBoardUnavailable), 0), "")
	testutil.Equal(t, OrientationKinds(nil, 0), "")
}

func TestValidCustomKindKey(t *testing.T) {
	for key, want := range map[string]bool{"local/review": true, "a-b/c_d1": true, "fyi": false, TaskKind: false, "Local/x": false, "local/": false, "/x": false, "": false} {
		testutil.Equal(t, ValidCustomKindKey(key), want)
	}
}

func TestItemErrorPassesReasonVerbatim(t *testing.T) {
	off := &client.Error{StatusCode: 400, Code: "invalid", Message: "invalid: kind local/review is turned off in Settings > Kinds; the owner can turn it on there"}
	err := itemError("post item", off)
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	testutil.Contains(t, err.Error(), "turned off in Settings > Kinds")
	other := &client.Error{StatusCode: 400, Code: "invalid", Message: "invalid: body too long"}
	err = itemError("post item", other)
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	testutil.Contains(t, err.Error(), "body too long")
	err = itemError("post item", &client.Error{StatusCode: 400, Code: "invalid"})
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	testutil.Contains(t, err.Error(), "Takk refused post item without a reason")
}

func TestPublishKindManagedInSettingsIsAClearError(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	var conflict string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"boards":[]}`))
			return
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = fmt.Fprintf(w, `{"code":"conflict","message":%q}`, conflict)
	}))
	t.Cleanup(server.Close)
	conn, err := client.New(server.URL, "token", server.Client())
	testutil.NoError(t, err)

	conflict = "conflict: kind argus/task is managed in Settings"
	_, err = NewTakkStore(t.Context(), database, conn, "argus-human")
	testutil.True(t, err != nil)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.True(t, strings.Contains(err.Error(), "Settings > Kinds"))

	// A plain version conflict still means "already published": not an error.
	conflict = "conflict"
	_, err = NewTakkStore(t.Context(), database, conn, "argus-human")
	testutil.NoError(t, err)
}

func TestRenderKindsSectionKeepsFullGuidanceAndExactKeys(t *testing.T) {
	long := "A choice only the human can make, and your work depends on it. Post it, then keep going on whatever the choice does not block. Ask one question per item, give 2 to 4 options with what happens if each is chosen, and recommend one."
	kinds := ProjectKinds([]client.Kind{
		{Key: "decision", Label: "Decision", Purpose: long},
		{Key: TaskKind, Label: "Task", Purpose: "Track Argus-owned work."},
		{Key: "local/review", Label: "Review", Purpose: "First sentence. Second sentence.\nThird line."},
	})
	section := RenderKindsSection(kinds)
	testutil.Contains(t, section, "- decision (Decision): "+long+"\n") // not truncated
	testutil.Contains(t, section, "- local/review (Review): First sentence. Second sentence. Third line.\n")
	// The task kind is passed to hera_board_post as "task"; the section says so
	// and names the stored key rather than hiding the namespace.
	testutil.Contains(t, section, "- task (pass kind=\"task\"; Takk stores it as argus/task): Track Argus-owned work.\n")
}
