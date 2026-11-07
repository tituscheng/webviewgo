package core

import (
	"encoding/json"
	"fmt"
)

// Post expressions used by the injected bridge. Each backend posts through
// its own host object. The bootstrap closes over one of these.
const (
	WebKitBridgePost  = `window.webkit.messageHandlers.goBridge.postMessage`
	WindowsBridgePost = `window.chrome.webview.postMessage`
)

// EventBootstrap is the document-start script that installs the bridge and
// the page event bus. postExpr is invoked as a function with the message.
func EventBootstrap(postExpr string) string { return bridgeBootstrap(postExpr) }

// bridgeBootstrap installs the callback map, the event bus, and bind().
// Callbacks live in a closure, so page scripts cannot settle a promise by
// writing window['__go_...']. postExpr is called as a function with the
// message object.
func bridgeBootstrap(postExpr string) string {
	return fmt.Sprintf(`(function(){
if (window.__webviewgo) return;
var callbacks = new Map();
var listeners = {};
function post(msg) { (%s)(msg); }
window.__webviewgo = {
  settle: function(id, ok, value) {
    var cb = callbacks.get(id);
    if (!cb) return;
    callbacks.delete(id);
    if (ok) cb.resolve(value);
    else cb.reject(value instanceof Error ? value : new Error(String(value)));
  },
  on: function(name, fn) {
    var list = listeners[name] || (listeners[name] = []);
    list.push(fn);
  },
  dispatch: function(name, payload) {
    var list = listeners[name] || [];
    for (var i = 0; i < list.length; i++) {
      try { list[i](payload); } catch (e) {}
    }
  },
  emit: function(name, payload) {
    post({event: name, payload: payload});
  },
  bind: function(name) {
    window[name] = function() {
      var args = Array.prototype.slice.call(arguments);
      return new Promise(function(resolve, reject) {
        var id = "__go_" + Math.random().toString(36).slice(2);
        callbacks.set(id, {resolve: resolve, reject: reject});
        post({bind: name, args: args, cb: id});
      });
    };
  }
};
})();`, postExpr)
}

// bridgeBindCall registers one Go binding on the bootstrap object.
// name must already be a valid JavaScript identifier.
func bridgeBindCall(name string) string {
	quoted, _ := json.Marshal(name)
	return "window.__webviewgo&&window.__webviewgo.bind(" + string(quoted) + ");"
}

// prepareBindingScripts returns the bootstrap script the first time it is
// called for a webview, and the per-binding script every time.
func prepareBindingScripts(bootstrapped *bool, name, postExpr string) (bootstrap, binding string) {
	if bootstrapped != nil && !*bootstrapped {
		*bootstrapped = true
		bootstrap = bridgeBootstrap(postExpr)
	}
	return bootstrap, bridgeBindCall(name)
}

// eventDispatchScript delivers a Go event to listeners registered with
// webviewgo.on / __webviewgo.on in the page.
// EventDispatchScript is the JavaScript that delivers one event to the page.
func EventDispatchScript(name string, payloadJSON json.RawMessage) string {
	return eventDispatchScript(name, payloadJSON)
}

func eventDispatchScript(name string, payloadJSON json.RawMessage) string {
	n, err := json.Marshal(name)
	if err != nil {
		n = []byte(`""`)
	}
	body := "null"
	if json.Valid(payloadJSON) {
		body = string(payloadJSON)
	}
	return fmt.Sprintf("window.__webviewgo&&window.__webviewgo.dispatch(%s,%s);", n, body)
}
