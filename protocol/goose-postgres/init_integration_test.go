package goosepostgres //nolint:testpackage // Integration tests use unexported internals.

import (
	"context"
	"log"
	"net"
	urlpkg "net/url"
	"os"
	"strings"
	"time"

	proxypkg "github.com/docker/go-connections/proxy"
	"github.com/powerman/check"
	"github.com/powerman/gotest/testinit"
	"github.com/powerman/pqx"

	"github.com/powerman/narada4d/internal"
)

const (
	testDBSuffix = "github.com/powerman/narada4d/protocol/goose_postgres"
	sqlDropTable = "DROP TABLE goose_db_version"
)

var (
	loc   *urlpkg.URL
	proxy *proxypkg.TCPProxy
)

func init() { testinit.Setup(2, setupIntegration) }

func setupIntegration() {
	logger := log.New(os.Stderr, "", log.LstdFlags)
	var err error

	loc, err = urlpkg.Parse(os.Getenv("NARADA4D_TEST_POSTGRES_URL"))
	if err != nil {
		testinit.Fatal("failed to parse $NARADA4D_TEST_POSTGRES_URL as URL: ", err)
	}
	loc.Scheme = "goose-postgres"

	ctx, cancel := context.WithTimeout(ctx, 7*testSecond)
	defer cancel()
	proxy, err = internal.NewTCPProxy(ctx, "127.0.0.1:0", loc.Host)
	if err != nil {
		testinit.Fatal("failed to NewTCPProxy: ", err)
	}
	testinit.Teardown(func() { proxy.Close() })
	loc.Host = proxy.FrontendAddr().String()

	pass, _ := loc.User.Password()
	dbCfg := pqx.Config{
		ConnectTimeout: 3 * testSecond,
		DBName:         strings.TrimPrefix(loc.Path, "/"),
		User:           loc.User.Username(),
		Pass:           pass,
		Host:           "127.0.0.1",
		Port:           proxy.FrontendAddr().(*net.TCPAddr).Port,
		SSLMode:        pqx.SSLMode(loc.Query().Get("sslmode")),
	}

	_, cleanup, err := pqx.EnsureTempDB(logger, testDBSuffix, dbCfg)
	if err != nil {
		testinit.Fatal(err)
	}
	testinit.Teardown(cleanup)
	loc.Path += "_" + testDBSuffix
}

func dropTable(t *check.TB) {
	t.Helper()
	s, err := newStorage(loc)
	t.Nil(err)
	_, err = s.db.ExecContext(ctx, sqlDropTable)
	t.Nil(err)
	t.Nil(s.Close())
}

func testLock(name string, loc *urlpkg.URL, unlockc chan struct{}, statusc chan string) {
	v, err := newStorage(loc)
	if err != nil {
		panic(err)
	}

	cancel := make(chan struct{}, 1)
	go func() {
		select {
		case <-cancel:
		case <-time.After(testSecond / 10):
			statusc <- "block " + name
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
	statusc <- "acquired " + name

	<-unlockc
	v.Unlock()
	_ = v.Close()
}
