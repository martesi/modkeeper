package screens

import (
	"errors"
	"log"

	"github.com/martes/modkeeper/backend/config"
)

type settingsAppearance struct {
	theme  config.ThemeMode
	accent string
}

func (a settingsAppearance) apply(settings *config.AppSettings) {
	if a.theme != "" {
		settings.Theme = a.theme
	}
	if a.accent != "" {
		settings.AccentColor = a.accent
	}
}

func (s *Settings) visibleSettingsLocked() config.AppSettings {
	settings := s.settings
	s.pendingAppearance.apply(&settings)
	return settings
}

func (s *Settings) publishSettingsLocked() {
	if s.OnSettingsChanged != nil {
		s.OnSettingsChanged(s.visibleSettingsLocked())
	}
}

// previewAppearance runs during the frame with mu held. Keep one pending patch
// so a slow response cannot overwrite a more recent theme or accent selection.
func (s *Settings) previewAppearance(invalidate func(), patch settingsAppearance) {
	startSave := s.pendingAppearance == (settingsAppearance{})
	if patch.theme != "" {
		s.pendingAppearance.theme = patch.theme
	}
	if patch.accent != "" {
		s.pendingAppearance.accent = patch.accent
	}
	s.appearanceRevision++
	s.publishSettingsLocked()
	invalidate()
	if startSave {
		go s.persistAppearance(invalidate)
	}
}

func (s *Settings) persistAppearance(invalidate func()) {
	for {
		s.saveMu.Lock()
		s.mu.Lock()
		patch, revision := s.pendingAppearance, s.appearanceRevision
		s.mu.Unlock()

		saved, err := s.writeAppearance(patch)
		message := settingsSaveMessage{}
		committed := err == nil || saved != (config.AppSettings{})
		if err != nil {
			log.Printf("modkeeper: save appearance: %v", err)
			message = settingsSaveMessage{failure: settingsSaveFailed, detail: err.Error()}
			if committed {
				message.failure = settingsRefreshFailed
			}
		}
		if committed && patch.theme != "" {
			if effectErr := s.applyWindowTheme(saved.Theme); effectErr != nil {
				log.Printf("modkeeper: apply window theme: %v", effectErr)
				if err == nil {
					message = settingsSaveMessage{failure: settingsEffectFailed, detail: effectErr.Error()}
				}
				err = errors.Join(err, effectErr)
			}
		}

		s.mu.Lock()
		if committed {
			s.acceptSavedSettingsLocked(saved, nil)
		}
		finished := revision == s.appearanceRevision
		if finished {
			s.pendingAppearance = settingsAppearance{}
			s.err = message
			s.publishSettingsLocked()
		}
		s.mu.Unlock()
		s.saveMu.Unlock()
		if finished {
			invalidate()
			s.notifyAsyncCompletionForTesting(err)
			return
		}
	}
}

func (s *Settings) writeAppearance(patch settingsAppearance) (config.AppSettings, error) {
	latest, err := s.backend.GetSettings()
	if err != nil {
		return config.AppSettings{}, err
	}
	patch.apply(&latest)
	if backend, ok := s.backend.(interface {
		SaveAppearance(config.AppSettings) (config.AppSettings, error)
	}); ok {
		return backend.SaveAppearance(latest)
	}
	return s.backend.SaveSettings(latest)
}
