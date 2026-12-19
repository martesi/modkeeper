//go:build !js

package uiapp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type cancelRequest struct{ taskID, libraryID string }

type recordingCancelBackend struct {
	uiapp.Backend
	calls chan cancelRequest
}

func (b *recordingCancelBackend) CancelTask(taskID, libraryID string) error {
	b.calls <- cancelRequest{taskID: taskID, libraryID: libraryID}
	return nil
}

func TestRootTaskCenterCancelsExactTaskAndClosesWithKeyboard(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	cancelBackend := &recordingCancelBackend{
		Backend: uiapp.NewDesktopBackend(fixture.App, bus),
		calls:   make(chan cancelRequest, 1),
	}
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(cancelBackend, bus), 1200, 800)
	waitForRoot(t, tester)
	focusRootControl(t, tester, "Tasks")
	tester.Advance(600 * time.Millisecond)
	if !hasTooltip(tester, "Tasks") {
		t.Fatal("focused Tasks launcher did not show its tooltip")
	}
	tester.Key(0, ui.KeyEscape)
	if !tester.Focused("Tasks") || hasTooltip(tester, "Tasks") {
		t.Fatalf("Escape did not dismiss only the Tasks tooltip: focused=%t tree=%+v", tester.Focused("Tasks"), tester.AccessAll())
	}
	workspace := fixture.Workspace()
	libraryID := *workspace.ActiveLibraryID
	taskID := "headless-cancel-exact"
	attemptID := installedTaskCenter.Register(taskID, libraryID, models.TaskOperationSync)
	cancellable := true
	if !bus.SessionState().AdoptReceipt(attemptID, models.OperationAccepted{
		Accepted: true, Cancellable: &cancellable, ExecutionID: "headless-sync-execution", ClientAttemptID: attemptID,
	}) {
		t.Fatal("accepted cancellable Sync receipt was not adopted")
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: taskID, LibraryID: libraryID, Operation: models.TaskOperationSync,
		Sequence: 1, Kind: models.TaskProgressStarted, Stage: models.TaskStageSyncPlan,
	}); err != nil {
		t.Fatal(err)
	}
	installedTaskCenter.ProcessPending()
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Cancel Sync")
	if err := tester.Click("Cancel Sync"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-cancelBackend.calls:
		if got.taskID != taskID || got.libraryID != libraryID {
			t.Fatalf("CancelTask IDs = %+v, want task=%q library=%q", got, taskID, libraryID)
		}
	case <-time.After(time.Second):
		t.Fatal("Task Center did not dispatch CancelTask")
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: taskID, LibraryID: libraryID, Operation: models.TaskOperationSync,
		Sequence: 2, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCancelled,
	}); err != nil {
		t.Fatal(err)
	}
	installedTaskCenter.ProcessPending()
	waitForRootText(t, tester, "Cancelled")
	focusRootControl(t, tester, "Library")
	tester.Key(0, ui.KeyEnter)
	if _, ok := tester.Find("Task Center page"); ok {
		t.Fatalf("keyboard activation did not close Task Center: %q", tester.Texts())
	}
	if !tester.Focused("Library") {
		t.Fatalf("keyboard navigation did not put focus on Library: %q", tester.Texts())
	}
}

func hasTooltip(tester *ui.Tester, name string) bool {
	nodes := tester.Access().Nodes
	for _, element := range nodes {
		if element.Label != name {
			continue
		}
		for parent := element.Parent; parent >= 0; parent = nodes[parent].Parent {
			if nodes[parent].Role == ui.RoleTooltip {
				return true
			}
		}
	}
	return false
}

func TestRootRegistryKeyboardListGridAndNavigationPreserveDetails(t *testing.T) {
	var pathsMu sync.Mutex
	paths := map[string]bool{}
	queries := map[string]bool{}
	forgeFixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pathsMu.Lock()
		paths[r.URL.Path] = true
		queries[r.URL.Query().Get("query")] = true
		pathsMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			if r.URL.Query().Get("query") == "no matching registry entry" {
				fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
			} else {
				fmt.Fprint(w, `{"data":[{"id":33,"guid":"native-registry-guid","name":"Native Registry Mod","slug":"native-registry-mod"}],"meta":{"current_page":1,"last_page":1}}`)
			}
		case "/addons":
			fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/33":
			fmt.Fprint(w, `{"data":{"id":33,"guid":"native-registry-guid","name":"Native Registry Mod","slug":"native-registry-mod","description":"Registry keyboard fixture details"}}`)
		case "/mod/33/versions":
			fmt.Fprint(w, `{"data":[{"id":3301,"version":"1.0.0","link":"https://fixture.invalid/native-mod.zip","content_length":10,"spt_version_constraint":"4.0.11"}],"meta":{"current_page":1,"last_page":1}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer forgeFixture.Close()
	fixture := testkit.NewFixture(t)
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forgeFixture.URL
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Native Registry Mod")
	focusRootControl(t, tester, "List view")
	tester.Key(0, ui.KeyEnter)
	if installedRegistryState.View != "list" {
		t.Fatalf("keyboard selected Registry view %q, want list", installedRegistryState.View)
	}
	focusRootControl(t, tester, "Native Registry Mod")
	tester.Key(0, ui.KeyEnter)
	waitForRootText(t, tester, "Registry keyboard fixture details")
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Configure application preferences")
	if _, ok := tester.Find("Close details"); ok {
		t.Fatal("Registry detail close control remained rendered after leaving Registry")
	}
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Registry keyboard fixture details")
	if _, ok := tester.Find("Close details"); !ok {
		t.Fatalf("Registry details did not persist on return: %q", tester.Texts())
	}
	if err := tester.Click("Close details"); err != nil {
		t.Fatal(err)
	}
	focusRootControl(t, tester, "Grid view")
	tester.Key(0, ui.KeyEnter)
	if installedRegistryState.View != "grid" {
		t.Fatalf("keyboard selected Registry view %q, want grid", installedRegistryState.View)
	}
	focusRootControl(t, tester, "Native Registry Mod")
	tester.Key(0, ui.KeyEnter)
	waitForRootText(t, tester, "Registry keyboard fixture details")
	if err := tester.Click("Close details"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Search Forge"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("no matching registry entry")
	waitForRootText(t, tester, "No Registry results")
	if tester.HasText("Native Registry Mod") {
		t.Fatalf("Registry empty search still rendered the populated result: %q", tester.Texts())
	}
	pathsMu.Lock()
	gotPaths := make(map[string]bool, len(paths))
	for path := range paths {
		gotPaths[path] = true
	}
	pathsMu.Unlock()
	for _, path := range []string{"/mods", "/addons", "/mod/33", "/mod/33/versions"} {
		if !gotPaths[path] {
			t.Errorf("local Forge fixture did not receive %s; paths=%v", path, gotPaths)
		}
	}
	pathsMu.Lock()
	queriedEmpty := queries["no matching registry entry"]
	pathsMu.Unlock()
	if !queriedEmpty {
		t.Error("local Forge fixture did not receive the no-match search query")
	}
}
