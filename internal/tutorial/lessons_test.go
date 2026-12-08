package tutorial

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/tui/keymap"
)

// Every step's goal must be a known kind, every {key:...} reference must
// resolve through the real default keymap, and the closing step must be the
// only goal-less step.
func TestLessonContentIsValid(t *testing.T) {
	km := keymap.DefaultKeymap()
	for _, l := range Lessons {
		if len(l.Steps) < 2 {
			t.Fatalf("lesson %s needs steps plus a closing step", l.ID)
		}
		for i, st := range l.Steps {
			if !st.Goal.Kind.Valid() {
				t.Errorf("%s/%s: unknown goal kind %q", l.ID, st.ID, st.Goal.Kind)
			}
			if (st.Goal.Kind == GoalNone) != (i == len(l.Steps)-1) {
				t.Errorf("%s/%s: only the closing step may be goal-less", l.ID, st.ID)
			}
			if st.Goal.Kind == GoalTabSwitched && st.Goal.Tab == "" {
				t.Errorf("%s/%s: tab goal needs a tab", l.ID, st.ID)
			}
			if st.Title == "" || st.Instruction == "" {
				t.Errorf("%s/%s: title and instruction required", l.ID, st.ID)
			}
			for _, txt := range []string{st.Instruction, st.Hint} {
				for _, ref := range KeyRefs(txt) {
					ctx, _, ok := strings.Cut(ref, ".")
					if !ok {
						t.Errorf("%s/%s: bad key ref %q", l.ID, st.ID, ref)
						continue
					}
					if _, found := km.BindingFor(keymap.Context(ctx), keymap.Action(ref)); !found {
						t.Errorf("%s/%s: key ref %q has no binding", l.ID, st.ID, ref)
					}
				}
			}
		}
	}
}
