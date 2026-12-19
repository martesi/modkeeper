package screens

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestManageLibraryNativeBrowseRejectsCanceledAndDuplicateResults(t *testing.T) {
	backend := &libraryBackend{workspace: &models.LibraryWorkspace{}}
	s := NewManageLibraryState()
	s.Adding = true
	type picked struct {
		ctx  context.Context
		done func(string, error)
	}
	var requests []picked
	s.SelectDirectory = func(ctx context.Context, done func(string, error)) {
		requests = append(requests, picked{ctx, done})
	}
	tester := ui.NewTester(func() { ManageLibraryViewWithState(backend, uiapp.Light(), s) }, 900, 700)
	click := func() {
		t.Helper()
		if err := tester.Click("Browse game path"); err != nil {
			t.Fatal(err)
		}
	}
	click()
	browse, ok := tester.AccessByRole(ui.RoleButton, "Browse game path")
	if !ok || !browse.Disabled {
		t.Fatalf("Browse must be unavailable while the native chooser is open: %+v", browse)
	}
	_ = tester.Click("Browse game path") // May return an error for a disabled button.
	if len(requests) != 1 {
		t.Fatalf("got %d requests for one open chooser", len(requests))
	}

	s.CancelNativeBrowse()
	if requests[0].ctx.Err() != context.Canceled {
		t.Fatal("dismissed Manage did not cancel its pending chooser")
	}
	tester.Frame()
	click()
	if len(requests) != 2 {
		t.Fatalf("got %d requests after reopening Browse", len(requests))
	}
	requests[0].done(t.TempDir(), nil)
	if s.GameRoot != "" || !s.BrowseLoading {
		t.Fatal("stale selection changed the current chooser")
	}
	selected := t.TempDir()
	requests[1].done(selected, nil)
	requests[1].done(t.TempDir(), nil)
	if s.GameRoot != selected || s.BrowseLoading {
		t.Fatalf("selection was not applied exactly once: %q, loading=%t", s.GameRoot, s.BrowseLoading)
	}
	tester.Frame()
	field, ok := tester.AccessByRole(ui.RoleTextField, "Game path")
	if !ok || field.Value != selected {
		t.Fatalf("native selection not shown in the path field: %+v", field)
	}
}

func TestManageLibraryNativeBrowseOwnerCloseDiscardsResultWithoutRedraw(t *testing.T) {
	s := NewManageLibraryState()
	original := t.TempDir()
	s.GameRoot = original
	var complete func(string, error)
	s.SelectDirectory = func(_ context.Context, done func(string, error)) {
		complete = done
	}
	redraws := 0
	s.browseNativeDirectory(func() { redraws++ })
	complete("", context.Canceled)
	complete(t.TempDir(), nil)
	if s.GameRoot != original || s.BrowseLoading || redraws != 0 {
		t.Fatal("owner close or late completion changed the path, kept the chooser busy, or redrew the closed window")
	}
}
