//go:build e2e && !server

package main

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
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	registryInstallRootEnv  = "MODKEEPER_E2E_REGISTRY_INSTALL_ROOT"
	registryInstallNonceEnv = "MODKEEPER_E2E_REGISTRY_INSTALL_NONCE"
)

func TestHeadlessProductionDesktopRootRegistryInstallsForgeVersion(t *testing.T) {
	root := os.Getenv(registryInstallRootEnv)
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".registry-install-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		runRegistryInstallChild(t, root, nonce)
		return
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("Registry install child root must be absolute, got %q", root)
	}
	marker, err := os.ReadFile(filepath.Join(root, ".registry-install-sandbox"))
	if err != nil || os.Getenv(registryInstallNonceEnv) == "" || string(marker) != os.Getenv(registryInstallNonceEnv) {
		t.Fatalf("Registry install child has no parent-owned fixture proof at %q: %v", root, err)
	}
	registryInstallJourneyChild(t, root)
}

func runRegistryInstallChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestHeadlessProductionDesktopRootRegistryInstallsForgeVersion$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != registryInstallRootEnv && key != registryInstallNonceEnv {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, registryInstallRootEnv+"="+root, registryInstallNonceEnv+"="+nonce)
	// CombinedOutput waits for and reaps the child before this function returns
	// and the parent-owned t.TempDir can be cleaned up.
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Registry install child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Registry install child failed: %v\n%s", err, output)
	}
}

func registryInstallJourneyChild(t *testing.T, root string) {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	var registryStateMu sync.Mutex
	var registryState *screens.RegistryState
	rootInitializationStarted := false
	getRegistryState := func() *screens.RegistryState {
		registryStateMu.Lock()
		defer registryStateMu.Unlock()
		return registryState
	}
	fixture := testkit.NewFixtureAtWithAppSetup(t, filepath.Join(root, "app"), func(fixture *testkit.Fixture) func() {
		// Install the production app-to-event-bus adapter before App.Start.
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production Registry install event: %v", err)
			})
		})
	})
	archiveGate := make(chan struct{})
	archiveRequested := make(chan struct{}, 1)
	var releaseOnce sync.Once
	releaseArchive := func() { releaseOnce.Do(func() { close(archiveGate) }) }
	defer releaseArchive()

	archivePath := fixture.WriteArchive("registry-forge-real", "payload.txt")
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("read valid disposable Forge archive %q: %v", archivePath, err)
	}

	var requestMu sync.Mutex
	var requests []string
	var forgeServer *httptest.Server
	var closeServerOnce sync.Once
	closeForgeServer := func() { closeServerOnce.Do(func() { forgeServer.Close() }) }
	forgeServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestMu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		requestMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			_, _ = fmt.Fprint(w, `{"data":[{"id":41,"guid":"registry-install-guid","name":"Registry Install Fixture","slug":"registry-install-fixture"}],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			_, _ = fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/41":
			_, _ = fmt.Fprint(w, `{"data":{"id":41,"guid":"registry-install-guid","name":"Registry Install Fixture","slug":"registry-install-fixture","description":"Local Forge install journey"}}`)
		case "/mod/41/versions":
			_, _ = fmt.Fprintf(w, `{"data":[{"id":4101,"version":"3.1.4","link":%q,"content_length":%d}],"meta":{"current_page":1,"last_page":1}}`, forgeServer.URL+"/archive.zip", len(archive))
		case "/archive.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="registry-forge-real.zip"`)
			select {
			case archiveRequested <- struct{}{}:
			default:
			}
			select {
			case <-archiveGate:
				_, _ = w.Write(archive)
			case <-r.Context().Done():
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer func() {
		releaseArchive()
		state := getRegistryState()
		// Tester frames and Registry actions run synchronously in this journey.
		// Registry async work starts from those frames/actions; completions only
		// invalidate the view. This journey does not change the query or schedule
		// a debounce, and tester driving has stopped before this defer runs.
		// Therefore the async-work count cannot gain a new producer while it drains.
		err := drainRegistryWarningPreferenceLifecycle(
			func() error {
				phase := "waiting-for-registry-ui"
				if state == nil {
					phase = "root-never-started"
					if rootInitializationStarted {
						phase = "waiting-for-registry-state"
					}
				}
				if _, err := fmt.Fprintf(os.Stderr, "registry-install cleanup phase=%s\n", phase); err != nil {
					t.Errorf("write Registry cleanup phase diagnostic: %v", err)
				}
				return waitForRegistryInstallUIWorkForCleanup(rootInitializationStarted, state)
			},
			func() {
				if _, err := fmt.Fprintln(os.Stderr, "registry-install cleanup phase=waiting-for-backend"); err != nil {
					t.Errorf("write backend cleanup phase diagnostic: %v", err)
				}
				fixture.App.Library.Wait()
			},
			func() {
				if _, err := fmt.Fprintln(os.Stderr, "registry-install cleanup phase=closing-forge-fixture"); err != nil {
					t.Errorf("write Forge cleanup phase diagnostic: %v", err)
				}
				closeForgeServer()
			},
		)
		if err != nil {
			t.Errorf("Registry/backend/Forge cleanup lifecycle failed; child will remain alive until its parent timeout: %v", err)
			// Returning would run fixture t.Cleanup before the parent kills and
			// reaps this child. The parent-owned CommandContext is the only boundary.
			for {
				time.Sleep(time.Hour)
			}
		}
	}()

	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forgeServer.URL
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatalf("configure real Forge service to use local fixture: %v", err)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real backend startup: %v", err)
	}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, eventBus, manage, func(state *screens.RegistryState) {
			registryStateMu.Lock()
			registryState = state
			registryStateMu.Unlock()
		})
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
	// NewRootView starts asynchronous initialization. Mark this before calling it,
	// so cleanup cannot mistake an in-flight root factory for a root never started.
	rootInitializationStarted = true
	tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("Registry install fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	eventCursor := fixture.Events.Cursor()

	if err := tester.Click("Registry"); err != nil {
		t.Fatalf("open production Registry route: %v (UI: %q)", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Registry Install Fixture") {
		t.Fatalf("local Forge result did not appear; UI=%q requests=%v", tester.Texts(), registryInstallRequests(&requestMu, &requests))
	}
	if err := tester.Click("Registry Install Fixture"); err != nil {
		t.Fatalf("open local Forge result details: %v (UI: %q)", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Local Forge install journey") {
		t.Fatalf("Forge detail did not appear; UI=%q requests=%v", tester.Texts(), registryInstallRequests(&requestMu, &requests))
	}
	chooseRegistryVersion(t, tester)
	if !waitForDesktopRootText(t, tester, "Install 3.1.4") {
		t.Fatalf("Forge version action did not appear; UI=%q requests=%v", tester.Texts(), registryInstallRequests(&requestMu, &requests))
	}
	if err := tester.Click("Install 3.1.4"); err != nil {
		t.Fatalf("submit Forge install through production Registry UI: %v (UI: %q)", err, tester.Texts())
	}
	taskID := "registry-41-4101"
	select {
	case <-archiveRequested:
	case <-time.After(10 * time.Second):
		t.Fatalf("Registry install did not reach local Forge archive download; requests=%v UI=%q events=%+v", registryInstallRequests(&requestMu, &requests), tester.Texts(), fixture.Events.Events()[eventCursor:])
	}

	if err := tester.Click("Tasks"); err != nil {
		t.Fatalf("open Task Center during Forge download: %v (UI: %q)", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Download · Downloading") {
		t.Fatalf("Task Center did not render live Forge download progress; UI=%q events=%+v", tester.Texts(), fixture.Events.Events()[eventCursor:])
	}
	releaseArchive()

	workspaceEvent := waitForRegistryInstallCompletion(t, tester, fixture, eventCursor, taskID, libraryID)
	waitForRegistryInstallUIWork(t, getRegistryState())
	fixture.App.Library.Wait()
	if workspaceEvent.Type != models.WorkspaceEventModInstallCompleted {
		t.Fatalf("Forge install workspace event type = %q, want completion", workspaceEvent.Type)
	}
	assertWorkspaceMatchesTaskReceipt(t, workspaceEvent, bus.SessionState())
	failures, ok := workspaceEvent.Failures.([]any)
	if !ok {
		t.Fatalf("Forge install completion failures = %#v (%T), want an empty JSON array", workspaceEvent.Failures, workspaceEvent.Failures)
	}
	if failures == nil || len(failures) != 0 {
		t.Fatalf("Forge install completion failures = %#v, want a present empty JSON array", failures)
	}
	mods := workspaceEvent.Workspace.ModsByLibraryID[libraryID]
	var installed *models.ModSummary
	matchCount := 0
	for i := range mods {
		mod := &mods[i]
		if mod.ForgeID != nil && *mod.ForgeID == 41 && mod.ForgeVersionID != nil && *mod.ForgeVersionID == 4101 {
			matchCount++
			installed = mod
		}
	}
	if matchCount != 1 || installed == nil {
		t.Fatalf("Forge item/version 41/4101 matched %d installed mods in library %q; mods=%+v", matchCount, libraryID, mods)
	}
	if installed.LibraryID != libraryID || installed.InstalledPath == nil {
		t.Fatalf("Forge install record library/path = %q/%v, want library %q and an installed path", installed.LibraryID, installed.InstalledPath, libraryID)
	}
	// The archive payload keeps its internal mod folder. The library's installed
	// record ID is separately normalized from the scanned content hash.
	payloadPath := filepath.Join(*installed.InstalledPath, "SPT", "user", "mods", "registry-forge-real", "payload.txt")
	contents, err := os.ReadFile(payloadPath)
	if err != nil || string(contents) != "test archive" {
		t.Fatalf("installed Forge archive payload %q = %q, %v", payloadPath, contents, err)
	}
	if installed.ForgeID == nil || uint64(*installed.ForgeID) != 41 || installed.ForgeGUID == nil || *installed.ForgeGUID != "registry-install-guid" || installed.ForgeKind == nil || *installed.ForgeKind != models.ForgeKindMod || installed.ForgeVersionID == nil || uint64(*installed.ForgeVersionID) != 4101 || installed.Version == nil || *installed.Version != "3.1.4" {
		t.Fatalf("installed Forge metadata = %+v; want item 41, fixture GUID, mod kind, version 4101 / 3.1.4", installed)
	}
	assertRegistryInstallProgress(t, fixture.Events.Events()[eventCursor:], taskID, libraryID)
	if !waitForDesktopRootText(t, tester, "Completed") {
		t.Fatalf("Task Center did not show completed real Forge install; UI=%q events=%+v", tester.Texts(), fixture.Events.Events()[eventCursor:])
	}

	archiveName := "root-drop-after-forge"
	dropArchive := fixture.WriteArchive(archiveName, "payload.txt")
	dropEventCursor := fixture.Events.Cursor()
	if err := uiapp.DispatchDroppedArchives(bus.SessionState(), []string{dropArchive}); err != nil {
		t.Fatalf("dispatch distinct real archive through desktop root: %v", err)
	}
	dropTaskID := waitForStartedArchiveDropTaskID(t, tester, fixture, dropEventCursor, libraryID)
	if !strings.HasPrefix(dropTaskID, "drop-") || dropTaskID == taskID {
		t.Fatalf("Forge and archive-drop task IDs = %q/%q; want distinct Registry and drop identities", taskID, dropTaskID)
	}
	dropWorkspaceEvent := fixture.WaitForWorkspaceEventAfter(dropEventCursor, models.WorkspaceEventModInstallCompleted, dropTaskID, libraryID)
	waitForRegistryInstallUIWork(t, getRegistryState())
	fixture.App.Library.Wait()
	if dropWorkspaceEvent.Type != models.WorkspaceEventModInstallCompleted {
		t.Fatalf("archive-drop workspace event type = %q, want completion", dropWorkspaceEvent.Type)
	}
	assertWorkspaceMatchesTaskReceipt(t, dropWorkspaceEvent, bus.SessionState())
	if dropWorkspaceEvent.Workspace.ActiveLibraryID == nil || *dropWorkspaceEvent.Workspace.ActiveLibraryID != libraryID {
		t.Fatalf("archive-drop completion workspace active library = %v, want %q", dropWorkspaceEvent.Workspace.ActiveLibraryID, libraryID)
	}
	assertRootArchiveDropPayload(t, dropWorkspaceEvent.Workspace, libraryID, archiveName)
	assertArchiveDropProgress(t, fixture.Events.Events()[dropEventCursor:], dropTaskID, libraryID)
	libraryName := registryInstallLibraryName(t, workspace, libraryID)
	titles := map[string]string{
		taskID:     "Download · Library: " + libraryName,
		dropTaskID: "Import · Library: " + libraryName,
	}
	if !waitForTaskHistoryRows(t, tester, titles, taskID, dropTaskID) {
		t.Fatalf("Task Center did not render both completed task rows: access=%+v", tester.AccessAll())
	}
	viewport := ui.Rect{W: 1200, H: 800}
	ids := []string{taskID, dropTaskID}
	assertTaskHistoryRows(t, tester, ids, titles, "Completed", viewport)
	assertTaskHistoryLogs(t, tester, ids, nil, titles, "Completed", viewport)
	toggleTaskHistoryLog(t, tester, titles[taskID], viewport)
	assertTaskHistoryLogs(t, tester, ids, []string{taskID}, titles, "Completed", viewport)
	toggleTaskHistoryLog(t, tester, titles[dropTaskID], viewport)
	assertTaskHistoryLogs(t, tester, ids, ids, titles, "Completed", viewport)
	toggleTaskHistoryLog(t, tester, titles[taskID], viewport)
	assertTaskHistoryLogs(t, tester, ids, []string{dropTaskID}, titles, "Completed", viewport)
	toggleTaskHistoryLog(t, tester, titles[dropTaskID], viewport)
	assertTaskHistoryLogs(t, tester, ids, nil, titles, "Completed", viewport)
	for _, want := range []string{"GET /mods", "GET /addons", "GET /mod/41", "GET /mod/41/versions", "GET /archive.zip"} {
		if !containsString(registryInstallRequests(&requestMu, &requests), want) {
			t.Errorf("local Forge service did not receive %q; requests=%v", want, registryInstallRequests(&requestMu, &requests))
		}
	}
}

func waitForRegistryInstallCompletion(t *testing.T, tester *ui.Tester, fixture *testkit.Fixture, cursor int, taskID, libraryID string) models.WorkspaceEvent {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		for _, event := range fixture.Events.Events()[cursor:] {
			if event.Kind == "workspace" && event.Workspace.Type == models.WorkspaceEventModInstallCompleted && event.Workspace.TaskID == taskID && event.Workspace.LibraryID == libraryID {
				return event.Workspace
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for real Forge install completion task=%q library=%q; UI=%q events=%+v", taskID, libraryID, tester.Texts(), fixture.Events.Events()[cursor:])
	return models.WorkspaceEvent{}
}

func assertRegistryInstallProgress(t *testing.T, events []testkit.RecordedEvent, taskID, libraryID string) {
	t.Helper()
	started, downloading, completed := false, false, false
	for _, event := range events {
		progress := event.Progress
		if event.Kind != "progress" || progress.TaskID != taskID || progress.LibraryID != libraryID || progress.Operation != models.TaskOperationForgeInstall {
			continue
		}
		started = started || progress.Kind == models.TaskProgressStarted
		downloading = downloading || progress.Stage == models.TaskStageForgeDownload
		completed = completed || progress.Stage == models.TaskStageTaskCompleted
	}
	if !started || !downloading || !completed {
		t.Fatalf("real Forge task progress missing expected lifecycle: started=%t forge_download=%t completed=%t events=%+v", started, downloading, completed, events)
	}
}

func registryInstallRequests(mu *sync.Mutex, requests *[]string) []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), (*requests)...)
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func chooseRegistryVersion(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if !waitForDesktopRootText(t, tester, "Choose version") {
		t.Fatalf("missing version chooser: %q", tester.Texts())
	}
	if err := tester.Click("Choose version"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
}
