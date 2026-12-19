package screens

import (
	"log"

	"github.com/martes/modkeeper/backend/config"
)

func (s *Settings) visibleSettingsLocked() config.AppSettings {
	settings := s.settings
	s.pendingAppearance.Apply(&settings)
	return settings
}

func (s *Settings) publishSettingsLocked() {
	if s.OnSettingsChanged != nil {
		s.OnSettingsChanged(s.visibleSettingsLocked())
	}
}

// Capture changes in click order under the same lock as the save worker
// so a slow response cannot overwrite a more recent appearance selection.
func (s *Settings) previewAppearance(invalidate func(), patch config.AppearancePatch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	startSave := s.pendingAppearance == (config.AppearancePatch{})
	if patch.WindowBackdrop != "" {
		s.pendingAppearance.WindowBackdrop = patch.WindowBackdrop
	}
	if patch.Theme != "" {
		s.pendingAppearance.Theme = patch.Theme
	}
	if patch.AccentColor != "" {
		s.pendingAppearance.AccentColor = patch.AccentColor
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

		saved, err := s.backend.SaveAppearance(patch)
		message := settingsSaveMessage{}
		committed := err == nil
		if err != nil {
			log.Printf("modkeeper: save appearance: %v", err)
			message = settingsSaveMessage{failure: settingsSaveFailed, detail: err.Error()}
		}
		if committed && patch.Theme != "" {
			if effectErr := s.applyWindowTheme(saved.Theme); effectErr != nil {
				log.Printf("modkeeper: apply window theme: %v", effectErr)
				message = settingsSaveMessage{failure: settingsEffectFailed, detail: effectErr.Error()}
				err = effectErr
			}
		}

		s.mu.Lock()
		// A save confirming the preview must not remount Settings and close open controls.
		refresh := !committed || s.visibleSettingsLocked() != saved || s.err != message
		if committed {
			s.acceptSavedSettingsLocked(saved, nil)
			if s.pendingAppearance.WindowBackdrop == patch.WindowBackdrop {
				s.pendingAppearance.WindowBackdrop = ""
			}
			if s.pendingAppearance.Theme == patch.Theme {
				s.pendingAppearance.Theme = ""
			}
			if s.pendingAppearance.AccentColor == patch.AccentColor {
				s.pendingAppearance.AccentColor = ""
			}
		}
		finished := revision == s.appearanceRevision || s.pendingAppearance == (config.AppearancePatch{})
		if finished {
			s.pendingAppearance = config.AppearancePatch{}
			s.err = message
			s.publishSettingsLocked()
		}
		s.mu.Unlock()
		s.saveMu.Unlock()
		if finished {
			if refresh {
				invalidate()
			}
			s.notifyAsyncCompletionForTesting(err)
			return
		}
	}
}
