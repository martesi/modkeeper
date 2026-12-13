package uiapp

import (
	"bytes"
	"encoding/json"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

// ApplyWorkspaceSnapshot compares and conditionally installs a versioned
// snapshot. A server epoch change is accepted only for the active recovery
// generation, which callers start before completing a checkpoint handshake.
func (s *SessionState) ApplyWorkspaceSnapshot(requestGeneration uint64, snapshot models.LibraryWorkspace) SnapshotResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if snapshot.ServerEpoch == "" || snapshot.WorkspaceRevision == 0 {
		return SnapshotInvalid
	}
	newerSameEpoch := s.workspace != nil && snapshot.ServerEpoch == s.serverEpoch && snapshot.WorkspaceRevision > s.workspace.WorkspaceRevision
	if requestGeneration != s.generation && !newerSameEpoch {
		return SnapshotStale
	}
	if s.workspace != nil && snapshot.ServerEpoch != s.serverEpoch && requestGeneration != s.recoveryGeneration {
		return SnapshotInvalid
	}
	if s.pinnedSettings != nil {
		if snapshot.ServerEpoch != s.pinnedSettingsEpoch {
			s.pinnedSettings = nil
			s.pinnedSettingsEpoch = ""
			s.pinnedSettingsRevision = 0
		} else if snapshot.WorkspaceRevision <= s.pinnedSettingsRevision {
			snapshot.Settings = *s.pinnedSettings
		} else {
			// A later server revision is authoritative. Do not retain a local
			// preference override indefinitely.
			s.pinnedSettings = nil
			s.pinnedSettingsEpoch = ""
			s.pinnedSettingsRevision = 0
		}
	}
	if s.workspace != nil && snapshot.ServerEpoch == s.serverEpoch {
		if snapshot.WorkspaceRevision < s.workspace.WorkspaceRevision {
			return SnapshotStale
		}
		if snapshot.WorkspaceRevision == s.workspace.WorkspaceRevision {
			if sameWorkspaceContent(*s.workspace, snapshot) {
				if requestGeneration == s.recoveryGeneration {
					s.recoveryGeneration = 0
				}
				return SnapshotDuplicate
			}
			return SnapshotInvalid
		}
	}
	changedEpoch := s.workspace != nil && snapshot.ServerEpoch != s.serverEpoch
	previousScope := forgeSearchScopeForWorkspace(s.workspace)
	previousScopeToken := ""
	if s.workspace != nil {
		previousScopeToken = s.workspace.RegistryScopeToken
	}
	copy := cloneWorkspace(snapshot)
	if s.workspace != nil && copy.RegistryScopeToken == "" && forgeSearchScopeForWorkspace(&copy) == previousScope {
		// Older workspace events do not carry the Registry admission proof. Keep
		// the current proof when those events leave the authoritative scope alone.
		copy.RegistryScopeToken = previousScopeToken
	}
	if s.workspace == nil || changedEpoch || forgeSearchScopeForWorkspace(&copy) != previousScope || copy.RegistryScopeToken != previousScopeToken {
		s.registryScopeGeneration++
	}
	s.workspace = &copy
	s.serverEpoch = snapshot.ServerEpoch
	if changedEpoch {
		s.serverCursor = 0
		s.pinnedSettings = nil
		s.pinnedSettingsEpoch = ""
		s.pinnedSettingsRevision = 0
	}
	if requestGeneration == s.recoveryGeneration {
		s.recoveryGeneration = 0
	}
	return SnapshotApplied
}

func sameWorkspaceContent(a, b models.LibraryWorkspace) bool {
	left, leftErr := json.Marshal(a)
	right, rightErr := json.Marshal(b)
	return leftErr == nil && rightErr == nil && bytes.Equal(left, right)
}

func cloneWorkspace(value models.LibraryWorkspace) models.LibraryWorkspace {
	data, _ := json.Marshal(value)
	var copy models.LibraryWorkspace
	_ = json.Unmarshal(data, &copy)
	return copy
}

func validSessionCheckpoint(checkpoint *models.LibraryCheckpoint) bool {
	return checkpoint != nil && checkpoint.Epoch != "" && checkpoint.VersionedWorkspace.ServerEpoch == checkpoint.Epoch && checkpoint.VersionedWorkspace.WorkspaceRevision > 0
}

func (s *SessionState) Workspace() *models.LibraryWorkspace {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workspace == nil {
		return nil
	}
	copy := cloneWorkspace(*s.workspace)
	return &copy
}

func (s *SessionState) registryScopeSnapshot() (*models.LibraryWorkspace, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workspace == nil {
		return nil, s.registryScopeGeneration
	}
	copy := cloneWorkspace(*s.workspace)
	return &copy, s.registryScopeGeneration
}

// ReconcileSettings updates the settings in the cached versioned workspace
// after settings are saved. It does not change the server-owned workspace
// revision. It returns false until a workspace snapshot is available.
func (s *SessionState) ReconcileSettings(settings config.AppSettings) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workspace == nil {
		return false
	}
	previousScope := forgeSearchScopeForWorkspace(s.workspace)
	s.workspace.Settings = settings
	if forgeSearchScopeForWorkspace(s.workspace) != previousScope {
		s.registryScopeGeneration++
	}
	if s.pinnedSettings != nil {
		copy := settings
		s.pinnedSettings = &copy
	}
	return true
}

// Appearance is presentation state. Do not replace the current workspace or
// its authoritative Registry scope with settings from an appearance response.
func (s *SessionState) reconcileAppearance(generation uint64, settings config.AppSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workspace == nil || generation != s.generation {
		return
	}
	s.workspace.Settings.Theme = settings.Theme
	s.workspace.Settings.AccentColor = settings.AccentColor
	s.workspace.Settings.WindowBackdrop = settings.WindowBackdrop
	if s.pinnedSettings != nil {
		s.pinnedSettings.Theme = settings.Theme
		s.pinnedSettings.AccentColor = settings.AccentColor
		s.pinnedSettings.WindowBackdrop = settings.WindowBackdrop
	}
}

// ApplySettingsSnapshot installs the authoritative versioned workspace returned
// after a settings save, then pins its settings against delayed older events.
func (s *SessionState) ApplySettingsSnapshot(generation uint64, snapshot models.LibraryWorkspace) SnapshotResult {
	s.mu.Lock()
	settings := snapshot.Settings
	s.pinnedSettings = &settings
	s.pinnedSettingsEpoch = snapshot.ServerEpoch
	s.pinnedSettingsRevision = snapshot.WorkspaceRevision
	s.mu.Unlock()
	result := s.ApplyWorkspaceSnapshot(generation, snapshot)
	if result != SnapshotApplied && result != SnapshotDuplicate {
		s.mu.Lock()
		s.pinnedSettings = nil
		s.pinnedSettingsEpoch = ""
		s.pinnedSettingsRevision = 0
		s.mu.Unlock()
	}
	return result
}

// ApplyRecoveryWorkspaceSnapshot installs the checkpoint but keeps task
// admission fenced until replay and reset publication have completed.
func (s *SessionState) ApplyRecoveryWorkspaceSnapshot(generation uint64, snapshot models.LibraryWorkspace) SnapshotResult {
	s.dispatchFence.Lock()
	defer s.dispatchFence.Unlock()
	result := s.ApplyWorkspaceSnapshot(generation, snapshot)
	if result == SnapshotApplied || result == SnapshotDuplicate {
		s.mu.Lock()
		s.recoveryGeneration = generation
		s.mu.Unlock()
	}
	return result
}
