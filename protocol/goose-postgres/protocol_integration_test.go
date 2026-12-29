package goosepostgres //nolint:testpackage // Integration tests use unexported internals.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/powerman/check"
	"github.com/powerman/goose"

	"github.com/powerman/narada4d/internal"
)

func TestInitialize(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	t.Nil(initialize(loc))
	t.Equal(loc.Scheme, "goose-postgres", "loc must not be changed")
}

func TestInitialized(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	s, err := newStorage(loc)
	t.Nil(err)
	t.Cleanup(func() { s.Close() })

	// - Not initialized()
	t.False(s.initialized())

	// - Initialized()
	t.Nil(initialize(loc))
	t.True(s.initialized())
}

// - EX1, UN1, EX2, UN2.
func TestExSequence(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	t.Nil(initialize(loc))

	statusc := make(chan string)
	un1 := make(chan struct{})
	un2 := make(chan struct{})
	goTestLock(t, "EX1", loc, un1, statusc)
	t.Equal(<-statusc, "acquired EX1")
	un1 <- struct{}{}
	goTestLock(t, "EX2", loc, un2, statusc)
	t.Equal(<-statusc, "acquired EX2")
	un2 <- struct{}{}
}

// - EX1, EX2(block), UN1, (unblockEX2), UN2.
func TestExParallel(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	t.Nil(initialize(loc))

	statusc := make(chan string)
	un1 := make(chan struct{})
	un2 := make(chan struct{})
	goTestLock(t, "EX1", loc, un1, statusc)
	t.Equal(<-statusc, "acquired EX1")
	goTestLock(t, "EX2", loc, un2, statusc)
	t.Equal(<-statusc, "block EX2")
	un1 <- struct{}{}
	t.Equal(<-statusc, "acquired EX2")
	un2 <- struct{}{}
}

// - EX1, SH2(block), UN1, (unblock)SH2, UN2.
func TestExShParallel(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	t.Nil(initialize(loc))

	statusc := make(chan string)
	un1 := make(chan struct{})
	un2 := make(chan struct{})
	goTestLock(t, "EX1", loc, un1, statusc)
	t.Equal(<-statusc, "acquired EX1")
	goTestLock(t, "SH2", loc, un2, statusc)
	t.Equal(<-statusc, "block SH2")
	un1 <- struct{}{}
	t.Equal(<-statusc, "acquired SH2")
	un2 <- struct{}{}
}

// - SH1, SH2, UN1, UN2.
func TestShParallel(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	t.Nil(initialize(loc))

	statusc := make(chan string)
	un1 := make(chan struct{})
	un2 := make(chan struct{})
	goTestLock(t, "SH1", loc, un1, statusc)
	t.Equal(<-statusc, "acquired SH1")
	goTestLock(t, "SH2", loc, un2, statusc)
	t.Equal(<-statusc, "acquired SH2")
	un1 <- struct{}{}
	un2 <- struct{}{}
}

// - SH1, EX2(block), SH3(block), UN1, (unblock)EX2, UN2, (unblock)SH3, UN3.
func TestExPriority(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	t.Nil(initialize(loc))

	statusc := make(chan string)
	un1 := make(chan struct{})
	un2 := make(chan struct{})
	un3 := make(chan struct{})
	goTestLock(t, "SH1", loc, un1, statusc)
	t.Equal(<-statusc, "acquired SH1")
	goTestLock(t, "EX2", loc, un2, statusc)
	t.Equal(<-statusc, "block EX2")
	goTestLock(t, "SH3", loc, un3, statusc)
	t.Equal(<-statusc, "block SH3")
	un1 <- struct{}{}
	t.Equal(<-statusc, "acquired EX2")
	un2 <- struct{}{}
	t.Equal(<-statusc, "acquired SH3")
	un3 <- struct{}{}
}

func TestNotInitialized(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	s, err := newStorage(loc)
	t.Nil(err)
	t.Cleanup(func() { t.Nil(s.Close()) })

	t.PanicMatch(func() { s.SharedLock() }, `does not exist`)
	t.PanicMatch(func() { s.ExclusiveLock() }, `does not exist`)
}

func TestGet(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	v, err := newInitializedStorage(loc)
	t.Nil(err)
	t.Cleanup(func() { v.Close() })

	v.SharedLock()
	t.Equal(v.Get(), "none")
	v.Unlock()
}

// Application may configure global goose for its own database.
func TestGet_globalGoose(tt *testing.T) { //nolint:paralleltest // Changes global goose.
	t := check.Must(tt)
	loc := newLoc(t)

	t.Cleanup(func() { goose.SetTableName("goose_db_version") })
	goose.SetTableName("other")

	s, err := newStorage(loc)
	t.Nil(err)
	t.Cleanup(func() { t.Nil(s.Close()) })
	t.Nil(s.init())
	_, err = s.db.ExecContext(t.Context(), `INSERT INTO goose_db_version (version_id, is_applied) VALUES (42, TRUE)`)
	t.Nil(err)

	s.SharedLock()
	t.Cleanup(s.Unlock)
	t.Equal(s.Get(), "42")
}

func TestSet(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	v, err := newInitializedStorage(loc)
	t.Nil(err)
	t.Cleanup(func() { v.Close() })

	v.ExclusiveLock()
	t.PanicMatch(func() { v.Set("42") }, `not supported`)
	v.Unlock()
}

func TestReconnect(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	proxy, err := internal.NewTCPProxy(t.Context(), "127.0.0.1:0", loc.Host)
	t.Nil(err)
	var wg sync.WaitGroup
	t.Cleanup(func() {
		wg.Wait()
		proxy.Close()
	})
	loc.Host = proxy.FrontendAddr().String()

	v, err := newInitializedStorage(loc)
	t.Nil(err)
	t.Cleanup(func() { v.Close() })

	restartProxy := func() {
		wg.Wait()
		proxy.Close()
		t.Nil(internal.WaitTCPPortClosed(t.Context(), proxy.FrontendAddr()))
		wg.Go(func() {
			var err error
			time.Sleep(time.Second)
			ctx := context.WithoutCancel(t.Context()) // The test may end before the proxy is ready.
			proxy, err = internal.NewTCPProxy(ctx, proxy.FrontendAddr().String(), proxy.BackendAddr().String())
			t.Nil(err)
		})
	}

	v.SharedLock()
	restartProxy()
	t.NotPanic(v.Unlock)

	t.NotPanic(v.SharedLock)
	v.Unlock()

	restartProxy()
	t.NotPanic(v.ExclusiveLock)
	v.Unlock()
}
