package state

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tituscheng/webviewgo/internal/profile"
	"github.com/tituscheng/webviewgo/internal/types"
)

func TestSaveLoad(t *testing.T) {
	p, err := profile.New("app", "default", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := p.OpenDB("state")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := Load(ctx, db); err != nil || ok {
		t.Fatalf("empty load ok=%v err=%v", ok, err)
	}
	want := types.WindowState{X: 10, Y: 20, Width: 800, Height: 600, Zoom: 1.25, Fullscreen: true, DevTools: true}
	if err := Save(ctx, db, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := Load(ctx, db)
	if err != nil || !ok {
		t.Fatalf("load ok=%v err=%v", ok, err)
	}
	if got != want {
		t.Fatalf("got %#v", got)
	}
	if filepath.Base(p.Dir) == "" {
		t.Fatal("profile dir empty")
	}
}
