//go:build e2e && !server

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/logic"
)

const desktopArchiveDropSafetyNonce = "0123456789abcdef0123456789abcdef"

func TestDesktopArchiveDropPreflightRejectsExistingAndSymlinkPaths(t *testing.T) {
	t.Run("existing fixture root", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "archive-drop-existing-fixture-")
		if err := os.Mkdir(filepath.Join(root, "fixture"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := preflightDesktopArchiveDropParent(root, desktopArchiveDropSafetyNonce); err == nil || !strings.Contains(err.Error(), "fresh") {
			t.Fatalf("existing fixture root preflight error = %v; want fresh-path rejection", err)
		}
	})

	t.Run("existing task state", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "archive-drop-existing-state-")
		if err := os.Mkdir(filepath.Join(root, "task-state"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := preflightDesktopArchiveDropParent(root, desktopArchiveDropSafetyNonce); err == nil || !strings.Contains(err.Error(), "task state") {
			t.Fatalf("existing task-state preflight error = %v; want task-state rejection", err)
		}
	})

	t.Run("existing child result", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "archive-drop-existing-result-")
		if err := writeDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropResultFile), []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		if err := preflightDesktopArchiveDropParent(root, desktopArchiveDropSafetyNonce); err == nil || !strings.Contains(err.Error(), "child result") {
			t.Fatalf("existing child-result preflight error = %v; want child-result rejection", err)
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("symlink fixture root", func(t *testing.T) {
			root := newPrivateE2ERoot(t, "archive-drop-symlink-fixture-")
			target := filepath.Join(root, "safe-target")
			if err := os.Mkdir(target, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(root, "fixture")); err != nil {
				t.Fatal(err)
			}
			if err := preflightDesktopArchiveDropParent(root, desktopArchiveDropSafetyNonce); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("symlink fixture preflight error = %v; want symlink rejection", err)
			}
		})

		t.Run("symlink child result", func(t *testing.T) {
			root := newPrivateE2ERoot(t, "archive-drop-symlink-result-preflight-")
			target := filepath.Join(root, "safe-result.json")
			if err := writeDesktopArchiveDropPrivateFile(target, []byte(`{}`)); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(root, desktopArchiveDropResultFile)); err != nil {
				t.Fatal(err)
			}
			if err := preflightDesktopArchiveDropParent(root, desktopArchiveDropSafetyNonce); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("symlink child-result preflight error = %v; want symlink rejection", err)
			}
		})
	}

	t.Run("existing archive input", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "archive-drop-existing-input-")
		fixtureRoot := filepath.Join(root, "fixture")
		if err := os.Mkdir(fixtureRoot, 0700); err != nil {
			t.Fatal(err)
		}
		successName, corruptName, _ := desktopArchiveDropNames(desktopArchiveDropSafetyNonce)
		successArchive := filepath.Join(fixtureRoot, successName+".zip")
		corruptArchive := filepath.Join(fixtureRoot, corruptName+".zip")
		if err := writeDesktopArchiveDropPrivateFile(successArchive, []byte("pre-existing")); err != nil {
			t.Fatal(err)
		}
		if err := preflightDesktopArchiveDropInputs(fixtureRoot, filepath.Join(fixtureRoot, "library"), successArchive, corruptArchive); err == nil {
			t.Fatal("pre-existing archive input unexpectedly passed preflight")
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("symlink archive input", func(t *testing.T) {
			root := newPrivateE2ERoot(t, "archive-drop-symlink-input-")
			fixtureRoot := filepath.Join(root, "fixture")
			if err := os.Mkdir(fixtureRoot, 0700); err != nil {
				t.Fatal(err)
			}
			successName, corruptName, _ := desktopArchiveDropNames(desktopArchiveDropSafetyNonce)
			corruptArchive := filepath.Join(fixtureRoot, corruptName+".zip")
			target := filepath.Join(fixtureRoot, "safe-target.zip")
			if err := writeDesktopArchiveDropPrivateFile(target, []byte("owned fixture target")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, corruptArchive); err != nil {
				t.Fatal(err)
			}
			successArchive := filepath.Join(fixtureRoot, successName+".zip")
			if err := preflightDesktopArchiveDropInputs(fixtureRoot, filepath.Join(fixtureRoot, "library"), successArchive, corruptArchive); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("symlink archive preflight error = %v; want symlink rejection", err)
			}
		})
	}

	t.Run("existing staging destination", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "archive-drop-existing-staging-")
		fixtureRoot := filepath.Join(root, "fixture")
		if err := os.Mkdir(fixtureRoot, 0700); err != nil {
			t.Fatal(err)
		}
		successName, corruptName, _ := desktopArchiveDropNames(desktopArchiveDropSafetyNonce)
		activeLibraryRoot := filepath.Join(fixtureRoot, "library")
		stagingPath := filepath.Join(activeLibraryRoot, "staging", successName+".zip-stage")
		if err := os.MkdirAll(stagingPath, 0700); err != nil {
			t.Fatal(err)
		}
		successArchive := filepath.Join(fixtureRoot, successName+".zip")
		corruptArchive := filepath.Join(fixtureRoot, corruptName+".zip")
		if err := preflightDesktopArchiveDropInputs(fixtureRoot, activeLibraryRoot, successArchive, corruptArchive); err == nil {
			t.Fatal("pre-existing staging destination unexpectedly passed preflight")
		}
	})
}

func TestDesktopArchiveDropParentValidationRejectsChangedProofFiles(t *testing.T) {
	t.Run("altered caller nonce", func(t *testing.T) {
		root := newDesktopArchiveDropProofRoot(t)
		wrongNonce := "fedcba9876543210fedcba9876543210"
		if err := validateDesktopArchiveDropParentArtifactsAt(root, wrongNonce); err == nil || !strings.Contains(err.Error(), "nonce marker") {
			t.Fatalf("altered nonce parent validation error = %v; want nonce-marker rejection", err)
		}
	})

	t.Run("altered marker", func(t *testing.T) {
		root := newDesktopArchiveDropProofRoot(t)
		marker := filepath.Join(root, desktopArchiveDropMarkerFile)
		if err := os.Remove(marker); err != nil {
			t.Fatal(err)
		}
		if err := writeDesktopArchiveDropPrivateFile(marker, []byte("changed nonce")); err != nil {
			t.Fatal(err)
		}
		if err := validateDesktopArchiveDropParentArtifactsAt(root, desktopArchiveDropSafetyNonce); err == nil || !strings.Contains(err.Error(), "nonce marker") {
			t.Fatalf("altered marker parent validation error = %v; want marker rejection", err)
		}
	})

	t.Run("altered sentinel", func(t *testing.T) {
		root := newDesktopArchiveDropProofRoot(t)
		sentinel := filepath.Join(root, desktopArchiveDropSentinelFile)
		if err := os.Remove(sentinel); err != nil {
			t.Fatal(err)
		}
		if err := writeDesktopArchiveDropPrivateFile(sentinel, []byte("changed sentinel")); err != nil {
			t.Fatal(err)
		}
		if err := validateDesktopArchiveDropParentArtifactsAt(root, desktopArchiveDropSafetyNonce); err == nil || !strings.Contains(err.Error(), "sentinel") {
			t.Fatalf("altered sentinel parent validation error = %v; want sentinel rejection", err)
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("symlink marker", func(t *testing.T) {
			root := newDesktopArchiveDropProofRoot(t)
			marker := filepath.Join(root, desktopArchiveDropMarkerFile)
			if err := os.Remove(marker); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(root, "marker-target")
			if err := writeDesktopArchiveDropPrivateFile(target, []byte(desktopArchiveDropSafetyNonce)); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, marker); err != nil {
				t.Fatal(err)
			}
			if err := validateDesktopArchiveDropParentArtifactsAt(root, desktopArchiveDropSafetyNonce); err == nil {
				t.Fatal("symlink nonce marker unexpectedly passed parent validation")
			}
		})

		t.Run("symlink sentinel", func(t *testing.T) {
			root := newDesktopArchiveDropProofRoot(t)
			sentinel := filepath.Join(root, desktopArchiveDropSentinelFile)
			if err := os.Remove(sentinel); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(root, "sentinel-target")
			if err := writeDesktopArchiveDropPrivateFile(target, []byte(desktopArchiveDropSentinel+":"+desktopArchiveDropSafetyNonce)); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, sentinel); err != nil {
				t.Fatal(err)
			}
			if err := validateDesktopArchiveDropParentArtifactsAt(root, desktopArchiveDropSafetyNonce); err == nil {
				t.Fatal("symlink parent sentinel unexpectedly passed parent validation")
			}
		})
	}
}

func TestDesktopArchiveDropParentResultRejectsMalformedOrUnsafeFiles(t *testing.T) {
	t.Run("missing result", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "archive-drop-missing-result-")
		if _, err := readDesktopArchiveDropResult(root); err == nil {
			t.Fatal("missing child result unexpectedly passed parent validation")
		}
	})

	t.Run("malformed JSON", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "archive-drop-malformed-result-")
		path := filepath.Join(root, desktopArchiveDropResultFile)
		if err := writeDesktopArchiveDropPrivateFile(path, []byte("{broken")); err != nil {
			t.Fatal(err)
		}
		if _, err := readDesktopArchiveDropResult(root); err == nil || !strings.Contains(err.Error(), "decode") {
			t.Fatalf("malformed result validation error = %v; want JSON decode rejection", err)
		}
	})

	t.Run("oversized result", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "archive-drop-oversized-result-")
		path := filepath.Join(root, desktopArchiveDropResultFile)
		if err := writeDesktopArchiveDropPrivateFile(path, make([]byte, 4097)); err != nil {
			t.Fatal(err)
		}
		if _, err := readDesktopArchiveDropResult(root); err == nil || !strings.Contains(err.Error(), "maximum is 4096") {
			t.Fatalf("oversized result validation error = %v; want bounded-size rejection", err)
		}
	})

	t.Run("wrong mode", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "archive-drop-public-result-")
		path := filepath.Join(root, desktopArchiveDropResultFile)
		if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := readDesktopArchiveDropResult(root); err == nil || !strings.Contains(err.Error(), "mode-0600") {
			t.Fatalf("wrong-mode result validation error = %v; want private-file rejection", err)
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("symlink result", func(t *testing.T) {
			root := newPrivateE2ERoot(t, "archive-drop-symlink-result-")
			target := filepath.Join(root, "safe-target.json")
			path := filepath.Join(root, desktopArchiveDropResultFile)
			if err := writeDesktopArchiveDropPrivateFile(target, []byte(`{}`)); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
			if _, err := readDesktopArchiveDropResult(root); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("symlink result validation error = %v; want symlink rejection", err)
			}
		})
	}

	t.Run("altered result nonce", func(t *testing.T) {
		result := validDesktopArchiveDropResult(desktopArchiveDropSafetyNonce)
		result.Nonce = "fedcba9876543210fedcba9876543210"
		successName, corruptName, _ := desktopArchiveDropNames(desktopArchiveDropSafetyNonce)
		if err := validateDesktopArchiveDropResult(result, desktopArchiveDropSafetyNonce, successName, corruptName); err == nil {
			t.Fatal("result with altered parent nonce unexpectedly passed validation")
		}
	})
}

func TestDesktopArchiveDropPersistedHistoryRejectsPrivateValues(t *testing.T) {
	sensitive := []struct {
		name  string
		value func(root, validArchive, corruptArchive string) string
	}{
		{"sandbox path", func(root, _, _ string) string { return root }},
		{"archive path", func(_, _, corruptArchive string) string { return corruptArchive }},
		{"archive basename", func(_, _, corruptArchive string) string { return filepath.Base(corruptArchive) }},
		{"failure code", func(_, _, _ string) string { return models.UnhandledCompression }},
		{"unrelated full path", func(_, _, _ string) string { return "/unrelated/private/source/archive.zip" }},
		{"error detail", func(_, _, _ string) string { return "permission denied reading /unrelated/private/source/archive.zip" }},
	}
	for _, test := range sensitive {
		t.Run(test.name, func(t *testing.T) {
			root := newDesktopArchiveDropProofRoot(t)
			successName, corruptName, _ := desktopArchiveDropNames(desktopArchiveDropSafetyNonce)
			validArchive := filepath.Join(root, "fixture", successName+".zip")
			corruptArchive := filepath.Join(root, "fixture", corruptName+".zip")
			entry := safeDesktopArchiveDropHistoryEntry()
			entry.Cause = test.value(root, validArchive, corruptArchive)
			writeDesktopArchiveDropHistory(t, root, []logic.TaskHistoryEntry{entry})
			result := validDesktopArchiveDropResult(desktopArchiveDropSafetyNonce)
			err := validateDesktopArchiveDropPersistedHistory(root, desktopArchiveDropSafetyNonce, result, validArchive, corruptArchive)
			if err == nil || !strings.Contains(err.Error(), "not normalized to the safe schema") {
				t.Fatalf("private history validation error = %v; want schema/allowlist rejection", err)
			}
		})
	}
}

func TestDesktopArchiveDropPersistedHistoryRejectsUnknownFields(t *testing.T) {
	cases := []struct {
		name      string
		field     string
		value     string
		nestedLog bool
	}{
		{"unrelated path field", "archivePath", "/unrelated/private/source/archive.zip", false},
		{"error detail field", "details", "permission denied reading /unrelated/private/source/archive.zip", true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := newDesktopArchiveDropProofRoot(t)
			validArchive := filepath.Join(root, "fixture", "valid.zip")
			corruptArchive := filepath.Join(root, "fixture", "corrupt.zip")
			raw := desktopArchiveDropHistoryWithUnknownField(t, test.field, test.value, test.nestedLog)
			writeDesktopArchiveDropRawHistory(t, root, raw)
			result := validDesktopArchiveDropResult(desktopArchiveDropSafetyNonce)
			err := validateDesktopArchiveDropPersistedHistory(root, desktopArchiveDropSafetyNonce, result, validArchive, corruptArchive)
			want := `unknown field "` + test.field + `"`
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("unknown history field validation error = %v; want %q rejection", err, want)
			}
		})
	}
}

func TestDesktopArchiveDropPersistedHistoryRejectsPrivateLogMessages(t *testing.T) {
	cases := []struct {
		name    string
		message string
	}{
		{"unrelated full path", "/unrelated/private/source/archive.zip"},
		{"permission denied detail", "permission denied reading /unrelated/private/source/archive.zip"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := newDesktopArchiveDropProofRoot(t)
			validArchive := filepath.Join(root, "fixture", "valid.zip")
			corruptArchive := filepath.Join(root, "fixture", "corrupt.zip")
			entry := safeDesktopArchiveDropHistoryEntry()
			entry.LogTail[0].Message = test.message
			writeDesktopArchiveDropHistory(t, root, []logic.TaskHistoryEntry{entry})
			result := validDesktopArchiveDropResult(desktopArchiveDropSafetyNonce)
			err := validateDesktopArchiveDropPersistedHistory(root, desktopArchiveDropSafetyNonce, result, validArchive, corruptArchive)
			if err == nil || !strings.Contains(err.Error(), "not normalized to the safe schema") {
				t.Fatalf("private log-message validation error = %v; want normalized-message rejection", err)
			}
		})
	}
}

func TestDesktopArchiveDropPersistedHistoryAllowsSanitizedSummary(t *testing.T) {
	root := newDesktopArchiveDropProofRoot(t)
	successName, corruptName, _ := desktopArchiveDropNames(desktopArchiveDropSafetyNonce)
	validArchive := filepath.Join(root, "fixture", successName+".zip")
	corruptArchive := filepath.Join(root, "fixture", corruptName+".zip")
	writeDesktopArchiveDropHistory(t, root, []logic.TaskHistoryEntry{safeDesktopArchiveDropHistoryEntry()})
	if err := validateDesktopArchiveDropPersistedHistory(root, desktopArchiveDropSafetyNonce, validDesktopArchiveDropResult(desktopArchiveDropSafetyNonce), validArchive, corruptArchive); err != nil {
		t.Fatalf("sanitized partial-failure summary was rejected: %v", err)
	}
}

func TestDesktopArchiveDropFailedChildPreservesSentinelAndLeavesFixtureAbsent(t *testing.T) {
	root := newPrivateE2ERoot(t, "archive-drop-failed-child-")
	if err := preflightDesktopArchiveDropParent(root, desktopArchiveDropSafetyNonce); err != nil {
		t.Fatalf("parent preflight before forced child failure: %v", err)
	}
	marker := filepath.Join(root, desktopArchiveDropMarkerFile)
	sentinelPath := filepath.Join(root, desktopArchiveDropSentinelFile)
	sentinel := desktopArchiveDropSentinel + ":" + desktopArchiveDropSafetyNonce
	if err := writeDesktopArchiveDropPrivateFile(marker, []byte(desktopArchiveDropSafetyNonce)); err != nil {
		t.Fatal(err)
	}
	if err := writeDesktopArchiveDropPrivateFile(sentinelPath, []byte(sentinel)); err != nil {
		t.Fatal(err)
	}
	if err := createHiddenBulkEnvironment(root); err != nil {
		t.Fatal(err)
	}
	wrongNonce := "fedcba9876543210fedcba9876543210"
	output, err := runMixedArchiveDropChild(root, wrongNonce)
	if err == nil || !strings.Contains(output, "nonce marker") {
		t.Fatalf("intentionally rejected mixed child result: err=%v output=%s", err, output)
	}
	if err := validateDesktopArchiveDropProofFiles(root, desktopArchiveDropSafetyNonce); err != nil {
		t.Fatalf("parent marker/sentinel after child failure: %v", err)
	}
	if err := validateHiddenBulkEnvironment(root); err != nil {
		t.Fatalf("isolated environment after child failure: %v", err)
	}
	for label, path := range map[string]string{
		"fixture":      filepath.Join(root, "fixture"),
		"task state":   filepath.Join(root, "task-state"),
		"child result": filepath.Join(root, desktopArchiveDropResultFile),
	} {
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Errorf("failed child created %s or left it behind: %v", label, err)
		}
	}
}

func newDesktopArchiveDropProofRoot(t *testing.T) string {
	t.Helper()
	root := newPrivateE2ERoot(t, "archive-drop-proof-")
	if err := preflightDesktopArchiveDropParent(root, desktopArchiveDropSafetyNonce); err != nil {
		t.Fatalf("parent preflight before proof creation: %v", err)
	}
	if err := writeDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropMarkerFile), []byte(desktopArchiveDropSafetyNonce)); err != nil {
		t.Fatal(err)
	}
	if err := writeDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropSentinelFile), []byte(desktopArchiveDropSentinel+":"+desktopArchiveDropSafetyNonce)); err != nil {
		t.Fatal(err)
	}
	return root
}

func validDesktopArchiveDropResult(nonce string) desktopArchiveDropResult {
	successName, corruptName, _ := desktopArchiveDropNames(nonce)
	return desktopArchiveDropResult{
		Version: 1, Nonce: nonce, TaskID: "drop-test", LibraryID: "library-test",
		SuccessName: successName, FailedBasename: corruptName + ".zip", FailureCode: models.UnhandledCompression,
		TerminalStage: string(models.TaskStageTaskPartialFailure), StartedCount: 1, TerminalCount: 1,
		PartialFailureCount: 1, WorkspaceCompletionCount: 1,
		ArchiveProgressPercent: []float64{0, 50, 100}, ArchiveStageProgressCount: 3,
		ModCount: 1, ModID: "mod-test", CardVisible: true, CardCount: 1,
		TaskStatusVisible: true, TaskFailureVisible: true,
	}
}

func safeDesktopArchiveDropHistoryEntry() logic.TaskHistoryEntry {
	return logic.TaskHistoryEntry{
		TaskID: "drop-test", Timestamp: "2026-12-07T12:00:00.000Z", LibraryID: "library-test", Operation: "install", Status: "partial_failure",
		LogTail: []logic.TaskProgressLog{{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}},
	}
}

func writeDesktopArchiveDropHistory(t *testing.T, root string, entries []logic.TaskHistoryEntry) {
	t.Helper()
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	writeDesktopArchiveDropRawHistory(t, root, data)
}

func writeDesktopArchiveDropRawHistory(t *testing.T, root string, data []byte) {
	t.Helper()
	stateDir := filepath.Join(root, "task-state")
	if err := os.Mkdir(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeDesktopArchiveDropPrivateFile(filepath.Join(stateDir, "task-history.json"), data); err != nil {
		t.Fatal(err)
	}
}

func desktopArchiveDropHistoryWithUnknownField(t *testing.T, field, value string, nestedLog bool) []byte {
	t.Helper()
	data, err := json.Marshal(safeDesktopArchiveDropHistoryEntry())
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	unknown, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if nestedLog {
		var logs []map[string]json.RawMessage
		if err := json.Unmarshal(fields["logTail"], &logs); err != nil {
			t.Fatal(err)
		}
		logs[0][field] = unknown
		fields["logTail"], err = json.Marshal(logs)
	} else {
		fields[field] = unknown
	}
	if err != nil {
		t.Fatal(err)
	}
	data, err = json.Marshal([]map[string]json.RawMessage{fields})
	if err != nil {
		t.Fatal(err)
	}
	return data
}
