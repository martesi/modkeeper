package forge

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
	"time"

	"github.com/martes/modkeeper/internal/testnetwork"
)

func TestForgeClientDefaultsToLoopbackPolicyWithoutEnvironment(t *testing.T) {
	t.Setenv(testnetwork.PolicyEnv, "")
	var dialCalls atomic.Int32
	client := NewClient()
	client.HTTP.Transport = &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			dialCalls.Add(1)
			return nil, errors.New("custom dial hook reached")
		},
	}
	if _, err := client.Get("https://192.0.2.8/api/v0/mods"); err == nil || !strings.Contains(err.Error(), "test network policy") {
		t.Fatalf("direct Forge request error = %v, want default loopback-only rejection", err)
	}
	if dialCalls.Load() != 0 {
		t.Fatalf("external Forge request reached custom dial hook %d times", dialCalls.Load())
	}
}

func TestForgeDefaultServiceEndpointIsBlockedBeforeProxyOrDial(t *testing.T) {
	t.Setenv(testnetwork.PolicyEnv, "")
	assertForgeDefaultEndpointBlocked(t)
}

func TestForgeDefaultEndpointChildUsesExplicitLoopbackPolicy(t *testing.T) {
	const marker = "MODKEEPER_TESTNETWORK_FORGE_CHILD"
	if os.Getenv(marker) == "1" {
		if os.Getenv(testnetwork.PolicyEnv) != testnetwork.PolicyLoopback || os.Getenv("CI") != "" {
			t.Fatalf("child environment policy=%q CI=%q, want explicit loopback and no CI", os.Getenv(testnetwork.PolicyEnv), os.Getenv("CI"))
		}
		assertForgeDefaultEndpointBlocked(t)
		return
	}

	command := exec.Command(os.Args[0], "-test.run=^TestForgeDefaultEndpointChildUsesExplicitLoopbackPolicy$")
	command.Env = forgeChildEnvironment(os.Environ(), marker)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Forge child process failed before completing its inert request: %v\n%s", err, output)
	}
}

func TestForgeRedirectToDefaultEndpointIsBlockedBeforeProxyOrDial(t *testing.T) {
	t.Setenv(testnetwork.PolicyEnv, "")
	var sourceHits atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sourceHits.Add(1)
		http.Redirect(w, r, APIBase+"/mods", http.StatusFound)
	}))
	defer source.Close()

	probe := &forgeTransportProbe{}
	client := NewClient()
	client.HTTP.Transport = probe.transport()
	if _, err := client.Get(source.URL); err == nil || !strings.Contains(err.Error(), "test network policy") {
		t.Fatalf("redirect to the default Forge endpoint error = %v, want policy rejection", err)
	}
	if sourceHits.Load() != 1 {
		t.Fatalf("loopback redirect source received %d requests, want one", sourceHits.Load())
	}
	probe.assertUnused(t)
}

func assertForgeDefaultEndpointBlocked(t *testing.T) {
	t.Helper()
	if !testnetwork.Enabled() {
		t.Fatal("test network policy is disabled")
	}
	probe := &forgeTransportProbe{}
	client := NewClient()
	client.HTTP.Transport = probe.transport()
	service := NewService(client, func() (string, error) { return "4.0.11", nil })
	if _, err := service.Search("inert default endpoint check", 1, 1, 20); err == nil || !strings.Contains(err.Error(), "test network policy") {
		t.Fatalf("default Forge service endpoint error = %v, want policy rejection", err)
	}

	var fixtureHits atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fixtureHits.Add(1)
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer fixture.Close()
	service.BaseURL = fixture.URL
	if _, err := service.Search("loopback fixture", 1, 1, 20); err != nil {
		t.Fatalf("loopback Forge fixture request failed under the policy: %v", err)
	}
	if fixtureHits.Load() != 2 {
		t.Fatalf("loopback Forge fixture received %d requests, want mods and addons", fixtureHits.Load())
	}
	probe.assertUnused(t)
}

type forgeTransportProbe struct {
	proxyCalls atomic.Int32
	dialCalls  atomic.Int32
}

func (p *forgeTransportProbe) transport() *http.Transport {
	return &http.Transport{
		Proxy: func(*http.Request) (*url.URL, error) {
			p.proxyCalls.Add(1)
			return nil, nil
		},
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			p.dialCalls.Add(1)
			return nil, errors.New("inert Forge test dial hook reached")
		},
	}
}

func (p *forgeTransportProbe) assertUnused(t *testing.T) {
	t.Helper()
	if calls := p.proxyCalls.Load(); calls != 0 {
		t.Fatalf("Forge proxy hook ran %d times, want zero", calls)
	}
	if calls := p.dialCalls.Load(); calls != 0 {
		t.Fatalf("Forge dial hook ran %d times, want zero", calls)
	}
}

func forgeChildEnvironment(parent []string, marker string) []string {
	environment := make([]string, 0, len(parent)+2)
	for _, entry := range parent {
		key, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(key, testnetwork.PolicyEnv) || strings.EqualFold(key, "CI") || key == marker {
			continue
		}
		environment = append(environment, entry)
	}
	return append(environment, testnetwork.PolicyEnv+"="+testnetwork.PolicyLoopback, marker+"=1")
}

func TestRejectsUnsafeRedirectSchemesAndLimitsHops(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "file:///etc/passwd", 302) }))
	defer server.Close()
	c := NewClient()
	if _, err := c.Get(server.URL); err == nil {
		t.Fatal("unsafe redirect accepted")
	}
}

func TestCachedJSONServesStaleOnFailureOnly(t *testing.T) {
	var fail bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			http.Error(w, "offline", 500)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := NewClient()
	body, stale, err := c.CachedJSON(srv.URL)
	if err != nil || stale || !strings.Contains(string(body), `"ok"`) {
		t.Fatalf("initial: %s %v %v", body, stale, err)
	}
	c.mu.Lock()
	entry := c.cache[srv.URL]
	entry.StoredAt = time.Now().Add(-48 * time.Hour)
	c.cache[srv.URL] = entry
	c.mu.Unlock()
	fail = true
	body, stale, err = c.CachedJSON(srv.URL)
	if err != nil || !stale || !strings.Contains(string(body), `"ok"`) {
		t.Fatalf("stale fallback: %s %v %v", body, stale, err)
	}
}

func TestRateLimitRetryAfterBlocksRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "60"); w.WriteHeader(429) }))
	defer srv.Close()
	c := NewClient()
	if _, err := c.Get(srv.URL); err == nil {
		t.Fatal("429 should fail")
	}
	if _, err := c.Get(srv.URL); err == nil || !strings.Contains(err.Error(), "retry") {
		t.Fatalf("expected blocked retry, got %v", err)
	}
}
