package agent

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

// pubKeyStub swaps the resolver for a scripted one and freezes the clock.
type pubKeyStub struct {
	mu      sync.Mutex
	calls   int
	results []struct {
		key string
		err error
	}
	done chan struct{}
}

func (s *pubKeyStub) resolve(config.Config, string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.calls
	s.calls++
	if i >= len(s.results) {
		i = len(s.results) - 1
	}
	r := s.results[i]
	if s.done != nil && s.calls > 1 {
		defer func() { s.done <- struct{}{} }()
	}
	return r.key, r.err
}

func (s *pubKeyStub) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func setupPubKeyStub(t *testing.T, results ...struct {
	key string
	err error
}) (*pubKeyStub, *time.Time) {
	t.Helper()
	stub := &pubKeyStub{results: results, done: make(chan struct{}, 4)}
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	prevResolve, prevNow := resolveAgentSigningPublicKey, publicKeyNow
	resolveAgentSigningPublicKey = stub.resolve
	publicKeyNow = func() time.Time { return now }
	resetLaunchPublicKeyCache()
	t.Cleanup(func() {
		resolveAgentSigningPublicKey, publicKeyNow = prevResolve, prevNow
		resetLaunchPublicKeyCache()
	})
	return stub, &now
}

type res = struct {
	key string
	err error
}

func waitRefresh(t *testing.T, s *pubKeyStub) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		t.Fatal("background refresh never ran")
	}
	// The refresh writes the entry after the resolver returns.
	for range 200 {
		publicKeyMu.Lock()
		e := publicKeyCache["src"]
		busy := e != nil && e.refreshing
		publicKeyMu.Unlock()
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("refresh did not finish")
}

func TestLaunchPublicKey(t *testing.T) {
	t.Run("repeat launch reuses the key without resolving", func(t *testing.T) {
		stub, _ := setupPubKeyStub(t, res{key: " ssh-ed25519 AAAA "})
		for range 3 {
			got, err := launchPublicKey(config.Config{}, "src")
			testutil.NoError(t, err)
			testutil.Equal(t, got, "ssh-ed25519 AAAA")
		}
		testutil.Equal(t, stub.count(), 1)
	})

	t.Run("stale key returns immediately and refreshes once in the background", func(t *testing.T) {
		stub, now := setupPubKeyStub(t, res{key: "old"}, res{key: "new"})
		_, _ = launchPublicKey(config.Config{}, "src")
		*now = now.Add(publicKeyRefreshAfter)
		got, err := launchPublicKey(config.Config{}, "src")
		testutil.NoError(t, err)
		testutil.Equal(t, got, "old")
		waitRefresh(t, stub)
		got, _ = launchPublicKey(config.Config{}, "src")
		testutil.Equal(t, got, "new")
		testutil.Equal(t, stub.count(), 2)
	})

	t.Run("failed refresh keeps the previous key", func(t *testing.T) {
		stub, now := setupPubKeyStub(t, res{key: "old"}, res{err: errors.New("op down")})
		_, _ = launchPublicKey(config.Config{}, "src")
		*now = now.Add(publicKeyRefreshAfter)
		_, _ = launchPublicKey(config.Config{}, "src")
		waitRefresh(t, stub)
		got, err := launchPublicKey(config.Config{}, "src")
		testutil.NoError(t, err)
		testutil.Equal(t, got, "old")
	})

	t.Run("failed first resolve is not kept", func(t *testing.T) {
		stub, _ := setupPubKeyStub(t, res{err: errors.New("op down")}, res{key: "k"})
		stub.done = nil
		_, err := launchPublicKey(config.Config{}, "src")
		testutil.Equal(t, err != nil, true)
		got, err := launchPublicKey(config.Config{}, "src")
		testutil.NoError(t, err)
		testutil.Equal(t, got, "k")
		testutil.Equal(t, stub.count(), 2)
	})

	t.Run("blank key is not kept", func(t *testing.T) {
		stub, _ := setupPubKeyStub(t, res{key: "  "}, res{key: "k"})
		stub.done = nil
		got, err := launchPublicKey(config.Config{}, "src")
		testutil.NoError(t, err)
		testutil.Equal(t, got, "")
		got, _ = launchPublicKey(config.Config{}, "src")
		testutil.Equal(t, got, "k")
	})
}
