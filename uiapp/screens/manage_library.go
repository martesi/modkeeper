package screens

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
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
	GameRoot, Name   string
	DeleteFiles      bool
	ConfirmDelete    bool
	Selected         string
	Profile          string
	Adding           bool
	Busy             bool
	Idle             bool // Set by the host only after it confirms that no task is running.
	SupportsOpenPath bool // Set by desktop hosts; browser/server hosts leave this false.
	NameDrafts       map[string]*string
	RuntimeDrafts    map[string]string
	MethodDrafts     map[string]string
	SelectDirectory  func() string
	BrowsePath       string
	BrowseEntries    []uiapp.DirectoryEntry
	BrowseError      string
	BrowseLoading    bool
	browseRequest    uint64
	Error            string
	mu               sync.Mutex
}

func NewManageLibraryState() *ManageLibraryState { return &ManageLibraryState{} }

func (s *ManageLibraryState) browseLayoutKey() string {
	return fmt.Sprintf("%d:%t:%s", s.browseRequest, s.BrowseLoading, s.BrowseError)
}

func (s *ManageLibraryState) Open() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.DeleteFiles = false
	s.ConfirmDelete = false
	s.Selected = ""
	s.Adding = false
}
func (s *ManageLibraryState) Create(b libraryManager) error {
	if s.GameRoot == "" {
		return fmt.Errorf("game path is required")
	}
	name := s.Name
	w, err := b.CreateLibrary(models.CreateLibraryInput{GameRoot: s.GameRoot, Name: &name})
	if err != nil {
		return err
	}
	if w != nil && w.ActiveLibraryID != nil {
		return nil
	}
	if w != nil {
		var fallback string
		for _, e := range w.Libraries {
			if e.Summary != nil {
				fallback = e.Summary.ID
				if e.Summary.GameRoot == s.GameRoot {
					_, err := b.ActivateLibrary(models.ActivateLibraryInput{LibraryID: e.Summary.ID})
					return err
				}
			}
		}
		if fallback != "" {
			_, err := b.ActivateLibrary(models.ActivateLibraryInput{LibraryID: fallback})
			return err
		}
	}
	return nil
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
			}
			button := ui.Button(c.Key(libraryProfileKey(entry)), name).Padding(4, 12).Height(32).MaxWidth(224).Tooltip(name).Role(ui.RoleTab).AccessSelected(!s.Adding && selected == i)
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

type manageLibraryBreadcrumb struct {
	label string
	path  string
}

func manageLibraryBreadcrumbs(path string) []manageLibraryBreadcrumb {
	clean := filepath.Clean(path)
	if clean == "." || clean == "" {
		return nil
	}
	root, relative := "", clean
	if filepath.IsAbs(clean) {
		root = filepath.VolumeName(clean) + string(filepath.Separator)
		if clean == filepath.VolumeName(clean) {
			relative = ""
		} else {
			relative = strings.TrimPrefix(clean, root)
		}
	}
	crumbs := make([]manageLibraryBreadcrumb, 0, strings.Count(relative, string(filepath.Separator))+1)
	current := root
	if root != "" {
		crumbs = append(crumbs, manageLibraryBreadcrumb{label: root, path: root})
	}
	if relative == "" || relative == "." {
		return crumbs
	}
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		crumbs = append(crumbs, manageLibraryBreadcrumb{label: part, path: current})
	}
	return crumbs
}

func manageLibraryCreate(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState) {
	ui.Text(c, "Create a library").FontSize(theme.FontBody).Bold()
	uiapp.MKFormField(c, theme, "Game path", "", "", func() {
		ui.Row(c).FillWidth().Gap(theme.SpaceUnit * 2).Children(func() {
			input := ui.TextInput(c, &s.GameRoot).Grow(1).MinWidth(0)
			uiapp.JourneyTraceElement("manage.game-path", input)
			browse := ui.Button(c, "Browse game path")
			uiapp.JourneyTraceElement("manage.browse", browse)
			if browse.Clicked() {
				if s.SelectDirectory != nil {
					if selected := s.SelectDirectory(); selected != "" {
						s.GameRoot = selected
					}
				} else if browser, ok := b.(interface {
					ListDirectory(string) ([]uiapp.DirectoryEntry, error)
				}); ok {
					if s.BrowsePath != "" {
						asyncBrowseDirectory(c, s, browser, s.BrowsePath)
					} else if home, ok := b.(interface{ HomeDirectory() (string, error) }); ok {
						s.BrowseLoading = true
						s.BrowseError = ""
						s.browseRequest++
						request := s.browseRequest
						go func() {
							path, homeErr := home.HomeDirectory()
							var entries []uiapp.DirectoryEntry
							if homeErr == nil {
								entries, homeErr = browser.ListDirectory(path)
							}
							setBrowseResult(c, s, request, path, entries, homeErr)
						}()
					}
				}
			}
		})
	}).FillWidth()
	uiapp.MKFormField(c, theme, "Library name", "", "", func() {
		input := ui.TextInput(c, &s.Name).FillWidth()
		uiapp.JourneyTraceElement("manage.library-name", input)
	}).FillWidth()
	if s.BrowsePath != "" {
		pathInput := ui.TextInput(c, &s.BrowsePath).Label("Directory path").FillWidth()
		uiapp.JourneyTraceElement("manage.directory-path", pathInput)
		ui.Row(c).FillWidth().Children(func() {
			goPath := ui.Button(c, "Go to path").Disabled(s.BrowseLoading)
			uiapp.JourneyTraceElement("manage.go-path", goPath)
			if goPath.Clicked() {
				if browser, ok := b.(interface {
					ListDirectory(string) ([]uiapp.DirectoryEntry, error)
				}); ok {
					asyncBrowseDirectory(c, s, browser, s.BrowsePath)
				}
			}
			parentPath := filepath.Dir(s.BrowsePath)
			parent := ui.Button(c, "Parent directory").Disabled(s.BrowseLoading || parentPath == s.BrowsePath)
			if parent.Clicked() {
				if browser, ok := b.(interface {
					ListDirectory(string) ([]uiapp.DirectoryEntry, error)
				}); ok {
					asyncBrowseDirectory(c, s, browser, parentPath)
				}
			}
		})
		crumbs := manageLibraryBreadcrumbs(s.BrowsePath)
		ui.Row(c).FillWidth().Wrap().Gap(2).AlignItems(ui.Center).Label("manage.directory-breadcrumbs").Children(func() {
			for i, crumb := range crumbs {
				if i > 0 {
					ui.Text(c, "›").Shrink(0).TextColor(c.Theme().TextMuted).Padding(0, 2)
				}
				current := i == len(crumbs)-1
				button := ui.ButtonBase(c).Label("Browse path "+crumb.path).Tooltip(crumb.path).Height(28).MaxWidth(220).Padding(4, 6).Radius(4).Selected(current)
				if current {
					button.Background(c.Theme().SurfaceHover)
				}
				button.Children(func() { ui.Text(c, crumb.label).SingleLine().Ellipsis("…") })
				if button.Clicked() && !current && !s.BrowseLoading {
					if browser, ok := b.(interface {
						ListDirectory(string) ([]uiapp.DirectoryEntry, error)
					}); ok {
						asyncBrowseDirectory(c, s, browser, crumb.path)
					}
				}
			}
		})
		traceName := "manage.select-directory"
		selectDirectory := ui.Button(uiapp.JourneyTraceContextKey(c, traceName, s.BrowsePath, s.browseLayoutKey()), "Select this directory").Disabled(s.BrowseLoading || s.BrowseError != "")
		uiapp.JourneyTraceElementLayout(c, traceName, selectDirectory, s.browseLayoutKey())
		if selectDirectory.Clicked() {
			s.GameRoot = s.BrowsePath
		}
	}
	if s.BrowsePath != "" || s.BrowseLoading || s.BrowseError != "" {
		list := ui.Scroll(c).FillWidth().MaxHeight(192).Padding(8).Radius(4).Background(c.Theme().Surface).Border(1, c.Theme().Border).Label("manage.directory-list")
		list.Children(func() {
			if s.BrowseLoading {
				ui.Text(c, "Loading directory…").FillWidth().Padding(8, 10).TextColor(c.Theme().TextMuted)
				return
			}
			if s.BrowseError != "" {
				ui.Text(c, s.BrowseError).FillWidth().Padding(8, 10).TextColor(c.Theme().Danger)
				return
			}
			count := 0
			for _, entry := range s.BrowseEntries {
				if !entry.IsDir {
					continue
				}
				count++
				traceName := "manage.directory." + entry.Name
				open := ui.ButtonBase(uiapp.JourneyTraceContextKey(c, traceName, s.BrowsePath, s.browseLayoutKey())).Label("Open directory "+entry.Name).Tooltip(entry.Name).FillWidth().Height(28).Padding(4, 8).Radius(4)
				if open.Hovered() {
					open.Background(c.Theme().SurfaceHover)
				}
				open.Children(func() {
					ui.Text(c, entry.Name+"/").FillWidth().MinWidth(0).SingleLine().Ellipsis("…")
				})
				uiapp.JourneyTraceElementLayout(c, traceName, open, s.browseLayoutKey())
				if open.Clicked() {
					if browser, ok := b.(interface {
						ListDirectory(string) ([]uiapp.DirectoryEntry, error)
					}); ok {
						asyncBrowseDirectory(c, s, browser, filepath.Join(s.BrowsePath, entry.Name))
					}
				}
			}
			if count == 0 {
				ui.Text(c, "No folders").FillWidth().Padding(8, 10).TextColor(c.Theme().TextMuted)
			}
		})
	}
	ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
		create := ui.PrimaryButton(c, "Create library")
		uiapp.JourneyTraceElement("manage.create", create)
		if create.Clicked() {
			draft := &ManageLibraryState{GameRoot: s.GameRoot, Name: s.Name}
			asyncManageLibraryAction(c, s, func() error {
				if err := draft.Create(b); err != nil {
					return err
				}
				w, err := b.GetLibraryWorkspace()
				if err != nil {
					return err
				}
				s.mu.Lock()
				defer s.mu.Unlock()
				s.Adding = false
				s.GameRoot, s.Name = "", ""
				if w != nil {
					for _, entry := range w.Libraries {
						if entry.Summary != nil && entry.Summary.GameRoot == draft.GameRoot {
							s.Profile = entry.Summary.ID
							break
						}
					}
				}
				return nil
			})
		}
	})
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
				asyncManageLibraryAction(c, s, func() error {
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
			asyncManageLibraryAction(c, s, func() error { return b.OpenPath(path) })
		}
	})
}

func manageDetailSection(c *ui.Context, title, description string, controls func()) {
	width, _ := c.Size()
	container := ui.Column(c).FillWidth().Gap(6)
	labelWidth := float32(220)
	if width >= 768 {
		container = ui.Row(c).FillWidth().Gap(20).AlignItems(ui.Start)
		labelWidth = 260
	}
	container.Children(func() {
		labelColumn := ui.Column(c).Width(labelWidth).Shrink(0).Gap(4)
		if width < 768 {
			labelColumn = ui.Column(c).FillWidth().Gap(4)
		}
		labelColumn.Children(func() {
			ui.Text(c, title).FontSize(16)
			ui.Text(c, description).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(controls)
	})
}

func manageLibraryDetails(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState, l *models.LibrarySummary, active bool) {
	width, _ := c.Size()
	if s.NameDrafts == nil {
		s.NameDrafts = map[string]*string{}
	}
	if _, ok := s.NameDrafts[l.ID]; !ok {
		name := l.Name
		s.NameDrafts[l.ID] = &name
	}
	name := s.NameDrafts[l.ID]
	identity := "The display name for this library in your dashboard."
	if l.SPTVersion != nil && *l.SPTVersion != "" {
		identity += " · SPT " + *l.SPTVersion
	}
	idle := s.Idle
	busy := s.Busy
	if session, ok := b.(interface{ SessionState() *uiapp.SessionState }); ok {
		if state := session.SessionState(); state != nil {
			busy = false
			for _, attempt := range state.TaskAttempts() {
				if attempt.LibraryID == l.ID && !attempt.Completed {
					busy = true
					break
				}
			}
			idle = !busy
		}
	}
	labelGap, controlsGap, policyPad, policyGap := float32(37), float32(16), float32(14), float32(12)
	if width >= 768 {
		labelGap, controlsGap, policyPad, policyGap = 53, 27, 23, 16
	}
	// Wails stacks the label and control groups with gap-5 at both widths.
	groupGap := float32(20)
	// The narrow stack also gains the trailing section pitch below; give it
	// back from the footer spacer so the footer row stays on its Wails line.
	narrowExtra := float32(0)
	if width < 768 {
		narrowExtra = labelGap + groupGap - controlsGap
	}
	labels := func(trailing float32) {
		column := ui.Column(c).FillWidth().Gap(labelGap)
		if trailing > 0 {
			// Wails keeps mb-7 on the last SectionLabel too; the narrow
			// stack needs that pitch after the labels before the controls.
			column.Padding(0, 0, trailing, 0)
		}
		column.Children(func() {
			for _, section := range []struct{ title, description string }{
				{"Library Identity", identity},
				{"Installation Paths", "Required locations for game files and mod deployments."},
				{"Game Runtime and Deployment", "Choose which runtime reads deployed files and how Modkeeper deploys them."},
			} {
				section := section
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, section.title).FontSize(13).FontWeight(600)
					ui.Text(c, section.description).FontSize(12).TextColor(c.Theme().TextMuted)
				})
			}
		})
	}
	controls := func() {
		ui.Column(c).FillWidth().Gap(controlsGap).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.TextInput(c, name).Label("Rename " + l.Name).Grow(1).MinWidth(0)
				draft := strings.TrimSpace(*name)
				if ui.Button(c, "Save").Label("Save name " + l.Name).Disabled(draft == "" || draft == l.Name).Shrink(0).Clicked() {
					asyncManageLibraryAction(c, s, func() error {
						_, err := b.RenameLibrary(models.RenameLibraryInput{LibraryID: l.ID, Name: draft})
						return err
					})
				}
			})
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				manageLibraryPath(c, b, s, "Game root", "game", l.GameRoot, l.Name)
				manageLibraryPath(c, b, s, "Library root", "library", l.LibraryRoot, l.Name)
			})
			ui.Column(c).FillWidth().Padding(policyPad).Gap(policyGap).Radius(6).Background(c.Theme().SurfaceHover).Border(1, c.Theme().Border).Children(func() {
				manageLibraryPolicy(c, b, theme, s, l, active, idle, busy)
			})
		})
	}
	if width >= 768 {
		ui.Row(c).FillWidth().Padding(20, 24).Gap(groupGap).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Width(260).Shrink(0).Children(func() { labels(0) })
			ui.Column(c).Grow(1).MinWidth(0).Children(controls)
		})
	} else {
		ui.Column(c).FillWidth().Padding(43, 24).Gap(groupGap).Children(func() {
			labels(labelGap)
			controls()
		})
	}
	footerSpacer := float32(86) - narrowExtra
	footerPad := float32(26)
	if width >= 768 {
		footerSpacer, footerPad = 0, 16
	}
	if footerSpacer > 0 {
		ui.Box(c).FillWidth().Height(footerSpacer)
	}
	ui.Box(c).FillWidth().Height(1).Background(c.Theme().Border)
	ui.Row(c).FillWidth().Wrap().Padding(footerPad, 24).Gap(18).Justify(ui.SpaceBetween).Children(func() {
		ui.Row(c).Wrap().Gap(8).Children(func() {
			rebuild := ui.ButtonBase(c).Label("Rebuild Cache").Tooltip("Rebuild cache").Disabled(!active || !idle || busy).Height(32).Width(140).Padding(6, 10).Radius(4).Border(1, c.Theme().Border).Background(c.Theme().Surface).TextColor(c.Theme().Text).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, librarySyncIcon).Size(14, 14)
					ui.Text(c, "Rebuild Cache")
				})
			})
			if rebuild.Clicked() {
				input := models.RebuildLibraryCacheInput{LibraryID: l.ID, TaskID: fmt.Sprintf("rebuild-%d", time.Now().UnixNano())}
				asyncManageLibraryAction(c, s, func() error { _, err := b.RebuildLibraryCache(input); return err })
			}
			if ui.Button(c, "Delete Library").Label("Delete Library " + l.Name).Height(32).TextColor(c.Theme().Danger).Clicked() {
				s.Selected, s.ConfirmDelete, s.DeleteFiles = l.ID, true, false
			}
		})
		label := "Activate"
		if active {
			label = "Activated"
		}
		if ui.Button(c, label).Label("Activate " + l.Name).Height(32).Disabled(active).Clicked() {
			asyncManageLibraryAction(c, s, func() error {
				_, err := b.ActivateLibrary(models.ActivateLibraryInput{LibraryID: l.ID})
				return err
			})
		}
	})
	if s.ConfirmDelete && s.Selected == l.ID {
		ui.Box(c).FillWidth().Height(1).Background(c.Theme().Border)
		ui.Column(c).FillWidth().Padding(16, 24).Gap(8).Children(func() {
			ui.Text(c, "Delete "+l.Name+"?").Bold()
			ui.Text(c, "The library entry is removed from Modkeeper.")
			ui.Checkbox(c, &s.DeleteFiles, "Delete library files")
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				if ui.Button(c, "Cancel library deletion").Clicked() {
					s.ConfirmDelete = false
				}
				if ui.Button(c, "Confirm library deletion").Clicked() {
					input := models.DeleteLibraryInput{LibraryID: l.ID, DeleteFiles: s.DeleteFiles}
					asyncManageLibraryAction(c, s, func() error { _, err := b.DeleteLibrary(input); return err })
					s.ConfirmDelete = false
				}
			})
		})
	}
}

func manageLibraryPolicy(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState, l *models.LibrarySummary, active, idle, busy bool) {
	known := !l.PolicyUncertain && l.HostRuntime == "linux" && l.TargetRuntime != "" && l.DeploymentMethod.Valid()
	policyEnabled := active && idle && !busy && known
	runtime, ok := s.RuntimeDrafts[l.ID]
	if s.RuntimeDrafts == nil {
		s.RuntimeDrafts = map[string]string{}
	}
	if !ok {
		runtime = string(l.TargetRuntime)
	}
	if runtime == "" {
		runtime = "linux"
	}
	viewportWidth, _ := c.Size()
	controlWidth := float32(320)
	if viewportWidth < 768 {
		controlWidth = 0
	}
	policyField := func(label, accessLabel string, value *string, options []string) {
		if controlWidth > 0 {
			ui.Column(c).Width(controlWidth).Gap(4).Children(func() {
				ui.Text(c, label).FontSize(12)
				control := ui.Select(c, value, options).Width(controlWidth).Disabled(!policyEnabled).Label(accessLabel)
				uiapp.JourneyTraceElement("manage.policy."+strings.ToLower(strings.ReplaceAll(accessLabel, " ", "-")), control)
			})
			return
		}
		uiapp.MKFormField(c, theme, label, "", "", func() {
			control := ui.Select(c, value, options).FillWidth().Disabled(!policyEnabled).Label(accessLabel)
			uiapp.JourneyTraceElement("manage.policy."+strings.ToLower(strings.ReplaceAll(accessLabel, " ", "-")), control)
		}).FillWidth()
	}
	policyField("Game runtime", "Target runtime", &runtime, []string{"linux"})
	s.RuntimeDrafts[l.ID] = runtime
	method, ok := s.MethodDrafts[l.ID]
	if s.MethodDrafts == nil {
		s.MethodDrafts = map[string]string{}
	}
	if !ok {
		method = string(l.DeploymentMethod)
	}
	if method == "" {
		method = "copy"
	}
	policyField("Deployment method", "Deployment method", &method, []string{"copy", "link"})
	s.MethodDrafts[l.ID] = method
	ui.Column(c).Gap(8).AlignItems(ui.Start).Children(func() {
		if !policyEnabled {
			ui.Text(c, "Deployment policy unavailable for this library state")
		}
		save := ui.Button(c, "Save deployment policy").Disabled(!policyEnabled || (runtime == string(l.TargetRuntime) && method == string(l.DeploymentMethod)))
		uiapp.JourneyTraceElement("manage.save-policy", save)
		uiapp.JourneyTrace("manage.policy-state", map[string]any{
			"hostRuntime": string(l.HostRuntime), "targetRuntime": string(l.TargetRuntime),
			"deploymentMethod": string(l.DeploymentMethod), "policyUncertain": l.PolicyUncertain,
			"active": active, "idle": idle, "enabled": policyEnabled,
			"draftTargetRuntime": runtime, "draftDeploymentMethod": method,
		})
		if save.Clicked() {
			input := models.SetDeploymentPolicyInput{LibraryID: l.ID, TargetRuntime: models.TargetRuntime(runtime), DeploymentMethod: models.DeploymentMethod(method)}
			asyncManageLibraryAction(c, s, func() error { _, err := b.SetDeploymentPolicy(input); return err })
		}
	})
}

func asyncLibraryAction(c *ui.Context, action func()) {
	go func() {
		action()
		c.Invalidate()
	}()
}

func asyncBrowseDirectory(c *ui.Context, s *ManageLibraryState, browser interface {
	ListDirectory(string) ([]uiapp.DirectoryEntry, error)
}, path string) {
	s.browseRequest++
	request := s.browseRequest
	s.BrowsePath = path
	s.BrowseLoading = true
	s.BrowseError = ""
	go func() {
		entries, err := browser.ListDirectory(path)
		setBrowseResult(c, s, request, path, entries, err)
	}()
}

func setBrowseResult(c *ui.Context, s *ManageLibraryState, request uint64, path string, entries []uiapp.DirectoryEntry, err error) {
	s.mu.Lock()
	if request == s.browseRequest {
		s.BrowsePath = path
		s.BrowseEntries = entries
		s.BrowseLoading = false
		if err != nil {
			s.BrowseError = err.Error()
		} else {
			s.BrowseError = ""
		}
	}
	s.mu.Unlock()
	c.Invalidate()
}

func asyncManageLibraryAction(c *ui.Context, s *ManageLibraryState, action func() error) {
	go func() {
		err := action()
		if err != nil {
			log.Printf("manage library action failed: %v", err)
		}
		s.mu.Lock()
		if err != nil {
			s.Error = err.Error()
		} else {
			s.Error = ""
		}
		s.mu.Unlock()
		c.Invalidate()
	}()
}
