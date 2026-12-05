package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

type observedDecideNavigation struct {
	board.Store
	refreshes atomic.Int64
	snapshots atomic.Int64
	failing   atomic.Bool
	before    func(context.Context) error
}

func (s *observedDecideNavigation) ListHeraTaskBoardOwners() ([]db.HeraTaskBoardOwner, error) {
	s.snapshots.Add(1)
	return s.Store.ListHeraTaskBoardOwners()
}

func (s *observedDecideNavigation) RefreshDecideNavigation(ctx context.Context, _ []heramodel.BoardCoordinator) error {
	s.refreshes.Add(1)
	if s.before != nil {
		return s.before(ctx)
	}
	if s.failing.Load() {
		return errors.New("navigation publication failed")
	}
	return nil
}

func diskDecideNavigation(t testing.TB, endpoint string, count int) (*Server, *observedDecideNavigation, int64, int64) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "data.sql"))
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	var lastOrch, lastRole int64
	for n := range count {
		orch, err := database.CreateHeraOrchestrator(fmt.Sprintf("Team %03d", n), "")
		testutil.NoError(t, err)
		role, err := database.CreateHeraRole(db.CreateHeraRoleInput{
			OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator,
		})
		testutil.NoError(t, err)
		lastOrch, lastRole = orch.ID, role.ID
	}
	store := &observedDecideNavigation{Store: board.Unavailable(database, board.ErrBoardUnavailable)}
	s := &Server{db: database, board: store, stopCh: make(chan struct{})}
	testutil.NoError(t, s.SetTakkDecide(endpoint))
	t.Cleanup(func() { testutil.NoError(t, s.Shutdown(context.Background())) })
	return s, store, lastOrch, lastRole
}

func TestTakkDecideRefreshOutlivesCanceledCaller(t *testing.T) {
	s, store, _, _ := diskDecideNavigation(t, "http://127.0.0.1:1", 3)
	started, release := make(chan struct{}), make(chan struct{})
	store.before = func(ctx context.Context) error {
		close(started)
		select {
		case <-release:
			return ctx.Err()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- s.refreshTakkDecideNavigation(ctx) }()
	select {
	case <-started:
		cancel()
	case err := <-result:
		t.Fatalf("refresh returned before publication: %v", err)
	}
	testutil.ErrorIs(t, <-result, context.Canceled)
	close(release)
	testutil.NoError(t, s.refreshTakkDecideNavigation(t.Context()))
	testutil.Equal(t, store.refreshes.Load(), int64(1))
}

func TestTakkDecideNavigationSharesRefresh(t *testing.T) {
	s, store, _, role := diskDecideNavigation(t, "http://127.0.0.1:1", 3)
	testutil.NoError(t, s.refreshTakkDecideNavigation(t.Context()))
	testutil.Equal(t, store.refreshes.Load(), int64(1))

	// An ordinary database write invalidates the cheap fingerprint without
	// changing projected navigation or calling the board service.
	testutil.NoError(t, s.db.UpsertHeraRoleStatus(role, db.HeraStatusWorking))
	testutil.NoError(t, s.refreshTakkDecideNavigation(t.Context()))
	testutil.Equal(t, store.refreshes.Load(), int64(1))

	testutil.NoError(t, s.db.ArchiveHeraRole(role))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { testutil.NoError(t, s.refreshTakkDecideNavigation(t.Context())) })
	}
	wg.Wait()
	testutil.Equal(t, store.refreshes.Load(), int64(2))
}

func TestTakkDecideNavigationCoalescesChangingVersions(t *testing.T) {
	s, store, _, role := diskDecideNavigation(t, "http://127.0.0.1:1", 150)
	started, release := make(chan struct{}), make(chan struct{})
	var initial sync.Once
	store.before = func(ctx context.Context) error {
		initial.Do(func() {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
			}
		})
		return ctx.Err()
	}
	ctx := t.Context()
	results := make(chan error, 17)
	go func() { results <- s.refreshTakkDecideNavigation(ctx) }()
	select {
	case <-started:
	case err := <-results:
		t.Fatalf("refresh returned before the first publication: %v", err)
	}

	for n := range 16 {
		status := db.HeraStatusWorking
		if n%2 != 0 {
			status = db.HeraStatusIdle
		}
		testutil.NoError(t, s.db.UpsertHeraRoleStatus(role, status))
		go func() { results <- s.refreshTakkDecideNavigation(ctx) }()
	}
	testutil.NoError(t, s.db.ArchiveHeraRole(role))
	// This final reader has to observe the last archive, even if the
	// earlier waiters only saw unrelated role-status writes.
	last := make(chan error, 1)
	go func() { last <- s.refreshTakkDecideNavigation(ctx) }()
	close(release)
	for range 17 {
		testutil.NoError(t, <-results)
	}
	testutil.NoError(t, <-last)
	testutil.Equal(t, store.snapshots.Load(), int64(2))
	testutil.Equal(t, store.refreshes.Load(), int64(2))
}

type fixedDecideVersion struct{ atomic.Int64 }

func (v *fixedDecideVersion) Version(context.Context) (int64, error) { return v.Load(), nil }
func (*fixedDecideVersion) Close() error                             { return nil }

func TestTakkDecideWaiterReceivesReplacementRefresh(t *testing.T) {
	s, database := testServer(t)
	testutil.NoError(t, s.SetTakkDecide("http://127.0.0.1:1"))
	orch, err := database.CreateHeraOrchestrator("Team", "")
	testutil.NoError(t, err)
	role, err := database.CreateHeraRole(db.CreateHeraRoleInput{
		OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator,
	})
	testutil.NoError(t, err)
	versions := &fixedDecideVersion{}
	versions.Store(1)
	s.takkNavigation.observer = versions
	synctest.Test(t, func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		var first sync.Once
		store := &observedDecideNavigation{
			Store: board.Unavailable(database, board.ErrBoardUnavailable),
			before: func(context.Context) error {
				first.Do(func() {
					close(started)
					<-release
				})
				return nil
			},
		}
		s.SetBoardStore(store)
		older := make(chan error, 1)
		go func() { older <- s.refreshTakkDecideNavigation(t.Context()) }()
		<-started
		testutil.NoError(t, database.ArchiveHeraRole(role.ID))
		versions.Store(2)
		newer := make(chan error, 1)
		go func() { newer <- s.refreshTakkDecideNavigation(t.Context()) }()
		synctest.Wait()
		close(release)
		testutil.NoError(t, <-older)
		testutil.NoError(t, <-newer)
		testutil.Equal(t, s.takkNavigation.version.Load(), int64(2))
		testutil.Equal(t, store.snapshots.Load(), int64(2))
	})
}

type deadlineDecideMinter struct {
	board.Store
	budget time.Duration
}

func (s *deadlineDecideMinter) MintDecideTicket(ctx context.Context, _ []heramodel.BoardCoordinator, _, _ int64) (string, int64, error) {
	deadline, ok := ctx.Deadline()
	if ok {
		s.budget = time.Until(deadline)
	}
	return "test-ticket", 0, nil
}

func TestTakkDecisionLinkUsesProvisioningDeadline(t *testing.T) {
	s, database := testServer(t)
	store := &deadlineDecideMinter{Store: board.Unavailable(database, board.ErrBoardUnavailable)}
	s.SetBoardStore(store)
	testutil.NoError(t, s.SetTakkDecide("http://127.0.0.1:1"))
	orch, err := database.CreateHeraOrchestrator("Provisioning", "")
	testutil.NoError(t, err)
	_, err = database.CreateHeraRole(db.CreateHeraRoleInput{
		OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator,
	})
	testutil.NoError(t, err)
	w := httptest.NewRecorder()
	s.httpHandler().ServeHTTP(w, authedReq("POST", "/api/hera/board/decision-link", "{}"))
	testutil.Equal(t, w.Code, http.StatusOK)
	testutil.True(t, store.budget > takkDecideSyncTimeout && store.budget <= board.DecideMintTimeout)
}

func TestTakkDecideNavigationFailsClosed(t *testing.T) {
	var forwarded atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		forwarded.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	s, store, _, role := diskDecideNavigation(t, upstream.URL, 3)
	handler := s.takkDecideMiddleware(http.NotFoundHandler())
	call := func() *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/v1/boards", nil)
		req.AddCookie(&http.Cookie{Name: "board_review", Value: "test-session"})
		handler.ServeHTTP(w, req)
		return w
	}
	testutil.Equal(t, call().Code, http.StatusNoContent)
	store.failing.Store(true)
	testutil.NoError(t, s.db.ArchiveHeraRole(role))
	w := call()
	testutil.Equal(t, w.Code, http.StatusServiceUnavailable)
	testutil.Equal(t, codeOf(t, w), "board_unavailable")
	testutil.Equal(t, forwarded.Load(), int64(1))
	store.failing.Store(false)
	testutil.Equal(t, call().Code, http.StatusNoContent)
	testutil.Equal(t, forwarded.Load(), int64(2))
}

func TestTakkDecideArchiveSchedulesRefresh(t *testing.T) {
	s, store, orch, _ := diskDecideNavigation(t, "http://127.0.0.1:1", 3)
	testutil.NoError(t, s.refreshTakkDecideNavigation(t.Context()))
	w := httptest.NewRecorder()
	s.handleHeraArchive(true)(w, httptest.NewRequest("POST", "/", nil), heraTarget{orch: true, id: orch})
	s.heraBG.Wait()
	testutil.Equal(t, w.Code, http.StatusOK)
	testutil.Equal(t, store.refreshes.Load(), int64(2))
}

func BenchmarkTakkDecideNavigationSteadyState(b *testing.B) {
	s, store, _, _ := diskDecideNavigation(b, "http://127.0.0.1:1", 150)
	testutil.NoError(b, s.refreshTakkDecideNavigation(b.Context()))
	b.ReportAllocs()
	for b.Loop() {
		if err := s.refreshTakkDecideNavigation(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
	testutil.Equal(b, store.refreshes.Load(), int64(1))
}
