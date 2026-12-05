package db

import (
	"database/sql"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDataVersionObserverSeesLocalAndExternalWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.sql")
	database, err := Open(path)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	other, err := Open(path)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, other.Close()) })

	observer, err := database.ObserveDataVersion(t.Context())
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, observer.Close()) })
	version, err := observer.Version(t.Context())
	testutil.NoError(t, err)
	for _, tc := range []struct {
		name  string
		store *DB
	}{
		{"local", database},
		{"external", other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stable, err := observer.Version(t.Context())
			testutil.NoError(t, err)
			testutil.Equal(t, stable, version)
			testutil.NoError(t, tc.store.Add(&model.Task{Name: tc.name}))
			next, err := observer.Version(t.Context())
			testutil.NoError(t, err)
			testutil.True(t, next > version)
			version = next
		})
	}
}

func TestInMemoryDBDoesNotReserveDataVersionObserver(t *testing.T) {
	database, err := OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	observer, err := database.ObserveDataVersion(t.Context())
	testutil.NoError(t, err)
	testutil.Nil(t, observer)
}

func TestDataVersionObserverReopensAfterConnectionError(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "data.sql"))
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	observer, err := database.ObserveDataVersion(t.Context())
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, observer.Close()) })
	before, err := observer.Version(t.Context())
	testutil.NoError(t, err)
	testutil.NoError(t, observer.conn.Close())
	_, err = observer.Version(t.Context())
	testutil.Error(t, err)
	after, err := observer.Version(t.Context())
	testutil.NoError(t, err)
	testutil.True(t, after > before)
}

func TestDataVersionObserverCloseInterruptsReconnectBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		observer := &DataVersionObserver{
			gate:    make(chan struct{}, 1),
			done:    make(chan struct{}),
			retryAt: time.Now().Add(time.Minute),
		}
		result := make(chan error, 1)
		go func() {
			_, err := observer.Version(t.Context())
			result <- err
		}()
		synctest.Wait()
		testutil.Equal(t, len(observer.gate), 1)
		before := time.Now()
		testutil.NoError(t, observer.Close())
		testutil.Equal(t, time.Since(before), time.Duration(0))
		testutil.ErrorIs(t, <-result, sql.ErrConnDone)
	})
}
