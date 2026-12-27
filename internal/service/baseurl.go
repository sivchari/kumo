package service

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"sync/atomic"
)

const (
	// DefaultHost is the address kumo binds to when nothing overrides it.
	DefaultHost = "0.0.0.0"
	// DefaultPort is the port kumo listens on when nothing overrides it.
	DefaultPort = 4566

	// EnvHost names the environment variable that overrides the bind host.
	EnvHost = "KUMO_HOST"
	// EnvPort names the environment variable that overrides the listen port.
	EnvPort = "KUMO_PORT"

	// loopbackHost is dialed when the server binds a wildcard address, which
	// is not a valid destination for an outgoing connection.
	loopbackHost = "localhost"

	baseURLScheme = "http"
)

// serverURL holds the base URL derived from the address the server actually
// listens on. It is nil until the server starts.
var serverURL atomic.Pointer[string]

// EnvListenAddress returns the bind host and port selected by KUMO_HOST and
// KUMO_PORT, falling back to DefaultHost and DefaultPort. An unparseable
// KUMO_PORT is ignored.
func EnvListenAddress() (string, int) {
	host := DefaultHost
	if v := os.Getenv(EnvHost); v != "" {
		host = v
	}

	port := DefaultPort

	if v := os.Getenv(EnvPort); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			port = p
		}
	}

	return host, port
}

// BaseURL returns the URL under which kumo reaches its own listener, such as
// "http://localhost:4566". Services use it for self-calls (Lambda invoke from
// API Gateway, queue URLs, and so on) and must call it at use time, not in
// init(): the flag-selected address is only known once the server starts.
//
// Before the server starts it falls back to KUMO_HOST / KUMO_PORT. A wildcard
// bind host (0.0.0.0, ::) is reported as localhost so the URL is dialable.
func BaseURL() string {
	if u := serverURL.Load(); u != nil {
		return *u
	}

	host, port := EnvListenAddress()

	return buildBaseURL(host, port)
}

// SetListenAddress records the "host:port" address the server listens on so
// that BaseURL reflects it. The server calls it once the listener is bound,
// which also resolves port 0 to the port the OS assigned.
func SetListenAddress(addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", addr, err)
	}

	port, err := strconv.Atoi(portStr)
	if err != nil {
		return fmt.Errorf("invalid listen port in %q: %w", addr, err)
	}

	u := buildBaseURL(host, port)
	serverURL.Store(&u)

	return nil
}

func buildBaseURL(host string, port int) string {
	if isWildcardHost(host) {
		host = loopbackHost
	}

	u := url.URL{Scheme: baseURLScheme, Host: net.JoinHostPort(host, strconv.Itoa(port))}

	return u.String()
}

func isWildcardHost(host string) bool {
	if host == "" {
		return true
	}

	ip, err := netip.ParseAddr(host)

	return err == nil && ip.IsUnspecified()
}
