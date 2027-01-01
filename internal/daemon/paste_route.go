package daemon

import (
	"log/slog"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/db"
)

// PasteRoute tells the notifier which tasks' CLIs need bracketed-paste delivery.
func PasteRoute(database *db.DB) func(string) bool {
	return func(taskID string) bool {
		task, err := database.Get(taskID)
		if err != nil {
			slog.Warn("[notify] paste route: task unreadable, typing raw", "task", taskID, "err", err)
			return false
		}
		return agent.DeliversAsPaste(task, database.Config())
	}
}
