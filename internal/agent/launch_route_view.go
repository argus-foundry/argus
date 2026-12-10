package agent

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/model"
)

// AppliedLaunchRoute reports the last routed launch and an independent Pi
// transcript observation, when the exact session ID can be identified.
func AppliedLaunchRoute(database *db.DB, task *model.Task) (launchrouting.Projection, error) {
	p, err := database.LaunchDecision(task.ID)
	if err == nil && p.State == "applied" && task.Backend == p.Decision.Target.Backend {
		p.ObservedModel = observedPiModel(task.Worktree, task.SessionID, p.At)
	}
	return p, err
}

var safePiModel = regexp.MustCompile(`^[[:alnum:]][[:alnum:]_.:/+-]{0,159}$`)

func observedPiModel(worktree, sessionID string, launched time.Time) string {
	if worktree == "" || sessionID == "" || filepath.Base(sessionID) != sessionID {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(home, ".pi", "agent", "sessions", piEncodeCwd(worktree))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.Type() != 0 || !strings.HasSuffix(entry.Name(), "_"+sessionID+".jsonl") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().Before(launched) {
			continue
		}
		return readPiModelTail(filepath.Join(dir, entry.Name()), info.Size())
	}
	return ""
}

func readPiModelTail(path string, size int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close() //nolint:errcheck // read-only transcript
	const maxTail = 512 << 10
	off := max(0, size-maxTail)
	reader := bufio.NewReader(io.NewSectionReader(f, off, maxTail))
	if off > 0 {
		_, _ = reader.ReadString('\n') // discard the initially truncated entry
	}
	var model string
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			break // never use a partially written event
		}
		var entry struct {
			Type     string `json:"type"`
			Provider string `json:"provider"`
			ModelID  string `json:"modelId"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.Type == "model_change" && safePiModel.MatchString(entry.Provider) && safePiModel.MatchString(entry.ModelID) {
			model = entry.Provider + "/" + entry.ModelID
		}
	}
	return model
}
