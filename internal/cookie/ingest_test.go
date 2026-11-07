package cookie

import (
	"testing"

	"github.com/tituscheng/webviewgo/internal/types"
)

func TestIngestDoesNotSync(t *testing.T) {
	m, err := NewManager(t.TempDir() + "/cookies.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer m.Close()

	synced := false
	m.SetSyncCallback(func([]types.Cookie) error {
		synced = true
		return nil
	})
	if err := m.Ingest([]types.Cookie{{
		Name:   "sid",
		Value:  "1",
		Domain: "example.com",
		Path:   "/",
	}}); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if synced {
		t.Fatal("ingest pushed cookies back to the native store")
	}
	got, err := m.GetCookies("https://example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Value != "1" {
		t.Fatalf("cookies = %#v", got)
	}
}

func TestIngestSnapshotDeletesMissingCookies(t *testing.T) {
	m, err := NewManager(t.TempDir() + "/cookies.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer m.Close()

	synced := 0
	m.SetSyncCallback(func([]types.Cookie) error {
		synced++
		return nil
	})
	keep := types.Cookie{Name: "sid", Value: "1", Domain: "example.com", Path: "/"}
	drop := types.Cookie{Name: "gone", Value: "x", Domain: "example.com", Path: "/"}
	if err := m.SetCookie(keep); err != nil {
		t.Fatal(err)
	}
	if err := m.SetCookie(drop); err != nil {
		t.Fatal(err)
	}
	before := synced
	if err := m.Ingest([]types.Cookie{keep}); err != nil {
		t.Fatal(err)
	}
	if synced != before {
		t.Fatalf("ingest synced %d times", synced-before)
	}
	got, err := m.GetCookies("https://example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "sid" {
		t.Fatalf("cookies = %#v", got)
	}
}

func TestIngestDropsSnapshotOverlappingFlush(t *testing.T) {
	m, err := NewManager(t.TempDir() + "/cookies.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer m.Close()

	started := make(chan struct{})
	release := make(chan struct{})
	m.SetSyncCallback(func([]types.Cookie) error {
		close(started)
		<-release
		return nil
	})
	done := make(chan error, 1)
	go func() {
		done <- m.SetCookie(types.Cookie{Name: "kept", Value: "1", Domain: "example.com", Path: "/"})
	}()
	<-started
	if err := m.Ingest([]types.Cookie{{Name: "revived", Value: "no", Domain: "example.com", Path: "/"}}); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got, err := m.GetCookies("https://example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "kept" {
		t.Fatalf("cookies = %#v", got)
	}
}

func TestIngestFromIgnoresStaleGeneration(t *testing.T) {
	m, err := NewManager(t.TempDir() + "/cookies.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer m.Close()
	if err := m.SetCookie(types.Cookie{Name: "a", Value: "1", Domain: "example.com", Path: "/"}); err != nil {
		t.Fatal(err)
	}
	gen := m.FlushGen()
	if err := m.SetCookie(types.Cookie{Name: "b", Value: "2", Domain: "example.com", Path: "/"}); err != nil {
		t.Fatal(err)
	}
	stale := []types.Cookie{{Name: "a", Value: "1", Domain: "example.com", Path: "/"}}
	if err := m.IngestFrom(gen, stale); err != nil {
		t.Fatal(err)
	}
	got, err := m.GetCookies("https://example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("cookies = %#v", got)
	}
}

func TestPushSyncKeepsOtherWindows(t *testing.T) {
	m, err := NewManager(t.TempDir() + "/cookies.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer m.Close()
	var a, b int
	releaseA := m.PushSync(func([]types.Cookie) error {
		a++
		return nil
	})
	releaseB := m.PushSync(func([]types.Cookie) error {
		b++
		return nil
	})
	if err := m.SetCookie(types.Cookie{Name: "a", Value: "1", Domain: "example.com", Path: "/"}); err != nil {
		t.Fatal(err)
	}
	releaseA()
	if err := m.SetCookie(types.Cookie{Name: "a", Value: "2", Domain: "example.com", Path: "/"}); err != nil {
		t.Fatal(err)
	}
	releaseB()
	if a != 1 || b != 2 {
		t.Fatalf("sync counts a=%d b=%d", a, b)
	}
}
