package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/argus-foundry/argus/internal/config"
)

const (
	configKeyAssistantDefault = "assistants.default"
	configKeyAssistantTargets = "assistants.targets"
)

// SetDefaultAssistant stores the default assistant name ("" clears it).
func (d *DB) SetDefaultAssistant(name string) error {
	return d.SetConfigValue(configKeyAssistantDefault, name)
}

// SetAssistantTarget adds or replaces one stored target.
func (d *DB) SetAssistantTarget(name string, target config.AssistantTarget) error {
	return d.editAssistantTargets(func(m map[string]config.AssistantTarget) { m[name] = target })
}

// DeleteAssistantTarget removes one stored target.
func (d *DB) DeleteAssistantTarget(name string) error {
	return d.editAssistantTargets(func(m map[string]config.AssistantTarget) { delete(m, name) })
}

// AssistantsFromConfigToml reports which assistant keys config.toml defines.
func (d *DB) AssistantsFromConfigToml() config.AssistantSources {
	return d.cfgLoader.AssistantSources()
}

// editAssistantTargets rewrites the stored map only, so config.toml entries are never copied into the DB.
func (d *DB) editAssistantTargets(edit func(map[string]config.AssistantTarget)) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	var raw string
	err := d.conn.QueryRow(`SELECT value FROM config WHERE key = ?`, configKeyAssistantTargets).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read assistant targets: %w", err)
	}
	targets := map[string]config.AssistantTarget{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &targets); err != nil {
			return errors.New("stored assistant targets are not valid JSON")
		}
	}
	edit(targets)
	out, err := json.Marshal(targets) //nolint:gosec // G117: the user's local config row is where the secret is stored
	if err != nil {
		return err
	}
	_, err = d.conn.Exec(`INSERT OR REPLACE INTO config (key, value) VALUES (?, ?)`, configKeyAssistantTargets, string(out))
	return err
}
