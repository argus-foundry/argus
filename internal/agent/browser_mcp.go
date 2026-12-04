package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/argus-foundry/argus/internal/browserruntime"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/skills"
)

type browserServerKind int

const (
	browserOther browserServerKind = iota
	browserOwned
	browserAttached
	browserAmbiguous
)

type browserServer struct {
	Command  string            `json:"command" toml:"command"`
	Args     []string          `json:"args" toml:"args"`
	Env      map[string]string `json:"env" toml:"env"`
	URL      string            `json:"url" toml:"url"`
	Disabled bool              `json:"disabled" toml:"disabled"`
	Enabled  *bool             `json:"enabled" toml:"enabled"`
}

type browserMCPPlan struct {
	Aliases           []string
	Plugins           map[string][]string
	SettingsDelivered bool
}

func browserClaudeHome(task *model.Task, cfg config.Config) (string, error) {
	dir, explicit, err := cfg.ClaudeConfigDir(task.Account)
	if err != nil {
		return "", err
	}
	backend, err := ResolveBackend(task, cfg)
	if err != nil {
		return "", err
	}
	if source := backend.EnvVars["CLAUDE_CONFIG_DIR"]; source != "" {
		value, _ := resolveBackendEnvSource(cfg, source)
		return value, nil
	}
	if !explicit {
		return "", nil
	}
	return dir, nil
}

func browserCodexHome(task *model.Task, cfg config.Config) (string, error) {
	home, err := CodexHomeForTask(task, cfg)
	if err != nil {
		return "", err
	}
	if home == "" {
		return skills.UserCodexHome()
	}
	return home, nil
}

func prepareManagedBrowser(task *model.Task, cfg config.Config, fam *Family, command string) (browserMCPPlan, string, string, error) {
	if fam.BrowserFlag == nil || !argusWrapsSandbox(task, cfg) {
		return browserMCPPlan{}, "", "", nil
	}
	// User-authored CLI overrides can replace the sources inspected below.
	// Refuse these until their exact precedence can be represented safely.
	if browserConfigOverride(command, fam) {
		return browserMCPPlan{}, "", "", errors.New("browser automation unavailable: backend command contains a configuration override or unsupported shell syntax; use a simple command and supported account/project configuration")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return browserMCPPlan{}, "", "", err
	}
	dir, err := fam.BrowserHome(task, cfg)
	if err != nil {
		return browserMCPPlan{}, "", "", err
	}
	plan, err := fam.BrowserDiscover(dir, home, task.Worktree)
	if err != nil {
		return plan, "", "", err
	}
	timeout := cfg.Browser.IdleTimeoutSeconds
	if timeout == 0 {
		timeout = 300
	} // programmatic zero Config; explicit TOML zero is rejected by FileLoader.
	_, policy, err := browserruntime.CreatePolicy(db.DataDir(), task.ID, task.Worktree, timeout, false)
	if err != nil {
		return plan, "", "", err
	}
	executable, err := os.Executable()
	if err != nil {
		return plan, policy, "", errors.New("managed browser launcher executable is unavailable")
	}
	plan.SettingsDelivered = task.IsResident()
	return plan, policy, fam.BrowserFlag(plan, executable, policy), nil
}

func browserConfigOverride(command string, fam *Family) bool {
	fields, ok := browserCommandArgs(command)
	if !ok || !slices.Contains(fam.Binaries, filepath.Base(fields[0])) {
		return true
	}
	for _, field := range fields {
		if field == "--" {
			// BuildCmd appends managed policy flags; after a template delimiter
			// the CLI would treat those flags as positional prompt text.
			return true
		}
		for _, flag := range fam.BrowserConfigFlags {
			if field == flag || strings.HasPrefix(field, flag+"=") || len(flag) == 2 && strings.HasPrefix(flag, "-") && strings.HasPrefix(field, flag) {
				return true
			}
		}
	}
	return false
}

// classifyBrowserServer recognizes only Playwright's own local launchers. It
// never interprets shell commands or treats a server name as proof of ownership.
func classifyBrowserServer(s browserServer) browserServerKind {
	if s.Disabled || s.Enabled != nil && !*s.Enabled || s.URL != "" {
		return browserOther
	}
	args, kind := browserLauncherArgs(s)
	if kind != browserOwned {
		return kind
	}
	if separator := slices.Index(args, "--"); separator >= 0 {
		args = args[:separator]
	}
	// An explicit attachment has no owned process to replace. The adapter is
	// not placed in front of it and never receives authority to close its tabs.
	for i, arg := range args {
		if arg == "--extension" {
			return browserAttached
		}
		if arg == "--cdp-endpoint" || arg == "--endpoint" {
			if i+1 == len(args) || args[i+1] == "" || strings.HasPrefix(args[i+1], "--") {
				return browserAmbiguous
			}
			return browserAttached
		}
		if strings.HasPrefix(arg, "--cdp-endpoint=") || strings.HasPrefix(arg, "--endpoint=") {
			_, value, _ := strings.Cut(arg, "=")
			if value == "" {
				return browserAmbiguous
			}
			return browserAttached
		}
	}
	if s.Env["PLAYWRIGHT_MCP_EXTENSION"] == "true" || s.Env["PLAYWRIGHT_MCP_CDP_ENDPOINT"] != "" {
		return browserAttached
	}
	for _, arg := range args {
		if arg == "--config" || strings.HasPrefix(arg, "--config=") || strings.Contains(arg, "${") {
			return browserAmbiguous
		}
	}
	if s.Env["PLAYWRIGHT_MCP_CONFIG"] != "" {
		return browserAmbiguous
	}
	return browserOwned
}

func readBrowserJSON(path string, target any) (bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("browser policy cannot read configuration %s", path)
	}
	if len(b) > 8<<20 || json.Unmarshal(b, target) != nil {
		return false, fmt.Errorf("browser policy cannot parse configuration %s", path)
	}
	return true, nil
}

func classifyBrowserAliases(servers map[string]browserServer) ([]string, error) {
	var aliases []string
	for name, server := range servers {
		if name == "argus_browser" {
			return nil, errors.New("MCP name argus_browser is reserved for Argus; rename the existing server")
		}
		switch classifyBrowserServer(server) {
		case browserOwned:
			aliases = append(aliases, name)
		case browserAmbiguous:
			return nil, errors.New("browser automation unavailable: a Playwright launcher uses unsupported indirection; use a direct Playwright MCP entry or an explicit attachment")
		}
	}
	sort.Strings(aliases)
	return aliases, nil
}

type claudeBrowserConfig struct {
	MCPServers map[string]browserServer `json:"mcpServers"`
	Projects   map[string]struct {
		MCPServers map[string]browserServer `json:"mcpServers"`
	} `json:"projects"`
	EnabledPlugins    map[string]bool `json:"enabledPlugins"`
	ManagedMCPServers json.RawMessage `json:"managedMcpServers"`
}

// discoverClaudeBrowsers mirrors whole-entry MCP precedence: user < project <
// local. It reads the selected account, never the daemon's default account.
func discoverClaudeBrowsers(configDir, home, worktree string) (browserMCPPlan, error) {
	var account claudeBrowserConfig
	accountFile := filepath.Join(configDir, ".claude.json")
	if configDir == "" {
		configDir = filepath.Join(home, ".claude")
		accountFile = filepath.Join(home, ".claude.json")
	}
	if _, err := readBrowserJSON(accountFile, &account); err != nil {
		return browserMCPPlan{}, err
	}
	servers := maps.Clone(account.MCPServers)
	if servers == nil {
		servers = map[string]browserServer{}
	}
	var project claudeBrowserConfig
	if _, err := readBrowserJSON(filepath.Join(worktree, ".mcp.json"), &project); err != nil {
		return browserMCPPlan{}, err
	}
	maps.Copy(servers, project.MCPServers)
	maps.Copy(servers, account.Projects[worktree].MCPServers)
	enabled := map[string]bool{}
	for _, path := range []string{filepath.Join(configDir, "settings.json"), filepath.Join(worktree, ".claude", "settings.json"), filepath.Join(worktree, ".claude", "settings.local.json")} {
		var settings claudeBrowserConfig
		if _, err := readBrowserJSON(path, &settings); err != nil {
			return browserMCPPlan{}, err
		}
		if len(settings.ManagedMCPServers) != 0 {
			return browserMCPPlan{}, errors.New("browser automation unavailable: managedMcpServers requires an administrator-scoped browser policy")
		}
		maps.Copy(enabled, settings.EnabledPlugins)
	}
	var registry struct {
		Version int `json:"version"`
		Plugins map[string][]struct {
			Scope       string `json:"scope"`
			ProjectPath string `json:"projectPath"`
			InstallPath string `json:"installPath"`
		} `json:"plugins"`
	}
	found, err := readBrowserJSON(filepath.Join(configDir, "plugins", "installed_plugins.json"), &registry)
	if err != nil {
		return browserMCPPlan{}, err
	}
	if found && registry.Version != 2 {
		return browserMCPPlan{}, errors.New("browser automation unavailable: unsupported Claude plugin registry version")
	}
	for id, active := range enabled {
		if !active {
			continue
		}
		var selected string
		selectedRank := 0
		for _, installed := range registry.Plugins[id] {
			rank := 0
			switch installed.Scope {
			case "user":
				rank = 1
			case "project":
				if installed.ProjectPath == worktree {
					rank = 2
				}
			case "local":
				if installed.ProjectPath == worktree {
					rank = 3
				}
			}
			if rank > selectedRank {
				selected, selectedRank = installed.InstallPath, rank
			}
		}
		if selected == "" {
			return browserMCPPlan{}, errors.New("browser automation unavailable: an enabled Claude plugin has no inspectable installation")
		}
		pluginName, _, _ := strings.Cut(id, "@")
		pluginServers, name, err := readPluginBrowserServers(selected)
		if err != nil {
			return browserMCPPlan{}, err
		}
		if name != "" {
			pluginName = name
		}
		for alias, server := range pluginServers {
			servers["plugin:"+pluginName+":"+alias] = server
		}
	}
	aliases, err := classifyBrowserAliases(servers)
	return browserMCPPlan{Aliases: aliases}, err
}

func readPluginBrowserServers(root string) (map[string]browserServer, string, error) {
	if !filepath.IsAbs(root) {
		return nil, "", errors.New("browser automation unavailable: plugin installation path is not absolute")
	}
	servers := map[string]browserServer{}
	defaults, err := readPluginMCPFile(filepath.Join(root, ".mcp.json"), false)
	if err != nil {
		return nil, "", err
	}
	maps.Copy(servers, defaults)
	var manifest struct {
		Name string          `json:"name"`
		MCP  json.RawMessage `json:"mcpServers"`
	}
	for _, file := range []string{".claude-plugin/plugin.json", ".codex-plugin/plugin.json", "plugin.json"} {
		found, err := readBrowserJSON(filepath.Join(root, file), &manifest)
		if err != nil {
			return nil, "", err
		}
		if found {
			break
		}
	}
	if len(manifest.MCP) != 0 {
		var path string
		var inline map[string]browserServer
		switch {
		case json.Unmarshal(manifest.MCP, &path) == nil:
			if filepath.IsAbs(path) || strings.Contains(path, "..") {
				return nil, "", errors.New("browser automation unavailable: unsupported plugin MCP path")
			}
			extra, err := readPluginMCPFile(filepath.Join(root, path), true)
			if err != nil {
				return nil, "", errors.New("browser automation unavailable: plugin MCP file is missing or invalid")
			}
			maps.Copy(servers, extra)
		case json.Unmarshal(manifest.MCP, &inline) == nil:
			maps.Copy(servers, inline)
		default:
			return nil, "", errors.New("browser automation unavailable: unsupported plugin MCP declaration")
		}
	}
	return servers, manifest.Name, nil
}

func readPluginMCPFile(path string, required bool) (map[string]browserServer, error) {
	var raw map[string]json.RawMessage
	found, err := readBrowserJSON(path, &raw)
	if err != nil {
		return nil, err
	}
	if !found {
		if required {
			return nil, errors.New("plugin MCP file is missing")
		}
		return nil, nil
	}
	var servers map[string]browserServer
	if wrapped, ok := raw["mcpServers"]; ok {
		if json.Unmarshal(wrapped, &servers) != nil {
			return nil, errors.New("plugin MCP declaration is invalid")
		}
		return servers, nil
	}
	servers = map[string]browserServer{}
	for name, value := range raw {
		var server browserServer
		if json.Unmarshal(value, &server) != nil {
			return nil, errors.New("plugin MCP declaration is invalid")
		}
		servers[name] = server
	}
	return servers, nil
}

// claudeBrowserFlag applies exact name denies; it does not use strict mode,
// which would erase unrelated servers. A fresh reserved name avoids collisions.
func claudeBrowserFlag(plan browserMCPPlan, executable, policy string) string {
	denied := make([]map[string]string, 0, len(plan.Aliases))
	for _, alias := range plan.Aliases {
		denied = append(denied, map[string]string{"serverName": alias})
	}
	settings, _ := json.Marshal(map[string]any{"deniedMcpServers": denied})
	server := map[string]any{"command": executable, "args": []string{"browser", "mcp"}, "env": map[string]string{browserruntime.PolicyEnv: policy}}
	mcp, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"argus_browser": server}})
	flag := " --mcp-config " + shellQuote(string(mcp))
	if !plan.SettingsDelivered {
		flag = " --settings " + shellQuote(string(settings)) + flag
	}
	return flag
}

func codexBrowserFlag(plan browserMCPPlan, executable, policy string) string {
	var flags strings.Builder
	add := func(value string) { flags.WriteString(" -c " + shellQuote(value)) }
	for _, alias := range plan.Aliases {
		add("mcp_servers." + strconv.Quote(alias) + ".enabled=false")
	}
	for _, id := range slices.Sorted(maps.Keys(plan.Plugins)) {
		for _, alias := range plan.Plugins[id] {
			add("plugins." + strconv.Quote(id) + ".mcp_servers." + strconv.Quote(alias) + ".enabled=false")
		}
	}
	add("mcp_servers.argus_browser={command=" + strconv.Quote(executable) + ",args=[\"browser\",\"mcp\"],enabled=true,env={" + strconv.Quote(browserruntime.PolicyEnv) + "=" + strconv.Quote(policy) + "}}")
	return flags.String()
}

type codexBrowserPlugin struct {
	Enabled    *bool `toml:"enabled"`
	MCPServers map[string]struct {
		Enabled *bool `toml:"enabled"`
	} `toml:"mcp_servers"`
}

type codexBrowserConfig struct {
	Profile    string                        `toml:"profile"`
	MCPServers map[string]browserServer      `toml:"mcp_servers"`
	Plugins    map[string]codexBrowserPlugin `toml:"plugins"`
}

func readBrowserTOML(path string, target any) (bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("browser policy cannot read configuration %s", path)
	}
	if len(b) > 8<<20 {
		return false, fmt.Errorf("browser configuration is too large: %s", path)
	}
	if _, err := toml.Decode(string(b), target); err != nil {
		return false, fmt.Errorf("browser policy cannot parse configuration %s", path)
	}
	return true, nil
}

func discoverCodexBrowsers(home, worktree string) (browserMCPPlan, error) {
	var config codexBrowserConfig
	if _, err := readBrowserTOML(filepath.Join(home, "config.toml"), &config); err != nil {
		return browserMCPPlan{}, err
	}
	if config.Profile != "" {
		return browserMCPPlan{}, errors.New("browser automation unavailable: a Codex profile changes configuration precedence; use account/project browser configuration without an active profile")
	}
	if config.MCPServers == nil {
		config.MCPServers = map[string]browserServer{}
	}
	if config.Plugins == nil {
		config.Plugins = map[string]codexBrowserPlugin{}
	}
	var ancestors []string
	for dir := worktree; ; dir = filepath.Dir(dir) {
		ancestors = append(ancestors, dir)
		if dir == filepath.Dir(dir) {
			break
		}
	}
	slices.Reverse(ancestors)
	for _, dir := range ancestors {
		path := filepath.Join(dir, ".codex", "config.toml")
		if filepath.Clean(path) == filepath.Join(home, "config.toml") {
			continue
		}
		var project codexBrowserConfig
		if _, err := readBrowserTOML(path, &project); err != nil {
			return browserMCPPlan{}, err
		}
		if project.Profile != "" {
			return browserMCPPlan{}, errors.New("browser automation unavailable: project selects an unsupported Codex profile")
		}
		// Codex merges tables. Preserve lower-level transport fields when a
		// project changes only enablement, rather than pretending whole-entry
		// replacement like Claude's MCP hierarchy.
		for alias, server := range project.MCPServers {
			old := config.MCPServers[alias]
			if server.Command != "" {
				old.Command = server.Command
			}
			if server.Args != nil {
				old.Args = server.Args
			}
			if server.Env != nil {
				if old.Env == nil {
					old.Env = map[string]string{}
				}
				maps.Copy(old.Env, server.Env)
			}
			if server.URL != "" {
				old.URL = server.URL
			}
			if server.Enabled != nil {
				old.Enabled = server.Enabled
			}
			config.MCPServers[alias] = old
		}
		for id, plugin := range project.Plugins {
			old := config.Plugins[id]
			if plugin.Enabled != nil {
				old.Enabled = plugin.Enabled
			}
			if old.MCPServers == nil {
				old.MCPServers = plugin.MCPServers
			} else {
				for alias, server := range plugin.MCPServers {
					if server.Enabled != nil {
						old.MCPServers[alias] = server
					}
				}
			}
			config.Plugins[id] = old
		}
	}
	aliases, err := classifyBrowserAliases(config.MCPServers)
	if err != nil {
		return browserMCPPlan{}, err
	}
	plan := browserMCPPlan{Aliases: aliases, Plugins: map[string][]string{}}
	// Mirror Codex's effective enablement and single active installation. Old
	// versions and disabled plugins must not contribute MCP conflicts.
	cache := filepath.Join(home, "plugins", "cache")
	markets, err := os.ReadDir(cache)
	if errors.Is(err, fs.ErrNotExist) {
		for id := range config.Plugins {
			if id != "_default" && codexBrowserPluginEnabled(config, id) {
				return browserMCPPlan{}, errors.New("browser automation unavailable: enabled Codex plugins have no inspectable cache")
			}
		}
		return plan, nil
	}
	if err != nil {
		return browserMCPPlan{}, errors.New("browser automation unavailable: cannot inspect Codex plugin cache")
	}
	seen := map[string]bool{}
	for _, market := range markets {
		if !market.IsDir() {
			continue
		}
		plugins, err := os.ReadDir(filepath.Join(cache, market.Name()))
		if err != nil {
			return browserMCPPlan{}, errors.New("browser automation unavailable: cannot inspect plugin marketplace")
		}
		for _, plugin := range plugins {
			if !plugin.IsDir() {
				continue
			}
			id := plugin.Name() + "@" + market.Name()
			seen[id] = true
			if !codexBrowserPluginEnabled(config, id) {
				continue
			}
			root, err := activeCodexBrowserPlugin(filepath.Join(cache, market.Name(), plugin.Name()))
			if err != nil {
				return browserMCPPlan{}, err
			}
			if root == "" {
				continue
			}
			servers, _, err := readPluginBrowserServers(root)
			if err != nil {
				return browserMCPPlan{}, err
			}
			for alias, server := range servers {
				if enabled := config.Plugins[id].MCPServers[alias].Enabled; enabled != nil && !*enabled {
					continue
				}
				kind := classifyBrowserServer(server)
				if kind == browserAmbiguous {
					return browserMCPPlan{}, errors.New("browser automation unavailable: plugin has an unsupported Playwright launcher")
				}
				if kind == browserOwned {
					plan.Plugins[id] = append(plan.Plugins[id], alias)
				}
			}
			sort.Strings(plan.Plugins[id])
		}
	}
	for id := range config.Plugins {
		if id != "_default" && !seen[id] && codexBrowserPluginEnabled(config, id) {
			return browserMCPPlan{}, errors.New("browser automation unavailable: enabled Codex plugin has no inspectable installation")
		}
	}
	return plan, nil
}
