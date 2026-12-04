package agent

import (
	"errors"
	"os"
	"syscall"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/transcriptstate"
)

type checklistReader func(*model.Task, config.Config, *transcriptstate.Checklist) error

// ReadChecklist updates a local transcript tail for the task's recorded conversation.
func ReadChecklist(task *model.Task, cfg config.Config, tail *transcriptstate.Checklist) error {
	backend, err := ResolveBackend(task, cfg)
	if err != nil {
		return err
	}
	if read := FamilyOf(backend.Command).ChecklistReader; read != nil {
		return read(task, cfg, tail)
	}
	*tail = transcriptstate.Checklist{}
	return nil
}

func readClaudeChecklist(task *model.Task, cfg config.Config, tail *transcriptstate.Checklist) error {
	path, err := claudeTranscriptPath(task, cfg)
	if err != nil {
		return err
	}
	if path == "" {
		*tail = transcriptstate.Checklist{}
		return nil
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		*tail = transcriptstate.Checklist{}
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // read-only handle
	return tail.Read(f, false)
}

func readCodexChecklist(task *model.Task, cfg config.Config, tail *transcriptstate.Checklist) error {
	f, _, _, err := openCodexTaskRollout(task, cfg)
	if err != nil {
		return err
	}
	if f == nil {
		*tail = transcriptstate.Checklist{}
		return nil
	}
	defer f.Close() //nolint:errcheck // read-only handle
	return tail.Read(f, true)
}
