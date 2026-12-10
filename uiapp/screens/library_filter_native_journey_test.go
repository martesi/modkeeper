//go:build !js

package screens

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestNativeHeadlessLibraryFiltersSwitchesViewsAndUpdatesMod(t *testing.T) {
	root := os.Getenv("MODKEEPER_NATIVE_LIBRARY_ROOT")
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".native-library-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeHeadlessLibraryFiltersSwitchesViewsAndUpdatesMod$", "-test.count=1")
		cmd.Dir = root
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if key != "MODKEEPER_NATIVE_LIBRARY_ROOT" && key != "MODKEEPER_NATIVE_LIBRARY_NONCE" {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "MODKEEPER_NATIVE_LIBRARY_ROOT="+root, "MODKEEPER_NATIVE_LIBRARY_NONCE="+nonce)
		output, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("bounded Library journey exceeded 60 seconds: %v\n%s", ctx.Err(), output)
		}
		if err != nil {
			t.Fatalf("Library journey subprocess failed: %v\n%s", err, output)
		}
		return
	}
	marker, err := os.ReadFile(filepath.Join(root, ".native-library-sandbox"))
	if err != nil || os.Getenv("MODKEEPER_NATIVE_LIBRARY_NONCE") == "" || string(marker) != os.Getenv("MODKEEPER_NATIVE_LIBRARY_NONCE") {
		t.Fatalf("Library child has no parent-owned fixture proof at %q: %v", root, err)
	}
	f := testkit.NewFixtureAt(t, filepath.Join(root, "fixture"))
	archives := []string{
		writeNativeClientArchive(t, f, "orbit-alpha"),
		writeNativeClientArchive(t, f, "lunar-beta"),
		f.WriteArchive("lunar-gamma", "entry.dll"),
		f.WriteArchive("orbit-delta", "entry.dll"),
	}
	f.InstallArchives(archives...)
	b := uiapp.NewDesktopBackend(f.App, nil)
	workspace := f.Workspace()
	libraryID := *workspace.ActiveLibraryID
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 4 {
		t.Fatalf("installed fixture mods = %d, want 4: %+v", len(mods), mods)
	}
	wantTypes := map[string]models.ModType{
		"orbit-alpha": models.ModTypeClient,
		"lunar-beta":  models.ModTypeClient,
		"lunar-gamma": models.ModTypeServer,
		"orbit-delta": models.ModTypeServer,
	}
	idsByName := make(map[string]string, len(wantTypes))
	seenIDs := make(map[string]bool, len(mods))
	modIDs := make([]string, 0, len(mods))
	for _, mod := range mods {
		wantType, expected := wantTypes[mod.Name]
		if !expected || mod.ID == "" || idsByName[mod.Name] != "" || seenIDs[mod.ID] || mod.Type != wantType {
			t.Fatalf("installed fixture mod does not match expected identity/type: %+v", mod)
		}
		idsByName[mod.Name] = mod.ID
		seenIDs[mod.ID] = true
		modIDs = append(modIDs, mod.ID)
	}
	if len(idsByName) != len(wantTypes) {
		t.Fatalf("real install workspace has incomplete fixture IDs: %+v", idsByName)
	}
	if _, err := b.BulkUpdateMods(models.BulkUpdateModsInput{
		LibraryID: libraryID, ModIDs: modIDs, Action: models.BulkActionDisable,
	}); err != nil {
		t.Fatalf("prepare disabled-mod fixture: %v", err)
	}
	for _, mod := range f.Workspace().ModsByLibraryID[libraryID] {
		if mod.IsEnabled {
			t.Fatalf("UI bulk-enable fixture must start disabled; %q is enabled", mod.Name)
		}
	}
	alphaID, betaID := idsByName["orbit-alpha"], idsByName["lunar-beta"]
	gammaID, deltaID := idsByName["lunar-gamma"], idsByName["orbit-delta"]
	allIDs := []string{alphaID, betaID, gammaID, deltaID}
	namesByID := map[string]string{alphaID: "orbit-alpha", betaID: "lunar-beta", gammaID: "lunar-gamma", deltaID: "orbit-delta"}

	state := NewLibraryState()
	completions := make(chan libraryMutationCompletion, 8)
	state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
		completions <- libraryMutationCompletion{operation: operation, err: err}
	})
	view := testkit.NewView(t, func(c *ui.Context) {
		LibraryViewWithActions(c, b, uiapp.Light(), state, nil, nil, nil)
	}, 1200, 800)
	view.ClickWhenVisible(t, "List view")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, allIDs...)
	view.ClickWhenVisible(t, "Grid view")
	for _, mod := range mods {
		view.RequireVisible(t, "Mod details: "+mod.Name)
		view.RequireNotVisible(t, "Mod row: "+mod.Name)
	}
	view.ClickWhenVisible(t, "List view")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, allIDs...)
	view.ClickWhenVisible(t, "Grid view")
	for _, mod := range mods {
		view.RequireVisible(t, "Mod details: "+mod.Name)
	}
	view.ClickWhenVisible(t, "Select all visible")
	view.ClickWhenVisible(t, "Bulk actions")
	view.ClickWhenVisible(t, "Enable selected")
	if err := waitLibraryMutationCompletion(t, completions, "bulk"); err != nil {
		t.Fatalf("bulk mutation wrapper failed: %v", err)
	}
	waitForLibraryEnabledState(t, view, f, libraryID, enabledStates(allIDs, true))
	view.ClickWhenVisible(t, "List view")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, allIDs...)
	view.ClickWhenVisible(t, "Enabled: lunar-beta")
	if err := waitLibraryMutationCompletion(t, completions, "toggle"); err != nil {
		t.Fatalf("lunar-beta toggle wrapper failed: %v", err)
	}
	waitForLibraryEnabledState(t, view, f, libraryID, map[string]bool{
		alphaID: true, betaID: false, gammaID: true, deltaID: true,
	})
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, allIDs...)
	view.ClickWhenVisible(t, "Enabled: orbit-delta")
	if err := waitLibraryMutationCompletion(t, completions, "toggle"); err != nil {
		t.Fatalf("orbit-delta toggle wrapper failed: %v", err)
	}
	waitForLibraryEnabledState(t, view, f, libraryID, map[string]bool{
		alphaID: true, betaID: false, gammaID: true, deltaID: false,
	})
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, allIDs...)

	view.Type(t, "Search mods", "orbit")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, alphaID, deltaID)
	clearLibrarySearch(t, view)
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, allIDs...)
	view.ClickWhenVisible(t, "Filter")
	view.ClickWhenVisible(t, "Enabled only")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, alphaID, gammaID)
	view.ClickWhenVisible(t, "Filter")
	view.ClickWhenVisible(t, "Disabled only")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, betaID, deltaID)
	view.ClickWhenVisible(t, "Filter")
	view.ClickWhenVisible(t, "All statuses")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, allIDs...)
	view.ClickWhenVisible(t, "Mod type")
	view.ClickWhenVisible(t, "Client mods")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, alphaID, betaID)
	view.ClickWhenVisible(t, "Mod type")
	view.ClickWhenVisible(t, "Server mods")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, gammaID, deltaID)
	view.ClickWhenVisible(t, "Mod type")
	view.ClickWhenVisible(t, "All types")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, allIDs...)
	view.Type(t, "Search mods", "orbit")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, alphaID, deltaID)
	view.ClickWhenVisible(t, "Filter")
	view.ClickWhenVisible(t, "Enabled only")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, alphaID)
	view.ClickWhenVisible(t, "Mod type")
	view.ClickWhenVisible(t, "Server mods")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs)
	view.ClickWhenVisible(t, "Filter")
	view.ClickWhenVisible(t, "All statuses")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, deltaID)
	view.ClickWhenVisible(t, "Filter")
	view.ClickWhenVisible(t, "Disabled only")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, deltaID)
	view.ClickWhenVisible(t, "Mod type")
	view.ClickWhenVisible(t, "All types")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, deltaID)
	clearLibrarySearch(t, view)
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, betaID, deltaID)
	view.ClickWhenVisible(t, "Mod type")
	view.ClickWhenVisible(t, "Client mods")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, betaID)
	view.ClickWhenVisible(t, "Filter")
	view.ClickWhenVisible(t, "All statuses")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, alphaID, betaID)
	view.ClickWhenVisible(t, "Mod type")
	view.ClickWhenVisible(t, "All types")
	requireLibraryVisibleIDs(t, view, namesByID, allIDs, allIDs...)
}

func enabledStates(ids []string, enabled bool) map[string]bool {
	states := make(map[string]bool, len(ids))
	for _, id := range ids {
		states[id] = enabled
	}
	return states
}

func clearLibrarySearch(t *testing.T, view *testkit.View) {
	t.Helper()
	view.RequireClick(t, "Search mods")
	view.Key(ui.Cmd, ui.KeyA)
	view.Key(0, ui.KeyBackspace)
}

func requireLibraryVisibleIDs(t *testing.T, view *testkit.View, namesByID map[string]string, allIDs []string, visibleIDs ...string) {
	t.Helper()
	wanted := make(map[string]bool, len(visibleIDs))
	for _, id := range visibleIDs {
		wanted[id] = true
	}
	for _, id := range allIDs {
		if wanted[id] {
			view.RequireVisible(t, "Mod row: "+namesByID[id])
			continue
		}
		view.RequireNotVisible(t, "Mod row: "+namesByID[id])
	}
}

func waitForLibraryEnabledState(t *testing.T, view *testkit.View, f *testkit.Fixture, libraryID string, want map[string]bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mods := f.Workspace().ModsByLibraryID[libraryID]
		matched := len(mods) == len(want)
		seen := make(map[string]bool, len(mods))
		for _, mod := range mods {
			enabled, expected := want[mod.ID]
			matched = matched && expected && mod.IsEnabled == enabled
			seen[mod.ID] = true
		}
		for id := range want {
			matched = matched && seen[id]
		}
		if matched {
			return
		}
		view.AdvanceFrame()
		time.Sleep(16 * time.Millisecond)
	}
	t.Fatalf("backend enabled state did not become %+v: %+v", want, f.Workspace().ModsByLibraryID[libraryID])
}

func writeNativeClientArchive(t *testing.T, f *testkit.Fixture, name string) string {
	t.Helper()
	path := filepath.Join(f.Env.Root, name+".zip")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, err := archive.Create("BepInEx/plugins/" + name + "/" + name + ".dll")
	if err != nil {
		_ = archive.Close()
		_ = file.Close()
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("native client fixture")); err != nil {
		_ = archive.Close()
		_ = file.Close()
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

type libraryMutationCompletion struct {
	operation string
	err       error
}

func waitLibraryMutationCompletion(t *testing.T, completions <-chan libraryMutationCompletion, want string) error {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case completion := <-completions:
		if completion.operation != want {
			t.Fatalf("Library mutation completion operation = %q, want %q", completion.operation, want)
		}
		return completion.err
	case <-timer.C:
		t.Fatalf("timed out waiting for Library %s wrapper completion", want)
		return nil
	}
}
