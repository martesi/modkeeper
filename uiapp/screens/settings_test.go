//go:build !js

package screens

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/store"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type settingsSessionBackend struct {
	uiapp.Backend
	state *uiapp.SessionState
}

func (b *settingsSessionBackend) SessionState() *uiapp.SessionState { return b.state }

func TestSettingsThemeControlsVisible(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(screen.View, 900, 700)
	for _, text := range []string{"Configure application preferences", "Enable mods after installation", "Newly installed mods are enabled automatically. Sync the library to deploy them.", "Warn before installing incompatible Forge versions", "Show a warning when a version does not support this library’s SPT version.", "System", "Light", "Dark", "App Theme", "Accent Color", "Custom branding color", "Interface Language", "App display language"} {
		if !tester.HasText(text) {
			t.Errorf("missing %q from %q", text, tester.Texts())
		}
	}
	if tester.HasText("Forge endpoint") {
		t.Fatal("Settings exposes a Forge endpoint switch")
	}
	rowLabels := []string{"Enable mods after installation", "Warn before installing incompatible Forge versions", "App Theme", "Accent Color", "Interface Language"}
	var previousY float32 = -1
	for _, label := range rowLabels {
		bounds, ok := tester.Find(label)
		if !ok {
			t.Fatalf("missing settings row %q", label)
		}
		if bounds.Y <= previousY {
			t.Fatalf("settings rows are not vertically ordered: %q at y=%v after y=%v", label, bounds.Y, previousY)
		}
		previousY = bounds.Y
	}
	subtitle, ok := tester.Find("Configure application preferences")
	if !ok {
		t.Fatal("settings subtitle is missing")
	}
	firstRow, _ := tester.Find(rowLabels[0])
	if subtitle.Y >= firstRow.Y {
		t.Fatalf("subtitle must appear above the panel rows: subtitle=%+v first row=%+v", subtitle, firstRow)
	}
	for _, label := range rowLabels[:2] {
		switchControl, ok := tester.AccessByRole(ui.RoleSwitch, label)
		if !ok {
			t.Fatalf("missing switch for %q", label)
		}
		if bounds := switchControl.Bounds; bounds.W != 36 || bounds.H != 20 || !switchControl.Focusable {
			t.Errorf("switch for %q must be a focusable unlabeled track: %+v", label, switchControl)
		}
		textBounds, _ := tester.Find(label)
		if switchControl.Bounds.X <= textBounds.X {
			t.Errorf("switch for %q is not right-aligned: switch=%+v label=%+v", label, switchControl.Bounds, textBounds)
		}
	}
}

func TestSettingsNarrowRowsWrapControlsInsidePanel(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, _ func()) uiapp.RootScreens {
		settings, err := NewSettings(b)
		if err != nil {
			t.Fatalf("create settings screen: %v", err)
		}
		return uiapp.RootScreens{Settings: func(theme uiapp.Theme) { settings.ViewWithTheme(theme) }}
	})
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 560, 600)
	deadline := time.Now().Add(2 * time.Second)
	for tester.HasText("Connecting…") {
		if time.Now().After(deadline) {
			t.Fatal("root shell did not finish connecting before deadline")
		}
		tester.Frame()
		tester.Advance(time.Millisecond)
	}
	tester.Frame()
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for !tester.HasText("Settings panel") {
		if time.Now().After(deadline) {
			t.Fatal("settings panel did not appear")
		}
		tester.Frame()
		tester.Advance(time.Millisecond)
	}
	tester.Frame()
	panel, ok := tester.Find("Settings panel")
	if !ok {
		t.Fatal("settings panel is missing in the narrow shell")
	}
	theme, ok := tester.Find("App Theme")
	if !ok {
		t.Fatal("App Theme label is missing")
	}
	system, ok := tester.AccessByRole(ui.RoleRadio, "System")
	if !ok {
		t.Fatal("System theme option is not accessible")
	}
	accent, ok := tester.Find("Accent Color")
	if !ok {
		t.Fatal("Accent Color label is missing")
	}
	inside := func(name string, box ui.Rect) {
		if box.X < panel.X || box.X+box.W > panel.X+panel.W || box.Y < panel.Y || box.Y+box.H > 600 {
			t.Errorf("%s is clipped out of the narrow panel: %+v panel=%+v", name, box, panel)
		}
	}
	inside("System", system.Bounds)
	inside("App Theme", theme)
	inside("Accent Color", accent)
	if accent.Y <= theme.Y {
		t.Fatalf("narrow settings rows must stay ordered: theme=%+v system=%+v accent=%+v", theme, system.Bounds, accent)
	}
}

func TestSettingsDrawsDividersBetweenRowsOnly(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	theme := uiapp.Light()
	tester := ui.NewTester(func() { screen.ViewWithTheme(theme) }, 1200, 800)
	panel, ok := tester.Find("Settings panel")
	if !ok {
		t.Fatal("settings panel is missing")
	}
	frame := tester.Image()
	border := asColor(uiapp.MKResolveTheme(string(screen.settings.Theme), theme.Dark, screen.settings.AccentColor).Border)
	dividers := 0
	for y := int(panel.Y) + 3; y < int(panel.Y+panel.H)-3; y++ {
		x, end := int(panel.X)+4, int(panel.X+panel.W)-5
		left, right := frame.RGBAAt(x, y), frame.RGBAAt(end, y)
		beforeLeft, beforeRight := frame.RGBAAt(x, y-1), frame.RGBAAt(end, y-1)
		if left != beforeLeft && right != beforeRight &&
			taskPixelMatchesOverlay(left, beforeLeft, border) && taskPixelMatchesOverlay(right, beforeRight, border) {
			dividers++
		}
	}
	if dividers != 5 {
		t.Fatalf("settings panel has %d interior dividers; want 5 between the 6 rows", dividers)
	}
}

func TestSettingsControlsStayInsideRootShell(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, _ func()) uiapp.RootScreens {
		settings, err := NewSettings(b)
		if err != nil {
			t.Fatalf("create settings screen: %v", err)
		}
		return uiapp.RootScreens{Settings: func(theme uiapp.Theme) { settings.ViewWithTheme(theme) }}
	})
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 1440, 900)
	initDeadline := time.Now().Add(2 * time.Second)
	for tester.HasText("Connecting…") {
		if time.Now().After(initDeadline) {
			t.Fatal("root shell did not finish connecting before deadline")
		}
		tester.Frame()
		tester.Advance(time.Millisecond)
	}
	tester.Frame()
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !tester.HasText("Settings panel") && time.Now().Before(deadline) {
		tester.Frame()
		tester.Advance(time.Millisecond)
	}
	panel, ok := tester.Find("Settings panel")
	if !ok {
		t.Fatal("Settings panel is missing")
	}
	if _, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint"); ok {
		t.Fatal("Settings exposes a Forge endpoint switch")
	}
	switchNode, ok := tester.AccessByRole(ui.RoleSwitch, "Enable mods after installation")
	if !ok || switchNode.Bounds.X+switchNode.Bounds.W > panel.X+panel.W {
		t.Fatalf("settings switch is outside the panel: %+v panel=%+v", switchNode, panel)
	}
}

type settingsLocaleFixture struct {
	chosen     string
	selections []string
}

func (*settingsLocaleFixture) IsReady() bool          { return true }
func (*settingsLocaleFixture) Languages() []string    { return []string{"en", "en-XA"} }
func (f *settingsLocaleFixture) ChosenLocale() string { return f.chosen }
func (f *settingsLocaleFixture) SetLocale(tag string) {
	f.chosen = tag
	f.selections = append(f.selections, tag)
}

func TestSettingsLanguageLabelStoresCanonicalCode(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	application := &settingsLocaleFixture{}
	screen.localeApp = application
	tester := ui.NewTester(screen.View, 1200, 700)
	label := "Interface Language"
	current, ok := tester.AccessByRole(ui.RolePopUpButton, label)
	if !ok || current.Value != "System" {
		t.Fatalf("system selection missing: %+v", current)
	}
	tester.ClickAt(ui.Point{X: current.Bounds.X + current.Bounds.W/2, Y: current.Bounds.Y + current.Bounds.H/2})
	if option, found := tester.AccessByRole(ui.RoleListItem, "English"); !found || !option.Selectable || option.Selected {
		t.Fatalf("configured English catalog not offered as an unselected choice: %+v", option)
	}
	if option, found := tester.AccessByRole(ui.RoleListItem, "System"); !found || !option.Selected {
		t.Fatalf("System is not the selected choice: %+v", option)
	}
	if _, found := tester.AccessByRole(ui.RoleListItem, "en-XA"); found {
		t.Fatal("pseudo-locale is not a shipping choice")
	}
	if _, found := tester.AccessByRole(ui.RoleListItem, "French"); found {
		t.Fatal("language without a catalog is not a choice")
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	current, ok = tester.AccessByRole(ui.RolePopUpButton, label)
	if !ok || current.Value != "English" || application.chosen != "en" {
		t.Fatalf("English did not dispatch the catalog tag: %+v, %v", current, application.selections)
	}
	tester.ClickAt(ui.Point{X: current.Bounds.X + current.Bounds.W/2, Y: current.Bounds.Y + current.Bounds.H/2})
	if option, found := tester.AccessByRole(ui.RoleListItem, "English"); !found || !option.Selected {
		t.Fatalf("English selection is not exposed on reopen: %+v", option)
	}
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyEnter)
	current, ok = tester.AccessByRole(ui.RolePopUpButton, label)
	if !ok || current.Value != "System" {
		t.Fatalf("System selection did not return: %+v", current)
	}
	if len(application.selections) != 2 || application.selections[0] != "en" || application.selections[1] != "" {
		t.Fatalf("language selector did not dispatch English then System: %v", application.selections)
	}
}

type blockingSettingsBackend struct {
	uiapp.Backend
	mu      sync.Mutex
	block   bool
	entered chan struct{}
	release chan struct{}
}

func (b *blockingSettingsBackend) GetSettings() (config.AppSettings, error) {
	b.mu.Lock()
	block := b.block
	b.mu.Unlock()
	if block {
		select {
		case b.entered <- struct{}{}:
		default:
		}
		<-b.release
	}
	return b.Backend.GetSettings()
}

func TestSettingsUnrelatedSaveRetainsEndpointDraft(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	screen.mu.Lock()
	screen.endpoint = "https://draft.example"
	screen.mu.Unlock()
	screen.saveAsync(func(settings *config.AppSettings) { settings.WarnIncompatibleForgeInstall = false })
	screen.mu.Lock()
	defer screen.mu.Unlock()
	if screen.endpoint != "https://draft.example" || screen.endpoint == screen.settings.ForgeEndpoint {
		t.Fatalf("unrelated successful save cleared endpoint draft: visible=%q saved=%q", screen.endpoint, screen.settings.ForgeEndpoint)
	}
}

func TestSettingsAccentValuesRoundTrip(t *testing.T) {
	f := testkit.NewFixture(t)
	for _, swatch := range logic.AccentSwatches {
		if swatch.Value == "default" {
			continue
		}
		screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
		if err != nil {
			t.Fatal(err)
		}
		tester := ui.NewTester(screen.View, 900, 700)
		if err := tester.Click(swatch.Name); err != nil {
			t.Fatalf("select %s: %v", swatch.Name, err)
		}
		var settings config.AppSettings
		for range 1000 {
			settings, err = f.App.GetSettings()
			if err == nil && settings.AccentColor == swatch.Value {
				break
			}
			time.Sleep(time.Millisecond)
		}
		restarted := backend.NewAppAt(f.ConfigPath)
		if restarted.InitErr != nil {
			t.Fatal(restarted.InitErr)
		}
		settings, err = restarted.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		if settings.AccentColor != swatch.Value {
			t.Errorf("%s persisted %q, want canonical value %q", swatch.Name, settings.AccentColor, swatch.Value)
		}
	}
}

func TestSettingsSwatchesRenderDistinctColors(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(screen.View, 1200, 700)
	image := tester.Image()
	colors := map[[3]uint8]string{}
	availableSwatches := 0
	for _, swatch := range logic.AccentSwatches {
		if swatch.Value != "default" {
			availableSwatches++
		}
	}
	if availableSwatches == 0 {
		t.Fatal("no accent swatches are available")
	}
	for _, swatch := range logic.AccentSwatches {
		if swatch.Value == "default" {
			continue
		}
		bounds, ok := tester.Find(swatch.Name)
		if !ok {
			t.Fatalf("missing accessible %s swatch", swatch.Name)
		}
		pixel := image.RGBAAt(int(bounds.X+bounds.W/2), int(bounds.Y+bounds.H/2))
		key := [3]uint8{pixel.R, pixel.G, pixel.B}
		if previous, exists := colors[key]; exists {
			t.Errorf("%s and %s have same rendered pixel color %v", previous, swatch.Name, key)
		}
		colors[key] = swatch.Name
	}
}

func TestSettingsSegmentedThemeSelection(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(screen.View, 1200, 700)
	selected, ok := tester.AccessByRole(ui.RoleRadio, "System")
	if !ok || !selected.Checked {
		t.Fatalf("System segment should be initially selected: %+v, found=%v", selected, ok)
	}
	if bounds, found := tester.Find("System"); !found || bounds.W == 0 || bounds.H == 0 {
		t.Fatalf("selected System segment has no visible bounds: %+v, found=%v", bounds, found)
	}
	if err := tester.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		settings, err := f.App.GetSettings()
		if err == nil && settings.Theme == config.ThemeDark {
			break
		}
		time.Sleep(time.Millisecond)
	}
	settings, err := f.App.GetSettings()
	if err != nil || settings.Theme != config.ThemeDark {
		t.Fatalf("selecting Dark did not persist theme: settings=%+v err=%v", settings, err)
	}
	screen, err = NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	tester = ui.NewTester(screen.View, 1200, 700)
	selected, ok = tester.AccessByRole(ui.RoleRadio, "Dark")
	if !ok || !selected.Checked {
		t.Fatalf("Dark segment should be selected for the persisted theme: %+v, found=%v", selected, ok)
	}
}

func TestSettingsNarrowRowsStackAndControlsFit(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	const width, height = 560, 600
	tester := ui.NewTester(screen.View, float32(width), float32(height))
	label, found := tester.Find("Enable mods after installation")
	control, hasControl := tester.AccessByRole(ui.RoleSwitch, "Enable mods after installation")
	if !found || !hasControl || control.Bounds.Y < label.Y+label.H {
		t.Fatalf("narrow rows must stack controls below labels: label=%+v control=%+v", label, control.Bounds)
	}
}

func TestSettingsNarrowRowsGroupLabelAndControl(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(screen.View, 560, 600)
	panel, ok := tester.Find("Settings panel")
	if !ok {
		t.Fatal("settings panel is missing")
	}
	theme, ok := tester.Find("App Theme")
	if !ok {
		t.Fatal("App Theme label is missing")
	}
	system, ok := tester.AccessByRole(ui.RoleRadio, "System")
	if !ok {
		t.Fatal("System theme option is not accessible")
	}
	accent, ok := tester.Find("Accent Color")
	if !ok {
		t.Fatal("Accent Color label is missing")
	}
	if system.Bounds.X < panel.X || system.Bounds.X+system.Bounds.W > panel.X+panel.W ||
		accent.Y <= theme.Y {
		t.Fatalf("narrow settings groups must stay ordered and inside the panel: theme=%+v system=%+v accent=%+v", theme, system.Bounds, accent)
	}
}

type heldSettingsCompletionBackend struct {
	*settingsCompletionBackend
	release chan struct{}
}

func (b *heldSettingsCompletionBackend) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	<-b.release
	return b.settingsCompletionBackend.SaveSettings(settings)
}

func (b *heldSettingsCompletionBackend) SaveAppearance(patch config.AppearancePatch) (config.AppSettings, error) {
	settings, err := b.GetSettings()
	if err != nil {
		return settings, err
	}
	patch.Apply(&settings)
	return b.SaveSettings(settings)
}

func TestSettingsSwitchSaveKeepsOpenLanguagePicker(t *testing.T) {
	for _, tc := range []struct {
		name       string
		appearance bool
		err        error
	}{
		{name: "success"},
		{name: "appearance", appearance: true},
		{name: "failure", err: errors.New("fixture save rejected")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			defer unblock()
			b := &heldSettingsCompletionBackend{
				settingsCompletionBackend: &settingsCompletionBackend{settings: config.DefaultSettings(), saveErr: tc.err},
				release:                   release,
			}
			screen, err := NewSettings(b)
			if err != nil {
				t.Fatal(err)
			}
			locale := &settingsLocaleFixture{}
			screen.localeApp = locale
			done := make(chan error, 1)
			screen.SetAsyncCompletionHookForTesting(func(err error) { done <- err })
			tester := ui.NewTester(screen.View, 1200, 700)
			click := func(role ui.AccessRole, label string) {
				t.Helper()
				node, ok := tester.AccessByRole(role, label)
				if !ok || node.Offscreen {
					t.Fatalf("missing visible control %q: %+v", label, node)
				}
				tester.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
			}
			if tc.appearance {
				click(ui.RoleRadio, "Dark")
				tester.Frame()
			} else {
				click(ui.RoleSwitch, "Warn before installing incompatible Forge versions")
			}
			click(ui.RolePopUpButton, "Interface Language")
			requireMenu := func() {
				t.Helper()
				if option, ok := tester.AccessByRole(ui.RoleListItem, "English"); !ok || option.Offscreen {
					t.Fatal("language picker did not stay open")
				}
			}
			requireMenu()
			unblock()
			select {
			case got := <-done:
				if !errors.Is(got, tc.err) {
					t.Fatalf("save error = %v, want %v", got, tc.err)
				}
			case <-time.After(time.Second):
				t.Fatal("settings save did not settle")
			}
			tester.Frame()
			requireMenu()
			tester.Key(0, ui.KeyEnd)
			tester.Key(0, ui.KeyEnter)
			if locale.chosen != "en" {
				t.Fatal("open menu lost working keyboard navigation")
			}
		})
	}
}

func TestSettingsIgnoredFilesSaveAndReopen(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	screen, err := NewSettings(backend)
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{1200, 600} {
		tester := ui.NewTester(screen.View, float32(width), 900)
		input, ok := tester.AccessByRole(ui.RoleTextField, "Ignored files")
		label, labelOK := tester.Find("Ignored files")
		helper, helperOK := tester.Find("One package-root filename or re:pattern per line. Kept in the library, excluded from Sync.")
		panel, panelOK := tester.Find("Settings panel")
		if !ok || !labelOK || !helperOK || !panelOK || input.Bounds.Y < helper.Y+helper.H || input.Bounds.X != label.X ||
			input.Bounds.W < panel.W-40 || tester.HasText("Save") {
			t.Fatalf("width %d: textarea=%+v label=%+v helper=%+v panel=%+v", width, input.Bounds, label, helper, panel)
		}
	}

	tester := ui.NewTester(screen.View, 1200, 900)
	input, ok := tester.AccessByRole(ui.RoleTextField, "Ignored files")
	if !ok || input.Value != config.DefaultIgnoredFiles {
		t.Fatalf("ignored files: %+v", input)
	}
	tester.ClickAt(input.Bounds.Center())
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("custom.txt")
	tester.Key(0, ui.KeyEnter)
	tester.Type("README.md")
	const want = "custom.txt\nREADME.md"
	field, _ := tester.AccessByRole(ui.RoleTextField, "Ignored files")
	if field.Value != want || !tester.Focused("Ignored files") {
		t.Fatalf("editing multiline field: %+v", field)
	}
	if saved, err := backend.GetSettings(); err != nil || saved.IgnoredFiles != config.DefaultIgnoredFiles {
		t.Fatalf("saved while focused: %+v, %v", saved, err)
	}
	warning, _ := tester.AccessByRole(ui.RoleSwitch, "Warn before installing incompatible Forge versions")
	tester.ClickAt(warning.Bounds.Center())
	deadline := time.Now().Add(3 * time.Second)
	for {
		settings, err := backend.GetSettings()
		if err == nil && settings.IgnoredFiles == want && !settings.WarnIncompatibleForgeInstall {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("focus loss / adjacent click: settings=%+v err=%v", settings, err)
		}
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	reopened, err := NewSettings(backend)
	if err != nil {
		t.Fatal(err)
	}
	other := ui.NewTester(reopened.View, 1200, 900)
	input, ok = other.AccessByRole(ui.RoleTextField, "Ignored files")
	if !ok || input.Value != want {
		t.Fatalf("reopened ignored files: %+v", input)
	}
	other.ClickAt(input.Bounds.Center())
	other.Key(ui.Cmd, ui.KeyA)
	other.Key(0, ui.KeyBackspace)
	other.SetFocused(false)
	deadline = time.Now().Add(3 * time.Second)
	for {
		settings, err := backend.GetSettings()
		if err == nil && settings.IgnoredFiles == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("window focus loss did not persist empty list: %+v, %v", settings, err)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSettingsIgnoredFilesPendingBlurKeepsNewestDraft(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	b := &blockingSettingsBackend{
		Backend: &settingsCompletionBackend{settings: config.DefaultSettings()},
		entered: make(chan struct{}, 1),
		release: release,
	}
	screen, err := NewSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	b.block = true
	b.mu.Unlock()
	done := make(chan error, 2)
	screen.SetAsyncCompletionHookForTesting(func(err error) { done <- err })
	tester := ui.NewTester(screen.View, 1200, 900)
	edit := func(value string) {
		t.Helper()
		field, ok := tester.AccessByRole(ui.RoleTextField, "Ignored files")
		if !ok {
			t.Fatal("missing ignored files")
		}
		tester.ClickAt(field.Bounds.Center())
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(value)
	}
	blur := func() {
		t.Helper()
		tester.SetFocused(false)
		tester.SetFocused(true)
	}
	await := func(want string) {
		t.Helper()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("save did not complete")
		}
		tester.Frame()
		settings, _ := b.GetSettings()
		if settings.IgnoredFiles != want {
			t.Fatalf("saved %q, want %q", settings.IgnoredFiles, want)
		}
	}

	edit("first.txt")
	blur()
	select {
	case <-b.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("first save did not start")
	}
	edit("second.txt")
	blur()
	edit("still-editing.txt")
	unblock()
	await("second.txt")
	field, ok := tester.AccessByRole(ui.RoleTextField, "Ignored files")
	if !ok || field.Value != "still-editing.txt" || !tester.Focused("Ignored files") {
		t.Fatalf("pending save displaced focused edit: %+v", field)
	}
	blur()
	await("still-editing.txt")
}

func TestSettingsIgnoredFilesFailedSaveRetainsDraftAndRetry(t *testing.T) {
	rejected := errors.New("fixture write rejected")
	b := &settingsCompletionBackend{settings: config.DefaultSettings(), saveErr: rejected}
	screen, err := NewSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	screen.SetAsyncCompletionHookForTesting(func(err error) { done <- err })
	tester := ui.NewTester(screen.View, 1200, 900)
	field, _ := tester.AccessByRole(ui.RoleTextField, "Ignored files")
	tester.ClickAt(field.Bounds.Center())
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("retry.txt")
	tester.SetFocused(false)
	tester.SetFocused(true)
	select {
	case err := <-done:
		if !errors.Is(err, rejected) {
			t.Fatalf("save failure: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("save did not fail")
	}
	tester.Frame()
	field, _ = tester.AccessByRole(ui.RoleTextField, "Ignored files")
	settings, _ := b.GetSettings()
	if field.Value != "retry.txt" || settings.IgnoredFiles != config.DefaultIgnoredFiles || !tester.HasText("Could not save settings: fixture write rejected") {
		t.Fatalf("failed save lost draft or error: field=%+v settings=%+v", field, settings)
	}
	b.saveErr = nil
	if err := tester.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("retry did not complete")
	}
	tester.Frame()
	settings, _ = b.GetSettings()
	if settings.IgnoredFiles != "retry.txt" || tester.HasText("Retry") {
		t.Fatalf("retry did not persist: %+v", settings)
	}
}

func TestSettingsIgnoredFilesSaveOnLeavingPage(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, _ func()) uiapp.RootScreens {
		screen, err := NewSettings(b)
		if err != nil {
			t.Fatal(err)
		}
		return uiapp.RootScreens{
			Settings:           screen.ViewWithTheme,
			SetSettingsChanged: func(changed func(config.AppSettings)) { screen.OnSettingsChanged = changed },
		}
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(nil) })
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 1200, 900)
	deadline := time.Now().Add(3 * time.Second)
	for tester.HasText("Connecting…") {
		if time.Now().After(deadline) {
			t.Fatal("root did not connect")
		}
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	field, ok := tester.AccessByRole(ui.RoleTextField, "Ignored files")
	if !ok {
		t.Fatal("missing ignored files")
	}
	tester.ClickAt(field.Bounds.Center())
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("on-navigation.txt")
	if err := tester.Click("Library"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		saved, err := backend.GetSettings()
		if err == nil && saved.IgnoredFiles == "on-navigation.txt" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("navigating away lost draft: %+v, %v", saved, err)
		}
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	field, ok = tester.AccessByRole(ui.RoleTextField, "Ignored files")
	if !ok || field.Value != "on-navigation.txt" {
		t.Fatalf("returned field: %+v", field)
	}
}

func TestSettingsIgnoredFilesRegexInvalidBlurPersistsAndShowsError(t *testing.T) {
	f := testkit.NewFixture(t)
	b := uiapp.NewDesktopBackend(f.App, nil)
	screen, err := NewSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	screen.SetAsyncCompletionHookForTesting(func(err error) { done <- err })
	tester := ui.NewTester(screen.View, 1200, 900)
	edit := func(value string) {
		field, ok := tester.AccessByRole(ui.RoleTextField, "Ignored files")
		if !ok {
			t.Fatal("missing ignored files field")
		}
		tester.ClickAt(field.Bounds.Center())
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(value)
		tester.SetFocused(false)
		tester.SetFocused(true)
	}
	await := func() error {
		select {
		case err := <-done:
			tester.Frame()
			return err
		case <-time.After(3 * time.Second):
			t.Fatal("focus-loss save did not complete")
			return nil
		}
	}
	const invalid = "LICENSE\nre:[\nre:^doc[0-9]{1,3}\\.txt$"
	edit(invalid)
	if err := await(); err != nil {
		t.Fatalf("invalid rule text must be persisted: %v", err)
	}
	saved, err := b.GetSettings()
	field, _ := tester.AccessByRole(ui.RoleTextField, "Ignored files")
	errorText := locales.SettingsIgnoredFilesInvalid(config.ValidateIgnoredFiles(invalid).Error())
	bounds, visible := tester.Find(errorText)
	if err != nil || saved.IgnoredFiles != invalid || field.Value != invalid || !visible ||
		bounds.Y < field.Bounds.Y+field.Bounds.H || tester.HasText("Retry") {
		t.Fatalf("persisted error below field: saved=%+v field=%+v error=%+v visible=%v err=%v", saved, field, bounds, visible, err)
	}
	persisted, err := store.LoadFrom(f.ConfigPath)
	if err != nil || persisted.Settings.IgnoredFiles != invalid {
		t.Fatalf("invalid rule text not persisted to disk: %+v, %v", persisted, err)
	}
	reopened, err := NewSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	other := ui.NewTester(reopened.View, 1200, 900)
	input, ok := other.AccessByRole(ui.RoleTextField, "Ignored files")
	if !ok || input.Value != invalid || !other.HasText(errorText) {
		t.Fatal("invalid text or message lost on reopen")
	}
	edit("re:^[a-z]+\\.txt$")
	if err := await(); err != nil {
		t.Fatal(err)
	}
	saved, err = b.GetSettings()
	if err != nil || saved.IgnoredFiles != "re:^[a-z]+\\.txt$" || tester.HasText(errorText) || tester.HasText("Retry") {
		t.Fatalf("fixed regexp did not save: %+v, %v", saved, err)
	}
}

type delayedIgnoredSettingsBackend struct {
	uiapp.Backend
	entered       chan struct{}
	release       chan struct{}
	syncSeen      chan string
	saveErr       error
	commitOnError bool
}

func (b *delayedIgnoredSettingsBackend) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	close(b.entered)
	<-b.release
	if b.saveErr != nil && !b.commitOnError {
		return config.AppSettings{}, b.saveErr
	}
	saved, err := b.Backend.SaveSettings(settings)
	return saved, errors.Join(err, b.saveErr)
}

func (b *delayedIgnoredSettingsBackend) SyncMods(input models.SyncModsInput) (*models.OperationAccepted, error) {
	settings, err := b.Backend.GetSettings()
	if err != nil {
		return nil, err
	}
	result, err := b.Backend.SyncMods(input)
	b.syncSeen <- settings.IgnoredFiles
	return result, err
}

func TestSettingsIgnoredFilesImmediateSyncWaitsForBlurSave(t *testing.T) {
	for _, mode := range []string{"success", "rejected", "committed-error"} {
		t.Run(mode, func(t *testing.T) { testImmediateSyncAfterBlur(t, mode) })
	}
}
func testImmediateSyncAfterBlur(t *testing.T, mode string) {
	f := testkit.NewFixture(t)
	f.InstallArchives(f.WriteArchive("example", "entry.dll"))
	b := &delayedIgnoredSettingsBackend{
		Backend: uiapp.NewDesktopBackend(f.App, nil),
		entered: make(chan struct{}), release: make(chan struct{}), syncSeen: make(chan string, 1),
	}
	if mode != "success" {
		b.saveErr = errors.New("fixture write error")
	}
	b.commitOnError = mode == "committed-error"
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(b.release) }) }
	defer unblock()
	uiapp.RegisterRootScreens(func(backend uiapp.Backend, _ *uiapp.EventBus, manage func()) uiapp.RootScreens {
		screen, err := NewSettings(backend)
		if err != nil {
			t.Fatal(err)
		}
		library := NewLibraryState()
		return uiapp.RootScreens{
			Library:                 func(theme uiapp.Theme) { LibraryViewWithActions(backend, theme, library, manage, nil, nil) },
			Settings:                screen.ViewWithTheme,
			WaitForIgnoredFilesSave: screen.WaitForIgnoredFilesSave,
			SetSettingsChanged:      func(changed func(config.AppSettings)) { screen.OnSettingsChanged = changed },
			SyncSessionState:        func(*uiapp.SessionState) { library.Refresh() },
		}
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(nil) })
	tester := ui.NewTester(uiapp.NewRootView(b, nil), 1200, 900)
	deadline := time.Now().Add(3 * time.Second)
	for tester.HasText("Connecting…") {
		if time.Now().After(deadline) {
			t.Fatal("root did not connect")
		}
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	field, ok := tester.AccessByRole(ui.RoleTextField, "Ignored files")
	if !ok {
		t.Fatal("missing ignored files")
	}
	tester.ClickAt(field.Bounds.Center())
	tester.Key(ui.Cmd, ui.KeyA)
	const want = "re:^NOTICE(\\..*)?$"
	tester.Type(want)
	if err := tester.Click("Library"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("blur save did not start")
	}
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	select {
	case old := <-b.syncSeen:
		t.Fatalf("Sync ran before the blur save: %q", old)
	case <-time.After(100 * time.Millisecond):
	}
	unblock()
	if mode == "rejected" {
		deadline := time.Now().Add(3 * time.Second)
		for !tester.HasText("The library operation failed: Ignored files were not saved. Retry in Settings.") && time.Now().Before(deadline) {
			select {
			case got := <-b.syncSeen:
				t.Fatalf("Sync ran after rejected save with %q", got)
			default:
			}
			tester.Frame()
			time.Sleep(time.Millisecond)
		}
		if !tester.HasText("The library operation failed: Ignored files were not saved. Retry in Settings.") {
			t.Fatalf("Missing save failure: %v", tester.Texts())
		}
		return
	}
	select {
	case got := <-b.syncSeen:
		if got != want {
			t.Fatalf("Sync received %q, want %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Sync did not start after blur save")
	}
	f.App.Library.Wait()
}
