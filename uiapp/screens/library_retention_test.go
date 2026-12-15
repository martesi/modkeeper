package screens

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type libraryReadCounter struct {
	*libraryBackend
	reads int
}

func (b *libraryReadCounter) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	b.reads++
	return b.libraryBackend.GetLibraryWorkspace()
}

func TestLibraryRetainsCardsForSelectionResizeAndEquivalentSearch(t *testing.T) {
	id := "lib"
	mods := make([]models.ModSummary, 48)
	for i := range mods {
		mods[i] = models.ModSummary{ID: fmt.Sprintf("layout-%02d", i+1), Name: fmt.Sprintf("Layout Mod %02d", i+1), Type: models.ModTypeServer, LibraryID: id, IsEnabled: i < 24}
	}
	b := &libraryReadCounter{libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: mods}}}}
	state := NewLibraryState()
	state.TitlebarSearch = true
	v := ui.NewTester(func() { LibraryViewWithState(b, uiapp.Light(), state, nil, nil) }, 1200, 800)
	v.Frame()
	click := func(name string) {
		t.Helper()
		if err := v.Click(name); err != nil {
			t.Fatal(err)
		}
		v.Frame()
	}
	first, second, all := "Select Layout Mod 01", "Select Layout Mod 02", "Select all visible"
	rect := func(name string) ui.Rect {
		t.Helper()
		bounds, ok := v.Find(name)
		if !ok {
			t.Fatal(name)
		}
		return bounds
	}
	// Less than one node per mod leaves room for the local bulk button,
	// but not a remount of even one node on each card.
	stable := func(step string, change func()) {
		t.Helper()
		made := v.Stats().Made
		change()
		v.Frame()
		if delta := v.Stats().Made - made; b.reads != 1 || delta >= len(mods) {
			t.Fatalf("%s: workspace reads=%d nodes made=%d", step, b.reads, delta)
		}
	}
	stable("one", func() { click(first) })
	focused := state.selectionFocus.element
	stable("keyboard", func() { v.Key(0, ui.KeySpace) })
	if !focused.Focused() || len(state.SelectedIDs()) != 0 {
		t.Fatal("Space did not clear the same focused checkbox")
	}
	stable("select all", func() { click(all) })
	if !v.Focused(all) || len(state.SelectedIDs()) != len(mods) {
		t.Fatal("Select all lost selection or focus")
	}
	stable("clear all", func() { v.Key(0, ui.KeySpace) })
	if len(state.SelectedIDs()) != 0 {
		t.Fatal("Space did not clear Select all")
	}
	stable("one again", func() { click(first) })
	focused = state.selectionFocus.element
	for _, w := range []float32{1210, 1220, 1230, 1240, 1250, 760} {
		stable("resize", func() { v.Resize(w, 800) })
		if !focused.Focused() || (rect(second).Y > rect(first).Y) != (w < cardGridBreakpoint) {
			t.Fatalf("focus or columns at %v", w)
		}
	}
	v.Scroll(ui.Point{X: 300, Y: 500}, 0, 410)
	v.Frame()
	pos := rect(first).Y
	for _, q := range []string{"L", "Layout", "Layout Mod "} {
		stable("same results", func() { state.SetSearchQuery(q) })
		if !focused.Focused() || rect(first).Y != pos {
			t.Fatalf("lost focus or scroll on %q", q)
		}
	}
	state.SetSearchQuery("Layout Mod 4")
	v.Frame()
	if v.HasText("Layout Mod 01") || !v.HasText("Layout Mod 48") || b.reads != 1 {
		t.Fatal("real membership change did not filter the mounted snapshot")
	}
	click(all)
	if len(state.SelectedIDs()) != 10 {
		t.Fatalf("filtered scope=%v", state.SelectedIDs())
	}
	click(all)
	click("Select Layout Mod 41")
	click("Select Layout Mod 43")
	// A real workspace invalidation must prune the missing ID. Change the
	// surviving visible choice again before opening the bulk menu.
	b.mu.Lock()
	b.workspace.ModsByLibraryID[id] = slices.Delete(slices.Clone(mods), 42, 43)
	b.mu.Unlock()
	state.Refresh()
	v.Frame()
	if b.reads != 2 || v.HasText("Layout Mod 43") || !slices.Equal(state.SelectedIDs(), []string{"layout-01", "layout-41"}) {
		t.Fatalf("refresh: reads=%d selection=%v", b.reads, state.SelectedIDs())
	}
	click("Select Layout Mod 42")
	click("Select Layout Mod 41")
	click("Bulk actions")
	click("Disable selected")
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		b.mu.Lock()
		actions := slices.Clone(b.actions)
		b.mu.Unlock()
		if len(actions) > 0 {
			if len(actions) != 1 || !slices.Equal(actions[0].ModIDs, []string{"layout-01", "layout-42"}) {
				t.Fatalf("bulk scope=%+v", actions)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no bulk action")
}
