package library

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
)

func TestWorkspaceCaptureAssignsIncreasingVersions(t *testing.T) {
	s, _ := newServiceFixture(t)
	first, second := s.Workspace(), s.Workspace()
	if first.ServerEpoch == "" || second.ServerEpoch != first.ServerEpoch {
		t.Fatalf("workspace epochs = %q, %q; want the same non-empty server epoch", first.ServerEpoch, second.ServerEpoch)
	}
	if second.WorkspaceRevision <= first.WorkspaceRevision {
		t.Fatalf("workspace revisions = %d then %d; want an increase", first.WorkspaceRevision, second.WorkspaceRevision)
	}
}

func TestCheckpointSamplesCursorBeforeWorkspaceCapture(t *testing.T) {
	s, _ := newServiceFixture(t)
	sampled, resume := make(chan struct{}), make(chan struct{})
	s.checkpointSampled = func() { close(sampled); <-resume }
	checkpointCh := make(chan *models.LibraryCheckpoint, 1)
	go func() { checkpointCh <- s.GetCheckpoint() }()
	<-sampled
	settings := s.GetSettings()
	settings.EnableModsOnInstall = false
	if _, err := s.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	cursor, err := s.Registry.AdmitTask("writer", "library", func() {}, true)
	if err != nil || cursor != 1 {
		t.Fatalf("admit concurrent writer: cursor=%d err=%v", cursor, err)
	}
	close(resume)
	checkpoint := <-checkpointCh
	if checkpoint.Epoch == "" || checkpoint.Epoch != checkpoint.VersionedWorkspace.ServerEpoch {
		t.Fatalf("checkpoint epoch %q does not match workspace epoch %q", checkpoint.Epoch, checkpoint.VersionedWorkspace.ServerEpoch)
	}
	if checkpoint.AfterCursor != 0 {
		t.Fatalf("initial checkpoint cursor = %d, want 0", checkpoint.AfterCursor)
	}
	if checkpoint.VersionedWorkspace.WorkspaceRevision == 0 {
		t.Fatal("checkpoint workspace has no version")
	}
	if checkpoint.VersionedWorkspace.Settings.EnableModsOnInstall {
		t.Fatal("checkpoint cursor was sampled before a concurrent writer, but its snapshot missed that writer")
	}
	s.Registry.FinishTaskID("writer")
}

func TestVersionedWorkspaceWireFields(t *testing.T) {
	s, env := newServiceFixture(t)
	createFixtureLibrary(t, s, env)
	workspace := s.Workspace()
	encoded, err := json.Marshal(workspace)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["serverEpoch"] != workspace.ServerEpoch || fields["workspaceRevision"] != float64(workspace.WorkspaceRevision) {
		t.Fatalf("version metadata missing from workspace: %s", encoded)
	}
}

func TestOperationReceiptAndWorkspaceEventCarryServerVersion(t *testing.T) {
	s, env := newServiceFixture(t)
	l := createFixtureLibrary(t, s, env)
	progressEvents := make(chan models.TaskProgressEvent, 8)
	workspaceEvents := make(chan models.WorkspaceEvent, 1)
	s.SetEventSenders(func(event models.TaskProgressEvent) error { progressEvents <- event; return nil }, func(event models.WorkspaceEvent) error { workspaceEvents <- event; return nil })
	accepted, err := s.RebuildLibraryCache(models.RebuildLibraryCacheInput{TaskID: "rebuild", LibraryID: l.manifest.ID, ClientAttemptID: "attempt-7"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted.Accepted || accepted.ExecutionID == "" || accepted.ServerEpoch == "" || accepted.AdmissionCursor != 1 || accepted.ClientAttemptID != "attempt-7" {
		t.Fatalf("incomplete admission receipt: %+v", accepted)
	}
	s.Wait()
	var started models.TaskProgressEvent
	for len(progressEvents) > 0 {
		event := <-progressEvents
		if event.Kind == models.TaskProgressStarted {
			started = event
		}
	}
	if started.ExecutionID != accepted.ExecutionID || started.AdmissionCursor != accepted.AdmissionCursor || started.ServerEpoch != accepted.ServerEpoch || started.ClientAttemptID != accepted.ClientAttemptID {
		t.Fatalf("progress receipt %+v does not match accepted receipt %+v", started, accepted)
	}
	event := <-workspaceEvents
	if event.Workspace.ServerEpoch != accepted.ServerEpoch || event.Workspace.WorkspaceRevision == 0 {
		t.Fatalf("unversioned workspace event: %+v", event.Workspace)
	}
}

func TestRetryAfterLostAdmissionResponseReturnsRetainedReceipt(t *testing.T) {
	s, env := newServiceFixture(t)
	library := createFixtureLibrary(t, s, env)
	input := models.RebuildLibraryCacheInput{TaskID: "rebuild", LibraryID: library.manifest.ID, ClientAttemptID: "attempt-lost-response"}
	first, err := s.RebuildLibraryCache(input, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the accepted response being lost. Retrying the identical attempt
	// must return its original receipt and must not admit another task.
	retry, err := s.RebuildLibraryCache(input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if *retry != *first {
		t.Fatalf("retry receipt = %+v, want original %+v", retry, first)
	}
	if epoch, cursor := s.Registry.CheckpointCursor(); epoch != first.ServerEpoch || cursor != first.AdmissionCursor {
		t.Fatalf("retry advanced server admission cursor: epoch=%q cursor=%d; receipt=%+v", epoch, cursor, first)
	}
	s.Wait()
}

func TestAttemptIDCannotBeReusedForDifferentTaskInput(t *testing.T) {
	s, env := newServiceFixture(t)
	library := createFixtureLibrary(t, s, env)
	input := models.RebuildLibraryCacheInput{TaskID: "rebuild", LibraryID: library.manifest.ID, ClientAttemptID: "attempt-duplicate"}
	if _, err := s.RebuildLibraryCache(input, nil); err != nil {
		t.Fatal(err)
	}
	input.TaskID = "different-task"
	if _, err := s.RebuildLibraryCache(input, nil); err == nil {
		t.Fatal("same client attempt ID was accepted for different task input")
	}
	s.Wait()
}

func TestCompletionSnapshotDoesNotRecursivelyAcquireLibraryLock(t *testing.T) {
	s, _ := newServiceFixture(t)
	var event models.WorkspaceEvent
	s.SetEventSenders(nil, func(value models.WorkspaceEvent) error { event = value; return nil })
	s.libraryMu.RLock()
	s.modWrites.Lock()
	writerReady := make(chan struct{})
	writerDone := make(chan struct{})
	go func() {
		close(writerReady)
		s.libraryMu.Lock()
		s.libraryMu.Unlock()
		close(writerDone)
	}()
	<-writerReady
	deadline := time.Now().Add(time.Second)
	for s.libraryMu.TryRLock() {
		s.libraryMu.RUnlock()
		if time.Now().After(deadline) {
			s.modWrites.Unlock()
			s.libraryMu.RUnlock()
			t.Fatal("writer did not queue on library lock")
		}
		time.Sleep(time.Millisecond)
	}
	done := make(chan struct{})
	go func() {
		s.sendWorkspaceSnapshotLocked(models.WorkspaceEvent{Type: models.WorkspaceEventSyncCompleted})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		s.modWrites.Unlock()
		s.libraryMu.RUnlock()
		t.Fatal("completion snapshot deadlocked while a writer waited")
	}
	s.modWrites.Unlock()
	s.libraryMu.RUnlock()
	select {
	case <-writerDone:
	case <-time.After(time.Second):
		t.Fatal("queued writer did not proceed")
	}
	if event.Workspace.ServerEpoch == "" || event.Workspace.WorkspaceRevision == 0 {
		t.Fatalf("completion snapshot has no version: %+v", event.Workspace)
	}
}

func TestCheckpointUsesOneRegistryEpoch(t *testing.T) {
	s, _ := newServiceFixture(t)
	first := s.GetCheckpoint().Epoch
	for range 4 {
		checkpoint := s.GetCheckpoint()
		if checkpoint.Epoch != first || checkpoint.VersionedWorkspace.ServerEpoch != first {
			t.Fatalf("checkpoint changed server epoch: first=%q later=%+v", first, checkpoint)
		}
	}
}

func TestInstallDoesNotTrustClientExecutionID(t *testing.T) {
	s, env := newServiceFixture(t)
	l := createFixtureLibrary(t, s, env)
	progressEvents := make(chan models.TaskProgressEvent, 4)
	s.SetEventSenders(func(event models.TaskProgressEvent) error { progressEvents <- event; return nil }, nil)
	accepted, err := s.InstallModArchives(models.InstallModArchivesInput{
		TaskID: "install", LibraryID: l.manifest.ID, ExecutionID: "client-execution",
		ClientAttemptID: "attempt-install", ArchivePaths: []string{filepath.Join(t.TempDir(), "missing.zip")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Wait()
	if !accepted.Accepted || accepted.ExecutionID == "" || accepted.ExecutionID == "client-execution" || accepted.ClientAttemptID != "attempt-install" {
		t.Fatalf("invalid server admission receipt: %+v", accepted)
	}
	event := <-progressEvents
	if event.ExecutionID != accepted.ExecutionID || event.AdmissionCursor != accepted.AdmissionCursor || event.ServerEpoch != accepted.ServerEpoch || event.ClientAttemptID != accepted.ClientAttemptID {
		t.Fatalf("progress does not match accepted receipt: event=%+v accepted=%+v", event, accepted)
	}
}
