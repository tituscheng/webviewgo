package webview

import (
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// virtualHost serves a page on a loopback port under a localhost name so the
// document is a secure context and can open WebSockets.
type virtualHost struct {
	URL    string
	host   string
	server *http.Server
}

func startVirtualHost(host string, root fs.FS, handler http.Handler) (*virtualHost, error) {
	canonical, ok := canonicalVirtualHost(host)
	if !ok {
		return nil, fmt.Errorf("webview: virtual host %q must be localhost, 127.0.0.1, or end in .localhost", host)
	}
	host = canonical
	var next http.Handler
	switch {
	case handler != nil:
		next = handler
	case root != nil:
		next = http.FileServer(http.FS(root))
	default:
		return nil, fmt.Errorf("webview: virtual host requires Handler or Root")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("webview: virtual host listen: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	vh := &virtualHost{
		URL:  fmt.Sprintf("http://%s:%d/", host, port),
		host: host,
	}
	vh.server = &http.Server{
		Handler:           vh.wrap(next),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = vh.server.Serve(ln) }()
	return vh, nil
}

func (v *virtualHost) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			got = h
		}
		if !strings.EqualFold(got, v.host) {
			http.Error(w, "misdirected request", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (v *virtualHost) Close() error {
	if v == nil || v.server == nil {
		return nil
	}
	return v.server.Close()
}

// canonicalVirtualHost accepts localhost, 127.0.0.1, or a dotted name whose
// last label is localhost. Characters that change the URL parser's host
// (#, ?, /, @, userinfo) are rejected, and the returned host is the one
// that will actually be loaded.
func canonicalVirtualHost(host string) (string, bool) {
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, " \t\r\n/#?@\\") {
		return "", false
	}
	u, err := url.Parse("http://" + host + "/")
	if err != nil || u.User != nil || u.Port() != "" || u.Hostname() == "" {
		return "", false
	}
	name := u.Hostname()
	if !strings.EqualFold(name, host) {
		return "", false
	}
	lower := strings.ToLower(name)
	if lower == "localhost" || lower == "127.0.0.1" {
		return lower, true
	}
	labels := strings.Split(lower, ".")
	if len(labels) < 2 || labels[len(labels)-1] != "localhost" {
		return "", false
	}
	for _, label := range labels[:len(labels)-1] {
		if !validDNSLabel(label) {
			return "", false
		}
	}
	return lower, true
}

func validDNSLabel(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-' && i > 0 && i < len(s)-1:
		default:
			return false
		}
	}
	return true
}
