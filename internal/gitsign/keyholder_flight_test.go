package gitsign

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/argus-foundry/argus/internal/testutil"
)

var errTestUnavailable = errors.New("test resolver unavailable")

// waiters reports how many callers are parked on the in-flight attempt.
func (h *KeyHolder) waiters() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.inflight == nil {
		return 0
	}
	return h.inflight.waiters
}

// Concurrent callers during an outage share one in-flight attempt instead of
// each re-running the (slow) resolve behind the mutex; a later call retries.
func TestKeyHolder_SingleFlight(t *testing.T) {
	const n = 8
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var privCalls, pubCalls atomic.Int32
	resolve := func(source string) (string, error) {
		switch source {
		case PrivateKeyRef(testRef):
			if privCalls.Add(1) == 1 {
				started <- struct{}{}
				<-release
			}
		case PublicKeyRef(testRef):
			pubCalls.Add(1)
		}
		return "", errTestUnavailable
	}
	h := NewKeyHolder(resolve, testRef)

	errs := make([]error, n)
	signers := make([]ssh.Signer, n)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		signers[0], errs[0] = h.Signer()
	}()
	<-started
	for i := 1; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			signers[i], errs[i] = h.Signer()
		}(i)
	}
	deadline := time.Now().Add(10 * time.Second)
	for h.waiters() != n-1 {
		if time.Now().After(deadline) {
			t.Fatalf("waiters = %d, want %d", h.waiters(), n-1)
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	wg.Wait()

	testutil.Equal(t, privCalls.Load(), int32(1))
	for i := range n {
		testutil.ErrorIs(t, errs[i], ErrUnresolved)
		testutil.Nil(t, signers[i])
	}

	// The failure is not memoized: the next call starts a new attempt.
	_, err := h.Signer()
	testutil.ErrorIs(t, err, ErrUnresolved)
	testutil.Equal(t, privCalls.Load(), int32(2))
	testutil.Equal(t, h.waiters(), 0)
}

func TestKeyHolder_PassphraseProtected(t *testing.T) {
	pk, sk, err := ed25519.GenerateKey(rand.Reader)
	testutil.NoError(t, err)
	sshPub, err := ssh.NewPublicKey(pk)
	testutil.NoError(t, err)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(sk, "", []byte("hunter2"))
	testutil.NoError(t, err)
	pub := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
	res := newStubResolver(map[string]string{
		PublicKeyRef(testRef):  pub,
		PrivateKeyRef(testRef): string(pem.EncodeToMemory(block)),
	})
	s, err := NewKeyHolder(res.resolve, testRef).Signer()
	testutil.ErrorIs(t, err, ErrUnresolved)
	testutil.Nil(t, s)
	testutil.Contains(t, err.Error(), "is passphrase-protected")
	testutil.False(t, strings.Contains(err.Error(), "PRIVATE KEY"))
	testutil.False(t, strings.Contains(err.Error(), pub))
}

// A panic inside the resolve (a resolver bug, or ssh.ParsePrivateKey) must
// not wedge the holder: the attempt is cleaned up, the panic surfaces as a
// named ErrUnresolved, and later callers start a fresh attempt instead of
// blocking forever on a done channel that never closes.
func TestKeyHolder_PanicDoesNotWedge(t *testing.T) {
	k := newTestKey(t)
	var healthy atomic.Bool
	resolve := func(source string) (string, error) {
		if !healthy.Load() {
			panic("resolver exploded")
		}
		switch source {
		case PrivateKeyRef(testRef):
			return k.priv, nil
		case PublicKeyRef(testRef):
			return k.pub, nil
		}
		return "", errTestUnavailable
	}
	h := NewKeyHolder(resolve, testRef)

	s, err := h.Signer()
	testutil.ErrorIs(t, err, ErrUnresolved)
	testutil.Contains(t, err.Error(), "key parse panicked")
	testutil.Nil(t, s)

	done := make(chan error, 1)
	go func() {
		_, err := h.Signer()
		done <- err
	}()
	select {
	case err := <-done:
		testutil.ErrorIs(t, err, ErrUnresolved)
	case <-time.After(5 * time.Second):
		t.Fatal("second Signer() blocked after a panicking resolve")
	}

	healthy.Store(true)
	got := mustSigner(t, h)
	testutil.Equal(t, string(got.PublicKey().Marshal()), string(k.ssh.Marshal()))
}
