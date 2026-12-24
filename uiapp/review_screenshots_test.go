//go:build !js

package uiapp_test

import (
	"context"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	_ "github.com/martes/modkeeper/internal/testnetwork"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/screens"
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

	// Both test processes must paint the same paths on the active Library tab.
	fixturePath := filepath.Join(home, "fixture")
	if err := os.Mkdir(fixturePath, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(fixturePath); err != nil {
			t.Error(err)
		}
	})
	fixture := testkit.NewFixtureAt(t, fixturePath)
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.Theme = config.ThemeLight
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}

	libraryName := "Screenshot Library"
	if _, err := fixture.App.RenameLibrary(models.RenameLibraryInput{
		LibraryID: *fixture.Workspace().ActiveLibraryID, Name: libraryName,
	}); err != nil {
		t.Fatal(err)
	}

	bus := uiapp.NewEventBus()
	archives, folders := 0, 0
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, manage func()) uiapp.RootScreens {
		library := screens.NewLibraryState()
		library.TitlebarSearch = true
		library.PickModFolder = func() { folders++ }
		libraries := screens.NewManageLibraryState()
		libraries.SupportsOpenPath = true
		libraries.SelectDirectory = func(_ context.Context, complete func(string, error)) { complete(game, nil) }
		return uiapp.RootScreens{
			Library: func(theme uiapp.Theme) {
				screens.LibraryViewWithActions(b, theme, library, manage, func() { archives++ }, nil)
			},
			ManageLibrary:      func(theme uiapp.Theme) { screens.ManageLibraryViewWithState(b, theme, libraries) },
			OnManageOpen:       libraries.Open,
			OnManageClose:      libraries.Close,
			SetSearchQuery:     library.SetSearchQuery,
			LibrarySearchQuery: func() string { return library.Search },
			SyncSessionState:   func(*uiapp.SessionState) { library.Refresh(); libraries.Refresh() },
		}
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(nil) })
	// Capture the actual active-library empty state before importing the fixtures.
	empty := ui.NewTester(uiapp.NewRootViewWithSystemPreference(uiapp.NewDesktopBackend(fixture.App, nil), nil, false), 1200, 800)
	waitForRoot(t, empty)
	requirePaintedReviewText(t, empty, locales.LibraryEmptyNoMods())
	requirePaintedReviewText(t, empty, locales.LibraryEmptyInstallBody())
	// Keep the whole pane in view to show vertical centering.
	saveReviewScreenshot(t, empty, out, "library-empty")
	empty.Close()
	fixture.InstallArchives(
		fixture.WriteArchive("Quest Tracker", "entry.dll"),
		fixture.WriteArchive("Better Spawns", "entry.dll"),
	)
	view := uiapp.NewRootViewWithSystemPreference(uiapp.NewDesktopBackend(fixture.App, bus), bus, false)
	tt := ui.NewTester(view, 1200, 800)
	waitForRoot(t, tt)
	take := func(scene string, labels ...string) { saveReviewScreenshot(t, tt, out, scene, labels...) }
	pointer := func(x, y float32) { moveReviewPointer(t, tt, ui.Point{X: x, Y: y}) }
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	hover := func(label string) {
		b := reviewControl(t, tt, label).Bounds
		pointer(b.X+b.W/2, b.Y+b.H/2)
	}
	clear := func() {
		pointer(0, 0)
		tt.Advance(250 * time.Millisecond)
	}

	base := os.Getenv("MODKEEPER_UI_REVIEW_BASE") == "1"
	syncChevron, addChevron := "More sync actions", "More add mod actions"
	toolbar := []string{"Manage Library", "Sync", "Add Mod"}
	for _, label := range []string{syncChevron, addChevron} {
		chevron, present := tt.AccessByRole(ui.RoleButton, label)
		if present && !chevron.Disabled {
			toolbar = append(toolbar, label)
		} else if !base || present {
			t.Fatalf("expected enabled control %q", label)
		}
	}
	for _, label := range toolbar {
		reviewControl(t, tt, label)
	}
	requirePaintedReviewText(t, tt, "Quest Tracker")
	take("library", toolbar...)

	hover("Sync")
	if _, present := tt.AccessByRole(ui.RoleMenuItem, "Purge"); present {
		requirePaintedReviewText(t, tt, "Purge")
		take("library-sync-menu", append(toolbar, "Purge")...)
	} else {
		if !base {
			t.Fatal("Sync hover did not reveal Purge")
		}
		clear()
		take("library-sync-menu", toolbar...)
		if err := os.WriteFile(filepath.Join(out, "library-sync-menu.closed"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	clear()

	hover("Add Mod")
	folderLabel := locales.LibraryActionsAddFolder()
	if _, present := tt.AccessByRole(ui.RoleMenuItem, folderLabel); !base && !present {
		t.Fatal("Add Mod hover did not reveal the Add folder menu item")
	}
	requirePaintedReviewText(t, tt, folderLabel)
	take("library-add-menu", append(toolbar, folderLabel)...)
	click(folderLabel)
	clear()
	click("Add Mod")
	if archives != 1 || folders != 1 {
		t.Fatalf("picker stubs did not receive separate actions: archives=%d folders=%d", archives, folders)
	}
	// MyGo retains focus after a click; one click away closes a focused menu.
	tt.ClickAt(ui.Point{X: 1150, Y: 400})
	clear()

	click("Manage Library")
	removeTitle := locales.LibraryManageDeleteLibraryNamed(libraryName)
	take("manage-library-footer", removeTitle, locales.LibraryManageRebuildCache(), locales.LibraryManageSaveName(), locales.LibraryManageDeploymentMethodLabel())

	click(removeTitle)
	files := reviewControl(t, tt, "Delete library files")
	if files.Role != ui.RoleCheckBox || files.Checked {
		t.Fatal("library removal must start with file deletion unchecked")
	}
	take("manage-library-remove", locales.LibraryManageDeleteLibraryTitle(libraryName), "Delete library files", "Cancel library deletion", "Confirm library deletion")
	click("Cancel library deletion")
	if _, ok := tt.AccessNamed("Confirm library deletion"); ok {
		t.Fatal("Cancel did not dismiss library removal")
	}

	click("Add library")
	click("Browse game path")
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
	clear()
	take("manage-library-picker", "Manage Library dialog")

	settingsScreen, err := screens.NewSettings(uiapp.NewDesktopBackend(fixture.App, bus))
	if err != nil {
		t.Fatal(err)
	}
	settingsTester := ui.NewTester(settingsScreen.View, 1200, 900)
	requirePaintedReviewText(t, settingsTester, "Interface Language")
	saveReviewScreenshot(t, settingsTester, out, "settings")
	if field, ok := settingsTester.AccessByRole(ui.RoleTextField, "Ignored files"); ok {
		settingsTester.ClickAt(field.Bounds.Center())
		settingsTester.Key(ui.Cmd, ui.KeyA)
		settingsTester.Type("LICENSE\nre:[\nre:^README(\\..*)?$")
		settingsTester.SetFocused(false)
		switch saver := any(settingsScreen).(type) {
		case interface{ WaitForIgnoredFilesSave() error }:
			if err := saver.WaitForIgnoredFilesSave(); err != nil {
				t.Fatal(err)
			}
		case interface{ WaitForIgnoredFilesSave() }:
			saver.WaitForIgnoredFilesSave()
		}
		settingsTester.Frame()
		saveReviewScreenshot(t, settingsTester, out, "settings-invalid")
	}
}

func moveReviewPointer(t *testing.T, tt *ui.Tester, point ui.Point) {
	t.Helper()
	// The screenshot workflow copies this fixture into the base checkout.
	switch pointer := any(tt).(type) {
	case interface{ MoveTo(ui.Point) }:
		pointer.MoveTo(point)
	case interface{ Move(float32, float32) }:
		pointer.Move(point.X, point.Y)
	default:
		t.Fatal("MyGo Tester cannot move the pointer")
	}
}

func reviewControl(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessNamed(label)
	if !ok || info.Bounds.W <= 0 || info.Bounds.H <= 0 {
		t.Fatalf("review control %q is absent: %q", label, tt.Texts())
	}
	return info
}

func requirePaintedReviewText(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	box, ok := tt.Find(label)
	if !ok {
		t.Fatalf("review text %q is absent: %q", label, tt.Texts())
	}
	frame := tt.Image()
	// A system without usable fonts still reports the label via Find.
	for y := max(0, int(box.Y)); y < min(frame.Bounds().Max.Y, int(box.Y+box.H)); y++ {
		for x := max(0, int(box.X)); x < min(frame.Bounds().Max.X, int(box.X+box.W)); x++ {
			p := frame.RGBAAt(x, y)
			if p.A == 255 && min(p.R, p.G, p.B) < 140 {
				return
			}
		}
	}
	t.Fatalf("review text %q did not paint; check the screenshot font setup", label)
}

func saveReviewScreenshot(t *testing.T, tt *ui.Tester, out, name string, labels ...string) {
	t.Helper()
	frame := tt.Image()
	var region image.Rectangle
	for _, label := range labels {
		b := reviewControl(t, tt, label).Bounds
		region = region.Union(image.Rect(int(math.Floor(float64(b.X))), int(math.Floor(float64(b.Y))),
			int(math.Ceil(float64(b.X+b.W))), int(math.Ceil(float64(b.Y+b.H)))))
	}
	if len(labels) == 0 {
		region = frame.Bounds()
	} else {
		region = region.Inset(-14).Intersect(frame.Bounds())
	}
	data, err := json.Marshal(region)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, name+".region.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(out, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := png.Encode(f, frame)
	closeErr := f.Close()
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
