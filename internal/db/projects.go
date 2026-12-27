package db

import (
	"fmt"
	"strings"

	"github.com/argus-foundry/argus/internal/config"
)

func (d *DB) Projects() (map[string]config.Project, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rows, err := d.conn.Query(`SELECT name, path, branch, backend, sandbox_enabled, sandbox_deny_read, sandbox_extra_write, sandbox_allow_apple_events, profile FROM projects ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("query projects: %w", err)
	}
	defer rows.Close()

	projects := make(map[string]config.Project)
	for rows.Next() {
		var name string
		var p config.Project
		var sandboxEnabled, sandboxDenyRead, sandboxExtraWrite, sandboxAllowAppleEvents string
		if err := rows.Scan(&name, &p.Path, &p.Branch, &p.Backend, &sandboxEnabled, &sandboxDenyRead, &sandboxExtraWrite, &sandboxAllowAppleEvents, &p.Profile); err != nil {
			continue
		}
		decodeProjectSandbox(&p, sandboxEnabled, sandboxDenyRead, sandboxExtraWrite, sandboxAllowAppleEvents)
		projects[name] = p
	}
	return projects, nil
}

func decodeProjectSandbox(p *config.Project, enabled, denyRead, extraWrite, allowAppleEvents string) {
	switch enabled {
	case "true":
		v := true
		p.Sandbox.Enabled = &v
	case "false":
		v := false
		p.Sandbox.Enabled = &v
	}
	if denyRead != "" {
		p.Sandbox.DenyRead = splitCSV(denyRead)
	}
	if extraWrite != "" {
		p.Sandbox.ExtraWrite = splitCSV(extraWrite)
	}
	if allowAppleEvents != "" {
		p.Sandbox.AllowAppleEvents = splitCSV(allowAppleEvents)
	}
}

func (d *DB) SetProject(name string, p config.Project) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	sandboxEnabled := ""
	if p.Sandbox.Enabled != nil {
		if *p.Sandbox.Enabled {
			sandboxEnabled = "true"
		} else {
			sandboxEnabled = "false"
		}
	}
	sandboxDenyRead := strings.Join(p.Sandbox.DenyRead, ",")
	sandboxExtraWrite := strings.Join(p.Sandbox.ExtraWrite, ",")
	sandboxAllowAppleEvents := strings.Join(p.Sandbox.AllowAppleEvents, ",")

	_, err := d.conn.Exec(`INSERT OR REPLACE INTO projects (name, path, branch, backend, sandbox_enabled, sandbox_deny_read, sandbox_extra_write, sandbox_allow_apple_events, profile) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		name, p.Path, p.Branch, p.Backend, sandboxEnabled, sandboxDenyRead, sandboxExtraWrite, sandboxAllowAppleEvents, p.Profile)
	return err
}

func (d *DB) DeleteProject(name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	_, err := d.conn.Exec(`DELETE FROM projects WHERE name=?`, name)
	return err
}

// ProjectInConfigToml reports whether config.toml defines [projects.<name>] and
// therefore overrides the DB row. It refreshes the overlay first. Always false
// for an in-memory/test DB.
func (d *DB) ProjectInConfigToml(name string) bool {
	d.Config()
	return d.cfgLoader.ProjectDefined(name)
}
