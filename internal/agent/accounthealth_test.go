package agent

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

// Tests for fix-unreadable-account-routing's resident-agent delta.

// withHealth makes the named accounts (stored form: "" = default) report the
// given health.
func withHealth(t *testing.T, states map[string]usagebudget.HealthState) {
	t.Helper()
	orig := accountHealth
	accountHealth = func(stored string) usagebudget.Health { return usagebudget.Health{State: states[stored]} }
	t.Cleanup(func() { accountHealth = orig })
}

func TestResidentLeavesSignedOutAccount(t *testing.T) {
	now := time.Now()
	withHealth(t, map[string]usagebudget.HealthState{"personal": usagebudget.HealthSignedOut})
	d := DecideResidentAccount(planCfg("personal", "default"), "personal", true, map[string]usagebudget.Reading{"personal": rd(5, 5, now)}, now)
	testutil.Equal(t, d.Target, "default")
	testutil.Equal(t, d.Reason, ResidentMoveSignedOut)
	testutil.True(t, d.Urgent)

	r := DecideResidentRestartAccount(planCfg("personal", "default"), "personal", true, nil, now)
	testutil.Equal(t, r.Target, "default")
	testutil.Equal(t, r.Reason, ResidentMoveSignedOut)
	testutil.True(t, r.Urgent)
}

func TestResidentStartSkipsSignedOut(t *testing.T) {
	now := time.Now()
	withHealth(t, map[string]usagebudget.HealthState{"personal": usagebudget.HealthSignedOut})
	got, _ := ResidentStartAccount(planCfg("personal", "default"), "", nil, now)
	testutil.Equal(t, got, "default")
}

func TestResidentNoneUsableCountsSignedOut(t *testing.T) {
	now := time.Now()
	withHealth(t, map[string]usagebudget.HealthState{"personal": usagebudget.HealthSignedOut, "work": usagebudget.HealthSignedOut})
	d := DecideResidentAccount(planCfg("personal", "work"), "personal", false, nil, now)
	testutil.True(t, d.NoneUsable)
}

func TestUnreadableIsNotUnusable(t *testing.T) {
	now := time.Now()
	withHealth(t, map[string]usagebudget.HealthState{"personal": usagebudget.HealthUnreadable})
	testutil.False(t, AccountUnusable("personal", usagebudget.Reading{}, now))
	d := DecideResidentAccount(planCfg("personal", "default"), "personal", false, nil, now)
	testutil.Equal(t, d.Target, "")
}

func TestAccountSignedOutDefaultKey(t *testing.T) {
	withHealth(t, map[string]usagebudget.HealthState{"": usagebudget.HealthSignedOut})
	testutil.True(t, AccountSignedOut("default"))
	testutil.False(t, AccountSignedOut("personal"))
}

func TestResidentSkipsDuplicateLogin(t *testing.T) {
	now := time.Now()
	orig := accountHealth
	accountHealth = func(stored string) usagebudget.Health {
		if stored == "personal" {
			return usagebudget.Health{State: usagebudget.HealthDuplicate, DuplicateOf: "default"}
		}
		return usagebudget.Health{}
	}
	t.Cleanup(func() { accountHealth = orig })
	testutil.Equal(t, AccountDuplicateOf("personal"), "default")
	testutil.Equal(t, AccountDuplicateOf("default"), "")
	got, _ := ResidentStartAccount(planCfg("personal", "default"), "", nil, now)
	testutil.Equal(t, got, "default")
	d := DecideResidentAccount(planCfg("personal", "default"), "personal", false, nil, now)
	testutil.Equal(t, d.Target, "default")
	testutil.Equal(t, d.Reason, ResidentMoveDuplicate)
	testutil.True(t, d.Urgent)
}

// A user-chosen "auto" move never lands a Claude task on a signed-out or
// duplicate-login account, whose unknown reading would score as 0%.
func TestAutoMoveSkipsSignedOutAndDuplicate(t *testing.T) {
	orig := accountHealth
	accountHealth = func(stored string) usagebudget.Health {
		switch stored {
		case "work":
			return usagebudget.Health{State: usagebudget.HealthSignedOut}
		case "":
			return usagebudget.Health{State: usagebudget.HealthDuplicate, DuplicateOf: "personal"}
		}
		return usagebudget.Health{}
	}
	t.Cleanup(func() { accountHealth = orig })
	cfg := planCfg()

	_, err := resolveMoveTarget(cfg, "claude", "personal", AutoMoveTarget, nil, "")
	testutil.ErrorIs(t, err, ErrAccount)

	accountHealth = func(stored string) usagebudget.Health {
		if stored == "work" {
			return usagebudget.Health{State: usagebudget.HealthSignedOut}
		}
		return usagebudget.Health{}
	}
	got, err := resolveMoveTarget(cfg, "claude", "personal", AutoMoveTarget, nil, "")
	testutil.NoError(t, err)
	testutil.Equal(t, got, "default")

	// An explicitly named account is the user's call: still allowed.
	got, err = resolveMoveTarget(cfg, "claude", "personal", "work", nil, "")
	testutil.NoError(t, err)
	testutil.Equal(t, got, "work")
}

// The TUI's "auto (now X)" preview applies the same signed-in filter, and an
// installed health source (the TUI's daemon-backed one) is what it reads.
func TestPreviewAndHealthSource(t *testing.T) {
	restore := SetAccountHealthSource(func(stored string) usagebudget.Health {
		if stored == "work" {
			return usagebudget.Health{State: usagebudget.HealthSignedOut}
		}
		return usagebudget.Health{}
	})
	defer restore()
	cfg := planCfg()
	got, ok := PreviewMoveTarget(nil, nil, cfg, map[string]usagebudget.Reading{}, "claude", "personal")
	testutil.True(t, ok)
	testutil.Equal(t, got, "default")
	testutil.True(t, AccountSignedOut("work"))
	restore()
	testutil.False(t, AccountSignedOut("work"))
}
