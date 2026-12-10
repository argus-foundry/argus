package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestObservedPiModelRequiresMatchingTranscript(t *testing.T) {
	home, worktree := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".pi", "agent", "sessions", piEncodeCwd(worktree))
	testutil.NoError(t, os.MkdirAll(dir, 0o700))
	p := filepath.Join(dir, "stamp_session.jsonl")
	testutil.NoError(t, os.WriteFile(p, []byte("{\"type\":\"model_change\",\"provider\":\"anthropic\",\"modelId\":\"claude-sonnet-5-5\"}\n{\"type\":\"model_change\",\"provider\":\"openai-codex\",\"modelId\":\"gpt-6.2-sol\"}\n{\"type\":\"model_change\",\"provider\":\"x\",\"modelId\":\"torn\"}"), 0o600))
	now := time.Now()
	testutil.Equal(t, observedPiModel(worktree, "session", now.Add(-time.Hour)), launchSol)
	testutil.Equal(t, observedPiModel(worktree, "different", now.Add(-time.Hour)), "")
	testutil.Equal(t, observedPiModel(worktree, "session", now.Add(time.Hour)), "")
}
