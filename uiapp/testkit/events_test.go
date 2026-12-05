//go:build !js

package testkit

import (
	"sync"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestRecorderPreservesWorkspaceEventOrderAndWaits(t *testing.T) {
	recorder := NewRecorder()
	waiter := recorder.Subscribe()
	for _, task := range []string{"first", "second"} {
		if err := recorder.Workspace(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: task}); err != nil {
			t.Fatal(err)
		}
	}
	first := waiter.Wait(t, models.WorkspaceEventModInstallCompleted)
	second := waiter.Wait(t, models.WorkspaceEventModInstallCompleted)
	if first.TaskID != "first" || second.TaskID != "second" {
		t.Fatalf("event order = %q, %q", first.TaskID, second.TaskID)
	}
}

func TestRecorderDeepCopiesWorkspacePayloadsAndSupportsConcurrentAccess(t *testing.T) {
	recorder := NewRecorder()
	mods := []models.ModSummary{{Name: "before"}}
	workspace := models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: "task", LibraryID: "library", Workspace: models.LibraryWorkspace{ModsByLibraryID: map[string][]models.ModSummary{"library": mods}}}
	if err := recorder.Workspace(workspace); err != nil {
		t.Fatal(err)
	}
	mods[0].Name = "mutated source"
	got := recorder.Events()
	got[0].Workspace.Workspace.ModsByLibraryID["library"][0].Name = "mutated result"
	if name := recorder.Events()[0].Workspace.Workspace.ModsByLibraryID["library"][0].Name; name != "before" {
		t.Fatalf("recorded payload was aliased: %q", name)
	}

	var group sync.WaitGroup
	for worker := range 8 {
		group.Add(1)
		go func(worker int) {
			defer group.Done()
			for i := range 40 {
				if err := recorder.Workspace(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: "concurrent", LibraryID: "library", Workspace: models.LibraryWorkspace{ModsByLibraryID: map[string][]models.ModSummary{"library": {{Name: string(rune('a' + worker + i%3))}}}}}); err != nil {
					t.Error(err)
				}
				_ = recorder.Events()
			}
		}(worker)
	}
	group.Wait()
}
