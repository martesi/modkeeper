//go:build e2e && !server

package main

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestForgeEndpointHandoffCleanupFailsClosedWhenRootReadinessIsUnobserved(t *testing.T) {
	for _, mode := range []string{
		forgeEndpointFailureTestError,
		forgeEndpointFailureTestFatal,
		forgeEndpointFailurePanic,
	} {
		t.Run(mode, func(t *testing.T) {
			root := newPrivateE2ERoot(t, "modkeeper-forge-endpoint-cleanup-")
			if err := preflightForgeEndpointHandoffRoot(root); err != nil {
				t.Fatalf("preflight controlled-child Forge endpoint sandbox: %v", err)
			}
			proof := make([]byte, 16)
			if _, err := rand.Read(proof); err != nil {
				t.Fatal(err)
			}
			nonce := hex.EncodeToString(proof)
			if err := os.WriteFile(filepath.Join(root, forgeEndpointHandoffMarker), []byte(nonce), 0600); err != nil {
				t.Fatalf("write controlled-child sandbox marker: %v", err)
			}
			if err := createForgeEndpointHandoffEnvironment(root); err != nil {
				t.Fatalf("create controlled-child isolated environment: %v", err)
			}

			// These modes fail before observing root readiness. They exercise the
			// process-cleanup boundary without blocking or simulating a Settings save.
			output, err, timedOut := runForgeEndpointHandoffChildProcess(
				t, root, nonce, 15*time.Second, mode,
				forgeEndpointAEnv+"=http://127.0.0.1:1",
				forgeEndpointBEnv+"=http://127.0.0.1:2",
			)
			if timedOut {
				t.Fatalf("controlled Forge endpoint child exceeded its 15-second bound: %s", output)
			}
			if err == nil {
				t.Fatalf("controlled Forge endpoint child unexpectedly succeeded: %s", output)
			}
			if !strings.Contains(string(output), "forge-endpoint phase=registry-hook-published-root-initialization-incomplete") {
				t.Fatalf("child did not hold root initialization after Registry state publication: %v\n%s", err, output)
			}
			if !strings.Contains(string(output), "forge-endpoint cleanup phase=root-initialization failed; exiting before fixture cleanup") {
				t.Fatalf("child did not fail closed on unobserved root readiness: %v\n%s", err, output)
			}
			cleanupMarker := filepath.Join(root, forgeEndpointHandoffCleanupMarker)
			if _, err := os.Lstat(cleanupMarker); !os.IsNotExist(err) {
				t.Fatalf("fixture cleanup ran before the child failed closed: %q: %v", cleanupMarker, err)
			}
			if err := validateForgeEndpointHandoffMarker(root, nonce); err != nil {
				t.Fatalf("parent-owned sandbox after child exit and reap: %v", err)
			}
		})
	}
}
