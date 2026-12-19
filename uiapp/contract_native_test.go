//go:build !js

package uiapp

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/testenv"
)

func TestRealBackendCheckpointUsesReplayCursorAcrossTaskCapture(t *testing.T) {
	env := testenv.New(t)
	app := backend.NewAppAt(filepath.Join(env.Root, "config.toml"))
	if app.InitErr != nil {
		t.Fatal(app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	workspace, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &env.LibraryRoot})
	if err != nil {
		t.Fatal(err)
	}
	libraryID := *workspace.ActiveLibraryID
	bus := NewEventBus()
	startedNormalize := make(chan struct{}, 1)
	continueNormalize := make(chan struct{})
	var gateNormalize bool
	app.Library.SetEventSenders(func(event models.TaskProgressEvent) error {
		if err := bus.PublishProgress(event); err != nil {
			return err
		}
		if gateNormalize && event.Stage == models.TaskStageCacheNormalize {
			startedNormalize <- struct{}{}
			<-continueNormalize
		}
		return nil
	}, bus.PublishWorkspace)
	checkpointBackend := &checkpointCursorTestBackend{Backend: NewDesktopBackend(app, bus), app: app}
	checkpointAtCursor := func() *models.LibraryCheckpoint {
		checkpoint, err := checkpointBackend.GetCheckpointAtCursor(bus.Cursor())
		if err != nil {
			t.Error(err)
		}
		return checkpoint
	}

	completed, err := app.RebuildLibraryCache(models.RebuildLibraryCacheInput{TaskID: "complete", LibraryID: libraryID})
	if err != nil {
		t.Fatal(err)
	}
	app.Library.Wait()
	if completed.AdmissionCursor == 0 || bus.Cursor() <= completed.AdmissionCursor {
		t.Fatalf("expected multiple journal events beyond admission cursor: receipt=%+v journal=%d", completed, bus.Cursor())
	}
	checkpoint := checkpointAtCursor()
	if checkpoint.AfterCursor != bus.Cursor() {
		t.Fatalf("completed checkpoint cursor=%d, want replay journal cursor %d", checkpoint.AfterCursor, bus.Cursor())
	}

	gateNormalize = true
	activeAccepted := make(chan error, 1)
	go func() {
		_, err := app.RebuildLibraryCache(models.RebuildLibraryCacheInput{TaskID: "active", LibraryID: libraryID})
		activeAccepted <- err
	}()
	<-startedNormalize
	sampled, resumeCapture := make(chan struct{}), make(chan struct{})
	checkpointBackend.sampled, checkpointBackend.resume = sampled, resumeCapture
	checkpointResult := make(chan *models.LibraryCheckpoint, 1)
	go func() { checkpointResult <- checkpointAtCursor() }()
	<-sampled
	sampledCursor := bus.Cursor()
	admissionCursor, err := app.Library.Registry.AdmitTask("between-cursors", libraryID, func() {}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: "between-cursors", LibraryID: libraryID, AdmissionCursor: admissionCursor,
		ServerEpoch: app.Library.Registry.ServerEpoch(), Operation: models.TaskOperationCacheRebuild,
		Kind: models.TaskProgressStarted, Stage: models.TaskStageTaskStarted,
	}); err != nil {
		t.Fatal(err)
	}
	app.Library.Registry.FinishTaskID("between-cursors")
	close(continueNormalize)
	if err := <-activeAccepted; err != nil {
		t.Fatal(err)
	}
	app.Library.Wait()
	close(resumeCapture)
	checkpoint = <-checkpointResult
	if checkpoint.AfterCursor != sampledCursor {
		t.Fatalf("checkpoint cursor=%d, want cursor sampled before capture %d", checkpoint.AfterCursor, sampledCursor)
	}
	events, _ := bus.EventsAfter(checkpoint.AfterCursor)
	foundTerminal := false
	foundAdmissionBetweenCursors := false
	for _, event := range events {
		if event.Kind != EventProgress {
			continue
		}
		var progress models.TaskProgressEvent
		if json.Unmarshal(event.Data, &progress) == nil {
			if progress.TaskID == "active" && progress.Stage == models.TaskStageTaskCompleted {
				foundTerminal = true
			}
			if progress.TaskID == "between-cursors" && progress.AdmissionCursor == admissionCursor && progress.Stage == models.TaskStageTaskStarted {
				foundAdmissionBetweenCursors = true
			}
		}
	}
	if !foundTerminal {
		t.Fatal("replay after checkpoint cursor missed the task admitted during workspace capture")
	}
	if !foundAdmissionBetweenCursors {
		t.Fatal("replay after checkpoint cursor missed task admitted after cursor sampling")
	}
}

type checkpointCursorTestBackend struct {
	Backend
	app     *backend.App
	sampled chan struct{}
	resume  chan struct{}
}

func (b *checkpointCursorTestBackend) GetCheckpointAtCursor(cursor uint64) (*models.LibraryCheckpoint, error) {
	if b.sampled != nil {
		close(b.sampled)
		<-b.resume
	}
	return b.app.GetCheckpointAtCursor(cursor)
}
