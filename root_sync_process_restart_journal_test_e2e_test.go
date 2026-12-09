//go:build e2e && !server

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestProductionRootSyncJournalFixtures(t *testing.T) {
	const (
		libraryRoot = "/fixture/library"
		gameRoot    = "/fixture/game"
		target      = "SPT/user/mods/example/content.txt"
	)
	intent := func(token string, targets ...string) productionSyncIntentRecord {
		record := productionSyncIntentRecord{Version: productionSyncIntentVersion, Token: token, LibraryRoot: libraryRoot, GameRoot: gameRoot}
		for _, target := range targets {
			record.Targets = append(record.Targets, struct {
				Path string `toml:"path"`
			}{Path: target})
		}
		return record
	}
	completion := func(token string) productionSyncIntentRecord {
		return productionSyncIntentRecord{Version: productionSyncIntentVersion, Token: token, Completed: true}
	}
	write := func(t *testing.T, path string, records ...productionSyncIntentRecord) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		if err := toml.NewEncoder(&data).Encode(struct {
			Records []productionSyncIntentRecord `toml:"records"`
		}{Records: records}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	mainJournal := func(root string) string { return filepath.Join(root, "sync-intent.toml") }
	opJournal := func(root, token string) string {
		return filepath.Join(root, ".sync-intent-op-"+token+".toml")
	}

	t.Run("completed history and interrupted intent", func(t *testing.T) {
		root := t.TempDir()
		write(t, mainJournal(root), intent("finished", target), completion("finished"), intent("interrupted", target))
		got, err := readProductionRootSyncIncompleteIntents([]string{mainJournal(root)})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Token != "interrupted" {
			t.Fatalf("unresolved intents = %+v, want only interrupted", got)
		}
		if err := validateProductionRootSyncInterruptedIntent(got[0], libraryRoot, gameRoot, []string{target}, ""); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("multiple valid journal files", func(t *testing.T) {
		root := t.TempDir()
		write(t, mainJournal(root), intent("history", target), completion("history"))
		write(t, opJournal(root, "done-op"), intent("done-op", target), completion("done-op"))
		write(t, opJournal(root, "pending-op"), intent("pending-op", target))
		got, err := readProductionRootSyncIncompleteIntents([]string{mainJournal(root), opJournal(root, "done-op"), opJournal(root, "pending-op")})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Token != "pending-op" {
			t.Fatalf("unresolved intents = %+v, want only pending-op", got)
		}
	})

	t.Run("cross-file completion is invalid", func(t *testing.T) {
		root := t.TempDir()
		write(t, mainJournal(root), intent("shared", target))
		write(t, opJournal(root, "shared"), completion("shared"))
		if _, err := readProductionRootSyncIncompleteIntents([]string{mainJournal(root), opJournal(root, "shared")}); err == nil {
			t.Fatal("accepted completion with no same-file intent")
		}
	})

	t.Run("multiple unresolved intents are rejected", func(t *testing.T) {
		root := t.TempDir()
		first := intent("pending-one", target)
		second := intent("pending-two", target)
		write(t, mainJournal(root), intent("history", target), completion("history"))
		write(t, opJournal(root, first.Token), first)
		write(t, opJournal(root, second.Token), second)
		paths := []string{mainJournal(root), opJournal(root, first.Token), opJournal(root, second.Token)}
		got, err := readProductionRootSyncIncompleteIntents(paths)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 {
			t.Fatalf("unresolved intents = %+v, want two", got)
		}
		if _, err := onlyProductionRootSyncInterruptedIntent(got); err == nil {
			t.Fatal("accepted multiple unresolved intents where exactly one is required")
		}
	})

	t.Run("empty or records-free main journal is invalid", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			data []byte
		}{
			{name: "empty file"},
			{name: "empty records array", data: []byte("records = []\n")},
			{name: "missing records", data: []byte("version = 3\n")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root := t.TempDir()
				path := mainJournal(root)
				if err := os.WriteFile(path, tc.data, 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := readProductionRootSyncJournalStates([]string{path}); err == nil {
					t.Fatal("accepted empty or records-free journal")
				}
			})
		}
	})

	t.Run("duplicate tokens and completions are invalid", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			records []productionSyncIntentRecord
		}{
			{name: "duplicate intent token", records: []productionSyncIntentRecord{intent("duplicate", target), intent("duplicate", target)}},
			{name: "duplicate completion", records: []productionSyncIntentRecord{intent("duplicate", target), completion("duplicate"), completion("duplicate")}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root := t.TempDir()
				write(t, mainJournal(root), tc.records...)
				if _, err := readProductionRootSyncIncompleteIntents([]string{mainJournal(root)}); err == nil {
					t.Fatal("accepted invalid duplicate journal records")
				}
			})
		}
	})

	t.Run("per-operation filename token must match", func(t *testing.T) {
		root := t.TempDir()
		write(t, opJournal(root, "filename-token"), intent("record-token", target))
		if _, err := readProductionRootSyncIncompleteIntents([]string{opJournal(root, "filename-token")}); err == nil {
			t.Fatal("accepted operation journal whose record token differs from its filename")
		}
	})

	t.Run("interrupted intent roots and targets are exact", func(t *testing.T) {
		base := intent("interrupted", target)
		for _, tc := range []struct {
			name         string
			record       productionSyncIntentRecord
			libraryRoot  string
			gameRoot     string
			wantTargets  []string
			stagedTarget string
		}{
			{name: "wrong library root", record: withSyncIntentRoots(base, "/wrong/library", gameRoot), libraryRoot: libraryRoot, gameRoot: gameRoot, wantTargets: []string{target}},
			{name: "wrong game root", record: withSyncIntentRoots(base, libraryRoot, "/wrong/game"), libraryRoot: libraryRoot, gameRoot: gameRoot, wantTargets: []string{target}},
			{name: "missing target", record: base, libraryRoot: libraryRoot, gameRoot: gameRoot, wantTargets: []string{"SPT/user/mods/example/other.txt"}},
			{name: "extra target", record: withSyncIntentTargets(base, target, "SPT/user/mods/example/other.txt"), libraryRoot: libraryRoot, gameRoot: gameRoot, wantTargets: []string{target}},
			{name: "wrong staged target", record: withSyncIntentTargets(base, "SPT/user/mods/example", target, productionRootSyncStageTarget(base.Token, target)), libraryRoot: libraryRoot, gameRoot: gameRoot, wantTargets: []string{"SPT/user/mods/example", target}, stagedTarget: "SPT/user/mods/example/other.txt"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := validateProductionRootSyncInterruptedIntent(tc.record, tc.libraryRoot, tc.gameRoot, tc.wantTargets, tc.stagedTarget); err == nil {
					t.Fatal("accepted interrupted intent with unexpected roots or targets")
				}
			})
		}
	})
}

func withSyncIntentRoots(record productionSyncIntentRecord, libraryRoot, gameRoot string) productionSyncIntentRecord {
	record.LibraryRoot, record.GameRoot = libraryRoot, gameRoot
	return record
}

func withSyncIntentTargets(record productionSyncIntentRecord, targets ...string) productionSyncIntentRecord {
	record.Targets = nil
	for _, target := range targets {
		record.Targets = append(record.Targets, struct {
			Path string `toml:"path"`
		}{Path: target})
	}
	return record
}
