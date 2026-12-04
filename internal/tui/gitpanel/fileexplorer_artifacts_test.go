package gitpanel

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/theme"
)

func TestFilePanel_ArtifactRows(t *testing.T) {
	fp := NewFilePanel()
	sim := newSim(t, 50, 15)
	fp.SetRect(0, 0, 50, 15)
	files := []gitutil.ChangedFile{{Path: "Artifacts", Status: "M"}, {Path: "report.txt", Status: "A"}}
	fp.SetFiles(files)
	report := &model.Artifact{Name: "Task report\n2026", Filename: "report.txt"}
	fp.SetArtifacts([]*model.Artifact{report})
	fp.Draw(sim)
	out := readScreen(sim)
	testutil.Contains(t, out, "Workspace (2)")
	testutil.Contains(t, out, "✦ Artifacts")
	testutil.False(t, strings.Contains(out, "Task report"))
	glyph, style, _ := sim.Get(6, 3) // sparkle in the third rendered row
	testutil.Equal(t, glyph, "✦")
	fg, _, _ := style.Decompose()
	testutil.Equal(t, fg, theme.ColorTitle)

	// Git diff navigation stops at the final Git file, even when an artifact
	// uses exactly the same filename.
	fp.DiffCursorDown()
	fp.DiffCursorDown()
	testutil.DeepEqual(t, fp.SelectedFile(), &files[1])
	testutil.Nil(t, fp.SelectedArtifact())
	fp.CursorDown()
	testutil.Nil(t, fp.SelectedFile())
	testutil.True(t, fp.ToggleArtifactFolder())
	fp.Draw(sim)
	testutil.Contains(t, readScreen(sim), "Task report�2026")
	fp.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(8, 4, tcell.Button1, 0), func(tview.Primitive) {})
	testutil.Equal(t, fp.SelectedArtifact(), report)
	testutil.False(t, fp.ToggleArtifactFolder())

	// A Git rebuild and a new registration must not move the selected artifact.
	fp.SetFiles(files[:1])
	fp.SetArtifacts([]*model.Artifact{{Name: "Newest", Filename: "new.txt"}, report})
	testutil.Equal(t, fp.SelectedArtifact(), report)
	fp.CursorUp()
	fp.CursorUp()
	testutil.Nil(t, fp.SelectedArtifact())
	testutil.True(t, fp.ToggleArtifactFolder())
	fp.CursorUp()
	testutil.DeepEqual(t, fp.SelectedFile(), &files[0])

	fp.Clear()
	fp.Draw(sim)
	testutil.False(t, strings.Contains(readScreen(sim), "Artifacts"))
}

func TestFilePanel_ClipsWideArtifactTitle(t *testing.T) {
	fp := NewFilePanel()
	sim := newSim(t, 13, 6)
	fp.SetRect(0, 0, 13, 6)
	fp.SetArtifacts([]*model.Artifact{{Name: "a界語", Filename: "report.txt"}})
	fp.ToggleArtifactFolder()
	fp.Draw(sim)
	out := readScreen(sim)
	testutil.Contains(t, out, "a界")
	testutil.False(t, strings.Contains(out, "語"))
}

func TestFilePanel_ArtifactsWithoutFiles(t *testing.T) {
	fp := NewFilePanel()
	fp.SetArtifacts([]*model.Artifact{{Name: "Only report", Filename: "report.txt"}})
	testutil.True(t, fp.OnArtifactRow())
	testutil.True(t, fp.ToggleArtifactFolder())
	fp.CursorDown()
	testutil.NotNil(t, fp.SelectedArtifact())
	fp.SetArtifacts(nil)
	testutil.False(t, fp.OnArtifactRow())
	testutil.Nil(t, fp.SelectedArtifact())
	testutil.Equal(t, fp.CursorIndex(), 0)
}
