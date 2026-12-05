//go:build e2e && !server

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/deployment"
)

func TestProductionRootSyncPathWithin(t *testing.T) {
	temp := t.TempDir()
	root := filepath.Join(temp, "sandbox")
	inside := filepath.Join(root, "fixture", "library")
	outside := filepath.Join(temp, "outside")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(inside, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outside, "library"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{
		{inside, true},
		{root, false},
		{filepath.Join(outside, "library"), false},
		{filepath.Dir(root), false},
	} {
		if got := productionRootSyncPathWithin(root, tc.path); got != tc.want {
			t.Errorf("productionRootSyncPathWithin(%q, %q) = %t, want %t", root, tc.path, got, tc.want)
		}
	}
}

type synchronizedBuffer struct {
	sync.Mutex
	bytes.Buffer
}

func (b *synchronizedBuffer) Write(p []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	return b.Buffer.Write(p)
}

func (b *synchronizedBuffer) String() string {
	b.Lock()
	defer b.Unlock()
	return b.Buffer.String()
}

func productionRootSyncPathWithin(root, path string) bool {
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	pathReal, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(rootReal, pathReal)
	return err == nil && rel != "." && rel != ".." && !filepath.IsAbs(rel) && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

type productionSyncIntentRecord struct {
	Version     int    `toml:"version"`
	Token       string `toml:"token"`
	Completed   bool   `toml:"completed"`
	LibraryRoot string `toml:"library_root"`
	GameRoot    string `toml:"game_root"`
	Targets     []struct {
		Path string `toml:"path"`
	} `toml:"targets"`
}

const productionSyncIntentVersion = 3

func productionRootSyncJournalPaths(t *testing.T, libraryRoot string) []string {
	t.Helper()
	paths := []string{deployment.Layout{LibraryRoot: libraryRoot}.Paths().SyncIntent}
	operations, err := filepath.Glob(filepath.Join(libraryRoot, ".sync-intent-op-*.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return append(paths, operations...)
}

func assertProductionRootSyncInterruptedIntent(t *testing.T, libraryRoot, gameRoot string, expectedTargets []string, stagedTarget string) string {
	t.Helper()
	incomplete, err := readProductionRootSyncIncompleteIntents(productionRootSyncJournalPaths(t, libraryRoot))
	if err != nil {
		t.Fatalf("read interrupted Sync journal state: %v", err)
	}
	if len(incomplete) != 1 {
		t.Fatalf("interrupted Sync journals have %d incomplete intents, want exactly one: %+v", len(incomplete), incomplete)
	}
	record := incomplete[0]
	if err := validateProductionRootSyncInterruptedIntent(record, libraryRoot, gameRoot, expectedTargets, stagedTarget); err != nil {
		t.Fatal(err)
	}
	return record.Token
}

func readProductionRootSyncIncompleteIntents(paths []string) ([]productionSyncIntentRecord, error) {
	var incomplete []productionSyncIntentRecord
	for _, path := range paths {
		var journal struct {
			Records []productionSyncIntentRecord `toml:"records"`
		}
		if _, err := toml.DecodeFile(path, &journal); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read %q: %w", path, err)
		}
		if err := validateProductionRootSyncOperationJournalPath(path, journal.Records); err != nil {
			return nil, err
		}
		intents := map[string]productionSyncIntentRecord{}
		completed := map[string]bool{}
		for _, record := range journal.Records {
			if record.Token == "" {
				return nil, fmt.Errorf("Sync journal %q has an empty token: %+v", path, record)
			}
			if record.Completed {
				if record.Version != productionSyncIntentVersion || len(record.Targets) != 0 || record.LibraryRoot != "" || record.GameRoot != "" || intents[record.Token].Token == "" || completed[record.Token] {
					return nil, fmt.Errorf("Sync journal %q has an unmatched or invalid completion for %q", path, record.Token)
				}
				completed[record.Token] = true
				continue
			}
			if record.Version != productionSyncIntentVersion || record.Targets == nil || intents[record.Token].Token != "" {
				return nil, fmt.Errorf("Sync journal %q has an invalid or duplicate intent for %q", path, record.Token)
			}
			intents[record.Token] = record
		}
		for token, record := range intents {
			if !completed[token] {
				incomplete = append(incomplete, record)
			}
		}
	}
	return incomplete, nil
}

func validateProductionRootSyncOperationJournalPath(path string, records []productionSyncIntentRecord) error {
	name := filepath.Base(path)
	const prefix, suffix = ".sync-intent-op-", ".toml"
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return nil
	}
	token := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
	if token == "" || len(records) == 0 || len(records) > 2 {
		return fmt.Errorf("per-operation Sync journal %q has invalid token or record count %d", path, len(records))
	}
	for _, record := range records {
		if record.Token != token {
			return fmt.Errorf("per-operation Sync journal %q contains token %q, want filename token %q", path, record.Token, token)
		}
	}
	return nil
}

func validateProductionRootSyncInterruptedIntent(record productionSyncIntentRecord, libraryRoot, gameRoot string, expectedTargets []string, stagedTarget string) error {
	if record.Token == "" || record.LibraryRoot != libraryRoot || record.GameRoot != gameRoot {
		return fmt.Errorf("interrupted Sync intent roots/token = %q, %q, %q; want nonempty token and roots %q, %q", record.Token, record.LibraryRoot, record.GameRoot, libraryRoot, gameRoot)
	}
	wantTargets := make(map[string]bool, len(expectedTargets)+1)
	for _, target := range expectedTargets {
		wantTargets[target] = true
	}
	if stagedTarget != "" {
		digest := sha256.Sum256([]byte(filepath.ToSlash(filepath.Clean(filepath.FromSlash(stagedTarget)))))
		stageName := ".modkeeper-stage-" + record.Token + "-" + hex.EncodeToString(digest[:6])
		stagePath := filepath.ToSlash(filepath.Join(filepath.Dir(filepath.FromSlash(stagedTarget)), stageName))
		wantTargets[stagePath] = true
	}
	actualTargets := make(map[string]bool, len(record.Targets))
	for _, target := range record.Targets {
		actualTargets[filepath.ToSlash(target.Path)] = true
	}
	if len(record.Targets) != len(wantTargets) || len(actualTargets) != len(wantTargets) {
		return fmt.Errorf("interrupted Sync targets = %+v, want exactly %v", record.Targets, wantTargets)
	}
	for target := range wantTargets {
		if !actualTargets[target] {
			return fmt.Errorf("interrupted Sync targets = %+v, want exactly %v", record.Targets, wantTargets)
		}
	}
	return nil
}

func assertProductionRootSyncRetryState(t *testing.T, libraryRoot, gameRoot, interruptedToken string, expectedTargets []string) {
	t.Helper()
	completed := map[string]bool{}
	intents := map[string]bool{}
	for _, path := range productionRootSyncJournalPaths(t, libraryRoot) {
		var journal struct {
			Records []productionSyncIntentRecord `toml:"records"`
		}
		if _, err := toml.DecodeFile(path, &journal); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatalf("read post-retry Sync journal %q: %v", path, err)
		}
		for _, record := range journal.Records {
			if record.Token == "" {
				t.Fatalf("post-retry journal has empty token: %+v", record)
			}
			if record.Completed {
				if !intents[record.Token] || completed[record.Token] {
					t.Fatalf("post-retry journal has unmatched or duplicate completion for %q", record.Token)
				}
				completed[record.Token] = true
				continue
			}
			if intents[record.Token] || record.LibraryRoot != libraryRoot || record.GameRoot != gameRoot {
				t.Fatalf("post-retry intent is duplicate or has unexpected roots: %+v", record)
			}
			intents[record.Token] = true
		}
	}
	for token := range intents {
		if !completed[token] {
			t.Fatalf("post-retry Sync left token %q incomplete", token)
		}
	}
	var manifest struct {
		IsDirty bool `toml:"isDirty"`
	}
	if _, err := toml.DecodeFile(filepath.Join(libraryRoot, "manifest.toml"), &manifest); err != nil || manifest.IsDirty {
		t.Fatalf("post-retry manifest dirty=%t, err=%v; want clean", manifest.IsDirty, err)
	}
	var state struct {
		SyncToken string `toml:"sync_token"`
		Artifacts []struct {
			Target string `toml:"target"`
		} `toml:"artifacts"`
	}
	if _, err := toml.DecodeFile(filepath.Join(libraryRoot, "deployment-v2.toml"), &state); err != nil {
		t.Fatalf("read persisted deployment state: %v", err)
	}
	if state.SyncToken == "" || state.SyncToken == interruptedToken {
		t.Fatalf("persisted Sync token %q; want retry transaction token distinct from interrupted %q", state.SyncToken, interruptedToken)
	}
	if !intents[interruptedToken] || !completed[interruptedToken] {
		t.Fatalf("interrupted token %q was not completed during recovery (intents=%v completed=%v)", interruptedToken, intents, completed)
	}
	if !intents[state.SyncToken] || !completed[state.SyncToken] {
		t.Fatalf("persisted retry token %q has no completed journal transaction (intents=%v completed=%v)", state.SyncToken, intents, completed)
	}
	if len(state.Artifacts) != len(expectedTargets) {
		t.Fatalf("persisted deployment has %d artifacts, want %d: %+v", len(state.Artifacts), len(expectedTargets), state.Artifacts)
	}
	for _, expectedTarget := range expectedTargets {
		targetCount := 0
		for _, artifact := range state.Artifacts {
			if filepath.ToSlash(artifact.Target) == expectedTarget {
				targetCount++
			}
		}
		if targetCount != 1 {
			t.Fatalf("persisted deployment has %d artifacts for target %q, want one: %+v", targetCount, expectedTarget, state.Artifacts)
		}
	}
}
