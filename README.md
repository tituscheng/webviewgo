# webviewgo

A production-grade, lightweight desktop webview library for Go. Inspired by
`webview/webview_go` but rewritten from scratch with modern architecture,
first-class persistence, rich JS interop, and native UI helpers.

## Features

- **SQLite-backed Cookie & Session Manager** — persistent, session-isolated,
  with optional `http.CookieJar` implementation and native store sync.
- **Rich JS ↔ Go Interop** — automatic JSON marshaling for structs, slices,
  maps; `BindRaw` escape hatch for high-frequency paths; async Promise support.
- **Custom Protocols** — register custom URL schemes with `embed.FS` or
  `http.Handler` adapters.
- **Native UI Helpers** — dialogs, clipboard, notifications, frameless windows.
- **Profiles & Data Isolation** — platform-native data directories, configurable
  per-profile.
- **Headless Mode** — for CI and integration testing, including in-process `Call` of bindings.
- **Sessions** — open the cookie jar without a window, or `Login` until a cookie appears.
- **Virtual host** — serve `embed.FS` or an `http.Handler` on `*.localhost` (a secure context).
- **Events, policy, and single instance** — publish to the page, classify navigations, and forward deep links to the process that already owns the profile.
- **Cross-Platform** — macOS (WKWebView), Windows (WebView2), Linux (WebKitGTK).

## Requirements

| Platform | Requirements |
|----------|-------------|
| macOS | Xcode Command Line Tools (Cocoa, WebKit frameworks) |
| Windows | WebView2 Runtime (auto-installed on modern Windows) |
| Linux | `libgtk-3-dev`, `libwebkit2gtk-4.0-dev` |

## Installation

```bash
go get github.com/tituscheng/webviewgo
```

## Quick Start

```go
package main

import (
    "log"
    "github.com/tituscheng/webviewgo/pkg/webview"
)

func main() {
    wv, err := webview.New(webview.Options{
        Title:     "Hello",
        Width:     1024,
        Height:    768,
        Resizable: true,
    })
    if err != nil {
        log.Fatal(err)
    }
    defer wv.Destroy()

    wv.Navigate("https://go.dev")
    wv.Run()
}
```

> `AppName` is auto-derived from the executable name when omitted.

## Examples

```bash
go run examples/basic/main.go          # Minimal webview
go run examples/cookies/main.go        # Cookie storage & session isolation
go run examples/js-interop/main.go     # Go ↔ JS binding
go run examples/custom-protocol/main.go # Custom URL scheme handler
```

## Data Directory

By default, the library resolves data directories using platform-native conventions:

- **Windows**: `%LOCALAPPDATA%\<AppName>\profiles\<Profile>\`
- **macOS**: `~/Library/Application Support/<AppName>/profiles/<Profile>/`
- **Linux**: `~/.local/share/<AppName>/profiles/<Profile>/`

Override with `WEBVIEW_DATA_DIR` or `Options.DataDir`.

## Cookies & Sessions

```go
wv, _ := webview.New(webview.Options{AppName: "myapp"})
cm := wv.CookieManager()

cm.SetCookie(webview.Cookie{
    Name:    "token",
    Value:   "abc",
    Domain:  "example.com",
    Path:    "/",
    Expires: time.Now().Add(24 * time.Hour),
})
```

## JS Interop

Basic usage with automatic JSON marshaling and reflection:

```go
wv.Bind("add", func(a, b int) (int, error) {
    return a + b, nil
})
```

JavaScript receives a Promise:

```js
const result = await window.add(2, 3);
```

For hot paths, use `BindRaw` to bypass reflection and the standard JSON layer (you control serialization):

```go
wv.BindRaw("fastPath", func(args json.RawMessage) (json.RawMessage, error) {
    // e.g. use jsoniter, msgpack, or a binary protocol
})
```

> **Performance note**: The default `Bind` path uses reflection and one main-thread evaluation per response. `BindRaw` combined with the library’s internal batched response pump significantly reduces overhead for high-frequency messaging.

## Session login

```go
sess, err := webview.OpenSession(webview.SessionOptions{AppName: "myapp"})
if err != nil {
    log.Fatal(err)
}
defer sess.Close()

err = sess.Login(ctx, "https://example.com/login", webview.UntilCookie("sid"))
client := &http.Client{Jar: sess.Jar()}
```

`Login` closes the window when the predicate matches. Call it from the main goroutine; it runs the platform event loop on that goroutine. Cookies set by the page are written into the same SQLite jar. A session returned by `App.Session` borrows the app database, so `Close` on it does not shut the jar.

## Virtual host and events

```go
wv, err := webview.New(webview.Options{
    AppName:     "myapp",
    VirtualHost: "app.localhost",
    Root:        os.DirFS("ui"),
})
wv.Navigate(wv.VirtualURL())
wv.Events().On("ready", func(payload json.RawMessage) {})
_ = wv.Events().Publish("tick", 1)
```

Page script listens with `window.__webviewgo.on("tick", fn)` and emits with `window.__webviewgo.emit("ready", payload)`.

## One process per profile

```go
app, err := webview.NewApp(webview.Options{
    AppName:        "myapp",
    SingleInstance: true,
    LaunchURL:      os.Args[1], // optional
    OnOpenURL: func(u *url.URL) {
        // focus the existing window and route u
    },
})
```

A second launch returns `webview.ErrAlreadyRunning` after forwarding `LaunchURL`. Register the OS URL scheme in the app bundle; the library delivers it to the primary process.

## Headless Testing

```go
wv, _ := webview.New(webview.Options{Headless: true})
```

## Platform Matrix

See [`docs/PLATFORM_MATRIX.md`](docs/PLATFORM_MATRIX.md) for the full feature-by-platform breakdown.

## Migration from webview/webview_go

See `pkg/webview/compat/` for a drop-in replacement API, or read `MIGRATION.md`.

## License

MIT
