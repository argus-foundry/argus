package agent

import (
	"time"

	"github.com/argus-foundry/argus/internal/boardhint"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
)

// WithBoardHint returns text as it should be typed into task's session: with
// the board hint appended on the same line when the task's family takes its
// hint this way, text is Argus-originated and a trigger applies. hint is nil
// otherwise. A history that cannot be read means no hint, with err for the log.
func WithBoardHint(task *model.Task, cfg config.Config, text string, now time.Time) (out string, hint *boardhint.Hint, err error) {
	if task == nil || !cfg.Board.HintEnabled() || !boardhint.IsArgusNotice(text) {
		return text, nil, nil
	}
	backend, err := ResolveBackend(task, cfg)
	if err != nil {
		return text, nil, err
	}
	read := FamilyOf(backend.Command).HintHistory
	if read == nil {
		return text, nil, nil
	}
	history, err := read(task, cfg)
	if err != nil {
		return text, nil, err
	}
	turns, away := cfg.Board.HintThresholds()
	h, ok := boardhint.Decide(history, now, turns, away)
	if !ok {
		return text, nil, nil
	}
	return text + " (" + h.Text + ")", &h, nil
}

// readCodexHintHistory reads the task's own Codex rollout. A task with no
// rollout yet has an empty history.
func readCodexHintHistory(task *model.Task, cfg config.Config) (boardhint.History, error) {
	f, _, _, err := openCodexTaskRollout(task, cfg)
	if err != nil || f == nil {
		return boardhint.History{}, err
	}
	defer f.Close() //nolint:errcheck // read-only handle
	info, err := f.Stat()
	if err != nil {
		return boardhint.History{}, err
	}
	return boardhint.ReadCodex(f, info.Size())
}
