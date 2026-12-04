package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestSigningSecret_ServiceAccountOnly(t *testing.T) {
	for _, tc := range []struct {
		name, token, wantError string
		readErr                error
	}{
		{name: "exported token bypasses bootstrap", token: "exported"},
		{name: "missing token fails before OP", wantError: "bootstrap"},
		{name: "service account read failure is final", token: "exported", readErr: errors.New("exit status 1"), wantError: "op read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", tc.token)
			calls := 0
			old := signingSecretCommand
			t.Cleanup(func() { signingSecretCommand = old })
			signingSecretCommand = func(_ context.Context, name string, _ []string, env []string, _ time.Duration) (string, error) {
				calls++
				testutil.Equal(t, name, "op")
				for _, value := range []string{"OP_SERVICE_ACCOUNT_TOKEN=exported", "OP_BIOMETRIC_UNLOCK_ENABLED=false", "OP_CACHE=false"} {
					testutil.True(t, slices.Contains(env, value))
				}
				return "key field", tc.readErr
			}
			value, err := ResolveSigningSecret(config.SecretsConfig{}, "op://vault/item/public key")
			if tc.wantError == "" {
				testutil.NoError(t, err)
				testutil.Equal(t, value, "key field")
			} else {
				testutil.Contains(t, err.Error(), tc.wantError)
				testutil.Equal(t, value, "")
			}
			if tc.token == "" {
				testutil.Equal(t, calls, 0)
			} else {
				testutil.Equal(t, calls, 1)
			}
		})
	}
}

func TestSigningSecret_KeychainFailureAndRecovery(t *testing.T) {
	t.Setenv(opServiceAccountVar, "")
	ResetSecretMemoCache()
	t.Cleanup(ResetSecretMemoCache)
	old := signingSecretCommand
	t.Cleanup(func() { signingSecretCommand = old })
	denied := true
	var bootstrapCalls, opCalls int
	signingSecretCommand = func(_ context.Context, name string, _ []string, _ []string, _ time.Duration) (string, error) {
		switch name {
		case "security":
			bootstrapCalls++
			if denied {
				return "", errors.New("Keychain access was denied")
			}
			return "token", nil
		case "op":
			opCalls++
			return "field", nil
		default:
			return "", errors.New("unexpected subprocess")
		}
	}
	sc := config.SecretsConfig{Op: config.OpConfig{BootstrapSource: "keychain://item", BootstrapTarget: opServiceAccountVar}}
	_, err := ResolveSigningSecret(sc, "op://vault/item/private key")
	testutil.Contains(t, err.Error(), "1Password bootstrap: macOS Keychain lookup: Keychain access was denied")
	testutil.Equal(t, opCalls, 0)
	denied = false
	for _, source := range []string{"op://vault/item/private key", "op://vault/item/public key"} {
		value, err := ResolveSigningSecret(sc, source)
		testutil.NoError(t, err)
		testutil.Equal(t, value, "field")
	}
	testutil.Equal(t, bootstrapCalls, 2)
	testutil.Equal(t, opCalls, 2)
}

func TestRunSecretSubprocess_ReportsSafeCause(t *testing.T) {
	path := t.TempDir()
	t.Setenv("PATH", path)
	executable := filepath.Join(path, "op")
	for _, tc := range []struct {
		name, stderr, want string
	}{
		{"rejected credential", "invalid service account token", "service-account authentication was rejected"},
		{"empty Connect variables", `could not retrieve item: Get "/v1/vaults?filter=private": unsupported protocol scheme ""`, "1Password CLI selected Connect without a valid server URL"},
		{"unknown", "new CLI error", "1Password CLI exited with status 1 (unrecognized error detail suppressed)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := "#!/bin/sh\nprintf '%s\\n' 'test private material: " + tc.stderr + "' >&2\nexit 1\n"
			testutil.NoError(t, os.WriteFile(executable, []byte(script), 0o700))
			value, err := runSecretSubprocess(context.Background(), "op", nil, nil, time.Second)
			testutil.Equal(t, value, "")
			testutil.Equal(t, err.Error(), tc.want)
		})
	}
}

func TestSigningSecret_OmitsCompetingAuthentication(t *testing.T) {
	path := t.TempDir()
	t.Setenv("PATH", path)
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "test-service-account")
	t.Setenv("OP_CONNECT_HOST", "test-host")
	t.Setenv("OP_CONNECT_TOKEN", "test-connect")
	t.Setenv("OP_ACCOUNT", "test-account")
	t.Setenv("OP_SESSION", "test-session")
	t.Setenv("OP_SESSION_test", "legacy-session")
	t.Setenv("OP_BIOMETRIC_UNLOCK_ENABLED", "true")
	t.Setenv("OP_CACHE", "true")

	script := `#!/bin/sh
if [ "${OP_CONNECT_HOST+x}${OP_CONNECT_TOKEN+x}${OP_ACCOUNT+x}${OP_SESSION+x}${OP_SESSION_test+x}" != "" ]; then
  printf '%s\n' 'could not retrieve item fake-secret: Get "/v1/vaults?filter=fake-secret": unsupported protocol scheme ""' >&2
  exit 1
fi
[ "$OP_BIOMETRIC_UNLOCK_ENABLED" = false ] && [ "$OP_CACHE" = false ] && [ "$OP_SERVICE_ACCOUNT_TOKEN" = test-service-account ] || exit 2
printf '%s\n' 'public key fixture'
`
	testutil.NoError(t, os.WriteFile(filepath.Join(path, "op"), []byte(script), 0o700))
	value, err := ResolveSigningSecret(config.SecretsConfig{}, "op://vault/item/public key")
	testutil.NoError(t, err)
	testutil.Equal(t, value, "public key fixture")
}
