package screens

// These opt-in observers let native UI tests own async wrapper lifetimes.
// Normal application state leaves them nil, so wrapper behavior stays unchanged.
// Installed callbacks run on worker goroutines and must be concurrency-safe.

// SetAsyncCompletionHookForTesting installs an opt-in observer for Manage UI
// wrappers. It is nil by default.
func (s *ManageLibraryState) SetAsyncCompletionHookForTesting(hook func(string, error)) {
	s.mu.Lock()
	s.completionHook = hook
	s.mu.Unlock()
}

func (s *ManageLibraryState) notifyAsyncCompletionForTesting(operation string, err error) {
	s.mu.Lock()
	hook := s.completionHook
	s.mu.Unlock()
	if hook != nil {
		hook(operation, err)
	}
}

// SetAsyncCompletionHookForTesting installs an opt-in observer for Library UI
// wrappers. It is nil by default.
func (s *LibraryState) SetAsyncCompletionHookForTesting(hook func(string, error)) {
	s.mu.Lock()
	s.completionHook = hook
	s.mu.Unlock()
}

func (s *LibraryState) notifyAsyncCompletionForTesting(operation string, err error) {
	s.mu.Lock()
	hook := s.completionHook
	s.mu.Unlock()
	if hook != nil {
		hook(operation, err)
	}
}

// SetAsyncCompletionHookForTesting installs an opt-in observer for settings
// save wrappers. It is nil by default.
func (s *Settings) SetAsyncCompletionHookForTesting(hook func(error)) {
	s.mu.Lock()
	s.completionHook = hook
	s.mu.Unlock()
}

func (s *Settings) notifyAsyncCompletionForTesting(err error) {
	s.mu.Lock()
	hook := s.completionHook
	s.mu.Unlock()
	if hook != nil {
		hook(err)
	}
}
