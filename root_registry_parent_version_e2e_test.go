//go:build e2e && !server

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type registryMissingParentParentVersionJourney struct {
	fixtureRoot, libraryRoot, gameRoot string
	libraryID, installedModID          string
	archivePath, payloadPath           string
	fixture                            *testkit.Fixture
	requestMu                          *sync.Mutex
	requests                           *[]registryMissingParentRequest
	archiveRequests                    *int
	countedBackend                     *registryInstallSubmissionCounter
	bus                                *uiapp.EventBus
	registryState                      *screens.RegistryState
	tester                             *ui.Tester
	viewport                           ui.Rect
}

func continueRegistryMissingParentParentVersionJourney(t *testing.T, journey registryMissingParentParentVersionJourney) {
	t.Helper()
	journey.requestMu.Lock()
	*journey.requests = nil
	*journey.archiveRequests = 0
	journey.requestMu.Unlock()
	for index, tc := range []struct {
		name, version, status string
		versionID             uint64
		installDisabled       bool
	}{
		{
			name: "incompatible parent version", versionID: registryMissingParentParentVersionIncompatible,
			version: "0.9.0", status: "Parent version does not satisfy requirement", installDisabled: true,
		},
		{
			name: "compatible parent version", versionID: registryMissingParentParentVersionCompatible,
			version: "1.2.0", status: "Parent requirement satisfied", installDisabled: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if journey.registryState == nil || journey.registryState.Backend == nil || journey.bus == nil {
				t.Fatal("production Registry backend and root session must be initialized before matching the parent")
			}
			filesBeforeMatch := registryMissingParentParentVersionFilesystemSnapshot(t, journey)
			matched, err := journey.registryState.Backend.ForgeMatchInstalledMod(models.ForgeMatchInstalledModInput{
				LibraryID: journey.libraryID, InstalledModID: journey.installedModID,
				Kind: models.ForgeKindMod, ItemID: registryMissingParentParentID, VersionID: tc.versionID,
			})
			if err != nil {
				t.Fatalf("match the real archive-backed parent through the production Registry backend to Forge version %s: %v", tc.version, err)
			}
			sessionWorkspace := journey.bus.SessionState().Workspace()
			backendWorkspace := journey.fixture.Workspace()
			for label, workspace := range map[string]*models.LibraryWorkspace{
				"production match result": matched,
				"production session":      sessionWorkspace,
				"persisted real backend":  backendWorkspace,
			} {
				if err := validateRegistryMatchedParentWorkspace(workspace, journey.libraryID, journey.installedModID, tc.versionID, tc.version); err != nil {
					t.Fatalf("%s does not contain the exact matched parent identity/version before UI assertion: %v", label, err)
				}
			}
			if !reflect.DeepEqual(registryMissingParentComparableWorkspace(matched), registryMissingParentComparableWorkspace(sessionWorkspace)) {
				t.Fatalf("production match result differs from the updated session workspace: result=%+v session=%+v", matched, sessionWorkspace)
			}
			filesAfterMatch := registryMissingParentParentVersionFilesystemSnapshot(t, journey)
			if err := assertRegistryParentMatchChangedOnlyManifest(filesBeforeMatch, filesAfterMatch, journey); err != nil {
				t.Fatalf("production parent match changed unexpected fixture files: %v", err)
			}
			if err := requireHiddenSelectionPathWithin(journey.fixtureRoot, journey.payloadPath); err != nil {
				t.Fatalf("matched parent payload escaped the private fixture: %v", err)
			}
			if payload, err := os.ReadFile(journey.payloadPath); err != nil || string(payload) != "test archive" {
				t.Fatalf("matched parent archive payload = %q, %v", payload, err)
			}
			assertRegistryMatchedParentForgeRequests(t, journey, index == 0)

			journey.requestMu.Lock()
			*journey.requests = nil
			*journey.archiveRequests = 0
			journey.requestMu.Unlock()
			workspaceBefore := registryMissingParentComparableWorkspace(sessionWorkspace)
			backendWorkspaceBefore := registryMissingParentComparableWorkspace(backendWorkspace)
			filesBefore := registryMissingParentParentVersionFilesystemSnapshot(t, journey)

			if err := journey.tester.Click("Library"); err != nil {
				t.Fatalf("leave the Registry route to refresh its real workspace: %v; UI=%q", err, journey.tester.Texts())
			}
			if err := journey.tester.Click("Registry"); err != nil {
				t.Fatalf("reopen the production Registry route: %v; UI=%q", err, journey.tester.Texts())
			}
			if !waitForDesktopRootText(t, journey.tester, tc.status) || !waitForDesktopRootText(t, journey.tester, "Install 1.0.0") {
				t.Fatalf("Registry did not render parent status %q with the add-on version: UI=%q", tc.status, journey.tester.Texts())
			}
			if err := journey.registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
				t.Fatalf("drain Registry work after rendering parent version %s: %v", tc.version, err)
			}
			if err := validateRegistryMissingParentSearchState(journey.registryState); err != nil {
				t.Fatalf("Registry search changed while rendering parent version %s: %v", tc.version, err)
			}
			if err := validateRegistryMissingParentDetailAccess(journey.tester.AccessAll(), journey.viewport, tc.status, tc.installDisabled); err != nil {
				t.Fatalf("parent version %s UI status or add-on Install state is incorrect: %v; nodes=%+v", tc.version, err, journey.tester.AccessAll())
			}
			assertRegistryMatchedParentNoInstall(t, journey)

			workspaceAfter := registryMissingParentComparableWorkspace(journey.bus.SessionState().Workspace())
			if !reflect.DeepEqual(workspaceBefore, workspaceAfter) {
				t.Fatalf("passive Registry parent-version view changed the production session workspace: before=%+v after=%+v", workspaceBefore, workspaceAfter)
			}
			backendWorkspaceAfter := registryMissingParentComparableWorkspace(journey.fixture.Workspace())
			if !reflect.DeepEqual(backendWorkspaceBefore, backendWorkspaceAfter) {
				t.Fatalf("passive Registry parent-version view changed the persisted backend workspace: before=%+v after=%+v", backendWorkspaceBefore, backendWorkspaceAfter)
			}
			filesAfter := registryMissingParentParentVersionFilesystemSnapshot(t, journey)
			if !reflect.DeepEqual(filesBefore, filesAfter) {
				t.Fatalf("passive Registry parent-version view changed fixture, archive, install, deployment, config, or task-state files: before=%v after=%v", filesBefore, filesAfter)
			}
			assertEmptyHiddenSelectionRecoveryRoots(t, journey.libraryRoot)
		})
	}
}

func assertRegistryParentMatchChangedOnlyManifest(before, after map[string]string, journey registryMissingParentParentVersionJourney) error {
	manifestPath := filepath.Join(journey.libraryRoot, "manifest.toml")
	fixtureRelativeManifest, err := filepath.Rel(journey.fixtureRoot, manifestPath)
	if err != nil {
		return fmt.Errorf("resolve fixture manifest path: %w", err)
	}
	allowed := map[string]bool{
		"fixture:" + fixtureRelativeManifest: true,
		"library:manifest.toml":              true,
	}
	for key, value := range before {
		if allowed[key] {
			continue
		}
		if afterValue, ok := after[key]; !ok || afterValue != value {
			return fmt.Errorf("unexpected file change at %q: before=%q after=%q present=%t", key, value, afterValue, ok)
		}
	}
	for key, value := range after {
		if allowed[key] {
			continue
		}
		if beforeValue, ok := before[key]; !ok || beforeValue != value {
			return fmt.Errorf("unexpected new or changed file at %q: before=%q after=%q present=%t", key, beforeValue, value, ok)
		}
	}
	for key := range allowed {
		beforeValue, beforeExists := before[key]
		afterValue, afterExists := after[key]
		if !beforeExists || !afterExists || beforeValue == afterValue {
			return fmt.Errorf("expected library manifest change at %q: before=%q present=%t after=%q present=%t", key, beforeValue, beforeExists, afterValue, afterExists)
		}
	}
	return nil
}

func validateRegistryMatchedParentWorkspace(workspace *models.LibraryWorkspace, libraryID, installedModID string, versionID uint64, version string) error {
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID {
		return fmt.Errorf("active workspace/library = %+v/%v, want %q", workspace, workspaceActiveLibraryID(workspace), libraryID)
	}
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 1 {
		return fmt.Errorf("installed parent count=%d, want exactly one archive-backed parent: %+v", len(mods), mods)
	}
	mod := mods[0]
	if mod.ID != installedModID || mod.Source == nil || *mod.Source != models.ModSourceForge || mod.ForgeKind == nil || *mod.ForgeKind != models.ForgeKindMod || mod.ForgeID == nil || uint64(*mod.ForgeID) != registryMissingParentParentID || mod.ForgeGUID == nil || *mod.ForgeGUID != registryMissingParentParentGUID || mod.ForgeVersionID == nil || uint64(*mod.ForgeVersionID) != versionID || mod.Version == nil || *mod.Version != version {
		return fmt.Errorf("installed parent identity/version=%+v, want Forge mod %d/%s version %d/%s", mod, registryMissingParentParentID, registryMissingParentParentGUID, versionID, version)
	}
	if mod.InstalledPath == nil {
		return fmt.Errorf("matched Forge parent has no real installed archive path: %+v", mod)
	}
	return nil
}

func assertRegistryMatchedParentForgeRequests(t *testing.T, journey registryMissingParentParentVersionJourney, requireRequests bool) {
	t.Helper()
	requests := registryMissingParentRequests(journey.requestMu, journey.requests)
	if len(requests) == 0 {
		if requireRequests {
			t.Fatal("real Forge parent match did not request its parent detail and versions from the local Forge service")
		}
		return
	}
	if err := assertRegistryMissingParentRequestLedger(requests, map[string]int{
		registryMissingParentParentPath: 1, registryMissingParentParentVersionsPath: 1,
	}); err != nil {
		t.Fatalf("real Forge parent matching request ledger: %v; requests=%+v", err, requests)
	}
}

func assertRegistryMatchedParentNoInstall(t *testing.T, journey registryMissingParentParentVersionJourney) {
	t.Helper()
	if downloads, installs := journey.countedBackend.counts(); downloads != 0 || installs != 0 {
		t.Fatalf("passive parent-version detail submitted install commands: ForgeDownloadVersion=%d InstallModArchives=%d", downloads, installs)
	}
	if attempts := journey.bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("passive parent-version detail admitted backend task attempts: %+v", attempts)
	}
	journey.requestMu.Lock()
	archiveRequests := *journey.archiveRequests
	journey.requestMu.Unlock()
	if archiveRequests != 0 {
		t.Fatalf("passive parent-version detail requested %d Forge archives", archiveRequests)
	}
	if requests := registryMissingParentRequests(journey.requestMu, journey.requests); len(requests) != 0 {
		t.Fatalf("passive parent-version detail made unexpected Forge requests: %+v", requests)
	}
}

func registryMissingParentParentVersionFilesystemSnapshot(t *testing.T, journey registryMissingParentParentVersionJourney) map[string]string {
	t.Helper()
	return registryMissingParentFilesystemSnapshot(t, map[string]string{
		"fixture": journey.fixtureRoot, "game": journey.gameRoot, "library": journey.libraryRoot,
		"seed archive": journey.archivePath,
		"config":       journey.fixture.ConfigPath, "task state": desktopTaskStateDir,
	})
}
