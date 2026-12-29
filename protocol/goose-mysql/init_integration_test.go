package goosemysql //nolint:testpackage // Integration tests use unexported internals.

import (
	"context"
	urlpkg "net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/powerman/check"
	"github.com/powerman/mysqlx"
)

const envURL = "NARADA4D_TEST_MYSQL_URL"

// newLoc returns location of a new temporary database.
// It skips the test if integration tests with MySQL are not enabled.
func newLoc(t *check.TB) *urlpkg.URL {
	t.Helper()

	url := os.Getenv(envURL)
	if url == "" {
		t.Skip("set " + envURL + " to run this test, e.g. mysql://test:test@127.0.0.1:13306/gotest")
	}
	cfg, err := mysqlx.ParseURL(url)
	t.Nil(err, "bad "+envURL)
	cfg, cleanup, err := mysqlx.EnsureTempDB(t.Context(), t.Name(), cfg)
	t.Nil(err, "check "+envURL)
	t.Cleanup(func() { t.Nil(cleanup()) })

	loc, err := urlpkg.Parse(url)
	t.Nil(err)
	loc.Scheme = "goose-mysql"
	loc.Host = cfg.Addr
	loc.Path = "/" + cfg.DBName
	loc.RawPath = "/" + urlpkg.PathEscape(cfg.DBName) // The driver needs an escaped "/" in DBName.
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
