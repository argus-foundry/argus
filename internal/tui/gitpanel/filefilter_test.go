package gitpanel

import (
	"errors"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestFilePanel_FilterProjection(t *testing.T) {
	fp := NewFilePanel()
	fp.SetRect(0, 0, 60, 16)
	sim := newSim(t, 60, 16)
	root := gitutil.ChangedFile{Path: "a.txt", Status: "M"}
	fp.SetFiles([]gitutil.ChangedFile{root, {Path: "nested/", IsDir: true}})
	art := &model.Artifact{Name: "Unrelated report", Filename: "a.txt"}
	fp.SetArtifacts([]*model.Artifact{art})
	fp.SetFocused(true)

	fp.BeginFileFilter()
	fp.PasteHandler()("NESTED\n界", nil)
	testutil.True(t, fp.NeedsUntrackedFiles(false))
	testutil.Nil(t, fp.SelectedFile())
	fp.Draw(sim)
	testutil.Contains(t, readScreen(sim), "Looking for matches")
	testutil.Contains(t, readScreen(sim), "Artifacts")
	// When Git has no selection, the artifact row must not look selected.
	marker, _, _ := sim.Get(2, 2)
	testutil.Equal(t, marker, " ")
	testutil.False(t, fp.OnArtifactRow())

	fp.SetUntrackedFiles(nil, errors.New("offline"))
	fp.Draw(sim)
	testutil.Contains(t, readScreen(sim), "Could not search all changes")
	testutil.False(t, fp.NeedsUntrackedFiles(false))
	testutil.True(t, fp.NeedsUntrackedFiles(true))

	match := gitutil.ChangedFile{Path: "nested/sub/界.go", Status: "??"}
	fp.SetUntrackedFiles([]gitutil.ChangedFile{
		match, {Path: "nested/other.txt"}, {Path: "nested-fake/界.go"},
	}, nil)
	fp.Draw(sim)
	out := readScreen(sim)
	testutil.Contains(t, out, "nested/sub/界")
	testutil.False(t, strings.Contains(out, "other.txt"))
	testutil.Equal(t, len(fp.rows), 1)
	testutil.DeepEqual(t, fp.SelectedFile(), &match)

	// Async tree expansions must not replace the filtered rows.
	fp.SetDirChildren("nested/", []gitutil.ChangedFile{{Path: "nested/other.txt"}})
	testutil.DeepEqual(t, fp.SelectedFile(), &match)
	fp.HandleFileFilterKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	testutil.False(t, fp.EditingFileFilter())
	testutil.True(t, fp.HasFileQuery())

	fp.CursorDown()
	testutil.True(t, fp.ToggleArtifactFolder())
	fp.CursorDown()
	testutil.Nil(t, fp.SelectedFile())
	testutil.Equal(t, fp.SelectedArtifact(), art)
	fp.CursorUp()
	fp.CursorUp()
	testutil.DeepEqual(t, fp.SelectedFile(), &match)
	fp.ClearFileFilter()
	testutil.DeepEqual(t, fp.SelectedFile(), &root)
	testutil.Equal(t, fp.expanded["nested/"], false)
}

func TestFilePanel_FilterEditingAndViewport(t *testing.T) {
	fp := NewFilePanel()
	fp.SetRect(0, 0, 29, 8)
	sim := newSim(t, 29, 8)
	fp.SetGitSnapshot([]gitutil.ChangedFile{{Path: "\"quoted path\""}}, []gitutil.FileChange{
		{Path: "a/quoted path", Status: "A"},
		{Path: "b/quoted path", Status: "R"},
	})
	fp.BeginFileFilter()
	p := fp.PasteHandler()
	p("quoted\tpath\x00", nil)
	key := func(k tcell.Key, r rune, mods tcell.ModMask) {
		fp.HandleFileFilterKey(tcell.NewEventKey(k, r, mods))
	}
	key(tcell.KeyRune, '界', 0)
	fp.Draw(sim)
	testutil.Contains(t, readScreen(sim), "No matching changed files")
	testutil.Nil(t, fp.SelectedFile())
	key(tcell.KeyBackspace2, 0, 0)
	key(tcell.KeyDown, 0, 0)
	testutil.DeepEqual(t, fp.SelectedFile(), &gitutil.ChangedFile{Path: "b/quoted path", Status: "R"})
	// Inserting a match before the selected row on refresh must preserve identity.
	fp.SetFiles([]gitutil.ChangedFile{{Path: "0/quoted path"}, {Path: "b/quoted path", Status: "R"}})
	testutil.DeepEqual(t, fp.SelectedFile(), &gitutil.ChangedFile{Path: "b/quoted path", Status: "R"})
	fp.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(4, 6, tcell.Button1, 0), func(tview.Primitive) {})
	testutil.Equal(t, fp.cursorPath(), "b/quoted path")
	fp.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(4, 1, tcell.Button1, 0), func(tview.Primitive) {})
	testutil.Equal(t, fp.cursorPath(), "0/quoted path")
	key(tcell.KeyBackspace, 0, tcell.ModAlt)
	testutil.Equal(t, fp.filter.query, "quoted ")
	key(tcell.KeyCtrlW, 0, 0)
	testutil.False(t, fp.HasFileQuery())
	p(strings.Repeat("界", 25), nil)
	fp.Draw(sim)
	testutil.Contains(t, readScreen(sim), "…界")
	key(tcell.KeyCtrlU, 0, 0)
	testutil.Equal(t, fp.filter.query, "")
	key(tcell.KeyEscape, 0, 0)
	testutil.False(t, fp.EditingFileFilter())
	p("ignored", nil)
	testutil.False(t, fp.HasFileQuery())
	fp.BeginFileFilter()
	p("quoted", nil)
	fp.Clear()
	testutil.False(t, fp.EditingFileFilter())
	testutil.False(t, fp.HasFileQuery())
	testutil.Nil(t, fp.SelectedFile())
}
