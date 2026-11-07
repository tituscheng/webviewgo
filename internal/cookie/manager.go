package cookie

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"github.com/tituscheng/webviewgo/internal/types"
)

// syncHook is one webview's native cookie push. Several windows can share a
// manager; flush fans out to every live hook.
type syncHook struct {
	id uint64
	fn func([]types.Cookie) error
}

// Manager coordinates the SQLite store, optional native sync, and the Jar.
type Manager struct {
	store     *Store
	sessionID string
	mu        sync.RWMutex
	applyMu   sync.Mutex // serializes flush and ingest
	onSync    func([]types.Cookie) error
	hooks     []syncHook
	syncSeq   uint64
	flushGen  uint64
	flushing  int
}

// NewManager opens a manager backed by the store at the given path.
func NewManager(dbPath string) (*Manager, error) {
	store, err := Open(dbPath)
	if err != nil {
		return nil, err
	}
	return &Manager{store: store}, nil
}

// SetCookie persists a cookie.
func (m *Manager) SetCookie(c types.Cookie) error {
	ctx := context.Background()
	if err := m.store.SetCookie(ctx, c); err != nil {
		return err
	}
	return m.flush(ctx)
}

// GetCookies returns matching cookies for a URL and optional session.
func (m *Manager) GetCookies(url string, sessionID string) ([]types.Cookie, error) {
	ctx := context.Background()
	return m.store.GetCookies(ctx, url, sessionID)
}

// DeleteCookie removes a specific cookie.
func (m *Manager) DeleteCookie(name, domain, path string) error {
	ctx := context.Background()
	m.mu.RLock()
	sid := m.sessionID
	m.mu.RUnlock()
	if err := m.store.DeleteCookie(ctx, sid, name, domain, path); err != nil {
		return err
	}
	return m.flush(ctx)
}

// Clear removes all persistent cookies.
func (m *Manager) Clear() error {
	ctx := context.Background()
	if err := m.store.Clear(ctx); err != nil {
		return err
	}
	return m.flush(ctx)
}

// ClearSession removes all cookies for a session.
func (m *Manager) ClearSession(sessionID string) error {
	ctx := context.Background()
	if err := m.store.ClearSession(ctx, sessionID); err != nil {
		return err
	}
	return m.flush(ctx)
}

// SaveSession is a no-op for the SQLite manager (already persisted).
func (m *Manager) SaveSession(sessionID string) error {
	return nil
}

// LoadSession makes sessionID the active session and pushes its cookies
// (plus shared persistent cookies) to every native store. Subsequent writes
// flush against this session.
func (m *Manager) LoadSession(sessionID string) error {
	m.mu.Lock()
	m.sessionID = sessionID
	m.mu.Unlock()
	if err := m.flush(context.Background()); err != nil {
		return fmt.Errorf("cookie: load session: %w", err)
	}
	return nil
}

// AsJar returns an http.CookieJar backed by this manager.
func (m *Manager) AsJar() http.CookieJar {
	m.mu.RLock()
	sid := m.sessionID
	m.mu.RUnlock()
	j := NewJar(m.store, sid)
	j.flushFn = func() error { return m.flush(context.Background()) }
	return j
}

// Close releases resources.
func (m *Manager) Close() error {
	return m.store.Close()
}

// SetSyncCallback registers the legacy single native-sync callback.
func (m *Manager) SetSyncCallback(fn func([]types.Cookie) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onSync = fn
}

// PushSync registers fn alongside any other live windows and returns a
// function that removes only that registration.
func (m *Manager) PushSync(fn func([]types.Cookie) error) func() {
	if fn == nil {
		return func() {}
	}
	m.mu.Lock()
	m.syncSeq++
	id := m.syncSeq
	m.hooks = append(m.hooks, syncHook{id: id, fn: fn})
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		next := make([]syncHook, 0, len(m.hooks))
		for _, h := range m.hooks {
			if h.id != id {
				next = append(next, h)
			}
		}
		m.hooks = next
	}
}

// FlushGen is the number of flushes started so far. A pull captures it before
// reading the native jar and passes it to IngestFrom so a flush that landed
// during the read discards the stale snapshot.
func (m *Manager) FlushGen() uint64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.flushGen
}

// flush pushes the active session's cookies, plus shared persistent cookies,
// to every registered native store.
func (m *Manager) flush(ctx context.Context) error {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	m.mu.Lock()
	m.flushing++
	m.flushGen++
	onSync := m.onSync
	hooks := append([]syncHook(nil), m.hooks...)
	sid := m.sessionID
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.flushing--
		m.mu.Unlock()
	}()

	if onSync == nil && len(hooks) == 0 {
		return nil
	}
	cookies, err := m.store.SyncSet(ctx, sid)
	if err != nil {
		return fmt.Errorf("cookie: flush: %w", err)
	}
	var errs []error
	if onSync != nil {
		if err := onSync(cookies); err != nil {
			errs = append(errs, err)
		}
	}
	for _, h := range hooks {
		if h.fn == nil {
			continue
		}
		if err := h.fn(cookies); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
