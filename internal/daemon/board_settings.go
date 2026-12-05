package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/takk/embed"
)

// boardPortKey is the one Argus-owned field on Takk's Settings page. Every other
// setting on that page (theme, board defaults, ...) is stored and applied by
// Takk itself; Argus only owns what it owns: the embedded listener.
const boardPortKey = embed.HostSettingPrefix + "port"

// boardSettingsStore is the slice of *db.DB the port field needs.
type boardSettingsStore interface {
	Config() config.Config
	BoardPortFromConfigToml() bool
	SetConfigValue(key, value string) error
}

var _ boardSettingsStore = (*db.DB)(nil)

// boardHostSettings adds the listener port to the embedded Settings page. The
// port is persisted only: the running listener never moves, and the page shows
// a restart notice until the daemon restarts (Argus never restarts it).
type boardHostSettings struct {
	store       boardSettingsStore
	runningPort int
}

func (h *boardHostSettings) ReadSettings(context.Context) (embed.HostSettingsView, error) {
	cfg := h.store.Config()
	field := embed.SettingField{
		Key: boardPortKey, Group: "Listener", Label: "Board port",
		Description: "Loopback port the board listens on. Takes effect after the Argus daemon restarts.",
		Type:        "integer", Default: config.DefaultBoardPort, Value: cfg.Board.Port,
		RequiresRestart: true, RestartPending: cfg.Board.Port != h.runningPort,
	}
	if h.store.BoardPortFromConfigToml() {
		field.Unavailable = "Set in ~/.argus/config.toml. Edit it there."
	}
	return embed.HostSettingsView{
		Fields:         []embed.SettingField{field},
		RestartMessage: "Restart the Argus daemon (" + config.BoardRestartCommand + ") to apply the new board port.",
	}, nil
}

func (h *boardHostSettings) UpdateSettings(_ context.Context, changes map[string]json.RawMessage) error {
	raw, ok := changes[boardPortKey]
	if !ok {
		return nil
	}
	var port int
	if err := json.Unmarshal(raw, &port); err != nil {
		return fmt.Errorf("%w: board port must be a whole number", embed.ErrInvalid)
	}
	cfg := h.store.Config()
	if h.store.BoardPortFromConfigToml() {
		return fmt.Errorf("%w: board port is set in config.toml", embed.ErrInvalid)
	}
	if err := config.ValidateBoardPort(port, cfg.API.HTTPPort, cfg.KB.HTTPPort); err != nil {
		return fmt.Errorf("%w: %w", embed.ErrInvalid, err)
	}
	if err := h.store.SetConfigValue(db.ConfigKeyBoardPort, strconv.Itoa(port)); err != nil {
		slog.Error("[board-settings] store port failed", "err", err)
		return fmt.Errorf("store board port: %w", err)
	}
	slog.Info("[board-settings] board port saved; restart the daemon to apply", "port", port, "running", h.runningPort)
	return nil
}
