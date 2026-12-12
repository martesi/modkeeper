package screens

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestManageAsyncCompletionHookRunsAfterActionStateAndReportsError(t *testing.T) {
	for _, test := range []struct {
		name        string
		err         error
		wantMessage string
	}{
		{name: "success"},
		{name: "error", err: errors.New("expected action failure"), wantMessage: "The library operation failed: expected action failure"},
		{name: "wrapped library busy", err: fmt.Errorf("activation request failed: %w", models.Fail(models.LibraryBusy)), wantMessage: locales.ErrorLibraryBusy()},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := NewManageLibraryState()
			completed := make(chan error, 1)
			state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
				if operation != "test-action" {
					t.Errorf("completion operation = %q, want test-action", operation)
				}
				completed <- err
			})
			tester := ui.NewTester(func() {
				ui.Button("Launch").OnClick(func() {
					asyncManageLibraryAction(state, "test-action", func() error { return test.err })
				})
			}, 320, 160)
			if err := tester.Click("Launch"); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-completed:
				if !errors.Is(got, test.err) {
					t.Fatalf("completion error = %v, want %v", got, test.err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("async action did not signal completion")
			}
			tester.Frame()
			state.mu.Lock()
			gotStateError := state.Error
			state.mu.Unlock()
			if gotStateError != test.wantMessage {
				t.Fatalf("error state = %q before completion, want %q", gotStateError, test.wantMessage)
			}
		})
	}
}

func TestManageAsyncCompletionHookCanBeReplacedConcurrently(t *testing.T) {
	state := NewManageLibraryState()
	var calls atomic.Int32
	var group sync.WaitGroup
	for range 8 {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			for range 100 {
				state.SetAsyncCompletionHookForTesting(func(string, error) { calls.Add(1) })
				state.notifyAsyncCompletionForTesting("parallel", nil)
			}
		}(0)
	}
	group.Wait()
	if calls.Load() == 0 {
		t.Fatal("concurrent completion observer replacement invoked no observers")
	}
}

type completionBrowseStub struct{ err error }

type completionObservation struct {
	operation string
	err       error
}

func (b completionBrowseStub) ListDirectory(string) ([]uiapp.DirectoryEntry, error) {
	return nil, b.err
}

func TestManageBrowseCompletionReportsErrorAfterResultState(t *testing.T) {
	wantErr := errors.New("directory unavailable")
	state := NewManageLibraryState()
	completed := make(chan completionObservation, 1)
	state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
		completed <- completionObservation{operation: operation, err: err}
	})
	tester := ui.NewTester(func() {
		ui.Button("Browse").OnClick(func() {
			asyncBrowseDirectory(state, completionBrowseStub{err: wantErr}, "/fixture")
		})
	}, 320, 160)
	if err := tester.Click("Browse"); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-completed:
		if result.operation != "browse" || !errors.Is(result.err, wantErr) {
			t.Fatalf("browse completion = %+v, want browse with %v", result, wantErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("browse wrapper did not signal completion")
	}
	state.mu.Lock()
	gotPath, gotLoading, gotError := state.BrowsePath, state.BrowseLoading, state.BrowseError
	state.mu.Unlock()
	if gotPath != "/fixture" || gotLoading || gotError != locales.PickerReadFailed(wantErr.Error()) {
		t.Fatalf("browse state at completion: path=%q loading=%v error=%q", gotPath, gotLoading, gotError)
	}
}

func TestLibraryMutationCompletionHookReportsErrorAfterStateUpdate(t *testing.T) {
	wantErr := errors.New("bulk mutation failed")
	state := NewLibraryState()
	completed := make(chan completionObservation, 1)
	state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
		completed <- completionObservation{operation: operation, err: err}
	})
	// TODO(mygo 1.0): asyncLibraryMutation reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	asyncLibraryMutation(state, "bulk", func() error { return wantErr })
	select {
	case result := <-completed:
		if result.operation != "bulk" || !errors.Is(result.err, wantErr) {
			t.Fatalf("Library completion = %+v, want bulk with %v", result, wantErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Library mutation wrapper did not signal completion")
	}
	if want := locales.LibraryManageActionFailed(wantErr.Error()); state.errorMessage() != want {
		t.Fatalf("Library error state at completion = %q, want %q", state.errorMessage(), want)
	}
}

func TestLibraryAsyncCompletionHookCanBeReplacedConcurrently(t *testing.T) {
	state := NewLibraryState()
	var calls atomic.Int32
	var group sync.WaitGroup
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			for range 100 {
				state.SetAsyncCompletionHookForTesting(func(string, error) { calls.Add(1) })
				state.notifyAsyncCompletionForTesting("bulk", nil)
			}
		}()
	}
	group.Wait()
	if calls.Load() == 0 {
		t.Fatal("concurrent Library completion observer replacement invoked no observers")
	}
}
