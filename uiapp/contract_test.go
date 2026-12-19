package uiapp

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

type fakeBackend struct {
	Backend
	workspace         *models.LibraryWorkspace
	updated           models.BulkUpdateModsInput
	getErr            error
	deleteCalled      bool
	installedArchives []string
	installInput      models.InstallModArchivesInput
	installHook       func(models.InstallModArchivesInput)
	installErr        error
	installAccepted   *bool
	installExecutions []string
}

func (f *fakeBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return f.workspace, f.getErr
}

func (f *fakeBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	workspace := models.LibraryWorkspace{ServerEpoch: "fake-epoch", WorkspaceRevision: 1}
	if f.workspace != nil {
		workspace = *f.workspace
	}
	return &models.LibraryCheckpoint{Epoch: workspace.ServerEpoch, VersionedWorkspace: workspace}, f.getErr
}

func (f *fakeBackend) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	f.updated = input
	return f.workspace, nil
}

func (f *fakeBackend) DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	f.deleteCalled = true
	return f.workspace, nil
}

func (f *fakeBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	f.installedArchives = append([]string(nil), input.ArchivePaths...)
	f.installInput = input
	if f.installHook != nil {
		f.installHook(input)
	}
	accepted := f.installErr == nil
	if f.installAccepted != nil {
		accepted = *f.installAccepted
	}
	executionID := ""
	if index := len(f.installedArchives) - 1; index >= 0 && index < len(f.installExecutions) {
		executionID = f.installExecutions[index]
	}
	return &models.OperationAccepted{Accepted: accepted, ExecutionID: executionID}, f.installErr
}

var _ Backend = (*fakeBackend)(nil)

func TestEventBusSubscribePublishOrder(t *testing.T) {
	bus := NewEventBus()
	subscription := bus.Subscribe()
	defer subscription.Close()

	first := models.TaskProgressEvent{TaskID: "one", Sequence: 1}
	second := models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: "two"}
	if err := bus.PublishProgress(first); err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishWorkspace(second); err != nil {
		t.Fatal(err)
	}
	gotFirst := <-subscription.Events()
	gotSecond := <-subscription.Events()
	if gotFirst.Kind != EventProgress || gotFirst.Sequence != 1 {
		t.Fatalf("first event = %#v", gotFirst)
	}
	if gotSecond.Kind != EventWorkspace || gotSecond.Sequence != 2 {
		t.Fatalf("second event = %#v", gotSecond)
	}
}

func TestEventBusFutureCursorIsMonotonicAndReplayIsBounded(t *testing.T) {
	bus := NewEventBus()
	future, next := bus.EventsAfter(5)
	if next != 5 || len(future) != 1 || future[0].Kind != EventReset {
		t.Fatalf("future cursor events=%#v next=%d, want reset and monotonic cursor", future, next)
	}
	var futureData struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(future[0].Data, &futureData); err != nil || futureData.Reason != "future_cursor" {
		t.Fatalf("future cursor reset=%s err=%v", future[0].Data, err)
	}
	for i := 0; i < 4100; i++ {
		if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "bounded"}); err != nil {
			t.Fatal(err)
		}
	}
	events, next := bus.EventsAfter(0)
	if len(events) != 4097 || events[0].Kind != EventReset || events[1].Sequence != 5 || next != 4100 {
		t.Fatalf("bounded replay len=%d first=%#v next=%d", len(events), events[0], next)
	}
	var expiredData struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(events[0].Data, &expiredData); err != nil || expiredData.Reason != "replay_expired" {
		t.Fatalf("expired replay reset=%s err=%v", events[0].Data, err)
	}
}

func TestEventBusEpochAndOverflowSignal(t *testing.T) {
	first, second := NewEventBus(), NewEventBus()
	if first.Epoch() == second.Epoch() {
		t.Fatal("new event buses share an epoch")
	}
	sub := first.Subscribe()
	for i := 0; i < 64; i++ {
		if err := first.PublishProgress(models.TaskProgressEvent{TaskID: "queued"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := first.PublishWorkspace(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: "done"}); err != nil {
		t.Fatal(err)
	}
	event, open := <-sub.Events()
	if !open || event.Kind != EventReset {
		t.Fatalf("overflow notification = %#v, open=%v", event, open)
	}
	var reset struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(event.Data, &reset); err != nil || reset.Reason != "subscriber_overflow" {
		t.Fatalf("overflow reset=%s err=%v", event.Data, err)
	}
	if _, ok := <-sub.Events(); ok {
		t.Fatal("overflow subscriber was not disconnected")
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRootScreenBackendReconcilesTaskAdmission(t *testing.T) {
	for _, tc := range []struct {
		name        string
		accepted    *bool
		err         error
		wantCount   int
		wantUnknown bool
	}{
		{name: "rejected", accepted: boolPointer(false)},
		{name: "ambiguous error", err: errors.New("connection lost"), wantCount: 1, wantUnknown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeBackend{installAccepted: tc.accepted, installErr: tc.err}
			state := NewSessionState()
			wrapped := &rootScreenBackend{Backend: backend, state: state}
			_, err := wrapped.InstallModArchives(models.InstallModArchivesInput{TaskID: "admission", LibraryID: "lib"})
			if tc.err != nil && err == nil {
				t.Fatal("expected submission error")
			}
			attempts := state.TaskAttempts()
			if len(attempts) != tc.wantCount {
				t.Fatalf("attempt count=%d, want %d: %+v", len(attempts), tc.wantCount, attempts)
			}
			if tc.wantUnknown && !attempts[0].Unknown {
				t.Fatalf("ambiguous attempt not marked unknown: %+v", attempts[0])
			}
		})
	}
}

func boolPointer(value bool) *bool { return &value }
