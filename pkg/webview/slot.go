package webview

import (
	"fmt"
	"runtime"
	"sync/atomic"
)

// singleNativeWindow is true on platforms whose backend rejects a second
// native webview. Tests flip it to exercise the guard on any GOOS.
var singleNativeWindow = runtime.GOOS == "windows"

var nativeWindows atomic.Int32

// acquireNativeWindow reserves the process-wide native window. Headless
// windows do not take the slot. The returned function releases it.
func acquireNativeWindow(headless bool) (func(), error) {
	if headless || !singleNativeWindow {
		return func() {}, nil
	}
	if !nativeWindows.CompareAndSwap(0, 1) {
		return nil, fmt.Errorf("webview: only one window is supported per process on windows")
	}
	return func() { nativeWindows.Store(0) }, nil
}
