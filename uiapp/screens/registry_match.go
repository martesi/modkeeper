package screens

import (
	"context"
	"errors"
	"sync"

	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
)

// SetMatchCompletionHookForTesting observes completion after the real match
// command returns and the Registry view invalidates. It is unset in production.
func (s *RegistryState) SetMatchCompletionHookForTesting(hook func(error)) {
	s.mu.Lock()
	s.matchCompletionHookForTesting = hook
	s.mu.Unlock()
}

func (s *RegistryState) beginAsyncWork() func() {
	s.asyncMu.Lock()
	if s.asyncCount == 0 {
		s.asyncIdle = make(chan struct{})
	}
	s.asyncCount++
	s.asyncMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			s.asyncMu.Lock()
			s.asyncCount--
			if s.asyncCount == 0 {
				close(s.asyncIdle)
			}
			s.asyncMu.Unlock()
		})
	}
}

// WaitForAsyncWorkForTesting waits for all Registry requests and actions that
// have started. Call it after the tester stops driving the view.
func (s *RegistryState) WaitForAsyncWorkForTesting(ctx context.Context) error {
	for {
		s.asyncMu.Lock()
		if s.asyncCount == 0 {
			s.asyncMu.Unlock()
			return nil
		}
		idle := s.asyncIdle
		s.asyncMu.Unlock()
		select {
		case <-idle:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Confirm keeps a popover's selection bound to the version and active library
// it was opened for, even if Registry data changed before the click.
func (s *RegistryState) confirmRegistryLocalMatch(installedID string, rendered models.ForgeVersion, opened *models.LibraryWorkspace) {
	if s.Backend == nil || opened == nil || opened.ActiveLibraryID == nil || s.SelectedItem == nil ||
		s.SelectedItem.ID != rendered.ItemID || s.SelectedItem.Kind != rendered.Kind || s.Versions == nil {
		return
	}
	expectedEndpoint := forge.EffectiveEndpoint(opened.Settings.ForgeEndpoint)
	current, _, _, err := registryWorkspaceSnapshot(s.Backend)
	if err != nil || current == nil || current.ActiveLibraryID == nil ||
		*current.ActiveLibraryID != *opened.ActiveLibraryID || forge.EffectiveEndpoint(current.Settings.ForgeEndpoint) != expectedEndpoint {
		return
	}
	for _, mod := range current.ModsByLibraryID[*current.ActiveLibraryID] {
		if mod.ID != installedID {
			continue
		}
		for _, v := range s.Versions.Versions {
			if v.ID == rendered.ID && v.ItemID == rendered.ItemID && v.Kind == rendered.Kind && v.Version == rendered.Version {
				s.matchLocal(installedID, v, current, expectedEndpoint)
				return
			}
		}
		return
	}
}

func (s *RegistryState) matchLocal(installedID string, v models.ForgeVersion, workspace *models.LibraryWorkspace, expectedEndpoint string) {
	if !s.canInstall(v, workspace) || s.SelectedItem == nil {
		return
	}
	id := *workspace.ActiveLibraryID
	item := *s.SelectedItem
	input := forge.ForgeMatchInstalledModInput{
		LibraryID: id, InstalledModID: installedID, Kind: item.Kind,
		ItemID: uint64(item.ID), VersionID: uint64(v.ID), ExpectedForgeEndpoint: expectedEndpoint,
	}
	s.matchDurabilityWarning = nil
	done := s.beginAsyncWork()
	go s.matchLocalAsync(input, s.openGeneration, done)
}

func (s *RegistryState) matchLocalAsync(input forge.ForgeMatchInstalledModInput, generation uint64, done func()) {
	defer done()
	_, err := s.Backend.ForgeMatchInstalledMod(input)
	s.mu.Lock()
	var coded *models.Error
	if errors.As(err, &coded) && coded.Code == models.ForgeMatchDurabilityUnconfirmed {
		if s.openGeneration == generation {
			s.matchDurabilityWarning = &generation
			s.Error = ""
		}
	} else if err != nil {
		s.Error = err.Error()
	} else {
		s.Error = ""
	}
	hook := s.matchCompletionHookForTesting
	s.mu.Unlock()
	s.Refresh()
	if hook != nil {
		hook(err)
	}
}
