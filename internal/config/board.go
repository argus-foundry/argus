package config

import "fmt"

// DefaultBoardPort is the embedded Takk listener's default loopback port. 7745
// is avoided because Plannotator's daemon commonly holds it.
const DefaultBoardPort = 7746

// BoardConfig selects the Takk endpoint. URL overrides the embedded listener.
// Theme is the embedded Takk's initial web theme; a theme Takk has saved in its
// own data directory wins over it.
type BoardConfig struct {
	Port      int    `toml:"port"`
	Theme     string `toml:"theme"`
	URL       string `toml:"url"`
	TokenFile string `toml:"token_file"`
	HumanName string `toml:"human_name"`
}

// Board port bounds for the Settings page: unprivileged ports only.
const (
	MinBoardPort = 1024
	MaxBoardPort = 65535
)

// ValidateBoardPort checks a port for the embedded board listener. It must be
// unprivileged and must not collide with Argus's own REST or MCP listeners.
func ValidateBoardPort(port, apiPort, mcpPort int) error {
	switch {
	case port < MinBoardPort || port > MaxBoardPort:
		return fmt.Errorf("board port must be between %d and %d", MinBoardPort, MaxBoardPort)
	case port == apiPort:
		return fmt.Errorf("board port %d is the REST API port", port)
	case port == mcpPort:
		return fmt.Errorf("board port %d is the MCP port", port)
	}
	return nil
}

// BoardRestartCommand is the command the board's restart notices name to restart the launchd-managed daemon. `argus daemon
// restart` is deliberately not suggested: it runs the daemon in the foreground
// of the calling terminal, and launchd will not respawn it (KeepAlive is
// SuccessfulExit=false and the graceful stop exits 0).
const BoardRestartCommand = "launchctl kickstart -k gui/$(id -u)/com.drn.argus.daemon"
