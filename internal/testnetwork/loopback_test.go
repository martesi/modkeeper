package testnetwork

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGoTestBinaryDefaultsToLoopbackWithoutEnvironment(t *testing.T) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv(PolicyEnv)), PolicyAllowExternal) {
		t.Skip("explicit local opt-in disables the default test network policy")
	}
	if !isGoTestBinary() {
		t.Fatal("test process was not recognized as a Go test binary")
	}
	if !Enabled() {
		t.Fatalf("default test network policy is disabled for value %q", os.Getenv(PolicyEnv))
	}
}

func TestExplicitLocalOptInAllowsExternalTestRequests(t *testing.T) {
	if mustEnforceLoopback() {
		t.Skip("CI and tagged test artifacts cannot opt out of the loopback policy")
	}
	t.Setenv(PolicyEnv, PolicyAllowExternal)
	if Enabled() {
		t.Fatal("explicit allow-external test policy still enabled loopback restriction")
	}
}

func TestCIAndTaggedBuildsCannotOptOut(t *testing.T) {
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	t.Setenv("CI", "true")
	t.Setenv(PolicyEnv, PolicyAllowExternal)
	if !Enabled() {
		t.Fatal("CI test binary allowed the inherited allow-external policy")
	}
	if err := ActivateForTest(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(PolicyEnv); got != PolicyLoopback {
		t.Fatalf("enforced test policy = %q, want loopback", got)
	}
}

func TestTaggedBuildCannotOptOut(t *testing.T) {
	if !forceEnabled {
		t.Skip("test artifact build tag is not enabled")
	}
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	t.Setenv("CI", "")
	t.Setenv(PolicyEnv, PolicyAllowExternal)
	if !Enabled() {
		t.Fatal("test artifact build tag allowed the inherited allow-external policy")
	}
	if err := ActivateForTest(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(PolicyEnv); got != PolicyLoopback {
		t.Fatalf("tagged test policy = %q, want loopback", got)
	}
}

func TestUnknownPolicyValueFailsClosed(t *testing.T) {
	t.Setenv(PolicyEnv, "unexpected-value")
	if !Enabled() {
		t.Fatal("unknown test network policy value disabled the loopback restriction")
	}
}

func TestTestBinaryDefaultTransportAllowsLoopbackWithoutEnvironment(t *testing.T) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv(PolicyEnv)), PolicyAllowExternal) {
		t.Skip("explicit local opt-in disables the default test network policy")
	}
	t.Setenv(PolicyEnv, "")
	if _, ok := http.DefaultTransport.(*loopbackTransport); !ok {
		t.Fatalf("default transport type = %T, want loopback guard", http.DefaultTransport)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	response, err := http.Get(server.URL)
	if err != nil {
		t.Fatalf("default client rejected loopback fixture: %v", err)
	}
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("loopback fixture status = %d, want 204", response.StatusCode)
	}
	response.Body.Close()
}

func TestTestPolicyDefaultsInChildTestBinary(t *testing.T) {
	if os.Getenv("MODKEEPER_TESTNETWORK_CHILD") == "1" {
		if got := os.Getenv(PolicyEnv); got != PolicyLoopback {
			t.Fatalf("child test network policy = %q, want %q", got, PolicyLoopback)
		}
		return
	}

	command := exec.Command(os.Args[0], "-test.run=^TestTestPolicyDefaultsInChildTestBinary$")
	command.Env = append(environmentWithoutPolicy(os.Environ()), "MODKEEPER_TESTNETWORK_CHILD=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("child test process failed: %v\n%s", err, output)
	}
}

func TestCIStartupOverridesInheritedAllowExternal(t *testing.T) {
	assertChildStartsWithLoopback(t, "MODKEEPER_TESTNETWORK_CI_CHILD", "true")
}

func TestTaggedStartupOverridesInheritedAllowExternal(t *testing.T) {
	if !forceEnabled {
		t.Skip("test artifact build tag is not enabled")
	}
	assertChildStartsWithLoopback(t, "MODKEEPER_TESTNETWORK_TAGGED_CHILD", "")
}

func TestLocalOptInIsAppliedBeforeTestBinaryStartup(t *testing.T) {
	if mustEnforceLoopback() {
		t.Skip("local external opt-in is unavailable in CI and tagged test builds")
	}
	const marker = "MODKEEPER_TESTNETWORK_LOCAL_OPT_IN_CHILD"
	if os.Getenv(marker) == "1" {
		if got := os.Getenv(PolicyEnv); !strings.EqualFold(got, PolicyAllowExternal) {
			t.Fatalf("local child policy = %q, want allow-external", got)
		}
		if Enabled() {
			t.Fatal("local child enabled loopback policy despite explicit opt-in")
		}
		if _, ok := http.DefaultTransport.(*loopbackTransport); ok {
			t.Fatal("local opt-in child retained the loopback default transport")
		}
		return
	}

	t.Setenv("CI", "")
	command := exec.Command(os.Args[0], "-test.run=^TestLocalOptInIsAppliedBeforeTestBinaryStartup$")
	command.Env = append(environmentWithoutPolicy(os.Environ()), PolicyEnv+"="+PolicyAllowExternal, marker+"=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("local opt-in child process failed: %v\n%s", err, output)
	}
}

func assertChildStartsWithLoopback(t *testing.T, marker, ciValue string) {
	t.Helper()
	if os.Getenv(marker) == "1" {
		if got := os.Getenv(PolicyEnv); got != PolicyLoopback {
			t.Fatalf("child startup policy = %q, want loopback", got)
		}
		if !Enabled() {
			t.Fatal("child startup did not enforce the loopback policy")
		}
		return
	}

	t.Setenv("CI", ciValue)
	command := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	command.Env = append(environmentWithoutPolicy(os.Environ()), PolicyEnv+"="+PolicyAllowExternal, marker+"=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("child test process failed: %v\n%s", err, output)
	}
}

func environmentWithoutPolicy(environment []string) []string {
	filtered := make([]string, 0, len(environment))
	for _, entry := range environment {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(key, PolicyEnv) {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

func TestActivateForTestGuardsDefaultHTTPClient(t *testing.T) {
	t.Setenv(PolicyEnv, "")
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })

	var proxyHits atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxyHits.Add(1) }))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("local fixture"))
	}))
	defer target.Close()
	http.DefaultTransport = &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return proxyURL, nil }}

	if err := ActivateForTest(); err != nil {
		t.Fatal(err)
	}
	response, err := http.Get(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("local fixture status = %d, want 200", response.StatusCode)
	}
	response.Body.Close()

	_, err = http.Get("http://192.0.2.8/metadata")
	if !errors.Is(err, errPolicyURL) {
		t.Fatalf("external default-client error = %v, want %v", err, errPolicyURL)
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("configured proxy received %d requests, want none", proxyHits.Load())
	}
}

func TestLoopbackTransportRejectsExternalURLBeforeDial(t *testing.T) {
	for _, raw := range []string{
		"https://192.0.2.8/api/v0/mods",
		"http://192.0.2.8/metadata",
		"file:///etc/passwd",
		"https://user:password@localhost/api",
		"http://localhost.evil.test/api",
	} {
		t.Run(raw, func(t *testing.T) {
			dialed := false
			transport := newLoopbackTransport(&http.Transport{}, func(context.Context, string, string) (net.Conn, error) {
				dialed = true
				return nil, errors.New("unexpected dial")
			})
			request, err := http.NewRequest(http.MethodGet, raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := transport.RoundTrip(request); !errors.Is(err, errPolicyURL) {
				t.Fatalf("invalid or external URL error = %v, want %v", err, errPolicyURL)
			}
			if dialed {
				t.Fatal("invalid or external URL reached the dialer")
			}
		})
	}
}

func TestLoopbackDialerRejectsExternalActualAddressBeforeDial(t *testing.T) {
	dialed := false
	transport := newLoopbackTransport(&http.Transport{}, func(context.Context, string, string) (net.Conn, error) {
		dialed = true
		return nil, errors.New("unexpected dial")
	})
	if _, err := transport.transport.DialContext(context.Background(), "tcp", "192.0.2.8:443"); !errors.Is(err, errPolicyDial) {
		t.Fatalf("external dial error = %v, want %v", err, errPolicyDial)
	}
	if dialed {
		t.Fatal("external dial address reached the dialer")
	}
}

func TestLoopbackDialerPinsLocalhostToLoopbackIPAddresses(t *testing.T) {
	var addresses []string
	transport := newLoopbackTransport(&http.Transport{}, func(_ context.Context, _, address string) (net.Conn, error) {
		addresses = append(addresses, address)
		return nil, errors.New("fixture has no listener")
	})
	if _, err := transport.transport.DialContext(context.Background(), "tcp", "localhost:8123"); err == nil {
		t.Fatal("dial unexpectedly succeeded without a fixture listener")
	}
	if len(addresses) != 2 {
		t.Fatalf("localhost dial targets = %v, want IPv4 and IPv6 loopback", addresses)
	}
	for _, address := range addresses {
		host, _, err := net.SplitHostPort(address)
		ip := net.ParseIP(host)
		if err != nil || ip == nil || !ip.IsLoopback() {
			t.Errorf("localhost dial target %q is not a loopback IP", address)
		}
	}
}

func TestLoopbackTransportDoesNotUseConfiguredProxyAndAllowsFixture(t *testing.T) {
	var proxyHits atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxyHits.Add(1) }))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("local fixture"))
	}))
	defer target.Close()
	transport := LoopbackOnlyTransport(&http.Transport{
		Proxy: func(*http.Request) (*url.URL, error) { return proxyURL, nil },
	})
	client := &http.Client{Transport: transport}
	response, err := client.Get(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("local fixture status = %d, want 200", response.StatusCode)
	}
	response.Body.Close()

	request, err := http.NewRequest(http.MethodGet, "http://forge.example/api/v0", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err = client.Do(request)
	if err == nil {
		if response != nil {
			response.Body.Close()
		}
		t.Fatal("external request was sent through the configured proxy")
	}
	if !strings.Contains(err.Error(), "test network policy") {
		t.Fatalf("external proxy error = %v, want policy rejection", err)
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("configured proxy received %d requests, want none", proxyHits.Load())
	}
}

func TestLoopbackTransportIgnoresCustomDialHook(t *testing.T) {
	var customDialCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	base := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		customDialCalls.Add(1)
		return nil, errors.New("custom dial hook should not run")
	}}
	client := &http.Client{Transport: LoopbackOnlyTransport(base)}
	response, err := client.Get(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if customDialCalls.Load() != 0 {
		t.Fatalf("custom dial hook ran %d times", customDialCalls.Load())
	}
}

func TestLoopbackTransportRejectsExternalRedirectWithoutDial(t *testing.T) {
	var sourceHits atomic.Int32
	var externalDials atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sourceHits.Add(1)
		http.Redirect(w, r, "https://192.0.2.8/mods/image.png", http.StatusFound)
	}))
	defer source.Close()

	dialer := (&net.Dialer{}).DialContext
	transport := newLoopbackTransport(&http.Transport{}, func(ctx context.Context, network, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err != nil || !loopbackHost(host) {
			externalDials.Add(1)
			return nil, errors.New("test dial blocked a non-loopback address")
		}
		return dialer(ctx, network, address)
	})
	client := &http.Client{Transport: transport}
	response, err := client.Get(source.URL)
	if err == nil {
		if response != nil {
			response.Body.Close()
		}
		t.Fatal("external redirect was followed")
	}
	if !strings.Contains(err.Error(), "test network policy") {
		t.Fatalf("external redirect error = %v, want policy rejection", err)
	}
	if sourceHits.Load() != 1 {
		t.Fatalf("loopback redirect source received %d requests, want 1", sourceHits.Load())
	}
	if externalDials.Load() != 0 {
		t.Fatalf("external redirect reached a dialer %d times", externalDials.Load())
	}
}

func TestLoopbackURLValidation(t *testing.T) {
	for _, raw := range []string{
		"https://192.0.2.8/api/v0",
		"http://192.0.2.8/metadata",
		"file:///etc/passwd",
		"https://user:password@localhost/api",
		"http://localhost.evil.test/api",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		if loopbackURL(u) {
			t.Errorf("loopbackURL(%q) = true, want false", raw)
		}
	}
	for _, raw := range []string{"http://127.0.0.1:8080/api", "https://[::1]:8443/api", "http://localhost/api"} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		if !loopbackURL(u) {
			t.Errorf("loopbackURL(%q) = false, want true", raw)
		}
	}
}
