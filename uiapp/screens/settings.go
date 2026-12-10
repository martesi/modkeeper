package screens

import (
	"errors"
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/i18n"
)

// Settings presents the persisted app preferences. Writes are serialized and
// each patch is applied to the newest backend snapshot, not a stale view copy.
type Settings struct {
	backend           uiapp.Backend
	mu                sync.Mutex
	saveMu            sync.Mutex
	settings          config.AppSettings
	endpoint          string
	endpointSaving    bool
	endpointRevision  uint64
	err               string
	endpointErr       string
	OnSettingsChanged func(config.AppSettings)
	completionHook    func(error)
}

func NewSettings(backend uiapp.Backend) (*Settings, error) {
	s := &Settings{backend: backend}
	settings, err := backend.GetSettings()
	if err != nil {
		return nil, err
	}
	s.settings, s.endpoint = settings, settings.ForgeEndpoint
	return s, nil
}

func (s *Settings) View(c *ui.Context) {
	s.mu.Lock()
	theme := uiapp.Light()
	if s.settings.Theme == config.ThemeDark {
		theme = uiapp.Dark()
	}
	s.mu.Unlock()
	s.view(c, theme)
}

// ViewWithTheme renders Settings with the same resolved app theme as the shell.
func (s *Settings) ViewWithTheme(c *ui.Context, theme uiapp.Theme) { s.view(c, theme) }

func (s *Settings) view(c *ui.Context, theme uiapp.Theme) {
	s.mu.Lock()
	defer s.mu.Unlock()
	uiapp.JourneyTrace("settings.state", map[string]any{
		"theme": string(s.settings.Theme), "accentColor": s.settings.AccentColor,
		"enableModsOnInstall":          s.settings.EnableModsOnInstall,
		"warnIncompatibleForgeInstall": s.settings.WarnIncompatibleForgeInstall,
		"forgeEndpoint":                s.settings.ForgeEndpoint, "error": s.err, "endpointError": s.endpointErr,
	})
	mkTheme := uiapp.MKResolveTheme(string(s.settings.Theme), theme.Dark, s.settings.AccentColor)
	viewportWidth, _ := c.Size()
	stacked := viewportWidth < 700
	ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label("Settings scroll").Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			content := ui.Column(c).Width(768).MaxWidthPercent(100).MinWidth(0).Gap(16)
			content.Children(func() {
				ui.Row(c).FillWidth().Wrap().Gap(10).AlignItems(ui.Baseline).Children(func() {
					ui.Text(c, "Settings").FontSize(mkTheme.FontHeading).LineHeight(28 / mkTheme.FontHeading).FontWeight(600).TextColor(asColor(mkTheme.Foreground))
					ui.Text(c, "Configure application preferences").FontSize(mkTheme.FontSmall).TextColor(asColor(mkTheme.MutedForeground))
				})
				panel := ui.Column(c).FillWidth().Radius(mkTheme.Radius).Background(asColor(mkTheme.Surface)).Border(1, asColor(mkTheme.Border)).Label("Settings panel")
				panel.Children(func() {
					hasPreviousRow := false
					row := func(label, helper string, control func()) {
						if hasPreviousRow {
							ui.Box(c).FillWidth().Height(1).Background(asColor(mkTheme.Border))
						}
						hasPreviousRow = true
						content := func() {
							text := ui.Column(c).MinWidth(0).Gap(2)
							if !stacked {
								text.Grow(1)
							}
							text.Children(func() {
								ui.Text(c, label).FontSize(mkTheme.FontBody).LineHeight(18 / mkTheme.FontBody).FontWeight(600).TextColor(asColor(mkTheme.Foreground))
								ui.Text(c, helper).FontSize(mkTheme.FontSmall).LineHeight(18 / mkTheme.FontSmall).TextColor(asColor(mkTheme.MutedForeground))
							})
							control()
						}
						if stacked {
							ui.Column(c).FillWidth().Gap(8).Padding(12, 16).Children(content)
						} else {
							ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(16).Children(content)
						}
					}
					row(i18n.T("settings.install.enable.label"), i18n.T("settings.install.enable.description"), func() {
						value := s.settings.EnableModsOnInstall
						if ui.Switch(c, &value).Label(i18n.T("settings.install.enable.label")).Changed() {
							s.save(c.Invalidate, func(x *config.AppSettings) { x.EnableModsOnInstall = value })
						}
					})
					row(i18n.T("settings.registry.warnIncompatible.label"), i18n.T("settings.registry.warnIncompatible.description"), func() {
						value := s.settings.WarnIncompatibleForgeInstall
						if ui.Switch(c, &value).Label(i18n.T("settings.registry.warnIncompatible.label")).Changed() {
							s.save(c.Invalidate, func(x *config.AppSettings) { x.WarnIncompatibleForgeInstall = value })
						}
					})
					row("App Theme", "Light, dark, or system preference", func() {
						selected := map[config.ThemeMode]string{config.ThemeSystem: "System", config.ThemeLight: "Light", config.ThemeDark: "Dark"}[s.settings.Theme]
						control := uiapp.MKSegmented(c, mkTheme, []string{"System", "Light", "Dark"}, selected, func(value string) {
							mode := map[string]config.ThemeMode{"System": config.ThemeSystem, "Light": config.ThemeLight, "Dark": config.ThemeDark}[value]
							s.save(c.Invalidate, func(x *config.AppSettings) { x.Theme = mode })
						})
						uiapp.JourneyTraceElement("settings.theme", control)
					})
					row("Accent Color", "Custom branding color", func() {
						uiapp.MKAccentSwatches(c, mkTheme, s.settings.AccentColor, func(value string) {
							s.save(c.Invalidate, func(x *config.AppSettings) { x.AccentColor = value })
						})
					})
					row("Interface Language", "App display language", func() {
						language := "English (US)"
						ui.Select(c, &language, []string{"English (US)"}).Label("Interface Language").Width(192).Height(32)
					})
					if s.err != "" {
						ui.Text(c, s.err)
					}
				})
			})
		})
	})
}

func asColor(v uiapp.MKColor) ui.Color {
	return ui.Color{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}
}

func (s *Settings) save(invalidate func(), patch func(*config.AppSettings)) {
	go func() {
		err := s.saveAsync(patch)
		invalidate()
		s.notifyAsyncCompletionForTesting(err)
	}()
}

func (s *Settings) saveAsync(patch func(*config.AppSettings)) error {
	return s.writeSettings(patch, nil)
}

func (s *Settings) saveEndpoint(invalidate func(), draft string, revision uint64) {
	go func() {
		err := s.writeSettings(func(settings *config.AppSettings) { settings.ForgeEndpoint = draft }, &revision)
		s.mu.Lock()
		s.endpointSaving = false
		s.mu.Unlock()
		invalidate()
		s.notifyAsyncCompletionForTesting(err)
	}()
}

func (s *Settings) writeSettings(patch func(*config.AppSettings), endpointRevision *uint64) error {
	// Serialize read-modify-write transactions without holding the frame lock
	// across backend work.
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	label := "settings"
	if endpointRevision != nil {
		label = "Forge endpoint"
	}
	latest, err := s.backend.GetSettings()
	var saved config.AppSettings
	if err == nil {
		patch(&latest)
		saved, err = s.backend.SaveSettings(latest)
	}
	// A failed write returns no settings. The desktop admission refresh or
	// root checkpoint can fail after the write and return the committed value.
	if err != nil && saved == (config.AppSettings{}) {
		s.setSaveMessage(endpointRevision != nil, fmt.Sprintf("Could not save %s: %v", label, err))
		return err
	}

	s.mu.Lock()
	if endpointRevision != nil {
		if s.endpointRevision == *endpointRevision {
			s.endpoint = saved.ForgeEndpoint
		}
	} else if !s.endpointSaving && s.endpoint == s.settings.ForgeEndpoint {
		s.endpoint = saved.ForgeEndpoint
	}
	s.settings = saved
	callback := s.OnSettingsChanged
	s.mu.Unlock()

	// Reconcile the saved preferences without replacing current workspace state.
	if session, ok := s.backend.(interface{ SessionState() *uiapp.SessionState }); ok {
		if state := session.SessionState(); state != nil {
			state.ReconcileSettings(saved)
		}
	}
	var dark *bool
	if saved.Theme != config.ThemeSystem {
		value := saved.Theme == config.ThemeDark
		dark = &value
	}
	effectErr := s.backend.ApplyWindowEffect(dark)
	message := ""
	switch {
	case err != nil:
		message = fmt.Sprintf("Saved %s, but refreshing settings failed: %v", label, err)
	case effectErr != nil:
		message = fmt.Sprintf("Settings saved, but applying appearance failed: %v", effectErr)
	}
	s.setSaveMessage(endpointRevision != nil, message)
	if callback != nil {
		callback(saved)
	}
	return errors.Join(err, effectErr)
}

func (s *Settings) setSaveMessage(endpoint bool, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if endpoint {
		s.endpointErr = message
	} else {
		s.err = message
	}
}
