package doctor

import (
	"context"
	"fmt"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
)

// CheckBoard reports Takk health independently of the binary-skew verdict.
func CheckBoard(ctx context.Context, cfg config.BoardConfig) string {
	if !cfg.BoardEnabled() {
		return "\nBoard service (Takk): DISABLED ([board] enabled = false)\n"
	}
	version, err := takkconn.Health(ctx, cfg)
	if err != nil {
		return fmt.Sprintf("\nBoard service (Takk): UNAVAILABLE (%v)\n", err)
	}
	if version == "" {
		return "\nBoard service (Takk): REACHABLE (version unknown)\n"
	}
	return fmt.Sprintf("\nBoard service (Takk): REACHABLE (version %s)\n", version)
}
