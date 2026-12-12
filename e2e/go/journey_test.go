package goe2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

func TestRealServerLibraryArchiveAndSyncJourney(t *testing.T) {
	h := startHarness(t)
	game := fixtureGame(t, h.root)

	var workspace models.LibraryWorkspace
	command(t, h, "CreateLibrary", map[string]any{"gameRoot": game}, &workspace)
	if len(workspace.Libraries) != 1 {
		t.Fatalf("CreateLibrary returned %d libraries, want 1", len(workspace.Libraries))
	}
	libraryID := workspace.Libraries[0].Summary.ID
	command(t, h, "ActivateLibrary", models.ActivateLibraryInput{LibraryID: libraryID}, &workspace)
	assertActiveLibrary(t, workspace, libraryID)

	response, err := h.post("/api/archive", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("archive upload route returned %d, want 404", response.StatusCode)
	}
	archive := "fixture-mod.zip"
	data, err := os.ReadFile(filepath.Join("testdata", archive))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.root, archive), data, 0600); err != nil {
		t.Fatal(err)
	}
	var home struct {
		Path      string
		Available bool
	}
	command(t, h, "listHostImportDirectory", "", &home)
	if !home.Available {
		t.Fatal("host home is not available")
	}
	var accepted models.OperationAccepted
	command(t, h, "installHostModPaths", models.InstallModArchivesInput{
		TaskID: "go-e2e-install", LibraryID: libraryID, ArchivePaths: []string{path.Join(home.Path, archive)},
	}, &accepted)
	if !accepted.Accepted {
		t.Fatal("host path install did not accept the task")
	}
	waitProgressEvent(t, h, "go-e2e-install")
	installEvent := waitWorkspaceEvent(t, h, "mod_install_completed", "go-e2e-install")
	if installEvent == nil {
		t.Fatal("install completion event was not observed")
	}
	workspace = getWorkspace(t, h)
	installedMods := workspace.ModsByLibraryID[libraryID]
	if len(installedMods) != 1 {
		t.Fatalf("workspace contains %d installed mods, want 1: %#v", len(installedMods), installedMods)
	}
	modID := installedMods[0].ID

	command(t, h, "BulkUpdateMods", models.BulkUpdateModsInput{
		LibraryID: libraryID, ModIDs: []string{modID}, Action: models.BulkActionDisable,
	}, &workspace)
	assertModEnabled(t, workspace, libraryID, modID, false)
	modManifest := filepath.Join(game, ".mod_keeper", "mods", modID, "manifest.toml")
	assertPersistedModEnabled(t, modManifest, false)
	command(t, h, "BulkUpdateMods", models.BulkUpdateModsInput{
		LibraryID: libraryID, ModIDs: []string{modID}, Action: models.BulkActionEnable,
	}, &workspace)
	assertModEnabled(t, workspace, libraryID, modID, true)
	assertPersistedModEnabled(t, modManifest, true)
	h.restart(t)
	workspace = getWorkspace(t, h)
	assertModEnabled(t, workspace, libraryID, modID, true)

	mods := filepath.Join(game, ".mod_keeper", "mods")
	entries, err := os.ReadDir(mods)
	if err != nil || len(entries) != 1 {
		t.Fatalf("installed mod files: entries=%d err=%v", len(entries), err)
	}
	payload := filepath.Join(mods, entries[0].Name(), "BepInEx", "plugins", "FixtureMod", "fixture.dll")
	if got, err := os.ReadFile(payload); err != nil || string(got) != "fixture payload" {
		t.Fatalf("installed payload = %q, %v", got, err)
	}

	var syncAccepted models.OperationAccepted
	command(t, h, "SyncMods", models.SyncModsInput{TaskID: "go-e2e-sync", LibraryID: libraryID}, &syncAccepted)
	if !syncAccepted.Accepted {
		t.Fatal("SyncMods did not accept the task")
	}
	waitProgressEvent(t, h, "go-e2e-sync")
	waitWorkspaceEvent(t, h, "sync_completed", "go-e2e-sync")
	deployed := filepath.Join(game, "BepInEx", "plugins", "FixtureMod", "fixture.dll")
	if got, err := os.ReadFile(deployed); err != nil || string(got) != "fixture payload" {
		t.Fatalf("deployed payload = %q, %v", got, err)
	}
}

func TestRealServerSettingsPersistAcrossRestart(t *testing.T) {
	h := startHarness(t)
	dark := config.AppSettings{Theme: config.ThemeDark, AccentColor: "default", Language: "en-US", EnableModsOnInstall: true, WarnIncompatibleForgeInstall: true}
	var saved config.AppSettings
	command(t, h, "SaveSettings", dark, &saved)
	if saved.Theme != config.ThemeDark {
		t.Fatalf("saved theme = %q, want dark", saved.Theme)
	}
	assertConfigUnderRoot(t, h)
	h.restart(t)
	var loaded config.AppSettings
	command(t, h, "GetSettings", nil, &loaded)
	if loaded.Theme != config.ThemeDark {
		t.Fatalf("restarted theme = %q, want dark", loaded.Theme)
	}
}

func TestRealServerPolicyAndPathBrowsingUseTemporaryTree(t *testing.T) {
	h := startHarness(t)
	game := fixtureGame(t, h.root)
	var workspace models.LibraryWorkspace
	command(t, h, "CreateLibrary", map[string]any{"gameRoot": game}, &workspace)
	if len(workspace.Libraries) == 0 {
		t.Fatal("CreateLibrary returned no library")
	}
	libraryID := workspace.Libraries[0].Summary.ID
	policyInput := models.SetDeploymentPolicyInput{
		LibraryID: libraryID, TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy,
	}
	policySupported := workspace.Libraries[0].Summary.HostRuntime == "linux"
	if !policySupported && os.Getenv("CI") == "true" {
		t.Fatalf("Linux CI host was detected as %q; expected an eligible non-WSL Linux runtime", workspace.Libraries[0].Summary.HostRuntime)
	}
	if !policySupported {
		err := h.Command("SetDeploymentPolicy", policyInput, &workspace)
		if err == nil || !strings.Contains(err.Error(), "this runtime and deployment method have not been verified") {
			t.Fatalf("SetDeploymentPolicy on host %q returned %v, want the unsupported-platform rejection", workspace.Libraries[0].Summary.HostRuntime, err)
		}
	} else {
		command(t, h, "SetDeploymentPolicy", policyInput, &workspace)
	}
	policyFile := filepath.Join(game, ".mod_keeper", "manifest.toml")
	policy, err := os.ReadFile(policyFile)
	if err != nil {
		t.Fatalf("read deployment policy manifest: %v", err)
	}
	if policySupported && !strings.Contains(string(policy), `targetRuntime = "linux"`) {
		t.Fatalf("policy was not persisted: %s (%v)", policy, err)
	}
	if !policySupported && strings.Contains(string(policy), `targetRuntime = "linux"`) {
		t.Fatalf("unsupported deployment policy was persisted: %s", policy)
	}
	h.restart(t)
	var reopened models.LibraryWorkspace
	command(t, h, "GetLibraryWorkspace", nil, &reopened)
	var reopenedLibrary *models.LibrarySummary
	for _, entry := range reopened.Libraries {
		if entry.Summary != nil && entry.Summary.ID == libraryID {
			reopenedLibrary = entry.Summary
			break
		}
	}
	if reopenedLibrary == nil {
		t.Fatalf("library %q was missing after server restart", libraryID)
	}
	if policySupported && (reopenedLibrary.TargetRuntime != models.TargetLinux || reopenedLibrary.DeploymentMethod != models.DeploymentMethodCopy) {
		t.Fatalf("reopened deployment policy = %q/%q, want linux/copy", reopenedLibrary.TargetRuntime, reopenedLibrary.DeploymentMethod)
	}

	var home string
	command(t, h, "HomeDirectory", nil, &home)
	if home != h.root {
		t.Fatalf("HomeDirectory() = %q, want isolated root %q", home, h.root)
	}
	child := filepath.Join(h.root, "browse-target")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	var directories []json.RawMessage
	command(t, h, "ListDirectory", map[string]string{"path": h.root}, &directories)
	if len(directories) == 0 {
		t.Fatal("ListDirectory returned no entries for the temporary root")
	}
	assertConfigUnderRoot(t, h)
}

func TestNoServerStateLeaksOutsideTemporaryRoots(t *testing.T) {
	h := startHarness(t)
	game := fixtureGame(t, h.root)
	var workspace models.LibraryWorkspace
	command(t, h, "CreateLibrary", map[string]any{"gameRoot": game}, &workspace)
	assertConfigUnderRoot(t, h)
	for _, path := range []string{h.configDir, h.dataDir, h.cacheDir, h.tempDir, filepath.Join(game, ".mod_keeper")} {
		if !pathWithin(h.root, path) {
			t.Errorf("server state path escaped temporary root: %q (root %q)", path, h.root)
		}
	}
}

func TestServerRejectsForeignOriginWithoutExecutingCommand(t *testing.T) {
	h := startHarness(t)
	const sentinel = "foreign-origin-must-not-be-saved"
	body, err := json.Marshal(map[string]any{
		"name": "SaveSettings",
		"input": map[string]any{
			"theme": "dark", "accentColor": sentinel, "language": "en-US",
			"enableModsOnInstall": true, "warnIncompatibleForgeInstall": true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, h.url+"/api/command", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://foreign.invalid")
	request.Header.Set("X-Modkeeper-Request", "1")
	response, err := h.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign-origin mutation returned HTTP %d, want 403: %s", response.StatusCode, responseBody)
	}
	if got := strings.TrimSpace(string(responseBody)); got != "same-origin request required" {
		t.Fatalf("foreign-origin rejection body = %q", got)
	}
	configFile := filepath.Join(h.configDir, "Modkeeper", "config.toml")
	if persisted, err := os.ReadFile(configFile); err == nil {
		if strings.Contains(string(persisted), sentinel) {
			t.Fatal("foreign-origin SaveSettings command changed backend state")
		}
	} else if !os.IsNotExist(err) {
		t.Fatalf("inspect config after rejected request: %v", err)
	}
}

func fixtureGame(t *testing.T, root string) string {
	t.Helper()
	game := filepath.Join(root, "game")
	for name, contents := range map[string]string{
		filepath.Join("SPT", "SPT.Server.exe"):                       "fixture",
		filepath.Join("SPT", "user", "sptRegistry", "registry.json"): `{"SPT_Version":"SPT 4.0.11 - 278e72"}`,
		"EscapeFromTarkov.exe":                                       "fixture",
	} {
		path := filepath.Join(game, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return game
}

func command(t *testing.T, h *harness, name string, input, output any) {
	t.Helper()
	if err := h.Command(name, input, output); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func getWorkspace(t *testing.T, h *harness) models.LibraryWorkspace {
	t.Helper()
	var workspace models.LibraryWorkspace
	command(t, h, "GetLibraryWorkspace", nil, &workspace)
	return workspace
}

func waitWorkspaceEvent(t *testing.T, h *harness, eventType, taskID string) json.RawMessage {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	var cursor uint64
	for time.Now().Before(deadline) {
		events, next, err := h.EventsAfter(cursor)
		if err != nil {
			t.Fatalf("read events after %d: %v", cursor, err)
		}
		cursor = next
		for _, event := range events {
			if event.Kind != "workspace" {
				continue
			}
			var data struct {
				Type   string `json:"type"`
				TaskID string `json:"taskId"`
			}
			if err := json.Unmarshal(event.Data, &data); err != nil {
				t.Fatalf("decode workspace event: %v", err)
			}
			if data.Type == eventType && data.TaskID == taskID {
				return event.Data
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s event for task %s", eventType, taskID)
	return nil
}

func waitProgressEvent(t *testing.T, h *harness, taskID string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	var cursor uint64
	for time.Now().Before(deadline) {
		events, next, err := h.EventsAfter(cursor)
		if err != nil {
			t.Fatalf("read events after %d: %v", cursor, err)
		}
		cursor = next
		for _, event := range events {
			if event.Kind != "progress" {
				continue
			}
			var data struct {
				TaskID string `json:"taskId"`
			}
			if err := json.Unmarshal(event.Data, &data); err != nil {
				t.Fatalf("decode progress event: %v", err)
			}
			if data.TaskID == taskID {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for progress event for task %s", taskID)
}

func assertActiveLibrary(t *testing.T, workspace models.LibraryWorkspace, want string) {
	t.Helper()
	if workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != want {
		t.Fatalf("active library = %v, want %q", workspace.ActiveLibraryID, want)
	}
}

func assertModEnabled(t *testing.T, workspace models.LibraryWorkspace, libraryID, modID string, enabled bool) {
	t.Helper()
	for _, mod := range workspace.ModsByLibraryID[libraryID] {
		if mod.ID == modID {
			if mod.IsEnabled != enabled {
				t.Fatalf("mod %s enabled = %t, want %t", modID, mod.IsEnabled, enabled)
			}
			return
		}
	}
	t.Fatalf("mod %s not found in workspace", modID)
}

func assertPersistedModEnabled(t *testing.T, path string, enabled bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "isActive = true"
	if !enabled {
		want = "isActive = false"
	}
	if !strings.Contains(string(data), want) {
		t.Fatalf("manifest does not contain %q:\n%s", want, data)
	}
}

func assertConfigUnderRoot(t *testing.T, h *harness) {
	t.Helper()
	configPath := filepath.Join(h.configDir, "Modkeeper", "config.toml")
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("config not written under isolated XDG root %q: %v", configPath, err)
	}
	if !pathWithin(h.root, configPath) {
		t.Fatalf("config path escaped temporary root: %q", configPath)
	}
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
