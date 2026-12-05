package skills

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBuiltinHandoffRequestsDefaultBackend(t *testing.T) {
	body, ok := ReadBuiltin("argus-handoff")
	testutil.True(t, ok)
	_, call, found := strings.Cut(body, "Call `mcp__argus__task_create` with:")
	testutil.True(t, found)
	args, _, found := strings.Cut(call, "**Prompt contents, in order:**")
	testutil.True(t, found)
	testutil.Contains(t, args, "Otherwise omit `backend` and pass `use_default_backend`: `true`")
	testutil.Contains(t, args, "in both modes and keep the same selection on retries")
}
