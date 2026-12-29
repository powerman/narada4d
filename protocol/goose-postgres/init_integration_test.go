package goosepostgres //nolint:testpackage // Integration tests use unexported internals.

import (
	"context"
	urlpkg "net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/powerman/check"
	"github.com/powerman/pqx"
)

const envURL = "NARADA4D_TEST_POSTGRES_URL"

// newLoc returns location of a new temporary database.
// It skips the test if integration tests with PostgreSQL are not enabled.
func newLoc(t *check.TB) *urlpkg.URL {
	t.Helper()

	url := os.Getenv(envURL)
	if url == "" {
		t.Skip("set " + envURL + " to run this test, e.g. postgres://test:test@127.0.0.1:15432/gotest?sslmode=disable")
	}
	cfg, err := pqx.ParseURL(url)
	t.Nil(err, "bad "+envURL)
	cfg, cleanup, err := pqx.EnsureTempDB(t.Context(), t.Name(), cfg)
	t.Nil(err, "check "+envURL)
	t.Cleanup(func() { t.Nil(cleanup()) })

	loc, err := urlpkg.Parse(cfg.FormatURL())
	t.Nil(err)
	loc.Scheme = "goose-postgres"
	return loc
}

// goTestLock runs testLock in background.
// The temporary database is not removed until testLock returns.
func goTestLock(t *check.TB, name string, loc *urlpkg.URL, unlockc chan struct{}, statusc chan string) {
	t.Helper()

	var wg sync.WaitGroup
	t.Cleanup(wg.Wait)
	wg.Go(func() { testLock(t.Context(), name, loc, unlockc, statusc) })
}

func testLock(ctx context.Context, name string, loc *urlpkg.URL, unlockc chan struct{}, statusc chan string) {
	v, err := newStorage(loc)
	if err != nil {
		panic(err)
	}

	// If the test has failed then nobody reads statusc and writes to unlockc.
	sendStatus := func(status string) {
		select {
		case statusc <- status:
		case <-ctx.Done():
		}
	}

	cancel := make(chan struct{}, 1)
	go func() {
		select {
		case <-cancel:
		case <-time.After(testSecond / 10):
			sendStatus("block " + name)
		}
	}()

	switch {
	case strings.HasPrefix(name, "EX"):
		v.ExclusiveLock()
	case strings.HasPrefix(name, "SH"):
		v.SharedLock()
	default:
		panic("name must begins with EX or SH")
	}
	cancel <- struct{}{}
	sendStatus("acquired " + name)

	select {
	case <-unlockc:
	case <-ctx.Done():
	}
	v.Unlock()
	_ = v.Close()
}
