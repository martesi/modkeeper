//go:build !js

package uiapp_test

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	_ "github.com/martes/modkeeper/internal/testnetwork"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestCaptureUIReviewScreenshots(t *testing.T) {
	out := os.Getenv("MODKEEPER_UI_REVIEW_OUTPUT")
	if out == "" {
		t.Skip("set MODKEEPER_UI_REVIEW_OUTPUT to capture review screenshots")
	}
	home := os.Getenv("MODKEEPER_UI_REVIEW_HOME")
	if !filepath.IsAbs(home) {
		t.Fatal("MODKEEPER_UI_REVIEW_HOME must be an absolute fixture path")
	}
	game := filepath.Join(home, "SPT 4.0")
	if err := os.MkdirAll(game, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(out, 0700); err != nil {
		t.Fatal(err)
	}

	fixture := testkit.NewFixture(t)
	fixture.InstallArchives(
		fixture.WriteArchive("Quest Tracker", "entry.dll"),
		fixture.WriteArchive("Better Spawns", "entry.dll"),
	)
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.Theme = config.ThemeLight
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}

	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	view := uiapp.NewRootViewWithSystemPreference(uiapp.NewDesktopBackend(fixture.App, bus), bus, false)
	tt := ui.NewTester(view, 1200, 800)
	waitForRoot(t, tt)

	requirePaintedReviewText(t, tt, "Quest Tracker")
	saveReviewScreenshot(t, tt, out, "library")

	// Supply the native picker's result without opening an OS dialog in Tester.
	// The same selected path and form are captured on both revisions.
	installedManageState.SelectDirectory = func(_ context.Context, complete func(string, error)) {
		complete(game, nil)
	}
	for _, label := range []string{"Manage Library", "Add library", "Browse game path"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if field, ok := tt.AccessByRole(ui.RoleTextField, "Game path"); ok && field.Value == game {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("selected directory %q was not rendered: %q", game, tt.Texts())
		}
		tt.Frame()
		runtime.Gosched()
	}
	// The screenshot workflow copies this fixture into the base checkout.
	switch pointer := any(tt).(type) {
	case interface{ MoveTo(ui.Point) }:
		pointer.MoveTo(ui.Point{})
	case interface{ Move(float32, float32) }:
		pointer.Move(0, 0)
	default:
		t.Fatal("MyGo Tester cannot move the pointer")
	}
	saveReviewScreenshot(t, tt, out, "manage-library-picker")
}

func requirePaintedReviewText(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	box, ok := tt.Find(label)
	if !ok {
		t.Fatalf("review text %q is absent: %q", label, tt.Texts())
	}
	frame := tt.Image()
	// The fixture's light result row has no dark pixels except its text.
	// A system without usable fonts still reports the label via Find.
	for y := max(0, int(box.Y)); y < min(frame.Bounds().Max.Y, int(box.Y+box.H)); y++ {
		for x := max(0, int(box.X)); x < min(frame.Bounds().Max.X, int(box.X+box.W)); x++ {
			p := frame.RGBAAt(x, y)
			if p.A == 255 && max(p.R, p.G, p.B) < 160 {
				return
			}
		}
	}
	t.Fatalf("review text %q did not paint; check the screenshot font setup", label)
}

func saveReviewScreenshot(t *testing.T, tt *ui.Tester, out, name string) {
	t.Helper()
	f, err := os.Create(filepath.Join(out, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := png.Encode(f, tt.Image())
	closeErr := f.Close()
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
