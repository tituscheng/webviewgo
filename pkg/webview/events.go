package webview

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/tituscheng/webviewgo/internal/core"
)

// listener is one On registration. Unsubscribe compares this pointer.
// Function values from the same literal share a code pointer, so comparing
// the func itself drops the wrong listener.
type listener struct {
	fn func(json.RawMessage)
}

// Bus delivers events between Go and the page.
//
// Publish evaluates __webviewgo.dispatch in the page. On registers Go
// listeners for events the page sends with __webviewgo.emit. Dispatch
// delivers an event to those Go listeners directly.
type Bus struct {
	wv *webview
	mu sync.Mutex
	ls map[string][]*listener
}

func newBus(wv *webview) *Bus {
	return &Bus{wv: wv, ls: map[string][]*listener{}}
}

// Publish sends payload to page listeners registered with __webviewgo.on.
func (b *Bus) Publish(name string, payload any) error {
	if !validEventName(name) {
		return fmt.Errorf("webview: publish: invalid event name %q", name)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("webview: publish: %w", err)
	}
	return b.wv.Eval(core.EventDispatchScript(name, raw))
}

// On registers a Go listener. The returned function removes that listener.
func (b *Bus) On(name string, fn func(json.RawMessage)) func() {
	if fn == nil || !validEventName(name) {
		return func() {}
	}
	rec := &listener{fn: fn}
	b.mu.Lock()
	b.ls[name] = append(b.ls[name], rec)
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		list := b.ls[name]
		next := make([]*listener, 0, len(list))
		for _, existing := range list {
			if existing != rec {
				next = append(next, existing)
			}
		}
		if len(next) == 0 {
			delete(b.ls, name)
			return
		}
		b.ls[name] = next
	}
}

// Dispatch delivers payload to Go listeners.
func (b *Bus) Dispatch(name string, payload json.RawMessage) {
	b.mu.Lock()
	list := append([]*listener(nil), b.ls[name]...)
	b.mu.Unlock()
	for _, rec := range list {
		rec.fn(payload)
	}
}

func validEventName(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.' || r == ':':
		default:
			return false
		}
	}
	return true
}
