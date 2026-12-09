//go:build !js

package uiapp_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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
			Library: func(c *ui.Context, _ uiapp.Theme) { ui.Text(c, "Library") },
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

type browserImportBackend struct {
	uiapp.Backend
	installs int
}

func (b *browserImportBackend) UploadArchive(_ context.Context, filename string, archive io.Reader) (string, error) {
	data, err := io.ReadAll(archive)
	if err != nil {
		return "", err
	}
	if filename != "selected.zip" || string(data) != "archive bytes" {
		return "", errors.New("unexpected browser archive upload")
	}
	return "/server/selected.zip", nil
}

func (b *browserImportBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.installs++
	if len(input.ArchivePaths) != 1 || input.ArchivePaths[0] != "/server/selected.zip" || input.ClientAttemptID == "" {
		return nil, errors.New("browser archive was not admitted through the session")
	}
	if b.installs == 1 {
		return nil, errors.New("simulated install failure")
	}
	return &models.OperationAccepted{Accepted: true, ServerEpoch: "test-epoch", ClientAttemptID: input.ClientAttemptID}, nil
}

func TestBrowserRootArchiveImportCanReselectAfterFailedInstall(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := &browserImportBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	var selectedBackend uiapp.Backend
	var selectionCount int
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		center, centerErr := screens.NewTaskCenter(bus, nil, b)
		selectedBackend = b
		return uiapp.RootScreens{Library: func(c *ui.Context, theme uiapp.Theme) {
			screens.LibraryViewWithActions(c, b, theme, screens.NewLibraryState(), nil, func() {
				selectionCount++
				uploader, ok := b.(uiapp.ArchiveUploader)
				if !ok {
					t.Error("root screen backend does not expose archive upload")
					return
				}
				path, err := uploader.UploadArchive(context.Background(), "selected.zip", bytes.NewBufferString("archive bytes"))
				if err != nil {
					t.Errorf("upload archive: %v", err)
					return
				}
				workspace, err := b.GetLibraryWorkspace()
				if err != nil || workspace.ActiveLibraryID == nil {
					t.Errorf("active library not available: workspace=%+v err=%v", workspace, err)
					return
				}
				taskID := fmt.Sprintf("browser-import-%d", selectionCount)
				attempt, err := b.(interface{ SessionState() *uiapp.SessionState }).SessionState().BeginTask(taskID, *workspace.ActiveLibraryID, models.TaskOperationInstall)
				if err != nil {
					t.Errorf("admit browser archive install: %v", err)
					return
				}
				_, err = b.InstallModArchives(models.InstallModArchivesInput{TaskID: taskID, LibraryID: *workspace.ActiveLibraryID, ClientAttemptID: attempt.ClientAttemptID, ArchivePaths: []string{path}})
				_ = err // Unknown outcomes are retained by the session wrapper.
			}, nil)
		}, TaskCenter: func(c *ui.Context) {
			if centerErr != nil {
				ui.Text(c, centerErr.Error())
				return
			}
			center.View(c)
		}}
	})
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	if _, ok := selectedBackend.(uiapp.ArchiveUploader); !ok {
		t.Fatal("root passed a backend without browser upload capability to screen factory")
	}
	if err := tester.Click("Import archives"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Upload · Library: game") || !tester.HasText("Outcome unknown") {
		t.Fatalf("ambiguous browser install was not immediately visible as unknown: %q", tester.Texts())
	}
	if err := tester.Click("Close task center"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Import archives"); err != nil {
		t.Fatal(err)
	}
	if selectionCount != 2 || backend.installs != 1 {
		t.Fatalf("archive import duplicate was not blocked: selections=%d installs=%d", selectionCount, backend.installs)
	}
}
