package config

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
)

// FileName is the basename of the optional user TOML config under the argus
// data dir (~/.argus/config.toml).
//
// It is an OVERRIDE layer applied on top of the built-in defaults and the
// SQLite-backed settings: any field present in the file wins, and absent fields
// fall through to the DB/default value. Precedence is therefore
//
//	DefaultConfig()  <  DB (settings menu)  <  config.toml
//
// This lets power users customize beyond what the settings menu exposes
// (keybindings, theme, spinner, icons, …) — the same role alacritty.toml plays
// for Alacritty. The file is optional; a missing file changes nothing.
const FileName = "config.toml"

// FileLoader overlays a TOML config file onto a base Config. It caches the raw
// file bytes keyed by modtime+size, so the frequently-called db.Config() path
// re-reads from disk only after the file actually changes — giving
// alacritty-style live reload without a fsnotify goroutine and without
// re-reading on every call.
//
// A nil *FileLoader and a loader with an empty path are both valid no-ops, so
// in-memory/test databases that must never touch the real ~/.argus file can
// leave the loader unset.
type FileLoader struct {
	loggedLegacyBoardBackend bool
	path                     string

	mu      sync.Mutex
	cached  []byte    // last successfully read bytes (nil when file absent)
	modTime time.Time // modtime of the cached bytes
	size    int64     // size of the cached bytes
	primed  bool      // true once a stat/read has populated the cache fields
	err     error     // last stat/read/parse error (nil when file is simply absent)

	// backendRoutingTierDefined mirrors the most recent Apply call's finding on
	// whether config.toml itself defines a non-empty [[backend_routing.tier]]
	// list — the one piece of Apply's toml.MetaData that a caller needs kept
	// (everything else about which keys decoded is otherwise discarded, see the
	// unknown-key comment in Apply). The Settings backend-tier category
	// (add-tiered-backend-routing) needs the SOURCE of the merged tier list,
	// not just its resolved value, to know whether to render read-only.
	backendRoutingTierDefined bool

	// accountSources mirrors the most recent Apply call's finding on which
	// account settings the file defines (see AccountSources).
	accountSources            AccountSources
	assistantSources          AssistantSources
	residentMaxWorkersDefined bool
	boardPortDefined          bool
	residentAccountsDefined   bool
	residentAutoSwitchDefined bool
	residentSources           ResidentSources
	// projectsDefined holds project names the most recent Apply found under [projects.<name>].
	projectsDefined map[string]bool
}

// NewFileLoader returns a loader for the given path. An empty path makes Apply a
// no-op.
func NewFileLoader(path string) *FileLoader {
	return &FileLoader{path: path}
}

// Path returns the file path the loader reads from (empty for a no-op loader).
func (l *FileLoader) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Apply overlays the TOML file onto base, overriding only the fields present in
// the file, and returns the merged Config. A missing file (or an empty/nil
// loader) returns base unchanged. Stat/read/parse errors also return base
// otherwise unchanged, with the error retrievable via Err() and copied into
// the returned Config's ConfigFileError (cleared on every other outcome of a
// non-nil loader).
//
// base's map fields (Backends, Projects) are cloned before merging, so the
// caller's maps are never mutated even though TOML decoding writes into them.
func (l *FileLoader) Apply(base Config) Config {
	if l == nil || l.path == "" {
		return base
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	// Errors are logged once on the nil→error transition (a persistently broken
	// file must not spam the log on every — frequent — Config() call). Tracking
	// the prior error state, rather than the file-changed flag, also catches a
	// genuine stat/read failure on the very first call.
	prevErr := l.err

	data, changed, ok := l.readLocked()
	if !ok {
		l.backendRoutingTierDefined = false
		l.accountSources = AccountSources{}
		l.assistantSources = AssistantSources{}
		l.residentMaxWorkersDefined = false
		l.boardPortDefined = false
		l.residentAccountsDefined = false
		l.residentAutoSwitchDefined = false
		l.residentSources = ResidentSources{}
		l.projectsDefined = nil
		if l.err != nil && prevErr == nil {
			slog.Warn("argus config: cannot read config.toml, keeping current config; agent commit signing fails closed until fixed", "path", l.path, "err", l.err)
		}
		base.ConfigFileError = ""
		if l.err != nil {
			base.ConfigFileError = l.err.Error()
		}
		return base
	}

	merged := base
	merged.ConfigFileError = ""
	merged.Backends = cloneBackends(base.Backends)
	merged.Projects = cloneProjects(base.Projects)
	merged.Accounts = maps.Clone(base.Accounts)
	merged.ProjectAccounts = maps.Clone(base.ProjectAccounts)
	merged.ProjectArtifactAccounts = maps.Clone(base.ProjectArtifactAccounts)
	merged.Resident.WorkerAccounts = maps.Clone(base.Resident.WorkerAccounts)
	merged.ArtifactTokens = maps.Clone(base.ArtifactTokens)
	merged.Assistants.Targets = maps.Clone(base.Assistants.Targets)

	// The returned MetaData (which keys decoded) is intentionally discarded:
	// unknown/misspelled keys are silently ignored so the file stays
	// forward-compatible. Don't "fix" this into a strict decode — a typo
	// blocking the whole overlay would be worse than a silent no-op.
	meta, derr := toml.Decode(string(data), &merged)
	if derr == nil {
		derr = merged.Git.Validate()
	}
	if derr != nil {
		l.err = fmt.Errorf("parsing %s: %w", l.path, derr)
		l.backendRoutingTierDefined = false
		l.accountSources = AccountSources{}
		l.assistantSources = AssistantSources{}
		l.residentMaxWorkersDefined = false
		l.boardPortDefined = false
		l.residentAccountsDefined = false
		l.residentAutoSwitchDefined = false
		l.residentSources = ResidentSources{}
		l.projectsDefined = nil
		if prevErr == nil {
			slog.Warn("argus config: ignoring config.toml (parse error); agent commit signing fails closed until fixed", "path", l.path, "err", derr)
		}
		base.ConfigFileError = l.err.Error()
		return base
	}
	if meta.IsDefined("board", "backend") && !l.loggedLegacyBoardBackend {
		l.loggedLegacyBoardBackend = true
		slog.Warn("argus config: [board] backend is ignored; board storage uses Takk")
	}
	l.backendRoutingTierDefined = meta.IsDefined("backend_routing", "tier") && len(merged.BackendRouting.Tiers) > 0
	l.accountSources = accountSourcesFrom(meta)
	l.assistantSources = assistantSourcesFrom(meta)
	l.residentMaxWorkersDefined = meta.IsDefined("resident", "max_workers")
	l.boardPortDefined = meta.IsDefined("board", "port")
	l.residentAccountsDefined = meta.IsDefined("resident", "accounts") || meta.IsDefined("resident", "account")
	l.residentAutoSwitchDefined = meta.IsDefined("resident", "auto_switch_account")
	if legacy := strings.TrimSpace(merged.Resident.LegacyAccount); legacy != "" && !meta.IsDefined("resident", "accounts") {
		merged.Resident.Accounts = []string{legacy}
		if changed {
			slog.Warn("argus config: [resident] account is deprecated; read as accounts = [...]", "account", legacy)
		}
	}
	l.residentSources = ResidentSources{WorkerAccounts: map[string]bool{}}
	for _, key := range meta.Keys() {
		if len(key) == 3 && key[0] == "resident" && key[1] == "worker_accounts" {
			l.residentSources.WorkerAccounts[key[2]] = true
		}
	}
	l.projectsDefined = projectsDefinedFrom(meta)
	if changed {
		slog.Info("argus config: applied config.toml overrides", "path", l.path)
	}
	l.err = nil
	return merged
}

// accountSourcesFrom extracts the account-related keys a decoded file defined.
func accountSourcesFrom(meta toml.MetaData) AccountSources {
	src := AccountSources{Accounts: map[string]bool{}, Projects: map[string]bool{}}
	for _, k := range meta.Keys() {
		switch {
		case len(k) >= 2 && k[0] == "accounts":
			src.Accounts[k[1]] = true
		case len(k) == 1 && k[0] == "default_account":
			src.Default = true
		case len(k) >= 2 && k[0] == "project_accounts":
			src.Projects[k[1]] = true
		}
	}
	return src
}

func projectsDefinedFrom(meta toml.MetaData) map[string]bool {
	out := map[string]bool{}
	for _, k := range meta.Keys() {
		if len(k) >= 2 && k[0] == "projects" {
			out[k[1]] = true
		}
	}
	return out
}

// ProjectDefined reports whether the most recent Apply call found config.toml
// defining [projects.<name>]. nil-safe; reflects only the last Apply.
func (l *FileLoader) ProjectDefined(name string) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.projectsDefined[name]
}

// AccountSources returns which account settings the most recent Apply call
// found config.toml defining. nil-safe; reflects only the last Apply.
func (l *FileLoader) AccountSources() AccountSources {
	if l == nil {
		return AccountSources{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.accountSources
}

// DefinesBackendRoutingTiers reports whether the most recent Apply call found
// config.toml defining a non-empty [[backend_routing.tier]] list — i.e.
// whether config.toml, not the DB, is the active tier list's authoritative
// source (specs/config-management/spec.md's storage-precedence requirement).
// nil-safe (a nil loader defines nothing). Reflects only the last Apply call;
// a caller needing a fresh answer must call Apply (e.g. via db.DB.Config())
// first in the same cycle.
func (l *FileLoader) DefinesBackendRoutingTiers() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backendRoutingTierDefined
}

// Err returns the last error encountered by Apply (a stat/read/parse failure),
// or nil. A missing file is not an error.
func (l *FileLoader) Err() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

// readLocked returns the (possibly cached) file bytes. The bool "changed"
// reports whether a fresh read happened (vs. a cache hit); "ok" is false when
// the file is absent or unreadable. On any error it sets l.err (cleared to nil
// for a simply-absent file, which is not an error). Caller must hold l.mu.
func (l *FileLoader) readLocked() (data []byte, changed, ok bool) {
	info, err := os.Stat(l.path)
	if err != nil {
		l.cached, l.size, l.modTime, l.primed = nil, 0, time.Time{}, true
		if errors.Is(err, fs.ErrNotExist) {
			l.err = nil // an absent file is the common, non-error case
		} else {
			l.err = fmt.Errorf("stat %s: %w", l.path, err)
		}
		return nil, false, false
	}

	if l.primed && l.cached != nil && info.Size() == l.size && info.ModTime().Equal(l.modTime) {
		return l.cached, false, true // cache hit
	}

	contents, err := os.ReadFile(l.path)
	if err != nil {
		l.cached, l.size, l.modTime, l.primed = nil, 0, time.Time{}, true
		l.err = fmt.Errorf("reading %s: %w", l.path, err)
		return nil, false, false
	}
	l.cached, l.size, l.modTime, l.primed = contents, info.Size(), info.ModTime(), true
	return contents, true, true
}

func cloneBackends(m map[string]Backend) map[string]Backend {
	if m == nil {
		return nil
	}
	out := make(map[string]Backend, len(m))
	maps.Copy(out, m)
	return out
}

func cloneProjects(m map[string]Project) map[string]Project {
	if m == nil {
		return nil
	}
	out := make(map[string]Project, len(m))
	maps.Copy(out, m)
	return out
}

// ResidentMaxWorkersDefined reports a config.toml override for Settings.
func (l *FileLoader) ResidentMaxWorkersDefined() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.residentMaxWorkersDefined
}

// ResidentAccountsDefined reports whether config.toml sets [resident] accounts
// (Settings then shows the list read-only).
func (l *FileLoader) ResidentAccountsDefined() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.residentAccountsDefined
}

// ResidentAutoSwitchDefined reports whether config.toml sets [resident]
// auto_switch_account (Settings then shows the toggle read-only).
func (l *FileLoader) ResidentAutoSwitchDefined() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.residentAutoSwitchDefined
}

// BoardPortDefined reports whether config.toml sets [board] port (the board's
// Settings page then shows the port read-only).
func (l *FileLoader) BoardPortDefined() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.boardPortDefined
}

// AssistantSources records which assistant keys config.toml defines.
type AssistantSources struct {
	Default bool
	Targets map[string]bool
}

func assistantSourcesFrom(meta toml.MetaData) AssistantSources {
	src := AssistantSources{Targets: map[string]bool{}}
	for _, k := range meta.Keys() {
		switch {
		case len(k) >= 3 && k[0] == "assistants" && k[1] == "targets":
			src.Targets[k[2]] = true
		case len(k) == 2 && k[0] == "assistants" && k[1] == "default":
			src.Default = true
		}
	}
	return src
}

// AssistantSources reports the assistant keys of the last applied config.toml.
func (l *FileLoader) AssistantSources() AssistantSources {
	if l == nil {
		return AssistantSources{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.assistantSources
}
