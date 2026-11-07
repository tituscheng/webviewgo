package core

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// bridgeMessage is the JSON payload posted by injected binding shims.
// Event is set when page script calls __webviewgo.emit. Bind is set for
// function calls.
type bridgeMessage struct {
	Bind    string          `json:"bind"`
	Args    json.RawMessage `json:"args"`
	CB      string          `json:"cb"`
	Event   string          `json:"event"`
	Payload json.RawMessage `json:"payload"`
}

// bridgeBindings holds the registered handlers for a binding name.
type bridgeBindings struct {
	raw    func(json.RawMessage) (json.RawMessage, error)
	normal func([]any) (any, error)
}

// bridgeHost is implemented by each platform backend to route bridge responses.
type bridgeHost interface {
	lookupBinding(name string) bridgeBindings
	isTerminated() bool
	enqueueScript(script string)
	logger() *slog.Logger
}

// isValidBridgeCallbackID reports whether cb matches the id format generated
// by injected binding shims (__go_<alphanum>). Callback ids are interpolated
// into settle scripts, so untrusted values must be rejected.
func isValidBridgeCallbackID(cb string) bool {
	const prefix = "__go_"
	if !strings.HasPrefix(cb, prefix) {
		return false
	}
	suffix := cb[len(prefix):]
	if suffix == "" {
		return false
	}
	for _, r := range suffix {
		if r >= 'a' && r <= 'z' {
			continue
		}
		if r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

// bindRejectScript builds a promise rejection for cb. cb must already be
// validated with isValidBridgeCallbackID. The id is passed as a JSON string
// into the closure-held settle function, so it cannot break out of the call.
func bindRejectScript(cb, errMsg string) string {
	return settleScript(cb, false, "new Error("+string(mustJSON(errMsg))+")")
}

func settleScript(cb string, ok bool, jsValue string) string {
	flag := "false"
	if ok {
		flag = "true"
	}
	if jsValue == "" {
		jsValue = "undefined"
	}
	return fmt.Sprintf("window.__webviewgo&&window.__webviewgo.settle(%s,%s,%s);", mustJSON(cb), flag, jsValue)
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(fmt.Sprint(v))
	}
	return b
}

// dispatchBridgeMessage handles a goBridge postMessage from page JavaScript.
func dispatchBridgeMessage(host bridgeHost, msg bridgeMessage) {
	log := host.logger()

	if !isValidBridgeCallbackID(msg.CB) {
		log.Warn("invalid bridge callback id", "cb", msg.CB)
		return
	}

	bindings := host.lookupBinding(msg.Bind)
	if bindings.raw == nil && bindings.normal == nil {
		log.Warn("unknown binding", "name", msg.Bind)
		host.enqueueScript(bindRejectScript(msg.CB, fmt.Sprintf("unknown binding: %s", msg.Bind)))
		return
	}

	bindName := msg.Bind
	go func() {
		start := time.Now()
		defer func() {
			if r := recover(); r != nil {
				log.Error("binding callback panic", "name", bindName, "recover", r)
				if !host.isTerminated() {
					host.enqueueScript(bindRejectScript(msg.CB, fmt.Sprintf("binding panic: %v", r)))
				}
			}
		}()

		if host.isTerminated() {
			return
		}

		script := bindResponseScript(msg.CB, msg.Args, bindings.raw, bindings.normal)

		if host.isTerminated() {
			return
		}
		host.enqueueScript(script)
		log.Debug("bridge call", "bind", bindName, "ms", time.Since(start).Milliseconds())
	}()
}

// parseBridgeMessage unmarshals a goBridge body and dispatches it. Returns
// false when the payload could not be parsed.
func parseBridgeMessage(host bridgeHost, body string) bool {
	var msg bridgeMessage
	if err := json.Unmarshal([]byte(body), &msg); err != nil {
		host.logger().Error("failed to unmarshal bridge message", "error", err)
		return false
	}
	if msg.Event != "" {
		// Page events arrive on the WebKit, GTK, or WebView2 UI thread.
		// Listeners run on another goroutine so they can call back into the
		// webview without deadlocking that thread.
		if eh, ok := host.(interface {
			emitEvent(string, json.RawMessage)
		}); ok {
			payload := append(json.RawMessage(nil), msg.Payload...)
			name := msg.Event
			go eh.emitEvent(name, payload)
		}
		return true
	}
	dispatchBridgeMessage(host, msg)
	return true
}

type platformBridgeHost struct {
	lookup  func(name string) bridgeBindings
	term    func() bool
	enqueue func(string)
	log     *slog.Logger
	event   func(string, json.RawMessage)
}

func (h platformBridgeHost) lookupBinding(name string) bridgeBindings { return h.lookup(name) }
func (h platformBridgeHost) isTerminated() bool                       { return h.term() }
func (h platformBridgeHost) enqueueScript(script string)              { h.enqueue(script) }
func (h platformBridgeHost) logger() *slog.Logger                     { return h.log }
func (h platformBridgeHost) emitEvent(name string, payload json.RawMessage) {
	if h.event != nil {
		h.event(name, payload)
	}
}

func newPlatformBridgeHost(
	lookup func(name string) bridgeBindings,
	term func() bool,
	enqueue func(string),
	log *slog.Logger,
) platformBridgeHost {
	if log == nil {
		log = slog.Default()
	}
	return platformBridgeHost{lookup: lookup, term: term, enqueue: enqueue, log: log}
}
