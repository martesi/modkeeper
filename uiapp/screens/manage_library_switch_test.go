package screens

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type slowSwitchBackend struct {
	*asyncLibraryBackend
	started chan string
	release <-chan struct{}
	err     error
}

func (b *slowSwitchBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	b.started <- input.LibraryID
	<-b.release
	if b.err != nil {
		return nil, b.err
	}
	return b.asyncLibraryBackend.ActivateLibrary(input)
}

func TestManageLibrarySwitchReportsProgressAfterDismissal(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"success", nil},
		{"failure", errors.New("test switch failure")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "main"
			release := make(chan struct{})
			finish := sync.OnceFunc(func() { close(release) })
			defer finish()
			b := &slowSwitchBackend{
				asyncLibraryBackend: &asyncLibraryBackend{
					libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{
						ActiveLibraryID: &id,
						Libraries: []models.LibraryEntry{
							models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main"}),
							models.SummaryEntry(models.LibrarySummary{ID: "other", Name: "Other"}),
						},
					}},
					done: make(chan struct{}),
				},
				started: make(chan string, 2),
				release: release,
				err:     tc.err,
			}
			state := NewManageLibraryState()
			completed := make(chan error, 1)
			state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
				if operation != "activate" {
					t.Errorf("unexpected operation %q", operation)
				}
				completed <- err
			})
			open := ui.NewSignal(true)
			tester := ui.NewTester(func() {
				ui.Button("Open manager").OnClick(func() {
					state.Open()
					open.Set(true)
				})
				manageLibraryDialog(b, uiapp.Light(), open, state)
			}, 1000, 720)
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			click("Other")
			tester.Key(0, ui.KeyEscape)
			if open.Peek() {
				t.Fatal("Escape must close Manage Library")
			}
			click("Open manager")
			click("Other")
			click("Activate")
			select {
			case got := <-b.started:
				if got != "other" {
					t.Fatalf("Switch started for %s", got)
				}
			case <-time.After(time.Second):
				t.Fatal("Switch did not start")
			}
			tester.Frame()
			button, ok := tester.AccessByRole(ui.RoleButton, "Activate")
			if !ok || !button.Disabled || !tester.HasText("Loading library…") {
				t.Fatalf("Switch must be disabled with progress: %+v %q", button, tester.Texts())
			}
			click("Close manage library")
			tester.Frame()
			if open.Peek() || !tester.HasText("Loading library…") {
				t.Fatalf("progress must remain after closing: %q", tester.Texts())
			}
			finish()
			select {
			case err := <-completed:
				if !errors.Is(err, tc.err) {
					t.Fatalf("completion error = %v, want %v", err, tc.err)
				}
			case <-time.After(time.Second):
				t.Fatal("Switch did not complete after closing")
			}
			tester.Frame()
			workspace, err := b.GetLibraryWorkspace()
			if err != nil {
				t.Fatal(err)
			}
			if tester.HasText("Loading library…") || len(b.started) != 0 {
				t.Fatalf("Switch must complete once and clear progress: %q", tester.Texts())
			}
			if tc.err == nil {
				if *workspace.ActiveLibraryID != "other" {
					t.Fatalf("active library = %q, want other", *workspace.ActiveLibraryID)
				}
			} else if *workspace.ActiveLibraryID != id || !tester.HasText("The library operation failed: test switch failure") {
				t.Fatalf("failed switch must retain the active library and show the error: %q", tester.Texts())
			}
		})
	}
}

func TestDefaultLibraryRootPreview(t *testing.T) {
	for input, want := range map[string]string{
		"":                  "",
		"/":                 "/.mod_keeper",
		"/games/SPT/":       "/games/SPT/.mod_keeper",
		`C:\games\SPT\`:     `C:\games\SPT\.mod_keeper`,
		`\\host\share\SPT\`: `\\host\share\SPT\.mod_keeper`,
	} {
		if got := defaultLibraryRootPreview(input); got != want {
			t.Errorf("defaultLibraryRootPreview(%q) = %q, want %q", input, got, want)
		}
	}
}
