// Package testnetwork provides the loopback-only HTTP policy used by tests.
package testnetwork

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const (
	// PolicyEnv names the environment variable that controls the test policy.
	PolicyEnv = "MODKEEPER_TEST_NETWORK_POLICY"
	// PolicyLoopback restricts HTTP requests and dials to loopback destinations.
	PolicyLoopback = "loopback"
	// PolicyAllowExternal is a local-only opt-in; CI Go tests and tagged test builds ignore it.
	PolicyAllowExternal = "allow-external"
)

var (
	errPolicyURL  = errors.New("test network policy blocks non-loopback HTTP destinations")
	errPolicyDial = errors.New("test network policy blocks non-loopback dial targets")
	defaultMu     sync.Mutex
)

func init() {
	if mustEnforceLoopback() || (isGoTestBinary() && strings.TrimSpace(os.Getenv(PolicyEnv)) == "") {
		if err := os.Setenv(PolicyEnv, PolicyLoopback); err != nil {
			panic("enable default test network policy: " + err.Error())
		}
	}
	if Enabled() {
		http.DefaultTransport = LoopbackOnlyTransport(http.DefaultTransport)
	}
}

// ActivateForTest enables the policy for this process and its children unless
// an explicit local opt-in is active. CI and tagged builds always enforce it.
func ActivateForTest() error {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	if !mustEnforceLoopback() && strings.EqualFold(strings.TrimSpace(os.Getenv(PolicyEnv)), PolicyAllowExternal) {
		return nil
	}
	if err := os.Setenv(PolicyEnv, PolicyLoopback); err != nil {
		return err
	}
	http.DefaultTransport = LoopbackOnlyTransport(http.DefaultTransport)
	return nil
}

// Enabled reports whether strict policy is active. Go test binaries default to
// loopback; CI Go tests and tagged test builds cannot opt out, and external test
// traffic requires an explicit local opt-in.
func Enabled() bool {
	if mustEnforceLoopback() {
		return true
	}
	policy := strings.TrimSpace(os.Getenv(PolicyEnv))
	if strings.EqualFold(policy, PolicyAllowExternal) {
		return false
	}
	return policy != "" || isGoTestBinary()
}

func mustEnforceLoopback() bool {
	return forceEnabled || (isCI() && isGoTestBinary())
}

func isCI() bool {
	value := strings.TrimSpace(os.Getenv("CI"))
	return value != "" && value != "0" && !strings.EqualFold(value, "false")
}

func isGoTestBinary() bool {
	name := strings.ToLower(filepath.Base(os.Args[0]))
	return strings.HasSuffix(name, ".test") || strings.HasSuffix(name, ".test.exe")
}

// LoopbackOnlyTransport clones a standard transport and removes proxy and
// custom-dial hooks before applying URL and dial-address checks.
func LoopbackOnlyTransport(base http.RoundTripper) http.RoundTripper {
	if guarded, ok := base.(*loopbackTransport); ok {
		return guarded
	}
	transport, ok := base.(*http.Transport)
	if !ok {
		return rejectTransport{}
	}
	return newLoopbackTransport(transport, (&net.Dialer{}).DialContext)
}

type loopbackTransport struct {
	transport *http.Transport
}

func newLoopbackTransport(base *http.Transport, dial func(context.Context, string, string) (net.Conn, error)) *loopbackTransport {
	transport := base.Clone()
	transport.Proxy = nil
	transport.Dial = nil
	transport.DialTLS = nil
	transport.DialTLSContext = nil
	transport.TLSNextProto = nil
	if runtime.GOOS != "js" {
		transport.DialContext = loopbackDialer(dial)
	}
	return &loopbackTransport{transport: transport}
}

func (t *loopbackTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if !loopbackURL(request.URL) {
		return nil, errPolicyURL
	}
	if runtime.GOOS == "js" {
		// Browser fetch follows redirects before Go can validate the next URL.
		request = request.Clone(request.Context())
		if request.Header == nil {
			request.Header = make(http.Header)
		}
		request.Header.Set("js.fetch:redirect", "error")
	}
	return t.transport.RoundTrip(request)
}

func (t *loopbackTransport) CloseIdleConnections() {
	t.transport.CloseIdleConnections()
}

type rejectTransport struct{}

func (rejectTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("test network policy requires a standard HTTP transport")
}

func loopbackURL(u *url.URL) bool {
	if u == nil || u.User != nil || u.Opaque != "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return loopbackHost(u.Hostname())
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func loopbackDialer(dial func(context.Context, string, string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" && network != "tcp4" && network != "tcp6" {
			return nil, errPolicyDial
		}
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, errPolicyDial
		}
		if ip := net.ParseIP(host); ip != nil {
			if !ip.IsLoopback() {
				return nil, errPolicyDial
			}
			return dial(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		if !strings.EqualFold(host, "localhost") {
			return nil, errPolicyDial
		}

		candidates := []string{"127.0.0.1", "::1"}
		if network == "tcp4" {
			candidates = candidates[:1]
		} else if network == "tcp6" {
			candidates = candidates[1:]
		}
		var lastErr error
		for _, candidate := range candidates {
			connection, err := dial(ctx, network, net.JoinHostPort(candidate, port))
			if err == nil {
				return connection, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
		}
		return nil, lastErr
	}
}
