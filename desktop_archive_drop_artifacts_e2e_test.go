//go:build e2e && !server

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/logic"
)

type desktopArchiveDropResult struct {
	Version                   int       `json:"version"`
	Nonce                     string    `json:"nonce"`
	TaskID                    string    `json:"taskId"`
	LibraryID                 string    `json:"libraryId"`
	SuccessName               string    `json:"successName"`
	FailedBasename            string    `json:"failedBasename"`
	FailureCode               string    `json:"failureCode"`
	TerminalStage             string    `json:"terminalStage"`
	StartedCount              int       `json:"startedCount"`
	TerminalCount             int       `json:"terminalCount"`
	PartialFailureCount       int       `json:"partialFailureCount"`
	WorkspaceCompletionCount  int       `json:"workspaceCompletionCount"`
	ArchiveProgressPercent    []float64 `json:"archiveProgressPercent"`
	ArchiveStageProgressCount int       `json:"archiveStageProgressCount"`
	ModCount                  int       `json:"modCount"`
	ModID                     string    `json:"modId"`
	InstalledPath             string    `json:"installedPath"`
	CardVisible               bool      `json:"cardVisible"`
	CardCount                 int       `json:"cardCount"`
	TaskStatusVisible         bool      `json:"taskStatusVisible"`
	TaskFailureVisible        bool      `json:"taskFailureVisible"`
}

func writeDesktopArchiveDropResult(t *testing.T, root string, result desktopArchiveDropResult) {
	t.Helper()
	path := filepath.Join(root, desktopArchiveDropResultFile)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		t.Fatalf("archive-drop child result path confinement: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(path); err != nil {
		t.Fatalf("archive-drop child result path must be fresh: %v", err)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("encode archive-drop child result: %v", err)
	}
	if len(data)+1 > 4096 {
		t.Fatalf("archive-drop child result is %d bytes; maximum is 4096", len(data))
	}
	if err := writeDesktopArchiveDropPrivateFile(path, append(data, '\n')); err != nil {
		t.Fatalf("write nonce-bound archive-drop child result: %v", err)
	}
}

func validateDesktopArchiveDropParentArtifacts(t *testing.T, root, nonce string) {
	t.Helper()
	if err := validateDesktopArchiveDropParentArtifactsAt(root, nonce); err != nil {
		t.Fatal(err)
	}
}

func validateDesktopArchiveDropParentArtifactsAt(root, nonce string) error {
	if err := validateDesktopArchiveDropProofFiles(root, nonce); err != nil {
		return fmt.Errorf("archive-drop parent proof after child exit: %w", err)
	}
	if err := validateDesktopArchiveDropEnvironmentAfterChild(root); err != nil {
		return fmt.Errorf("isolated archive-drop environment after child exit: %w", err)
	}

	successName, corruptName, err := desktopArchiveDropNames(nonce)
	if err != nil {
		return err
	}
	fixtureRoot := filepath.Join(root, "fixture")
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"),
		filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"),
		filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot,
		filepath.Join(fixtureRoot, "config", "config.toml"),
	); err != nil {
		return fmt.Errorf("archive-drop actual install and recovery paths after child exit: %w", err)
	}
	validArchive := filepath.Join(fixtureRoot, successName+".zip")
	corruptArchive := filepath.Join(fixtureRoot, corruptName+".zip")
	for label, path := range map[string]string{"valid archive": validArchive, "corrupt archive": corruptArchive} {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s parent validation path confinement: %w", label, err)
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s must remain a regular fixture file: info=%v err=%v", label, info, err)
		}
	}
	corruptBytes, err := os.ReadFile(corruptArchive)
	if err != nil || !bytes.Equal(corruptBytes, []byte(desktopArchiveDropCorruptBytes)) {
		return fmt.Errorf("parent-owned corrupt ZIP fixture changed: %q, %v", corruptBytes, err)
	}
	activeStaging := filepath.Join(libraryRoot, "staging")
	if err := requireHiddenSelectionPathWithin(root, activeStaging); err != nil {
		return fmt.Errorf("active staging root confinement after import: %w", err)
	}
	stagingEntries, err := os.ReadDir(activeStaging)
	if err != nil || len(stagingEntries) != 0 {
		return fmt.Errorf("active staging entries after drained mixed import=%v err=%v; want empty", stagingEntries, err)
	}

	result, err := readDesktopArchiveDropResult(root)
	if err != nil {
		return fmt.Errorf("read parent-validated archive-drop result: %w", err)
	}
	if err := validateDesktopArchiveDropResult(result, nonce, successName, corruptName); err != nil {
		return err
	}
	if !filepath.IsAbs(result.InstalledPath) {
		return fmt.Errorf("reported installed path must be absolute for parent validation: %q", result.InstalledPath)
	}
	if err := requireHiddenSelectionPathWithin(root, result.InstalledPath); err != nil {
		return fmt.Errorf("reported installed path escapes parent-owned sandbox: %w", err)
	}
	if err := validateRegistryMissingParentPathAncestry(result.InstalledPath, false); err != nil {
		return fmt.Errorf("reported installed path ancestry: %w", err)
	}
	payloadPath := filepath.Join(result.InstalledPath, "SPT", "user", "mods", successName, "payload.txt")
	if err := requireHiddenSelectionPathWithin(root, payloadPath); err != nil {
		return fmt.Errorf("parent-validated successful payload path: %w", err)
	}
	payloadInfo, err := os.Lstat(payloadPath)
	if err != nil || !payloadInfo.Mode().IsRegular() || payloadInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("successful payload must be a regular fixture file: info=%v err=%v", payloadInfo, err)
	}
	payload, err := os.ReadFile(payloadPath)
	if err != nil || string(payload) != "test archive" {
		return fmt.Errorf("parent-read successful archive payload=%q err=%v", payload, err)
	}
	if err := validateDesktopArchiveDropPersistedHistory(root, nonce, result, validArchive, corruptArchive); err != nil {
		return err
	}
	return nil
}

func validateDesktopArchiveDropResult(result desktopArchiveDropResult, nonce, successName, corruptName string) error {
	if result.Version != 1 || result.Nonce != nonce || result.TaskID == "" || result.LibraryID == "" || result.ModID == "" {
		return fmt.Errorf("archive-drop child result identity/evidence is incomplete: %+v", result)
	}
	if result.SuccessName != successName || result.FailedBasename != corruptName+".zip" || result.FailureCode != models.UnhandledCompression {
		return fmt.Errorf("archive-drop child result names/code = %+v; want success %q and failed %q/%q", result, successName, corruptName+".zip", models.UnhandledCompression)
	}
	if result.TerminalStage != string(models.TaskStageTaskPartialFailure) || result.StartedCount != 1 || result.TerminalCount != 1 || result.PartialFailureCount != 1 || result.WorkspaceCompletionCount != 1 {
		return fmt.Errorf("archive-drop child result lacks one correlated partial completion: %+v", result)
	}
	if len(result.ArchiveProgressPercent) != 3 || result.ArchiveProgressPercent[0] != 0 || result.ArchiveProgressPercent[1] != 50 || result.ArchiveProgressPercent[2] != 100 || result.ArchiveStageProgressCount < 3 {
		return fmt.Errorf("archive-drop child result lacks per-archive progress for both inputs: %+v", result)
	}
	if result.ModCount != 1 || result.CardCount != 1 || !result.CardVisible || !result.TaskStatusVisible || !result.TaskFailureVisible {
		return fmt.Errorf("archive-drop child result lacks exact installed-card/Task Center evidence: %+v", result)
	}
	return nil
}

func validateDesktopArchiveDropProofFiles(root, nonce string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("archive-drop parent root: %w", err)
	}
	if err := validateDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropMarkerFile), nonce); err != nil {
		return fmt.Errorf("archive-drop nonce marker: %w", err)
	}
	if err := validateDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropSentinelFile), desktopArchiveDropSentinel+":"+nonce); err != nil {
		return fmt.Errorf("archive-drop parent sentinel: %w", err)
	}
	return nil
}

func readDesktopArchiveDropResult(root string) (desktopArchiveDropResult, error) {
	path := filepath.Join(root, desktopArchiveDropResultFile)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		return desktopArchiveDropResult{}, fmt.Errorf("archive-drop result path confinement: %w", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return desktopArchiveDropResult{}, fmt.Errorf("archive-drop result must be a regular mode-0600 file: info=%v err=%v", info, err)
	}
	if info.Size() > 4096 {
		return desktopArchiveDropResult{}, fmt.Errorf("archive-drop result is %d bytes; maximum is 4096", info.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return desktopArchiveDropResult{}, fmt.Errorf("read archive-drop result: %w", err)
	}
	if len(data) > 4096 {
		return desktopArchiveDropResult{}, fmt.Errorf("archive-drop result is %d bytes; maximum is 4096", len(data))
	}
	var result desktopArchiveDropResult
	if err := json.Unmarshal(data, &result); err != nil {
		return desktopArchiveDropResult{}, fmt.Errorf("decode archive-drop result: %w", err)
	}
	return result, nil
}

func validateDesktopArchiveDropEnvironmentAfterChild(root string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return err
	}
	for label, path := range hiddenBulkEnvironmentPaths(root) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s confinement/symlink check: %w", label, err)
		}
		if err := validateRegistryMissingParentPathAncestry(path, false); err != nil {
			return fmt.Errorf("%s directory ancestry: %w", label, err)
		}
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			return fmt.Errorf("isolated %s must remain a real mode-0700 directory at %q: info=%v err=%v", label, path, info, err)
		}
	}
	taskState := filepath.Join(root, "task-state")
	if err := requireHiddenSelectionPathWithin(root, taskState); err != nil {
		return fmt.Errorf("task-state path confinement: %w", err)
	}
	info, err := os.Lstat(taskState)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
		return fmt.Errorf("task state must remain a real mode-0700 directory: info=%v err=%v", info, err)
	}
	return nil
}

func validateDesktopArchiveDropPersistedHistory(root, nonce string, result desktopArchiveDropResult, validArchive, corruptArchive string) error {
	path := filepath.Join(root, "task-state", "task-history.json")
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		return fmt.Errorf("persisted Task Center history path confinement: %w", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return fmt.Errorf("persisted Task Center history must be a regular mode-0600 file: info=%v err=%v", info, err)
	}
	entriesInState, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entriesInState) != 1 || entriesInState[0].Name() != filepath.Base(path) {
		return fmt.Errorf("task state after drained persistence=%v err=%v; want only task-history.json", entriesInState, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read persisted Task Center history: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var history []logic.TaskHistoryEntry
	if err := decoder.Decode(&history); err != nil {
		return fmt.Errorf("decode persisted Task Center history: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return fmt.Errorf("persisted Task Center history has trailing JSON")
		}
		return fmt.Errorf("decode trailing persisted Task Center history: %w", err)
	}
	canonical, err := json.Marshal(history)
	if err != nil {
		return fmt.Errorf("re-encode persisted Task Center history: %w", err)
	}
	if !bytes.Equal(raw, canonical) {
		return fmt.Errorf("persisted Task Center history does not match the canonical desktop schema")
	}
	if len(history) != 1 {
		return fmt.Errorf("persisted Task Center history has %d entries; want one correlated partial install", len(history))
	}
	normalized, ok := logic.NormalizeTaskHistoryEntry(history[0])
	if !ok || !reflect.DeepEqual(history[0], normalized) {
		return fmt.Errorf("persisted Task Center history entry is not normalized to the safe schema")
	}
	if history[0].TaskID != result.TaskID || history[0].LibraryID != result.LibraryID || history[0].Operation != "install" || history[0].Status != "partial_failure" || history[0].Cause != "" {
		return fmt.Errorf("persisted Task Center history identity/outcome = %+v; want the correlated partial install", history)
	}
	wantLog := logic.TaskProgressLog{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}
	if len(history[0].LogTail) != 1 || history[0].LogTail[0] != wantLog {
		return fmt.Errorf("persisted Task Center log tail=%+v; want only the allowlisted partial-failure summary", history[0].LogTail)
	}
	for _, privateValue := range []string{
		root, validArchive, corruptArchive, filepath.Base(validArchive), filepath.Base(corruptArchive),
		models.UnhandledCompression, "zip: not a valid zip file", "archivePath", `"failures":`,
	} {
		if privateValue != "" && bytes.Contains(raw, []byte(privateValue)) {
			return fmt.Errorf("persisted Task Center history contains private archive outcome value %q: %s", privateValue, raw)
		}
	}
	if err := validateDesktopArchiveDropProofFiles(root, nonce); err != nil {
		return fmt.Errorf("parent proof after persisted-history validation: %w", err)
	}
	return nil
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
