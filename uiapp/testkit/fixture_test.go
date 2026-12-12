//go:build !js

package testkit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"sync"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestFixtureUsesTempConfigAndRealBackend(t *testing.T) {
	f := NewFixture(t)
	if !within(f.Env.Root, f.ConfigPath) {
		t.Fatalf("config path %q is outside temp root %q", f.ConfigPath, f.Env.Root)
	}
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 {
		t.Fatalf("workspace lacks created library: %+v", workspace)
	}
	if _, err := os.Stat(f.ConfigPath); err != nil {
		t.Fatalf("config path not created: %v", err)
	}
	archive := f.WriteArchive("fixture-mod", "Fixture.dll")
	events := f.Events.Subscribe()
	f.InstallArchives(archive)
	workspace = f.Workspace()
	if len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) == 0 {
		t.Fatal("real archive install did not change workspace")
	}
	event := events.Wait(t, models.WorkspaceEventModInstallCompleted)
	if event.LibraryID != *workspace.ActiveLibraryID {
		t.Fatalf("event for library %q, want %q", event.LibraryID, *workspace.ActiveLibraryID)
	}
	f.Reload()
	if f.Workspace().ActiveLibraryID == nil {
		t.Fatal("reloaded backend lost active library")
	}
}

func TestEmptyFixtureAppSetupBindsEventBusBeforeStart(t *testing.T) {
	bus := uiapp.NewEventBus()
	var desktopBackend uiapp.Backend
	fixture := NewEmptyFixtureAtWithAppSetup(t, t.TempDir(), func(fixture *Fixture) func() {
		desktopBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return nil
	})
	if workspace := fixture.Workspace(); workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 {
		t.Fatalf("empty fixture workspace = %+v; want no registered library", workspace)
	}
	libraryRoot := filepath.Join(fixture.Env.Root, "library")
	if _, err := desktopBackend.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create real library after empty app startup: %v", err)
	}
	workspace, err := desktopBackend.GetLibraryWorkspace()
	if err != nil || workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatalf("load real active library: workspace=%+v err=%v", workspace, err)
	}
	archive := fixture.WriteArchive("empty-setup-event-sink", "payload.txt")
	const taskID = "empty-setup-event-sink-install"
	accepted, err := desktopBackend.InstallModArchives(models.InstallModArchivesInput{
		TaskID: taskID, LibraryID: *workspace.ActiveLibraryID, ArchivePaths: []string{archive},
	})
	if err != nil || accepted == nil || !accepted.Accepted {
		t.Fatalf("real fixture archive install receipt = %+v, err=%v", accepted, err)
	}
	fixture.App.Library.Wait()
	events, _ := bus.EventsAfter(0)
	for _, event := range events {
		if event.Kind != uiapp.EventProgress {
			continue
		}
		var progress models.TaskProgressEvent
		if err := json.Unmarshal(event.Data, &progress); err != nil {
			t.Fatalf("decode real install progress event: %v", err)
		}
		if progress.TaskID == taskID && progress.Operation == models.TaskOperationInstall {
			return
		}
	}
	t.Fatalf("real archive install progress for task %q did not reach the EventBus: %+v", taskID, events)
}

func TestReloadThenImmediateCleanupWaitsForStartup(t *testing.T) {
	f := NewFixture(t)
	f.Reload()
	// Cleanup runs immediately after this test body. It must join initial-load
	// work as well as admitted library tasks for both application instances.
}

func TestFixtureEventObserverRetainsConcurrentEventsAndLifecycle(t *testing.T) {
	bus := uiapp.NewEventBus()
	setups := 0
	var gotDiagnostic error
	fixture := NewFixtureWithAppSetup(t, func(fixture *Fixture) func() {
		setups++
		uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				if event.Kind == uiapp.EventWorkspace && string(event.Data) == `{"type":"invalid_workspace_type"}` {
					gotDiagnostic = err
					return
				}
				t.Errorf("observe fixture event: %v", err)
			})
		})
	})
	baseline := len(fixture.Events.Events())

	const eventCount = 128
	// A regular subscriber has bounded capacity. The passive observer must still
	// receive the complete stream when this subscriber is reset for overflow.
	subscription := bus.Subscribe()
	var publishers sync.WaitGroup
	for range eventCount {
		publishers.Add(1)
		go func() {
			defer publishers.Done()
			if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "observer-burst"}); err != nil {
				t.Errorf("publish observed progress: %v", err)
			}
		}()
	}
	publishers.Wait()
	resetObserved := false
	for event := range subscription.Events() {
		if event.Kind == uiapp.EventReset {
			resetObserved = true
		}
	}
	if !resetObserved {
		t.Fatal("overflowed subscriber did not receive its reset event")
	}
	assertObservedEventCompleteness(t, fixture.Events.Events()[baseline:], eventCount, 0)
	if err := bus.PublishWorkspace(models.WorkspaceEvent{
		Type:      models.WorkspaceEventModInstallCompleted,
		TaskID:    "observer-test",
		LibraryID: "fixture-library",
		Workspace: models.LibraryWorkspace{Libraries: []models.LibraryEntry{}},
	}); err != nil {
		t.Fatal(err)
	}
	observed := fixture.Events.Events()[baseline:]
	assertObservedEventCompleteness(t, observed, eventCount, 1)
	foundWorkspace := false
	for _, event := range observed {
		if event.Kind == "workspace" && event.Workspace.Type == models.WorkspaceEventModInstallCompleted && event.Workspace.TaskID == "observer-test" {
			foundWorkspace = true
		}
	}
	if !foundWorkspace {
		t.Fatalf("shared event adapter did not decode workspace payload: %+v", observed)
	}
	beforeMalformed := len(fixture.Events.Events())
	if err := bus.PublishRaw(uiapp.EventWorkspace, json.RawMessage(`{"type":"invalid_workspace_type"}`)); err != nil {
		t.Fatalf("publish valid JSON with an invalid workspace event type: %v", err)
	}
	if gotDiagnostic == nil {
		t.Fatal("bus-to-adapter path did not surface invalid workspace event diagnostic")
	}
	if got := len(fixture.Events.Events()); got != beforeMalformed {
		t.Fatalf("invalid workspace event was recorded: count %d, want %d", got, beforeMalformed)
	}

	fixture.Reload()
	if setups != 2 {
		t.Fatalf("fixture app setup calls after reload = %d, want 2", setups)
	}
	baseline = len(fixture.Events.Events())
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "after-reload"}); err != nil {
		t.Fatal(err)
	}
	events := fixture.Events.Events()
	assertObservedEventCompleteness(t, events[baseline:], 1, 0)
	if events[len(events)-1].Progress.TaskID != "after-reload" {
		t.Fatalf("last observed event = %+v, want post-reload progress", events[len(events)-1])
	}

	fixture.waitApps()
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "after-cleanup"}); err != nil {
		t.Fatal(err)
	}
	if got := len(fixture.Events.Events()); got != baseline+1 {
		t.Fatalf("observer recorded event after cleanup: got %d events, want %d", got, baseline+1)
	}
}

func assertObservedEventCompleteness(t *testing.T, events []RecordedEvent, progressCount, workspaceCount int) {
	t.Helper()
	if len(events) != progressCount+workspaceCount {
		t.Fatalf("observed event count = %d, want %d", len(events), progressCount+workspaceCount)
	}
	sequences := make([]uint64, 0, len(events))
	observedProgress, observedWorkspace := 0, 0
	for _, event := range events {
		if event.Sequence == 0 {
			t.Fatalf("recorded event lacks bus sequence: %+v", event)
		}
		sequences = append(sequences, event.Sequence)
		switch event.Kind {
		case "progress":
			observedProgress++
		case "workspace":
			observedWorkspace++
		default:
			t.Fatalf("unexpected recorded event kind %q", event.Kind)
		}
	}
	if observedProgress != progressCount || observedWorkspace != workspaceCount {
		t.Fatalf("observed progress/workspace counts = %d/%d, want %d/%d", observedProgress, observedWorkspace, progressCount, workspaceCount)
	}
	sort.Slice(sequences, func(i, j int) bool { return sequences[i] < sequences[j] })
	for index, sequence := range sequences {
		if index > 0 && sequences[index-1] == sequence {
			t.Fatalf("duplicate observed bus sequence %d", sequence)
		}
	}
}

func TestWriteArchiveRejectsTraversalWithoutChangingOutsideFile(t *testing.T) {
	f := NewFixture(t)
	sentinel := filepath.Join(filepath.Dir(f.Env.Root), "escape.zip")
	want := []byte("outside sentinel")
	if err := os.WriteFile(sentinel, want, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(sentinel) })
	path, err := f.TryWriteArchive("../escape", "module.dll")
	if err == nil {
		t.Fatalf("traversal archive unexpectedly created at %q", path)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != string(want) {
		t.Fatalf("outside sentinel changed by archive path %q: %q, %v", path, got, err)
	}
}

func TestFixtureWaitsForMatchingInstallOutcome(t *testing.T) {
	f := NewFixture(t)
	workspace := f.Workspace()
	libraryID := *workspace.ActiveLibraryID
	firstPath := f.WriteArchive("first", "first.dll")
	first := f.InstallArchives(firstPath)
	if first.TaskID != "test-install-001" {
		t.Fatalf("first completion task = %q", first.TaskID)
	}
	secondPath := f.WriteArchive("second", "second.dll")
	second := f.InstallArchives(secondPath)
	if second.TaskID != "test-install-002" || second.LibraryID != libraryID {
		t.Fatalf("wait returned stale completion: %+v", second)
	}
	badArchive := filepath.Join(f.Env.Root, "bad.zip")
	if err := os.WriteFile(badArchive, []byte("not a zip"), 0600); err != nil {
		t.Fatal(err)
	}
	failed := f.InstallArchives(badArchive)
	failureCount := 0
	if failed.Failures != nil {
		failureCount = reflect.ValueOf(failed.Failures).Len()
	}
	if failed.TaskID != "test-install-003" || failureCount == 0 {
		t.Fatalf("failed install outcome was not matched: %+v", failed)
	}
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) && (len(rel) < 3 || rel[:3] != ".."+string(filepath.Separator))
}
