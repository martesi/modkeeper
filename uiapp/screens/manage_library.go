package screens

import (
	"context"
	"errors"
	"log"
	"sync"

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
}

func NewManageLibraryState() *ManageLibraryState { return &ManageLibraryState{} }

func (s *ManageLibraryState) Open() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.DeleteFiles = false
	s.ConfirmDelete = false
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
func ManageLibraryView(c *ui.Context, b libraryManager, theme uiapp.Theme) {
	ManageLibraryViewWithState(c, b, theme, NewManageLibraryState())
}

// ManageLibraryDialog uses MyGo's unpainted dialog contract: DialogBase keeps
// the shade, focus trap, outside press and Escape, while the panel we style is
// the only frame around the content. Its caller must call state.Open only on
// the false-to-true transition; that resets the destructive file choice.
func ManageLibraryDialog(c *ui.Context, b libraryManager, theme uiapp.Theme, open *bool, state *ManageLibraryState) {
	messages := locales.In(c.Locale())
	wasOpen := *open
	ui.DialogBase(c, open, func(backdrop, panel ui.Element) {
		uiapp.MKLibraryModalPanel(c, backdrop, panel, theme, locales.In(c.Locale()).LibraryManageDialogA11y()).Children(func() {
			ManageLibraryViewWithState(c, b, theme, state)
			if uiapp.MKLibraryModalClose(c, messages.LibraryManageClose(), false).Clicked() {
				*open = false
			}
		})
	})
	if wasOpen && !*open {
		state.Close()
	}
	if !*open {
		state.ViewActivationStatus(c)
	}
}

func ManageLibraryViewWithState(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState) {
	messages := locales.In(c.Locale())
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := b.GetLibraryWorkspace()
	if err != nil {
		uiapp.MKEmptyState(c, theme, messages.LibraryManageDialogTitle(), messages.LibraryManageOpenFailed(err.Error()))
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
	s.syncLibrarySettings(entries)
	adding := s.Adding || len(entries) == 0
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
	libraryModalHeader(c, messages.LibraryManageDialogTitle(), messages.LibraryManageDialogDescription())
	s.activationStatus(c)
	if s.Error != "" {
		ui.Text(c, s.Error).FillWidth().Padding(8, libraryModalInset).TextColor(c.Theme().Danger)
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
	chrome := c.Theme()
	ui.Row(c).FillWidth().Shrink(0).Padding(10, libraryModalInset, 0, libraryModalInset).Wrap().Gap(4).
		Background(chrome.Text.Alpha(.015)).BorderWidth(0, 0, 1, 0).BorderColor(chrome.Border).
		Role(ui.RoleTabList).Label(messages.LibraryManageLibraries()).Children(func() {
		for i, entry := range entries {
			name := messages.LibraryManageUnreadable()
			if entry.Summary != nil {
				name = entry.Summary.Name
			}
			button := manageLibraryTab(c.Key(libraryProfileKey(entry)), name, !adding && selected == i, entry.Summary != nil && entry.Summary.ID == activeID).
				Role(ui.RoleTab).AccessSelected(!adding && selected == i)
			if button.Clicked() {
				if s.webBrowseOpen {
					s.closeWebBrowse()
				}
				selected, s.Profile, s.Adding, s.ConfirmDelete = i, libraryProfileKey(entry), false, false
				adding = false
			}
		}
		add := manageLibraryTab(c, messages.LibraryManageNewTab(), adding, false).
			Role(ui.RoleTab).AccessSelected(adding).Label(messages.LibraryManageAddLibraryTab())
		uiapp.JourneyTraceElement("manage.add", add)
		if add.Clicked() {
			s.Adding, s.ConfirmDelete = true, false
			adding = true
		}
	})
	switch {
	case adding:
		manageLibraryCreate(c, b, theme, s)
	case selected >= 0:
		entry := entries[selected]
		if entry.Summary != nil {
			manageLibraryDetails(c, b, s, entry.Summary, entry.Summary.ID == activeID, s.hasUnsavedSettings(entries, activeID))
		} else if entry.Stub != nil {
			manageLibraryStub(c, b, theme, s, entry.Stub.Path)
		}
	}
}

// ViewActivationStatus shows the result of a switch outside the dialog.
func (s *ManageLibraryState) ViewActivationStatus(c *ui.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activationStatus(c)
}

func (s *ManageLibraryState) activationStatus(c *ui.Context) {
	switch {
	case s.activating:
		ui.Row(c).FillWidth().Padding(8, libraryModalInset).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(14, 14)
			ui.Text(c, locales.In(c.Locale()).LibraryManageLoadingLibrary())
		})
	case s.activationError != "":
		ui.Text(c, s.activationError).FillWidth().Padding(8, libraryModalInset).TextColor(c.Theme().Danger)
	}
}

// activateLibrary starts a switch while the caller holds s.mu.
func (s *ManageLibraryState) activateLibrary(c *ui.Context, b libraryManager, id string) {
	if s.activating {
		return
	}
	s.activating, s.activationError = true, ""
	go func() {
		_, err := b.ActivateLibrary(models.ActivateLibraryInput{LibraryID: id})
		s.mu.Lock()
		s.activating = false
		if err != nil {
			log.Printf("manage library: activate: %v", err)
			s.activationError = manageLibraryActionMessage(err)
		}
		s.mu.Unlock()
		c.Invalidate()
		s.notifyAsyncCompletionForTesting("activate", err)
	}()
}

func manageLibraryBody(c *ui.Context) ui.Element {
	return ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label(locales.In(c.Locale()).LibraryManageFormA11y())
}

func manageLibraryTab(c *ui.Context, name string, selected, active bool) ui.Element {
	theme := c.Theme()
	tab := ui.ButtonBase(c).Label(name).Tooltip(name).Height(32).MaxWidth(224).Padding(4, 14).Radius(6).Selected(selected)
	palette := theme.TextMuted
	if selected {
		palette = theme.Accent
		tab.Background(theme.Surface).BorderWidth(1, 1, 0, 1).BorderColor(theme.Border)
	} else if tab.Hovered() {
		tab.Background(theme.SurfaceHover)
	}
	if active {
		tab.Description(locales.In(c.Locale()).LibraryManageActiveLibrary())
	}
	tab.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
			if active {
				ui.Icon(c, manageActiveLibraryIcon).Size(12, 12).Shrink(0).TextColor(theme.Accent)
			}
			ui.Text(c, name).FontSize(12).FontWeight(600).SingleLine().Ellipsis("…").MinWidth(0).TextColor(palette)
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

func manageLibraryStub(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState, path string) {
	messages := locales.In(c.Locale())
	manageLibraryBody(c.Key(path)).Padding(libraryModalInset).Gap(12).Children(func() {
		uiapp.MKPanel(c, theme, func() {
			ui.Text(c, messages.LibraryManagePathUnreachable()).Bold()
			ui.Text(c, path).SingleLine().Tooltip(path)
		})
		ui.Text(c, messages.LibraryManageUnreadableDescription())
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			if ui.Button(c, messages.LibraryManageRemoveEntry()).Label(messages.LibraryManageRemoveEntryPath(path)).Clicked() {
				asyncManageLibraryAction(c, s, "delete-stub", func() error {
					_, err := b.DeleteLibrary(models.DeleteLibraryInput{LibraryID: path, DeleteFiles: false})
					return err
				})
			}
		})
	})
}

var (
	manageActiveLibraryIcon = libraryIcon(`<path d="m5 12 4 4L19 6"/>`)
	manageCopyIcon          = libraryIcon(`<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>`)
	manageFolderIcon        = libraryIcon(`<path d="M4 18V6a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v2M4 18l3-8h15l-3 8z"/>`)
)

func manageLibraryPaths(c *ui.Context, fields func()) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, locales.In(c.Locale()).LibraryManagePathsSection()).FontSize(12).FontWeight(600)
		fields()
	})
}

func manageLibraryPath(c *ui.Context, b libraryManager, s *ManageLibraryState, label, copyLabel, openLabel, path string) {
	ui.Field(c, label, func() {
		ui.Row(c).FillWidth().MinWidth(0).Height(36).Padding(1, 4, 1, 12).Gap(8).AlignItems(ui.Center).
			Radius(6).Background(c.Theme().SurfaceHover).Border(1, c.Theme().Border).Children(func() {
			ui.Text(c, path).Font("monospace").FontSize(12).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).Tooltip(path)
			if copyLabel != "" && libraryControl(c, copyLabel, manageCopyIcon, false, false, false).Size(32, 32).Clicked() {
				c.WriteClipboard(path)
			}
			if openLabel != "" && s.SupportsOpenPath && libraryControl(c, openLabel, manageFolderIcon, false, false, false).Size(32, 32).Clicked() {
				asyncManageLibraryAction(c, s, "open-path", func() error { return b.OpenPath(path) })
			}
		})
	}).FillWidth().MinWidth(0).Gap(4)
}

func asyncLibraryAction(c *ui.Context, action func()) {
	go func() {
		action()
		c.Invalidate()
	}()
}

func asyncManageLibraryAction(c *ui.Context, s *ManageLibraryState, operation string, action func() error) {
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
		c.Invalidate()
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
