package profile

import (
	"testing"
)

func TestOpenDB(t *testing.T) {
	p, err := New("app", "default", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := p.OpenDB("notes")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO item (name) VALUES (?)`, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.OpenDB("../escape"); err == nil {
		t.Fatal("expected invalid database name")
	}
}
