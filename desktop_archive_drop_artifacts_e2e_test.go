//go:build e2e && !server

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/logic"
)

type desktopArchiveDropResult struct {
	Version                  int    `json:"version"`
	Nonce                    string `json:"nonce"`
	TaskID                   string `json:"taskId"`
	LibraryID                string `json:"libraryId"`
	SuccessName              string `json:"successName"`
	FailedBasename           string `json:"failedBasename"`
	FailureCode              string `json:"failureCode"`
	TerminalStage            string `json:"terminalStage"`
	StartedCount             int    `json:"startedCount"`
	TerminalCount            int    `json:"terminalCount"`
	PartialFailureCount      int    `json:"partialFailureCount"`
	WorkspaceCompletionCount int    `json:"workspaceCompletionCount"`
	ModCount                 int    `json:"modCount"`
	ModID                    string `json:"modId"`
	InstalledPath            string `json:"installedPath"`
	CardVisible              bool   `json:"cardVisible"`
	CardCount                int    `json:"cardCount"`
	TaskStatusVisible        bool   `json:"taskStatusVisible"`
	TaskFailureVisible       bool   `json:"taskFailureVisible"`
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
	if len(data) > 4096 {
		t.Fatalf("archive-drop child result is %d bytes; maximum is 4096", len(data))
	}
	if err := writeDesktopArchiveDropPrivateFile(path, append(data, '\n')); err != nil {
		t.Fatalf("write nonce-bound archive-drop child result: %v", err)
	}
}

func validateDesktopArchiveDropParentArtifacts(t *testing.T, root, nonce string) {
	t.Helper()
	if err := validateRegistryMissingParentRoot(root); err != nil {
		t.Fatalf("archive-drop parent root after child exit: %v", err)
	}
	if err := validateDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropMarkerFile), nonce); err != nil {
		t.Fatalf("archive-drop nonce marker after child exit: %v", err)
	}
	if err := validateDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropSentinelFile), desktopArchiveDropSentinel+":"+nonce); err != nil {
		t.Fatalf("archive-drop parent sentinel after child exit: %v", err)
	}
	if err := validateDesktopArchiveDropEnvironmentAfterChild(root); err != nil {
		t.Fatalf("isolated archive-drop environment after child exit: %v", err)
	}

	successName, corruptName, err := desktopArchiveDropNames(nonce)
	if err != nil {
		t.Fatal(err)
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
		t.Fatalf("archive-drop actual install and recovery paths after child exit: %v", err)
	}
	validArchive := filepath.Join(fixtureRoot, successName+".zip")
	corruptArchive := filepath.Join(fixtureRoot, corruptName+".zip")
	for label, path := range map[string]string{"valid archive": validArchive, "corrupt archive": corruptArchive} {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			t.Fatalf("%s parent validation path confinement: %v", label, err)
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("%s must remain a regular fixture file: info=%v err=%v", label, info, err)
		}
	}
	corruptBytes, err := os.ReadFile(corruptArchive)
	if err != nil || !bytes.Equal(corruptBytes, []byte(desktopArchiveDropCorruptBytes)) {
		t.Fatalf("parent-owned corrupt ZIP fixture changed: %q, %v", corruptBytes, err)
	}
	activeStaging := filepath.Join(libraryRoot, "staging")
	if err := requireHiddenSelectionPathWithin(root, activeStaging); err != nil {
		t.Fatalf("active staging root confinement after import: %v", err)
	}
	stagingEntries, err := os.ReadDir(activeStaging)
	if err != nil || len(stagingEntries) != 0 {
		t.Fatalf("active staging entries after drained mixed import=%v err=%v; want empty", stagingEntries, err)
	}

	result := readDesktopArchiveDropResult(t, root)
	if result.Version != 1 || result.Nonce != nonce || result.TaskID == "" || result.LibraryID == "" || result.ModID == "" {
		t.Fatalf("archive-drop child result identity/evidence is incomplete: %+v", result)
	}
	if result.SuccessName != successName || result.FailedBasename != corruptName+".zip" || result.FailureCode != models.UnhandledCompression {
		t.Fatalf("archive-drop child result names/code = %+v; want success %q and failed %q/%q", result, successName, corruptName+".zip", models.UnhandledCompression)
	}
	if result.TerminalStage != string(models.TaskStageTaskPartialFailure) || result.StartedCount != 1 || result.TerminalCount != 1 || result.PartialFailureCount != 1 || result.WorkspaceCompletionCount != 1 {
		t.Fatalf("archive-drop child result lacks one correlated partial completion: %+v", result)
	}
	if result.ModCount != 1 || result.CardCount != 1 || !result.CardVisible || !result.TaskStatusVisible || !result.TaskFailureVisible {
		t.Fatalf("archive-drop child result lacks exact installed-card/Task Center evidence: %+v", result)
	}
	if !filepath.IsAbs(result.InstalledPath) {
		t.Fatalf("reported installed path must be absolute for parent validation: %q", result.InstalledPath)
	}
	if err := requireHiddenSelectionPathWithin(root, result.InstalledPath); err != nil {
		t.Fatalf("reported installed path escapes parent-owned sandbox: %v", err)
	}
	if err := validateRegistryMissingParentPathAncestry(result.InstalledPath, false); err != nil {
		t.Fatalf("reported installed path ancestry: %v", err)
	}
	payloadPath := filepath.Join(result.InstalledPath, "SPT", "user", "mods", successName, "payload.txt")
	if err := requireHiddenSelectionPathWithin(root, payloadPath); err != nil {
		t.Fatalf("parent-validated successful payload path: %v", err)
	}
	payloadInfo, err := os.Lstat(payloadPath)
	if err != nil || !payloadInfo.Mode().IsRegular() || payloadInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("successful payload must be a regular fixture file: info=%v err=%v", payloadInfo, err)
	}
	payload, err := os.ReadFile(payloadPath)
	if err != nil || string(payload) != "test archive" {
		t.Fatalf("parent-read successful archive payload=%q err=%v", payload, err)
	}
	validateDesktopArchiveDropPersistedHistory(t, root, nonce, result, validArchive, corruptArchive)
}

func readDesktopArchiveDropResult(t *testing.T, root string) desktopArchiveDropResult {
	t.Helper()
	path := filepath.Join(root, desktopArchiveDropResultFile)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		t.Fatalf("archive-drop result path confinement: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("archive-drop result must be a regular mode-0600 file: info=%v err=%v", info, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 4096 {
		t.Fatalf("read bounded archive-drop result: bytes=%d err=%v", len(data), err)
	}
	var result desktopArchiveDropResult
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("decode archive-drop result: %v", err)
	}
	return result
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

func validateDesktopArchiveDropPersistedHistory(t *testing.T, root, nonce string, result desktopArchiveDropResult, validArchive, corruptArchive string) {
	t.Helper()
	path := filepath.Join(root, "task-state", "task-history.json")
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		t.Fatalf("persisted Task Center history path confinement: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("persisted Task Center history must be a regular mode-0600 file: info=%v err=%v", info, err)
	}
	entriesInState, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entriesInState) != 1 || entriesInState[0].Name() != filepath.Base(path) {
		t.Fatalf("task state after drained persistence=%v err=%v; want only task-history.json", entriesInState, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read persisted Task Center history: %v", err)
	}
	var history []logic.TaskHistoryEntry
	if err := json.Unmarshal(raw, &history); err != nil {
		t.Fatalf("decode persisted Task Center history: %v", err)
	}
	if len(history) != 1 || history[0].TaskID != result.TaskID || history[0].LibraryID != result.LibraryID || history[0].Operation != "install" || history[0].Status != "partial_failure" {
		t.Fatalf("persisted Task Center history identity/outcome = %+v; want the correlated partial install", history)
	}
	wantLog := logic.TaskProgressLog{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}
	if len(history[0].LogTail) != 1 || history[0].LogTail[0] != wantLog {
		t.Fatalf("persisted Task Center log tail=%+v; want only the allowlisted partial-failure summary", history[0].LogTail)
	}
	for _, privateValue := range []string{
		root, validArchive, corruptArchive, filepath.Base(validArchive), filepath.Base(corruptArchive),
		models.UnhandledCompression, "zip: not a valid zip file", "archivePath", "failures",
	} {
		if privateValue != "" && bytes.Contains(raw, []byte(privateValue)) {
			t.Fatalf("persisted Task Center history contains private archive outcome value %q: %s", privateValue, raw)
		}
	}
	if !strings.Contains(string(raw), "task_partial_failure") {
		t.Fatalf("persisted history omitted its safe partial-failure summary: %s", raw)
	}
	if err := validateDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropMarkerFile), nonce); err != nil {
		t.Fatalf("nonce marker after persisted-history validation: %v", err)
	}
}
