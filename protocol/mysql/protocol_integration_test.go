package mysql //nolint:testpackage // Integration tests use unexported internals.

import (
	"context"
	"fmt"
	"net"
	urlpkg "net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/powerman/check"

	"github.com/powerman/narada4d/internal"
)

func TestConnect(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	var (
		dbUser    = loc.User.Username()
		dbPass, _ = loc.User.Password()
		dbHost    = loc.Hostname()
		dbPort    = loc.Port()
		dbName    = strings.TrimPrefix(loc.Path, "/")
	)

	hostPort := net.JoinHostPort(dbHost, dbPort)

	cases := []struct {
		url     string
		wanterr error
	}{
		{fmt.Sprintf("mysql://%s:%s@%s/%s", dbUser, dbPass, hostPort, dbName), nil},
		{fmt.Sprintf("mysql://%s:%s@%s/", dbUser, dbPass, hostPort), errLocationRequireDB},
		{fmt.Sprintf("mysql://%s:%s@%s", dbUser, dbPass, hostPort), errLocationRequireDB},
		{fmt.Sprintf("mysql://%s:%s@/%s", dbUser, dbPass, dbName), errLocationRequireHost},
		{fmt.Sprintf("mysql://:%s@%s/%s", dbPass, hostPort, dbName), errLocationRequireUsername},
		{fmt.Sprintf("mysql://%s:%s@%s/%s?a=3", dbUser, dbPass, hostPort, dbName), errLocationInvalid},
		{fmt.Sprintf("mysql://%s:%s@%s/%s#a", dbUser, dbPass, hostPort, dbName), errLocationInvalid},
		{"mysql://", errLocationRequireUsername},
	}

	for _, v := range cases {
		p, err := urlpkg.Parse(v.url)
		t.Nil(err)
		s, err := newStorage(p)
		t.Err(err, v.wanterr)
		if v.wanterr == nil {
			s.Close()
		}
	}

	p, err := urlpkg.Parse(fmt.Sprintf("mysql://incUserName:%s@%s/%s", dbPass, hostPort, dbName))
	t.Nil(err)
	_, err = newStorage(p)
	t.Match(err, `Access denied`)

	p, err = urlpkg.Parse(fmt.Sprintf("mysql://%s:incPass@%s/%s", dbUser, hostPort, dbName))
	t.Nil(err)
	_, err = newStorage(p)
	t.Match(err, `Access denied`)
}

func TestInitialize(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	t.Nil(initialize(loc))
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

	t.PanicMatch(func() { s.SharedLock() }, `doesn't exist`)
	t.PanicMatch(func() { s.ExclusiveLock() }, `doesn't exist`)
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

func TestSet(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)
	loc := newLoc(t)

	v, err := newInitializedStorage(loc)
	t.Nil(err)
	t.Cleanup(func() { v.Close() })

	cases := []struct {
		val       string
		wantpanic bool
	}{
		{"42.", true},
		{"42..", true},
		{".42", true},
		{"-42", true},
		{"", true},
		{"rat", true},
		{"v1.2.3", true},
		{"None", true},
		{"none", false},
		{"dirty", false},
		{"43", false},
		{"0", false},
		{"43.0.1", false},
	}

	v.ExclusiveLock()
	t.Cleanup(v.Unlock)
	for _, tc := range cases {
		if tc.wantpanic {
			t.PanicMatch(func() { v.Set(tc.val) }, `invalid version value, require 'none' or 'dirty' or one or more digits separated with single dots`)
		} else {
			t.NotPanic(func() { v.Set(tc.val) })
			t.Equal(v.Get(), tc.val)
		}
	}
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
