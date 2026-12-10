package tui

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestLaunchPreviewDrawsSeparateFromTheModelPin(t *testing.T) {
	f := NewNewTaskForm(map[string]config.Project{"repo": {}}, "repo", map[string]config.Backend{"pi": {Command: "pi"}}, "pi")
	f.SetRect(0, 0, 80, 24)
	f.launchPreview = "Would launch: pi → openai-codex/gpt-6.2-sol"
	sim := drawSim(t)
	f.Draw(sim)
	var rendered strings.Builder
	_, h := sim.Size()
	for row := range h {
		rendered.WriteString(simRowText(sim, row))
	}
	testutil.Contains(t, rendered.String(), "Would launch: pi → openai-codex/gpt-6.2-sol")
	testutil.Equal(t, f.Task().Model, "")
}
