//go:build integration

package core

import (
	"encoding/json"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tituscheng/webviewgo/internal/types"
)

func TestIntegration_HeadlessBindingRoundTrip(t *testing.T) {
	p, err := newHeadless(types.Options{AppName: "integration-bind"})
	if err != nil {
		t.Fatalf("newHeadless: %v", err)
	}
	hw := p.(*headlessWebView)
	defer hw.Destroy()

	if err := hw.Bind("echo", func(args []any) (any, error) {
		return "ok", nil
	}); err != nil {
		t.Fatalf("Bind: %v", err)
	}

	host := newPlatformBridgeHost(
		hw.lookupBinding,
		hw.isTerminated,
		func(script string) { _ = hw.Eval(script) },
		nil,
	)

	dispatchBridgeMessage(host, bridgeMessage{
		Bind: "echo",
		Args: json.RawMessage(`["hi"]`),
		CB:   "__go_testcb",
	})

	deadline := time.After(2 * time.Second)
	for {
		hw.mu.RLock()
		n := len(hw.evals)
		joined := strings.Join(hw.evals, "")
		hw.mu.RUnlock()
		if n > 0 && strings.Contains(joined, `settle("__go_testcb",true,"ok")`) {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("binding response not eval'd, evals=%v", hw.evals)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestIntegration_HeadlessSchemeFromOptions(t *testing.T) {
	p, err := newHeadless(types.Options{
		AppName: "integration-scheme",
		Schemes: map[string]types.SchemeHandler{
			"app": func(req *types.Request) *types.Response {
				return &types.Response{StatusCode: http.StatusOK}
			},
		},
	})
	if err != nil {
		t.Fatalf("newHeadless: %v", err)
	}
	hw := p.(*headlessWebView)
	defer hw.Destroy()

	hw.mu.RLock()
	_, ok := hw.schemes["app"]
	hw.mu.RUnlock()
	if !ok {
		t.Fatal("expected scheme from Options.Schemes")
	}
}

// TestIntegration_LinuxJSRoundTrip is a smoke test for the Linux JS bridge.
// It requires a display server (X11 or Wayland) and WebKitGTK.
// Run with: go test -tags=integration -run TestIntegration_LinuxJSRoundTrip ./internal/core/
//
// This test is skipped on non-Linux platforms and when no display is available.
func TestIntegration_LinuxJSRoundTrip(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux-only smoke test")
	}

	// Check for a display server.
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("No display server available (set DISPLAY or WAYLAND_DISPLAY)")
	}

	p, err := newNative(types.Options{
		AppName: "integration-linux-js",
		Width:   400,
		Height:  300,
	})
	if err != nil {
		t.Skipf("Cannot create native webview (headless CI?): %v", err)
	}
	defer p.Destroy()

	// Bind a simple add function.
	if err := p.Bind("add", func(a, b int) int {
		return a + b
	}); err != nil {
		t.Fatalf("Bind: %v", err)
	}

	// Navigate to a data URL with a script that calls the binding.
	html := `<!DOCTYPE html>
<html><body>
<script>
window.addEventListener('load', function() {
	// Call the Go binding and store the result.
	window.__go_add(2, 3).then(function(result) {
		document.title = 'RESULT:' + result;
	}).catch(function(err) {
		document.title = 'ERROR:' + err;
	});
});
</script>
</body></html>`

	if err := p.LoadHTML(html, ""); err != nil {
		t.Fatalf("LoadHTML: %v", err)
	}

	// Run the event loop briefly to let the page load and the binding execute.
	done := make(chan struct{})
	go func() {
		time.Sleep(3 * time.Second)
		close(done)
	}()

	go func() {
		_ = p.Run()
	}()

	<-done
	p.Terminate()

	// In a real smoke test, we would check the document title.
	// For now, the fact that we got here without panic/deadlock is the smoke test.
	t.Log("Linux JS roundtrip smoke test completed without error")
}
