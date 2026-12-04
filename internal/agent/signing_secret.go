package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/argus-foundry/argus/internal/config"
)

const opServiceAccountVar = "OP_SERVICE_ACCOUNT_TOKEN"

var (
	signingSecretCommand = runSecretSubprocess
	signingBootstrapMu   sync.Mutex
)

// ResolveSigningSecret reads a signing key field without ever attempting
// interactive 1Password authentication or caching either key field.
func ResolveSigningSecret(sc config.SecretsConfig, source string) (string, error) {
	if !strings.HasPrefix(source, "op://") {
		return "", errors.New("key resolution requires an op:// reference")
	}
	token, err := signingBootstrap(sc.Op)
	if err != nil {
		return "", fmt.Errorf("1Password bootstrap: %w", err)
	}
	ambient := os.Environ()
	env := make([]string, 0, len(ambient))
	for _, entry := range ambient {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case opServiceAccountVar, "OP_BIOMETRIC_UNLOCK_ENABLED", "OP_CACHE", "OP_DEBUG",
			"OP_CONNECT_HOST", "OP_CONNECT_TOKEN", "OP_ACCOUNT", "OP_SESSION":
			continue
		}
		if !strings.HasPrefix(name, "OP_SESSION_") {
			env = append(env, entry)
		}
	}
	// An empty OP_CONNECT_HOST/OP_CONNECT_TOKEN still selects Connect in
	// 1Password CLI 2.34.0. Omit competing auth settings from the child.
	env = append(env,
		opServiceAccountVar+"="+token,
		"OP_BIOMETRIC_UNLOCK_ENABLED=false",
		"OP_CACHE=false",
		"OP_DEBUG=false",
	)
	value, err := signingSecretCommand(context.Background(), "op", []string{"read", source}, env, opCommandTimeout)
	if err != nil {
		return "", fmt.Errorf("op read (service account): %w", err)
	}
	if strings.TrimSpace(value) == "" {
		return "", errors.New("op read (service account): key field was empty")
	}
	return value, nil
}

func signingBootstrap(cfg config.OpConfig) (string, error) {
	if token := strings.TrimSpace(os.Getenv(opServiceAccountVar)); token != "" {
		return token, nil
	}
	if cfg.BootstrapSource == "" {
		return "", errors.New("OP_SERVICE_ACCOUNT_TOKEN is unset and no bootstrap source is configured")
	}
	if cfg.BootstrapTarget != opServiceAccountVar {
		return "", errors.New("bootstrap_target must be OP_SERVICE_ACCOUNT_TOKEN")
	}
	scheme, source := splitSecretScheme(cfg.BootstrapSource)
	switch scheme {
	case "env":
		if value, ok := envSchemeResolve(config.SecretsConfig{}, source); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value), nil
		}
		return "", errors.New("configured bootstrap environment variable is unset or blank")
	case "keychain":
		return signingKeychainBootstrap(cfg.BootstrapSource, source)
	default:
		return "", errors.New("bootstrap_source must use the environment or Keychain for signing")
	}
}

func signingKeychainBootstrap(ref, source string) (string, error) {
	// Public-only launch reads and cold sign requests share a successful
	// credential lookup, including credentials the registry already resolved.
	signingBootstrapMu.Lock()
	defer signingBootstrapMu.Unlock()
	secretMemoMu.Lock()
	token := strings.TrimSpace(secretMemo[ref])
	secretMemoMu.Unlock()
	if token != "" {
		return token, nil
	}
	token, err := signingSecretCommand(context.Background(), "security", keychainArgs(source), nil, keychainCommandTimeout)
	if err != nil {
		return "", fmt.Errorf("macOS Keychain lookup: %w", err)
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", errors.New("macOS Keychain lookup: credential was empty")
	}
	secretMemoMu.Lock()
	secretMemo[ref] = token
	secretMemoMu.Unlock()
	return token, nil
}
