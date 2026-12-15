//go:build js && wasm && journey_trace

package screens_test

import (
	"syscall/js"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
)

type traceRegistryBackend struct {
	uiapp.Backend
	workspace *models.LibraryWorkspace
}

func (b *traceRegistryBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return b.workspace, nil
}

func TestRegistryInspectorTraceLifecycle(t *testing.T) {
	active := "active"
	backend := &traceRegistryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &active}}
	state := &screens.RegistryState{Backend: backend, Theme: uiapp.Light(), Loading: true}
	tester := ui.NewTester(func() {
		state.ShellLayout, state.TitlebarSearch = true, true
		screens.RegistryViewInShell(state, func() ui.Point { return ui.Point{} })
	}, 1000, 800)
	trace := func() js.Value { return js.Global().Get("__modkeeperJourneyTrace").Get("registry.detail-close") }
	assertPresent := func() {
		t.Helper()
		value := trace()
		if value.IsUndefined() || value.Get("width").Float() <= 0 || value.Get("height").Float() <= 0 {
			t.Fatalf("inspector close trace has no bounds: %v", value)
		}
	}
	assertAbsent := func() {
		t.Helper()
		if value := trace(); !value.IsUndefined() {
			t.Fatalf("inspector close trace should be absent: %v", value)
		}
	}
	state.Results = &models.ForgeSearchResponse{}
	state.Detail = &models.ForgeDetail{Name: "Details"}
	tester.Frame()
	assertPresent()
	backend.workspace.ActiveLibraryID = nil
	tester.Frame()
	assertAbsent()
	backend.workspace.ActiveLibraryID = &active
	tester.Frame()
	assertPresent()
	state.Results = nil
	tester.Frame()
	assertAbsent()
	state.Results = &models.ForgeSearchResponse{}
	tester.Frame()
	assertPresent()
	if err := tester.Click("Close details"); err != nil {
		t.Fatal(err)
	}
	assertAbsent()
	state.Detail = &models.ForgeDetail{Name: "Reopened details"}
	tester.Frame()
	assertPresent()
}
