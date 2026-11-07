package core

import (
	"sync"
	"sync/atomic"
)

// mainLoopRunning is set by a platform Run while the native event loop is
// draining the main queue. RunOnMain uses it to decide whether a callback can
// be queued onto that loop.
var mainLoopRunning atomic.Bool

func noteMainLoop(running bool) { mainLoopRunning.Store(running) }

var (
	mainSeq atomic.Uintptr
	mainFns sync.Map
)

func parkMain(fn func()) uintptr {
	id := mainSeq.Add(1)
	mainFns.Store(id, fn)
	return id
}

func callMainToken(token uintptr) {
	v, ok := mainFns.LoadAndDelete(token)
	if !ok {
		return
	}
	fn, _ := v.(func())
	if fn != nil {
		fn()
	}
}
