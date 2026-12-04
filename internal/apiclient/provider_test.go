package apiclient

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// fakeServer is a tiny stub for Provider/Session tests. It exposes the
// minimum routes the SessionProvider exercises without pulling the whole
// internal/api package in.
type fakeServer struct {
	mu      sync.Mutex
	tasks   map[string]TaskJSON
	running []string
	idle    []string
	srv     *httptest.Server
	mux     *http.ServeMux
	t       *testing.T

	// streamLines is the canned set of SSE events streamOnce should emit.
	streamLines []string
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f := &fakeServer{
		tasks: make(map[string]TaskJSON),
		mux:   mux,
		srv:   srv,
		t:     t,
	}
	f.routes()
	return f
}

func (f *fakeServer) addTask(id string, t TaskJSON) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tasks[id] = t
}

func (f *fakeServer) markRunning(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running = append(f.running, id)
}

func (f *fakeServer) markIdle(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.idle = append(f.idle, id)
}

func (f *fakeServer) client() *Client {
	return New(f.srv.URL, "tok", WithHTTPClient(f.srv.Client()))
}

func (f *fakeServer) routes() {
	f.mux.HandleFunc("/api/sessions/state", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		// Avoid nil running list — caller of GetSessionState relies on a slice.
		running := f.running
		if running == nil {
			running = []string{}
		}
		idle := f.idle
		if idle == nil {
			idle = []string{}
		}
		_, _ = w.Write([]byte(`{"running":` + jsonStringArr(running) + `,"idle":` + jsonStringArr(idle) + `}`))
	})
	f.mux.HandleFunc("/api/tasks/", func(w http.ResponseWriter, r *http.Request) {
		// /api/tasks/{id}, /resume, /stop, /input, /resize, /size, /stream
		path := r.URL.Path
		// Strip the prefix.
		rest := path[len("/api/tasks/"):]
		// Split by first slash to get id and action.
		id := rest
		action := ""
		for i := 0; i < len(rest); i++ {
			if rest[i] == '/' {
				id = rest[:i]
				action = rest[i+1:]
				break
			}
		}
		switch action {
		case "":
			// GET single task
			f.mu.Lock()
			t, ok := f.tasks[id]
			f.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + t.ID + `","name":"` + t.Name + `","status":"` + t.Status + `","project":"` + t.Project + `","created_at":"` + t.CreatedAt + `","worktree_path":"` + t.WorktreePath + `"}`))
		case "resume":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"resumed","pid":4242}`))
		case "stop":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"stopped"}`))
		case "input":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case "size":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"cols":120,"rows":40}`))
		case "resize":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"cols":120,"rows":40,"rerendered":false}`))
		case "stream":
			f.handleStream(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func (f *fakeServer) handleStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no flush", http.StatusInternalServerError)
		return
	}
	f.mu.Lock()
	lines := append([]string(nil), f.streamLines...)
	f.mu.Unlock()
	for _, l := range lines {
		_, _ = w.Write([]byte(l))
		flusher.Flush()
	}
	// Don't auto-close; tests rely on context cancel for clean shutdown.
	<-r.Context().Done()
}

func jsonStringArr(s []string) string {
	out := "["
	for i, v := range s {
		if i > 0 {
			out += ","
		}
		out += `"` + v + `"`
	}
	out += "]"
	return out
}

func TestProvider_RunningAndIdle(t *testing.T) {
	fs := newFakeServer(t)
	fs.markRunning("alpha")
	fs.markRunning("beta")
	fs.markIdle("alpha")

	p := NewProvider(fs.client())
	running, idle := p.RunningAndIdle()
	testutil.DeepEqual(t, running, []string{"alpha", "beta"})
	testutil.DeepEqual(t, idle, []string{"alpha"})
	testutil.True(t, p.HasSession("alpha"))
	testutil.False(t, p.HasSession("missing"))
}

// RunningAndIdle must distinguish a successful empty read (non-nil) from a
// failed one (nil): App.updateDisconnected treats nil as "unknown".
func TestProvider_RunningAndIdle_NilOnlyOnError(t *testing.T) {
	fs := newFakeServer(t) // no sessions running
	running, _ := NewProvider(fs.client()).RunningAndIdle()
	testutil.True(t, running != nil)
	testutil.Equal(t, len(running), 0)

	f := newFixture(t)
	f.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"boom"}`, http.StatusInternalServerError)
	})
	running, _ = NewProvider(f.c).RunningAndIdle()
	testutil.True(t, running == nil)
}

func TestProvider_WorkDir(t *testing.T) {
	fs := newFakeServer(t)
	fs.addTask("t1", TaskJSON{ID: "t1", Name: "t1", Status: "in_progress", Project: "p", CreatedAt: "2026-05-22T00:00:00Z", WorktreePath: "/tmp/wt"})

	p := NewProvider(fs.client())
	testutil.Equal(t, p.WorkDir("t1"), "/tmp/wt")
}

func TestProvider_Stop(t *testing.T) {
	fs := newFakeServer(t)
	p := NewProvider(fs.client())
	testutil.NoError(t, p.Stop("t1"))
}

func TestProvider_ErrorPaths(t *testing.T) {
	// Every route 500s, so each accessor must fall back to its zero value via
	// the (previously uncovered) error branch rather than panicking.
	// newFixture is defined in client_test.go — both files are package apiclient.
	f := newFixture(t)
	f.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"boom"}`, http.StatusInternalServerError)
	})
	p := NewProvider(f.c)

	testutil.Equal(t, len(p.Running()), 0)
	testutil.Equal(t, len(p.Idle()), 0)
	running, idle := p.RunningAndIdle()
	testutil.Equal(t, len(running), 0)
	testutil.Equal(t, len(idle), 0)
	testutil.False(t, p.HasSession("x"))
	testutil.Equal(t, p.WorkDir("x"), "")
	testutil.False(t, p.HasPendingRestart("x"))
}

func TestSession_WriteInput_UpdatesLastInput(t *testing.T) {
	fs := newFakeServer(t)
	p := NewProvider(fs.client())
	s := p.getOrCreateSession("t1")
	defer s.close()

	before := time.Now()
	_, err := s.WriteInput([]byte("hello"), agentview.OriginUser)
	testutil.NoError(t, err)
	got := s.LastInput()
	if got.Before(before) {
		t.Fatalf("LastInput should be >= before: got %v want >= %v", got, before)
	}
}

func TestSession_Resize_UpdatesCachedSize(t *testing.T) {
	fs := newFakeServer(t)
	p := NewProvider(fs.client())
	s := p.getOrCreateSession("t1")
	defer s.close()

	testutil.NoError(t, s.Resize(40, 120))
	cols, rows := s.PTYSize()
	testutil.Equal(t, cols, 120)
	testutil.Equal(t, rows, 40)
}

func TestSession_ResizeForRerenderUsesServerDecision(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		testutil.Equal(t, r.Method, http.MethodPost)
		testutil.Equal(t, r.URL.Path, "/api/tasks/t1/resize")
		var req struct {
			Rows          int  `json:"rows"`
			Cols          int  `json:"cols"`
			ScrolledUp    bool `json:"scrolled_up"`
			ComposerDirty bool `json:"composer_dirty"`
			ExpectedPID   int  `json:"expected_pid"`
			CommittedCols int  `json:"committed_cols"`
			RerenderNow   bool `json:"rerender_now"`
			RerenderForce bool `json:"rerender_force"`
		}
		testutil.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		testutil.Equal(t, req.Rows, 40)
		testutil.Equal(t, req.Cols, 120)
		testutil.True(t, req.ScrolledUp)
		testutil.True(t, req.ComposerDirty)
		testutil.Equal(t, req.ExpectedPID, 123)
		testutil.Equal(t, req.CommittedCols, 160)
		testutil.True(t, req.RerenderNow)
		testutil.True(t, req.RerenderForce)
		testutil.NoError(t, json.NewEncoder(w).Encode(map[string]any{"rows": 40, "cols": 120, "rerendered": true}))
	}))
	defer srv.Close()
	p := NewProvider(New(srv.URL, "tok", WithHTTPClient(srv.Client())))
	defer p.Close()
	s := newSession("t1", p)
	resp, err := s.ResizeForRerender(40, 120, RerenderResizeOptions{
		ExpectedPID: 123, CommittedCols: 160, RerenderNow: true, RerenderForce: true, ScrolledUp: true, ComposerDirty: true,
	})
	testutil.NoError(t, err)
	testutil.True(t, resp.Rerendered)
}

func TestProvider_SwitchClaudeSessionUsesServerOperation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		testutil.Equal(t, r.Method, http.MethodPost)
		testutil.Equal(t, r.URL.Path, "/api/tasks/t1/claude-session")
		var req map[string]string
		testutil.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		testutil.Equal(t, req["session_id"], "chosen")
		testutil.NoError(t, json.NewEncoder(w).Encode(map[string]string{"status": "switched"}))
	}))
	defer srv.Close()
	p := NewProvider(New(srv.URL, "tok", WithHTTPClient(srv.Client())))
	defer p.Close()
	testutil.NoError(t, p.SwitchClaudeSession("t1", "chosen"))
}

func TestSession_StreamKeepsHistoryBoundToItsPID(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pid := "123"
		switch calls.Add(1) {
		case 2:
			testutil.Equal(t, r.URL.Query().Get("expected_pid"), "123")
			testutil.Equal(t, r.URL.Query().Get("since"), "3")
			pid = "456"
		case 3:
			w.WriteHeader(http.StatusConflict)
			return
		}
		w.Header().Set("X-Argus-Session-Pid", pid)
		w.Header().Set("X-Argus-Session-Initial-Cols", "84")
		w.Header().Set("X-Argus-Session-Initial-Rows", "25")
		_, _ = w.Write([]byte("data: b2xk\n\n"))
	}))
	defer srv.Close()
	p := NewProvider(New(srv.URL, "tok", WithHTTPClient(srv.Client())))
	defer p.Close()
	s := newSession("t1", p)
	defer s.close()
	ended, err := s.streamOnce()
	testutil.ErrorIs(t, err, io.EOF)
	testutil.False(t, ended)
	testutil.Equal(t, s.PID(), 123)
	cols, rows := s.InitialPTYSize()
	testutil.Equal(t, cols, 84)
	testutil.Equal(t, rows, 25)
	testutil.Equal(t, string(s.RecentOutput()), "old")

	ended, err = s.streamOnce()
	testutil.ErrorIs(t, err, errStreamProcessChanged)
	testutil.False(t, ended)
	testutil.Equal(t, s.PID(), 123)
	testutil.Equal(t, string(s.RecentOutput()), "old")

	ended, err = s.streamOnce()
	testutil.ErrorIs(t, err, errStreamProcessChanged)
	testutil.False(t, ended)
	testutil.Equal(t, string(s.RecentOutput()), "old")
}

func TestSession_RebindsManagedReplacementWithoutExitCallback(t *testing.T) {
	opened := make(chan struct{}, 1)
	var streams, snapshots atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tasks/t1/output":
			if snapshots.Add(1) == 1 {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.Header().Set("X-Argus-Session-Pid", "456")
			_, _ = io.WriteString(w, "w")
		case "/api/tasks/t1":
			_, _ = io.WriteString(w, `{"id":"t1","status":"in_review","live":false}`)
		case "/api/tasks/t1/stream":
			if streams.Add(1) == 1 {
				w.Header().Set("X-Argus-Session-Pid", "123")
				_, _ = io.WriteString(w, "data: b2xk\n\nevent: exit\ndata: {\"rerendering\":true}\n\n")
				return
			}
			testutil.Equal(t, r.URL.Query().Get("since"), "")
			testutil.Equal(t, r.URL.Query().Get("expected_pid"), "456")
			w.Header().Set("X-Argus-Session-Pid", "456")
			_, _ = io.WriteString(w, "data: bmV3\n\n")
			w.(http.Flusher).Flush()
			opened <- struct{}{}
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := NewProvider(New(srv.URL, "tok", WithHTTPClient(srv.Client())))
	defer p.Close()
	var exits atomic.Int64
	p.OnSessionExit(func(string, SessionExitInfo) { exits.Add(1) })
	old := p.getOrCreateSession("t1")

	select {
	case <-opened:
	case <-time.After(3 * time.Second):
		t.Fatal("replacement stream did not open")
	}
	select {
	case <-old.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("retired pane source did not close")
	}
	next := p.Get("t1")
	testutil.NotNil(t, next)
	testutil.Equal(t, next.PID(), 456)
	testutil.Equal(t, string(old.RecentOutput()), "old")
	testutil.Equal(t, exits.Load(), int64(0))
	testutil.Equal(t, snapshots.Load(), int64(2))
}

func TestSession_RingBufferReceivesStream(t *testing.T) {
	fs := newFakeServer(t)
	payload := base64.StdEncoding.EncodeToString([]byte("hi there"))
	fs.streamLines = []string{"data: " + payload + "\n\n"}

	p := NewProvider(fs.client())
	defer p.Close()
	s := p.getOrCreateSession("t1")
	defer s.close()

	// Allow the stream goroutine to consume the canned line.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s.TotalWritten() > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s.TotalWritten() == 0 {
		t.Fatal("ring buffer never received stream bytes")
	}
	got := string(s.RecentOutput())
	testutil.Contains(t, got, "hi there")
}

func TestSession_SatisfiesInterface(t *testing.T) {
	// Compile-time assertion already exists; this test ensures the unused-
	// import elimination doesn't quietly remove it.
	fs := newFakeServer(t)
	p := NewProvider(fs.client())
	s := p.getOrCreateSession("t1")
	defer s.close()
	_ = s.AddWriter
	_ = s.AddWriterFrom
	_ = s.AddWriterFromTolerant
	_ = s.RemoveWriter
}

// TestSession_CloseConcurrent pins BUG-009: the runStream goroutine and
// Provider.Close both tear a session down and both call close(), so the
// done-channel close must be guarded against a double close. The prior
// check-then-act select panicked ("close of closed channel") when two
// callers observed done still open. Hammering close() from many goroutines
// reproduces that window; with the sync.Once guard it stays panic- and
// race-clean and Done() ends up closed exactly once.
func TestSession_CloseConcurrent(t *testing.T) {
	fs := newFakeServer(t)
	p := NewProvider(fs.client())
	s := newSession("t1", p)

	const closers = 64
	var wg sync.WaitGroup
	wg.Add(closers)
	for i := 0; i < closers; i++ {
		go func() {
			defer wg.Done()
			s.close()
		}()
	}
	wg.Wait()

	select {
	case <-s.Done():
	default:
		t.Fatal("Done() should be closed after close()")
	}
}

func TestProvider_Start_Resume(t *testing.T) {
	fs := newFakeServer(t)
	fs.addTask("t1", TaskJSON{ID: "t1", Status: "in_progress"})
	p := NewProvider(fs.client())
	defer p.Close()

	h, err := p.Start(&model.Task{ID: "t1", SessionID: "sess"}, config.Config{}, 24, 80, true)
	testutil.NoError(t, err)
	testutil.True(t, h != nil)
}

// TestProvider_Clipboard exercises the clipboardAccessor methods that make
// ctrl+y copy work in --remote mode. The mock server mirrors the real API's
// contract: GET returns 204 (no body) when nothing is staged and 200 with
// {"text":...} when a payload exists; DELETE clears. A dedicated mux is used
// instead of the shared fakeServer because fakeServer's catch-all
// /api/tasks/ handler has no clipboard route and the 204-vs-200 presence
// semantics are specific to this test.
//
// Server-mutated state (present, cleared) is guarded by mu because the
// httptest handler runs on its own goroutine; without it the -race detector
// can flag handler writes against test-goroutine reads. The subtests are
// intentionally order-dependent: "clear" must run before "get absent after
// clear" (it flips present=false server-side). t.Run subtests run
// sequentially, so this holds — do not add t.Parallel().
func TestProvider_Clipboard(t *testing.T) {
	var mu sync.Mutex
	cleared := []string{}
	staged := "staged text"
	present := true
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tasks/t1/clipboard", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			if !present {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"text":"` + staged + `"}`))
		case http.MethodDelete:
			cleared = append(cleared, "t1")
			present = false
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	p := NewProvider(New(srv.URL, "tok", WithHTTPClient(srv.Client())))
	defer p.Close()

	t.Run("get present", func(t *testing.T) {
		text, ok := p.ClipboardGet("t1")
		testutil.Equal(t, text, "staged text")
		testutil.Equal(t, ok, true)
	})

	t.Run("clear", func(t *testing.T) {
		testutil.NoError(t, p.ClipboardClear("t1"))
		mu.Lock()
		defer mu.Unlock()
		testutil.DeepEqual(t, cleared, []string{"t1"})
	})

	t.Run("get absent after clear", func(t *testing.T) {
		text, ok := p.ClipboardGet("t1")
		testutil.Equal(t, text, "")
		testutil.Equal(t, ok, false)
	})

	t.Run("get error returns absent", func(t *testing.T) {
		// Unknown task → server 404 → request error → absent.
		text, ok := p.ClipboardGet("nope")
		testutil.Equal(t, text, "")
		testutil.Equal(t, ok, false)
	})
}
