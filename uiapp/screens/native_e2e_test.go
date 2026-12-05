//go:build !js

package screens

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

// These tests run the real MyGo widgets against a disposable desktop backend.
// They do not create a native window or require a display server.
func TestNativeHeadlessManagePickerSelectsRealFixtureDirectory(t *testing.T) {
	f := testkit.NewFixture(t)
	b := uiapp.NewDesktopBackend(f.App, nil)
	state := NewManageLibraryState()
	state.Adding = true
	state.BrowsePath = f.Env.Root
	view := testkit.NewView(t, func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), state) }, 900, 700)
	view.RequireText(t, "Create a library")
	view.ClickWhenVisible(t, "Browse game path")
	view.ClickWhenVisible(t, "Open directory game")
	view.ClickWhenVisible(t, "Select this directory")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && state.GameRoot != f.Env.GameRoot {
		view.AdvanceFrame()
		time.Sleep(16 * time.Millisecond)
	}
	if state.GameRoot != f.Env.GameRoot {
		t.Fatalf("selected picker path = %q, want %q", state.GameRoot, f.Env.GameRoot)
	}
}

func TestNativeHeadlessLibraryFiltersSwitchesViewsAndUpdatesMod(t *testing.T) {
	root := os.Getenv("MODKEEPER_NATIVE_LIBRARY_ROOT")
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".native-library-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeHeadlessLibraryFiltersSwitchesViewsAndUpdatesMod$", "-test.count=1")
		cmd.Dir = root
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if key != "MODKEEPER_NATIVE_LIBRARY_ROOT" && key != "MODKEEPER_NATIVE_LIBRARY_NONCE" {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "MODKEEPER_NATIVE_LIBRARY_ROOT="+root, "MODKEEPER_NATIVE_LIBRARY_NONCE="+nonce)
		output, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("bounded Library journey exceeded 60 seconds: %v\n%s", ctx.Err(), output)
		}
		if err != nil {
			t.Fatalf("Library journey subprocess failed: %v\n%s", err, output)
		}
		return
	}
	marker, err := os.ReadFile(filepath.Join(root, ".native-library-sandbox"))
	if err != nil || os.Getenv("MODKEEPER_NATIVE_LIBRARY_NONCE") == "" || string(marker) != os.Getenv("MODKEEPER_NATIVE_LIBRARY_NONCE") {
		t.Fatalf("Library child has no parent-owned fixture proof at %q: %v", root, err)
	}
	f := testkit.NewFixtureAt(t, filepath.Join(root, "fixture"))
	first := f.WriteArchive("native-alpha", "entry.dll")
	second := f.WriteArchive("native-beta", "entry.dll")
	f.InstallArchives(first, second)
	b := uiapp.NewDesktopBackend(f.App, nil)
	workspace := f.Workspace()
	libraryID := *workspace.ActiveLibraryID
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 2 {
		t.Fatalf("installed fixture mods = %d, want 2: %+v", len(mods), mods)
	}
	modIDs := []string{mods[0].ID, mods[1].ID}
	if _, err := b.BulkUpdateMods(models.BulkUpdateModsInput{
		LibraryID: libraryID, ModIDs: modIDs, Action: models.BulkActionDisable,
	}); err != nil {
		t.Fatalf("prepare disabled-mod fixture: %v", err)
	}
	for _, mod := range f.Workspace().ModsByLibraryID[libraryID] {
		if mod.IsEnabled {
			t.Fatalf("bulk-enable fixture must start disabled; %q is enabled", mod.Name)
		}
	}
	state := NewLibraryState()
	completions := make(chan libraryMutationCompletion, 4)
	state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
		completions <- libraryMutationCompletion{operation: operation, err: err}
	})
	view := testkit.NewView(t, func(c *ui.Context) {
		LibraryViewWithActions(c, b, uiapp.Light(), state, nil, nil, nil)
	}, 1200, 800)
	view.ClickWhenVisible(t, "List view")
	for _, mod := range mods {
		view.RequireText(t, mod.Name)
		view.RequireVisible(t, "mod."+mod.ID)
	}
	view.ClickWhenVisible(t, "Grid view")
	for _, mod := range mods {
		view.RequireVisible(t, "library.card."+mod.ID)
		view.RequireNotVisible(t, "mod."+mod.ID)
	}
	view.ClickWhenVisible(t, "List view")
	view.Type(t, "Search mods", mods[0].Name)
	view.RequireText(t, mods[0].Name)
	view.RequireNoText(t, mods[1].Name)
	view.RequireVisible(t, "mod."+mods[0].ID)
	view.RequireNotVisible(t, "mod."+mods[1].ID)
	view.RequireClick(t, "Search mods")
	view.Key(ui.Cmd, ui.KeyA)
	view.Key(0, ui.KeyBackspace)
	view.ClickWhenVisible(t, "Icons view")
	if state.View != "icons" {
		t.Fatalf("selected Library view = %q, want icons", state.View)
	}
	for _, mod := range mods {
		view.RequireVisible(t, "library.card."+mod.ID)
	}
	view.ClickWhenVisible(t, "Select all visible")
	view.ClickWhenVisible(t, "Bulk actions")
	view.ClickWhenVisible(t, "Enable selected")
	if err := waitLibraryMutationCompletion(t, completions, "bulk"); err != nil {
		t.Fatalf("bulk mutation wrapper failed: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	bulkEnabled := false
	for time.Now().Before(deadline) {
		updated := f.Workspace()
		allEnabled := len(updated.ModsByLibraryID[libraryID]) == len(modIDs)
		for _, mod := range updated.ModsByLibraryID[libraryID] {
			allEnabled = allEnabled && mod.IsEnabled
		}
		if allEnabled {
			bulkEnabled = true
			break
		}
		view.AdvanceFrame()
		time.Sleep(16 * time.Millisecond)
	}
	if !bulkEnabled {
		t.Fatalf("UI bulk enable did not complete from the disabled state: %+v", f.Workspace().ModsByLibraryID[libraryID])
	}
	for _, mod := range f.Workspace().ModsByLibraryID[libraryID] {
		if !mod.IsEnabled {
			t.Fatalf("real bulk enable did not enable %q: %+v", mod.Name, f.Workspace().ModsByLibraryID[libraryID])
		}
	}
	view.ClickWhenVisible(t, "List view")
	view.RequireClick(t, "Search mods")
	// Clear the field with MyGo keyboard input, then exercise the real enabled switch.
	view.Key(ui.Cmd, ui.KeyA)
	view.Key(0, ui.KeyBackspace)
	view.ClickWhenVisible(t, "Enabled: "+mods[0].Name)
	if err := waitLibraryMutationCompletion(t, completions, "toggle"); err != nil {
		t.Fatalf("single-mod mutation wrapper failed: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		updated := f.Workspace()
		for _, mod := range updated.ModsByLibraryID[libraryID] {
			if mod.ID == mods[0].ID && !mod.IsEnabled {
				return
			}
		}
		view.AdvanceFrame()
		time.Sleep(16 * time.Millisecond)
	}
	t.Fatalf("real backend did not disable %q: %+v", mods[0].Name, f.Workspace().ModsByLibraryID[libraryID])
}

type libraryMutationCompletion struct {
	operation string
	err       error
}

func waitLibraryMutationCompletion(t *testing.T, completions <-chan libraryMutationCompletion, want string) error {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case completion := <-completions:
		if completion.operation != want {
			t.Fatalf("Library mutation completion operation = %q, want %q", completion.operation, want)
		}
		return completion.err
	case <-timer.C:
		t.Fatalf("timed out waiting for Library %s wrapper completion", want)
		return nil
	}
}

func TestNativeHeadlessRegistryRetriesLocalForgeAndFiltersResults(t *testing.T) {
	var mu sync.Mutex
	failedFirstSearch := false
	queries := []string{}
	paths := []string{}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		query := r.URL.Query().Get("query")
		mu.Lock()
		queries = append(queries, query)
		paths = append(paths, r.URL.Path)
		fail := r.URL.Path == "/mods" && !failedFirstSearch
		if fail {
			failedFirstSearch = true
		}
		mu.Unlock()
		if fail {
			http.Error(w, "fixture outage", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/mod/102" {
			fmt.Fprint(w, `{"data":{"id":102,"guid":"fixture-beta-guid","name":"Fixture Beta","slug":"fixture-beta","description":"Deterministic local Forge fixture"}}`)
			return
		}
		if r.URL.Path == "/mod/102/versions" {
			fmt.Fprint(w, `{"data":[{"id":1002,"version":"1.0.0","link":"https://fixture.invalid/download","content_length":10,"spt_version_constraint":"4.0.11"}],"meta":{"current_page":1,"last_page":1}}`)
			return
		}
		if r.URL.Path == "/addons" {
			if query == "beta" {
				fmt.Fprint(w, `{"data":[{"id":201,"name":"Fixture Add-on Beta","slug":"fixture-addon-beta","mod_id":102,"mod":{"id":102,"guid":"fixture-beta-guid","name":"Fixture Beta"}}],"meta":{"current_page":1,"last_page":1}}`)
			} else {
				fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
			}
			return
		}
		switch query {
		case "beta":
			fmt.Fprint(w, `{"data":[{"id":102,"guid":"fixture-beta-guid","name":"Fixture Beta","slug":"fixture-beta"}],"meta":{"current_page":1,"last_page":1}}`)
		default:
			fmt.Fprint(w, `{"data":[{"id":101,"guid":"fixture-alpha-guid","name":"Fixture Alpha","slug":"fixture-alpha"},{"id":102,"guid":"fixture-beta-guid","name":"Fixture Beta","slug":"fixture-beta"}],"meta":{"current_page":1,"last_page":1}}`)
		}
	}))
	defer fixture.Close()

	f := testkit.NewFixture(t)
	settings, err := f.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = fixture.URL
	if _, err := f.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	b := uiapp.NewDesktopBackend(f.App, nil)
	state := &RegistryState{Backend: b, Theme: uiapp.Light(), ShellLayout: true, Kind: "All", Sort: "Relevance", View: "grid", Page: 1}
	view := testkit.NewView(t, func(c *ui.Context) { RegistryView(c, state) }, 1200, 800)
	view.WaitForText(t, "Retry Search")
	view.RequireText(t, "Forge returned HTTP 503.")
	view.ClickWhenVisible(t, "Retry Search")
	view.WaitForText(t, "Fixture Alpha")
	view.WaitForText(t, "Fixture Beta")
	view.RequireNoText(t, "Forge search failed")
	view.Type(t, "Search Forge", "beta")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		view.AdvanceFrame()
		mu.Lock()
		gotBeta := false
		for _, query := range queries {
			gotBeta = gotBeta || query == "beta"
		}
		mu.Unlock()
		if gotBeta && !view.HasText("Fixture Alpha") && view.HasText("Fixture Beta") {
			break
		}
		time.Sleep(16 * time.Millisecond)
	}
	view.RequireText(t, "Fixture Beta")
	view.RequireNoText(t, "Fixture Alpha")
	view.ClickWhenVisible(t, "Add-ons")
	view.RequireText(t, "Fixture Add-on Beta")
	view.RequireNotVisible(t, "Fixture Beta")
	view.ClickWhenVisible(t, "Mods")
	view.RequireText(t, "Fixture Beta")
	view.RequireNotVisible(t, "Fixture Add-on Beta")
	view.ClickWhenVisible(t, "Fixture Beta")
	view.WaitForText(t, "Close details")
	view.WaitForText(t, "Deterministic local Forge fixture")
	view.ClickWhenVisible(t, "Close details")
	mu.Lock()
	defer mu.Unlock()
	if !failedFirstSearch {
		t.Fatal("local Forge fixture did not exercise the initial error")
	}
	var gotBeta bool
	for _, query := range queries {
		if query == "beta" {
			gotBeta = true
		}
	}
	if !gotBeta {
		t.Fatalf("real backend Forge requests did not forward the filter query: %v", queries)
	}
	for _, want := range []string{"/mod/102", "/mod/102/versions"} {
		found := false
		for _, path := range paths {
			found = found || path == want
		}
		if !found {
			t.Errorf("local Forge fixture did not receive detail request %s; paths=%v", want, paths)
		}
	}
}

func TestNativeHeadlessTaskCenterRendersSimulatedEventsAndPersistsHistory(t *testing.T) {
	f := testkit.NewFixture(t)
	b := uiapp.NewDesktopBackend(f.App, nil)
	workspace := f.Workspace()
	libraryID := *workspace.ActiveLibraryID
	bus := uiapp.NewEventBus()
	store := NewDesktopTaskHistoryStore(t.TempDir())
	center, err := NewTaskCenter(bus, store, b)
	if err != nil {
		t.Fatal(err)
	}
	attemptID := center.Register("headless-sync", libraryID, models.TaskOperationSync)
	if attemptID == "" {
		t.Fatal("Task Center did not register the fixture attempt")
	}
	registered := bus.SessionState().TaskAttempts()
	if len(registered) != 1 || registered[0].ClientAttemptID != attemptID {
		t.Fatalf("Task Center attempt registration = %+v, want client attempt %q", registered, attemptID)
	}
	view := ui.NewTester(center.View, 700, 600)
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: "headless-sync", LibraryID: libraryID, ClientAttemptID: attemptID, Operation: models.TaskOperationSync,
		Sequence: 1, Kind: models.TaskProgressStarted, Stage: models.TaskStageSyncPlan,
	}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	waitForTaskCenterText(t, view, "sync · sync_plan")
	percent := 42.0
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: "headless-sync", LibraryID: libraryID, ClientAttemptID: attemptID, Operation: models.TaskOperationSync,
		Sequence: 2, Kind: models.TaskProgressProgress, Stage: models.TaskStageSyncDeploy, Percent: &percent,
	}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	waitForTaskCenterText(t, view, "sync · sync_deploy")
	progress, found := view.AccessByRole(ui.RoleProgress, "Working")
	if !found || progress.Now != percent {
		t.Fatalf("visible Task Center progress = %+v, found=%v; want %g%%", progress, found, percent)
	}
	updated := bus.SessionState().TaskAttempts()
	if len(updated) != 1 || updated[0].ClientAttemptID != attemptID || updated[0].Percent == nil || *updated[0].Percent != percent {
		t.Fatalf("Task Center progress lost its admitted client attempt: %+v, want %q at %g%%", updated, attemptID, percent)
	}
	if center.ActiveCount() != 1 {
		t.Fatalf("active simulated task count = %d, want 1", center.ActiveCount())
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: "headless-sync", LibraryID: libraryID, ClientAttemptID: attemptID, Operation: models.TaskOperationSync,
		Sequence: 3, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted,
	}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	waitForTaskCenterText(t, view, "Latest task completed")
	if center.ActiveCount() != 0 {
		t.Fatalf("active tasks after simulated completion = %d, want 0", center.ActiveCount())
	}
	reloaded, err := NewTaskCenter(uiapp.NewEventBus(), store, b)
	if err != nil {
		t.Fatal(err)
	}
	if history := reloaded.History(); len(history) != 1 || history[0].TaskID != "headless-sync" || history[0].Status != "success" {
		t.Fatalf("persisted Task Center history = %+v", history)
	}
	reloadedView := testkit.NewView(t, reloaded.View, 700, 600)
	reloadedView.RequireText(t, "Completed")
}

func waitForTaskCenterText(t *testing.T, tester *ui.Tester, text string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if tester.HasText(text) {
			return
		}
		tester.Frame()
		time.Sleep(16 * time.Millisecond)
	}
	t.Fatalf("Task Center did not render %q before deadline: %q", text, tester.Texts())
}
