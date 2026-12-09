//go:build !js

package screens

import (
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestTaskCenterCloseReconcilesAcceptedTerminalWithDelayedObserver(t *testing.T) {
	bus := uiapp.NewEventBus()
	store := NewDesktopTaskHistoryStore(t.TempDir())
	center, err := NewTaskCenter(bus, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Delay this center's real callback after EventBus has applied the
	// terminal event. No observer iteration order or sleep is needed.
	center.stopEvents()
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	center.stopEvents = bus.Observe(func(event uiapp.Event) {
		close(entered)
		<-release
		center.processEvent(event)
	})
	clientID := center.Register("closing-task", "fixture-library", models.TaskOperationSync)
	published := make(chan error, 1)
	go func() {
		published <- bus.PublishProgress(models.TaskProgressEvent{
			TaskID: "closing-task", LibraryID: "fixture-library", ClientAttemptID: clientID,
			Operation: models.TaskOperationSync, Sequence: 1,
			Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted,
		})
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("terminal observer did not reach the delay")
	}
	attempts := bus.SessionState().TaskAttempts()
	if len(attempts) != 1 || !attempts[0].Completed || len(center.History()) != 0 {
		t.Fatalf("fixture must have a canonical completion and delayed history: %+v / %+v", attempts, center.History())
	}
	closed := make(chan error, 1)
	go func() { closed <- center.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("close did not reconcile the canonical terminal independently")
	}
	reopened, err := NewTaskCenter(nil, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	history := reopened.History()
	if len(history) != 1 || history[0].TaskID != "closing-task" || history[0].ClientAttemptID != clientID || history[0].Status != "success" {
		t.Fatalf("accepted terminal missing from reopened history: %+v", history)
	}

	unblock()
	select {
	case err := <-published:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("delayed callback did not settle")
	}
	center.mu.Lock()
	defer center.mu.Unlock()
	if center.persistence.done != nil || center.persistence.dirty || len(center.history) != 1 {
		t.Fatal("the late observer changed drained history")
	}
}
