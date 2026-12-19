package screens

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/internal/licenses"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestSettingsAboutNativeInteraction(t *testing.T) {
	fixture := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(fixture.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(screen.View, 1000, 720)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tt.Frame()
	}
	if tt.HasText("Repository") {
		t.Fatal("Settings should open on General")
	}
	click("About")
	for _, label := range []string{"Version", uiapp.BuildVersion, "Repository", "martesi/modkeeper", "View licenses"} {
		if !tt.HasText(label) {
			t.Errorf("About missing %q", label)
		}
	}
	if tt.HasText("App Theme") {
		t.Error("General controls should not appear in About")
	}
	click("martesi/modkeeper")
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{settingsRepository}) {
		t.Fatalf("opened URLs = %q", got)
	}

	notices := licenses.ThirdParty()
	if len(notices) < 2 {
		t.Fatalf("expected multiple bundled libraries, got %v", len(notices))
	}
	dialog := func() (ui.AccessInfo, bool) { return tt.AccessByRole(ui.RoleDialog, "Open-source licenses") }
	click("View licenses")
	if _, ok := dialog(); !ok || !tt.Focused("Library") {
		t.Fatal("license dialog did not open with focus on the chooser")
	}
	click("Library")
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText(notices[1].Name) || !tt.HasText(notices[1].Text) {
		t.Fatalf("did not switch to %q", notices[1].Name)
	}
	click("Library")
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	last := notices[len(notices)-1]
	if !tt.HasText(last.Name) || !tt.HasText(last.Text) {
		t.Fatalf("scrollable picker did not reach %q", last.Name)
	}
	tt.Resize(500, 420)
	tt.Frame()
	if panel, ok := dialog(); !ok || panel.Bounds.X < 0 || panel.Bounds.X+panel.Bounds.W > 500 ||
		panel.Bounds.Y < 0 || panel.Bounds.Y+panel.Bounds.H > 420 {
		t.Fatalf("narrow modal escapes window: %+v", panel.Bounds)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := dialog(); ok || !tt.Focused("View licenses") {
		t.Fatal("Escape did not close and return focus to View licenses")
	}
	click("View licenses")
	initial := slices.IndexFunc(notices, func(notice licenses.Notice) bool { return notice.Name == "MyGo" })
	if !tt.HasText(notices[max(0, initial)].Name) {
		t.Fatal("reopen should select bundled MyGo when present")
	}
	click("Close license dialog")
	if _, ok := dialog(); ok || !tt.Focused("View licenses") {
		t.Fatal("header close did not restore focus")
	}
	click("View licenses")
	click("Close")
	if _, ok := dialog(); ok || !tt.Focused("View licenses") {
		t.Fatal("footer close did not restore focus")
	}
	click("General")
	click("About")
	if _, ok := dialog(); ok {
		t.Fatal("returning to About should not reopen the dialog")
	}
}

func TestSettingsLicenseReaderScrollsAndCopiesUnmodifiedText(t *testing.T) {
	open := ui.NewSignal(true)
	const first = "First notice"
	const last = "End of notice"
	body := first + "\n" + strings.Repeat("Full copyright and permission text.\n", 44) + last
	tt := ui.NewTester(func() {
		settingsLicenseDialog(open, func() []licenses.Notice {
			return []licenses.Notice{{Name: "Sample library", Text: body}}
		})
	}, 560, 450)
	bounds, ok := tt.Find(body)
	if !ok || bounds.H < 450 {
		t.Fatalf("long license was not laid out as scrollable text: %+v", bounds)
	}
	point := ui.Point{X: bounds.X + 20, Y: bounds.Y + 20}
	tt.ClickAt(point)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != body {
		t.Fatal("copy did not preserve the full notice")
	}
	tt.Scroll(point, 0, 700)
	tt.Frame()
	after, _ := tt.Find(body)
	if after.Y >= bounds.Y {
		t.Fatalf("wheel did not move the notice: y=%v before=%v", after.Y, bounds.Y)
	}
}
