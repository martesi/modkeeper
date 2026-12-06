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

type productionSyncJournalState struct {
	path      string
	intents   map[string]productionSyncIntentRecord
	completed map[string]bool
}

func assertProductionRootSyncInterruptedIntent(t *testing.T, libraryRoot, gameRoot string, expectedTargets []string, stagedTarget string) string {
	t.Helper()
	incomplete, err := readProductionRootSyncIncompleteIntents(productionRootSyncJournalPaths(t, libraryRoot))
	if err != nil {
		t.Fatalf("read interrupted Sync journal state: %v", err)
	}
	record, err := onlyProductionRootSyncInterruptedIntent(incomplete)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateProductionRootSyncInterruptedIntent(record, libraryRoot, gameRoot, expectedTargets, stagedTarget); err != nil {
		t.Fatal(err)
	}
	return record.Token
}

func readProductionRootSyncIncompleteIntents(paths []string) ([]productionSyncIntentRecord, error) {
	journals, err := readProductionRootSyncJournalStates(paths)
	if err != nil {
		return nil, err
	}
	var incomplete []productionSyncIntentRecord
	for _, journal := range journals {
		for token, record := range journal.intents {
			if !journal.completed[token] {
				incomplete = append(incomplete, record)
			}
		}
	}
	return incomplete, nil
}

func onlyProductionRootSyncInterruptedIntent(incomplete []productionSyncIntentRecord) (productionSyncIntentRecord, error) {
	if len(incomplete) != 1 {
		return productionSyncIntentRecord{}, fmt.Errorf("interrupted Sync journals have %d incomplete intents, want exactly one: %+v", len(incomplete), incomplete)
	}
	return incomplete[0], nil
}

func readProductionRootSyncJournalStates(paths []string) ([]productionSyncJournalState, error) {
	var journals []productionSyncJournalState
	for _, path := range paths {
		var journal struct {
			Records     []productionSyncIntentRecord `toml:"records"`
			Version     int                          `toml:"version"`
			Token       string                       `toml:"token"`
			Completed   bool                         `toml:"completed"`
			LibraryRoot string                       `toml:"library_root"`
			GameRoot    string                       `toml:"game_root"`
			Targets     []struct {
				Path string `toml:"path"`
			} `toml:"targets"`
		}
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read %q: %w", path, err)
		}
		metadata, err := toml.Decode(string(data), &journal)
		if err != nil {
			return nil, fmt.Errorf("decode %q: %w", path, err)
		}
		records := journal.Records
		if metadata.IsDefined("records") {
			if len(records) == 0 {
				return nil, fmt.Errorf("Sync journal %q has a records field with no records", path)
			}
		} else if journal.Version != 0 {
			// The production reader accepts the earlier single-record format.
			records = []productionSyncIntentRecord{{
				Version: journal.Version, Token: journal.Token, Completed: journal.Completed,
				LibraryRoot: journal.LibraryRoot, GameRoot: journal.GameRoot, Targets: journal.Targets,
			}}
		} else {
			return nil, fmt.Errorf("Sync journal %q has no records", path)
		}
		if err := validateProductionRootSyncOperationJournalPath(path, records); err != nil {
			return nil, err
		}
		state := productionSyncJournalState{path: path, intents: map[string]productionSyncIntentRecord{}, completed: map[string]bool{}}
		for _, record := range records {
			if record.Token == "" {
				return nil, fmt.Errorf("Sync journal %q has an empty token: %+v", path, record)
			}
			if record.Completed {
				if record.Version != productionSyncIntentVersion || len(record.Targets) != 0 || record.LibraryRoot != "" || record.GameRoot != "" || state.intents[record.Token].Token == "" || state.completed[record.Token] {
					return nil, fmt.Errorf("Sync journal %q has an unmatched or invalid completion for %q", path, record.Token)
				}
				state.completed[record.Token] = true
				continue
			}
			if record.Version != productionSyncIntentVersion || record.Targets == nil || state.intents[record.Token].Token != "" {
				return nil, fmt.Errorf("Sync journal %q has an invalid or duplicate intent for %q", path, record.Token)
			}
			state.intents[record.Token] = record
		}
		journals = append(journals, state)
	}
	return journals, nil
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
		stagePath := productionRootSyncStageTarget(record.Token, stagedTarget)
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

func productionRootSyncStageTarget(token, target string) string {
	digest := sha256.Sum256([]byte(filepath.ToSlash(filepath.Clean(filepath.FromSlash(target)))))
	stageName := ".modkeeper-stage-" + token + "-" + hex.EncodeToString(digest[:6])
	return filepath.ToSlash(filepath.Join(filepath.Dir(filepath.FromSlash(target)), stageName))
}

func assertProductionRootSyncRetryState(t *testing.T, libraryRoot, gameRoot, interruptedToken string, expectedTargets []string) {
	t.Helper()
	journals, err := readProductionRootSyncJournalStates(productionRootSyncJournalPaths(t, libraryRoot))
	if err != nil {
		t.Fatalf("read post-retry Sync journal state: %v", err)
	}
	seenTokens := map[string]string{}
	for _, journal := range journals {
		for token, record := range journal.intents {
			if previousPath, exists := seenTokens[token]; exists {
				t.Fatalf("post-retry Sync token %q appears in both %q and %q", token, previousPath, journal.path)
			}
			seenTokens[token] = journal.path
			if record.LibraryRoot != libraryRoot || record.GameRoot != gameRoot {
				t.Fatalf("post-retry intent in %q has unexpected roots: %+v", journal.path, record)
			}
			if !journal.completed[token] {
				t.Fatalf("post-retry Sync left token %q in %q incomplete", token, journal.path)
			}
		}
	}
	requireCompletedToken := func(token string) error {
		matches := 0
		for _, journal := range journals {
			if _, ok := journal.intents[token]; ok {
				matches++
				if !journal.completed[token] {
					return fmt.Errorf("Sync token %q in %q is not completed", token, journal.path)
				}
			}
		}
		if matches != 1 {
			return fmt.Errorf("Sync token %q appears in %d journals, want exactly one", token, matches)
		}
		return nil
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
	if err := requireCompletedToken(interruptedToken); err != nil {
		t.Fatal(err)
	}
	if err := requireCompletedToken(state.SyncToken); err != nil {
		t.Fatal(err)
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
