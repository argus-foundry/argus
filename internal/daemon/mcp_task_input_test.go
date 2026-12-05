package daemon

import (
	"testing"

	"github.com/argus-foundry/argus/internal/mcp"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestHeadlessInputFromMCP(t *testing.T) {
	got := headlessInputFromMCP(mcp.TaskCreateInput{
		Name:             "n",
		Prompt:           "p",
		Project:          "proj",
		Backend:          "codex-work",
		Model:            "opus",
		AutoName:         true,
		BaseBranch:       "argus/base",
		Account:          "work",
		InheritedAccount: true,
		SandboxOverride:  "enabled",
	})
	want := HeadlessInput{
		Name:             "n",
		Prompt:           "p",
		Project:          "proj",
		Backend:          "codex-work",
		Model:            "opus",
		AutoName:         true,
		BaseBranch:       "argus/base",
		Account:          "work",
		InheritedAccount: true,
		SandboxOverride:  "enabled",
	}
	testutil.DeepEqual(t, got, want)
	testutil.DeepEqual(t, headlessInputFromMCP(mcp.TaskCreateInput{UseDefaultBackend: true}), HeadlessInput{UseDefaultBackend: true})
}
