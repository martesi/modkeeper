package screens

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryManageLibrariesButtonMotion(t *testing.T) {
	state := &RegistryState{Backend: &registryBackend{workspace: &models.LibraryWorkspace{}}, Theme: uiapp.MKDark()}
	calls := 0
	state.OnManageLibraries = func() { calls++ }
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(uiapp.MKMyGoTheme(state.Theme))
		registryPageForTest(state)
	}, 1000, 800)
	node, ok := tt.AccessByRole(ui.RoleButton, locales.RegistryEmptyManageLibraries())
	if !ok || node.Offscreen {
		t.Fatal("Manage Libraries is unavailable")
	}
	r := node.Bounds
	pixel := func() [4]byte {
		p := tt.Image().RGBAAt(int(r.X)+7, int(r.Y)+int(r.H)/2)
		return [4]byte{p.R, p.G, p.B, p.A}
	}
	tt.MoveTo(ui.Point{X: 2, Y: 790})
	rest := pixel()
	hit := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.MoveTo(hit)
	tt.Advance(45 * time.Millisecond)
	middle := pixel()
	tt.Advance(105 * time.Millisecond)
	if hover := pixel(); middle == rest || middle == hover || hover == rest {
		t.Fatalf("visible Manage Libraries hover has no intermediate frame: %v → %v → %v", rest, middle, hover)
	}
	tt.ClickAt(hit)
	if calls != 1 {
		t.Fatalf("Manage Libraries calls=%d, want 1", calls)
	}
}
