package uiapp_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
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
func (b *blockingBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	return nil, nil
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

func TestRootBoundsDesktopStartupThroughSettings(t *testing.T) {
	backend := &blockingBackend{entered: make(chan struct{}), release: make(chan struct{})}
	uiapp.RegisterRootScreens(nil)
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 800, 600)
	select {
	case <-backend.entered:
	case <-time.After(time.Second):
		t.Fatal("settings request did not start")
	}
	deadline := time.Now().Add(17 * time.Second)
	for !tester.HasText("Could not connect: desktop startup timed out") && time.Now().Before(deadline) {
		tester.Frame()
		runtime.Gosched()
	}
	close(backend.release)
	if !tester.HasText("Could not connect: desktop startup timed out") {
		t.Fatalf("stalled settings request did not time out startup: %q", tester.Texts())
	}
}
