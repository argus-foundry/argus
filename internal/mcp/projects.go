package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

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

Required: ` + "`name`" + ` and ` + "`path`" + `. ` + "`path`" + ` must be an existing git repository (absolute or ~-prefixed; relative paths are rejected). Optional ` + "`branch`" + ` defaults to the repo's remote HEAD (` + "`origin/main`" + ` / ` + "`origin/master`" + `) when omitted. Optional ` + "`backend`" + `, ` + "`profile`" + `, and ` + "`account`" + ` must name configured values.

Sandbox: omit ` + "`sandbox_mode`" + ` (or pass ` + "`inherit`" + `) to keep the global default. ` + "`enabled`" + ` forces the project sandbox on. ` + "`disabled`" + ` and sandbox path grants (` + "`extra_write`" + `, ` + "`deny_read`" + `, Apple Events) are rejected — those stay on the human Settings / REST surfaces.

A duplicate name, including a project defined in config.toml, is rejected. There is no project_delete tool.`,
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name":         map[string]interface{}{"type": "string", "description": "Project name. Must be unique; no path separators."},
				"path":         map[string]interface{}{"type": "string", "description": "Absolute or ~-prefixed path to an existing git repository."},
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

` + "`path`" + `, when supplied, must still be an existing git repository. Omitted ` + "`profile`" + ` keeps the stored profile; empty string clears it. Sandbox rules match project_create: ` + "`disabled`" + ` and path grants are rejected, and a project whose sandbox is ` + "`enabled`" + ` cannot be set back to ` + "`inherit`" + `. Projects defined in config.toml cannot be edited here.`,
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
				"sandbox_mode": map[string]interface{}{"type": "string", "description": "'inherit' or 'enabled'. 'disabled' is rejected, as is 'inherit' on a project whose sandbox is enabled."},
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
		AppleEvents json.RawMessage `json:"allow_apple_events"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return toolError(id, fmt.Sprintf("invalid project_create arguments: %v", err))
	}
	if err := checkSandboxArgs(p.SandboxMode, p.Sandbox, p.ExtraWrite, p.DenyRead, p.AppleEvents); err != nil {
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
		if err := s.checkProjectAccount(cfg, name, account); err != nil {
			return toolError(id, err.Error())
		}
	}
	branch := strings.TrimSpace(p.Branch)
	if err := validateProjectBranch(branch); err != nil {
		return toolError(id, err.Error())
	}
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
	if changed {
		emitProjectChanged(name)
	}
	if account != "" {
		if err := s.projectDB.SetProjectAccount(name, account); err != nil {
			logMCPProject("create", name, err)
			return toolError(id, fmt.Sprintf("project %q was created, but saving its account failed (retry with project_update): %v", name, err))
		}
	}
	logMCPProjectOK("create", name, stored.Path, stored.Branch)
	return toolJSON(id, viewFor(s.projectDB.Config(), name, stored))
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
		AppleEvents json.RawMessage `json:"allow_apple_events"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return toolError(id, fmt.Sprintf("invalid project_update arguments: %v", err))
	}
	mode := ""
	if p.SandboxMode != nil {
		mode = *p.SandboxMode
	}
	if err := checkSandboxArgs(mode, p.Sandbox, p.ExtraWrite, p.DenyRead, p.AppleEvents); err != nil {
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
	target := name
	if p.NewName != nil {
		if newName := strings.TrimSpace(*p.NewName); newName != "" && newName != name {
			if err := db.ValidateProjectName(newName); err != nil {
				return toolError(id, err.Error())
			}
			if s.projectDB.ProjectInConfigToml(newName) {
				return toolError(id, "project is defined in config.toml")
			}
			if _, exists := cfg.Projects[newName]; exists {
				return toolError(id, fmt.Sprintf("project %q already exists", newName))
			}
			target = newName
		}
	}
	// Everything is validated before the first write so a bad field cannot leave a partial update.
	var path, branch, backend, profile, account string
	if p.Path != nil {
		var err error
		if path, err = normalizeProjectRepoPath(*p.Path); err != nil {
			return toolError(id, err.Error())
		}
	}
	if p.Branch != nil {
		branch = strings.TrimSpace(*p.Branch)
		if err := validateProjectBranch(branch); err != nil {
			return toolError(id, err.Error())
		}
	}
	if p.Backend != nil {
		backend = strings.TrimSpace(*p.Backend)
		if err := validateProjectBackend(cfg, backend); err != nil {
			return toolError(id, err.Error())
		}
	}
	if p.Profile != nil {
		profile = strings.TrimSpace(*p.Profile)
		if err := validateProjectProfile(profile); err != nil {
			return toolError(id, err.Error())
		}
	}
	if p.Account != nil {
		account = strings.TrimSpace(*p.Account)
		if err := s.checkProjectAccount(cfg, target, account); err != nil {
			return toolError(id, err.Error())
		}
	}
	patch := func(proj *config.Project) error {
		if p.SandboxMode != nil {
			if err := applySandboxMode(proj, *p.SandboxMode); err != nil {
				return err
			}
		}
		if p.Path != nil {
			proj.Path = path
		}
		if p.Branch != nil {
			proj.Branch = branch
		}
		if p.Backend != nil {
			proj.Backend = backend
		}
		if p.Profile != nil {
			proj.Profile = profile
		}
		return nil
	}
	preview := stored
	if err := patch(&preview); err != nil {
		return toolError(id, err.Error())
	}

	changed, renamedFrom := false, ""
	defer func() {
		if renamedFrom != "" {
			emitProjectChanged(renamedFrom)
		}
		if changed {
			emitProjectChanged(name)
		}
	}()
	if target != name {
		if err := s.projectDB.RenameProject(name, target); err != nil {
			logMCPProject("update", name, err)
			return toolError(id, err.Error())
		}
		renamedFrom, name, changed = name, target, true
	}
	saved, wrote, err := s.projectDB.SaveProject(name, config.Project{}, db.ProjectSaveOptions{RequireExisting: true, Patch: patch})
	if err != nil {
		if errors.Is(err, db.ErrProjectNotFound) {
			return toolError(id, fmt.Sprintf("project %q not found", name))
		}
		logMCPProject("update", name, err)
		return toolError(id, fmt.Sprintf("failed to update project: %v", err))
	}
	changed = changed || wrote
	if p.Account != nil && account != s.projectDB.Config().ProjectAccounts[name] {
		if err := s.projectDB.SetProjectAccount(name, account); err != nil {
			logMCPProject("update", name, err)
			return toolError(id, fmt.Sprintf("other changes were saved, but saving the account failed: %v", err))
		}
		changed = true
	}
	logMCPProjectOK("update", name, saved.Path, saved.Branch)
	return toolJSON(id, viewFor(s.projectDB.Config(), name, saved))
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
		out = append(out, viewFor(cfg, name, cfg.Projects[name]))
	}
	return out
}

func viewFor(cfg config.Config, name string, p config.Project) projectView {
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

func (s *Server) checkProjectAccount(cfg config.Config, project, account string) error {
	if account != "" {
		if err := cfg.ValidateAccount(account); err != nil {
			return err
		}
	}
	if s.projectDB.AccountsFromConfigToml().Projects[project] {
		return fmt.Errorf("project %s account is defined in config.toml and is read-only", project)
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

func checkSandboxArgs(mode string, sandbox, extraWrite, denyRead, appleEvents json.RawMessage) error {
	for _, grant := range []struct {
		name  string
		value json.RawMessage
	}{{"sandbox", sandbox}, {"extra_write", extraWrite}, {"deny_read", denyRead}, {"allow_apple_events", appleEvents}} {
		if len(grant.value) > 0 && string(grant.value) != "null" {
			return fmt.Errorf("%s cannot be set over MCP", grant.name)
		}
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

// applySandboxMode sets an already-checked mode, refusing to drop a forced-on sandbox.
func applySandboxMode(p *config.Project, mode string) error {
	if strings.TrimSpace(mode) == "enabled" {
		v := true
		p.Sandbox.Enabled = &v
		return nil
	}
	if p.Sandbox.Enabled != nil && *p.Sandbox.Enabled {
		return errors.New("sandbox_mode cannot go from enabled back to inherit over MCP")
	}
	p.Sandbox.Enabled = nil
	return nil
}

func validateProjectBranch(branch string) error {
	if strings.HasPrefix(branch, "-") || strings.IndexFunc(branch, unicode.IsControl) >= 0 {
		return fmt.Errorf("invalid branch %q", branch)
	}
	return nil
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
	if !profiles.Known(filepath.Join(db.DataDir(), "profiles"), name) {
		return fmt.Errorf("unknown profile %q", name)
	}
	return nil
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
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("path must be absolute or ~-prefixed: %s", p)
	}
	abs := filepath.Clean(p)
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
		uxlog.Log("[mcp] no default branch for %s: %v", path, err)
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
