package screens

import (
	"errors"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

type settingsLocaleApp interface {
	IsReady() bool
	Languages() []string
	ChosenLocale() string
	SetLocale(string)
}

// Settings presents the persisted app preferences. Writes are serialized and
// each patch is applied to the newest backend snapshot, not a stale view copy.
type Settings struct {
	backend            uiapp.Backend
	localeApp          settingsLocaleApp
	mu                 sync.Mutex
	saveMu             sync.Mutex
	settings           config.AppSettings
	endpoint           string
	endpointSaving     bool
	endpointRevision   uint64
	err                settingsSaveMessage
	endpointErr        settingsSaveMessage
	OnSettingsChanged  func(config.AppSettings)
	completionHook     func(error)
	pendingAppearance  config.AppearancePatch
	appearanceRevision uint64
}

func NewSettings(backend uiapp.Backend) (*Settings, error) {
	s := &Settings{backend: backend, localeApp: mygo.App}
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
	if s.visibleSettingsLocked().Theme == config.ThemeDark {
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
	settings := s.visibleSettingsLocked()
	uiapp.JourneyTrace("settings.state", map[string]any{
		"theme": string(settings.Theme), "accentColor": settings.AccentColor,
		"enableModsOnInstall":          settings.EnableModsOnInstall,
		"warnIncompatibleForgeInstall": settings.WarnIncompatibleForgeInstall,
		"forgeEndpoint":                settings.ForgeEndpoint, "error": s.err.text(), "endpointError": s.endpointErr.text(),
	})
	mkTheme := uiapp.MKResolveTheme(string(settings.Theme), theme.Dark, settings.AccentColor)
	viewportWidth, _ := c.Size()
	stacked := viewportWidth < 700
	ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label(locales.SettingsA11yScroll()).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			content := ui.Column(c).Width(768).MaxWidthPercent(100).MinWidth(0).Gap(16)
			content.Children(func() {
				ui.Row(c).FillWidth().Wrap().Gap(10).AlignItems(ui.Baseline).Children(func() {
					ui.Text(c, locales.SettingsHeaderTitle()).FontSize(mkTheme.FontHeading).LineHeight(28 / mkTheme.FontHeading).FontWeight(600).TextColor(asColor(mkTheme.Foreground))
					ui.Text(c, locales.SettingsHeaderSubtitle()).FontSize(mkTheme.FontSmall).TextColor(asColor(mkTheme.MutedForeground))
				})
				panel := ui.Column(c).FillWidth().Radius(mkTheme.Radius).Background(asColor(mkTheme.Surface)).Border(1, asColor(mkTheme.Border)).Label(locales.SettingsA11yPanel())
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
					row(locales.SettingsInstallEnableLabel(), locales.SettingsInstallEnableDescription(), func() {
						value := settings.EnableModsOnInstall
						if ui.Switch(c, &value).Label(locales.SettingsInstallEnableLabel()).Changed() {
							s.save(c.Invalidate, func(x *config.AppSettings) { x.EnableModsOnInstall = value })
						}
					})
					row(locales.SettingsRegistryWarnIncompatibleLabel(), locales.SettingsRegistryWarnIncompatibleDescription(), func() {
						value := settings.WarnIncompatibleForgeInstall
						if ui.Switch(c, &value).Label(locales.SettingsRegistryWarnIncompatibleLabel()).Changed() {
							s.save(c.Invalidate, func(x *config.AppSettings) { x.WarnIncompatibleForgeInstall = value })
						}
					})
					row(locales.SettingsAppearanceLabel(), locales.SettingsAppearanceDescription(), func() {
						modes := [...]config.ThemeMode{config.ThemeSystem, config.ThemeLight, config.ThemeDark}
						selected := 0
						for i, mode := range modes {
							if settings.Theme == mode {
								selected = i
								break
							}
						}
						labels := []string{locales.SettingsAppearanceSystem(), locales.SettingsAppearanceLight(), locales.SettingsAppearanceDark()}
						control := uiapp.MKSegmented(c, mkTheme, labels, selected, func(index int) {
							mode := modes[index]
							s.previewAppearance(c.Invalidate, config.AppearancePatch{Theme: mode})
						})
						uiapp.JourneyTraceElement("settings.theme", control)
					})
					row(locales.SettingsAccentLabel(), locales.SettingsAccentDescription(), func() {
						uiapp.MKAccentSwatches(c, mkTheme, settings.AccentColor, func(value string) {
							s.previewAppearance(c.Invalidate, config.AppearancePatch{AccentColor: value})
						})
					})

					row(locales.SettingsLanguageLabel(), locales.SettingsLanguageDescription(), func() {
						s.languagePicker(c)
					})
					if message := s.err.text(); message != "" {
						ui.Text(c, message)
					}
				})
			})
		})
	})
}

func (s *Settings) languagePicker(c *ui.Context) {
	messages := locales.In(c.Locale())
	labels := map[string]string{"": messages.SettingsLanguageSystem()}
	tags := []string{""}
	var selected string
	ready := s.localeApp != nil && s.localeApp.IsReady()
	if s.localeApp != nil {
		for _, tag := range s.localeApp.Languages() {
			if i18n.IsPseudo(tag) {
				continue
			}
			label := i18n.Autonym(tag)
			if label == "" {
				label = tag
			}
			tags = append(tags, tag)
			labels[tag] = label
		}
		if ready {
			selected = s.localeApp.ChosenLocale()
			if _, ok := labels[selected]; !ok {
				selected = ""
			}
		}
	}
	parts := ui.SelectBase(c, &selected)
	palette := c.Theme()
	trigger := parts.Trigger.Label(messages.SettingsLanguageLabel()).Value(labels[selected]).Disabled(!ready).
		Width(192).Height(32).Padding(0, 10).Gap(8).Radius(6).Border(1, palette.Border).Background(palette.Surface).
		AlignItems(ui.Center).Justify(ui.SpaceBetween)
	if trigger.Focused() {
		trigger.BorderColor(palette.Accent)
	}
	trigger.Children(func() {
		ui.Text(c, labels[selected]).FontSize(12).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		ui.Icon(c, selectChevronIcon).Size(12, 12).TextColor(palette.TextMuted).Shrink(0)
	})
	parts.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(6).Border(1, palette.Border).Background(palette.Surface)
		for _, tag := range tags {
			item := parts.Item(tag).Label(labels[tag]).Padding(6, 10).Radius(4)
			if item.Highlighted() {
				item.Background(palette.Accent).TextColor(palette.AccentText)
			}
			item.Children(func() { ui.Text(c, labels[tag]).FontSize(12).SingleLine() })
		}
	})
	if ready && trigger.Changed() {
		s.localeApp.SetLocale(selected)
	}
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

	latest, err := s.backend.GetSettings()
	var saved config.AppSettings
	if err == nil {
		patch(&latest)
		saved, err = s.backend.SaveSettings(latest)
	}
	// A failed write returns no settings. The desktop admission refresh or
	// root checkpoint can fail after the write and return the committed value.
	if err != nil && saved == (config.AppSettings{}) {
		s.setSaveMessage(endpointRevision != nil, settingsSaveFailed, err)
		return err
	}

	s.mu.Lock()
	s.acceptSavedSettingsLocked(saved, endpointRevision)
	s.mu.Unlock()

	// Reconcile the saved preferences without replacing current workspace state.
	if session, ok := s.backend.(interface{ SessionState() *uiapp.SessionState }); ok {
		if state := session.SessionState(); state != nil {
			state.ReconcileSettings(saved)
		}
	}
	effectErr := s.applyWindowTheme(saved.Theme)
	switch {
	case err != nil:
		s.setSaveMessage(endpointRevision != nil, settingsRefreshFailed, err)
	case effectErr != nil:
		s.setSaveMessage(endpointRevision != nil, settingsEffectFailed, effectErr)
	default:
		s.setSaveMessage(endpointRevision != nil, 0, nil)
	}
	s.mu.Lock()
	s.publishSettingsLocked()
	s.mu.Unlock()
	return errors.Join(err, effectErr)
}

func (s *Settings) acceptSavedSettingsLocked(saved config.AppSettings, endpointRevision *uint64) {
	if endpointRevision != nil {
		if s.endpointRevision == *endpointRevision {
			s.endpoint = saved.ForgeEndpoint
		}
	} else if !s.endpointSaving && s.endpoint == s.settings.ForgeEndpoint {
		s.endpoint = saved.ForgeEndpoint
	}
	s.settings = saved
}

func (s *Settings) applyWindowTheme(mode config.ThemeMode) error {
	var dark *bool
	if mode != config.ThemeSystem {
		value := mode == config.ThemeDark
		dark = &value
	}
	return s.backend.ApplyWindowEffect(dark)
}

type settingsSaveFailure uint8

const (
	settingsSaveFailed settingsSaveFailure = iota + 1
	settingsRefreshFailed
	settingsEffectFailed
)

type settingsSaveMessage struct {
	failure  settingsSaveFailure
	endpoint bool
	detail   string
}

func (m settingsSaveMessage) text() string {
	switch m.failure {
	case settingsSaveFailed:
		if m.endpoint {
			return locales.SettingsErrorSaveForgeEndpoint(m.detail)
		}
		return locales.SettingsErrorSave(m.detail)
	case settingsRefreshFailed:
		if m.endpoint {
			return locales.SettingsErrorRefreshForgeEndpoint(m.detail)
		}
		return locales.SettingsErrorRefresh(m.detail)
	case settingsEffectFailed:
		return locales.SettingsErrorApplyAppearance(m.detail)
	default:
		return ""
	}
}

func (s *Settings) setSaveMessage(endpoint bool, failure settingsSaveFailure, err error) {
	message := settingsSaveMessage{failure: failure, endpoint: endpoint}
	if err != nil {
		message.detail = err.Error()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if endpoint {
		s.endpointErr = message
	} else {
		s.err = message
	}
}
