// Package itermapi is a minimal Go client for iTerm2's local API: just
// enough to list sessions, open a tab with custom profile properties, read
// and write session variables, read profile properties, close sessions and
// activate a session.
//
// It speaks iTerm2's protobuf-over-websocket protocol on the private Unix
// socket with hand-written wire encoding (no generated code, no new
// dependencies). Field numbers are pinned from iTerm2's api.proto.
//
// Errors never contain the API cookie or key, and never echo request
// contents such as a launch URL.
package itermapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"

	"github.com/coder/websocket"
)

// Error classes. Context errors (context.DeadlineExceeded, context.Canceled)
// are returned wrapped as-is so callers can tell a timeout apart.
var (
	// ErrUnavailable: the API socket is missing or refuses the connection
	// (iTerm2 not running, or its Python API disabled).
	ErrUnavailable = errors.New("iterm2 api unavailable")
	// ErrAuth: no cookie could be obtained, or iTerm2 rejected it.
	ErrAuth = errors.New("iterm2 api auth failed")
	// ErrRPC: a request failed after connecting (non-OK status, server
	// error, malformed or unexpected response, transport failure).
	ErrRPC = errors.New("iterm2 api request failed")
)

// Window is one iTerm2 window with its tabs in iTerm2's order.
type Window struct {
	ID   string
	Tabs []Tab
}

// Tab is one tab with every session in it: its split tree depth-first,
// then any sessions minimized by a maximized pane.
type Tab struct {
	ID         string
	SessionIDs []string
}

// Client is the narrow iTerm2 API surface Argus uses. Every call honors its
// context's deadline and cancellation.
type Client interface {
	ListSessions(ctx context.Context) ([]Window, error)
	// CreateTab opens a tab in windowID at tabIndex. props are profile
	// customizations; each value is JSON-encoded (keys sorted).
	CreateTab(ctx context.Context, windowID string, tabIndex int, props map[string]any) (sessionID string, err error)
	// GetVariable returns the decoded JSON string value, "" if unset or
	// null. A non-string JSON value is returned as raw JSON text.
	GetVariable(ctx context.Context, sessionID, name string) (string, error)
	// SetVariable stores value as a JSON string.
	SetVariable(ctx context.Context, sessionID, name, value string) error
	// GetProfileProperty reads properties of the session's effective
	// profile. Values are returned as raw JSON text exactly as iTerm2 sends
	// them (a string property arrives quoted, e.g. `"Browser"`), keyed by
	// property name; a key iTerm2 does not report is absent from the map.
	GetProfileProperty(ctx context.Context, sessionID string, keys ...string) (map[string]string, error)
	CloseSessions(ctx context.Context, force bool, sessionIDs ...string) error
	// Activate selects the session and its tab and orders its window front.
	Activate(ctx context.Context, sessionID string) error
	Close() error
}

const (
	wsURL         = "ws://localhost/"
	subprotocol   = "api.iterm2.com"
	advisoryName  = "Argus"
	libraryHeader = "go argus"
	readLimit     = 16 << 20 // ListSessions can exceed the 32 KiB default
	maxErrText    = 200
)

// Dial requests a fresh cookie and key (iTerm2 consumes a cookie on use, so
// none is ever cached) and connects to iTerm2's API socket. ctx bounds both
// steps and the handshake only: the returned connection outlives it. A
// missing socket fails with ErrUnavailable before any osascript call.
func Dial(ctx context.Context) (Client, error) {
	path, err := socketPathFunc()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("itermapi: %w: no api socket", ErrUnavailable)
	}
	cookie, key, err := credentials(ctx)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("Origin", wsURL)
	header.Set("X-Iterm2-Cookie", cookie)
	header.Set("X-Iterm2-Key", key)
	header.Set("X-Iterm2-Advisory-Name", advisoryName)
	header.Set("X-Iterm2-Library-Version", libraryHeader)
	header.Set("X-Iterm2-Disable-Auth-Ui", "true")
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
		DisableKeepAlives: true,
	}
	ws, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient:   &http.Client{Transport: transport},
		HTTPHeader:   header,
		Subprotocols: []string{subprotocol},
	})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			return nil, fmt.Errorf("itermapi: %w: handshake rejected (HTTP %d)", ErrAuth, resp.StatusCode)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("itermapi: dial: %w", ctxErr)
		}
		if resp != nil {
			return nil, fmt.Errorf("itermapi: %w: handshake failed (HTTP %d)", ErrUnavailable, resp.StatusCode)
		}
		return nil, fmt.Errorf("itermapi: %w: %w", ErrUnavailable, err)
	}
	ws.SetReadLimit(readLimit)
	return &client{ws: ws}, nil
}

type client struct {
	mu     sync.Mutex // one request in flight at a time
	ws     *websocket.Conn
	nextID uint64
	closed bool
}

// call sends one request built for a fresh id and waits for the response
// with that id, skipping unrelated messages (other ids, notifications).
func (c *client) call(ctx context.Context, op string, want uint64, build func(id uint64) ([]byte, error)) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, fmt.Errorf("itermapi: %w: %s: client closed", ErrRPC, op)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("itermapi: %s: %w", op, err)
	}
	c.nextID++
	id := c.nextID
	req, err := build(id)
	if err != nil {
		return nil, err
	}
	if err := c.ws.Write(ctx, websocket.MessageBinary, req); err != nil {
		return nil, c.transportErr(ctx, op, "write", err)
	}
	for {
		typ, data, err := c.ws.Read(ctx)
		if err != nil {
			return nil, c.transportErr(ctx, op, "read", err)
		}
		if typ != websocket.MessageBinary {
			continue
		}
		msg, err := decodeServerMessage(data)
		if err != nil {
			return nil, fmt.Errorf("itermapi: %s: %w", op, err)
		}
		if msg.id != id {
			continue
		}
		if msg.errText != "" {
			text := msg.errText
			if len(text) > maxErrText {
				text = text[:maxErrText] + "..."
			}
			return nil, fmt.Errorf("itermapi: %w: %s: server error: %s", ErrRPC, op, text)
		}
		if msg.kind != want {
			return nil, fmt.Errorf("itermapi: %w: %s: unexpected response field %d", ErrRPC, op, msg.kind)
		}
		return msg.body, nil
	}
}

// transportErr classifies a websocket failure. The library closes the
// connection when ctx ends mid-read, so the client is unusable afterwards.
func (c *client) transportErr(ctx context.Context, op, stage string, err error) error {
	c.closed = true
	_ = c.ws.CloseNow()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("itermapi: %s: %w", op, ctxErr)
	}
	return fmt.Errorf("itermapi: %w: %s: %s: %w", ErrRPC, op, stage, err)
}

func (c *client) ListSessions(ctx context.Context) ([]Window, error) {
	body, err := c.call(ctx, "list sessions", fieldListSessions, func(id uint64) ([]byte, error) {
		return encodeListSessions(id), nil
	})
	if err != nil {
		return nil, err
	}
	return decodeListSessions(body)
}

func (c *client) CreateTab(ctx context.Context, windowID string, tabIndex int, props map[string]any) (string, error) {
	body, err := c.call(ctx, "create tab", fieldCreateTab, func(id uint64) ([]byte, error) {
		return encodeCreateTab(id, windowID, tabIndex, props)
	})
	if err != nil {
		return "", err
	}
	return decodeCreateTab(body)
}

func (c *client) GetVariable(ctx context.Context, sessionID, name string) (string, error) {
	body, err := c.call(ctx, "get variable", fieldVariable, func(id uint64) ([]byte, error) {
		return encodeGetVariable(id, sessionID, name), nil
	})
	if err != nil {
		return "", err
	}
	values, err := decodeVariable(body)
	if err != nil || len(values) == 0 || values[0] == "null" {
		return "", err
	}
	var s string
	if json.Unmarshal([]byte(values[0]), &s) != nil {
		return values[0], nil
	}
	return s, nil
}

func (c *client) SetVariable(ctx context.Context, sessionID, name, value string) error {
	body, err := c.call(ctx, "set variable", fieldVariable, func(id uint64) ([]byte, error) {
		return encodeSetVariable(id, sessionID, name, value), nil
	})
	if err != nil {
		return err
	}
	_, err = decodeVariable(body)
	return err
}

func (c *client) GetProfileProperty(ctx context.Context, sessionID string, keys ...string) (map[string]string, error) {
	body, err := c.call(ctx, "get profile property", fieldGetProfileProperty, func(id uint64) ([]byte, error) {
		return encodeGetProfileProperty(id, sessionID, keys), nil
	})
	if err != nil {
		return nil, err
	}
	return decodeGetProfileProperty(body)
}

func (c *client) CloseSessions(ctx context.Context, force bool, sessionIDs ...string) error {
	body, err := c.call(ctx, "close", fieldClose, func(id uint64) ([]byte, error) {
		return encodeClose(id, force, sessionIDs), nil
	})
	if err != nil {
		return err
	}
	return decodeClose(body)
}

func (c *client) Activate(ctx context.Context, sessionID string) error {
	body, err := c.call(ctx, "activate", fieldActivate, func(id uint64) ([]byte, error) {
		return encodeActivate(id, sessionID), nil
	})
	if err != nil {
		return err
	}
	return decodeActivate(body)
}

// Close drops the connection immediately (no close handshake, which could
// stall a caller's short budget). It is safe to call more than once.
func (c *client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	_ = c.ws.CloseNow()
	return nil
}
