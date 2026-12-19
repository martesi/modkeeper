//go:build !js

package uiapp

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestDesktopRegistryScopePreservesBusyTransitionAdmission(t *testing.T) {
	fixture := testkit.NewFixture(t)
	fixture.InstallArchives(fixture.WriteArchive("busy-registry-scope", "package.json"))
	backend := NewDesktopBackend(fixture.App, NewEventBus()).(*desktopBackend)
	checkpoint, err := backend.GetCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	workspace := checkpoint.VersionedWorkspace
	if workspace.ActiveLibraryID == nil || workspace.RegistryScopeToken == "" {
		t.Fatal("fixture did not establish a Registry admission token")
	}
	input := models.ActivateLibraryInput{LibraryID: *workspace.ActiveLibraryID}

	reached, release := make(chan struct{}), make(chan struct{})
	finishSync := sync.OnceFunc(func() { close(release) })
	defer finishSync()
	var holdDeploy sync.Once
	receipt, err := fixture.App.Library.SyncMods(models.SyncModsInput{
		TaskID: "busy-registry-scope", LibraryID: input.LibraryID,
	}, func(event models.TaskProgressEvent) error {
		if event.Stage == models.TaskStageSyncDeploy {
			holdDeploy.Do(func() {
				close(reached)
				<-release
			})
		}
		return nil
	})
	if err != nil || receipt == nil || !receipt.Accepted {
		t.Fatalf("admit fixture Sync: receipt=%+v err=%v", receipt, err)
	}
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("fixture Sync did not reach deployment")
	}
	if before := fixture.App.Library.TryWorkspace(); before != nil {
		t.Fatal("held Sync unexpectedly allowed a coherent before-snapshot")
	}

	busy := make(chan error, 1)
	go func() {
		_, err := backend.ActivateLibrary(input)
		busy <- err
	}()
	select {
	case err := <-busy:
		var coded *models.Error
		if !errors.As(err, &coded) || coded.Code != models.LibraryBusy {
			t.Fatalf("activation during held Sync = %v, want LibraryBusy", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("activation waited behind held Sync instead of returning LibraryBusy")
	}
	key, generation, err := backend.registryScopeToken.snapshot()
	claims, valid := decodeRegistrySearchScopeToken(key, workspace.RegistryScopeToken)
	if err != nil || !valid || claims.ScopeGeneration != generation {
		t.Fatal("failed busy activation retired the existing Registry admission token")
	}

	// Model Sync finishing between the optional before-snapshot and activation.
	// Even a successful activation of the same library must refresh authority
	// when there was no coherent prior scope to compare.
	updated, err := backend.mutateRegistryScope(func() (*models.LibraryWorkspace, error) {
		finishSync()
		fixture.App.Library.Wait()
		return fixture.App.ActivateLibrary(input)
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated == nil || updated.RegistryScopeToken == "" || updated.RegistryScopeToken == workspace.RegistryScopeToken {
		t.Fatal("successful activation with no before-snapshot did not refresh Registry authority")
	}
}
