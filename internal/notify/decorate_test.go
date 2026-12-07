package notify

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDecorator(t *testing.T) {
	for name, tc := range map[string]struct {
		suffix, want string
		replace      bool
		submitted    int
	}{
		"appends":                    {suffix: " (hint)", want: "[argus] hi (hint)", submitted: 1},
		"a rewrite is ignored":       {suffix: "other", replace: true, want: "[argus] hi"},
		"no change reports as given": {want: "[argus] hi", submitted: 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newFakeRunner()
			sess := r.addSession("t1", true)
			n := newTestNotifier(r, fakeNoFocus{})
			submitted := 0
			n.SetDecorator(func(id, text string) (string, func()) {
				testutil.Equal(t, id, "t1")
				out := text + tc.suffix
				if tc.replace {
					out = tc.suffix
				}
				return out, func() { submitted++ }
			})
			defer n.ReliableNotify("t1", "[argus] hi", "d1", NotifyOpts{})()
			n.Reconcile(time.Now())

			var typed []string
			for _, w := range sess.allWrites() {
				if s := string(w); s != "\r" && s != "\x15" {
					typed = append(typed, s)
				}
			}
			testutil.DeepEqual(t, typed, []string{tc.want})
			testutil.Equal(t, submitted, tc.submitted)
		})
	}
}
