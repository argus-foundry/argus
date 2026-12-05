package usagebudget

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

// Tests for fix-unreadable-account-routing's duplicate-identity check.

func writeLogin(t *testing.T, dir, account, org string) {
	t.Helper()
	body := `{"oauthAccount":{"accountUuid":"` + account + `","organizationUuid":"` + org + `","emailAddress":"x"}}`
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(body), 0o600))
}

// identityFixture returns a config with a personal account whose
// CLAUDE_CONFIG_DIR is personalDir, and the fake home holding ~/.claude.json.
func identityFixture(t *testing.T) (cfg config.Config, home, personalDir string) {
	t.Helper()
	resetState(t)
	home, _ = homeDir()
	personalDir = t.TempDir()
	cfg = config.DefaultConfig()
	cfg.Accounts = map[string]config.Account{"personal": {ClaudeConfigDir: personalDir}}
	cfg.BackendRouting.Tiers = []config.BackendTier{{Backend: "claude", Account: "personal", Probe: config.ProbeClaudeUsage}}
	return cfg, home, personalDir
}

func TestIdentity_BothOnWorkIsDuplicateAndNotProbed(t *testing.T) {
	cfg, home, personalDir := identityFixture(t)
	readSlog := captureSlog(t)
	writeLogin(t, home, "work-acct-1234", "work-org-5678")
	writeLogin(t, personalDir, "work-acct-1234", "work-org-5678")
	orig := startAccountUsageSession
	t.Cleanup(func() { startAccountUsageSession = orig })
	probed := 0
	startAccountUsageSession = func(context.Context, string, string) (usageSession, error) {
		probed++
		return newFakeSession(sampleUsageFrame()), nil
	}

	testutil.NoError(t, ProbeConfiguredAccounts(context.Background(), cfg))

	h := AccountHealth("personal")
	testutil.Equal(t, h.State, HealthDuplicate)
	testutil.Equal(t, h.DuplicateOf, "default")
	testutil.Equal(t, AccountHealth("").State, HealthOK)
	testutil.Equal(t, probed, 0)
	_, ok := CachedClaudePctForAccount("personal")
	testutil.False(t, ok)
	log := readSlog()
	testutil.Contains(t, log, "same Claude login as")
	testutil.False(t, strings.Contains(log, "work-acct-1234"))
}

func TestIdentity_ReloginClearsAndLogsChange(t *testing.T) {
	cfg, home, personalDir := identityFixture(t)
	sampleNow()
	readSlog := captureSlog(t)
	writeLogin(t, home, "work-acct", "work-org")
	writeLogin(t, personalDir, "work-acct", "work-org")
	orig := startAccountUsageSession
	t.Cleanup(func() { startAccountUsageSession = orig })
	startAccountUsageSession = func(context.Context, string, string) (usageSession, error) {
		return newFakeSession(sampleUsageFrame()), nil
	}
	testutil.NoError(t, ProbeConfiguredAccounts(context.Background(), cfg))
	testutil.Equal(t, AccountHealth("personal").State, HealthDuplicate)

	writeLogin(t, personalDir, "personal-acct", "personal-org")
	testutil.NoError(t, ProbeConfiguredAccounts(context.Background(), cfg))

	testutil.Equal(t, AccountHealth("personal").State, HealthOK)
	_, ok := CachedClaudePctForAccount("personal")
	testutil.True(t, ok)
	log := readSlog()
	testutil.Equal(t, strings.Count(log, "different Claude login than before"), 1)
	testutil.Contains(t, log, "has its own Claude login again")
}

func TestIdentity_UnknownLoginUnchanged(t *testing.T) {
	cfg, home, personalDir := identityFixture(t)
	writeLogin(t, home, "work-acct", "work-org")
	testutil.NoError(t, os.WriteFile(filepath.Join(personalDir, ".claude.json"), []byte(`{"numStartups":3}`), 0o600))
	checkIdentities(cfg, []string{"default", "personal"})
	testutil.Equal(t, AccountHealth("personal").State, HealthOK)

	// A duplicate whose login becomes unreadable stays a duplicate.
	writeLogin(t, personalDir, "work-acct", "work-org")
	checkIdentities(cfg, []string{"default", "personal"})
	testutil.Equal(t, AccountHealth("personal").State, HealthDuplicate)
	testutil.NoError(t, os.Remove(filepath.Join(personalDir, ".claude.json")))
	checkIdentities(cfg, []string{"default", "personal"})
	testutil.Equal(t, AccountHealth("personal").State, HealthDuplicate)
}

func TestIdentity_BridgeDoesNotClearDuplicate(t *testing.T) {
	cfg, home, personalDir := identityFixture(t)
	writeLogin(t, home, "a", "o")
	writeLogin(t, personalDir, "a", "o")
	checkIdentities(cfg, []string{"default", "personal"})
	restore := SetBridgeReader(func(string) (Reading, bool) { return Reading{Percentage: 3}, true })
	defer restore()
	testutil.Equal(t, AccountHealth("personal").State, HealthDuplicate)
}

// The first account in order (default, then names sorted) keeps the login.
func TestIdentity_OrderAndStableSince(t *testing.T) {
	cfg, home, personalDir := identityFixture(t)
	zDir := t.TempDir()
	cfg.Accounts["alpha"] = config.Account{ClaudeConfigDir: zDir}
	writeLogin(t, home, "w", "o")
	writeLogin(t, personalDir, "p", "o")
	writeLogin(t, zDir, "p", "o")
	t0 := time.Date(2026, 12, 4, 20, 28, 0, 0, time.UTC)
	nowFunc = func() time.Time { return t0 }
	checkIdentities(cfg, []string{"personal", "alpha", "default"})
	testutil.Equal(t, AccountHealth("alpha").State, HealthOK)
	testutil.Equal(t, AccountHealth("personal").DuplicateOf, "alpha")
	nowFunc = func() time.Time { return t0.Add(time.Hour) }
	checkIdentities(cfg, []string{"personal", "alpha", "default"})
	testutil.True(t, AccountHealth("personal").Since.Equal(t0))
}

func TestOrderAccounts(t *testing.T) {
	testutil.DeepEqual(t, orderAccounts([]string{"z", "", "a", "default", "a"}, "default"), []string{"default", "a", "z"})
	testutil.DeepEqual(t, orderAccounts([]string{"b", "a"}, "default"), []string{"a", "b"})
	testutil.DeepEqual(t, orderAccounts([]string{"default", "a", "work"}, "work"), []string{"work", "default", "a"})
	testutil.Equal(t, short("1234567890"), "12345678")
	testutil.Equal(t, short("12"), "12")
}

// When the owner's .claude.json is unreadable for one round, its last known
// login still owns the identity: the duplicate stays flagged.
func TestIdentity_UnreadableOwnerKeepsDuplicate(t *testing.T) {
	cfg, home, personalDir := identityFixture(t)
	writeLogin(t, home, "w", "o")
	writeLogin(t, personalDir, "w", "o")
	checkIdentities(cfg, []string{"default", "personal"})
	testutil.Equal(t, AccountHealth("personal").State, HealthDuplicate)

	testutil.NoError(t, os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAc`), 0o600))
	checkIdentities(cfg, []string{"default", "personal"})

	testutil.Equal(t, AccountHealth("personal").State, HealthDuplicate)
	testutil.Equal(t, AccountHealth("personal").DuplicateOf, "default")
}

// The configured default account keeps a shared login, so the account spawns
// actually use is never the one flagged duplicate.
func TestIdentity_ConfiguredDefaultOwnsSharedLogin(t *testing.T) {
	cfg, home, personalDir := identityFixture(t)
	cfg.DefaultAccount = "personal"
	writeLogin(t, home, "w", "o")
	writeLogin(t, personalDir, "w", "o")

	checkIdentities(cfg, []string{"default", "personal"})

	testutil.Equal(t, AccountHealth("personal").State, HealthOK)
	testutil.Equal(t, AccountHealth("").DuplicateOf, "personal")
}

// RecheckAccount probes the one account now and clears a stale sign-out; a
// duplicate login is re-flagged instead of probed.
func TestRecheckAccount(t *testing.T) {
	cfg, home, personalDir := identityFixture(t)
	sampleNow()
	writeLogin(t, home, "w", "o")
	writeLogin(t, personalDir, "p", "o")
	MarkSignedOut("personal", "session t1")
	orig := startAccountUsageSession
	t.Cleanup(func() { startAccountUsageSession = orig })
	probed := 0
	startAccountUsageSession = func(context.Context, string, string) (usageSession, error) {
		probed++
		return newFakeSession(sampleUsageFrame()), nil
	}

	RecheckAccount(context.Background(), cfg, "personal")
	testutil.Equal(t, probed, 1)
	testutil.Equal(t, AccountHealth("personal").State, HealthOK)

	writeLogin(t, personalDir, "w", "o")
	RecheckAccount(context.Background(), cfg, "personal")
	testutil.Equal(t, probed, 1)
	testutil.Equal(t, AccountHealth("personal").State, HealthDuplicate)
}

// When the configured default owns the login, the literal default account is
// the duplicate, and it is not probed either.
func TestIdentity_DuplicateDefaultIsNotProbed(t *testing.T) {
	cfg, home, personalDir := identityFixture(t)
	cfg.DefaultAccount = "personal"
	writeLogin(t, home, "w", "o")
	writeLogin(t, personalDir, "w", "o")
	orig := startAccountUsageSession
	origDefault := startUsageSession
	t.Cleanup(func() { startAccountUsageSession, startUsageSession = orig, origDefault })
	var probed []string
	startAccountUsageSession = func(_ context.Context, _ string, dir string) (usageSession, error) {
		probed = append(probed, dir)
		return newFakeSession(sampleUsageFrame()), nil
	}
	startUsageSession = func(context.Context, string) (usageSession, error) {
		probed = append(probed, "default")
		return newFakeSession(sampleUsageFrame()), nil
	}

	testutil.NoError(t, ProbeConfiguredAccounts(context.Background(), cfg))

	testutil.Equal(t, AccountHealth("").DuplicateOf, "personal")
	testutil.DeepEqual(t, probed, []string{personalDir})
}
