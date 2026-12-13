package screens

import (
	"context"
	"errors"
	"log"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

type libraryManager interface {
	libraryReader
	CreateLibrary(models.CreateLibraryInput) (*models.LibraryWorkspace, error)
	ActivateLibrary(models.ActivateLibraryInput) (*models.LibraryWorkspace, error)
	RenameLibrary(models.RenameLibraryInput) (*models.LibraryWorkspace, error)
	DeleteLibrary(models.DeleteLibraryInput) (*models.LibraryWorkspace, error)
	SetDeploymentPolicy(models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error)
	RebuildLibraryCache(models.RebuildLibraryCacheInput) (*models.OperationAccepted, error)
	OpenPath(string) error
}
type ManageLibraryState struct {
	GameRoot, Name     string
	DeleteFiles        bool
	ConfirmDelete      bool
	restoreDeleteFocus bool
	Selected           string
	Profile            string
	Adding             bool
	Busy               bool
	saving             bool
	activating         bool
	activationError    string
	Idle               bool // Set by the host only after it confirms that no task is running.
	SupportsOpenPath   bool // Set by desktop hosts; browser/server hosts leave this false.
	NameDrafts         map[string]*string
	RuntimeDrafts      map[string]string
	MethodDrafts       map[string]string
	savedSettings      map[string]librarySettingsSnapshot
	SelectDirectory    func(context.Context, func(string, error))
	BrowsePath         string
	browsePathDraft    string
	browseSelection    *[2]int
	webPathDraft       *string
	webBrowseOpen      bool
	BrowseEntries      []uiapp.DirectoryEntry
	BrowseError        string
	BrowseLoading      bool
	browseRequest      uint64
	cancelWebRead      context.CancelFunc
	cancelNativeBrowse context.CancelFunc
	Error              string
	completionHook     func(string, error)
	mu                 sync.Mutex
	refresh            func()
	refreshStatus      func()
}

func NewManageLibraryState() *ManageLibraryState { return &ManageLibraryState{} }

func (s *ManageLibraryState) Open() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.DeleteFiles = false
	s.ConfirmDelete = false
	s.restoreDeleteFocus = false
	s.Selected = ""
	s.Profile = ""
	s.Adding = false
}

// Close cancels directory reads. A switch that has started continues.
func (s *ManageLibraryState) Close() {
	s.CancelNativeBrowse()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeWebBrowse()
}

// ManageLibraryView exposes durable library controls only. Tool configuration is intentionally absent.
func ManageLibraryView(b libraryManager, theme uiapp.Theme) {
	ManageLibraryViewWithState(b, theme, NewManageLibraryState())
}

// ManageLibraryDialog uses MyGo's unpainted dialog contract: DialogBase keeps
// the shade, focus trap, outside press and Escape, while the panel we style is
// the only frame around the content. Its caller must call state.Open only on
// the false-to-true transition; that resets the destructive file choice.
func ManageLibraryDialog(b libraryManager, theme uiapp.Theme, open *bool, state *ManageLibraryState) {
	shown := ui.NewSignal(*open)
	manageLibraryDialog(b, theme, shown, state)
	ui.Watch(shown.Get, func(value, _ bool) { *open = value })
}

func manageLibraryDialog(b libraryManager, theme uiapp.Theme, shown *ui.Signal[bool], state *ManageLibraryState) {
	messages := locales.In(ui.Current().Locale())
	ui.DialogBase(shown, func(backdrop, panel ui.Element) {
		uiapp.MKLibraryModalPanel(backdrop, panel, theme, messages.LibraryManageDialogA11y()).Children(func() {
			ManageLibraryViewWithState(b, theme, state)
			uiapp.MKLibraryModalClose(messages.LibraryManageClose(), false).OnClick(func() { shown.Set(false) })
		})
	})
	ui.Watch(shown.Get, func(value, previous bool) {
		if previous && !value {
			state.Close()
		}
	})
	ui.Show(func() bool { return !shown.Get() }, state.ViewActivationStatus)
}

func ManageLibraryViewWithState(b libraryManager, theme uiapp.Theme, s *ManageLibraryState) {
	c := ui.Current()
	revision := ui.NewSignal(uint64(0))
	s.mu.Lock()
	s.refresh = func() { c.Post(func() { revision.Set(revision.Peek() + 1) }) }
	s.mu.Unlock()
	ui.OnCleanup(func() {
		s.mu.Lock()
		s.refresh = nil
		s.mu.Unlock()
	})
	ui.Dynamic(func() {
		_ = revision.Get()
		manageLibraryContent(b, theme, s)
	})
}

// Refresh schedules a new view snapshot without doing work on a backend goroutine.
func (s *ManageLibraryState) Refresh() {
	s.mu.Lock()
	refresh, refreshStatus := s.refresh, s.refreshStatus
	s.mu.Unlock()
	if refresh != nil {
		refresh()
	}
	if refreshStatus != nil {
		refreshStatus()
	}
}

func manageLibraryContent(b libraryManager, theme uiapp.Theme, s *ManageLibraryState) {
	c := ui.Current()
	messages := locales.In(c.Locale())
	w, err := b.GetLibraryWorkspace()
	if err != nil {
		uiapp.MKEmptyState(theme, messages.LibraryManageDialogTitle(), messages.LibraryManageOpenFailed(err.Error()))
		return
	}
	var entries []models.LibraryEntry
	var activeID string
	if w != nil {
		entries = w.Libraries
		if w.ActiveLibraryID != nil {
			activeID = *w.ActiveLibraryID
		}
	}
	s.mu.Lock()
	s.syncLibrarySettings(entries)
	adding := s.Adding || len(entries) == 0
	libraryModalHeader(messages.LibraryManageDialogTitle(), messages.LibraryManageDialogDescription())
	s.activationStatus()
	if s.Error != "" {
		ui.Text(s.Error).Style(style.Width(style.Fill), style.Padding(8, libraryModalInset), style.TextColor(style.Palette.Danger))
	}
	selected := -1
	for i, entry := range entries {
		if libraryProfileKey(entry) == s.Profile {
			selected = i
			break
		}
		if selected == -1 || libraryProfileKey(entry) == activeID {
			selected = i
		}
	}

	s.mu.Unlock()
	if adding {
		selected = len(entries)
	}

	// Keep the native tab list mounted so arrow keys can move focus without
	// rebuilding the focused tab. Previewing a profile never calls Activate.
	choice := ui.NewSignal(selected)
	tabs := ui.TabsBase(choice)
	tabs.List.Label(messages.LibraryManageLibraries()).Style(
		style.Width(style.Fill), style.Padding(10, libraryModalInset, 0, libraryModalInset),
		style.Wrap(true), style.Gap(4), style.Background(style.Palette.Text.Alpha(.015)),
		style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0),
	).OnChange(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		i := choice.Peek()
		s.Adding, s.ConfirmDelete = i == len(entries), false
		if !s.Adding {
			if s.webBrowseOpen {
				s.closeWebBrowse()
			}
			s.Profile = libraryProfileKey(entries[i])
		}
	}).Children(func() {
		for i, entry := range entries {
			name := messages.LibraryManageUnreadable()
			if entry.Summary != nil {
				name = entry.Summary.Name
			}
			manageLibraryTab(tabs.Tab(), name, func() bool { return choice.Get() == i }, entry.Summary != nil && entry.Summary.ID == activeID)
		}
		add := manageLibraryTab(tabs.Tab(), messages.LibraryManageNewTab(), func() bool { return choice.Get() == len(entries) }, false).
			Label(messages.LibraryManageAddLibraryTab())
		uiapp.JourneyTraceElement("manage.add", add)
	})
	ui.DynamicOn(choice.Get, func(i int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		adding := i == len(entries)
		browseEntries := make([]map[string]any, 0, len(s.BrowseEntries))
		for _, entry := range s.BrowseEntries {
			browseEntries = append(browseEntries, map[string]any{"name": entry.Name, "isDir": entry.IsDir})
		}
		uiapp.JourneyTrace("manage.state", map[string]any{
			"adding": adding, "activeLibraryId": activeID,
			"browsePath": s.BrowsePath, "gameRoot": s.GameRoot,
			"name": s.Name, "browseLoading": s.BrowseLoading,
			"error": s.Error, "browseError": s.BrowseError,
			"browseEntries": browseEntries, "browseLayoutKey": s.browseLayoutKey(),
		})
		if adding {
			manageLibraryCreate(b, theme, s)
			return
		}
		entry := entries[i]
		if entry.Summary != nil {
			manageLibraryDetails(b, s, entry.Summary, entry.Summary.ID == activeID, s.hasUnsavedSettings(entries, activeID))
		} else if entry.Stub != nil {
			manageLibraryStub(b, theme, s, entry.Stub.Path)
		}
	})
}

// ViewActivationStatus shows the result of a switch outside the dialog.
func (s *ManageLibraryState) ViewActivationStatus() {
	c := ui.Current()
	revision := ui.NewSignal(uint64(0))
	s.mu.Lock()
	s.refreshStatus = func() { c.Post(func() { revision.Set(revision.Peek() + 1) }) }
	s.mu.Unlock()
	ui.OnCleanup(func() {
		s.mu.Lock()
		s.refreshStatus = nil
		s.mu.Unlock()
	})
	ui.Dynamic(func() {
		_ = revision.Get()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.activationStatus()
	})
}

func (s *ManageLibraryState) activationStatus() {
	c := ui.Current()
	switch {
	case s.activating:
		ui.Row().Style(style.Width(style.Fill), style.Padding(8, libraryModalInset), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Spinner().Style(style.Width(14), style.Height(14))
			ui.Text(locales.In(c.Locale()).LibraryManageLoadingLibrary())
		})
	case s.activationError != "":
		ui.Text(s.activationError).Style(style.Width(style.Fill), style.Padding(8, libraryModalInset), style.TextColor(style.Palette.Danger))
	}
}

func (s *ManageLibraryState) activateLibrary(b libraryManager, id string) {
	s.mu.Lock()
	if s.activating {
		s.mu.Unlock()
		return
	}
	s.activating, s.activationError = true, ""
	s.mu.Unlock()
	s.Refresh()
	go func() {
		_, err := b.ActivateLibrary(models.ActivateLibraryInput{LibraryID: id})
		s.mu.Lock()
		s.activating = false
		if err != nil {
			log.Printf("manage library: activate: %v", err)
			s.activationError = manageLibraryActionMessage(err)
		}
		s.mu.Unlock()
		s.Refresh()
		s.notifyAsyncCompletionForTesting("activate", err)
	}()
}

func manageLibraryBody() ui.Element {
	c := ui.Current()
	return ui.ScrollView().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Label(locales.In(c.Locale()).LibraryManageFormA11y())
}

func manageLibraryTab(tab ui.Element, name string, selected func() bool, active bool) ui.Element {
	c := ui.Current()
	tab.Label(name).AccessSelected(selected).Style(
		style.Height(32), style.MaxWidth(224), style.Padding(4, 14), style.Radius(6),
		style.Dynamic(func() style.Attr {
			if selected() {
				return style.Of(style.Background(style.Palette.Surface), style.BorderWidth(1, 1, 0, 1), style.BorderColor(style.Palette.Border))
			}
			return style.Hover(style.Background(style.Palette.SurfaceHover))
		}),
	)
	palette := func() style.Color {
		if selected() {
			return style.Palette.Accent
		}
		return style.Palette.TextMuted
	}
	if active {
		tab.Description(locales.In(c.Locale()).LibraryManageActiveLibrary())
	}
	tab.Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			if active {
				ui.Icon(manageActiveLibraryIcon).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(style.Palette.Accent))
			}
			ui.Text(name).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.TextColor(palette)).TooltipTruncated()
		})
	})
	return tab
}

func libraryProfileKey(entry models.LibraryEntry) string {
	if entry.Summary != nil {
		return entry.Summary.ID
	}
	if entry.Stub != nil {
		return entry.Stub.Path
	}
	return ""
}

func manageLibraryStub(b libraryManager, theme uiapp.Theme, s *ManageLibraryState, path string) {
	c := ui.Current()
	messages := locales.In(c.Locale())
	manageLibraryBody().Style(style.Padding(libraryModalInset), style.Gap(12)).Children(func() {
		uiapp.MKPanel(theme, func() {
			ui.Text(messages.LibraryManagePathUnreachable()).Style(style.FontWeight(style.Bold))
			ui.Text(path).Style(style.SingleLine(true)).Tooltip(path)
		})
		ui.Text(messages.LibraryManageUnreadableDescription())
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
			ui.Button(messages.LibraryManageRemoveEntry()).Label(messages.LibraryManageRemoveEntryPath(path)).OnClick(func() {
				asyncManageLibraryAction(s, "delete-stub", func() error {
					_, err := b.DeleteLibrary(models.DeleteLibraryInput{LibraryID: path, DeleteFiles: false})
					return err
				})
			})
		})
	})
}

var (
	manageActiveLibraryIcon = libraryIcon(`<path d="m5 12 4 4L19 6"/>`)
	manageCopyIcon          = libraryIcon(`<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>`)
	manageFolderIcon        = libraryIcon(`<path d="M4 18V6a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v2M4 18l3-8h15l-3 8z"/>`)
)

func manageLibraryPaths(fields func()) {
	c := ui.Current()
	ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		ui.Text(locales.In(c.Locale()).LibraryManagePathsSection()).Style(style.FontSize(12), style.FontWeight(600))
		fields()
	})
}

func manageLibraryPath(b libraryManager, s *ManageLibraryState, label, copyLabel, openLabel, path string) {
	c := ui.Current()
	ui.Field(label, func() {
		ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Height(36), style.Padding(1, 4, 1, 12), style.Gap(8), style.Align(style.Center), style.Radius(6), style.Background(style.Palette.
			SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.
			Border)).Children(func() {
			ui.Text(path).Style(style.Font("monospace"), style.FontSize(12), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0)).Tooltip(path)
			if copyLabel != "" {
				libraryControl(copyLabel, manageCopyIcon, false, false, false).OnClick(func() { c.WriteClipboard(path) })
			}
			if openLabel != "" && s.SupportsOpenPath {
				libraryControl(openLabel, manageFolderIcon, false, false, false).OnClick(func() {
					asyncManageLibraryAction(s, "open-path", func() error { return b.OpenPath(path) })
				})
			}
		})
	}).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(4))
}

func asyncManageLibraryAction(s *ManageLibraryState, operation string, action func() error) {
	go func() {
		err := action()
		if err != nil {
			log.Printf("manage library action failed: %v", err)
		}
		s.mu.Lock()
		if err != nil {
			s.Error = manageLibraryActionMessage(err)
		} else {
			s.Error = ""
		}
		s.mu.Unlock()
		s.Refresh()
		s.notifyAsyncCompletionForTesting(operation, err)
	}()
}

func manageLibraryActionMessage(err error) string {
	var coded *models.Error
	if errors.As(err, &coded) && coded.Code == models.LibraryBusy {
		return locales.ErrorLibraryBusy()
	}
	return locales.LibraryManageActionFailed(err.Error())
}
