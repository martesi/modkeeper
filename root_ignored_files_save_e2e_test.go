//go:build e2e

package main

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type rejectedIgnoreWriteBackend struct {
	uiapp.Backend
	entered, release chan struct{}
	synced           chan string
	rejected         bool
}

func (b *rejectedIgnoreWriteBackend) SaveSettings(s config.AppSettings) (config.AppSettings, error) {
	if !b.rejected {
		b.rejected = true
		close(b.entered)
		<-b.release
		return config.AppSettings{}, errors.New("fixture write rejected")
	}
	return b.Backend.SaveSettings(s)
}

func (b *rejectedIgnoreWriteBackend) SyncMods(input models.SyncModsInput) (*models.OperationAccepted, error) {
	s, err := b.GetSettings()
	if err != nil {
		return nil, err
	}
	receipt, err := b.Backend.SyncMods(input)
	b.synced <- s.IgnoredFiles
	return receipt, err
}

func TestProductionSyncAfterRejectedIgnoredFilesSave(t *testing.T) {
	f := testkit.NewFixture(t)
	f.InstallArchives(f.WriteArchive("example", "entry.dll"))
	bus := uiapp.NewEventBus()
	b := &rejectedIgnoreWriteBackend{Backend: uiapp.NewDesktopBackend(f.App, bus), entered: make(chan struct{}), release: make(chan struct{}), synced: make(chan string, 1)}
	defer func() {
		select {
		case <-b.release:
		default:
			close(b.release)
		}
	}()
	tester := ui.NewTester(RootView(b, bus), 1200, 900)
	defer tester.Close()
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	field, ok := tester.AccessByRole(ui.RoleTextField, "Ignored files")
	if !ok {
		t.Fatal("missing ignored files")
	}
	tester.ClickAt(field.Bounds.Center())
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("re:^NOTICE$")
	if err := tester.Click("Library"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("blur save did not start")
	}
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	close(b.release)
	if !waitForDesktopRootText(t, tester, "The library operation failed: Ignored files were not saved. Retry in Settings.") {
		t.Fatalf("missing actionable error: %v", tester.Texts())
	}
	select {
	case got := <-b.synced:
		t.Fatalf("Sync ran with %q", got)
	default:
	}
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("stale task attempts: %+v", attempts)
	}
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for tester.HasText("Retry") && time.Now().Before(deadline) {
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	if tester.HasText("Retry") {
		t.Fatal("retry did not finish")
	}
	if err := tester.Click("Library"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-b.synced:
		if got != "re:^NOTICE$" {
			t.Fatalf("Sync used %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Sync blocked after retry")
	}
	f.App.Library.Wait()
}
