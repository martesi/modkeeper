package uiapp

import (
	"runtime"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
)

func TestConcurrentOverflowAndCompletionNeverBlocksPublisher(t *testing.T) {
	old := runtime.GOMAXPROCS(4)
	defer runtime.GOMAXPROCS(old)
	for attempt := 0; attempt < 500; attempt++ {
		bus := NewEventBus()
		sub := bus.Subscribe()
		for i := 0; i < 64; i++ {
			_ = bus.PublishProgress(models.TaskProgressEvent{TaskID: "queued"})
		}
		started := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			close(started)
			done <- bus.PublishWorkspace(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: "done"})
		}()
		<-started
		for {
			select {
			case _, open := <-sub.Events():
				if !open {
					goto next
				}
			default:
				goto next
			}
		}
	next:
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatalf("publisher deadlocked on attempt %d", attempt)
		}
	}
}
