//go:build e2e && !server

package main

import (
	"encoding/json"
	"os"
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

func TestHeadlessProductionDesktopRootArchiveDropMixedSuccessRealArchives(t *testing.T) {
	root := os.Getenv(rootArchiveDropRootEnv)
	if root == "" {
		runRootArchiveDropParent(t)
		return
	}
	nonce := os.Getenv(rootArchiveDropNonceEnv)
	validateRootArchiveDropSandbox(t, root, nonce)
	rootArchiveDropJourneyChild(t, root, nonce)
}

func rootArchiveDropJourneyChild(t *testing.T, root, nonce string) {
	t.Helper()
	successName, corruptName, err := desktopArchiveDropNames(nonce)
	if err != nil {
		t.Fatal(err)
	}
	fixtureRoot := filepath.Join(root, "fixture")
	previousTaskStateDir := desktopTaskStateDir
	desktopTaskStateDir = filepath.Join(root, "task-state")
	t.Cleanup(func() { desktopTaskStateDir = previousTaskStateDir })
	if err := preflightDesktopArchiveDropFixture(root, nonce); err != nil {
		t.Fatalf("parent-owned archive, install, recovery, task-state, and result paths before backend startup: %v", err)
	}

	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	fixture := testkit.NewFixtureAtWithAppSetup(t, fixtureRoot, func(fixture *testkit.Fixture) func() {
		// App.Start binds this sink to the real library service.
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production root event: %v", err)
			})
		})
	})
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real archive-drop backend startup: %v", err)
	}
	fixture.App.Library.Wait()
	if err := validateDesktopArchiveDropActualInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, fixture.ConfigPath); err != nil {
		t.Fatalf("actual backend/install/recovery paths after startup: %v", err)
	}
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	archiveRoot := fixture.Env.Root
	successArchive := filepath.Join(archiveRoot, successName+".zip")
	corruptArchive := filepath.Join(archiveRoot, corruptName+".zip")
	activeLibraryRoot := filepath.Join(fixtureRoot, "library")
	if err := preflightDesktopArchiveDropInputs(fixtureRoot, activeLibraryRoot, successArchive, corruptArchive); err != nil {
		t.Fatalf("archive input and staging destinations immediately before creation: %v", err)
	}
	if got := fixture.WriteArchive(successName, "payload.txt"); got != successArchive {
		t.Fatalf("valid archive path = %q, want %q", got, successArchive)
	}
	if err := writeDesktopArchiveDropCorruptArchive(corruptArchive); err != nil {
		t.Fatalf("write disposable corrupt ZIP fixture: %v", err)
	}
	if err := validateDesktopArchiveDropInputs(fixtureRoot, activeLibraryRoot, successArchive, corruptArchive); err != nil {
		t.Fatalf("archive inputs and staging destinations immediately before dispatch: %v", err)
	}

	uiapp.RegisterRootScreens(desktopRootScreens)
	tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)

	recorderCursor := fixture.Events.Cursor()
	eventCursor := bus.Cursor()
	// This calls the production root's registered desktop file-drop callback.
	// No backend or service events are substituted by the test.
	if err := uiapp.DispatchDroppedArchives(bus.SessionState(), []string{corruptArchive, successArchive}); err != nil {
		t.Fatalf("dispatch mixed real archives through desktop root: %v", err)
	}

	var task uiapp.TaskAttempt
	var foundTask bool
	for _, attempt := range bus.SessionState().TaskAttempts() {
		if attempt.Operation == models.TaskOperationInstall && attempt.LibraryID == libraryID && strings.HasPrefix(attempt.TaskID, "drop-") {
			if foundTask {
				t.Fatalf("production drop admitted multiple install attempts: %+v", bus.SessionState().TaskAttempts())
			}
			task = attempt
			foundTask = true
		}
	}
	if !foundTask {
		t.Fatalf("production root did not admit a desktop-drop install attempt: %+v", bus.SessionState().TaskAttempts())
	}

	fixture.WaitForWorkspaceEventAfter(recorderCursor, models.WorkspaceEventModInstallCompleted, task.TaskID, libraryID)
	fixture.App.Library.Wait()
	for _, attempt := range bus.SessionState().TaskAttempts() {
		if attempt.TaskID == task.TaskID {
			task = attempt
			break
		}
	}
	if !task.Completed || task.Unknown || task.Stage != models.TaskStageTaskPartialFailure || !task.ReceiptAdopted || task.ClientAttemptID == "" || task.ExecutionID == "" {
		t.Fatalf("production drop attempt did not complete with its adopted partial-failure receipt: %+v", task)
	}
	completion, evidence := desktopArchiveDropCompletionEvidence(t, bus, eventCursor, task, corruptArchive)
	if completion.Workspace.ActiveLibraryID == nil || *completion.Workspace.ActiveLibraryID != libraryID {
		t.Fatalf("install completion workspace active library = %v, want %q", completion.Workspace.ActiveLibraryID, libraryID)
	}
	mods := completion.Workspace.ModsByLibraryID[libraryID]
	if len(mods) != 1 || mods[0].Name != successName || mods[0].ID == "" || mods[0].InstalledPath == nil || *mods[0].InstalledPath == "" {
		t.Fatalf("mixed completion workspace mods = %+v; want exactly the successful archive", mods)
	}
	installedPath := *mods[0].InstalledPath
	if !filepath.IsAbs(installedPath) {
		t.Fatalf("installed path must be absolute inside the fixture: %q", installedPath)
	}
	if err := requireHiddenSelectionPathWithin(root, installedPath); err != nil {
		t.Fatalf("successful install path confinement: %v", err)
	}
	payloadPath := filepath.Join(installedPath, "SPT", "user", "mods", successName, "payload.txt")
	if err := requireHiddenSelectionPathWithin(root, payloadPath); err != nil {
		t.Fatalf("successful archive payload path confinement: %v", err)
	}
	contents, err := os.ReadFile(payloadPath)
	if err != nil || string(contents) != "test archive" {
		t.Fatalf("installed archive payload = %q, %v", contents, err)
	}

	cardVisible, cardCount := waitForDesktopArchiveDropCard(t, tester, mods[0].ID, successName)
	if !cardVisible || cardCount != 1 {
		t.Fatalf("production Library card evidence visible=%t count=%d", cardVisible, cardCount)
	}

	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	if !waitForDesktopRootText(t, tester, "Completed with errors") {
		t.Fatalf("Task Center did not show real mixed archive completion: %q", tester.Texts())
	}
	failureDetail := corruptName + ".zip: " + models.UnhandledCompression
	if !tester.HasText(failureDetail) {
		t.Fatalf("Task Center did not show exact safe archive failure detail %q: %q", failureDetail, tester.Texts())
	}

	writeDesktopArchiveDropResult(t, root, desktopArchiveDropResult{
		Version: 1, Nonce: nonce, TaskID: task.TaskID, LibraryID: libraryID,
		SuccessName: successName, FailedBasename: corruptName + ".zip", FailureCode: models.UnhandledCompression,
		TerminalStage: string(task.Stage), StartedCount: evidence.StartedCount,
		TerminalCount: evidence.TerminalCount, PartialFailureCount: evidence.PartialFailureCount,
		WorkspaceCompletionCount: evidence.WorkspaceCompletionCount, ModCount: len(mods), ModID: mods[0].ID,
		InstalledPath: installedPath, CardVisible: cardVisible, CardCount: cardCount,
		TaskStatusVisible: tester.HasText("Completed with errors"), TaskFailureVisible: tester.HasText(failureDetail),
	})
}

type desktopArchiveDropEvidence struct {
	StartedCount             int
	TerminalCount            int
	PartialFailureCount      int
	WorkspaceCompletionCount int
}

func desktopArchiveDropCompletionEvidence(t *testing.T, bus *uiapp.EventBus, cursor uint64, task uiapp.TaskAttempt, corruptArchive string) (models.WorkspaceEvent, desktopArchiveDropEvidence) {
	t.Helper()
	events, _ := bus.EventsAfter(cursor)
	var completion models.WorkspaceEvent
	workspaceCompletionCount := 0
	startedCount, terminalCount, partialFailureCount := 0, 0, 0
	for _, event := range events {
		switch event.Kind {
		case uiapp.EventProgress:
			var progress models.TaskProgressEvent
			if err := json.Unmarshal(event.Data, &progress); err != nil {
				t.Fatalf("decode real task progress event %d: %v", event.Sequence, err)
			}
			if progress.TaskID != task.TaskID {
				continue
			}
			if progress.LibraryID != task.LibraryID || progress.Operation != models.TaskOperationInstall || progress.ClientAttemptID != task.ClientAttemptID || progress.ExecutionID != task.ExecutionID {
				t.Fatalf("real progress event is not correlated to admitted attempt: %+v; attempt=%+v", progress, task)
			}
			if progress.Kind == models.TaskProgressStarted && progress.Stage == models.TaskStageTaskStarted {
				startedCount++
			}
			if progress.Kind == models.TaskProgressCompleted && (progress.Stage == models.TaskStageTaskCompleted || progress.Stage == models.TaskStageTaskPartialFailure || progress.Stage == models.TaskStageTaskFailed || progress.Stage == models.TaskStageTaskCancelled) {
				terminalCount++
			}
			if progress.Kind == models.TaskProgressCompleted && progress.Stage == models.TaskStageTaskPartialFailure {
				partialFailureCount++
			}
		case uiapp.EventWorkspace:
			var outcome models.WorkspaceEvent
			if err := json.Unmarshal(event.Data, &outcome); err != nil {
				t.Fatalf("decode real workspace completion event %d: %v", event.Sequence, err)
			}
			if outcome.Type == models.WorkspaceEventModInstallCompleted && outcome.TaskID == task.TaskID && outcome.LibraryID == task.LibraryID {
				workspaceCompletionCount++
				completion = outcome
			}
		}
	}
	if startedCount != 1 || terminalCount != 1 || partialFailureCount != 1 || workspaceCompletionCount != 1 {
		t.Fatalf("real mixed archive completion evidence: started=%d terminal=%d partial=%d workspace=%d; events=%+v", startedCount, terminalCount, partialFailureCount, workspaceCompletionCount, events)
	}
	failures, ok := completion.Failures.([]models.ArchiveFailure)
	if !ok || len(failures) != 1 {
		t.Fatalf("real completion failures = %#v; want one typed archive failure", completion.Failures)
	}
	if failures[0].ArchivePath != corruptArchive || filepath.Base(failures[0].ArchivePath) != filepath.Base(corruptArchive) || failures[0].Error.Code != models.UnhandledCompression {
		t.Fatalf("real completion failure = %+v; want exact corrupt archive path/basename and code %q", failures[0], models.UnhandledCompression)
	}
	return completion, desktopArchiveDropEvidence{
		StartedCount: startedCount, TerminalCount: terminalCount,
		PartialFailureCount: partialFailureCount, WorkspaceCompletionCount: workspaceCompletionCount,
	}
}

func waitForDesktopArchiveDropCard(t *testing.T, tester *ui.Tester, modID, modName string) (bool, int) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	var lastCount int
	for time.Now().Before(deadline) {
		tester.Frame()
		nodes := tester.AccessAll()
		lastErr = validateHiddenSelectionCardAccess(nodes, modID, modName, false, viewport)
		lastCount = 0
		for _, node := range nodes {
			if node.Role == ui.RoleGroup && strings.HasPrefix(node.Name, "library.card.") {
				lastCount++
			}
		}
		if lastErr == nil && lastCount == 1 {
			return true, lastCount
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("production Library did not render exactly one visible successful mod card: card error=%v count=%d nodes=%+v", lastErr, lastCount, tester.AccessAll())
	return false, lastCount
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
