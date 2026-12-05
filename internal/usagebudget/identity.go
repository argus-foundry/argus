package usagebudget

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/argus-foundry/argus/internal/config"
)

// HealthDuplicate means the account is signed in to the same Claude login as
// another Argus account (Health.DuplicateOf). Its usage would be the other
// account's usage under the wrong name, so it is neither probed nor routed to.
const HealthDuplicate HealthState = "duplicate"

// identityStore holds the identity check's results. It is separate from the
// health store so a bridge reading (which restores ok) cannot clear it.
var identityStore struct {
	mu   sync.Mutex
	dup  map[string]Health
	last map[string]string
}

// readIdentity returns the signed-in login recorded in a .claude.json: its
// oauthAccount account and organization IDs. Only those two non-secret fields
// are decoded; credentials live in the keychain, never in this file's
// oauthAccount block. Test seam.
var readIdentity = func(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var f struct {
		OAuthAccount *struct {
			AccountUUID      string `json:"accountUuid"`
			OrganizationUUID string `json:"organizationUuid"`
		} `json:"oauthAccount"`
	}
	if json.Unmarshal(b, &f) != nil || f.OAuthAccount == nil || f.OAuthAccount.AccountUUID == "" {
		return "", false
	}
	return f.OAuthAccount.AccountUUID + "/" + f.OAuthAccount.OrganizationUUID, true
}

// homeDir is a test seam for the default account's ~/.claude.json.
var homeDir = os.UserHomeDir

// claudeJSONPath is the .claude.json a Claude launch on the account reads: in
// an explicit CLAUDE_CONFIG_DIR, else ~/.claude.json.
func claudeJSONPath(cfg config.Config, account string) (string, bool) {
	dir, explicit, err := cfg.ClaudeConfigDir(account)
	if err != nil {
		return "", false
	}
	if explicit {
		return filepath.Join(dir, ".claude.json"), true
	}
	home, err := homeDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(home, ".claude.json"), true
}

// checkIdentities flags every account signed in to the same Claude login as
// an earlier one (the configured default account first, then the literal
// default account, then names sorted) as
// duplicate, clears accounts whose login is unique again, and logs each
// account whose login changed since the last check. accounts are normalized
// names ("default" for the default account). An account whose login cannot be
// read keeps its current state.
func checkIdentities(cfg config.Config, accounts []string) {
	ordered := orderAccounts(accounts, healthKey(cfg.ResolveAccount("", "")))
	// Read every file before taking the lock: ~/.claude.json can be large and
	// AccountHealth callers wait on this lock.
	read := map[string]string{}
	for _, name := range ordered {
		if path, ok := claudeJSONPath(cfg, name); ok {
			if id, ok := readIdentity(path); ok {
				read[name] = id
			}
		}
	}
	owner := map[string]string{}
	now := nowFunc()
	identityStore.mu.Lock()
	if identityStore.last == nil {
		identityStore.last = map[string]string{}
	}
	if identityStore.dup == nil {
		identityStore.dup = map[string]Health{}
	}
	var changed, flagged, cleared []string
	var flaggedOf []string
	for _, name := range ordered {
		id, ok := read[name]
		if !ok {
			// Unreadable this round: keep its state, but let its last known
			// login still claim ownership so a later account sharing it is
			// not briefly cleared.
			if prev, seen := identityStore.last[name]; seen {
				if _, taken := owner[prev]; !taken {
					owner[prev] = name
				}
			}
			continue
		}
		if prev, seen := identityStore.last[name]; seen && prev != id {
			changed = append(changed, name+" ("+short(prev)+" -> "+short(id)+")")
		}
		identityStore.last[name] = id
		if first, taken := owner[id]; taken {
			if cur, was := identityStore.dup[name]; !was || cur.DuplicateOf != first {
				identityStore.dup[name] = Health{State: HealthDuplicate, Since: now, DuplicateOf: first}
				flagged, flaggedOf = append(flagged, name), append(flaggedOf, first)
			}
			continue
		}
		owner[id] = name
		if _, was := identityStore.dup[name]; was {
			delete(identityStore.dup, name)
			cleared = append(cleared, name)
		}
	}
	identityStore.mu.Unlock()
	for _, c := range changed {
		logWarn("[usagebudget] account %s is signed in to a different Claude login than before", c)
	}
	for i, name := range flagged {
		logWarn("[usagebudget] account %q is signed in to the same Claude login as %q; not probing or routing to it until it is signed in to its own login", name, flaggedOf[i])
	}
	for _, name := range cleared {
		logInfo("[usagebudget] account %q has its own Claude login again", name)
	}
}

// duplicateHealth returns the identity check's verdict for account.
func duplicateHealth(account string) (Health, bool) {
	identityStore.mu.Lock()
	defer identityStore.mu.Unlock()
	h, ok := identityStore.dup[healthKey(account)]
	return h, ok
}

// orderAccounts puts preferred (the account spawns use by default) first, then
// "default", then the rest sorted, so the account Argus actually uses keeps a
// shared login.
func orderAccounts(accounts []string, preferred string) []string {
	seen := map[string]bool{}
	var named []string
	hasDefault := false
	for _, a := range accounts {
		a = healthKey(a)
		if seen[a] {
			continue
		}
		seen[a] = true
		if a == "default" {
			hasDefault = true
			continue
		}
		named = append(named, a)
	}
	sort.Strings(named)
	if hasDefault {
		named = append([]string{"default"}, named...)
	}
	for i, a := range named {
		if a == preferred && i > 0 {
			named = append(append([]string{a}, named[:i]...), named[i+1:]...)
			break
		}
	}
	return named
}

// short truncates a login ID pair for logs.
func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// ResetIdentityForTest clears the identity check's state. Test-only.
func ResetIdentityForTest() {
	identityStore.mu.Lock()
	defer identityStore.mu.Unlock()
	identityStore.dup, identityStore.last = nil, nil
}
