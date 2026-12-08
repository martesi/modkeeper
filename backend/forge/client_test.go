package forge

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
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
