// Package mysql registers schemaver.Backend implemented using Narada4D table.
package mysql

import (
	"context"
	"database/sql"
	"errors"
	urlpkg "net/url"
	"regexp"
	"strings"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/go-sql-driver/mysql"
	"github.com/powerman/must"

	"github.com/powerman/narada4d/internal"
	"github.com/powerman/narada4d/schemaver"
)

const (
	sqlCreateTable = `
CREATE TABLE Narada4D (
	 var VARCHAR(191) PRIMARY KEY
	,val VARCHAR(255) NOT NULL
)
SELECT "version" as var, "none" as val
`
	sqlInitialized   = `SELECT COUNT(*) FROM Narada4D`
	sqlSharedLock    = `LOCK TABLES Narada4D READ`
	sqlExclusiveLock = `LOCK TABLES Narada4D WRITE`
	sqlUnlock        = `UNLOCK TABLES`
	sqlGetVersion    = `SELECT val FROM Narada4D WHERE var='version'`
	sqlSetVersion    = `UPDATE Narada4D SET val=? WHERE var='version'`
)

var (
	errLocationRequireUsername = errors.New("username absent, require mysql://username[:password]@host[:port]/database")
	errLocationRequireHost     = errors.New("host absent, require mysql://username[:password]@host[:port]/database")
	errLocationRequireDB       = errors.New("database absent, require mysql://username[:password]@host[:port]/database")
	errLocationInvalid         = errors.New("unexpected query params or fragment, require mysql://username[:password]@host[:port]/database")
	errAlreadyInitialized      = errors.New("already initialized")
	errLocked                  = errors.New("locked")
)

type storage struct {
	db *sql.DB
	tx *sql.Tx
}

func init() { //nolint:gochecknoinits // Registration pattern.
	schemaver.RegisterProtocol("mysql", schemaver.Backend{
		Initialize: initialize,
		New:        newInitializedStorage,
	})
}

func validate(loc *urlpkg.URL) error {
	switch {
	case loc.User == nil || loc.User.Username() == "":
		return errLocationRequireUsername
	case loc.Host == "":
		return errLocationRequireHost
	case loc.Path == "" || loc.Path == "/":
		return errLocationRequireDB
	case loc.RawQuery != "" || loc.Fragment != "":
		return errLocationInvalid
	default:
		return nil
	}
}

func initialize(loc *urlpkg.URL) error {
	s, err := newStorage(loc)
	if err != nil {
		return err
	}
	defer s.Close() //nolint:errcheck // Defer.

	if s.initialized() {
		return errAlreadyInitialized
	}
	return s.init()
}

func newInitializedStorage(loc *urlpkg.URL) (schemaver.Manage, error) {
	s, err := newStorage(loc)
	if err != nil {
		return nil, err
	}
	if !s.initialized() {
		err := s.init()
		if err != nil {
			_ = s.Close()
			return nil, err
		}
	}
	return s, nil
}

func newStorage(loc *urlpkg.URL) (*storage, error) {
	err := validate(loc)
	if err != nil {
		return nil, err
	}

	cfg := mysql.NewConfig()
	cfg.User = loc.User.Username()
	cfg.Passwd, _ = loc.User.Password()
	cfg.Net = "tcp"
	cfg.Addr = loc.Host
	cfg.DBName = strings.TrimPrefix(loc.Path, "/")
	cfg.Params = map[string]string{
		"sql_mode": "'STRICT_ALL_TABLES'",
	}
	cfg.Collation = "utf8mb4_unicode_ci"
	cfg.Loc = time.UTC
	cfg.MaxAllowedPacket = 0 // fetch from server
	const timeout = 5 * time.Second
	cfg.Timeout = timeout
	cfg.ReadTimeout = timeout
	cfg.WriteTimeout = timeout
	cfg.ParseTime = true
	cfg.RejectReadOnly = true

	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	err = db.PingContext(context.Background())
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	return &storage{db: db}, nil
}

func (s *storage) initialized() bool {
	var count int
	_ = s.db.QueryRowContext(context.Background(), sqlInitialized).Scan(&count)
	return count > 0
}

func (s *storage) init() error {
	_, err := s.db.ExecContext(context.Background(), sqlCreateTable)
	return err
}

func (s *storage) SharedLock() {
	if s.tx != nil {
		panic("already locked")
	}
	op := func() (err error) {
		s.tx, err = s.db.BeginTx(context.Background(), nil)
		if err == nil {
			_, err = s.tx.ExecContext(context.Background(), sqlSharedLock)
		}
		if err != nil {
			if s.tx != nil {
				_ = s.tx.Rollback()
				s.tx = nil
			}
			if errors.As(err, new(*mysql.MySQLError)) { // Retry on network errors.
				err = backoff.Permanent(err)
			}
		}
		return err
	}
	must.PanicIf(backoff.Retry(op, internal.NewBackOff()))
}

func (s *storage) ExclusiveLock() {
	if s.tx != nil {
		panic("already locked")
	}
	op := func() (err error) {
		s.tx, err = s.db.BeginTx(context.Background(), nil)
		if err == nil {
			_, err = s.tx.ExecContext(context.Background(), sqlExclusiveLock)
		}
		if err != nil {
			if s.tx != nil {
				_ = s.tx.Rollback()
				s.tx = nil
			}
			if errors.As(err, new(*mysql.MySQLError)) { // Retry on network errors.
				err = backoff.Permanent(err)
			}
		}
		return err
	}
	must.PanicIf(backoff.Retry(op, internal.NewBackOff()))
}

func (s *storage) Unlock() {
	if s.tx == nil {
		panic("not locked")
	}
	_, err := s.tx.ExecContext(context.Background(), sqlUnlock)
	if err == nil {
		err = s.tx.Commit()
	}
	s.tx = nil
	if err != nil && !errors.As(err, new(*mysql.MySQLError)) { // Ignore network errors.
		err = nil
	}
	must.PanicIf(err)
}

func (s *storage) Get() string {
	var version string
	err := s.tx.QueryRowContext(context.Background(), sqlGetVersion).Scan(&version)
	must.PanicIf(err)
	return version
}

var reVersion = regexp.MustCompile(`\A(?:none|dirty|\d+(?:[.]\d+)*)\z`)

func (s *storage) Set(ver string) {
	if !reVersion.MatchString(ver) {
		panic("invalid version value, require 'none' or 'dirty' or one or more digits separated with single dots")
	}
	_, err := s.tx.ExecContext(context.Background(), sqlSetVersion, ver)
	must.PanicIf(err)
}

func (s *storage) Close() error {
	if s.tx != nil {
		return errLocked
	}
	return s.db.Close()
}
