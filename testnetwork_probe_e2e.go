//go:build e2e && modkeeper_test_network && !server && !js && !wasm

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/internal/testnetwork"
)

const (
	nativeNetworkProbeEnv        = "MODKEEPER_NATIVE_E2E_NETWORK_PROBE"
	nativeNetworkProbeFixtureEnv = "MODKEEPER_NATIVE_E2E_NETWORK_PROBE_FIXTURE"
)

func runNativeTestNetworkProbe() (bool, error) {
	if os.Getenv(nativeNetworkProbeEnv) != "1" {
		return false, nil
	}
	if !testnetwork.Enabled() || os.Getenv(testnetwork.PolicyEnv) != testnetwork.PolicyLoopback {
		return true, fmt.Errorf("native test-network build did not activate the loopback policy")
	}

	fixtureURL := os.Getenv(nativeNetworkProbeFixtureEnv)
	parsedFixture, err := url.Parse(fixtureURL)
	if err != nil || parsedFixture.Scheme != "http" || parsedFixture.User != nil || parsedFixture.Host == "" {
		return true, fmt.Errorf("invalid local Forge fixture URL %q", fixtureURL)
	}
	fixtureIP := net.ParseIP(parsedFixture.Hostname())
	if fixtureIP == nil || !fixtureIP.IsLoopback() {
		return true, fmt.Errorf("Forge fixture host %q is not numeric loopback", parsedFixture.Hostname())
	}

	configDir, err := os.MkdirTemp("", "modkeeper-native-network-probe-")
	if err != nil {
		return true, fmt.Errorf("create isolated backend config root: %w", err)
	}
	defer os.RemoveAll(configDir)
	app := backend.NewAppAt(filepath.Join(configDir, "config.toml"))
	if app.InitErr != nil {
		return true, fmt.Errorf("create isolated backend: %w", app.InitErr)
	}
	if app.Forge == nil || app.Forge.Client == nil || app.Forge.Client.HTTP == nil {
		return true, fmt.Errorf("isolated backend has no Forge HTTP client")
	}
	app.Forge.Endpoint = nil
	app.Forge.BaseURL = forge.APIBase
	app.Forge.ActiveVersion = func() (string, error) { return "4.0.11", nil }
	probe := &nativeForgeTransportProbe{}
	app.Forge.Client.HTTP.Transport = probe.transport()
	if _, err := app.Forge.Search("inert native child policy proof", 1, 1, 20); err == nil || !strings.Contains(err.Error(), "test network policy") {
		return true, fmt.Errorf("default Forge endpoint error = %v, want loopback-only rejection", err)
	}
	if err := probe.assertUnused(); err != nil {
		return true, err
	}

	app.Forge.BaseURL = fixtureURL
	if _, err := app.Forge.Search("inert native child fixture proof", 1, 1, 20); err != nil {
		return true, fmt.Errorf("loopback Forge fixture request failed: %w", err)
	}
	if err := probe.assertUnused(); err != nil {
		return true, err
	}
	return true, nil
}

type nativeForgeTransportProbe struct {
	proxyCalls atomic.Int32
	dialCalls  atomic.Int32
}

func (p *nativeForgeTransportProbe) transport() *http.Transport {
	return &http.Transport{
		Proxy: func(*http.Request) (*url.URL, error) {
			p.proxyCalls.Add(1)
			return nil, nil
		},
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			p.dialCalls.Add(1)
			return nil, fmt.Errorf("inert native child Forge dial hook reached")
		},
	}
}

func (p *nativeForgeTransportProbe) assertUnused() error {
	if calls := p.proxyCalls.Load(); calls != 0 {
		return fmt.Errorf("native child Forge proxy hook ran %d times, want zero", calls)
	}
	if calls := p.dialCalls.Load(); calls != 0 {
		return fmt.Errorf("native child Forge dial hook ran %d times, want zero", calls)
	}
	return nil
}
