package screens

import (
	"context"
	"errors"
	"log"

	"github.com/martes/modkeeper/uiapp/locales"
)

// The caller holds s.mu and the chooser must complete after this frame.
func (s *ManageLibraryState) browseNativeDirectory(invalidate func()) {
	if s.BrowseLoading {
		return
	}
	s.BrowseLoading = true
	s.BrowseError = ""
	s.browseRequest++
	request := s.browseRequest
	ctx, cancel := context.WithCancel(context.Background())
	s.cancelNativeBrowse = cancel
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
		invalidate()
	})
}

// CancelNativeBrowse discards any result belonging to the dismissed Manage dialog.
func (s *ManageLibraryState) CancelNativeBrowse() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelNativeBrowse != nil {
		s.cancelNativeBrowse()
		s.cancelNativeBrowse = nil
		s.browseRequest++
		s.BrowseLoading = false
	}
}
