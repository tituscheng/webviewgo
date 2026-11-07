package webview

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tituscheng/webviewgo/internal/core"
)

// errLockHeld means another process published the lock between our check and
// our create. The caller forwards to that process instead of starting.
var errLockHeld = errors.New("webview: instance lock held")

// Instance is the primary process for a profile directory.
type Instance struct {
	ln       net.Listener
	lockPath string
	port     int
	token    string
}

// AcquireInstance becomes the primary process for dir, or forwards launchURL
// to the process that already holds the lock and returns ErrAlreadyRunning.
// The lock file stores the port and a random token. A forward is accepted
// only after the primary acks that token, so a reused localhost port is not
// treated as this app.
func AcquireInstance(dir, launchURL string, onURL func(string)) (*Instance, error) {
	if strings.ContainsAny(launchURL, "\r\n") {
		return nil, fmt.Errorf("webview: launch url contains a newline")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("webview: instance directory: %w", err)
	}
	lockPath := filepath.Join(dir, "instance.lock")

	for attempt := 0; attempt < 5; attempt++ {
		forwarded, err := tryForward(lockPath, launchURL)
		if err != nil {
			return nil, err
		}
		if forwarded {
			return nil, ErrAlreadyRunning
		}

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, fmt.Errorf("webview: instance listen: %w", err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		token, err := newInstanceToken()
		if err != nil {
			_ = ln.Close()
			return nil, err
		}
		if err := publishLock(lockPath, port, token); err != nil {
			_ = ln.Close()
			if errors.Is(err, errLockHeld) {
				continue
			}
			return nil, err
		}
		inst := &Instance{ln: ln, lockPath: lockPath, port: port, token: token}
		go inst.accept(onURL)
		invokeOpen(onURL, launchURL)
		return inst, nil
	}
	return nil, fmt.Errorf("webview: instance lock: busy")
}

func newInstanceToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("webview: instance token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// publishLock writes port and token to a temp file, fsyncs it, and publishes
// it with an exclusive create so a lock another process just created is left
// in place.
func publishLock(lockPath string, port int, token string) error {
	dir := filepath.Dir(lockPath)
	tmp, err := os.CreateTemp(dir, ".instance-*")
	if err != nil {
		return fmt.Errorf("webview: instance lock temp: %w", err)
	}
	tmpName := tmp.Name()
	removeTmp := true
	defer func() {
		if removeTmp {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("webview: instance lock mode: %w", err)
	}
	if _, err := fmt.Fprintf(tmp, "%d %s\n", port, token); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("webview: instance lock write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("webview: instance lock sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("webview: instance lock close: %w", err)
	}

	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return errLockHeld
		}
		return fmt.Errorf("webview: instance lock: %w", err)
	}
	_ = f.Close()
	if err := os.Rename(tmpName, lockPath); err != nil {
		return fmt.Errorf("webview: instance lock rename: %w", err)
	}
	removeTmp = false
	return nil
}

func tryForward(lockPath, launchURL string) (bool, error) {
	for i := 0; i < 8; i++ {
		data, err := os.ReadFile(lockPath)
		if err != nil {
			if os.IsNotExist(err) {
				return false, nil
			}
			return false, fmt.Errorf("webview: read instance lock: %w", err)
		}
		port, token, ok := parseLock(data)
		if !ok {
			time.Sleep(25 * time.Millisecond)
			continue
		}
		acked, err := forwardTo(port, token, launchURL)
		if err == nil && acked {
			return true, nil
		}
		if err == nil && !acked {
			if staleLock(lockPath) {
				_ = os.Remove(lockPath)
			}
			return false, nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	if staleLock(lockPath) {
		_ = os.Remove(lockPath)
	}
	return false, nil
}

func parseLock(data []byte) (int, string, bool) {
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		return 0, "", false
	}
	port, err := strconv.Atoi(fields[0])
	if err != nil || port <= 0 || port > 65535 {
		return 0, "", false
	}
	token := fields[1]
	if len(token) < 16 {
		return 0, "", false
	}
	return port, token, true
}

func staleLock(path string) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	return time.Since(st.ModTime()) > time.Second
}

func forwardTo(port int, token, launchURL string) (bool, error) {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := io.WriteString(conn, token+"\n"+launchURL+"\n"); err != nil {
		return false, fmt.Errorf("webview: forward launch url: %w", err)
	}
	buf := make([]byte, 3)
	if _, err := io.ReadFull(conn, buf); err != nil {
		return false, err
	}
	return string(buf) == "ok\n", nil
}

func (i *Instance) accept(onURL func(string)) {
	for {
		conn, err := i.ln.Accept()
		if err != nil {
			return
		}
		go i.handle(conn, onURL)
	}
}

func (i *Instance) handle(c net.Conn, onURL func(string)) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	r := bufio.NewReader(io.LimitReader(c, 8192))
	token, err := r.ReadString('\n')
	if err != nil {
		return
	}
	line, err := r.ReadString('\n')
	if err != nil && err != io.EOF {
		return
	}
	if strings.TrimSpace(token) != i.token {
		_, _ = io.WriteString(c, "no\n")
		return
	}
	if _, err := io.WriteString(c, "ok\n"); err != nil {
		return
	}
	invokeOpen(onURL, strings.TrimSpace(line))
}

// invokeOpen delivers a deep link. While a native event loop is running the
// callback is queued onto that loop, because Navigate and Eval touch AppKit,
// GTK, or the WebView2 UI thread.
func invokeOpen(onURL func(string), line string) {
	if onURL == nil || line == "" {
		return
	}
	core.RunOnMain(func() { onURL(line) })
}

// Close releases the listener and deletes the lock file when it still names
// this process.
func (i *Instance) Close() error {
	if i == nil {
		return nil
	}
	err := i.ln.Close()
	data, readErr := os.ReadFile(i.lockPath)
	if readErr == nil {
		port, token, ok := parseLock(data)
		if ok && port == i.port && token == i.token {
			if remErr := os.Remove(i.lockPath); remErr != nil && err == nil {
				err = remErr
			}
		}
	}
	return err
}
