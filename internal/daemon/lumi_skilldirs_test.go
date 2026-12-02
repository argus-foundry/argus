package daemon

import (
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestLumiSkillDirs_DraftsAreNotTheKBOrLiveSkills(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	d := lumiSkillDirs()
	testutil.Equal(t, d.User, filepath.Join(home, ".claude", "skills"))
	testutil.Equal(t, d.Drafts, filepath.Join(home, ".argus", "skill-drafts"))
	testutil.NotEqual(t, d.Drafts, d.User)
}
