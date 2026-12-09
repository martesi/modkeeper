//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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

func TestHeadlessProductionDesktopRootArchiveDropMixedSuccessRealArchives(t *testing.T) {
	root := os.Getenv(rootArchiveDropRootEnv)
	if root == "" {
		runMixedArchiveDropParent(t)
		return
	}
	nonce := os.Getenv(rootArchiveDropNonceEnv)
	validateMixedArchiveDropSandbox(t, root, nonce)
	rootMixedArchiveDropJourneyChild(t, root, nonce)
}

func rootMixedArchiveDropJourneyChild(t *testing.T, root, nonce string) {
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
		ArchiveProgressPercent: evidence.ArchiveProgressPercent, ArchiveStageProgressCount: evidence.ArchiveStageProgressCount,
		InstalledPath: installedPath, CardVisible: cardVisible, CardCount: cardCount,
		TaskStatusVisible: tester.HasText("Completed with errors"), TaskFailureVisible: tester.HasText(failureDetail),
	})
}

type desktopArchiveDropEvidence struct {
	StartedCount              int
	TerminalCount             int
	PartialFailureCount       int
	WorkspaceCompletionCount  int
	ArchiveProgressPercent    []float64
	ArchiveStageProgressCount int
}

func desktopArchiveDropCompletionEvidence(t *testing.T, bus *uiapp.EventBus, cursor uint64, task uiapp.TaskAttempt, corruptArchive string) (models.WorkspaceEvent, desktopArchiveDropEvidence) {
	t.Helper()
	events, _ := bus.EventsAfter(cursor)
	var completion models.WorkspaceEvent
	workspaceCompletionCount := 0
	startedCount, terminalCount, partialFailureCount := 0, 0, 0
	archiveProgressPercent := make([]float64, 0, 3)
	archiveStageProgressCount := 0
	var lastProgressSequence uint32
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
			if progress.Sequence <= lastProgressSequence {
				t.Fatalf("real task progress sequence did not advance: previous=%d current=%d event=%+v", lastProgressSequence, progress.Sequence, progress)
			}
			lastProgressSequence = progress.Sequence
			if progress.Kind == models.TaskProgressStarted && progress.Stage == models.TaskStageTaskStarted {
				startedCount++
			}
			if progress.Stage == models.TaskStageInstallArchives {
				if progress.Kind != models.TaskProgressProgress || progress.Percent == nil {
					t.Fatalf("real per-archive count progress has no intermediate count: %+v", progress)
				}
				archiveProgressPercent = append(archiveProgressPercent, *progress.Percent)
			}
			if progress.Stage == models.TaskStageInstallArchiveStage && progress.Kind == models.TaskProgressProgress {
				archiveStageProgressCount++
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
	// InstallModArchives reports the input index before each archive: 0% for the
	// corrupt first archive, 50% when the valid second archive begins, then 100%
	// after it installs. The valid archive also crosses staging and
	// replacement boundaries using the real install_archive_stage progress.
	if len(archiveProgressPercent) != 3 || archiveProgressPercent[0] != 0 || archiveProgressPercent[1] != 50 || archiveProgressPercent[2] != 100 || archiveStageProgressCount < 3 {
		t.Fatalf("real per-archive progress did not account for both archives and the successful install: counts=%v install-stage=%d; events=%+v", archiveProgressPercent, archiveStageProgressCount, events)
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
		ArchiveProgressPercent: archiveProgressPercent, ArchiveStageProgressCount: archiveStageProgressCount,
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
