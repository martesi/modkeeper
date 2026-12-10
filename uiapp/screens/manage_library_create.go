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

type manageDirectoryBrowser interface {
	ListDirectory(string) ([]uiapp.DirectoryEntry, error)
}

func manageLibraryCreate(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState) {
	browser, canBrowse := b.(manageDirectoryBrowser)
	webPicker := canBrowse && s.SelectDirectory == nil
	browsing := webPicker && s.webBrowseOpen
	if webPicker && s.webPathDraft == nil {
		path := s.GameRoot
		s.webPathDraft = &path
	}
	manageLibraryBody(c.Key("new-library")).Padding(libraryModalInset).Gap(12).Children(func() {
		ui.Text(c, "Create a library").FontSize(12).FontWeight(600)
		uiapp.MKFormField(c, theme, "Game path", "", "", func() {
			ui.Row(c).FillWidth().Gap(theme.SpaceUnit * 2).Children(func() {
				draft := &s.GameRoot
				browseText := "Browse"
				if webPicker {
					draft = s.webPathDraft
				}
				if browsing {
					draft = &s.browsePathDraft
					browseText = "Browse ▴"
				}
				input := ui.TextInput(c, draft).Font("monospace").Grow(1).MinWidth(0).Height(32)
				uiapp.JourneyTraceElement("manage.game-path", input)
				if browsing && input.Changed() {
					s.BrowseError = ""
					if s.BrowseLoading {
						s.browseRequest++
						s.BrowseLoading = false
						s.BrowsePath, s.BrowseEntries = "", nil
					}
				}
				if webPicker && input.Submitted() {
					if destination := strings.TrimSpace(*draft); destination != "" {
						asyncBrowseDirectory(c, s, browser, destination)
					}
				}
				browse := ui.Button(c, browseText).Label("Browse game path").Height(32).MinWidth(100).Shrink(0).
					Disabled(s.SelectDirectory != nil && s.BrowseLoading)
				uiapp.JourneyTraceElement("manage.browse", browse)
				if !browse.Clicked() {
					return
				}
				switch {
				case s.SelectDirectory != nil:
					s.browseNativeDirectory(c.Invalidate)
				case browsing:
					s.closeWebBrowse()
				case webPicker:
					if entered := strings.TrimSpace(*draft); entered != "" {
						asyncBrowseDirectory(c, s, browser, entered)
					} else if home, ok := b.(interface{ HomeDirectory() (string, error) }); ok {
						s.webBrowseOpen = true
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
							setBrowseResult(c, s, request, path, entries, homeErr, false)
							s.notifyAsyncCompletionForTesting("home-browse", homeErr)
						}()
					}
				}
			})
		}).FillWidth()

		browsing = webPicker && s.webBrowseOpen
		if browsing {
			manageLibraryDirectoryList(c, s, browser)
		} else if s.BrowseError != "" {
			ui.Text(c, s.BrowseError).TextColor(c.Theme().Danger)
		}
		uiapp.MKFormField(c, theme, "Library name", "", "", func() {
			input := ui.TextInput(c, &s.Name).FillWidth()
			uiapp.JourneyTraceElement("manage.library-name", input)
		}).FillWidth()
	})
	libraryModalFooter(c).Justify(ui.End).Children(func() {
		create := ui.PrimaryButton(c, "Create library").Height(32).Disabled(browsing)
		uiapp.JourneyTraceElement("manage.create", create)
		if create.Clicked() {
			path := s.GameRoot
			if webPicker && s.webPathDraft != nil {
				path = strings.TrimSpace(*s.webPathDraft)
			}
			draft := &ManageLibraryState{GameRoot: path, Name: s.Name}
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
				s.GameRoot, s.Name, s.webPathDraft = "", "", nil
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

func manageLibraryDirectoryList(c *ui.Context, s *ManageLibraryState, browser manageDirectoryBrowser) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Radius(6).Background(theme.Surface).Border(1, theme.Border).Label("manage.directory-list").Children(func() {
		parentPath := filepath.Dir(s.BrowsePath)
		parent := ui.ButtonBase(c).Label("Parent directory").Tooltip("Parent folder").FillWidth().Height(32).
			Padding(0, 12).Disabled(s.BrowseLoading || s.BrowsePath == "" || parentPath == s.BrowsePath).
			BorderWidth(0, 0, 1, 0).BorderColor(theme.Border)
		if parent.Hovered() {
			parent.Background(theme.SurfaceHover)
		}
		parent.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, hostParentIcon).Size(14, 14).TextColor(theme.TextMuted).Shrink(0)
				ui.Text(c, "..").Font("monospace").FontSize(12).TextColor(theme.TextMuted).Grow(1)
				ui.Text(c, "Parent folder").FontSize(11).TextColor(theme.TextMuted)
			})
		})
		if parent.Clicked() {
			asyncBrowseDirectory(c, s, browser, parentPath)
		}
		ui.Scroll(c).FillWidth().MaxHeight(160).Children(func() {
			if s.BrowseLoading {
				ui.Text(c, "Loading directory…").FillWidth().Padding(8, 12).TextColor(theme.TextMuted)
				return
			}
			if s.BrowseError != "" {
				ui.Text(c, s.BrowseError).FillWidth().Padding(8, 12).TextColor(theme.Danger)
				return
			}
			count := 0
			for _, entry := range s.BrowseEntries {
				if !entry.IsDir {
					continue
				}
				count++
				traceName := "manage.directory." + entry.Name
				open := ui.ButtonBase(uiapp.JourneyTraceContextKey(c, traceName, s.BrowsePath, s.browseLayoutKey())).
					Label("Open directory "+entry.Name).Tooltip(entry.Name).FillWidth().Height(32).
					Padding(4, 12).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border)
				if open.Hovered() {
					open.Background(theme.SurfaceHover)
				}
				open.Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, libraryFolderIcon).Size(14, 14).TextColor(theme.TextMuted).Shrink(0)
						ui.Text(c, entry.Name+"/").FontSize(12).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					})
				})
				uiapp.JourneyTraceElementLayout(c, traceName, open, s.browseLayoutKey())
				if open.Clicked() {
					asyncBrowseDirectory(c, s, browser, filepath.Join(s.BrowsePath, entry.Name))
				}
			}
			if count == 0 {
				ui.Text(c, "No folders").FillWidth().Padding(8, 12).TextColor(theme.TextMuted)
			}
		})
		ui.Row(c).FillWidth().Padding(8).Justify(ui.Center).Children(func() {
			traceName := "manage.select-directory"
			selectDirectory := ui.Button(uiapp.JourneyTraceContextKey(c, traceName, s.BrowsePath, s.browseLayoutKey()), "Select this directory").Height(32).
				Disabled(s.BrowseLoading || strings.TrimSpace(s.browsePathDraft) == "")
			uiapp.JourneyTraceElementLayout(c, traceName, selectDirectory, s.browseLayoutKey())
			if selectDirectory.Clicked() {
				startBrowseDirectory(c, s, browser, strings.TrimSpace(s.browsePathDraft), true)
			}
		})
	})
}

func (s *ManageLibraryState) closeWebBrowse() {
	s.browseRequest++
	s.webBrowseOpen, s.webPathDraft = false, nil
	s.BrowsePath, s.browsePathDraft, s.BrowseError = "", "", ""
	s.BrowseEntries = nil
	s.BrowseLoading = false
}

func asyncBrowseDirectory(c *ui.Context, s *ManageLibraryState, browser manageDirectoryBrowser, path string) {
	startBrowseDirectory(c, s, browser, path, false)
}

func startBrowseDirectory(c *ui.Context, s *ManageLibraryState, browser manageDirectoryBrowser, path string, confirm bool) {
	s.webBrowseOpen = true
	s.browseRequest++
	request := s.browseRequest
	s.BrowsePath, s.browsePathDraft = path, path
	s.BrowseLoading = true
	s.BrowseError = ""
	go func() {
		entries, err := browser.ListDirectory(path)
		setBrowseResult(c, s, request, path, entries, err, confirm)
		operation := "browse"
		if confirm {
			operation = "select-directory"
		}
		s.notifyAsyncCompletionForTesting(operation, err)
	}()
}

func setBrowseResult(c *ui.Context, s *ManageLibraryState, request uint64, path string, entries []uiapp.DirectoryEntry, err error, confirm bool) {
	s.mu.Lock()
	if request != s.browseRequest {
		s.mu.Unlock()
		return
	}
	if confirm && err == nil {
		s.GameRoot = path
		s.closeWebBrowse()
	} else {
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
