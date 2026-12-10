package screens

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/i18n"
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
	Idle               bool // Set by the host only after it confirms that no task is running.
	SupportsOpenPath   bool // Set by desktop hosts; browser/server hosts leave this false.
	NameDrafts         map[string]*string
	RuntimeDrafts      map[string]string
	MethodDrafts       map[string]string
	SelectDirectory    func(context.Context, func(string, error))
	BrowsePath         string
	browsePathDraft    string
	BrowseEntries      []uiapp.DirectoryEntry
	BrowseError        string
	BrowseLoading      bool
	browseRequest      uint64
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

// Close activates the selected saved tab. New and unreadable tabs never switch libraries.
func (s *ManageLibraryState) Close(b libraryManager, done func(error)) {
	s.CancelNativeBrowse()
	s.mu.Lock()
	profile, adding, complete := s.Profile, s.Adding, s.completionHook
	s.mu.Unlock()
	if adding || profile == "" {
		return
	}
	go func() {
		workspace, err := b.GetLibraryWorkspace()
		if err == nil && workspace != nil && (workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != profile) {
			for _, item := range workspace.Libraries {
				if item.Summary != nil && item.Summary.ID == profile {
					_, err = b.ActivateLibrary(models.ActivateLibraryInput{LibraryID: profile})
					if complete != nil {
						complete("activate", err)
					}
					break
				}
			}
		}
		if err != nil && done != nil {
			done(err)
		}
	}()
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
	wasOpen := *open
	ui.DialogBase(c, open, func(backdrop, panel ui.Element) {
		backdrop.FillWidth().FillHeight().Background(ui.RGBA(0, 0, 0, 0.4))
		surface := ui.Color{R: uint8(theme.Surface >> 24), G: uint8(theme.Surface >> 16), B: uint8(theme.Surface >> 8), A: 0xff}
		panel.Width(manageLibraryWidth(c)).MaxHeight(manageLibraryHeight(c)).MinHeight(134).Gap(16).Radius(theme.Radius).Background(surface).Border(1, ui.Color{R: uint8(theme.Border >> 24), G: uint8(theme.Border >> 16), B: uint8(theme.Border >> 8), A: uint8(theme.Border)}).Label("manage-library.dialog").Children(func() {
			scroll := ui.Scroll(c).Grow(1).FillWidth()
			scroll.Children(func() { ManageLibraryViewWithState(c, b, theme, state) })
			if ui.ButtonBase(c).Label("Close manage library").Tooltip("Close").Absolute().Right(8).Top(6).Size(32, 32).Center().Children(func() { ui.Text(c, "×") }).Clicked() {
				*open = false
			}
		})
	})
	if wasOpen && !*open {
		state.Close(b, nil)
	}
}

func ManageLibraryViewWithState(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := b.GetLibraryWorkspace()
	if err != nil {
		uiapp.MKEmptyState(c, theme, "Manage Library", err.Error())
		return
	}
	width, _ := c.Size()
	var entries []models.LibraryEntry
	var activeID string
	if w != nil {
		entries = w.Libraries
		if w.ActiveLibraryID != nil {
			activeID = *w.ActiveLibraryID
		}
	}
	browseEntries := make([]map[string]any, 0, len(s.BrowseEntries))
	for _, entry := range s.BrowseEntries {
		browseEntries = append(browseEntries, map[string]any{"name": entry.Name, "isDir": entry.IsDir})
	}
	uiapp.JourneyTrace("manage.state", map[string]any{
		"adding": s.Adding, "activeLibraryId": activeID,
		"browsePath": s.BrowsePath, "gameRoot": s.GameRoot,
		"name": s.Name, "browseLoading": s.BrowseLoading,
		"error": s.Error, "browseError": s.BrowseError,
		"browseEntries": browseEntries, "browseLayoutKey": s.browseLayoutKey(),
	})
	empty := len(entries) == 0
	headerTop, headerBottom := float32(20), float32(4)
	spacer := float32(0)
	if width >= 768 && !empty {
		headerTop = 24
	}
	if empty {
		headerTop, headerBottom = 20, 4
		spacer = 6
		if width < 700 {
			spacer = 17
		} else if width < 768 {
			spacer = 19
		}
	}
	header := ui.Column(c).FillWidth().Padding(headerTop, 24, headerBottom, 24)
	if width < 700 {
		header.AlignItems(ui.Center)
	}
	header.Children(func() {
		if width < 700 {
			ui.Text(c, "Manage Library").FontSize(theme.FontHeading).FontWeight(500).TextAlign(ui.Center)
			ui.Text(c, "Configure paths for your modding libraries.").FontSize(theme.FontBody).TextAlign(ui.Center)
		} else if width >= 768 {
			ui.Column(c).FillWidth().Gap(19).Children(func() {
				ui.Text(c, "Manage Library").FontSize(theme.FontHeading).FontWeight(500).TextColor(asColor(theme.Foreground))
				ui.Text(c, "Configure paths for your modding libraries.").FontSize(theme.FontBody).TextColor(asColor(theme.MutedForeground))
			})
		} else {
			uiapp.MKSectionHeader(c, theme, "Manage Library", "Configure paths for your modding libraries.")
		}
		if s.Error != "" {
			ui.Text(c, s.Error)
		}
	})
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
	controlsTop := float32(16)
	if empty {
		controlsTop += spacer
	}
	ui.Row(c).FillWidth().Padding(controlsTop, 24, 4, 24).Wrap().Gap(8).Role(ui.RoleTabList).Label("Libraries").Children(func() {
		for i, entry := range entries {
			name := "Unreadable library"
			if entry.Summary != nil {
				name = entry.Summary.Name
				if entry.Summary.ID == activeID {
					name += " · Active"
				}
			}
			button := ui.Button(c.Key(libraryProfileKey(entry)), name).Padding(4, 12).Height(32).MaxWidth(224).Tooltip(name).Label(strings.TrimSuffix(name, " · Active")).Role(ui.RoleTab).AccessSelected(!s.Adding && selected == i)
			if !s.Adding && selected == i {
				button.Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
			}
			if button.Clicked() {
				selected, s.Profile, s.Adding, s.ConfirmDelete = i, libraryProfileKey(entry), false, false
			}
		}
		add := libraryControl(c, "Add library", libraryAddIcon, s.Adding, false, false).Border(1, c.Theme().Border)
		uiapp.JourneyTraceElement("manage.add", add)
		if add.Clicked() {
			s.Adding, s.ConfirmDelete = true, false
		}
	})
	switch {
	case s.Adding:
		ui.Column(c).FillWidth().Gap(8).Padding(16, 24, 20, 24).Children(func() { manageLibraryCreate(c, b, theme, s) })
	case selected >= 0:
		entry := entries[selected]
		if entry.Summary != nil {
			manageLibraryDetails(c, b, theme, s, entry.Summary, entry.Summary.ID == activeID)
		} else if entry.Stub != nil {
			manageLibraryStub(c, b, theme, s, entry.Stub.Path)
		}
	}
}

func manageLibraryWidth(c *ui.Context) float32 {
	width, _ := c.Size()
	return min(1080, max(0, width-48))
}

func manageLibraryHeight(c *ui.Context) float32 {
	_, height := c.Size()
	return height * .88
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
	ui.Column(c).FillWidth().Padding(20, 24).Gap(12).Children(func() {
		uiapp.MKPanel(c, theme, func() {
			ui.Text(c, "Path unreachable").Bold()
			ui.Text(c, path).SingleLine().Tooltip(path)
		})
		ui.Text(c, "This registered library could not be read. It can only be removed from the list.")
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			if ui.Button(c, "Remove entry").Label("Remove entry " + path).Clicked() {
				asyncManageLibraryAction(c, s, "delete-stub", func() error {
					_, err := b.DeleteLibrary(models.DeleteLibraryInput{LibraryID: path, DeleteFiles: false})
					return err
				})
			}
		})
	})
}

var (
	manageCopyIcon   = libraryIcon(`<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>`)
	manageFolderIcon = libraryIcon(`<path d="M4 18V6a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v2M4 18l3-8h15l-3 8z"/>`)
)

func manageLibraryPath(c *ui.Context, b libraryManager, s *ManageLibraryState, label, kind, path, name string) {
	ui.Row(c).FillWidth().MinWidth(0).Height(36).Padding(2, 12).Gap(8).AlignItems(ui.Center).Radius(6).Background(c.Theme().SurfaceHover).Border(1, c.Theme().Border).Children(func() {
		ui.Text(c, label).FontSize(12).Shrink(0)
		ui.Text(c, path).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).Tooltip(path)
		if libraryControl(c, "Copy "+kind+" path "+name, manageCopyIcon, false, false, false).Size(26, 26).Clicked() {
			c.WriteClipboard(path)
		}
		if s.SupportsOpenPath && libraryControl(c, "Open "+kind+" path "+name, manageFolderIcon, false, false, false).Size(26, 26).Clicked() {
			asyncManageLibraryAction(c, s, "open-path", func() error { return b.OpenPath(path) })
		}
	})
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
		return i18n.T("error.libraryBusy")
	}
	return err.Error()
}
