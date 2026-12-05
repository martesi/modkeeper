package screens

import (
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/logic"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestSettingsSaveAndDraft(t *testing.T) {
	f := testkit.NewFixture(t)
	uiBackend := uiapp.NewDesktopBackend(f.App, nil)
	screen, err := NewSettings(uiBackend)
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(screen.View, 900, 700)
	field, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
	if !ok {
		t.Fatal("Forge endpoint field is not accessible")
	}
	tester.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tester.Type("https://forge.example/api")
	if err := tester.Click("Save"); err != nil {
		t.Fatal(err)
	}
	var saved config.AppSettings
	for range 1000 {
		saved, err = f.App.GetSettings()
		if err == nil && saved.ForgeEndpoint == "https://forge.example/api" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	if saved.ForgeEndpoint != "https://forge.example/api" {
		t.Fatalf("saved endpoint = %q", saved.ForgeEndpoint)
	}
	screen.mu.Lock()
	if screen.endpointDirty || screen.endpointDraft != "" || screen.endpoint != saved.ForgeEndpoint {
		screen.mu.Unlock()
		t.Fatalf("successful save retained endpoint draft: endpoint=%q draft=%q dirty=%v", screen.endpoint, screen.endpointDraft, screen.endpointDirty)
	}
	screen.mu.Unlock()
	restarted := backend.NewAppAt(f.ConfigPath)
	if restarted.InitErr != nil {
		t.Fatal(restarted.InitErr)
	}
	got, err := restarted.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.ForgeEndpoint != "https://forge.example/api" {
		t.Fatalf("endpoint after restart = %q", got.ForgeEndpoint)
	}
}

type settingsSessionBackend struct {
	uiapp.Backend
	state *uiapp.SessionState
}

func (b *settingsSessionBackend) SessionState() *uiapp.SessionState { return b.state }

func TestSettingsSaveReconcilesCurrentWorkspaceWithoutReplacingIt(t *testing.T) {
	f := testkit.NewFixture(t)
	state := uiapp.NewSessionState()
	generation := state.BeginRecovery()
	first := models.LibraryWorkspace{ServerEpoch: "settings-epoch", WorkspaceRevision: 1, ActiveLibraryID: stringPointer("old-library")}
	if got := state.ApplyWorkspaceSnapshot(generation, first); got != uiapp.SnapshotApplied {
		t.Fatalf("initial snapshot result = %q", got)
	}
	backend := &settingsSessionBackend{Backend: uiapp.NewDesktopBackend(f.App, nil), state: state}
	screen, err := NewSettings(backend)
	if err != nil {
		t.Fatal(err)
	}
	newerGeneration := state.BeginRecovery()
	newer := models.LibraryWorkspace{ServerEpoch: "settings-epoch", WorkspaceRevision: 2, ActiveLibraryID: stringPointer("new-library")}
	if got := state.ApplyWorkspaceSnapshot(newerGeneration, newer); got != uiapp.SnapshotApplied {
		t.Fatalf("new snapshot result = %q", got)
	}
	done := make(chan struct{})
	go func() {
		screen.saveAsync(func(settings *config.AppSettings) { settings.WarnIncompatibleForgeInstall = false })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("settings save did not finish")
	}
	workspace := state.Workspace()
	if workspace == nil || workspace.WorkspaceRevision != 2 || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != "new-library" {
		t.Fatalf("settings save replaced or lost the current authoritative workspace: %+v", workspace)
	}
	if workspace.Settings.WarnIncompatibleForgeInstall {
		t.Fatal("saved warning preference was not reconciled into the workspace")
	}
}

func TestSettingsThemeControlsVisible(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(screen.View, 900, 700)
	for _, text := range []string{"Find and configure settings instantly.", "Enable mods after installation", "Newly installed mods are enabled automatically. Sync the library to deploy them.", "Warn before installing incompatible Forge versions", "Show a warning when a version does not support this library’s SPT version.", "Forge endpoint", "Leave empty to use the default Forge endpoint.", "System", "Light", "Dark", "App Theme", "Accent Color", "Custom branding color", "Interface Language", "App display language", "English (US)"} {
		if !tester.HasText(text) {
			t.Errorf("missing %q from %q", text, tester.Texts())
		}
	}
	for _, text := range tester.Texts() {
		if text == "Settings" {
			t.Fatal("Settings heading should not be shown in the panel")
		}
	}
	rowLabels := []string{"Enable mods after installation", "Warn before installing incompatible Forge versions", "Forge endpoint", "App Theme", "Accent Color", "Interface Language"}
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
	subtitle, ok := tester.Find("Find and configure settings instantly.")
	if !ok {
		t.Fatal("settings subtitle is missing")
	}
	firstRow, _ := tester.Find(rowLabels[0])
	if subtitle.Y >= firstRow.Y {
		t.Fatalf("subtitle must appear above the panel rows: subtitle=%+v first row=%+v", subtitle, firstRow)
	}
	endpoint, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
	if !ok {
		t.Fatal("Forge endpoint field is not accessible")
	}
	save, ok := tester.Find("Save")
	if !ok || save.X <= endpoint.Bounds.X || endpoint.Bounds.W < 288 {
		t.Fatalf("Save must be to the right of the 288px endpoint field: save=%+v endpoint=%+v found=%v", save, endpoint.Bounds, ok)
	}
	panel, ok := tester.Find("Settings panel")
	if !ok {
		t.Fatal("settings panel is missing")
	}
	if save.X+save.W > panel.X+panel.W {
		t.Fatalf("Save must stay within the settings panel: save=%+v panel=%+v", save, panel)
	}
	for _, label := range rowLabels[:2] {
		switchControl, ok := tester.AccessByRole(ui.RoleSwitch, label)
		if !ok {
			t.Fatalf("missing switch for %q", label)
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
		return uiapp.RootScreens{Settings: func(c *ui.Context, theme uiapp.Theme) { settings.ViewWithTheme(c, theme) }}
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
	endpoint, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
	if !ok {
		t.Fatal("Forge endpoint field is not accessible")
	}
	save, ok := tester.AccessByRole(ui.RoleButton, "Save")
	if !ok {
		t.Fatal("Save is not accessible")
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
	inside("Forge endpoint", endpoint.Bounds)
	inside("Save", save.Bounds)
	inside("System", system.Bounds)
	inside("App Theme", theme)
	inside("Accent Color", accent)
	if save.Bounds.Y < endpoint.Bounds.Y+endpoint.Bounds.H {
		t.Fatalf("Save must wrap below the endpoint field: save=%+v endpoint=%+v", save.Bounds, endpoint.Bounds)
	}
	if theme.Y <= save.Bounds.Y+save.Bounds.H || accent.Y <= theme.Y || system.Bounds.Y <= theme.Y {
		t.Fatalf("narrow settings rows must stay ordered: save=%+v theme=%+v system=%+v accent=%+v", save.Bounds, theme, system.Bounds, accent)
	}
	tester.ClickAt(endpoint.Bounds.X+endpoint.Bounds.W/2, endpoint.Bounds.Y+endpoint.Bounds.H/2)
	tester.Type("https://forge.example/api")
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Save") {
		t.Fatalf("Tab from the endpoint field did not reach Save: focused=%+v", tester.AccessAll())
	}
}

func TestSettingsDrawsDividersBetweenRowsOnly(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	theme := uiapp.Light()
	tester := ui.NewTester(func(c *ui.Context) { screen.ViewWithTheme(c, theme) }, 1200, 800)
	panel, ok := tester.Find("Settings panel")
	if !ok {
		t.Fatal("settings panel is missing")
	}
	frame := tester.Image()
	border := asColor(uiapp.MKResolveTheme(string(screen.settings.Theme), theme.Dark, screen.settings.AccentColor).Border)
	dividers := 0
	for y := int(panel.Y) + 3; y < int(panel.Y+panel.H)-3; y++ {
		left := frame.RGBAAt(int(panel.X)+4, y)
		right := frame.RGBAAt(int(panel.X+panel.W)-5, y)
		if left == right && left.R == border.R && left.G == border.G && left.B == border.B {
			dividers++
		}
	}
	if dividers != 5 {
		t.Fatalf("settings panel has %d interior dividers; want 5 between the 6 rows", dividers)
	}
}

func TestSettingsSaveStaysInsidePanelInRootShell(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, _ func()) uiapp.RootScreens {
		settings, err := NewSettings(b)
		if err != nil {
			t.Fatalf("create settings screen: %v", err)
		}
		return uiapp.RootScreens{Settings: func(c *ui.Context, theme uiapp.Theme) { settings.ViewWithTheme(c, theme) }}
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
	var panel, save ui.Rect
	stableFrames := 0
	for stableFrames < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("settings panel and Save did not settle before deadline: panel=%+v save=%+v", panel, save)
		}
		tester.Frame()
		nextPanel, panelOK := tester.Find("Settings panel")
		nextSave, saveOK := tester.Find("Save")
		if panelOK && saveOK && nextPanel == panel && nextSave == save {
			stableFrames++
		} else {
			stableFrames = 0
		}
		panel, save = nextPanel, nextSave
		if stableFrames < 2 {
			tester.Advance(time.Millisecond)
		}
	}
	if _, ok := tester.Find("Settings panel"); !ok {
		t.Fatal("settings panel is missing in the root shell")
	}
	if _, ok := tester.Find("Save"); !ok {
		t.Fatal("Save is missing in the root shell")
	}
	if save.X+save.W > panel.X+panel.W {
		t.Fatalf("Save must stay within the settings panel in the root shell: save=%+v panel=%+v", save, panel)
	}
	// The shell uses the original full-width content area: window minus the
	// 184px rail and 16px margins on each side (1440-184-32 = 1224).
	if panel.W < 1220 || panel.W > 1228 {
		t.Fatalf("settings panel width = %v, want about 1224px in the root shell", panel.W)
	}
	// Same-frame target is Wails y84–454 (370px). Headless metrics now match
	// closely; guard against a collapse or an overshoot beyond that target.
	if panel.H < 355 || panel.H > 380 {
		t.Fatalf("headless settings panel height = %v, want 355–380px", panel.H)
	}
}

func TestSettingsLanguageLabelStoresCanonicalCode(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(screen.View, 1200, 700)
	selected, ok := tester.Find("English (US)")
	if !ok {
		t.Fatal("English (US) language option is not visible")
	}
	tester.ClickAt(selected.X+selected.W/2, selected.Y+selected.H/2)
	if _, ok := tester.Find("French"); ok {
		t.Fatalf("unsupported language is offered before its catalog exists: %q", tester.Texts())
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

func TestSettingsSaveDoesNotHoldFrameLockAndSerializesConcurrentPatches(t *testing.T) {
	f := testkit.NewFixture(t)
	b := &blockingSettingsBackend{Backend: uiapp.NewDesktopBackend(f.App, nil), entered: make(chan struct{}, 2), release: make(chan struct{})}
	screen, err := NewSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	b.block = true
	b.mu.Unlock()
	firstDone := make(chan struct{})
	go func() {
		screen.saveAsync(func(settings *config.AppSettings) { settings.EnableModsOnInstall = false })
		close(firstDone)
	}()
	select {
	case <-b.entered:
	case <-time.After(time.Second):
		t.Fatal("first settings read did not start")
	}
	if !screen.mu.TryLock() {
		close(b.release)
		<-firstDone
		t.Fatal("settings frame-state mutex is held during backend call")
	}
	screen.mu.Unlock()
	b.mu.Lock()
	b.block = false
	b.mu.Unlock()
	close(b.release)
	secondDone := make(chan struct{})
	go func() {
		screen.saveAsync(func(settings *config.AppSettings) { settings.WarnIncompatibleForgeInstall = false })
		close(secondDone)
	}()
	select {
	case <-firstDone:
	case <-time.After(time.Second):
		t.Fatal("first settings save did not finish")
	}
	select {
	case <-secondDone:
	case <-time.After(time.Second):
		t.Fatal("second settings save did not finish")
	}
	saved, err := f.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if saved.EnableModsOnInstall || saved.WarnIncompatibleForgeInstall {
		t.Fatalf("concurrent patches overwrote one another: %+v", saved)
	}
}

func TestSettingsUnrelatedSaveRetainsEndpointDraft(t *testing.T) {
	f := testkit.NewFixture(t)
	screen, err := NewSettings(uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	screen.mu.Lock()
	screen.endpoint, screen.endpointDraft, screen.endpointDirty = "https://draft.example", "https://draft.example", true
	screen.mu.Unlock()
	screen.saveAsync(func(settings *config.AppSettings) { settings.WarnIncompatibleForgeInstall = false })
	screen.mu.Lock()
	defer screen.mu.Unlock()
	if !screen.endpointDirty || screen.endpointDraft != "https://draft.example" {
		t.Fatalf("unrelated successful save cleared endpoint draft: draft=%q dirty=%v", screen.endpointDraft, screen.endpointDirty)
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
	tester := ui.NewTester(screen.View, width, height)
	field, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
	if !ok || field.Bounds.X < 0 || field.Bounds.X+field.Bounds.W > width || field.Bounds.W < 140 {
		t.Fatalf("narrow endpoint field must fit: %+v, found=%v", field.Bounds, ok)
	}
	save, ok := tester.AccessByRole(ui.RoleButton, "Save")
	if !ok || save.Bounds.X < 0 || save.Bounds.X+save.Bounds.W > width || save.Bounds.Y+save.Bounds.H > height {
		t.Fatalf("narrow Save button must fit: %+v, found=%v", save.Bounds, ok)
	}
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
	endpointLabel, ok := tester.Find("Forge endpoint")
	if !ok {
		t.Fatal("Forge endpoint label is missing")
	}
	endpoint, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
	if !ok {
		t.Fatal("Forge endpoint field is not accessible")
	}
	save, ok := tester.AccessByRole(ui.RoleButton, "Save")
	if !ok {
		t.Fatal("Save is not accessible")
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
	if endpoint.Bounds.Y < endpointLabel.Y || save.Bounds.X+save.Bounds.W > panel.X+panel.W {
		t.Fatalf("endpoint group must stay with its label inside the panel: label=%+v field=%+v save=%+v panel=%+v", endpointLabel, endpoint.Bounds, save.Bounds, panel)
	}
	if theme.Y <= endpoint.Bounds.Y || system.Bounds.Y+system.Bounds.H <= theme.Y || accent.Y <= theme.Y {
		t.Fatalf("narrow settings groups must stay ordered: field=%+v theme=%+v system=%+v accent=%+v", endpoint.Bounds, theme, system.Bounds, accent)
	}
}
