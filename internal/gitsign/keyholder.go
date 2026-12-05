package gitsign

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

// policyAgentKey mirrors config.GitSigningAgentKey; kept as a literal so this
// package does not import internal/config.
const policyAgentKey = "agent-key"

// Resolver resolves a secret reference and returns a safe diagnostic on
// failure. Its errors must never include secret material or raw tool output.
type Resolver func(source string) (string, error)

// KeyHolder resolves the agent signing key on first use and keeps the parsed
// signer in memory for the life of the process. Only success is memoized: a
// failed resolve is retried on the next call, so a 1Password recovery needs
// no restart. Resolves are single-flight: callers arriving while an attempt
// is running share its result (success or failure) instead of queueing
// behind the lock and each re-running a slow `op read`.
type KeyHolder struct {
	resolve Resolver
	ref     string

	mu       sync.Mutex
	signer   ssh.Signer
	inflight *resolveAttempt
}

// resolveAttempt is one in-flight resolve; done closes when s/err are set.
type resolveAttempt struct {
	done    chan struct{}
	s       ssh.Signer
	err     error
	waiters int // callers sharing this attempt besides its starter (tests)
}

// NewKeyHolder returns a holder that resolves ref's key halves through resolve.
func NewKeyHolder(resolve Resolver, ref string) *KeyHolder {
	return &KeyHolder{resolve: resolve, ref: ref}
}

// Signer returns the memoized signer, resolving it first if needed. Errors
// wrap ErrUnresolved or ErrMismatch with a cause that never includes key
// material.
func (h *KeyHolder) Signer() (s ssh.Signer, err error) {
	h.mu.Lock()
	if h.signer != nil {
		s := h.signer
		h.mu.Unlock()
		return s, nil
	}
	if a := h.inflight; a != nil {
		a.waiters++
		h.mu.Unlock()
		<-a.done
		return a.s, a.err
	}
	a := &resolveAttempt{done: make(chan struct{})}
	h.inflight = a
	h.mu.Unlock()

	// Cleanup is deferred so a panic in the resolver or the key parser still
	// clears inflight and closes done; otherwise every later caller would
	// block forever on this attempt. The panic becomes a named failure.
	defer func() {
		if r := recover(); r != nil {
			a.s, a.err = nil, fmt.Errorf("%w: key parse panicked", ErrUnresolved)
		}
		h.mu.Lock()
		if a.err == nil {
			h.signer = a.s
		}
		h.inflight = nil
		h.mu.Unlock()
		close(a.done)
		s, err = a.s, a.err
	}()

	a.s, a.err = loadSigner(h.resolve, h.ref)
	return a.s, a.err
}

// loadSigner resolves and parses both halves and checks they match.
func loadSigner(resolve Resolver, ref string) (ssh.Signer, error) {
	if strings.TrimSpace(ref) == "" {
		return nil, fmt.Errorf("%w: git.agent_signing_key is not set", ErrUnresolved)
	}
	if resolve == nil {
		return nil, fmt.Errorf("%w: no secret resolver configured", ErrUnresolved)
	}
	privRef, pubRef := PrivateKeyRef(ref), PublicKeyRef(ref)
	priv, err := resolve(privRef)
	if err != nil {
		return nil, fmt.Errorf("%w: private key resolution: %w", ErrUnresolved, err)
	}
	if strings.TrimSpace(priv) == "" {
		return nil, fmt.Errorf("%w: private key field was empty", ErrUnresolved)
	}
	// Parse errors are reported by kind only: the x/crypto messages never
	// echo the input, but the cause here is fixed text to be certain.
	signer, err := ssh.ParsePrivateKey([]byte(priv))
	if err != nil {
		if pme := new(ssh.PassphraseMissingError); errors.As(err, &pme) {
			return nil, fmt.Errorf("%w: private key is passphrase-protected", ErrUnresolved)
		}
		return nil, fmt.Errorf("%w: private key is malformed", ErrUnresolved)
	}
	pub, err := resolve(pubRef)
	if err != nil {
		return nil, fmt.Errorf("%w: public key resolution: %w", ErrUnresolved, err)
	}
	if strings.TrimSpace(pub) == "" {
		return nil, fmt.Errorf("%w: public key field was empty", ErrUnresolved)
	}
	want, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pub))
	if err != nil {
		return nil, fmt.Errorf("%w: public key is malformed", ErrUnresolved)
	}
	if !bytes.Equal(signer.PublicKey().Marshal(), want.Marshal()) {
		return nil, ErrMismatch
	}
	return signer, nil
}

// Status is the agent signing key's state for `argus doctor`.
type Status struct {
	State string // "OFF" | "OK" | "BROKEN"
	Cause string
}

// Check reports the key's state: OFF when policy is not "agent-key" (no
// resolve happens), OK when both halves resolve and match, else BROKEN with
// the named cause.
func Check(policy, ref string, resolve Resolver) Status {
	if policy != policyAgentKey {
		return Status{State: "OFF"}
	}
	if _, err := loadSigner(resolve, ref); err != nil {
		return Status{State: "BROKEN", Cause: err.Error()}
	}
	return Status{State: "OK"}
}
