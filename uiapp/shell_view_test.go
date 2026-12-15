package uiapp

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestShellNavigationAndSearch(t *testing.T) {
	var navigated MKDestination
	search, changed := "", ""
	tester := ui.NewTester(func() {
		MKShellView(MKShellOptions{
			Theme: MKLight(), Selected: MKLibrary, SearchValue: &search,
			SearchPlaceholder: "Search mods…",
			Content:           func() { ui.Text("Wide main content") },
			OnNavigate:        func(destination MKDestination) { navigated = destination },
			OnSearchChange:    func(query string) { changed = query },
		})
	}, 1440, 900)
	if err := tester.Click("Search mods"); err != nil {
		t.Fatal(err)
	}
	tester.Type("Fixture")
	if search != "Fixture" || changed != search {
		t.Fatalf("direct search = %q, callback = %q", search, changed)
	}
	for _, destination := range []MKDestination{MKLibrary, MKRegistry, MKSettings, MKTasks} {
		if err := tester.Click(string(destination)); err != nil {
			t.Fatal(err)
		}
		if navigated != destination {
			t.Errorf("navigation callback = %q, want %q", navigated, destination)
		}
	}
}

func TestShellCollapseChangesRailGeometry(t *testing.T) {
	collapsed := false
	tester := ui.NewTester(func() {
		MKShellView(MKShellOptions{Theme: MKLight(), Selected: MKLibrary, NavigationCollapsed: &collapsed})
	}, 1200, 800)
	if tester.HasText("Navigation") {
		t.Fatal("navigation toggle displays a text label")
	}
	if err := tester.Click("Collapse navigation"); err != nil {
		t.Fatal(err)
	}
	if !collapsed {
		t.Fatal("toggle did not update the navigation preference immediately")
	}
	tester.Advance(160 * time.Millisecond)
	rail, ok := tester.Find("Main navigation")
	if !ok || rail.W != 48 || !collapsed {
		t.Fatalf("collapsed rail = %+v, found=%v, preference=%v", rail, ok, collapsed)
	}
	if err := tester.Click("Expand navigation"); err != nil {
		t.Fatal(err)
	}
	if collapsed {
		t.Fatal("toggle did not update the navigation preference immediately")
	}
	tester.Advance(160 * time.Millisecond)
	rail, _ = tester.Find("Main navigation")
	if rail.W != 184 || collapsed {
		t.Fatalf("expanded rail = %+v, preference=%v", rail, collapsed)
	}
	tester.Resize(float32(350), float32(800))
	rail, _ = tester.Find("Main navigation")
	if rail.W != 48 || collapsed {
		t.Fatalf("narrow rail = %+v, preference=%v", rail, collapsed)
	}
	tester.Resize(float32(1200), float32(800))
	rail, _ = tester.Find("Main navigation")
	if rail.W != 184 {
		t.Fatalf("rail after resize = %+v", rail)
	}
	if !tester.Focused("Collapse navigation") {
		tester.Key(0, ui.KeyTab)
	}
	if !tester.Focused("Collapse navigation") {
		t.Fatal("toggle not keyboard focusable after resize")
	}
	tester.Key(0, ui.KeyEnter)
	if !collapsed {
		t.Fatal("toggle did not update the navigation preference immediately")
	}
	tester.Advance(160 * time.Millisecond)
	rail, _ = tester.Find("Main navigation")
	if rail.W != 48 || !collapsed {
		t.Fatalf("keyboard collapse rail = %+v, preference=%v", rail, collapsed)
	}
	tester.Resize(float32(350), float32(800))
	_ = tester.Click("Expand navigation")
	tester.Resize(float32(1200), float32(800))
	rail, _ = tester.Find("Main navigation")
	if rail.W != 48 || !collapsed {
		t.Fatalf("narrow toggle changed preference: rail=%+v, preference=%v", rail, collapsed)
	}
}

func TestShellRailMotionKeepsGeometryAndFocus(t *testing.T) {
	compact := true
	tt := ui.NewTester(func() {
		MKShellView(MKShellOptions{Theme: MKLight(), Selected: MKLibrary, NavigationCollapsed: &compact, ContentFullWidth: true})
	}, 900, 520)
	if err := tt.Focus("Expand navigation"); err != nil {
		t.Fatal(err)
	}
	width := func(toggle string) float32 {
		t.Helper()
		rail, ok := tt.Find("Main navigation")
		content, _ := tt.Find("Workspace content")
		icon, _ := tt.Find("shell.icon.Library")
		if !ok || !tt.Focused(toggle) || icon.X != 16 || content.X != rail.W+20 {
			t.Fatalf("%s focus=%v rail=%+v icon=%+v content=%+v", toggle, tt.Focused(toggle), rail, icon, content)
		}
		return rail.W
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	opening := width("Collapse navigation")
	if compact || opening <= 48 || opening >= 184 {
		t.Fatalf("opening width=%g compact=%v", opening, compact)
	}
	tt.Key(0, ui.KeyEnter)
	closing := width("Expand navigation")
	if !compact || closing >= opening || closing <= 48 {
		t.Fatalf("reversal %g -> %g compact=%v", opening, closing, compact)
	}
	tt.Key(0, ui.KeyEnter)
	if w := width("Collapse navigation"); compact || w <= closing || w >= 184 {
		t.Fatalf("reopening %g -> %g compact=%v", closing, w, compact)
	}
	// Resize mid-animation: both the rail and its sibling must snap in the same frame.
	tt.Resize(350, 520)
	if w := width("Expand navigation"); w != 48 || compact {
		t.Fatalf("narrow width=%g compact=%v", w, compact)
	}
	tt.Resize(900, 520)
	if w := width("Collapse navigation"); w != 184 || compact {
		t.Fatalf("restored width=%g compact=%v", w, compact)
	}
	tt.SetReduceMotion(true)
	tt.Key(0, ui.KeyEnter)
	if w := width("Expand navigation"); w != 48 || !compact {
		t.Fatalf("reduced-motion width=%g compact=%v", w, compact)
	}
	tt.Key(0, ui.KeyEnter)
	if w := width("Collapse navigation"); w != 184 || compact {
		t.Fatalf("reduced-motion width=%g compact=%v", w, compact)
	}
}

func TestShellSettingsSearchUnavailable(t *testing.T) {
	query := ""
	tester := ui.NewTester(func() {
		MKShellView(MKShellOptions{Theme: MKLight(), Selected: MKSettings, SearchValue: &query})
	}, 1200, 800)
	if _, found := tester.Find("Search mods"); found {
		t.Fatal("Settings renders the Library search")
	}
}

func TestShellGeometry(t *testing.T) {
	query := ""
	tester := ui.NewTester(func() {
		MKShellView(MKShellOptions{
			Theme: MKLight(), Selected: MKLibrary, SearchValue: &query,
			Content: func() { ui.Text("Geometry content") },
		})
	}, 1440, 900)

	find := func(label string) ui.Rect {
		t.Helper()
		r, ok := tester.Find(label)
		if !ok {
			t.Fatalf("shell is missing labeled element %q; rendered text: %q", label, tester.Texts())
		}
		return r
	}

	window := ui.Rect{W: 1440, H: 900}
	titlebar := find("Title bar")
	if titlebar.X != 0 || titlebar.Y != 0 || titlebar.W != window.W || titlebar.H != 44 {
		t.Errorf("titlebar bounds = %+v, want full-width 44px titlebar", titlebar)
	}
	rail := find("Main navigation")
	if rail.W != 184 || rail.Y != 44 || rail.H != window.H-44 {
		t.Errorf("rail bounds = %+v, want width 184 below titlebar", rail)
	}
	search := find("Search bar")
	if search.W != 384 || search.H != 28 || search.X+search.W/2 != window.W/2 || search.Y != 8 {
		t.Errorf("search bounds = %+v, want centered 384x28 control", search)
	}
	indicator := find("shell.selected-indicator")
	if indicator != (ui.Rect{X: 6, Y: 98, W: 3, H: 20}) {
		t.Errorf("selected indicator bounds = %+v, want 3x20 at the left edge of Library", indicator)
	}
	content := find("Workspace content")
	if content.W != 1000 || content.X < rail.X+rail.W || content.X+content.W > window.W {
		t.Errorf("content panel bounds = %+v, want centered width cap 1000px", content)
	}

	for _, label := range []string{"Library", "Registry", "Tasks", "Settings"} {
		icon, ok := tester.Find("shell.icon." + label)
		if !ok {
			t.Errorf("navigation icon for %q not found", label)
			continue
		}
		if icon.W != 16 || icon.H != 16 {
			t.Errorf("navigation icon for %q bounds = %+v, want 16x16", label, icon)
		}
	}
}

func TestShellNavigationRowGeometry(t *testing.T) {
	for _, tc := range []struct {
		name      string
		width     int
		collapsed bool
		rowWidth  float32
	}{
		{"expanded", 1200, false, 171},
		{"compact", 1200, true, 35},
		{"narrow", 350, false, 35},
	} {
		t.Run(tc.name, func(t *testing.T) {
			collapsed := tc.collapsed
			tester := ui.NewTester(func() {
				MKShellView(MKShellOptions{Theme: MKLight(), Selected: MKLibrary, NavigationCollapsed: &collapsed})
			}, float32(tc.width), 800)
			for i, name := range []string{"Library", "Registry", "Tasks", "Settings"} {
				y := float32(92 + i*36)
				if name == "Settings" {
					y = 760
				}
				row, ok := tester.Find(name)
				if !ok || row != (ui.Rect{X: 6, Y: y, W: tc.rowWidth, H: 32}) {
					t.Errorf("%s row = %+v, found=%v", name, row, ok)
				}
				icon, ok := tester.Find("shell.icon." + name)
				if !ok || icon != (ui.Rect{X: 16, Y: y + 8, W: 16, H: 16}) {
					t.Errorf("%s icon = %+v, found=%v", name, icon, ok)
				}
			}
		})
	}
}

func TestShellNavigationRowHoverMatchesSelectedSurface(t *testing.T) {
	for _, theme := range []struct {
		name string
		mk   MKTheme
	}{{"light", MKLight()}, {"dark", MKDark()}} {
		for _, layout := range []struct {
			name      string
			width     int
			collapsed bool
		}{{"expanded", 1200, false}, {"compact", 1200, true}, {"narrow", 350, false}} {
			t.Run(theme.name+"/"+layout.name, func(t *testing.T) {
				collapsed := layout.collapsed
				tester := ui.NewTester(func() {
					MKShellView(MKShellOptions{Theme: theme.mk, Selected: MKLibrary, NavigationCollapsed: &collapsed})
				}, float32(layout.width), 800)
				rowColor := func(label string) (ui.Rect, s.Color) {
					t.Helper()
					row, ok := tester.Find(label)
					if !ok || row.W < 30 || row.H != 32 {
						t.Fatalf("%s row missing or clipped: %+v, found=%t", label, row, ok)
					}
					pixel := tester.Image().RGBAAt(int(row.X+row.W)-8, int(row.Y+row.H/2))
					return row, s.RGBA(pixel.R, pixel.G, pixel.B, float32(pixel.A)/255)
				}
				if _, got := rowColor("Library"); got != color(theme.mk.SurfaceHover) {
					t.Fatalf("selected row surface = %v; want %v", got, color(theme.mk.SurfaceHover))
				}
				settings, idle := rowColor("Settings")
				if idle == color(theme.mk.SurfaceHover) {
					t.Fatalf("idle Settings must be visually distinct from selected and hovered rows: %v", idle)
				}
				icon, ok := tester.Find("shell.icon.Settings")
				if !ok || icon.X < settings.X || icon.X+icon.W > settings.X+settings.W ||
					icon.Y+icon.H/2 != settings.Y+settings.H/2 {
					t.Fatalf("Settings icon is not centered vertically inside its row: icon=%+v row=%+v found=%t", icon, settings, ok)
				}
				tester.MoveTo(ui.Point{X: settings.X + 8, Y: settings.Y + settings.H/2})
				if row, hover := rowColor("Settings"); hover != color(theme.mk.SurfaceHover) || row != settings {
					t.Fatalf("hovered row = %+v with surface %v; want %+v and surface %v", row, hover, settings, color(theme.mk.SurfaceHover))
				}
			})
		}
	}
}

func TestShellTopAlignedContentOption(t *testing.T) {
	tester := ui.NewTester(func() {
		MKShellView(MKShellOptions{
			Theme: MKLight(), Selected: MKSettings, ContentTopAligned: true,
			Content: func() { ui.Box().Style(s.Height(20)).Label("shell.top-content") },
		})
	}, 1200, 800)
	content, ok := tester.Find("shell.top-content")
	if !ok {
		t.Fatal("top-aligned content is missing")
	}
	if content.Y < 44 || content.Y > 80 {
		t.Errorf("top-aligned content begins at y=%g, want near the titlebar (44-80)", content.Y)
	}
}

func TestShellLibraryContentUsesAvailableWidth(t *testing.T) {
	tester := ui.NewTester(func() {
		MKShellView(MKShellOptions{
			Theme: MKLight(), Selected: MKLibrary, ContentFullWidth: true,
			Content: func() { ui.Box().Style(s.Width(s.Fill), s.Height(20)).Label("shell.full-width-content") },
		})
	}, 1440, 900)
	content, ok := tester.Find("shell.full-width-content")
	if !ok || content.X != 204 || content.Y != 64 || content.W != 1216 {
		t.Fatalf("full-width content bounds = %+v, found=%v; want 20 px workspace margins", content, ok)
	}
}

func TestShellExposesNamedControlsAndExactlyOneCurrentPage(t *testing.T) {
	selected := ui.NewSignal(MKLibrary)
	collapsed := false
	query := ""
	tester := ui.NewTester(func() {
		ui.DynamicOn(selected.Get, func(page MKDestination) {
			MKShellView(MKShellOptions{SearchValue: &query,
				Theme: MKDark(), Selected: page, NavigationCollapsed: &collapsed,
				OnNavigate: selected.Set,
			})
		})
	}, 1200, 800)
	assertPage := func(toggle string) {
		selected := selected.Peek()
		t.Helper()
		if _, ok := tester.AccessByRole(ui.RoleNavigation, "Main navigation"); !ok {
			t.Fatal("main navigation landmark not exposed")
		}
		if button, ok := tester.AccessByRole(ui.RoleButton, toggle); !ok || button.Current != ui.CurrentNone {
			t.Fatalf("rail toggle %q not exposed as a non-page button: %+v", toggle, button)
		}
		for _, page := range []MKDestination{MKLibrary, MKRegistry, MKTasks, MKSettings} {
			button, ok := tester.AccessByRole(ui.RoleButton, string(page))
			want := ui.CurrentNone
			if page == selected {
				want = ui.CurrentPage
			}
			if !ok || button.Current != want {
				t.Fatalf("%s current-page state = %v, want %v (present=%v)", page, button.Current, want, ok)
			}
		}
		label := "Search mods"
		if selected == MKRegistry {
			label = "Search Forge"
		}
		search, ok := tester.AccessByRole(ui.RoleTextField, label)
		wantSearch := selected == MKLibrary || selected == MKRegistry
		if ok != wantSearch || ok && (search.Disabled || search.Current != ui.CurrentNone) {
			t.Fatalf("search %q presence=%v; want %v: %+v", label, ok, wantSearch, search)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	assertPage("Collapse navigation")
	click("Collapse navigation")
	click("Registry")
	assertPage("Expand navigation")
	click("Tasks")
	assertPage("Expand navigation")
	click("Settings")
	assertPage("Expand navigation")
	tester.Resize(float32(350), float32(800))
	assertPage("Expand navigation")
	click("Library")
	assertPage("Expand navigation")
}

func TestShellTitleBarPreservesBrandColors(t *testing.T) {
	for _, theme := range []MKTheme{MKLight(), MKDark()} {
		for _, width := range []float32{440, 1200} {
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(MKMyGoTheme(theme))
				shellTitleBar(MKShellOptions{Theme: theme}, color(theme.Surface))
			}, width, 80)
			// The title may be hidden on compact windows. The mark must retain
			// both original fills, not inherit the monochrome icon tint.
			img := tt.Image()
			var black, coral bool
			for y := 10; y < 34; y++ {
				for x := 12; x < 36; x++ {
					p := img.RGBAAt(x, y)
					black = black || p.R < 50 && p.G < 50 && p.B < 50 && p.A == 255
					coral = coral || p.R > 240 && p.G >= 125 && p.G < 170 && p.B < 150 && p.A == 255
				}
			}
			if !black || !coral {
				t.Fatalf("width %v dark %t: black M=%t, coral K=%t", width, theme.Dark, black, coral)
			}
		}
	}
}
