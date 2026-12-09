//go:build !js

package screens

import (
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestSettingsSaveReconcilesCurrentWorkspaceWithoutReplacingIt(t *testing.T) {
	fixture := testkit.NewFixture(t)
	state := uiapp.NewSessionState()
	generation := state.BeginRecovery()
	first := models.LibraryWorkspace{ServerEpoch: "settings-epoch", WorkspaceRevision: 1, ActiveLibraryID: stringPointer("old-library")}
	if got := state.ApplyWorkspaceSnapshot(generation, first); got != uiapp.SnapshotApplied {
		t.Fatalf("initial snapshot result = %q", got)
	}
	backend := &settingsSessionBackend{Backend: uiapp.NewDesktopBackend(fixture.App, nil), state: state}
	screen, err := NewSettings(backend)
	if err != nil {
		t.Fatal(err)
	}
	newerGeneration := state.BeginRecovery()
	newer := models.LibraryWorkspace{ServerEpoch: "settings-epoch", WorkspaceRevision: 2, ActiveLibraryID: stringPointer("new-library")}
	if got := state.ApplyWorkspaceSnapshot(newerGeneration, newer); got != uiapp.SnapshotApplied {
		t.Fatalf("new snapshot result = %q", got)
	}
	done := make(chan struct{})
	go func() {
		screen.saveAsync(func(settings *config.AppSettings) { settings.WarnIncompatibleForgeInstall = false })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("settings save did not finish")
	}
	workspace := state.Workspace()
	if workspace == nil || workspace.WorkspaceRevision != 2 || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != "new-library" {
		t.Fatalf("settings save replaced or lost the current authoritative workspace: %+v", workspace)
	}
	if workspace.Settings.WarnIncompatibleForgeInstall {
		t.Fatal("saved warning preference was not reconciled into the workspace")
	}
}

func TestSettingsSaveDoesNotHoldFrameLockAndSerializesConcurrentPatches(t *testing.T) {
	fixture := testkit.NewFixture(t)
	b := &blockingSettingsBackend{Backend: uiapp.NewDesktopBackend(fixture.App, nil), entered: make(chan struct{}, 2), release: make(chan struct{})}
	screen, err := NewSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	b.block = true
	b.mu.Unlock()
	firstDone := make(chan struct{})
	go func() {
		screen.saveAsync(func(settings *config.AppSettings) { settings.EnableModsOnInstall = false })
		close(firstDone)
	}()
	select {
	case <-b.entered:
	case <-time.After(time.Second):
		t.Fatal("first settings read did not start")
	}
	if !screen.mu.TryLock() {
		close(b.release)
		<-firstDone
		t.Fatal("settings frame-state mutex is held during backend call")
	}
	screen.mu.Unlock()
	b.mu.Lock()
	b.block = false
	b.mu.Unlock()
	close(b.release)
	secondDone := make(chan struct{})
	go func() {
		screen.saveAsync(func(settings *config.AppSettings) { settings.WarnIncompatibleForgeInstall = false })
		close(secondDone)
	}()
	select {
	case <-firstDone:
	case <-time.After(time.Second):
		t.Fatal("first settings save did not finish")
	}
	select {
	case <-secondDone:
	case <-time.After(time.Second):
		t.Fatal("second settings save did not finish")
	}
	saved, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if saved.EnableModsOnInstall || saved.WarnIncompatibleForgeInstall {
		t.Fatalf("concurrent patches overwrote one another: %+v", saved)
	}
}
