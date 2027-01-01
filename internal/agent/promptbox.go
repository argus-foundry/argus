package agent

import (
	"bytes"
	"strings"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
)

// pastePromptGlyph starts the input box of paste-delivery CLIs (Codex). The
// same glyph marks submitted messages in the conversation history.
const pastePromptGlyph = "›"

var (
	syncFrameEnd = []byte("\x1b[?2026l")
	cursorShow   = []byte("\x1b[?25h")
	cursorHide   = []byte("\x1b[?25l")
)

// DeliversAsPaste reports whether text typed into task's session must arrive
// as a bracketed paste (Family.PasteDelivery).
func DeliversAsPaste(task *model.Task, cfg config.Config) bool {
	if task == nil {
		return false
	}
	backend, err := ResolveBackend(task, cfg)
	if err != nil {
		return false
	}
	return FamilyOf(backend.Command).PasteDelivery
}

// PromptBox returns the text in a paste-delivery CLI's input box, from the
// nearest prompt glyph at or above the cursor through the cursor row. Only
// completed frames are read: mid-frame the cursor sits wherever the CLI is
// painting, which can be a history row. found=false when no box holds a
// visible cursor, such as while a dialog has replaced it.
func (r *ScreenRenderer) PromptBox(tail []byte, cols, rows int) (text string, found bool) {
	if i := bytes.LastIndex(tail, syncFrameEnd); i >= 0 {
		tail = tail[:i+len(syncFrameEnd)]
	}
	if bytes.LastIndex(tail, cursorHide) > bytes.LastIndex(tail, cursorShow) {
		return "", false
	}
	lines := strings.Split(r.render(tail, cols, rows), "\n")
	cursorRow := min(max(r.emu.CursorPosition().Y, 0), len(lines)-1)
	for row := cursorRow; row >= 0; row-- {
		first, ok := strings.CutPrefix(lines[row], pastePromptGlyph)
		if !ok {
			continue
		}
		return strings.TrimSpace(strings.Join(append([]string{first}, lines[row+1:cursorRow+1]...), "\n")), true
	}
	return "", false
}
