package uiapp

import (
	"errors"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

type matchDurabilityBackend struct {
	Backend
	matchErr  error
	workspace models.LibraryWorkspace
	reads     int
	matches   int
}

func (b *matchDurabilityBackend) ForgeMatchInstalledMod(models.ForgeMatchInstalledModInput) (*models.LibraryWorkspace, error) {
	b.matches++
	return nil, b.matchErr
}

func (b *matchDurabilityBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	b.reads++
	return &b.workspace, nil
}

func TestRootMatchRefreshesWorkspaceOnlyForPublishedDurabilityWarning(t *testing.T) {
	for _, tc := range []struct {
		code         string
		wantRead     int
		wantRevision uint64
	}{
		{models.IOError, 0, 1},
		{models.ForgeMatchDurabilityUnconfirmed, 1, 2},
	} {
		t.Run(tc.code, func(t *testing.T) {
			state := NewSessionState()
			if got := state.ApplyWorkspaceSnapshot(state.Generation(), versionedWorkspace("fixture-epoch", 1)); got != SnapshotApplied {
				t.Fatalf("initial synthetic workspace: %v", got)
			}
			stub := &matchDurabilityBackend{matchErr: models.Fail(tc.code), workspace: versionedWorkspace("fixture-epoch", 2)}
			root := &rootScreenBackend{Backend: stub, state: state}
			_, err := root.ForgeMatchInstalledMod(models.ForgeMatchInstalledModInput{})
			if !errors.Is(err, stub.matchErr) || stub.reads != tc.wantRead || stub.matches != 1 ||
				state.Workspace().WorkspaceRevision != tc.wantRevision {
				t.Fatalf("Match replaced error or did unexpected work: %v; reads=%d, commands=%d, revision=%d",
					err, stub.reads, stub.matches, state.Workspace().WorkspaceRevision)
			}
		})
	}
}
