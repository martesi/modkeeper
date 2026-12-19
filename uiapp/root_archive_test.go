//go:build !js

package uiapp_test

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type dropAttemptBackend struct {
	uiapp.Backend
	installs int
}

func (b *dropAttemptBackend) InstallModArchives(models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.installs++
	return &models.OperationAccepted{Accepted: true, ExecutionID: "drop-execution"}, nil
}

// This component test isolates drop validation and admission with a recording
// installer. The real desktop root/service path is covered by the tagged
// TestHeadlessProductionDesktopRootArchiveDropInstallsRealArchive journey.
func TestDesktopArchiveDropUsesSessionAdmission(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := &dropAttemptBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		return uiapp.RootScreens{
			Library: func(_ uiapp.Theme) { ui.Text("Library") },
			HandleFileDrop: func(paths []string) error {
				workspace, err := b.GetLibraryWorkspace()
				if err != nil || workspace.ActiveLibraryID == nil {
					return fmt.Errorf("active library unavailable: %w", err)
				}
				return screens.InstallArchivesWithAdmission(bus.SessionState(), b, models.InstallModArchivesInput{
					TaskID: "desktop-drop", LibraryID: *workspace.ActiveLibraryID, ArchivePaths: paths,
				})
			},
		}
	})
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	state := bus.SessionState()
	if err := uiapp.DispatchDroppedArchives(state, []string{"mod.txt"}); err == nil {
		t.Fatal("unsupported extension was accepted")
	}
	tester.Frame()
	if !tester.HasText("Archive drop rejected: unsupported archive file") {
		t.Fatalf("drop rejection was not shown: %q", tester.Texts())
	}
	generation := state.BeginRecovery()
	if err := uiapp.DispatchDroppedArchives(state, []string{"mod.zip"}); err == nil {
		t.Fatal("drop during recovery was accepted")
	}
	state.ResolveRecovery(generation)
	if backend.installs != 0 {
		t.Fatalf("drop dispatched during recovery: installs=%d", backend.installs)
	}
	attempt, err := state.BeginTask("older-drop", *state.Workspace().ActiveLibraryID, models.TaskOperationInstall)
	if err != nil {
		t.Fatal(err)
	}
	state.MarkTaskAttemptUnknown(attempt.ClientAttemptID)
	if err := uiapp.DispatchDroppedArchives(state, []string{"mod.7z"}); err == nil {
		t.Fatal("drop overlapped an attempt with unknown outcome")
	}
	if backend.installs != 0 {
		t.Fatalf("drop dispatched while prior outcome was unknown: installs=%d", backend.installs)
	}
}
