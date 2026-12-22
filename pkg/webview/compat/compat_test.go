package compat

import (
	"runtime"
	"testing"

	"github.com/tituscheng/webviewgo/pkg/webview"
)

func TestCompatAliases(t *testing.T) {
	// Verify that type aliases and constants are correctly exported.
	var _ webview.WebView = (WebView)(nil)
	var _ Hint = HintNone
	_ = webview.DialogCancel
	_ = webview.DialogButtonsOK
}

func TestHintConstants(t *testing.T) {
	tests := []struct {
		name     string
		hint     Hint
		expected webview.Hint
	}{
		{"HintNone", HintNone, webview.HintNone},
		{"HintMin", HintMin, webview.HintMin},
		{"HintMax", HintMax, webview.HintMax},
		{"HintFixed", HintFixed, webview.HintFixed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.hint != tt.expected {
				t.Errorf("Hint constant mismatch: got %v, want %v", tt.hint, tt.expected)
			}
		})
	}
}

func TestNewE_HeadlessMode(t *testing.T) {
	// Skip on darwin — native webview creation requires the main thread,
	// which is not available from a test goroutine. AppKit will crash.
	if runtime.GOOS == "darwin" {
		t.Skip("Native webview creation from test goroutine crashes on macOS (requires main thread)")
	}

	// NewE should return an error instead of panicking.
	// In headless/CI mode, webview.New may fail — we verify the error path.
	wv, err := NewE(false)
	if err != nil {
		// Expected in headless environments — verify it's a proper error, not a panic.
		if wv != nil {
			t.Error("Expected nil WebView on error")
		}
		return
	}

	// If we get here, we're on a platform with a display.
	if wv == nil {
		t.Fatal("Expected non-nil WebView on success")
	}
	defer wv.Destroy()
}

func TestErrorReturningVariants(t *testing.T) {
	// Verify that all *E variants exist and have the correct signatures.
	// This is a compile-time check — if the signatures are wrong, this won't build.
	var _ func(bool) (WebView, error) = NewE
	var _ func(WebView) error = DestroyE
	var _ func(WebView) error = RunE
	var _ func(WebView, string) error = NavigateE
	var _ func(WebView, string) error = EvalE
	var _ func(WebView, string) error = InitE
}

func TestPanickingVariantsDelegateToE(t *testing.T) {
	// The panicking variants should delegate to the *E variants.
	// We can't easily test the panic path without a real webview,
	// but we verify the functions exist and have correct signatures.
	var _ func(bool) WebView = New
	var _ func(WebView) = Destroy
	var _ func(WebView) = Run
	var _ func(WebView) = Terminate
	var _ func(WebView, string) = Navigate
	var _ func(WebView, string) = SetTitle
	var _ func(WebView, int, int, Hint) = SetSize
	var _ func(WebView, string, any) error = Bind
	var _ func(WebView, string) = Eval
	var _ func(WebView, string) = Init
}
