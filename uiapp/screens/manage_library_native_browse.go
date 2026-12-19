package screens

import (
	"context"
	"errors"
	"log"

	"github.com/martes/modkeeper/uiapp/locales"
)

func (s *ManageLibraryState) browseNativeDirectory(refresh func()) {
	s.mu.Lock()
	if s.BrowseLoading {
		s.mu.Unlock()
		return
	}
	s.BrowseLoading = true
	s.BrowseError = ""
	s.browseRequest++
	request := s.browseRequest
	ctx, cancel := context.WithCancel(context.Background())
	s.cancelNativeBrowse = cancel
	s.mu.Unlock()
	s.SelectDirectory(ctx, func(selected string, err error) {
		s.mu.Lock()
		if request != s.browseRequest || !s.BrowseLoading {
			s.mu.Unlock()
			return
		}
		s.BrowseLoading = false
		s.cancelNativeBrowse = nil
		cancel()
		switch {
		case errors.Is(err, context.Canceled):
			// The window is gone. Do not redraw or apply a late selection.
			s.mu.Unlock()
			return
		case err != nil:
			log.Printf("modkeeper: select directory: %v", err)
			s.BrowseError = locales.LibraryManageNativeBrowseFailed()
		case selected != "":
			s.GameRoot = selected
		}
		s.mu.Unlock()
		refresh()
	})
}

// CancelNativeBrowse discards any result belonging to the dismissed Manage dialog.
func (s *ManageLibraryState) CancelNativeBrowse() {
	s.mu.Lock()
	pending := s.cancelNativeBrowse != nil
	if pending {
		s.cancelNativeBrowse()
		s.cancelNativeBrowse = nil
		s.browseRequest++
		s.BrowseLoading = false
	}
	s.mu.Unlock()
	if pending {
		s.Refresh()
	}
}
