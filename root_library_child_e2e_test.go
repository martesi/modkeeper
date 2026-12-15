//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func runLibraryJourneyChild(t *testing.T, root string, limit time.Duration, parentEnv []string, childEnv ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^"+regexp.QuoteMeta(t.Name())+"$", "-test.count=1")
	cmd.Dir = root
	// os/exec uses the last value for duplicate keys. Fixture paths and nonce
	// must override any environment inherited from the parent.
	cmd.Env = append(parentEnv, childEnv...)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Library child exceeded %s: %v\n%s", limit, ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production Library child failed: %v\n%s", err, output)
	}
}

func libraryChildEnvironment(root, configDir string) []string {
	return []string{
		"HOME=" + filepath.Join(root, "home"),
		"USERPROFILE=" + filepath.Join(root, "home"),
		"XDG_CONFIG_HOME=" + filepath.Join(root, configDir),
		"XDG_DATA_HOME=" + filepath.Join(root, "data"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "cache"),
		"TMPDIR=" + filepath.Join(root, "tmp"),
		"TMP=" + filepath.Join(root, "tmp"),
		"TEMP=" + filepath.Join(root, "tmp"),
	}
}

func newLibraryChildNonce(t *testing.T) string {
	t.Helper()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(proof)
}
