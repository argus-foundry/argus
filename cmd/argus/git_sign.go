package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/gitsign"
)

// The agent signing helper (add-agent-signing-key D4). Under the agent-key
// policy, agent sessions set gpg.ssh.program to the argus executable. Git
// execs that program directly (no shell) with ssh-keygen's argv, so main.go
// dispatches `argus -Y ...` here before any other startup work.

// gitSignRetryStep is the pause between attempts while the daemon is
// unreachable (a bounce: socket gone, port lookup failing, connection
// refused).
const gitSignRetryStep = 500 * time.Millisecond

// gitSignBlocker is appended to every failure so the agent escalates instead
// of committing unsigned.
const gitSignBlocker = "report this to your coordinator as a blocker; do not retry unsigned"

// gitSignEnv is everything the helper reaches outside its own logic.
type gitSignEnv struct {
	// daemon returns the daemon's REST base URL and bearer token.
	daemon func() (baseURL, token string, err error)
	http   *http.Client
	// sshKeygen runs the real ssh-keygen with args and returns its exit code.
	sshKeygen func(args []string, stdout, stderr io.Writer) int
	// retryFor bounds the SUM of sleeps spent retrying connection and
	// discovery failures. Never measured with time.Now.
	retryFor time.Duration
	sleep    func(time.Duration)
	taskID   string
	// configError is the rejected config.toml load error the session was
	// launched with (gitsign.ConfigErrorEnv); when set, every -Y sign fails.
	configError    string
	publicKeyError string
	reportFailure  func(gitsign.FailureStep, gitsign.FailureReason)
}

type gitSignFailure struct {
	step gitsign.FailureStep
	err  error
}

func (f gitSignFailure) Error() string { return string(f.step) + ": " + f.err.Error() }
func (f gitSignFailure) Unwrap() error { return f.err }

func (f gitSignFailure) reason() gitsign.FailureReason {
	switch {
	case errors.Is(f.err, os.ErrNotExist):
		return gitsign.ReasonMissing
	case errors.Is(f.err, os.ErrPermission):
		return gitsign.ReasonPermission
	case f.step == gitsign.FailureTimeout || isGitSignTimeout(f.err):
		return gitsign.ReasonTimedOut
	case errors.Is(f.err, gitsign.ErrBadSignature):
		return gitsign.ReasonUnverified
	case f.step == gitsign.FailurePublicKey:
		return gitsign.ReasonNoKey
	case f.step == gitsign.FailureArgs || f.step == gitsign.FailureRequest || f.step == gitsign.FailureResponse:
		return gitsign.ReasonInvalid
	default:
		return gitsign.ReasonIO
	}
}

var errGitSignCredential = errors.New("cannot load daemon API master token")

// realGitSignEnv discovers the daemon like `argus artifact`: REST port over
// the Unix socket, master token from ~/.argus.
//
// Test override: when BOTH ARGUS_GIT_SIGN_URL and ARGUS_GIT_SIGN_TOKEN are
// set, they replace discovery (the end-to-end test points a real git commit
// at an in-test signing server this way). The override cannot leak the master
// token, since the token then comes from the same environment as the URL and
// the ~/.argus token file is never read; all it can change is where the
// caller's own commit payload is sent for signing, which the caller already
// holds.
func realGitSignEnv() gitSignEnv {
	return gitSignEnv{
		daemon: func() (string, string, error) {
			if u, tok := os.Getenv("ARGUS_GIT_SIGN_URL"), os.Getenv("ARGUS_GIT_SIGN_TOKEN"); u != "" && tok != "" {
				return u, tok, nil
			}
			port, err := discoverAPIPort()
			if err != nil {
				return "", "", err
			}
			token, err := discoverAPIToken()
			if err != nil {
				return "", "", fmt.Errorf("%w: %w", errGitSignCredential, err)
			}
			if token == "" {
				return "", "", fmt.Errorf("%w: token file is empty", errGitSignCredential)
			}
			return coordHookBaseURL(port), token, nil
		},
		// Must outlast the daemon's worst-case first key resolve: two `op
		// read`s (15s each) plus the Keychain bootstrap (5s).
		http: &http.Client{
			Timeout:       60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		sshKeygen: runSSHKeygen,
		retryFor:  30 * time.Second,
		sleep:     time.Sleep,
		taskID:    os.Getenv("ARGUS_TASK_ID"),
		// Set by BuildCmd when config.toml was rejected at launch
		// (fail-closed-signing-on-bad-config).
		configError:    os.Getenv(gitsign.ConfigErrorEnv),
		publicKeyError: os.Getenv(gitsign.PublicKeyErrorEnv),
		reportFailure:  reportGitSignFailure,
	}
}

func reportGitSignFailure(step gitsign.FailureStep, reason gitsign.FailureReason) {
	// Test overrides are self-contained and must never talk to the live daemon.
	if os.Getenv("ARGUS_GIT_SIGN_URL") != "" && os.Getenv("ARGUS_GIT_SIGN_TOKEN") != "" {
		return
	}
	token, err := discoverAPIToken()
	if err != nil || token == "" {
		return
	}
	client, err := coordHookDialDeadline(time.Now().Add(250 * time.Millisecond))
	if err != nil {
		return
	}
	defer client.Close() //nolint:errcheck // best-effort diagnostic
	req := daemon.GitSignFailureReq{Token: token, TaskID: os.Getenv("ARGUS_TASK_ID"), Step: step, Reason: reason}
	_ = client.Call("Daemon.ReportGitSignFailure", &req, &daemon.Empty{})
}

// runSSHKeygen execs the system ssh-keygen with args, passing stdio through,
// and returns its exit code unchanged.
func runSSHKeygen(args []string, stdout, stderr io.Writer) int {
	path, err := exec.LookPath("ssh-keygen")
	if err != nil {
		fprintf(stderr, "argus: ssh-keygen not found on PATH: %v\n", err)
		return 255
	}
	cmd := exec.Command(path, args...) //nolint:gosec // passthrough of git's own ssh-keygen argv
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		fprintf(stderr, "argus: run ssh-keygen: %v\n", err)
		return 255
	}
	return 0
}

// gitSignCommand implements `argus -Y <op> ...`. args starts at "-Y". Only
// `-Y sign` is handled here; every other operation (verify, find-principals,
// check-novalidate, ...) runs the real ssh-keygen with the same arguments.
func gitSignCommand(args []string, env gitSignEnv, stdout, stderr io.Writer) int {
	if len(args) < 2 || args[1] != "sign" {
		return env.sshKeygen(args, stdout, stderr)
	}
	if err := gitSign(args[2:], env); err != nil {
		fprintf(stderr, "argus: agent commit signing failed: %v — %s\n", err, gitSignBlocker)
		var failure gitSignFailure
		if env.reportFailure != nil && errors.As(err, &failure) {
			env.reportFailure(failure.step, failure.reason())
		}
		return 1
	}
	return 0
}

// gitSign parses `-Y sign` options, signs the data file through the daemon,
// and writes <file>.sig. No .sig is written on any failure.
func gitSign(args []string, env gitSignEnv) error {
	if env.configError != "" {
		// Checked before anything else: no key file, data file or daemon
		// call can make a signature legitimate while the policy is unknown.
		return fmt.Errorf("config.toml was rejected when this session launched (%s), so agent commit signing fails closed instead of using your personal key; run `argus doctor`, fix config.toml, then restart or recycle this session", env.configError)
	}
	var namespace, keyPath string
	var files []string
	// Consume args from the front so every value read is bounds-checked by
	// the len test right before it.
	for len(args) > 0 {
		a := args[0]
		args = args[1:]
		switch a {
		case "-n", "-f", "-O":
			if len(args) == 0 {
				return gitSignFailure{gitsign.FailureArgs, fmt.Errorf("%s requires a value", a)}
			}
			v := args[0]
			args = args[1:]
			switch a {
			case "-n":
				namespace = v
			case "-f":
				keyPath = v
			}
			// -O passes ssh-keygen signing options: accepted and ignored.
		case "-U":
			// "key is in an agent": irrelevant, the daemon holds the key.
		default:
			if strings.HasPrefix(a, "-") && a != "-" {
				return gitSignFailure{gitsign.FailureArgs, errors.New("unsupported ssh-keygen sign option")}
			}
			files = append(files, a)
		}
	}
	if len(files) != 1 {
		return gitSignFailure{gitsign.FailureArgs, fmt.Errorf("-Y sign takes exactly one data file, got %d", len(files))}
	}
	if keyPath == "" {
		return gitSignFailure{gitsign.FailureArgs, errors.New("no -f public key file")}
	}
	// The session's configured key: git writes user.signingkey's key:: value
	// to this file. Every signature is checked against it before use.
	pubBytes, err := os.ReadFile(keyPath)
	if err != nil {
		return gitSignFailure{gitsign.FailurePublicKey, fmt.Errorf("read public key file: %w", err)}
	}
	if len(bytes.TrimSpace(pubBytes)) == 0 {
		// BuildCmd still routes signing here when the public key failed to
		// resolve at launch (user.signingkey=key:: with nothing after it),
		// so git hands over an empty key file. No daemon call can fix that.
		cause := env.publicKeyError
		if cause == "" {
			cause = "no launch-time cause was recorded"
		}
		return gitSignFailure{gitsign.FailurePublicKey, fmt.Errorf("the agent signing public key did not resolve when this session launched (%s); run argus doctor, fix the key, then restart or recycle this session", cause)}
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey(pubBytes)
	if err != nil {
		return gitSignFailure{gitsign.FailurePublicKey, errors.New("the -f file is not an SSH public key")}
	}
	dataPath := files[0]
	data, err := os.ReadFile(dataPath)
	if err != nil {
		return gitSignFailure{gitsign.FailureRead, err}
	}
	sig, err := requestGitSignature(env, namespace, data)
	if err != nil {
		return err
	}
	if err := gitsign.Verify(pub, gitsign.Namespace, data, sig); err != nil {
		if errors.Is(err, gitsign.ErrSignatureKey) {
			return gitSignFailure{gitsign.FailureMismatch, fmt.Errorf("signature was not made by the session's configured key; for a rotation, use a new key reference or restart the signing owner (Session Supervisor by default), then restart or recycle this session: %w", err)}
		}
		return gitSignFailure{gitsign.FailureVerify, err}
	}
	if err := os.WriteFile(dataPath+".sig", sig, 0o644); err != nil { //nolint:gosec // a public signature, same mode as ssh-keygen
		return gitSignFailure{gitsign.FailureWrite, err}
	}
	return nil
}

// requestGitSignature POSTs to /api/git/sign, retrying discovery and
// connection failures until the slept total reaches env.retryFor. Any HTTP
// response is final. The budget counts sleeps only, so wall-clock time can
// exceed it by the bounded per-attempt costs (2s dial, discovery deadline,
// HTTP client timeout).
func requestGitSignature(env gitSignEnv, namespace string, data []byte) ([]byte, error) {
	body, err := json.Marshal(map[string]string{
		"namespace": namespace,
		"data":      base64.StdEncoding.EncodeToString(data),
		"task_id":   env.taskID,
	})
	if err != nil {
		return nil, gitSignFailure{gitsign.FailureRequest, fmt.Errorf("encode request: %w", err)}
	}
	var slept time.Duration
	for {
		sig, retryable, err := postGitSign(env, body)
		if err == nil {
			return sig, nil
		}
		if !retryable {
			return nil, err
		}
		if slept >= env.retryFor {
			return nil, fmt.Errorf("daemon unreachable for %s: %w", env.retryFor, err)
		}
		d := min(gitSignRetryStep, env.retryFor-slept)
		env.sleep(d)
		slept += d
	}
}

// postGitSign makes one attempt. retryable is true only when the daemon was
// never reached (discovery or connection failure).
func postGitSign(env gitSignEnv, body []byte) (sig []byte, retryable bool, err error) {
	baseURL, token, err := env.daemon()
	if err != nil {
		if errors.Is(err, errGitSignCredential) {
			return nil, false, gitSignFailure{gitsign.FailureAuthSetup, err}
		}
		// Waiting cannot fix a disabled REST API, and a daemon that took the
		// discovery call but never answered is wedged, not bouncing.
		retry := !errors.Is(err, errAPIDisabled) && !isGitSignTimeout(err)
		return nil, retry, gitSignFailure{gitsign.FailureDiscovery, fmt.Errorf("cannot reach the Argus daemon: %w", err)}
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(baseURL, "/")+"/api/git/sign", bytes.NewReader(body))
	if err != nil {
		return nil, false, gitSignFailure{gitsign.FailureRequest, errors.New("could not build REST request")}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := env.http.Do(req)
	if err != nil {
		// A timeout means the daemon took the request and never answered:
		// retrying could stack up minutes of waiting, so it is final.
		if isGitSignTimeout(err) {
			return nil, false, gitSignFailure{gitsign.FailureTimeout, errors.New("sign request timed out")}
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, true, gitSignFailure{gitsign.FailureConnection, err}
	}
	defer resp.Body.Close() //nolint:errcheck // read to completion below
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		if isGitSignTimeout(err) {
			return nil, false, gitSignFailure{gitsign.FailureTimeout, errors.New("reading the sign response timed out")}
		}
		return nil, false, gitSignFailure{gitsign.FailureResponse, fmt.Errorf("read response: %w", err)}
	}
	var out struct {
		Signature string `json:"signature"`
		Error     string `json:"error"`
	}
	decodeErr := json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			switch out.Error {
			case "missing or invalid Authorization header", "invalid token", "master token required", "local callers only":
				return nil, false, fmt.Errorf("REST auth (HTTP %d): %s", resp.StatusCode, out.Error)
			}
			return nil, false, fmt.Errorf("REST auth: daemon rejected signing authorization (HTTP %d)", resp.StatusCode)
		}
		if decodeErr == nil && out.Error != "" {
			return nil, false, fmt.Errorf("daemon refused (HTTP %d): %s", resp.StatusCode, out.Error)
		}
		return nil, false, fmt.Errorf("daemon answered HTTP %d", resp.StatusCode)
	}
	if decodeErr != nil {
		return nil, false, gitSignFailure{gitsign.FailureResponse, fmt.Errorf("decode response: %w", decodeErr)}
	}
	if out.Signature == "" {
		return nil, false, gitSignFailure{gitsign.FailureResponse, errors.New("daemon returned an empty signature")}
	}
	return []byte(out.Signature), false, nil
}

func isGitSignTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
