// Package takkconn discovers the board endpoint and opens a Takk REST client.
package takkconn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/takk/client"
	"github.com/argus-foundry/takk/embed"
)

const (
	EndpointFileName = "endpoint.json"
	TokenFileName    = "argus.token"
)

// Endpoint is the embedded daemon's discovery document. It carries no credential.
type Endpoint struct {
	URL     string `json:"url"`
	HumanID string `json:"human_id,omitempty"`
}

func DataDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".argus", "takk")
}

// MigrationTarget is stable across embedded listener restarts and distinct
// from a rehearsal store or a configured external service.
func MigrationTarget(cfg config.BoardConfig, dir string) string {
	if cfg.URL != "" {
		return "url:" + strings.TrimRight(cfg.URL, "/")
	}
	if resolved, err := CanonicalPath(dir); err == nil {
		dir = resolved
	}
	return "dir:" + dir
}

// CanonicalPath resolves symlinks in existing ancestors of a missing path.
func CanonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	parent := filepath.Dir(abs)
	if err == nil || !errors.Is(err, os.ErrNotExist) || parent == abs {
		return resolved, err
	}
	parent, err = CanonicalPath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(abs)), nil
}

func LoadEndpoint(cfg config.BoardConfig) (Endpoint, error) {
	endpoint := Endpoint{URL: cfg.URL}
	if cfg.URL == "" {
		data, err := os.ReadFile(filepath.Join(DataDir(), EndpointFileName))
		if err != nil {
			return Endpoint{}, fmt.Errorf("read board endpoint: %w", err)
		}
		if err := json.Unmarshal(data, &endpoint); err != nil {
			return Endpoint{}, errors.New("invalid board endpoint file")
		}
		u, err := url.Parse(endpoint.URL)
		if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "" {
			return Endpoint{}, errors.New("embedded board endpoint must be a loopback listener URL")
		}
	}
	if _, err := client.New(endpoint.URL, "", boardHTTP); err != nil {
		return Endpoint{}, err
	}
	return endpoint, nil
}

func ReadToken(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read board credential: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", errors.New("board credential file must contain one token")
	}
	return token, nil
}

// Takk supports 30-second long polls. Block redirects so the administrator
// credential is only sent to the selected endpoint.
var boardHTTP = &http.Client{
	Timeout: 35 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func Open(cfg config.BoardConfig) (*client.Client, error) {
	conn, _, err := OpenWithEndpoint(cfg)
	return conn, err
}

func OpenWithEndpoint(cfg config.BoardConfig) (*client.Client, Endpoint, error) {
	endpoint, err := LoadEndpoint(cfg)
	if err != nil {
		return nil, Endpoint{}, err
	}
	tokenFile := filepath.Join(DataDir(), TokenFileName)
	if cfg.URL != "" {
		if cfg.TokenFile == "" {
			return nil, Endpoint{}, errors.New("external board endpoint requires [board] token_file")
		}
		tokenFile = config.ExpandHome(cfg.TokenFile)
	}
	token, err := ReadToken(tokenFile)
	if err != nil {
		return nil, Endpoint{}, err
	}
	conn, err := client.New(endpoint.URL, token, boardHTTP)
	return conn, endpoint, err
}

// OpenLocal connects to a listener in a specified data directory, including
// offline rehearsal directories.
func OpenLocal(dir string, endpoint Endpoint) (*client.Client, error) {
	token, err := ReadToken(filepath.Join(dir, TokenFileName))
	if err != nil {
		return nil, err
	}
	return client.New(endpoint.URL, token, boardHTTP)
}

// Health reads the advertised version without loading or sending a credential.
func Health(ctx context.Context, cfg config.BoardConfig) (string, error) {
	endpoint, err := LoadEndpoint(cfg)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint.URL, "/")+"/healthz", nil)
	if err != nil {
		return "", err
	}
	resp, err := boardHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return "", fmt.Errorf("board health returned HTTP %d", resp.StatusCode)
	}
	return resp.Header.Get(embed.VersionHeader), nil
}
