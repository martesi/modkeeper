//go:build !js || !wasm

package main

import (
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/internal/testnetwork"
)

func TestWASMContractHostUsesLoopbackOnlyBackendPolicy(t *testing.T) {
	t.Setenv(testnetwork.PolicyEnv, "")
	if err := verifyBackendForgeNetworkPolicy(filepath.Join(t.TempDir(), "config.toml")); err != nil {
		t.Fatal(err)
	}
}

func TestWASMContractHostProbeFailsClosedWithoutNetworkBuildTag(t *testing.T) {
	if wasmContractHostNetworkPolicyTagged {
		t.Skip("the network policy build tag is active")
	}
	if err := runHostNetworkPolicyProbe(); err == nil || err.Error() != "WASM contract host requires the modkeeper_test_network build tag" {
		t.Fatalf("untagged host probe error = %v, want a build-tag rejection", err)
	}
}
