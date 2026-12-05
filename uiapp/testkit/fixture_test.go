//go:build !js

package testkit

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestFixtureUsesTempConfigAndRealBackend(t *testing.T) {
	f := NewFixture(t)
	if !within(f.Env.Root, f.ConfigPath) {
		t.Fatalf("config path %q is outside temp root %q", f.ConfigPath, f.Env.Root)
	}
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 {
		t.Fatalf("workspace lacks created library: %+v", workspace)
	}
	if _, err := os.Stat(f.ConfigPath); err != nil {
		t.Fatalf("config path not created: %v", err)
	}
	archive := f.WriteArchive("fixture-mod", "Fixture.dll")
	events := f.Events.Subscribe()
	f.InstallArchives(archive)
	workspace = f.Workspace()
	if len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) == 0 {
		t.Fatal("real archive install did not change workspace")
	}
	event := events.Wait(t, models.WorkspaceEventModInstallCompleted)
	if event.LibraryID != *workspace.ActiveLibraryID {
		t.Fatalf("event for library %q, want %q", event.LibraryID, *workspace.ActiveLibraryID)
	}
	f.Reload()
	if f.Workspace().ActiveLibraryID == nil {
		t.Fatal("reloaded backend lost active library")
	}
}

func TestReloadThenImmediateCleanupWaitsForStartup(t *testing.T) {
	f := NewFixture(t)
	f.Reload()
	// Cleanup runs immediately after this test body. It must join initial-load
	// work as well as admitted library tasks for both application instances.
}

func TestWriteArchiveRejectsTraversalWithoutChangingOutsideFile(t *testing.T) {
	f := NewFixture(t)
	sentinel := filepath.Join(filepath.Dir(f.Env.Root), "escape.zip")
	want := []byte("outside sentinel")
	if err := os.WriteFile(sentinel, want, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(sentinel) })
	path, err := f.TryWriteArchive("../escape", "module.dll")
	if err == nil {
		t.Fatalf("traversal archive unexpectedly created at %q", path)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != string(want) {
		t.Fatalf("outside sentinel changed by archive path %q: %q, %v", path, got, err)
	}
}

func TestFixtureWaitsForMatchingInstallOutcome(t *testing.T) {
	f := NewFixture(t)
	workspace := f.Workspace()
	libraryID := *workspace.ActiveLibraryID
	firstPath := f.WriteArchive("first", "first.dll")
	first := f.InstallArchives(firstPath)
	if first.TaskID != "test-install-001" {
		t.Fatalf("first completion task = %q", first.TaskID)
	}
	secondPath := f.WriteArchive("second", "second.dll")
	second := f.InstallArchives(secondPath)
	if second.TaskID != "test-install-002" || second.LibraryID != libraryID {
		t.Fatalf("wait returned stale completion: %+v", second)
	}
	badArchive := filepath.Join(f.Env.Root, "bad.zip")
	if err := os.WriteFile(badArchive, []byte("not a zip"), 0600); err != nil {
		t.Fatal(err)
	}
	failed := f.InstallArchives(badArchive)
	failureCount := 0
	if failed.Failures != nil {
		failureCount = reflect.ValueOf(failed.Failures).Len()
	}
	if failed.TaskID != "test-install-003" || failureCount == 0 {
		t.Fatalf("failed install outcome was not matched: %+v", failed)
	}
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) && (len(rel) < 3 || rel[:3] != ".."+string(filepath.Separator))
}
