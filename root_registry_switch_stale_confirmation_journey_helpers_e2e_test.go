//go:build e2e && !server

package main

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/screens"
)

func registrySwitchStaleRequireLibrary(t *testing.T, workspace *models.LibraryWorkspace, name string) string {
	t.Helper()
	if workspace == nil {
		t.Fatalf("workspace is nil while resolving %s", name)
	}
	var id string
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.Name == name {
			if id != "" || entry.Summary.ID == "" {
				t.Fatalf("%s library has duplicate or empty identity: %+v", name, workspace.Libraries)
			}
			id = entry.Summary.ID
		}
	}
	if id == "" {
		t.Fatalf("workspace has no resolved %s library: %+v", name, workspace.Libraries)
	}
	return id
}

func registrySwitchStaleAssertWorkspace(t *testing.T, workspace *models.LibraryWorkspace, activeID, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaLibraryRoot, betaLibraryRoot string) {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != activeID {
		t.Fatalf("workspace active library=%v; want %q: %+v", registrySwitchStaleActiveID(workspace), activeID, workspace)
	}
	if len(workspace.Libraries) != 2 {
		t.Fatalf("workspace registered %d libraries; want exactly Alpha and Beta: %+v", len(workspace.Libraries), workspace.Libraries)
	}
	want := map[string]struct{ name, gameRoot, libraryRoot string }{
		alphaID: {name: registrySwitchStaleAlphaName, gameRoot: alphaGameRoot, libraryRoot: alphaLibraryRoot},
		betaID:  {name: registrySwitchStaleBetaName, gameRoot: betaGameRoot, libraryRoot: betaLibraryRoot},
	}
	seen := map[string]bool{}
	for _, entry := range workspace.Libraries {
		if entry.Summary == nil || entry.Stub != nil {
			t.Fatalf("workspace library entry=%+v; want resolved private library", entry)
		}
		summary := entry.Summary
		expected, ok := want[summary.ID]
		if !ok || seen[summary.ID] || summary.Name != expected.name || filepath.Clean(summary.GameRoot) != filepath.Clean(expected.gameRoot) || filepath.Clean(summary.LibraryRoot) != filepath.Clean(expected.libraryRoot) || summary.SPTVersion == nil || *summary.SPTVersion != registrySwitchStaleSPT {
			t.Fatalf("workspace library identity=%+v; want exact Alpha/Beta location and SPT %s", summary, registrySwitchStaleSPT)
		}
		seen[summary.ID] = true
	}
	if len(seen) != 2 || !seen[alphaID] || !seen[betaID] {
		t.Fatalf("workspace library IDs=%v; want distinct Alpha/Beta %q/%q", seen, alphaID, betaID)
	}
	if len(workspace.ModsByLibraryID) != 2 {
		t.Fatalf("empty libraries have %d mod sets; want exactly two: %+v", len(workspace.ModsByLibraryID), workspace.ModsByLibraryID)
	}
	for _, id := range []string{alphaID, betaID} {
		if mods, ok := workspace.ModsByLibraryID[id]; !ok || len(mods) != 0 {
			t.Fatalf("empty library %q mods=%+v present=%t; want empty", id, mods, ok)
		}
		if tools := workspace.ToolsByLibraryID[id]; len(tools) != 0 {
			t.Fatalf("empty library %q has tools: %+v", id, tools)
		}
	}
}

func registrySwitchStaleActiveID(workspace *models.LibraryWorkspace) any {
	if workspace == nil {
		return nil
	}
	return workspace.ActiveLibraryID
}

func registrySwitchStaleComparableWorkspace(workspace *models.LibraryWorkspace) *models.LibraryWorkspace {
	if workspace == nil {
		return nil
	}
	copy := *workspace
	// WorkspaceRevision advances on each observation; all durable fields remain compared.
	copy.WorkspaceRevision = 0
	return &copy
}

func registrySwitchStaleDrainRegistry(state *screens.RegistryState) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return state.WaitForAsyncWorkForTesting(ctx)
}

func awaitRegistrySwitchStaleActivation(t *testing.T, results <-chan registrySwitchStaleForwardedActivation, wantID string) registrySwitchStaleForwardedActivation {
	t.Helper()
	select {
	case result := <-results:
		if result.input.LibraryID != wantID {
			t.Fatalf("forwarded Manage activation ID=%q; want Beta %q", result.input.LibraryID, wantID)
		}
		return result
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for real Manage ActivateLibrary(%q)", wantID)
		return registrySwitchStaleForwardedActivation{}
	}
}

type registrySwitchStaleManageCompletion struct {
	operation string
	err       error
}

func awaitRegistrySwitchStaleManageCompletion(t *testing.T, completions <-chan registrySwitchStaleManageCompletion) registrySwitchStaleManageCompletion {
	t.Helper()
	select {
	case completion := <-completions:
		if completion.operation != registrySwitchStaleOperation {
			t.Fatalf("Manage completion operation=%q; want %q", completion.operation, registrySwitchStaleOperation)
		}
		return completion
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for Manage completion after root invalidation")
		return registrySwitchStaleManageCompletion{}
	}
}

func registrySwitchStaleCloseSearchPaletteIfOpen(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if !tester.HasText("Registry query") {
		return
	}
	registrySwitchStaleClickAccess(t, tester, ui.RoleButton, "Close search")
	if tester.HasText("Registry query") {
		t.Fatalf("Registry search palette remained open after its explicit close action: UI=%q", tester.Texts())
	}
}

func registrySwitchStaleClickAccess(t *testing.T, tester *ui.Tester, role ui.Role, name string) {
	t.Helper()
	node, err := registrySwitchStaleUniqueAccessNode(tester.AccessAll(), role, name)
	if err != nil {
		t.Fatalf("production control %v %q is not unique: %v; UI=%q", role, name, err, tester.Texts())
	}
	viewport := ui.Rect{W: 1200, H: 800}
	if node.Disabled || node.Offscreen || !registrySwitchStaleRectContains(viewport, node.Bounds) {
		t.Fatalf("production control %v %q is not enabled and visible: %+v; UI=%q", role, name, node, tester.Texts())
	}
	if err := tester.Click(name); err != nil {
		t.Fatalf("click production control %v %q: %v; UI=%q", role, name, err, tester.Texts())
	}
}

func waitForRegistrySwitchStaleWarningDismissal(tester *ui.Tester) bool {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if !tester.HasText(registrySwitchStaleWarning) && !tester.HasText("Install anyway") {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return !tester.HasText(registrySwitchStaleWarning) && !tester.HasText("Install anyway")
}

func assertRegistrySwitchStaleRecoveryClean(t *testing.T, paths registrySwitchStalePathSet) {
	t.Helper()
	if err := assertRegistrySwitchStaleRecoveryCleanError(paths); err != nil {
		t.Fatal(err)
	}
}

func assertRegistrySwitchStaleRecoveryCleanError(paths registrySwitchStalePathSet) error {
	if paths.fixtureRoot == "" || len(paths.paths) == 0 || len(paths.libraryRoots) != 2 {
		return fmt.Errorf("recovery path set is incomplete")
	}
	if err := validateHiddenSelectionPaths(paths.fixtureRoot, paths.paths); err != nil {
		return err
	}
	for _, root := range paths.recovery {
		if err := activationSelectionRecoveryClean(root); err != nil {
			return fmt.Errorf("recovery paths at %q: %w", root, err)
		}
	}
	return nil
}
