package screens

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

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

func (s *ManageLibraryState) browseLayoutKey() string {
	return fmt.Sprintf("%d:%t:%s", s.browseRequest, s.BrowseLoading, s.BrowseError)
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
	ui.Column(c).FillWidth().Padding(libraryModalInset).Gap(12).Children(func() {
		ui.Text(c, "Create a library").FontSize(12).FontWeight(600)
		uiapp.MKFormField(c, theme, "Game path", "", "", func() {
			ui.Row(c).FillWidth().Gap(theme.SpaceUnit * 2).Children(func() {
				input := ui.TextInput(c, &s.GameRoot).Font("monospace").Grow(1).MinWidth(0).Height(32)
				uiapp.JourneyTraceElement("manage.game-path", input)
				browse := ui.Button(c, "Browse").Label("Browse game path").Height(32).MinWidth(100).Disabled(s.SelectDirectory != nil && s.BrowseLoading)
				uiapp.JourneyTraceElement("manage.browse", browse)
				if browse.Clicked() {
					if s.SelectDirectory != nil {
						s.browseNativeDirectory(c.Invalidate)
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
								s.notifyAsyncCompletionForTesting("home-browse", homeErr)
							}()
						}
					}
				}
			})
		}).FillWidth()

		if s.BrowsePath != "" {
			pathInput := ui.TextInput(c, &s.browsePathDraft).Font("monospace").Label("Directory path").FillWidth().Disabled(s.BrowseLoading)
			uiapp.JourneyTraceElement("manage.directory-path", pathInput)
			ui.Row(c).FillWidth().Wrap().Gap(4).Children(func() {
				goPath := ui.Button(c, "Go to path").Disabled(s.BrowseLoading || strings.TrimSpace(s.browsePathDraft) == "")
				uiapp.JourneyTraceElement("manage.go-path", goPath)
				if goPath.Clicked() {
					if browser, ok := b.(interface {
						ListDirectory(string) ([]uiapp.DirectoryEntry, error)
					}); ok {
						asyncBrowseDirectory(c, s, browser, s.browsePathDraft)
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
			selectDirectory := ui.Button(uiapp.JourneyTraceContextKey(c, traceName, s.BrowsePath, s.browseLayoutKey()), "Select this directory").Disabled(s.BrowseLoading || s.BrowseError != "" || s.browsePathDraft != s.BrowsePath)
			uiapp.JourneyTraceElementLayout(c, traceName, selectDirectory, s.browseLayoutKey())
			if selectDirectory.Clicked() {
				s.GameRoot = s.BrowsePath
			}
		}
		if s.BrowsePath != "" || s.BrowseLoading || s.BrowseError != "" {
			list := ui.Scroll(c).FillWidth().MaxHeight(176).Radius(6).Background(c.Theme().Surface).Border(1, c.Theme().Border).Label("manage.directory-list")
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
					open := ui.ButtonBase(uiapp.JourneyTraceContextKey(c, traceName, s.BrowsePath, s.browseLayoutKey())).Label("Open directory "+entry.Name).Tooltip(entry.Name).FillWidth().Height(32).Padding(4, 12).Radius(4)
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
		uiapp.MKFormField(c, theme, "Library name", "", "", func() {
			input := ui.TextInput(c, &s.Name).FillWidth()
			uiapp.JourneyTraceElement("manage.library-name", input)
		}).FillWidth()
	})
	libraryModalFooter(c).Justify(ui.End).Children(func() {
		create := ui.PrimaryButton(c, "Create library").Height(32)
		uiapp.JourneyTraceElement("manage.create", create)
		if create.Clicked() {
			draft := &ManageLibraryState{GameRoot: s.GameRoot, Name: s.Name}
			asyncManageLibraryAction(c, s, "create", func() error {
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

func asyncBrowseDirectory(c *ui.Context, s *ManageLibraryState, browser interface {
	ListDirectory(string) ([]uiapp.DirectoryEntry, error)
}, path string) {
	s.browseRequest++
	request := s.browseRequest
	s.BrowsePath, s.browsePathDraft = path, path
	s.BrowseLoading = true
	s.BrowseError = ""
	go func() {
		entries, err := browser.ListDirectory(path)
		setBrowseResult(c, s, request, path, entries, err)
		s.notifyAsyncCompletionForTesting("browse", err)
	}()
}

func setBrowseResult(c *ui.Context, s *ManageLibraryState, request uint64, path string, entries []uiapp.DirectoryEntry, err error) {
	s.mu.Lock()
	if request == s.browseRequest {
		s.BrowsePath, s.browsePathDraft = path, path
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
