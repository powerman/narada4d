package goosemysql //nolint:testpackage // Tests unexported newConfig.

import (
	urlpkg "net/url"
	"testing"

	"github.com/powerman/check"
)

func Test_newConfig(tt *testing.T) {
	tt.Parallel()
	t := check.Must(tt)

	loc, err := urlpkg.Parse("goose-mysql://us%3Aer:p%2Fw%40!%25@127.0.0.1:13306/db?timeout=5s")
	t.Nil(err)
	cfg, err := newConfig(loc)
	t.Nil(err)
	t.Equal(cfg.User, "us:er")
	t.Equal(cfg.Passwd, "p/w@!%")
	t.Equal(cfg.Addr, "127.0.0.1:13306")
	t.Equal(cfg.DBName, "db")
	t.Equal(cfg.Timeout.String(), "5s")
	t.Equal(cfg.Params["lock_wait_timeout"], "31536000")
	t.Equal(loc.Scheme, "goose-mysql")
}
