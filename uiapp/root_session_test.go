//go:build !js

package uiapp_test

import (
	"encoding/json"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type startupWarningBackend struct {
	uiapp.Backend
	warning string
}

func (b *startupWarningBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.GetLibraryWorkspace()
	if err == nil && workspace != nil {
		workspace.ConfigWarning = &b.warning
	}
	return workspace, err
}

func TestRootRendersSessionStartupWarning(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := &startupWarningBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus), warning: "Keep the recovery backups."}
	registerLibraryOnlyRootScreens()
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	if !tester.HasText("Warning: Keep the recovery backups.") {
		t.Fatalf("root did not render the startup warning: %q", tester.Texts())
	}
}

func TestRootAppliesTaskResetWorkspaceSnapshot(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := uiapp.NewDesktopBackend(fixture.App, bus)
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	if !tester.HasText("Import archives") {
		t.Fatal("fixture should start with an active library")
	}

	if err := publishCurrentWorkspaceReset(bus); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		tester.Frame()
		runtime.Gosched()
		if tester.HasText("Activate a library") {
			break
		}
	}
	if !tester.HasText("Activate a library") {
		t.Fatalf("root Library did not apply reset workspace snapshot: %q", tester.Texts())
	}
	if tester.HasText("Import archives") {
		t.Fatalf("root actions still use pre-reset workspace: %q", tester.Texts())
	}
}

func TestRootResetDuringInitializationIsNotOverwritten(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	settingsBackend := &initializationBlockingBackend{
		Backend: uiapp.NewDesktopBackend(fixture.App, bus),
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	backend := &newerCheckpointBackend{initializationBlockingBackend: settingsBackend}
	registerLibraryOnlyRootScreens()
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	select {
	case <-settingsBackend.entered:
	case <-time.After(time.Second):
		t.Fatal("background initialization did not start")
	}
	if err := publishEmptyWorkspaceReset(bus); err != nil {
		t.Fatal(err)
	}
	close(settingsBackend.release)
	waitForRoot(t, tester)
	if !tester.HasText("Import archives") {
		t.Fatalf("older reset replaced the newer checkpoint workspace: %q", tester.Texts())
	}
	if !tester.HasText("Manage Library") {
		t.Fatalf("screen backend cache did not use the newer checkpoint workspace: %q", tester.Texts())
	}
}

func TestRootUsesBackendWorkspaceWhenOnlyOlderResetExists(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	if err := publishEmptyWorkspaceReset(bus); err != nil {
		t.Fatal(err)
	}
	registerLibraryOnlyRootScreens()
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if !tester.HasText("Import archives") {
		t.Fatalf("older reset replaced the fetched active workspace: %q", tester.Texts())
	}
	if !tester.HasText("Manage Library") {
		t.Fatalf("screen backend cache did not use the fetched workspace: %q", tester.Texts())
	}
}

func TestRootResetDuringScreenFactoryIsNotOverwritten(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	resetErr := make(chan error, 1)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, factoryBus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		resetErr <- publishCurrentWorkspaceReset(bus)
		return libraryOnlyRootScreens(b, factoryBus)
	})
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := <-resetErr; err != nil {
		t.Fatal(err)
	}
	assertRootWorkspaceReset(t, tester)
}

type initializationBlockingBackend struct {
	uiapp.Backend
	entered chan struct{}
	release chan struct{}
}

type newerCheckpointBackend struct {
	*initializationBlockingBackend
}

func (b *newerCheckpointBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	checkpoint, err := b.initializationBlockingBackend.Backend.GetCheckpoint()
	if err != nil || checkpoint == nil {
		return checkpoint, err
	}
	checkpoint.Epoch = "reset-epoch"
	checkpoint.VersionedWorkspace.ServerEpoch = checkpoint.Epoch
	checkpoint.VersionedWorkspace.WorkspaceRevision = 2
	return checkpoint, nil
}

func (b *initializationBlockingBackend) GetSettings() (config.AppSettings, error) {
	close(b.entered)
	<-b.release
	return config.DefaultSettings(), nil
}

func (b *blockingBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	return &models.LibraryCheckpoint{Epoch: "blocking-epoch", VersionedWorkspace: models.LibraryWorkspace{ServerEpoch: "blocking-epoch", WorkspaceRevision: 1}}, nil
}

func registerLibraryOnlyRootScreens() {
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		return libraryOnlyRootScreens(b, bus)
	})
}

func libraryOnlyRootScreens(b uiapp.Backend, bus *uiapp.EventBus) uiapp.RootScreens {
	state := screens.NewLibraryState()
	tasks, tasksErr := screens.NewTaskCenter(bus, nil, b)
	return uiapp.RootScreens{
		Library: func(c *ui.Context, theme uiapp.Theme) {
			screens.LibraryViewWithActions(c, b, theme, state, nil, nil, nil)
		},
		TaskCenter: func(c *ui.Context) {
			if tasksErr != nil {
				ui.Text(c, "Task Center unavailable: "+tasksErr.Error())
				return
			}
			tasks.View(c)
		},
	}
}

func publishEmptyWorkspaceReset(bus *uiapp.EventBus) error {
	data, err := json.Marshal(map[string]any{
		"reason": "future_cursor",
		"epoch":  "reset-epoch",
		"workspace": &models.LibraryWorkspace{
			ServerEpoch: "reset-epoch", WorkspaceRevision: 1,
			Libraries: []models.LibraryEntry{}, ModsByLibraryID: map[string][]models.ModSummary{},
			ToolsByLibraryID: map[string][]models.ToolSummary{},
		},
	})
	if err != nil {
		return err
	}
	return bus.PublishRaw(uiapp.EventReset, data)
}

func publishCurrentWorkspaceReset(bus *uiapp.EventBus) error {
	current := bus.SessionState().Workspace()
	if current == nil || current.ServerEpoch == "" {
		return errors.New("cannot publish reset before a workspace checkpoint")
	}
	workspace := &models.LibraryWorkspace{
		ServerEpoch: current.ServerEpoch, WorkspaceRevision: current.WorkspaceRevision + 1,
		Libraries: []models.LibraryEntry{}, ModsByLibraryID: map[string][]models.ModSummary{},
		ToolsByLibraryID: map[string][]models.ToolSummary{},
	}
	data, err := json.Marshal(map[string]any{"reason": "server_restart", "epoch": current.ServerEpoch, "workspace": workspace})
	if err != nil {
		return err
	}
	return bus.PublishRaw(uiapp.EventReset, data)
}

func assertRootWorkspaceReset(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if !tester.HasText("Activate a library") {
		t.Fatalf("root did not retain reset workspace: %q", tester.Texts())
	}
	if tester.HasText("Import archives") {
		t.Fatalf("initial workspace overwrote reset in root or screen backend: %q", tester.Texts())
	}
}
