package uiapp

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestShellNavigationAndSearch(t *testing.T) {
	var navigated MKDestination
	tasksOpened := false
	search := ""
	searchCalls := 0
	tester := ui.NewTester(func(c *ui.Context) {
		MKShellView(c, MKShellOptions{
			Theme: MKLight(), Selected: MKLibrary, SearchValue: &search,
			Content:          func(c *ui.Context) { ui.Text(c, "Wide main content") },
			OnNavigate:       func(destination MKDestination) { navigated = destination },
			OnOpenTaskCenter: func() { tasksOpened = true },
			OnSearch:         func(query string) { searchCalls++; search = query },
		})
	}, 1440, 900)

	for _, label := range []string{"Library", "Registry", "Tasks", "Settings", "Modkeeper", "Search mods…", "Ctrl K", "Wide main content"} {
		if !tester.HasText(label) {
			t.Errorf("shell is missing %q; rendered text: %q", label, tester.Texts())
		}
	}
	if err := tester.Click("Search mods"); err != nil {
		t.Fatalf("click search trigger: %v", err)
	}
	if searchCalls != 1 || search != "" {
		t.Fatalf("search callback calls/query = %d/%q, want 1/empty query", searchCalls, search)
	}
	for _, destination := range []MKDestination{MKLibrary, MKRegistry, MKSettings} {
		if err := tester.Click(string(destination)); err != nil {
			t.Fatalf("click %s: %v", destination, err)
		}
		if navigated != destination {
			t.Errorf("navigation callback = %q, want %q", navigated, destination)
		}
	}
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	if !tasksOpened {
		t.Fatal("Tasks did not open task center")
	}
}

func TestShellCollapseChangesRailGeometry(t *testing.T) {
	collapsed := false
	tester := ui.NewTester(func(c *ui.Context) {
		MKShellView(c, MKShellOptions{Theme: MKLight(), Selected: MKLibrary, NavigationCollapsed: &collapsed})
	}, 1200, 800)
	if err := tester.Click("Collapse navigation"); err != nil {
		t.Fatal(err)
	}
	rail, ok := tester.Find("Main navigation")
	if !ok || rail.W != 48 || !collapsed {
		t.Fatalf("collapsed rail = %+v, found=%v, preference=%v", rail, ok, collapsed)
	}
	if err := tester.Click("Expand navigation"); err != nil {
		t.Fatal(err)
	}
	rail, _ = tester.Find("Main navigation")
	if rail.W != 184 || collapsed {
		t.Fatalf("expanded rail = %+v, preference=%v", rail, collapsed)
	}
	tester.SetSize(350, 800)
	rail, _ = tester.Find("Main navigation")
	if rail.W != 48 || collapsed {
		t.Fatalf("narrow rail = %+v, preference=%v", rail, collapsed)
	}
	tester.SetSize(1200, 800)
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
	rail, _ = tester.Find("Main navigation")
	if rail.W != 48 || !collapsed {
		t.Fatalf("keyboard collapse rail = %+v, preference=%v", rail, collapsed)
	}
	tester.SetSize(350, 800)
	_ = tester.Click("Expand navigation")
	tester.SetSize(1200, 800)
	rail, _ = tester.Find("Main navigation")
	if rail.W != 48 || !collapsed {
		t.Fatalf("narrow toggle changed preference: rail=%+v, preference=%v", rail, collapsed)
	}
}

func TestShellSettingsSearchUnavailable(t *testing.T) {
	searchCalls := 0
	tester := ui.NewTester(func(c *ui.Context) {
		MKShellView(c, MKShellOptions{Theme: MKLight(), Selected: MKSettings, OnSearch: func(string) { searchCalls++ }})
	}, 1200, 800)
	if !tester.HasText("Search unavailable here") {
		t.Fatalf("settings search placeholder missing: %q", tester.Texts())
	}
	_ = tester.Click("Search unavailable here")
	if searchCalls != 0 {
		t.Fatalf("settings search callback calls = %d, want 0", searchCalls)
	}
}

func TestShellGeometryMatchesOriginal(t *testing.T) {
	tester := ui.NewTester(func(c *ui.Context) {
		MKShellView(c, MKShellOptions{
			Theme: MKLight(), Selected: MKLibrary,
			Content: func(c *ui.Context) { ui.Text(c, "Geometry content") },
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
	titlebar := find("shell.titlebar")
	if titlebar.X != 0 || titlebar.Y != 0 || titlebar.W != window.W || titlebar.H != 44 {
		t.Errorf("titlebar bounds = %+v, want full-width 44px titlebar", titlebar)
	}
	rail := find("Main navigation")
	if rail.W != 184 || rail.Y != 44 || rail.H != window.H-44 {
		t.Errorf("rail bounds = %+v, want width 184 below titlebar", rail)
	}
	search := find("Search mods")
	if search.W != 320 || search.H != 32 || search.X+search.W/2 != window.W/2 {
		t.Errorf("search trigger bounds = %+v, want centered 320x32 control", search)
	}
	indicator := find("shell.selected-indicator")
	if indicator.W != 3 || indicator.H != 16 || indicator.X < rail.X+rail.W-8 {
		t.Errorf("selected indicator bounds = %+v, want 3x16 at rail right edge", indicator)
	}
	content := find("shell.content-panel")
	if content.W != 1000 || content.X < rail.X+rail.W || content.X+content.W > window.W {
		t.Errorf("content panel bounds = %+v, want centered width cap 1000px", content)
	}

	for _, label := range []string{"Library", "Registry", "Tasks", "Settings"} {
		icon, ok := tester.Find("shell.icon." + label)
		if !ok {
			t.Errorf("navigation icon for %q not found", label)
			continue
		}
		if icon.W != 20 || icon.H != 20 {
			t.Errorf("navigation icon for %q bounds = %+v, want 20x20", label, icon)
		}
	}
}

func TestShellNavigationRowGeometry(t *testing.T) {
	for _, tc := range []struct {
		name      string
		width     int
		collapsed bool
		rowWidth  float32
		iconX     float32
	}{
		{"expanded", 1200, false, 175, 16},
		{"compact", 1200, true, 39, 13.5},
		{"narrow", 350, false, 39, 13.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			collapsed := tc.collapsed
			tester := ui.NewTester(func(c *ui.Context) {
				MKShellView(c, MKShellOptions{Theme: MKLight(), Selected: MKLibrary, NavigationCollapsed: &collapsed})
			}, tc.width, 800)
			for i, name := range []string{"Library", "Registry", "Tasks", "Settings"} {
				label := name
				if name == "Tasks" {
					label = "Task center"
				}
				y := []float32{48, 88, 720, 760}[i]
				row, ok := tester.Find(label)
				if !ok || row != (ui.Rect{X: 4, Y: y, W: tc.rowWidth, H: 36}) {
					t.Errorf("%s row = %+v, found=%v", name, row, ok)
				}
				icon, ok := tester.Find("shell.icon." + name)
				if !ok || icon != (ui.Rect{X: tc.iconX, Y: y + 8, W: 20, H: 20}) {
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
				tester := ui.NewTester(func(c *ui.Context) {
					MKShellView(c, MKShellOptions{Theme: theme.mk, Selected: MKLibrary, NavigationCollapsed: &collapsed})
				}, layout.width, 800)
				rowColor := func(label string) (ui.Rect, ui.Color) {
					t.Helper()
					row, ok := tester.Find(label)
					if !ok || row.W < 30 || row.H != 36 {
						t.Fatalf("%s row missing or clipped: %+v, found=%t", label, row, ok)
					}
					pixel := tester.Image().RGBAAt(int(row.X+row.W)-8, int(row.Y+row.H/2))
					return row, ui.Color{R: pixel.R, G: pixel.G, B: pixel.B, A: pixel.A}
				}
				if _, got := rowColor("Library"); got != color(theme.mk.SurfaceHover) {
					t.Fatalf("selected row surface = %v; want %v", got, color(theme.mk.SurfaceHover))
				}
				settings, idle := rowColor("Settings")
				if idle != color(theme.mk.Background) {
					t.Fatalf("idle row surface = %v; want %v", idle, color(theme.mk.Background))
				}
				icon, ok := tester.Find("shell.icon.Settings")
				if !ok || icon.X < settings.X || icon.X+icon.W > settings.X+settings.W ||
					icon.Y+icon.H/2 != settings.Y+settings.H/2 {
					t.Fatalf("Settings icon is not centered vertically inside its row: icon=%+v row=%+v found=%t", icon, settings, ok)
				}
				tester.Move(settings.X+8, settings.Y+settings.H/2)
				if row, hover := rowColor("Settings"); hover != color(theme.mk.SurfaceHover) || row != settings {
					t.Fatalf("hovered row = %+v with surface %v; want %+v and surface %v", row, hover, settings, color(theme.mk.SurfaceHover))
				}
			})
		}
	}
}

func TestShellTopAlignedContentOption(t *testing.T) {
	tester := ui.NewTester(func(c *ui.Context) {
		MKShellView(c, MKShellOptions{
			Theme: MKLight(), Selected: MKSettings, ContentTopAligned: true,
			Content: func(c *ui.Context) { ui.Box(c).Height(20).Label("shell.top-content") },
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
	tester := ui.NewTester(func(c *ui.Context) {
		MKShellView(c, MKShellOptions{
			Theme: MKLight(), Selected: MKLibrary, ContentFullWidth: true,
			Content: func(c *ui.Context) { ui.Box(c).FillWidth().Height(20).Label("shell.full-width-content") },
		})
	}, 1440, 900)
	content, ok := tester.Find("shell.full-width-content")
	if !ok || content.X != 200 || content.Y != 56 || content.W != 1224 {
		t.Fatalf("full-width content bounds = %+v, found=%v; want original 16 px side and 12 px top margins", content, ok)
	}
}

func TestShellExposesNamedControlsAndExactlyOneCurrentPage(t *testing.T) {
	selected := MKLibrary
	collapsed := false
	tester := ui.NewTester(func(c *ui.Context) {
		MKShellView(c, MKShellOptions{
			Theme: MKDark(), Selected: selected, NavigationCollapsed: &collapsed,
			OnNavigate: func(destination MKDestination) { selected = destination },
		})
	}, 1200, 800)
	assertPage := func(toggle string) {
		t.Helper()
		if _, ok := tester.AccessByRole(ui.RoleNavigation, "Main navigation"); !ok {
			t.Fatal("main navigation landmark not exposed")
		}
		for _, label := range []string{toggle, "Task center"} {
			button, ok := tester.AccessByRole(ui.RoleButton, label)
			if !ok || button.Current != ui.CurrentNone {
				t.Fatalf("shell action %q not exposed as a non-page button: %+v", label, button)
			}
		}
		for _, page := range []MKDestination{MKLibrary, MKRegistry, MKSettings} {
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
		if selected == MKSettings {
			label = "Search unavailable here"
		}
		search, ok := tester.AccessByRole(ui.RoleButton, label)
		if !ok || search.Disabled != (selected == MKSettings) || search.Current != ui.CurrentNone {
			t.Fatalf("search %q not exposed with the expected state: %+v", label, search)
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
	click("Settings")
	assertPage("Expand navigation")
	tester.SetSize(350, 800)
	assertPage("Expand navigation")
	click("Library")
	assertPage("Expand navigation")
}
