package itermapi

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/argus-foundry/argus/internal/testutil"
)

// fakeITerm is an in-process stand-in for iTerm2's API server: a websocket
// endpoint behind an http.Server on a short Unix socket path.
type fakeITerm struct {
	path   string
	status int // non-zero: reject the handshake with this HTTP status

	mu      sync.Mutex
	handle  func(req []byte) [][]byte
	headers http.Header
	reqs    [][]byte
	dials   int
	cookies map[string]bool // every cookie presented; iTerm2 consumes each on use
}

// shortSocketPath returns a socket path well under macOS's 104-byte limit.
func shortSocketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "it")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "s")
}

// useSocketPath points the package at path for one test.
func useSocketPath(t *testing.T, path string) {
	t.Helper()
	prev := socketPathFunc
	socketPathFunc = func() (string, error) { return path, nil }
	t.Cleanup(func() { socketPathFunc = prev })
}

// newFakeITerm starts the fake server, points the package at it and stubs
// osascript to return a fresh cookie per call ("ck1", "ck2", ...) and key
// "ky". Like iTerm2, the server rejects a cookie it has already seen.
func newFakeITerm(t *testing.T, handle func(req []byte) [][]byte) *fakeITerm {
	t.Helper()
	f := &fakeITerm{path: shortSocketPath(t), handle: handle, cookies: map[string]bool{}}
	ln, err := net.Listen("unix", f.path)
	testutil.NoError(t, err)
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	useSocketPath(t, f.path)
	var mu sync.Mutex
	n := 0
	stubOsascript(t, func(context.Context, string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		return fmt.Appendf(nil, "ck%d ky\n", n), nil
	})
	return f
}

func (f *fakeITerm) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.headers = r.Header.Clone()
	f.dials++
	status := f.status
	cookie := r.Header.Get("X-Iterm2-Cookie")
	if f.cookies[cookie] {
		status = http.StatusUnauthorized // a consumed cookie never works twice
	}
	f.cookies[cookie] = true
	f.mu.Unlock()
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:       []string{"api.iterm2.com"},
		InsecureSkipVerify: true, // the test asserts the Origin header itself
	})
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()
	ctx := context.Background()
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		f.mu.Lock()
		f.reqs = append(f.reqs, data)
		handle := f.handle
		f.mu.Unlock()
		for _, resp := range handle(data) {
			if resp == nil {
				_ = c.Close(websocket.StatusGoingAway, "bye")
				return
			}
			if err := c.Write(ctx, websocket.MessageBinary, resp); err != nil {
				return
			}
		}
	}
}

func (f *fakeITerm) requests() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.reqs...)
}

// parseRequest extracts the id, request kind and request body.
func parseRequest(t *testing.T, b []byte) (id, kind uint64, body []byte) {
	t.Helper()
	err := parseFields(b, func(fl field) error {
		if fl.num == 1 && fl.wt == wireVarint {
			id = fl.varint
			return nil
		}
		if fl.wt == wireBytes {
			kind, body = fl.num, fl.bytes
		}
		return nil
	})
	testutil.NoError(t, err)
	return id, kind, body
}

func reply(id, kind uint64, body []byte) []byte {
	b := appendVarintField(nil, 1, id)
	return appendBytesField(b, kind, body)
}

// okBody is a response body carrying status=OK (field 1 = 0).
var okBody = []byte{0x08, 0x00}

const listBodyHex = "0a4b0a311201311a2c12160a140a014112040a0208011a0208502205617267757312121210080112050a030a014212050a030a01430a0c1201321a0712050a030a014412067074792d573120000a0812067074792d5732"

func dialFake(t *testing.T) Client {
	t.Helper()
	c, err := Dial(context.Background())
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestDial_HeadersAndSubprotocol(t *testing.T) {
	f := newFakeITerm(t, func(req []byte) [][]byte {
		id, kind, _ := parseRequest(t, req)
		return [][]byte{reply(id, kind, okBody)}
	})
	c := dialFake(t)
	testutil.NoError(t, c.Activate(context.Background(), "S1"))

	f.mu.Lock()
	h := f.headers
	f.mu.Unlock()
	testutil.Equal(t, h.Get("Origin"), "ws://localhost/")
	testutil.Equal(t, h.Get("X-Iterm2-Cookie"), "ck1")
	testutil.Equal(t, h.Get("X-Iterm2-Key"), "ky")
	testutil.Equal(t, h.Get("X-Iterm2-Advisory-Name"), "Argus")
	testutil.Equal(t, h.Get("X-Iterm2-Library-Version"), "go argus")
	testutil.Equal(t, h.Get("X-Iterm2-Disable-Auth-Ui"), "true")
	testutil.Equal(t, h.Get("Sec-Websocket-Protocol"), "api.iterm2.com")
}

func TestClient_AllMethodsEndToEnd(t *testing.T) {
	listBody, err := hex.DecodeString(listBodyHex)
	testutil.NoError(t, err)
	type seen struct {
		Kind uint64
		Body string
	}
	var mu sync.Mutex
	var got []seen
	newFakeITerm(t, func(req []byte) [][]byte {
		id, kind, body := parseRequest(t, req)
		mu.Lock()
		got = append(got, seen{kind, hex.EncodeToString(body)})
		mu.Unlock()
		switch kind {
		case fieldListSessions:
			return [][]byte{reply(id, kind, listBody)}
		case fieldCreateTab:
			return [][]byte{reply(id, kind, mustHex(t, "080012027731180522034e4557"))}
		case fieldVariable:
			if len(body) > 0 && hex.EncodeToString(body) == "0a0253311a0f757365722e6172677573426f617264" {
				return [][]byte{reply(id, kind, mustHex(t, "08001203223122"))}
			}
			return [][]byte{reply(id, kind, okBody)}
		case fieldClose:
			return [][]byte{reply(id, kind, mustHex(t, "08000800"))}
		case fieldGetProfileProperty:
			return [][]byte{reply(id, kind, mustHex(t, "08001a1b0a0e437573746f6d20436f6d6d616e6412092242726f7773657222"))}
		default:
			return [][]byte{reply(id, kind, okBody)}
		}
	})
	ctx := context.Background()
	c := dialFake(t)

	windows, err := c.ListSessions(ctx)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, windows, []Window{
		{ID: "pty-W1", Tabs: []Tab{{ID: "1", SessionIDs: []string{"A", "B", "C"}}, {ID: "2", SessionIDs: []string{"D"}}}},
		{ID: "pty-W2"},
	})

	sid, err := c.CreateTab(ctx, "w1", 3, map[string]any{"Custom Command": "Browser", "Initial URL": "http://127.0.0.1:7743/decide#ticket=abc"})
	testutil.NoError(t, err)
	testutil.Equal(t, sid, "NEW")

	testutil.NoError(t, c.SetVariable(ctx, "S1", "user.argusBoard", "1"))
	v, err := c.GetVariable(ctx, "S1", "user.argusBoard")
	testutil.NoError(t, err)
	testutil.Equal(t, v, "1")
	props, err := c.GetProfileProperty(ctx, "S1", "Custom Command")
	testutil.NoError(t, err)
	testutil.DeepEqual(t, props, map[string]string{"Custom Command": `"Browser"`})
	testutil.NoError(t, c.CloseSessions(ctx, true, "S1", "S2"))
	testutil.NoError(t, c.Activate(ctx, "S1"))

	mu.Lock()
	defer mu.Unlock()
	testutil.DeepEqual(t, got, []seen{
		{fieldListSessions, ""},
		{fieldCreateTab, "1202773118032a1b0a0e437573746f6d20436f6d6d616e6412092242726f77736572222a380a0b496e697469616c2055524c122922687474703a2f2f3132372e302e302e313a373734332f646563696465237469636b65743d61626322"},
		{fieldVariable, "0a02533112160a0f757365722e6172677573426f6172641203223122"},
		{fieldVariable, "0a0253311a0f757365722e6172677573426f617264"},
		{fieldGetProfileProperty, "0a025331120e437573746f6d20436f6d6d616e64"},
		{fieldClose, "12080a0253310a0253322001"},
		{fieldActivate, "1a025331200128013001"},
	})
}

func TestClient_RequestIDsIncreaseAndUnrelatedMessagesIgnored(t *testing.T) {
	f := newFakeITerm(t, func(req []byte) [][]byte {
		id, kind, _ := parseRequest(t, req)
		return [][]byte{
			reply(id+100, kind, []byte{0x08, 0x01}), // someone else's response, non-OK
			reply(0, 140, nil),                      // an unsolicited notification
			reply(id, kind, okBody),
		}
	})
	c := dialFake(t)
	ctx := context.Background()
	testutil.NoError(t, c.Activate(ctx, "S1"))
	testutil.NoError(t, c.Activate(ctx, "S2"))

	reqs := f.requests()
	testutil.Equal(t, len(reqs), 2)
	id1, _, _ := parseRequest(t, reqs[0])
	id2, _, _ := parseRequest(t, reqs[1])
	testutil.True(t, id1 > 0)
	testutil.Equal(t, id2, id1+1)
}

func TestClient_TextFramesIgnored(t *testing.T) {
	path := shortSocketPath(t)
	ln, err := net.Listen("unix", path)
	testutil.NoError(t, err)
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"api.iterm2.com"}, InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		_, data, err := c.Read(context.Background())
		if err != nil {
			return
		}
		id, kind, _ := parseRequest(t, data)
		_ = c.Write(context.Background(), websocket.MessageText, []byte("hello"))
		_ = c.Write(context.Background(), websocket.MessageBinary, reply(id, kind, okBody))
		_, _, _ = c.Read(context.Background())
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	useSocketPath(t, path)
	stubOsascript(t, func(context.Context, string) ([]byte, error) { return []byte("ck ky"), nil })

	c := dialFake(t)
	testutil.NoError(t, c.Activate(context.Background(), "S1"))
}

func TestClient_ServerErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		respond func(id, kind uint64) [][]byte
		want    string
	}{
		{"top-level error", func(id, _ uint64) [][]byte {
			return [][]byte{appendStringField(appendVarintField(nil, 1, id), 2, "Invalid request")}
		}, "Invalid request"},
		{"unexpected response kind", func(id, _ uint64) [][]byte {
			return [][]byte{reply(id, fieldClose, okBody)}
		}, "unexpected"},
		{"non-OK status", func(id, kind uint64) [][]byte {
			return [][]byte{reply(id, kind, []byte{0x08, 0x02})}
		}, "INVALID_OPTION"},
		{"malformed message", func(uint64, uint64) [][]byte {
			return [][]byte{{0x08}}
		}, "malformed"},
		{"connection closed", func(uint64, uint64) [][]byte {
			return [][]byte{nil}
		}, "read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newFakeITerm(t, func(req []byte) [][]byte {
				id, kind, _ := parseRequest(t, req)
				return tc.respond(id, kind)
			})
			c := dialFake(t)
			err := c.Activate(context.Background(), "S1")
			testutil.ErrorIs(t, err, ErrRPC)
			testutil.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestClient_TopLevelErrorIsTruncated(t *testing.T) {
	long := make([]byte, 1000)
	for i := range long {
		long[i] = 'x'
	}
	newFakeITerm(t, func(req []byte) [][]byte {
		id, _, _ := parseRequest(t, req)
		return [][]byte{appendStringField(appendVarintField(nil, 1, id), 2, string(long))}
	})
	c := dialFake(t)
	err := c.Activate(context.Background(), "S1")
	testutil.ErrorIs(t, err, ErrRPC)
	testutil.True(t, len(err.Error()) < 400)
}

func TestClient_PerMethodErrorsPropagate(t *testing.T) {
	newFakeITerm(t, func(req []byte) [][]byte {
		id, _, _ := parseRequest(t, req)
		return [][]byte{appendStringField(appendVarintField(nil, 1, id), 2, "nope")}
	})
	c := dialFake(t)
	ctx := context.Background()
	_, err := c.ListSessions(ctx)
	testutil.ErrorIs(t, err, ErrRPC)
	_, err = c.CreateTab(ctx, "w", 0, nil)
	testutil.ErrorIs(t, err, ErrRPC)
	_, err = c.GetVariable(ctx, "S", "user.x")
	testutil.ErrorIs(t, err, ErrRPC)
	testutil.ErrorIs(t, c.SetVariable(ctx, "S", "user.x", "v"), ErrRPC)
	testutil.ErrorIs(t, c.CloseSessions(ctx, false, "S"), ErrRPC)
	_, err = c.GetProfileProperty(ctx, "S", "Custom Command")
	testutil.ErrorIs(t, err, ErrRPC)
	testutil.ErrorIs(t, c.Activate(ctx, "S"), ErrRPC)
}

func TestClient_GetVariableValues(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []byte
		want string
	}{
		{"null", mustHex(t, "080012046e756c6c"), ""},
		{"no values", okBody, ""},
		{"string", mustHex(t, "08001203223122"), "1"},
		{"non-string json kept raw", appendStringField([]byte{0x08, 0x00}, 2, "42"), "42"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newFakeITerm(t, func(req []byte) [][]byte {
				id, kind, _ := parseRequest(t, req)
				return [][]byte{reply(id, kind, tc.body)}
			})
			c := dialFake(t)
			v, err := c.GetVariable(context.Background(), "S1", "user.argusBoard")
			testutil.NoError(t, err)
			testutil.Equal(t, v, tc.want)
		})
	}
}

func TestClient_CreateTabRejectsBadInputWithoutSending(t *testing.T) {
	f := newFakeITerm(t, func(req []byte) [][]byte { return nil })
	c := dialFake(t)
	_, err := c.CreateTab(context.Background(), "w", -1, nil)
	testutil.Error(t, err)
	testutil.Equal(t, len(f.requests()), 0)
}

func TestClient_ContextDeadline(t *testing.T) {
	newFakeITerm(t, func([]byte) [][]byte { return nil }) // never replies
	c := dialFake(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.ListSessions(ctx)
	testutil.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestClient_ContextAlreadyCanceled(t *testing.T) {
	f := newFakeITerm(t, func([]byte) [][]byte { return nil })
	c := dialFake(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	testutil.ErrorIs(t, c.Activate(ctx, "S1"), context.Canceled)
	testutil.Equal(t, len(f.requests()), 0)
}

func TestClient_CallAfterClose(t *testing.T) {
	newFakeITerm(t, func([]byte) [][]byte { return nil })
	c, err := Dial(context.Background())
	testutil.NoError(t, err)
	testutil.NoError(t, c.Close())
	testutil.NoError(t, c.Close())
	err = c.Activate(context.Background(), "S1")
	testutil.ErrorIs(t, err, ErrRPC)
}

func TestDial_ContextDeadlineDuringHandshake(t *testing.T) {
	path := shortSocketPath(t)
	ln, err := net.Listen("unix", path)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	var conns []net.Conn
	var mu sync.Mutex
	go func() {
		for {
			c, err := ln.Accept() // accept, then never answer the upgrade
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})
	useSocketPath(t, path)
	stubOsascript(t, func(context.Context, string) ([]byte, error) { return []byte("ck ky"), nil })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = Dial(ctx)
	testutil.ErrorIs(t, err, context.DeadlineExceeded)
}

// iTerm2 consumes an AppleScript-issued cookie on use, so every Dial must
// ask osascript for a fresh one. The fake rejects a reused cookie, so a
// cached cookie would fail the second Dial.
func TestDial_FreshCookieEveryDial(t *testing.T) {
	f := newFakeITerm(t, func([]byte) [][]byte { return nil })
	calls := 0
	stubOsascript(t, func(context.Context, string) ([]byte, error) {
		calls++
		return fmt.Appendf(nil, "fresh%d ky", calls), nil
	})
	for i := 1; i <= 3; i++ {
		c, err := Dial(context.Background())
		testutil.NoError(t, err)
		testutil.NoError(t, c.Close())
		testutil.Equal(t, calls, i)
		f.mu.Lock()
		testutil.Equal(t, f.headers.Get("X-Iterm2-Cookie"), fmt.Sprintf("fresh%d", i))
		f.mu.Unlock()
	}
}

// The fake behaves like iTerm2: a cookie works once.
func TestDial_ReusedCookieIsRejected(t *testing.T) {
	newFakeITerm(t, func([]byte) [][]byte { return nil })
	stubOsascript(t, func(context.Context, string) ([]byte, error) { return []byte("same ky"), nil })
	c, err := Dial(context.Background())
	testutil.NoError(t, err)
	testutil.NoError(t, c.Close())
	_, err = Dial(context.Background())
	testutil.ErrorIs(t, err, ErrAuth)
}

func TestDial_HandshakeRejectionIsAuth(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f := newFakeITerm(t, func([]byte) [][]byte { return nil })
			f.mu.Lock()
			f.status = status
			f.mu.Unlock()

			_, err := Dial(context.Background())
			testutil.ErrorIs(t, err, ErrAuth)
			testutil.False(t, errors.Is(err, ErrUnavailable))
			testutil.False(t, strings.Contains(err.Error(), "ck1"))

			f.mu.Lock()
			f.status = 0
			f.mu.Unlock()
			c, err := Dial(context.Background())
			testutil.NoError(t, err)
			testutil.NoError(t, c.Close())
		})
	}
}

// The dial context bounds the handshake only: once connected, the
// connection must outlive it, because decidelaunch dials under its launch
// budget and then sends CreateTab under a separate context.
func TestDial_ConnectionOutlivesDialContext(t *testing.T) {
	newFakeITerm(t, func(req []byte) [][]byte {
		id, kind, _ := parseRequest(t, req)
		return [][]byte{reply(id, kind, okBody)}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	c, err := Dial(ctx)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	testutil.NoError(t, c.Activate(ctx, "S1"))
	cancel()
	<-ctx.Done()
	time.Sleep(20 * time.Millisecond) // let any context watcher fire
	testutil.NoError(t, c.Activate(context.Background(), "S2"))
}

func TestDial_OtherHandshakeFailureIsUnavailable(t *testing.T) {
	f := newFakeITerm(t, func([]byte) [][]byte { return nil })
	f.mu.Lock()
	f.status = http.StatusNotAcceptable
	f.mu.Unlock()
	_, err := Dial(context.Background())
	testutil.ErrorIs(t, err, ErrUnavailable)
}

func TestDial_AuthFailure(t *testing.T) {
	f := newFakeITerm(t, func([]byte) [][]byte { return nil })
	stubOsascript(t, func(context.Context, string) ([]byte, error) { return nil, errors.New("exit status 1") })
	_, err := Dial(context.Background())
	testutil.ErrorIs(t, err, ErrAuth)
	f.mu.Lock()
	defer f.mu.Unlock()
	testutil.Equal(t, f.dials, 0)
}

func TestDial_SocketMissingSkipsAuth(t *testing.T) {
	useSocketPath(t, filepath.Join(shortSocketPath(t)+"x", "missing"))
	calls := 0
	stubOsascript(t, func(context.Context, string) ([]byte, error) {
		calls++
		return []byte("ck ky"), nil
	})
	_, err := Dial(context.Background())
	testutil.ErrorIs(t, err, ErrUnavailable)
	testutil.Equal(t, calls, 0)
}

func TestDial_SocketPathError(t *testing.T) {
	prev := socketPathFunc
	socketPathFunc = func() (string, error) { return "", ErrUnavailable }
	t.Cleanup(func() { socketPathFunc = prev })
	_, err := Dial(context.Background())
	testutil.ErrorIs(t, err, ErrUnavailable)
}

func TestDial_StaleSocketIsUnavailable(t *testing.T) {
	path := shortSocketPath(t)
	ln, err := net.Listen("unix", path)
	testutil.NoError(t, err)
	// Keep the socket file but stop listening, like a crashed iTerm2.
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	testutil.NoError(t, ln.Close())
	useSocketPath(t, path)
	stubOsascript(t, func(context.Context, string) ([]byte, error) { return []byte("ck ky"), nil })
	_, err = Dial(context.Background())
	testutil.ErrorIs(t, err, ErrUnavailable)
}
