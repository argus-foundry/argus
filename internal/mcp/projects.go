package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/profiles"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// ProjectStore is the persistence the project_* MCP tools need. *db.DB
// satisfies it. Writes go through SaveProject so REST /api/projects,
// argus_projects, and task_create see the same rows with no restart.
type ProjectStore interface {
	Config() config.Config
	SaveProject(name string, p config.Project, options db.ProjectSaveOptions) (config.Project, bool, error)
	RenameProject(oldName, newName string) error
	ProjectInConfigToml(name string) bool
	SetProjectAccount(project, account string) error
	AccountsFromConfigToml() config.AccountSources
}

// projectToolDefs are exposed only when SetProjectManager has been called.
var projectToolDefs = []Tool{
	{
		Name:        "project_list",
		Description: `List registered Argus projects with name, path, branch, backend, profile, account, and sandbox_mode. Use this before task_create when you need the live project set. Takes no arguments.`,
		InputSchema: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
	},
	{
		Name: "project_create",
		Description: `Register a new Argus project so task_create can start work in it. Does not require the REST API token and does not edit SQLite by hand.

Required: ` + "`name`" + ` and ` + "`path`" + `. ` + "`path`" + ` must be an existing git repository (tilde and relative paths are expanded). Optional ` + "`branch`" + ` defaults to the repo's remote HEAD (` + "`origin/main`" + ` / ` + "`origin/master`" + `) when omitted. Optional ` + "`backend`" + `, ` + "`profile`" + `, and ` + "`account`" + ` must name configured values.

Sandbox: omit ` + "`sandbox_mode`" + ` (or pass ` + "`inherit`" + `) to keep the global default. ` + "`enabled`" + ` forces the project sandbox on. ` + "`disabled`" + ` and sandbox path grants (` + "`extra_write`" + `, ` + "`deny_read`" + `, Apple Events) are rejected — those stay on the human Settings / REST surfaces.

A duplicate name, including a project defined in config.toml, is rejected. There is no project_delete tool.`,
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name":         map[string]interface{}{"type": "string", "description": "Project name. Must be unique; no path separators."},
				"path":         map[string]interface{}{"type": "string", "description": "Absolute, ~-prefixed, or relative path to an existing git repository."},
				"branch":       map[string]interface{}{"type": "string", "description": "Optional default start branch (e.g. origin/main). Empty = resolve from the repo."},
				"backend":      map[string]interface{}{"type": "string", "description": "Optional configured backend name for tasks in this project."},
				"profile":      map[string]interface{}{"type": "string", "description": "Optional diligence profile name. Empty = default."},
				"account":      map[string]interface{}{"type": "string", "description": "Optional default account for this project ('default' or a configured account name)."},
				"sandbox_mode": map[string]interface{}{"type": "string", "description": "Optional. 'inherit' (default) or 'enabled'. 'disabled' is rejected."},
			},
			"required": []string{"name", "path"},
		},
	},
	{
		Name: "project_update",
		Description: `Partial update of a registered project. Only fields you pass are changed. ` + "`name`" + ` selects the project; optional ` + "`new_name`" + ` renames it and rewrites tasks, schedules, hera roles, and the per-project account mapping.

` + "`path`" + `, when supplied, must still be an existing git repository. Omitted ` + "`profile`" + ` keeps the stored profile; empty string clears it. Sandbox rules match project_create: ` + "`disabled`" + ` and path grants are rejected. Projects defined in config.toml cannot be edited here.`,
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name":         map[string]interface{}{"type": "string", "description": "Existing project name."},
				"new_name":     map[string]interface{}{"type": "string", "description": "Optional rename target."},
				"path":         map[string]interface{}{"type": "string", "description": "New repository path."},
				"branch":       map[string]interface{}{"type": "string", "description": "Default start branch. Empty string clears the stored branch."},
				"backend":      map[string]interface{}{"type": "string", "description": "Backend override. Empty string clears it."},
				"profile":      map[string]interface{}{"type": "string", "description": "Diligence profile. Empty string clears it to default."},
				"account":      map[string]interface{}{"type": "string", "description": "Project default account. Empty string clears the mapping."},
				"sandbox_mode": map[string]interface{}{"type": "string", "description": "'inherit' or 'enabled'. 'disabled' is rejected."},
			},
			"required": []string{"name"},
		},
	},
}

// SetProjectManager wires project_list, project_create, and project_update.
// Must be called before ListenAndServe.
func (s *Server) SetProjectManager(store ProjectStore) {
	s.projectDB = store
}

func (s *Server) projectMgmtEnabled() bool {
	return s.projectDB != nil
}

type projectView struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Branch      string `json:"branch,omitempty"`
	Backend     string `json:"backend,omitempty"`
	Profile     string `json:"profile,omitempty"`
	Account     string `json:"account,omitempty"`
	SandboxMode string `json:"sandbox_mode"`
}

func (s *Server) toolProjectList(id interface{}, args json.RawMessage) *Response {
	if !s.projectMgmtEnabled() {
		return toolError(id, "project management not configured")
	}
	return toolJSON(id, map[string]any{"projects": s.listProjectViews()})
}

func (s *Server) toolProjectCreate(id interface{}, args json.RawMessage) *Response {
	if !s.projectMgmtEnabled() {
		return toolError(id, "project management not configured")
	}
	var p struct {
		Name        string          `json:"name"`
		Path        string          `json:"path"`
		Branch      string          `json:"branch"`
		Backend     string          `json:"backend"`
		Profile     string          `json:"profile"`
		Account     string          `json:"account"`
		SandboxMode string          `json:"sandbox_mode"`
		Sandbox     json.RawMessage `json:"sandbox"`
		ExtraWrite  json.RawMessage `json:"extra_write"`
		DenyRead    json.RawMessage `json:"deny_read"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return toolError(id, fmt.Sprintf("invalid project_create arguments: %v", err))
	}
	if err := rejectSandboxWidening(p.Sandbox, p.ExtraWrite, p.DenyRead, p.SandboxMode); err != nil {
		return toolError(id, err.Error())
	}
	name := strings.TrimSpace(p.Name)
	if err := db.ValidateProjectName(name); err != nil {
		return toolError(id, err.Error())
	}
	path, err := normalizeProjectRepoPath(p.Path)
	if err != nil {
		return toolError(id, err.Error())
	}
	if s.projectDB.ProjectInConfigToml(name) {
		return toolError(id, "project is defined in config.toml")
	}
	cfg := s.projectDB.Config()
	if _, exists := cfg.Projects[name]; exists {
		return toolError(id, fmt.Sprintf("project %q already exists", name))
	}
	backend := strings.TrimSpace(p.Backend)
	if err := validateProjectBackend(cfg, backend); err != nil {
		return toolError(id, err.Error())
	}
	profile := strings.TrimSpace(p.Profile)
	if err := validateProjectProfile(profile); err != nil {
		return toolError(id, err.Error())
	}
	account := strings.TrimSpace(p.Account)
	if account != "" {
		if err := cfg.ValidateAccount(account); err != nil {
			return toolError(id, err.Error())
		}
	}
	branch := strings.TrimSpace(p.Branch)
	if branch == "" {
		branch = defaultProjectBranch(path)
	}
	proj := config.Project{Path: path, Branch: branch, Backend: backend, Profile: profile}
	if strings.TrimSpace(p.SandboxMode) == "enabled" {
		v := true
		proj.Sandbox.Enabled = &v
	}
	stored, changed, err := s.projectDB.SaveProject(name, proj, db.ProjectSaveOptions{RequireAbsent: true})
	if err != nil {
		if errors.Is(err, db.ErrProjectExists) {
			return toolError(id, fmt.Sprintf("project %q already exists", name))
		}
		logMCPProject("create", name, err)
		return toolError(id, fmt.Sprintf("failed to create project: %v", err))
	}
	if account != "" {
		if err := s.setProjectAccount(name, account); err != nil {
			return toolError(id, err.Error())
		}
	}
	if changed || account != "" {
		emitProjectChanged(name)
	}
	logMCPProjectOK("create", name, stored.Path, stored.Branch)
	return toolJSON(id, s.viewFor(name, stored))
}

func (s *Server) toolProjectUpdate(id interface{}, args json.RawMessage) *Response {
	if !s.projectMgmtEnabled() {
		return toolError(id, "project management not configured")
	}
	var p struct {
		Name        string          `json:"name"`
		NewName     *string         `json:"new_name"`
		Path        *string         `json:"path"`
		Branch      *string         `json:"branch"`
		Backend     *string         `json:"backend"`
		Profile     *string         `json:"profile"`
		Account     *string         `json:"account"`
		SandboxMode *string         `json:"sandbox_mode"`
		Sandbox     json.RawMessage `json:"sandbox"`
		ExtraWrite  json.RawMessage `json:"extra_write"`
		DenyRead    json.RawMessage `json:"deny_read"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return toolError(id, fmt.Sprintf("invalid project_update arguments: %v", err))
	}
	mode := ""
	if p.SandboxMode != nil {
		mode = *p.SandboxMode
	}
	if err := rejectSandboxWidening(p.Sandbox, p.ExtraWrite, p.DenyRead, mode); err != nil {
		return toolError(id, err.Error())
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return toolError(id, "name is required")
	}
	if s.projectDB.ProjectInConfigToml(name) {
		return toolError(id, "project is defined in config.toml")
	}
	cfg := s.projectDB.Config()
	stored, ok := cfg.Projects[name]
	if !ok {
		return toolError(id, fmt.Sprintf("project %q not found", name))
	}
	changed := false
	if p.NewName != nil {
		newName := strings.TrimSpace(*p.NewName)
		if newName != "" && newName != name {
			if err := s.projectDB.RenameProject(name, newName); err != nil {
				return toolError(id, err.Error())
			}
			emitProjectChanged(name)
			emitProjectChanged(newName)
			name = newName
			changed = true
			cfg = s.projectDB.Config()
			stored = cfg.Projects[name]
		}
	}
	if p.Path != nil {
		path, err := normalizeProjectRepoPath(*p.Path)
		if err != nil {
			return toolError(id, err.Error())
		}
		stored.Path = path
	}
	if p.Branch != nil {
		stored.Branch = strings.TrimSpace(*p.Branch)
	}
	if p.Backend != nil {
		backend := strings.TrimSpace(*p.Backend)
		if err := validateProjectBackend(cfg, backend); err != nil {
			return toolError(id, err.Error())
		}
		stored.Backend = backend
	}
	preserveProfile := p.Profile == nil
	if p.Profile != nil {
		profile := strings.TrimSpace(*p.Profile)
		if err := validateProjectProfile(profile); err != nil {
			return toolError(id, err.Error())
		}
		stored.Profile = profile
	}
	if p.SandboxMode != nil {
		switch strings.TrimSpace(*p.SandboxMode) {
		case "", "inherit":
			stored.Sandbox.Enabled = nil
		case "enabled":
			v := true
			stored.Sandbox.Enabled = &v
		}
	}
	saved, wrote, err := s.projectDB.SaveProject(name, stored, db.ProjectSaveOptions{PreserveProfile: preserveProfile, RequireExisting: true})
	if err != nil {
		if errors.Is(err, db.ErrProjectNotFound) {
			return toolError(id, fmt.Sprintf("project %q not found", name))
		}
		logMCPProject("update", name, err)
		return toolError(id, fmt.Sprintf("failed to update project: %v", err))
	}
	if wrote {
		changed = true
	}
	if p.Account != nil {
		if err := s.setProjectAccount(name, strings.TrimSpace(*p.Account)); err != nil {
			return toolError(id, err.Error())
		}
		changed = true
	}
	if changed {
		emitProjectChanged(name)
	}
	logMCPProjectOK("update", name, saved.Path, saved.Branch)
	return toolJSON(id, s.viewFor(name, saved))
}

func (s *Server) listProjectViews() []projectView {
	cfg := s.projectDB.Config()
	names := make([]string, 0, len(cfg.Projects))
	for name := range cfg.Projects {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]projectView, 0, len(names))
	for _, name := range names {
		out = append(out, s.viewFor(name, cfg.Projects[name]))
	}
	return out
}

func (s *Server) viewFor(name string, p config.Project) projectView {
	cfg := s.projectDB.Config()
	return projectView{
		Name:        name,
		Path:        p.Path,
		Branch:      p.Branch,
		Backend:     p.Backend,
		Profile:     p.Profile,
		Account:     cfg.ProjectAccounts[name],
		SandboxMode: sandboxModeOf(p),
	}
}

func (s *Server) setProjectAccount(project, account string) error {
	if account != "" {
		if err := s.projectDB.Config().ValidateAccount(account); err != nil {
			return err
		}
	}
	if s.projectDB.AccountsFromConfigToml().Projects[project] {
		return fmt.Errorf("project %s account is defined in config.toml and is read-only", project)
	}
	if err := s.projectDB.SetProjectAccount(project, account); err != nil {
		return fmt.Errorf("failed to save project account: %w", err)
	}
	return nil
}

func sandboxModeOf(p config.Project) string {
	if p.Sandbox.Enabled == nil {
		return "inherit"
	}
	if *p.Sandbox.Enabled {
		return "enabled"
	}
	return "disabled"
}

func rejectSandboxWidening(sandbox, extraWrite, denyRead json.RawMessage, mode string) error {
	if len(sandbox) > 0 && string(sandbox) != "null" {
		return errors.New("sandbox grants cannot be set over MCP; use sandbox_mode inherit or enabled")
	}
	if len(extraWrite) > 0 && string(extraWrite) != "null" {
		return errors.New("extra_write cannot be set over MCP")
	}
	if len(denyRead) > 0 && string(denyRead) != "null" {
		return errors.New("deny_read cannot be set over MCP")
	}
	switch strings.TrimSpace(mode) {
	case "", "inherit", "enabled":
		return nil
	case "disabled":
		return errors.New("sandbox_mode disabled is not allowed over MCP")
	default:
		return fmt.Errorf("sandbox_mode must be inherit or enabled, got %q", mode)
	}
}

func validateProjectBackend(cfg config.Config, backend string) error {
	if backend == "" {
		return nil
	}
	if _, ok := cfg.Backends[backend]; !ok {
		return fmt.Errorf("unknown backend %q", backend)
	}
	return nil
}

func validateProjectProfile(name string) error {
	if name == "" || name == "default" {
		return nil
	}
	loader := &profiles.Loader{LibraryDir: filepath.Join(db.DataDir(), "profiles")}
	for _, n := range loader.Discover() {
		if n == name {
			return nil
		}
	}
	return fmt.Errorf("unknown profile %q", name)
}

func normalizeProjectRepoPath(path string) (string, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return "", errors.New("path is required")
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("expand path: %w", err)
		}
		if p == "~" {
			p = home
		} else {
			p = filepath.Join(home, p[2:])
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("path does not exist: %s", abs)
		}
		return "", fmt.Errorf("path %s: %w", abs, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("path is not a directory: %s", abs)
	}
	if !gitutil.IsRepo(abs) {
		return "", fmt.Errorf("path is not a git repository: %s", abs)
	}
	return abs, nil
}

func defaultProjectBranch(path string) string {
	_, ref, err := gitutil.ResolveDefaultBranch(path, "")
	if err != nil {
		return ""
	}
	return ref
}

func emitProjectChanged(name string) {
	events.Emit(model.EventTypeConfigChanged, "", map[string]string{"resource": "projects", "name": name})
}

func logMCPProject(op, name string, err error) {
	uxlog.Log("[mcp] project_%s %q failed: %v", op, name, err)
}

func logMCPProjectOK(op, name, path, branch string) {
	uxlog.Log("[mcp] project_%s ok: name=%s path=%s branch=%s", op, name, path, branch)
}

func toolJSON(id interface{}, v any) *Response {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return toolError(id, fmt.Sprintf("encode result: %v", err))
	}
	return toolResult(id, string(b))
}
