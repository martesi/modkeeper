package uiapp_test

import (
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type blockingBackend struct {
	uiapp.Backend
	entered chan struct{}
	release chan struct{}
}

func (b *blockingBackend) GetSettings() (config.AppSettings, error) {
	close(b.entered)
	<-b.release
	return config.DefaultSettings(), nil
}
func (b *blockingBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return &models.LibraryWorkspace{}, nil
}
func (b *blockingBackend) ApplyWindowEffect(*bool) error { return nil }

func TestRootFirstFrameDoesNotBlockOnBackend(t *testing.T) {
	uiapp.RegisterRootScreens(nil)
	backend := &blockingBackend{entered: make(chan struct{}), release: make(chan struct{})}
	bus := uiapp.NewEventBus()
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 800, 600)
	if !tester.HasText("Connecting…") {
		t.Fatalf("first frame was not a loading state: %q", tester.Texts())
	}
	select {
	case <-backend.entered:
	case <-time.After(time.Second):
		t.Fatal("background initialization did not start")
	}
	close(backend.release)
}

func TestRootBoundsBrowserStartupThroughSettings(t *testing.T) {
	backend := &blockingBackend{entered: make(chan struct{}), release: make(chan struct{})}
	uiapp.RegisterRootScreens(nil)
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 800, 600)
	select {
	case <-backend.entered:
	case <-time.After(time.Second):
		t.Fatal("settings request did not start")
	}
	deadline := time.Now().Add(17 * time.Second)
	for !tester.HasText("Could not connect: browser startup timed out") && time.Now().Before(deadline) {
		tester.Frame()
		runtime.Gosched()
	}
	close(backend.release)
	if !tester.HasText("Could not connect: browser startup timed out") {
		t.Fatalf("stalled settings request did not time out startup: %q", tester.Texts())
	}
}

type startupWaitBackend struct {
	uiapp.Backend
	started chan struct{}
	release chan struct{}
}

type startupFailureBackend struct {
	uiapp.Backend
	started chan struct{}
}

func (b *startupFailureBackend) WaitForStartupCheckpoint() error {
	close(b.started)
	return errors.New("checkpoint unavailable")
}

func TestRootSurfacesBrowserInitializationFailure(t *testing.T) {
	fixture := testkit.NewFixture(t)
	uiapp.RegisterRootScreens(nil)
	backend := &startupFailureBackend{Backend: uiapp.NewDesktopBackend(fixture.App, nil), started: make(chan struct{})}
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 800, 600)
	select {
	case <-backend.started:
	case <-time.After(time.Second):
		t.Fatal("browser startup checkpoint was not requested")
	}
	deadline := time.Now().Add(time.Second)
	for !tester.HasText("Could not connect: checkpoint unavailable") && time.Now().Before(deadline) {
		tester.Frame()
		runtime.Gosched()
	}
	if !tester.HasText("Could not connect: checkpoint unavailable") {
		t.Fatalf("initialization failure was not rendered: %q", tester.Texts())
	}
}

func (b *startupWaitBackend) WaitForStartupCheckpoint() error {
	close(b.started)
	<-b.release
	return nil
}

func TestRootWaitsForBrowserStartupCheckpointWithoutLeavingConnecting(t *testing.T) {
	fixture := testkit.NewFixture(t)
	uiapp.RegisterRootScreens(nil)
	backend := &startupWaitBackend{Backend: uiapp.NewDesktopBackend(fixture.App, uiapp.NewEventBus()), started: make(chan struct{}), release: make(chan struct{})}
	tester := ui.NewTester(uiapp.NewRootView(backend, uiapp.NewEventBus()), 800, 600)
	select {
	case <-backend.started:
	case <-time.After(time.Second):
		t.Fatal("startup checkpoint wait did not start")
	}
	for range 10 {
		tester.Frame()
		runtime.Gosched()
	}
	if !tester.HasText("Connecting…") {
		t.Fatalf("root left Connecting before checkpoint completed: %q", tester.Texts())
	}
	close(backend.release)
	waitForRoot(t, tester)
}

type stalledAppearanceBackend struct {
	uiapp.Backend
	entered chan struct{}
	release chan struct{}
}

func (b *stalledAppearanceBackend) ApplyWindowEffect(*bool) error {
	close(b.entered)
	<-b.release
	return nil
}

func TestRootBoundsBrowserStartupThroughAppearance(t *testing.T) {
	fixture := testkit.NewFixture(t)
	uiapp.RegisterRootScreens(nil)
	backend := &stalledAppearanceBackend{
		Backend: uiapp.NewDesktopBackend(fixture.App, uiapp.NewEventBus()),
		entered: make(chan struct{}), release: make(chan struct{}),
	}
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 800, 600)
	select {
	case <-backend.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("startup appearance request did not start")
	}
	deadline := time.Now().Add(17 * time.Second)
	for !tester.HasText("Could not connect: browser startup timed out") && time.Now().Before(deadline) {
		tester.Frame()
		runtime.Gosched()
	}
	close(backend.release)
	if !tester.HasText("Could not connect: browser startup timed out") {
		t.Fatalf("stalled appearance did not time out the whole startup: %q", tester.Texts())
	}
}
