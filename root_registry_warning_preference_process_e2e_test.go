//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newRegistryWarningPreferenceParentSandbox(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	markerPath := filepath.Join(root, registryWarningPreferenceMarker)
	if err := os.WriteFile(markerPath, []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(markerPath, 0600); err != nil {
		t.Fatal(err)
	}
	sentinelPath := filepath.Join(root, registryWarningPreferenceSentinelFile)
	if err := os.WriteFile(sentinelPath, []byte(registryWarningPreferenceSentinelContents), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sentinelPath, 0600); err != nil {
		t.Fatal(err)
	}
	return root, nonce
}

func runRegistryWarningPreferenceChild(t *testing.T, root, nonce string) {
	t.Helper()
	output, err, timedOut := runRegistryWarningPreferenceChildProcess(t, root, nonce, 90*time.Second, "")
	if timedOut {
		t.Fatalf("bounded Registry preference child exceeded 90 seconds\n%s", output)
	}
	if err != nil {
		t.Fatalf("production-root Registry preference child failed: %v\n%s", err, output)
	}
}

func runRegistryWarningPreferenceChildProcess(t *testing.T, root, nonce string, timeout time.Duration, failureMode string) ([]byte, error, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		return nil, err, false
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopRootRegistrySettingsWarningPreferenceInstallsLocalArchive$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case registryWarningPreferenceRootEnv, registryWarningPreferenceNonceEnv, registryWarningPreferenceFailureModeEnv,
			"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	for key, value := range registryWarningPreferenceIsolationEnvironment(root) {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	cmd.Env = append(cmd.Env, registryWarningPreferenceRootEnv+"="+root, registryWarningPreferenceNonceEnv+"="+nonce)
	if failureMode != "" {
		cmd.Env = append(cmd.Env, registryWarningPreferenceFailureModeEnv+"="+failureMode)
	}
	output, err := cmd.CombinedOutput()
	return output, err, ctx.Err() != nil
}

func TestRegistryWarningPreferenceCleanupFailsClosedWhenSecondRootInitializationIsPending(t *testing.T) {
	root, nonce := newRegistryWarningPreferenceParentSandbox(t)
	output, err, timedOut := runRegistryWarningPreferenceChildProcess(
		t, root, nonce, 60*time.Second, registryWarningPreferenceFailSecondRoot,
	)
	if timedOut {
		t.Fatalf("controlled second-root child exceeded its 60-second kill-and-reap bound\n%s", output)
	}
	if err == nil {
		t.Fatalf("controlled second-root child unexpectedly succeeded\n%s", output)
	}
	if !strings.Contains(string(output), "registry-warning-preference phase=first-root-real-save-completed-second-root-initialization-pending") {
		t.Fatalf("child did not complete the real first-root Settings save before holding root two: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "registry-warning-preference cleanup phase=root-readiness failed; exiting before fixture cleanup") {
		t.Fatalf("child did not fail closed on second-root readiness: %v\n%s", err, output)
	}
	cleanupMarker := filepath.Join(root, registryWarningPreferenceCleanupMarker)
	if _, err := os.Lstat(cleanupMarker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fixture cleanup ran before the child failed closed: %q: %v", cleanupMarker, err)
	}
	if err := verifyRegistryWarningPreferenceSentinel(root); err != nil {
		t.Fatalf("parent-owned sandbox after child exit and reap: %v", err)
	}
}

type registryWarningPreferenceRequest struct {
	Method string
	Path   string
	Query  string
}

func registryWarningPreferenceRequests(mu *sync.Mutex, requests *[]registryWarningPreferenceRequest) []registryWarningPreferenceRequest {
	mu.Lock()
	defer mu.Unlock()
	return append([]registryWarningPreferenceRequest(nil), (*requests)...)
}

func registryWarningPreferenceRequestPaths(requests []registryWarningPreferenceRequest) []string {
	paths := make([]string, 0, len(requests))
	for _, request := range requests {
		paths = append(paths, request.Method+" "+request.Path)
	}
	return paths
}
