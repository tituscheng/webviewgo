//go:build !darwin && !linux && !windows

package core

// RunOnMain runs fn on the caller. This process has no native UI loop.
func RunOnMain(fn func()) {
	if fn != nil {
		fn()
	}
}
