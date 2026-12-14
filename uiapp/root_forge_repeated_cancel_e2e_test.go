//go:build e2e && !js

package uiapp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

// Hold only the actual terminal delivery to recreate the window where the
// backend has accepted Cancel but the Task Center has not seen the outcome.
type heldForgeCancelProgress struct {
	backend.EventSink
	terminal chan struct{}
	release  chan struct{}
}

func (s heldForgeCancelProgress) Progress(event models.TaskProgressEvent) error {
	if event.Operation == models.TaskOperationForgeInstall && event.Stage == models.TaskStageTaskCancelled {
		close(s.terminal)
		<-s.release
	}
	return s.EventSink.Progress(event)
}

func TestHeadlessTaskCenterRepeatedForgeCancelIgnoresSecondClick(t *testing.T) {
	terminal, release := make(chan struct{}), make(chan struct{})
	finishTerminal := sync.OnceFunc(func() { close(release) })
	bus := uiapp.NewEventBus()
	var desktopBackend uiapp.Backend
	fixture := testkit.NewFixtureWithAppSetup(t, func(fixture *testkit.Fixture) func() {
		desktopBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		fixture.App.Sink = heldForgeCancelProgress{EventSink: fixture.App.Sink, terminal: terminal, release: release}
		return observeEventBus(t, bus, fixture.Events)
	})
	defer finishTerminal()
	var downloads atomic.Int32
	downloadStarted := make(chan struct{})
	stopServer := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			fmt.Fprint(w, `{"data":[{"id":1,"guid":"held-forge-guid","name":"Held Forge Mod","slug":"held-forge-mod"}],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/1":
			fmt.Fprint(w, `{"data":{"id":1,"guid":"held-forge-guid","name":"Held Forge Mod","slug":"held-forge-mod"}}`)
		case "/mod/1/versions":
			fmt.Fprintf(w, `{"data":[{"id":2,"version":"1.0.0","link":%q,"content_length":512,"spt_version_constraint":"4.0.11"}],"meta":{"current_page":1,"last_page":1}}`, "http://"+r.Host+"/archive.zip")
		case "/archive.zip":
			if downloads.Add(1) == 1 {
				close(downloadStarted)
			}
			select {
			case <-r.Context().Done():
			case <-stopServer:
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer func() {
		finishTerminal()
		close(stopServer)
		server.Close()
	}()
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = server.URL
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	tester := newSyncTester(t, desktopBackend, bus)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Registry")
	waitForRootText(t, tester, "Held Forge Mod")
	click("Held Forge Mod")
	waitForRootText(t, tester, "Choose version")
	if err := tester.Click("Choose version"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Install 1.0.0")
	click("Install 1.0.0")
	select {
	case <-downloadStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("real Forge service did not start the synthetic archive request")
	}
	click("Tasks")
	waitForRootText(t, tester, "Download · Downloading")
	original := waitForTaskReceipt(t, tester, bus.SessionState(), "registry-1-2")
	control, ok := tester.AccessByRole(ui.RoleButton, "Cancel Download")
	if !ok || control.Offscreen || control.Disabled || !original.Cancellable {
		t.Fatalf("Forge Cancel not available before the first click: %+v", control)
	}
	spot := ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2}
	tester.ClickAt(spot)
	select {
	case <-terminal:
	case <-time.After(5 * time.Second):
		t.Fatal("first Cancel did not cancel the real Forge download")
	}
	tester.Frame()
	pending, found := tester.AccessByRole(ui.RoleButton, "Cancel Download")
	tester.ClickAt(spot) // Repeat a pointer click while the real terminal event is held.
	// On the old checkout, reproduce and save the spurious error even if the
	// terminal result is later allowed to arrive. Normal runs never wait here.
	if found && !pending.Disabled {
		waitForRootText(t, tester, "Could not cancel task: TaskNotCancellable")
		finishTerminal()
		fixture.App.Library.Wait()
		waitForRootText(t, tester, "Cancelled")
		writeTaskActionProof(t, tester, "repeat-cancel-before.png")
		t.Fatalf("repeated Forge Cancel produced a spurious TaskNotCancellable error: %q", tester.Texts())
	}
	writeTaskActionProof(t, tester, "repeat-cancel-pending.png")
	finishTerminal()
	fixture.App.Library.Wait()
	waitForRootText(t, tester, "Cancelled")
	waitForRootText(t, tester, "No active tasks.")
	if tester.HasText("Could not cancel task") {
		t.Fatalf("spurious repeated cancellation error: %q", tester.Texts())
	}
	if !tester.HasText("Retry Download") {
		t.Fatalf("the cancelled attempt is not retryable: %q", tester.Texts())
	}
	attempts := bus.SessionState().TaskAttempts()
	if len(attempts) != 1 || attempts[0].ClientAttemptID != original.ClientAttemptID ||
		attempts[0].Stage != models.TaskStageTaskCancelled || downloads.Load() != 1 {
		t.Fatalf("unexpected attempt count or replacement: %+v, downloads=%d", attempts, downloads.Load())
	}
	if mods := fixture.Workspace().ModsByLibraryID[original.LibraryID]; len(mods) != 0 {
		t.Fatalf("cancelled download added installed mods: %+v", mods)
	}
	writeTaskActionProof(t, tester, "repeat-cancel-after.png")
}
