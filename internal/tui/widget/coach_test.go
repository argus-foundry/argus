package widget

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/tutorial"
	"github.com/gdamore/tcell/v2"
)

func coachScreen(t *testing.T, w, h int, v tutorial.View, legend []tutorial.Segment) string {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	s.SetSize(w, h)
	c := NewCoachPanel()
	c.SetRect(0, 0, w, h)
	c.SetContent(v, legend)
	c.Draw(s)
	s.Show()
	cells, cw, ch := s.GetContents()
	var b strings.Builder
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			if r := cells[y*cw+x].Runes; len(r) > 0 {
				b.WriteRune(r[0])
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestCoachPanelDrawsContent(t *testing.T) {
	v := tutorial.View{
		Lesson: "Getting around", Step: 2, Total: 7, Flash: "Switched to Projects",
		Segments: []tutorial.Segment{{Text: "Press "}, {Text: "1", Key: true}, {Text: " to come back to the Tasks tab."}},
		Hint:     []tutorial.Segment{{Text: "Try "}, {Text: "1", Key: true}, {Text: "."}},
	}
	legend := []tutorial.Segment{{Text: "ctrl+t", Key: true}, {Text: " hide/show"}}
	out := coachScreen(t, 60, CoachHeight, v, legend)
	for _, want := range []string{"Tutorial · Getting around · step 2 of 7", "✓ Switched to Projects", "Press 1 to come back to the Tasks tab.", "Hint: Try 1.", "ctrl+t hide/show"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestCoachPanelWrapsLongInstruction(t *testing.T) {
	long := strings.Repeat("word ", 30)
	v := tutorial.View{Lesson: "L", Step: 1, Total: 2, Segments: []tutorial.Segment{{Text: long}}}
	out := coachScreen(t, 40, CoachHeight, v, nil)
	if got := strings.Count(out, "word"); got < 4 {
		t.Errorf("wrapped text lost words: %d\n%s", got, out)
	}
	for _, line := range strings.Split(out, "\n") {
		if len([]rune(line)) > 40 {
			t.Errorf("line overflows width: %q", line)
		}
	}
}

func TestCoachPanelTinyAndEmptyAreSafe(t *testing.T) {
	_ = coachScreen(t, 3, 3, tutorial.View{}, nil)
	c := NewCoachPanel()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	c.SetRect(0, 0, 40, CoachHeight)
	c.Draw(s) // never given content: draws nothing, must not panic
}
