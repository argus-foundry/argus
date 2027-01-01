package daemon

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestPasteRoute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	defer func() { _ = d.Close() }()
	for _, backend := range []string{"codex", "claude"} {
		testutil.NoError(t, d.Add(&model.Task{ID: backend, Name: backend, Backend: backend}))
	}
	route := PasteRoute(d)
	testutil.True(t, route("codex"))
	testutil.False(t, route("claude"))
	testutil.False(t, route("missing"))
}
