package config

import "fmt"

// DefaultBoardPort is the embedded Takk listener's default loopback port. 7745
// is avoided because Plannotator's daemon commonly holds it.
const DefaultBoardPort = 7746

// BoardConfig selects the Takk endpoint. URL overrides the embedded listener.
// Theme is the embedded Takk's initial web theme; a theme Takk has saved in its
// own data directory wins over it.
//
// Enabled is a pointer so an absent key (and any BoardConfig built in code)
// means "on". Use BoardEnabled, never the field. `enabled = false` wins over
// URL: no board of any kind runs.
type BoardConfig struct {
	Enabled *bool `toml:"enabled"`
	// SuppressStandalonePlugin keeps the standalone Takk Claude Code plugin out
	// of every session Argus spawns. Pointer: absent means on. Use
	// SuppressStandalonePluginEnabled, never the field.
	SuppressStandalonePlugin *bool  `toml:"suppress_standalone_plugin"`
	Port                     int    `toml:"port"`
	Theme                    string `toml:"theme"`
	URL                      string `toml:"url"`
	TokenFile                string `toml:"token_file"`
	HumanName                string `toml:"human_name"`
}

// BoardEnabled reports whether Argus runs a board at all. Default true.
func (c BoardConfig) BoardEnabled() bool { return c.Enabled == nil || *c.Enabled }

// StandaloneTakkPluginID is the `<plugin>@<marketplace>` id of the standalone
// Takk Claude Code plugin (Takk's .claude-plugin/marketplace.json names both
// "takk"). Argus's built-in board is the only board an Argus agent may use, so
// spawned Claude sessions disable this plugin through enabledPlugins. A rename
// is this one edit.
const StandaloneTakkPluginID = "takk@takk"

// StandaloneTakkDisabledEnv is the environment variable the standalone Takk
// plugin (v0.10.2+) honors to make its band, hooks and MCP server inert. It is
// exported into every spawned session regardless of backend.
const StandaloneTakkDisabledEnv = "TAKK_PLUGIN_DISABLED"

// SuppressStandalonePluginEnabled reports whether spawned sessions keep the
// standalone Takk plugin out. Default true.
func (c BoardConfig) SuppressStandalonePluginEnabled() bool {
	return c.SuppressStandalonePlugin == nil || *c.SuppressStandalonePlugin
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
