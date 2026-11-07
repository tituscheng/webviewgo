package core

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
)

// OpenExternal opens rawURL with the operating system handler.
// The URL is one argument and is not passed through a shell.
func OpenExternal(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("webview: open external: %w", err)
	}
	switch u.Scheme {
	case "http", "https", "mailto", "tel":
	default:
		return fmt.Errorf("webview: open external: scheme %q is not allowed", u.Scheme)
	}

	var name string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		name, args = "open", []string{rawURL}
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", rawURL}
	default:
		name, args = "xdg-open", []string{rawURL}
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("webview: open external: %w", err)
	}
	return nil
}
