package screens

import (
	"errors"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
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
	backend             uiapp.Backend
	localeApp           settingsLocaleApp
	mu                  sync.Mutex
	saveMu              sync.Mutex
	settings            config.AppSettings
	endpoint            string
	endpointSaving      bool
	ignoredFilesDraft   string
	ignoredFilesPending *string
	ignoredFilesDone    chan struct{}
	ignoredFilesFailed  bool
	endpointRevision    uint64
	err                 settingsSaveMessage
	endpointErr         settingsSaveMessage
	OnSettingsChanged   func(config.AppSettings)
	WindowEffects       uiapp.WindowEffects
	completionHook      func(error)
	revision            *ui.Signal[uint64]
	switchRevision      *ui.Signal[uint64]
	scroll              *ui.ScrollState
	installSwitch       settingsSwitch
	warningSwitch       settingsSwitch
	pendingAppearance   config.AppearancePatch
	appearanceRevision  uint64
}

func NewSettings(backend uiapp.Backend) (*Settings, error) {
	s := &Settings{
		backend: backend, localeApp: mygo.App, scroll: ui.NewScrollState(),
		revision: ui.NewSignal(uint64(0)), switchRevision: ui.NewSignal(uint64(0)),
	}
	settings, err := backend.GetSettings()
	if err != nil {
		return nil, err
	}
	s.settings, s.endpoint = settings, settings.ForgeEndpoint
	s.ignoredFilesDraft = settings.IgnoredFiles
	return s, nil
}

func (s *Settings) View() {
	s.mu.Lock()
	theme := uiapp.Light()
	if s.visibleSettingsLocked().Theme == config.ThemeDark {
		theme = uiapp.Dark()
	}
	s.mu.Unlock()
	s.view(theme)
}

// ViewWithTheme renders Settings with the same resolved app theme as the shell.
func (s *Settings) ViewWithTheme(theme uiapp.Theme) { s.view(theme) }

func (s *Settings) view(theme uiapp.Theme) {
	c := ui.Current()
	// A pending save may complete after leaving and reopening Settings.
	// Notify the current mount, not just the mount that started the save.
	revision := s.revision
	refresh := func() { c.Post(func() { revision.Set(revision.Peek() + 1) }) }
	ui.Dynamic(func() {
		_ = revision.Get()
		s.viewContent(theme, refresh)
	})
}

func (s *Settings) viewContent(theme uiapp.Theme, refresh func()) {
	c := ui.Current()
	s.mu.Lock()
	settings := s.visibleSwitchSettingsLocked()
	s.mu.Unlock()
	mkTheme := uiapp.MKResolveTheme(string(settings.Theme), theme.Dark, settings.AccentColor)
	windowSize := c.Size()
	stacked := func() bool { return windowSize.Get().Width < 700 }
	ui.ScrollView().TrackScroll(s.scroll).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Label(locales.SettingsA11yScroll()).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.Center)).Children(func() {
			content := ui.Column().Style(style.Width(768), style.MaxWidth(style.Percent(100)), style.MinWidth(0), style.Gap(16))
			content.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(10), style.Align(style.Baseline)).Children(func() {
					ui.Text(locales.SettingsHeaderTitle()).Style(style.FontSize(mkTheme.FontHeading), style.LineHeight(28/mkTheme.FontHeading), style.FontWeight(600), style.TextColor(asColor(mkTheme.Foreground)))
					ui.Text(locales.SettingsHeaderSubtitle()).Style(style.FontSize(mkTheme.FontSmall), style.TextColor(asColor(mkTheme.MutedForeground)))
				})
				panel := ui.Column().Style(style.Width(style.Fill), style.Radius(mkTheme.Radius), style.Background(asColor(mkTheme.Surface)), style.BorderWidth(1), style.BorderColor(asColor(mkTheme.Border))).Label(locales.SettingsA11yPanel())
				panel.Children(func() {
					hasPreviousRow := false
					row := func(label, helper string, column bool, control func()) {
						if hasPreviousRow {
							ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(asColor(mkTheme.Border)))
						}
						hasPreviousRow = true
						content := func() {
							text := ui.Column().Style(style.MinWidth(0), style.Gap(2))
							text.Style(style.Dynamic(func() style.Attr {
								if !stacked() && !column {
									return style.Grow(1)
								}
								return style.Grow(0)
							}))
							text.Children(func() {
								ui.Text(label).Style(style.FontSize(mkTheme.FontBody), style.LineHeight(18/mkTheme.FontBody), style.FontWeight(600), style.TextColor(asColor(mkTheme.Foreground)))
								ui.Text(helper).Style(style.FontSize(mkTheme.FontSmall), style.LineHeight(18/mkTheme.FontSmall), style.TextColor(asColor(mkTheme.MutedForeground)))
							})
							control()
						}
						ui.Box().Style(style.Width(style.Fill), style.Dynamic(func() style.Attr {
							if stacked() || column {
								return style.Of(style.Direction(style.Vertical), style.Gap(8), style.Padding(12, 16))
							}
							return style.Of(style.Direction(style.Horizontal), style.Gap(16), style.Align(style.Center),
								style.Justify(style.SpaceBetween), style.Padding(16))
						})).Children(content)
					}
					row(locales.SettingsInstallEnableLabel(), locales.SettingsInstallEnableDescription(), false, func() {
						s.switchControl(locales.SettingsInstallEnableLabel(), &s.installSwitch, settings.EnableModsOnInstall,
							func(x *config.AppSettings) *bool { return &x.EnableModsOnInstall })
					})
					row(locales.SettingsRegistryWarnIncompatibleLabel(), locales.SettingsRegistryWarnIncompatibleDescription(), false, func() {
						s.switchControl(locales.SettingsRegistryWarnIncompatibleLabel(), &s.warningSwitch, settings.WarnIncompatibleForgeInstall,
							func(x *config.AppSettings) *bool { return &x.WarnIncompatibleForgeInstall })
					})
					row(locales.SettingsAppearanceLabel(), locales.SettingsAppearanceDescription(), false, func() {
						modes := [...]config.ThemeMode{config.ThemeSystem, config.ThemeLight, config.ThemeDark}
						selected := 0
						for i, mode := range modes {
							if settings.Theme == mode {
								selected = i
								break
							}
						}
						labels := []string{locales.SettingsAppearanceSystem(), locales.SettingsAppearanceLight(), locales.SettingsAppearanceDark()}
						uiapp.MKSegmented(mkTheme, labels, selected, func(index int) {
							mode := modes[index]
							s.previewAppearance(refresh, config.AppearancePatch{Theme: mode})
						})
					})
					if effects := s.WindowEffects; effects != nil {
						available := func() bool { return effects.Available(c) }
						ui.DynamicOn(available, func(enabled bool) {
							helper := locales.SettingsBackdropDescription()
							if !enabled {
								helper = locales.SettingsBackdropFallback()
							}
							row(locales.SettingsBackdropLabel(), helper, false, func() {
								modes := [...]config.WindowBackdrop{config.BackdropOff, config.BackdropMica, config.BackdropMicaAlt, config.BackdropAcrylic}
								selected := 0
								for i, mode := range modes {
									if enabled && settings.WindowBackdrop == mode {
										selected = i
										break
									}
								}
								labels := []string{locales.SettingsBackdropOff(), locales.SettingsBackdropMica(), locales.SettingsBackdropMicaAlt(), locales.SettingsBackdropAcrylic()}
								uiapp.MKSegmentedWithDisabled(mkTheme, labels, selected, func(index int) bool {
									return !enabled && index != 0
								}, func(index int) {
									// Fallback Off is the effective state, not an edit.
									if enabled && available() {
										s.previewAppearance(refresh, config.AppearancePatch{WindowBackdrop: modes[index]})
									}
								}).Label(locales.SettingsBackdropLabel()).Description(helper).Style(style.Wrap(true))
							})
						})
					}
					row(locales.SettingsAccentLabel(), locales.SettingsAccentDescription(), false, func() {
						uiapp.MKAccentSwatches(mkTheme, settings.AccentColor, func(value string) {
							s.previewAppearance(refresh, config.AppearancePatch{AccentColor: value})
						})
					})

					row(locales.SettingsLanguageLabel(), locales.SettingsLanguageDescription(), false, func() {
						s.languagePicker()
					})
					row(locales.SettingsIgnoredFilesLabel(), locales.SettingsIgnoredFilesDescription(), true, func() {
						s.ignoredFilesControl(mkTheme)
					})
					ui.Dynamic(func() {
						_ = s.switchRevision.Get()
						s.mu.Lock()
						message := s.err.text()
						s.mu.Unlock()
						if message != "" {
							ui.Text(message)
						}
					})
				})
			})
		})
	})
}

func (s *Settings) ignoredFilesControl(theme uiapp.MKTheme) {
	c := ui.Current()
	s.mu.Lock()
	draft := s.ignoredFilesDraft
	s.mu.Unlock()
	value := ui.NewSignal(draft)
	invalidate := func() {
		c.Post(func() { s.switchRevision.Set(s.switchRevision.Peek() + 1) })
	}
	submit := func() {
		s.mu.Lock()
		draft := s.ignoredFilesDraft
		pending := s.ignoredFilesPending
		if (pending == nil && draft == s.settings.IgnoredFiles) || (pending != nil && *pending == draft) {
			s.mu.Unlock()
			return
		}
		s.ignoredFilesPending = &draft
		if pending == nil {
			s.ignoredFilesDone = make(chan struct{})
		}
		s.ignoredFilesFailed = false
		s.mu.Unlock()
		if pending == nil {
			go s.persistIgnoredFiles(invalidate)
		}
	}
	ui.TextArea(value).Lines(3, 6).Label(locales.SettingsIgnoredFilesLabel()).Style(style.Width(style.Fill), style.MinWidth(0),
		style.TextColor(asColor(theme.Foreground)), style.Background(asColor(theme.Surface)), style.BorderColor(asColor(theme.Border))).OnChange(func() {
		s.mu.Lock()
		s.ignoredFilesDraft = value.Peek()
		s.mu.Unlock()
	}).OnFocusLeave(submit)
	ui.Dynamic(func() {
		if err := config.ValidateIgnoredFiles(value.Get()); err != nil {
			ui.Text(locales.SettingsIgnoredFilesInvalid(err.Error())).Style(style.Width(style.Fill),
				style.FontSize(theme.FontSmall), style.TextColor(asColor(theme.Danger)))
		}
	})
	ui.Dynamic(func() {
		_ = s.switchRevision.Get()
		s.mu.Lock()
		failed := s.ignoredFilesFailed && s.ignoredFilesDraft != s.settings.IgnoredFiles
		s.mu.Unlock()
		if failed {
			ui.Button(locales.CommonActionRetry()).Style(style.Height(32), style.NoShrink(true)).OnClick(submit)
		}
	})
}

// Save only drafts submitted by a focus loss; a newer edit still in focus is
// not persisted by completion of an earlier save.
func (s *Settings) persistIgnoredFiles(invalidate func()) {
	for {
		s.mu.Lock()
		choice := s.ignoredFilesPending
		s.mu.Unlock()

		err := s.saveAsync(func(settings *config.AppSettings) { settings.IgnoredFiles = *choice })
		s.mu.Lock()
		finished := choice == s.ignoredFilesPending || (err == nil && *choice == *s.ignoredFilesPending)
		if finished {
			s.ignoredFilesPending = nil
			close(s.ignoredFilesDone)
			s.ignoredFilesDone = nil
			s.ignoredFilesFailed = err != nil && s.settings.IgnoredFiles != *choice
		}
		s.mu.Unlock()
		if finished {
			invalidate()
			s.notifyAsyncCompletionForTesting(err)
			return
		}
	}
}

// WaitForIgnoredFilesSave orders Sync after a pending focus-loss save.
func (s *Settings) WaitForIgnoredFilesSave() error {
	for {
		s.mu.Lock()
		done := s.ignoredFilesDone
		failed := s.ignoredFilesFailed && s.ignoredFilesDraft != s.settings.IgnoredFiles
		s.mu.Unlock()
		if done != nil {
			<-done
			continue
		}
		if failed {
			return errors.New(locales.SettingsIgnoredFilesUnsaved())
		}
		return nil
	}
}

func (s *Settings) languagePicker() {
	c := ui.Current()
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
	choice := ui.NewSignal(selected)
	currentLabel := func() string { return labels[choice.Get()] }
	parts := ui.SelectBase(choice)
	trigger := parts.Trigger.Label(messages.SettingsLanguageLabel()).Value(currentLabel).Disabled(!ready).
		Style(style.Width(192), style.Height(32), style.Padding(0, 10), style.Gap(8), style.Radius(6),
			style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface),
			style.Align(style.Center), style.Justify(style.SpaceBetween), style.Focused(style.BorderColor(style.Palette.Accent)))
	trigger.Children(func() {
		ui.Text(currentLabel).Style(style.FontSize(12), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
		ui.Icon(selectChevronIcon).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
	})
	parts.Popup(func(panel ui.Element) {
		panel.Style(style.Padding(4), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).
			Children(func() {
				for _, tag := range tags {
					parts.Item(tag).Label(labels[tag]).Style(style.Padding(6, 10), style.Radius(4),
						style.Focused(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))).
						Children(func() { ui.Text(labels[tag]).Style(style.FontSize(12), style.SingleLine(true)) })
				}
			})
	})
	if ready {
		trigger.OnChange(func() { s.localeApp.SetLocale(choice.Peek()) })
	}
}

func asColor(v uiapp.MKColor) style.Color {
	return style.RGBA(uint8(v>>24), uint8(v>>16), uint8(v>>8), float32(uint8(v))/255)
}

// Each switch has its own pending choice; a click on one must never
// supersede a pending change to the other.
type settingsSwitch struct {
	pending *bool
}

func (sw *settingsSwitch) visible(saved bool) bool {
	if sw.pending != nil {
		return *sw.pending
	}
	return saved
}

// Installation and Registry use committed values; only Settings displays pending switches.
func (s *Settings) visibleSwitchSettingsLocked() config.AppSettings {
	settings := s.visibleSettingsLocked()
	settings.EnableModsOnInstall = s.installSwitch.visible(settings.EnableModsOnInstall)
	settings.WarnIncompatibleForgeInstall = s.warningSwitch.visible(settings.WarnIncompatibleForgeInstall)
	return settings
}

// A switch save must leave unrelated Settings controls mounted.
func (s *Settings) switchControl(label string, sw *settingsSwitch, initial bool, field func(*config.AppSettings) *bool) {
	c := ui.Current()
	value := ui.NewSignal(initial)
	ui.Watch(s.switchRevision.Get, func(_, _ uint64) {
		s.mu.Lock()
		next := sw.visible(*field(&s.settings))
		s.mu.Unlock()
		value.Set(next)
	})
	ui.Switch(value, "").Label(label).OnChange(func() {
		s.queueSwitch(func() {
			c.Post(func() { s.switchRevision.Set(s.switchRevision.Peek() + 1) })
		}, sw, value.Peek(), func(x *config.AppSettings, next bool) {
			*field(x) = next
		})
	})
}

// Capture click order on the UI thread, not by racing goroutines for saveMu.
// One worker per switch drains its newest choice via the normal settings path.
func (s *Settings) queueSwitch(invalidate func(), sw *settingsSwitch, next bool, apply func(*config.AppSettings, bool)) {
	s.mu.Lock()
	start := sw.pending == nil
	sw.pending = &next
	s.mu.Unlock()
	if start {
		go s.persistSwitch(invalidate, sw, apply)
	}
}

func (s *Settings) persistSwitch(invalidate func(), sw *settingsSwitch, apply func(*config.AppSettings, bool)) {
	for {
		s.mu.Lock()
		choice := sw.pending
		s.mu.Unlock()

		err := s.saveAsync(func(x *config.AppSettings) { apply(x, *choice) })
		s.mu.Lock()
		// A successful write also satisfies a newer click for the same value.
		// On failure, only a distinct user action warrants another attempt.
		finished := choice == sw.pending || (err == nil && *choice == *sw.pending)
		if finished {
			sw.pending = nil
		}
		s.mu.Unlock()
		if finished {
			invalidate()
			s.notifyAsyncCompletionForTesting(err)
			return
		}
	}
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
	if s.ignoredFilesPending == nil && s.ignoredFilesDraft == s.settings.IgnoredFiles {
		s.ignoredFilesDraft = saved.IgnoredFiles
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
