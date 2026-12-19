package uiapp

import (
	"bytes"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/logic"
)

func TestThemeSurfaceColorsDiffer(t *testing.T) {
	light, dark := MKLight(), MKDark()
	if light.SurfaceColor() == dark.SurfaceColor() {
		t.Fatalf("light and dark surfaces should differ: %#08x", light.SurfaceColor())
	}
	if !dark.Dark || light.Dark {
		t.Fatalf("theme appearance flags are wrong: light=%v dark=%v", light.Dark, dark.Dark)
	}
}

func TestAccentSwatchesAreReadableInBothThemes(t *testing.T) {
	for _, base := range []MKTheme{MKLight(), MKDark()} {
		for _, swatch := range []struct{ name, value string }{
			{"Default", "default"}, {"Pink", "#e91e63"}, {"Blue", "#6c8ef5"},
			{"Green", "#3ecf8e"}, {"Orange", "#f5a35c"},
		} {
			got := base.WithAccent(swatch.value)
			byName := base.WithAccent(swatch.name)
			if got.Primary != byName.Primary || got.PrimaryText != byName.PrimaryText {
				t.Errorf("saved accent %s differs from its display name", swatch.value)
			}
			if swatch.value == "default" {
				if got.Primary != base.Primary || got.Dark != base.Dark {
					t.Errorf("default accent changed mode-specific defaults: %+v", got)
				}
				continue
			}
			foreground := hexString(got.PrimaryText)
			background := hexString(got.Primary)
			if ratio := logic.ContrastRatio(background, foreground); ratio < 4.5 {
				t.Errorf("%s accent in dark=%v has contrast %.2f:1", swatch.value, base.Dark, ratio)
			}
		}
	}
}

func TestDarkDefaultAccentSwatchUsesResolvedThemeColor(t *testing.T) {
	got := accentSwatchColor(MKDark(), "default")
	want := MKResolveTheme("dark", false, "default").Primary
	if got != want {
		t.Fatalf("dark default swatch color = %#08x, want resolved primary %#08x", got, want)
	}
}

func TestAccentSwatchesRenderAndSelect(t *testing.T) {
	selected, calls, lastSelected := "#e91e63", 0, ""
	tester := ui.NewTester(func() {
		MKAccentSwatches(MKLight(), selected, func(value string) { selected = value; lastSelected = value; calls++ })
	}, 320, 80)
	for _, name := range []string{"Default", "Pink", "Blue", "Green", "Orange"} {
		if !tester.HasText(name) {
			t.Fatalf("swatch %q missing: %q", name, tester.Texts())
		}
	}
	if len(tester.AccessAll()) < 5 {
		t.Fatalf("swatch names missing: %q", tester.Texts())
	}
	if err := tester.Click("Default"); err != nil {
		t.Fatal(err)
	}
	if selected != "default" || lastSelected != "default" || calls != 1 {
		t.Fatalf("default selection = %q, last callback=%q, calls=%d", selected, lastSelected, calls)
	}
	if err := tester.Click("Blue"); err != nil {
		t.Fatal(err)
	}
	if selected != "#6c8ef5" || calls != 2 {
		t.Fatalf("selection = %q, calls=%d", selected, calls)
	}
}

func TestWidgetCustomControls(t *testing.T) {
	segmented, search, navClicks := 1, "", 0
	tester := ui.NewTester(func() {
		MKSegmented(MKLight(), []string{"System", "Light", "Dark"}, segmented, func(value int) { segmented = value })
		MKSearchField(MKLight(), "Search", "Ctrl K", &search)
		MKNavRailItem(MKLight(), "Library", true, func() { navClicks++ })
	}, 600, 240)
	if !tester.HasText("Ctrl K") {
		t.Fatal("shortcut badge missing")
	}
	if err := tester.Click("Dark"); err != nil || segmented != 2 {
		t.Fatalf("segment selection=%d err=%v", segmented, err)
	}
	if err := tester.Click("Search"); err != nil {
		t.Fatal(err)
	}
	tester.Type("mods")
	if search != "mods" {
		t.Fatalf("search value=%q", search)
	}
	if err := tester.Click("Library"); err != nil || navClicks != 1 {
		t.Fatalf("nav clicks=%d err=%v", navClicks, err)
	}
}

func TestAccentDefaultRestoresModeTokens(t *testing.T) {
	for _, base := range []MKTheme{MKLight(), MKDark()} {
		custom := base.WithAccent("#e91e63")
		got := custom.WithAccent("default")
		if got.Primary != base.Primary || got.PrimaryText != base.PrimaryText || got.Ring != base.Ring {
			t.Errorf("default reset for dark=%v: primary=%08x text=%08x ring=%08x; want %08x %08x %08x",
				base.Dark, got.Primary, got.PrimaryText, got.Ring, base.Primary, base.PrimaryText, base.Ring)
		}
	}
}

func TestAccentLegacyPalettesKeepDefaultChoice(t *testing.T) {
	palettes := AccentPalettes()
	if len(palettes) != 5 {
		t.Fatalf("legacy palette count = %d, want 5", len(palettes))
	}
	if palettes[0].Name != "Default" {
		t.Fatalf("legacy first palette = %q, want Default", palettes[0].Name)
	}
	for i, want := range []string{"Default", "Pink", "Blue", "Green", "Orange"} {
		if palettes[i].Name != want {
			t.Errorf("legacy palette %d = %q, want %q", i, palettes[i].Name, want)
		}
	}
	if len(MKAccentPalettes()) != 4 {
		t.Fatalf("MK custom palettes should omit mode-specific default, got %d choices", len(MKAccentPalettes()))
	}
}

func TestWidgetFormFieldErrorIsAccessible(t *testing.T) {
	value := ui.NewSignal("")
	tester := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(MKMyGoTheme(MKLight()))
		MKFormField(MKLight(), "Email", "", "Enter a valid email address", func() {
			ui.TextInput(value)
		})
	}, 400, 200)
	field, ok := tester.AccessByRole(ui.RoleTextField, "Email")
	if !ok || !field.Invalid || field.Description != "Enter a valid email address" {
		t.Fatalf("invalid field accessibility = %+v, found %v", field, ok)
	}
}

func TestThemeUsesResolvedMyGoControls(t *testing.T) {
	for _, theme := range []MKTheme{MKLight(), MKDark()} {
		got := MKMyGoTheme(theme)
		if got.Dark != theme.Dark {
			t.Errorf("MyGo dark mode = %v, want %v", got.Dark, theme.Dark)
		}
		if got.Background != color(theme.Background) || got.Text != color(theme.Foreground) || got.Surface != color(theme.Surface) {
			t.Errorf("MyGo theme does not match ModKeeper tokens: %+v", got)
		}
	}
}

func TestThemeResolverAppliesOppositeSystemPreference(t *testing.T) {
	for _, test := range []struct {
		mode     string
		system   bool
		wantDark bool
	}{
		{mode: "dark", wantDark: true},
		{mode: "light", system: true},
		{mode: "system", system: true, wantDark: true},
		{mode: "system", wantDark: false},
	} {
		theme := MKResolveAppearance(test.mode, test.system, "default")
		if theme.Dark != test.wantDark {
			t.Errorf("mode=%s systemDark=%v resolved dark=%v, want %v", test.mode, test.system, theme.Dark, test.wantDark)
		}
		tester := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(MKMyGoTheme(theme))
			ui.PrimaryButton("Theme probe")
		}, 240, 100)
		tester.SetDark(!test.wantDark)
		if _, ok := tester.AccessByRole(ui.RoleButton, "Theme probe"); !ok {
			t.Errorf("button missing under resolved theme: %q", tester.Texts())
		}
	}
}

func TestWidgetRendersTokensAndStates(t *testing.T) {
	theme := MKLight()
	name := ui.NewSignal("")
	actions := 0
	tester := ui.NewTester(func() {
		MKPanel(theme, func() {
			MKSectionHeader(theme, "Account", "Profile settings")
			MKPrimaryButton(theme, "Save", MKButtonOptions{})
			MKSecondaryButton(theme, "Unavailable", MKButtonOptions{Disabled: true}).OnClick(func() {
				actions++
			})
			MKPrimaryButton(theme, "Saving", MKButtonOptions{Busy: true}).OnClick(func() {
				actions++
			})
			MKIconButton(theme, "More actions", "More actions", MKButtonOptions{}, func() {
				ui.Text("⋯")
			})
			MKBadge(theme, "New")
			MKFormField(theme, "Display name", "Shown on your profile", "", func() {
				ui.TextInput(name)
			})
			MKProgress(theme, "Loading mods", -1)
		})
	}, 800, 600)
	for _, text := range []string{"Account", "Profile settings", "Save", "Unavailable", "Saving…", "New", "Display name", "Shown on your profile"} {
		if !tester.HasText(text) {
			t.Errorf("expected %q in rendered text %q", text, tester.Texts())
		}
	}
	if got, ok := tester.AccessByRole(ui.RoleButton, "Unavailable"); !ok || !got.Disabled {
		t.Errorf("disabled button accessibility = %+v, found %v", got, ok)
	}
	if got, ok := tester.AccessByRole(ui.RoleButton, "Saving"); !ok || !got.Busy || !got.Disabled {
		t.Errorf("busy button accessibility = %+v, found %v; tree=%+v", got, ok, tester.AccessAll())
	}
	for _, label := range []string{"Unavailable", "Saving…"} {
		if err := tester.Click(label); err != nil {
			t.Errorf("click %q: %v", label, err)
		}
	}
	if actions != 0 {
		t.Errorf("disabled or busy buttons invoked action %d times", actions)
	}
	if field, ok := tester.AccessByRole(ui.RoleTextField, "Display name"); !ok || field.Description != "Shown on your profile" || field.Invalid {
		t.Errorf("form field accessible state = %+v, found %v", field, ok)
	}
	if err := tester.Click("Display name"); err != nil || !tester.Focused("Display name") {
		t.Errorf("clicking the field label did not focus its input: err=%v", err)
	}
	for _, name := range []string{"More actions", "Loading mods"} {
		if _, ok := tester.AccessNamed(name); !ok {
			t.Errorf("expected accessible widget name %q", name)
		}
	}
}

func TestWidgetBusyTextButtonsShowSpinnerAndStayInactive(t *testing.T) {
	actions := 0
	tester := ui.NewTester(func() {
		theme := MKLight()
		MKPrimaryButton(theme, "Saving", MKButtonOptions{Busy: true}).OnClick(func() {
			actions++
		})
		MKSecondaryButton(theme, "Updating", MKButtonOptions{Busy: true}).OnClick(func() {
			actions++
		})
		MKPrimaryButton(theme, "Disabled", MKButtonOptions{Disabled: true}).OnClick(func() {
			actions++
		})
	}, 500, 200)
	busyButtons := 0
	for _, element := range tester.AccessAll() {
		if element.Role == ui.RoleButton && element.Description == "Action in progress" {
			busyButtons++
		}
	}
	if busyButtons != 2 {
		t.Errorf("busy text buttons with accessible progress status = %d, want 2", busyButtons)
	}
	for _, kind := range []string{"primary", "secondary"} {
		busyImage := renderBusyButton(kind, true)
		idleImage := renderBusyButton(kind, false)
		if bytes.Equal(busyImage, idleImage) {
			t.Errorf("%s busy button did not paint a spinner", kind)
		}
	}
	for _, name := range []string{"Saving…", "Updating…", "Disabled"} {
		if err := tester.Click(name); err != nil {
			t.Errorf("click %q: %v", name, err)
		}
	}
	if actions != 0 {
		t.Errorf("busy or disabled buttons invoked %d actions", actions)
	}
}

func renderBusyButton(kind string, busy bool) []byte {
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme := MKLight()
		c.SetTheme(MKMyGoTheme(theme))
		if busy {
			if kind == "primary" {
				MKPrimaryButton(theme, "Working", MKButtonOptions{Busy: true})
			} else {
				MKSecondaryButton(theme, "Working", MKButtonOptions{Busy: true})
			}
			return
		}
		var button ui.Element
		if kind == "primary" {
			button = ui.PrimaryButton("").Label("Working").Style(s.Padding(10, 16), s.Radius(theme.Radius), s.Background(color(theme.Primary)), s.TextColor(color(theme.PrimaryText))).Disabled(true)
		} else {
			button = ui.Button("").Label("Working").Style(s.Padding(10, 16), s.Radius(theme.Radius), s.Background(color(theme.Secondary)), s.TextColor(color(theme.SecondaryText)), s.BorderWidth(1), s.BorderColor(color(theme.Border))).Disabled(true)
		}
		button.Children(func() { ui.Text("Working…").Style(s.SingleLine(true)) })
	}, 280, 80)
	return append([]byte(nil), tester.Image().Pix...)
}

func TestWidgetEmptyStateRendersMessage(t *testing.T) {
	tester := ui.NewTester(func() {
		MKEmptyState(MKDark(), "Nothing here yet", "Install a mod to get started.")
	}, 500, 300)
	if !tester.HasText("Install a mod to get started.") {
		t.Fatalf("empty state message missing from %q", tester.Texts())
	}
}

func TestWidgetBuiltinControls(t *testing.T) {
	checked, switched := ui.NewSignal(false), ui.NewSignal(false)
	mixed := ui.NewSignal(ui.CheckMixed)
	selected, segment := ui.NewSignal("Two"), ui.NewSignal(0)
	query := ui.NewSignal("")
	tester := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(MKMyGoTheme(MKDark()))
		ui.Checkbox(checked, "Enable").Label("Enable")
		ui.CheckboxState(mixed, "Select all").Label("Select all")
		ui.Switch(switched, "Notifications").Label("Notifications")
		ui.Select(selected, []string{"One", "Two"}).Label("Choice")
		ui.Segmented(segment, "List", "Grid").Label("View")
		ui.SearchField(query).Label("Search mods")
		ui.Spinner().Label("Loading")
	}, 600, 400)

	if got, ok := tester.AccessByRole(ui.RoleCheckBox, "Select all"); !ok || !got.Mixed {
		t.Errorf("mixed checkbox accessibility = %+v, found %v", got, ok)
	}
	for _, name := range []string{"Enable", "Notifications", "Choice", "View", "Search mods", "Loading"} {
		if _, ok := tester.AccessNamed(name); !ok {
			t.Errorf("missing built-in control %q", name)
		}
	}
	if err := tester.Click("Enable"); err != nil || !checked.Peek() {
		t.Errorf("checkbox interaction: checked=%v err=%v", checked.Peek(), err)
	}
	if err := tester.Click("Notifications"); err != nil || !switched.Peek() {
		t.Errorf("switch interaction: switched=%v err=%v", switched.Peek(), err)
	}
	if err := tester.Click("Grid"); err != nil || segment.Peek() != 1 {
		t.Errorf("segmented interaction: selected=%d err=%v", segment.Peek(), err)
	}
	if err := tester.Click("Search mods"); err != nil {
		t.Fatal(err)
	}
	tester.Type("weather")
	if query.Peek() != "weather" {
		t.Errorf("search input value = %q", query)
	}
	if err := tester.Click("Choice"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("One"); err != nil || selected.Peek() != "One" {
		t.Errorf("select interaction: selected=%q err=%v", selected.Peek(), err)
	}
}

func TestOverlayDismissalAndFocusRestoration(t *testing.T) {
	modalOpen, popoverOpen := ui.NewSignal(false), ui.NewSignal(false)
	tester := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(MKMyGoTheme(MKLight()))
		ui.Button("Open dialog").OnClick(func() { modalOpen.Set(true) })
		ui.Dialog(modalOpen, func(ui.Element) {
			ui.Text("Dialog content")
			ui.Button("Close dialog")
		})
		anchor := ui.Button("Open popover")
		anchor.OnClick(func() {
			popoverOpen.Set(!popoverOpen.Peek())
		})
		ui.Popover(anchor, popoverOpen, func(ui.Element) { ui.Button("Popover action") })
		ui.Button("Show toast").OnClick(func() {
			c.Toast("Saved successfully")
		})
		ui.Button("Outside")
	}, 500, 300)

	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Open dialog") {
		t.Fatal("Tab did not focus dialog opener")
	}
	if err := tester.Click("Open dialog"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tester.AccessByRole(ui.RoleDialog, ""); !ok {
		t.Fatal("dialog did not open")
	}
	if !tester.Focused("Close dialog") {
		t.Fatalf("dialog did not take focus: %+v", tester.AccessAll())
	}
	tester.Key(0, ui.KeyEscape)
	if _, ok := tester.AccessByRole(ui.RoleDialog, ""); ok || !tester.Focused("Open dialog") {
		t.Fatalf("Escape did not dismiss dialog and restore focus: focused=%v tree=%+v", tester.Focused("Open dialog"), tester.AccessAll())
	}
	if err := tester.Click("Open dialog"); err != nil {
		t.Fatal(err)
	}
	tester.ClickAt(ui.Point{X: 490, Y: 290})
	if _, ok := tester.AccessByRole(ui.RoleDialog, ""); ok {
		t.Fatal("outside click did not dismiss dialog")
	}
	if err := tester.Click("Show toast"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tester.AccessByRole(ui.RoleStatus, "Saved successfully"); !ok {
		t.Errorf("toast is missing from accessibility tree: %+v", tester.AccessAll())
	}

	if err := tester.Click("Open popover"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Popover action") {
		t.Fatal("Tab did not enter popover")
	}
	tester.Key(0, ui.KeyEscape)
	if popoverOpen.Peek() || !tester.Focused("Open popover") {
		t.Fatal("Escape did not dismiss popover and restore focus")
	}
	if err := tester.Click("Open popover"); err != nil {
		t.Fatal(err)
	}
	tester.ClickAt(ui.Point{X: 490, Y: 290})
	if popoverOpen.Peek() {
		t.Fatal("outside click did not dismiss popover")
	}
}

func TestShellNavigationAndCallbacks(t *testing.T) {
	var selected MKDestination
	tester := ui.NewTester(func() {
		MKShellView(MKShellOptions{
			Theme:    MKLight(),
			Selected: MKLibrary,
			Content:  func() { ui.Text("Library screen") },
			OnNavigate: func(destination MKDestination) {
				selected = destination
			},
		})
	}, 1000, 700)
	for _, destination := range []string{"Library", "Registry", "Settings"} {
		if !tester.HasText(destination) {
			t.Errorf("shell is missing %q in %q", destination, tester.Texts())
		}
	}
	if !tester.HasText("Library screen") || !tester.HasText("Tasks") {
		t.Fatalf("shell content or task center entry is missing: %q", tester.Texts())
	}
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	if selected != MKRegistry {
		t.Fatalf("navigation callback selected %q, want %q", selected, MKRegistry)
	}
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	if selected != MKTasks {
		t.Fatal("task-center callback was not called")
	}
}
