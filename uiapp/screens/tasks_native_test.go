//go:build !js

package screens

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/logic"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestTaskCenterLocalReplayExpiryProcessesRetainedCompletionFirst(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, nil, uiapp.NewDesktopBackend(f.App, bus))
	if err != nil {
		t.Fatal(err)
	}
	center.Register("retained-local-completion", *workspace.ActiveLibraryID, models.TaskOperationSync)
	center.Register("still-running", *workspace.ActiveLibraryID, models.TaskOperationSync)
	for i := 0; i < 4097; i++ {
		if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "unrelated", LibraryID: *workspace.ActiveLibraryID, Operation: models.TaskOperationSync, Sequence: uint32(i + 1), Kind: models.TaskProgressProgress}); err != nil {
			t.Fatal(err)
		}
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "retained-local-completion", LibraryID: *workspace.ActiveLibraryID, Operation: models.TaskOperationSync, Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(uiapp.EventReset, map[string]any{"reason": "replay_expired", "epoch": "expired-epoch"}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	if center.ActiveCount() != 0 {
		t.Fatalf("local expiry left active tasks: %d", center.ActiveCount())
	}
	history := center.History()
	wantStatus := map[string]string{"retained-local-completion": "success", "still-running": "unknown"}
	for id, status := range wantStatus {
		found := false
		for _, entry := range history {
			if entry.TaskID == id {
				found = true
				if entry.Status != status {
					t.Errorf("%s status=%q, want %q", id, entry.Status, status)
				}
			}
		}
		if !found {
			t.Errorf("missing %s outcome: %+v", id, history)
		}
	}
	current := bus.SessionState().Workspace()
	if current == nil || current.ActiveLibraryID == nil || *current.ActiveLibraryID != *workspace.ActiveLibraryID {
		t.Fatalf("local expiry did not recover authoritative workspace: %+v", current)
	}
}

func TestRetryIsRejectedWhenResetChangesActiveLibrary(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	bus := uiapp.NewEventBus()
	state := bus.SessionState()
	generation := state.BeginRecovery()
	workspaceA := *workspace
	workspaceA.ServerEpoch = "epoch-a"
	workspaceA.WorkspaceRevision = 1
	if got := state.ApplyWorkspaceSnapshot(generation, workspaceA); got != uiapp.SnapshotApplied {
		t.Fatalf("initial workspace result = %q", got)
	}
	backend := uiapp.NewDesktopBackend(f.App, bus)
	center, err := NewTaskCenter(bus, nil, backend)
	if err != nil {
		t.Fatal(err)
	}
	libraryID := *workspaceA.ActiveLibraryID
	center.history = []logic.TaskHistoryEntry{{TaskID: "failed-cache", LibraryID: libraryID, Operation: "cache_rebuild", Status: "failure"}}
	admitted := make(chan struct{})
	release := make(chan struct{})
	center.beforeRetryDispatch = func() {
		close(admitted)
		<-release
	}
	result := make(chan error, 1)
	go func() { result <- center.Retry("failed-cache") }()
	<-admitted
	state.BeginRecovery()
	reset := workspaceA
	reset.WorkspaceRevision = 2
	reset.ActiveLibraryID = stringPointer("library-b")
	if err := bus.Publish(uiapp.EventReset, map[string]any{"reason": "server_restart", "epoch": "epoch-a", "workspace": reset}); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-result; err == nil {
		t.Fatal("retry dispatched for a library that is no longer active")
	}
	if attempts := state.TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("stale admitted retry was not reconciled before dispatch: %+v", attempts)
	}
}

func TestTaskRetryRunsThroughRealBackend(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, NewDesktopTaskHistoryStore(t.TempDir()), uiapp.NewDesktopBackend(f.App, bus))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.App.Library.Wait()
		if err := center.Close(); err != nil {
			t.Errorf("close task history: %v", err)
		}
	})
	f.App.Library.SetEventSenders(bus.PublishProgress, bus.PublishWorkspace)
	center.history = []logic.TaskHistoryEntry{{TaskID: "failed-cache", LibraryID: libraryID, Operation: "cache_rebuild", Status: "failure", Timestamp: "2026-11-27T00:00:00.000Z"}}
	if !center.CanRetry("failed-cache") {
		t.Fatal("idle failed cache rebuild should be retryable")
	}
	if err := center.Retry("failed-cache"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(center.History()) != 0 {
		t.Fatalf("accepted retry left old outcome: %+v", center.History())
	}
	f.App.Library.Wait()
	center.ProcessPending()
	if center.ActiveCount() != 0 {
		t.Fatalf("retry task remains active: %d", center.ActiveCount())
	}
}

type gatedRetryBackend struct {
	uiapp.Backend
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *gatedRetryBackend) RebuildLibraryCache(input models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return b.Backend.RebuildLibraryCache(input)
}

func TestTaskRetryAdmissionStaysVisibleUntilRealBackendAccepts(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	bus := uiapp.NewEventBus()
	realBackend := uiapp.NewDesktopBackend(f.App, bus)
	f.App.Library.SetEventSenders(bus.PublishProgress, bus.PublishWorkspace)
	backend := &gatedRetryBackend{Backend: realBackend, started: make(chan struct{}), release: make(chan struct{})}
	center, err := NewTaskCenter(bus, nil, backend)
	if err != nil {
		t.Fatal(err)
	}
	center.history = []logic.TaskHistoryEntry{{TaskID: "gated-failure", LibraryID: *workspace.ActiveLibraryID, Operation: "cache_rebuild", Status: "failure"}}
	result := make(chan error, 1)
	go func() { result <- center.Retry("gated-failure") }()
	<-backend.started
	if count := center.ActiveCount(); count != 1 {
		t.Fatalf("admitted retry not visible while backend call is gated: active=%d", count)
	}
	close(backend.release)
	if err := <-result; err != nil {
		t.Fatalf("retry: %v", err)
	}
	f.App.Library.Wait()
	center.ProcessPending()
	if center.ActiveCount() != 0 {
		t.Fatalf("retry remains active after completion: %d", center.ActiveCount())
	}
}

func TestFailedArchiveInstallCannotRetryWithoutReselection(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	bus := uiapp.NewEventBus()
	backend := uiapp.NewDesktopBackend(f.App, bus)
	f.App.Library.SetEventSenders(bus.PublishProgress, bus.PublishWorkspace)
	store := NewDesktopTaskHistoryStore(t.TempDir())
	center, err := NewTaskCenter(bus, store, backend)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.Env.Root, "private-archive.zip")
	center.Register("failed-install", libraryID, models.TaskOperationInstall)
	accepted, err := backend.InstallModArchives(models.InstallModArchivesInput{TaskID: "failed-install", LibraryID: libraryID, ArchivePaths: []string{path}})
	if err != nil || accepted == nil || !accepted.Accepted {
		t.Fatalf("install submission: accepted=%+v err=%v", accepted, err)
	}
	f.App.Library.Wait()
	center.ProcessPending()
	if center.CanRetry("failed-install") {
		t.Fatalf("failed archive exposed retry without a new file selection: history=%+v", center.History())
	}
	if err := center.waitHistorySaved(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), path) {
		t.Fatal("persisted history contains raw archive path")
	}
	if err := center.Retry("failed-install"); err == nil {
		t.Fatal("retry dispatched an archive install without a new upload")
	}
	if len(center.History()) != 1 || center.History()[0].TaskID != "failed-install" {
		t.Fatalf("unavailable retry changed failed history: %+v", center.History())
	}
}

func TestNonRetryableTaskOutcomeHasNoRetryAction(t *testing.T) {
	f := testkit.NewFixture(t)
	center, err := NewTaskCenter(uiapp.NewEventBus(), nil, uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	center.history = []logic.TaskHistoryEntry{{TaskID: "failed-sync", LibraryID: "library-1", Operation: "sync", Status: "failure", Timestamp: "2026-11-27T00:00:00.000Z"}}
	tester := ui.NewTester(center.View, 700, 600)
	if tester.HasText("Retry") {
		t.Fatalf("non-retryable outcome exposed retry action: %q", tester.Texts())
	}
}
