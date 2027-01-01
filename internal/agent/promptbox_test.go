package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/backendkind"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// The recordings are codex-cli 0.177.4 at 120x40 against a fake model server.
func TestPromptBox_RealCodex(t *testing.T) {
	for _, tc := range []struct {
		file  string
		holds bool
	}{
		{"codex_box_stuck.bin", true}, // raw text; Enter became a new line
		{"codex_box_pasted.bin", true},
		{"codex_box_submitted.bin", false}, // also shown in the history
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + tc.file)
			testutil.NoError(t, err)
			r := &ScreenRenderer{}
			defer r.Close()
			testutil.Contains(t, r.render(data, 120, 40), "› [hera from coord]")
			text, found := r.PromptBox(data, 120, 40)
			testutil.True(t, found)
			testutil.Equal(t, strings.HasPrefix(text, "[hera from coord] msg #1"), tc.holds)
		})
	}
}

func TestPromptBox_Shapes(t *testing.T) {
	const history = "\x1b[2J\x1b[2;1H› old message\x1b[4;1H• reply"
	for name, tc := range map[string]struct {
		screen string
		want   string
		found  bool
	}{
		"box below history":   {history + "\x1b[8;1H› draft\x1b[8;8H\x1b[?25h", "draft", true},
		"wrapped box":         {history + "\x1b[8;1H› one\x1b[9;1H  two\x1b[9;6H\x1b[?25h", "one\n  two", true},
		"new line after text": {"\x1b[2J\x1b[8;1H› one\x1b[9;3H\x1b[?25h", "one", true},
		"no prompt":           {"\x1b[2J\x1b[4;1Hworking\x1b[?25h", "", false},
		"cursor hidden":       {history + "\x1b[?25l", "", false},
		"half-drawn frame is ignored": {
			"\x1b[?2026h\x1b[2J\x1b[8;1H› draft\x1b[8;8H\x1b[?25h\x1b[?2026l\x1b[?2026h\x1b[?25l\x1b[2J\x1b[2;1H› old", "draft", true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := &ScreenRenderer{}
			defer r.Close()
			text, found := r.PromptBox([]byte(tc.screen), 80, 24)
			testutil.Equal(t, found, tc.found)
			testutil.Equal(t, text, tc.want)
		})
	}
}

func TestDeliversAsPaste(t *testing.T) {
	for _, f := range families {
		testutil.Equal(t, f.PasteDelivery, f.Kind == backendkind.Codex)
	}
	cfg := config.Config{Backends: map[string]config.Backend{"cx": {Command: "codex"}, "cl": {Command: "claude"}}}
	testutil.True(t, DeliversAsPaste(&model.Task{Backend: "cx"}, cfg))
	testutil.False(t, DeliversAsPaste(&model.Task{Backend: "cl"}, cfg))
	testutil.False(t, DeliversAsPaste(&model.Task{Backend: "gone"}, cfg))
	testutil.False(t, DeliversAsPaste(nil, cfg))
}
