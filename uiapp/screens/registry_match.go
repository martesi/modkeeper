package screens

import (
	"context"
	"sync"

	"github.com/egoist/mygo/ui"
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

func (s *RegistryState) matchLocal(c *ui.Context, installedID string, v models.ForgeVersion, workspace *models.LibraryWorkspace) {
	if !s.canInstall(v, workspace) || s.SelectedItem == nil {
		return
	}
	id := *workspace.ActiveLibraryID
	item := *s.SelectedItem
	input := forge.ForgeMatchInstalledModInput{LibraryID: id, InstalledModID: installedID, Kind: item.Kind, ItemID: uint64(item.ID), VersionID: uint64(v.ID)}
	done := s.beginAsyncWork()
	go s.matchLocalAsync(c, input, done)
}

func (s *RegistryState) matchLocalAsync(c *ui.Context, input forge.ForgeMatchInstalledModInput, done func()) {
	defer done()
	_, err := s.Backend.ForgeMatchInstalledMod(input)
	s.mu.Lock()
	if err != nil {
		s.Error = err.Error()
	} else {
		s.Error = ""
	}
	hook := s.matchCompletionHookForTesting
	s.mu.Unlock()
	c.Invalidate()
	if hook != nil {
		hook(err)
	}
}
