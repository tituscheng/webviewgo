package profile

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"unicode"

	_ "github.com/glebarez/go-sqlite"
)

// OpenDB opens a SQLite database in the profile directory named "<name>.db".
// name must be a short identifier. The connection uses WAL, a busy timeout,
// foreign keys, and a pool of one.
func (p *Profile) OpenDB(name string) (*sql.DB, error) {
	if p == nil {
		return nil, fmt.Errorf("profile: open db: nil profile")
	}
	if !validDBName(name) {
		return nil, fmt.Errorf("profile: open db: invalid name %q", name)
	}
	path := filepath.Join(p.Dir, name+".db")
	q := url.Values{}
	q.Set("_pragma", "journal_mode(WAL)")
	// glebarez accepts repeated _pragma keys. busy_timeout and foreign_keys
	// are per connection, so they belong in the DSN.
	dsn := path + "?" + q.Encode() + "&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("profile: open db: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("profile: ping db: %w", err)
	}
	return db, nil
}

func validDBName(name string) bool {
	if name == "" || len(name) > 32 {
		return false
	}
	for i, r := range name {
		switch {
		case unicode.IsLetter(r):
		case i > 0 && (unicode.IsDigit(r) || r == '_' || r == '-'):
		default:
			return false
		}
	}
	return true
}
