//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	rootArchiveDropRootEnv  = "MODKEEPER_E2E_ARCHIVE_DROP_ROOT"
	rootArchiveDropNonceEnv = "MODKEEPER_E2E_ARCHIVE_DROP_NONCE"
)

func TestHeadlessProductionDesktopRootArchiveDropInstallsRealArchive(t *testing.T) {
	root := os.Getenv(rootArchiveDropRootEnv)
	if root == "" {
		runRootArchiveDropJourney(t)
		return
	}
	validateRootArchiveDropSandbox(t, root, os.Getenv(rootArchiveDropNonceEnv))
	rootArchiveDropJourneyChild(t, root)
}

func runRootArchiveDropJourney(t *testing.T) {
	t.Helper()
	// Keep the fixture root in the parent until the bounded child process exits.
	// This also contains root/UI goroutines that may outlive the child test body.
	root := t.TempDir()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".desktop-archive-drop-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestHeadlessProductionDesktopRootArchiveDropInstallsRealArchive$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == rootArchiveDropRootEnv || key == rootArchiveDropNonceEnv {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, rootArchiveDropRootEnv+"="+root, rootArchiveDropNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded root archive-drop journey exceeded 60 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("root archive-drop child failed: %v\n%s", err, output)
	}
}

func validateRootArchiveDropSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	if !filepath.IsAbs(root) {
		t.Fatalf("archive-drop child root must be absolute, got %q", root)
	}
	marker, err := os.ReadFile(filepath.Join(root, ".desktop-archive-drop-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("archive-drop child has no parent-owned fixture proof at %q: %v", root, err)
	}
}

func rootArchiveDropJourneyChild(t *testing.T, root string) {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")

	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	fixture := testkit.NewFixtureAtWithAppSetup(t, filepath.Join(root, "fixture"), func(fixture *testkit.Fixture) func() {
		// App.Start binds this sink to the real library service.
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production root event: %v", err)
			})
		})
	})
	archive := fixture.WriteArchive("root-drop-real", "payload.txt")
	uiapp.RegisterRootScreens(desktopRootScreens)
	tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)

	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	eventCursor := fixture.Events.Cursor()
	// This calls the production root's registered desktop file-drop callback.
	// No backend or service events are substituted by the test.
	if err := uiapp.DispatchDroppedArchives(bus.SessionState(), []string{archive}); err != nil {
		t.Fatalf("dispatch real archive through desktop root: %v", err)
	}

	var taskID string
	var foundTask bool
	for _, attempt := range bus.SessionState().TaskAttempts() {
		if attempt.Operation == models.TaskOperationInstall && attempt.LibraryID == libraryID && strings.HasPrefix(attempt.TaskID, "drop-") {
			taskID = attempt.TaskID
			foundTask = true
			break
		}
	}
	if !foundTask {
		t.Fatalf("production root did not admit a desktop-drop install attempt: %+v", bus.SessionState().TaskAttempts())
	}

	workspaceEvent := fixture.WaitForWorkspaceEventAfter(eventCursor, models.WorkspaceEventModInstallCompleted, taskID, libraryID)
	fixture.App.Library.Wait()
	if workspaceEvent.Workspace.ActiveLibraryID == nil || *workspaceEvent.Workspace.ActiveLibraryID != libraryID {
		t.Fatalf("install completion workspace active library = %v, want %q", workspaceEvent.Workspace.ActiveLibraryID, libraryID)
	}
	var installedPath string
	for _, mod := range workspaceEvent.Workspace.ModsByLibraryID[libraryID] {
		if mod.Name == "root-drop-real" && mod.InstalledPath != nil {
			installedPath = *mod.InstalledPath
			break
		}
	}
	if installedPath == "" {
		t.Fatalf("real completion event omitted installed archive from its workspace: %+v", workspaceEvent.Workspace.ModsByLibraryID[libraryID])
	}
	contents, err := os.ReadFile(filepath.Join(installedPath, "SPT", "user", "mods", "root-drop-real", "payload.txt"))
	if err != nil || string(contents) != "test archive" {
		t.Fatalf("installed archive payload = %q, %v", contents, err)
	}

	var sawStarted, sawCompleted bool
	for _, event := range fixture.Events.Events()[eventCursor:] {
		if event.Kind != "progress" || event.Progress.TaskID != taskID || event.Progress.LibraryID != libraryID || event.Progress.Operation != models.TaskOperationInstall {
			continue
		}
		sawStarted = sawStarted || event.Progress.Kind == models.TaskProgressStarted
		sawCompleted = sawCompleted || event.Progress.Stage == models.TaskStageTaskCompleted
	}
	if !sawStarted || !sawCompleted {
		t.Fatalf("real archive service progress missing start/completion: started=%t completed=%t", sawStarted, sawCompleted)
	}

	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	if !waitForDesktopRootText(t, tester, "Completed") {
		t.Fatalf("Task Center did not show real archive completion: %q", tester.Texts())
	}
}

func waitForDesktopRootWorkspace(t *testing.T, tester *ui.Tester, bus *uiapp.EventBus) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if bus.SessionState().Workspace() != nil && tester.HasText("Import archives") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("production desktop root did not initialize a workspace: %q", tester.Texts())
}

func waitForDesktopRootText(t *testing.T, tester *ui.Tester, text string) bool {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText(text) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return tester.HasText(text)
}
