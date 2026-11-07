package cookie

import (
	"context"

	"github.com/tituscheng/webviewgo/internal/types"
)

// Ingest stores cookies observed from the native webview.
// It does not call the native sync callback, so a pull from the webview
// cannot echo the same cookies back into the webview.
//
// The argument is a snapshot of one session: rows in that session that are
// absent from the snapshot are deleted. An empty snapshot clears the session.
func (m *Manager) Ingest(cookies []types.Cookie) error {
	return m.IngestFrom(m.FlushGen(), cookies)
}

// IngestFrom applies cookies when no flush has started since gen. gen is the
// FlushGen value captured before the native read. A flush that overlaps that
// read changes the generation and the snapshot is dropped, so a cookie deleted
// in the meantime is not written back.
func (m *Manager) IngestFrom(gen uint64, cookies []types.Cookie) error {
	// Drop the snapshot before waiting when a flush is already pushing a
	// newer set. Waiting would apply cookies read before that flush.
	m.mu.Lock()
	if m.flushing > 0 || m.flushGen != gen {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	m.mu.Lock()
	if m.flushing > 0 || m.flushGen != gen {
		m.mu.Unlock()
		return nil
	}
	sid := m.sessionID
	m.mu.Unlock()

	return m.applySnapshot(sid, cookies)
}

func (m *Manager) applySnapshot(sid string, cookies []types.Cookie) error {
	ctx := context.Background()
	existing, err := m.store.SyncSet(ctx, sid)
	if err != nil {
		return err
	}

	have := make(map[string]types.Cookie, len(existing))
	for _, c := range existing {
		have[snapKey(c.Name, c.Domain, c.Path)] = c
	}

	seen := make(map[string]struct{}, len(cookies))
	for _, c := range cookies {
		if c.Path == "" {
			c.Path = "/"
		}
		c.Domain = canonicalHost(c.Domain)
		key := snapKey(c.Name, c.Domain, c.Path)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if prev, ok := have[key]; ok {
			c.SessionID = prev.SessionID
			delete(have, key)
		} else if c.SessionID == "" {
			c.SessionID = sid
		}
		if err := m.store.SetCookie(ctx, c); err != nil {
			return err
		}
	}
	for _, c := range have {
		if err := m.store.DeleteCookie(ctx, c.SessionID, c.Name, c.Domain, c.Path); err != nil {
			return err
		}
	}
	return nil
}

func snapKey(name, domain, path string) string {
	return name + "\x00" + canonicalHost(domain) + "\x00" + path
}
