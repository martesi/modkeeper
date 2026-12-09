package screens

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/logic"
)

type blockedHistorySave struct {
	entries []logic.TaskHistoryEntry
	finish  chan error
}

type blockedTaskHistoryStore struct {
	saves chan blockedHistorySave
	stop  chan struct{}
}

func (*blockedTaskHistoryStore) Load() ([]logic.TaskHistoryEntry, error) { return nil, nil }

func (s *blockedTaskHistoryStore) Save(entries []logic.TaskHistoryEntry) error {
	save := blockedHistorySave{entries, make(chan error, 1)}
	select {
	case s.saves <- save:
	case <-s.stop:
		return nil
	}
	select {
	case err := <-save.finish:
		return err
	case <-s.stop:
		return nil
	}
}

func TestTaskCenterHistoryClearStaysResponsiveAndRetriesOrderedSaves(t *testing.T) {
	bus := uiapp.NewEventBus()
	store := &blockedTaskHistoryStore{make(chan blockedHistorySave, 2), make(chan struct{})}
	center, err := NewTaskCenter(bus, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		close(store.stop)
		_ = center.Close()
	})
	publish := func(id string) <-chan error {
		t.Helper()
		clientID := center.Register(id, "fixture-library", models.TaskOperationSync)
		done := make(chan error, 1)
		go func() {
			done <- bus.PublishProgress(models.TaskProgressEvent{
				TaskID: id, LibraryID: "fixture-library", ClientAttemptID: clientID,
				Operation: models.TaskOperationSync, Sequence: 1,
				Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted,
			})
		}()
		return done
	}
	awaitPublisher := func(done <-chan error) {
		t.Helper()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("task publication blocked on the history store")
		}
	}
	awaitSave := func(want ...string) blockedHistorySave {
		t.Helper()
		select {
		case save := <-store.saves:
			ids := make([]string, 0, len(save.entries))
			for _, row := range save.entries {
				ids = append(ids, row.TaskID)
			}
			if !slices.Equal(ids, want) {
				t.Fatalf("save contained %v, want %v", ids, want)
			}
			return save
		case <-time.After(2 * time.Second):
			t.Fatalf("missing save for %v", want)
			return blockedHistorySave{}
		}
	}

	firstPublisher := publish("first-task")
	first := awaitSave("first-task")
	awaitPublisher(firstPublisher)
	tester := ui.NewTester(center.View, 700, 600)
	tester.Frame()
	if _, ok := tester.Find("task-history.first-task"); !ok {
		t.Fatal("history row did not render during the blocked save")
	}
	if err := tester.Click("Clear task history"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("No events yet.") || len(center.History()) != 0 {
		t.Fatal("Clear all did not immediately hide history during the blocked save")
	}
	awaitPublisher(publish("second-task"))
	tester.Frame()
	if _, ok := tester.Find("task-history.second-task"); !ok {
		t.Fatal("new completion did not render while the older write was blocked")
	}
	select {
	case <-store.saves:
		t.Fatal("a save overtook the blocked history write")
	default:
	}
	first.finish <- nil

	second := awaitSave("second-task")
	full := errors.New("fixture disk is full")
	second.finish <- full
	if err := center.waitHistorySaved(); !errors.Is(err, full) {
		t.Fatalf("storage failure did not reach the center: %v", err)
	}
	tester.Frame()
	if !tester.HasText("Could not save task history: fixture disk is full") {
		t.Fatalf("storage failure not visible: %q", tester.Texts())
	}
	if err := tester.Click("Retry saving task history"); err != nil {
		t.Fatal(err)
	}
	retry := awaitSave("second-task")
	retry.finish <- nil
	if err := center.Close(); err != nil {
		t.Fatalf("the final pending save did not drain: %v", err)
	}
	tester.Frame()
	if tester.HasText("Could not save task history: fixture disk is full") {
		t.Fatal("the save error remained after the retry succeeded")
	}
}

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
