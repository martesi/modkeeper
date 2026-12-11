package screens

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func (s *ManageLibraryState) Create(b libraryManager) error {
	if s.GameRoot == "" {
		return errors.New(locales.LibraryManageGamePathRequired())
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
	messages := locales.In(c.Locale())
	browser, canBrowse := b.(manageDirectoryBrowser)
	webPicker := canBrowse && s.SelectDirectory == nil
	browsing := webPicker && s.webBrowseOpen
	if webPicker && s.webPathDraft == nil {
		path := s.GameRoot
		s.webPathDraft = &path
	}
	manageLibraryBody(c.Key("new-library")).Padding(libraryModalInset).Gap(16).Children(func() {
		manageLibraryPaths(c, func() {
			ui.Field(c, messages.LibraryManageGamePath(), func() {
				ui.Row(c).FillWidth().Gap(theme.SpaceUnit * 2).Children(func() {
					draft := &s.GameRoot
					browseText := messages.LibraryManageBrowse()
					if webPicker {
						draft = s.webPathDraft
					}
					if browsing {
						draft = &s.browsePathDraft
						browseText = messages.LibraryManageBrowseExpanded()
					}
					var input ui.Element
					if webPicker {
						input = webPickerPathInput(c, messages.LibraryManageGamePath(), draft).Grow(1)
					} else {
						input = ui.TextInput(c, draft).Font("monospace").Grow(1).MinWidth(0).Height(32)
					}
					uiapp.JourneyTraceElement("manage.game-path", input)
					if browsing && input.Changed() {
						s.BrowseError = ""
						if s.BrowseLoading {
							s.cancelWebBrowseRead()
							s.BrowseLoading = false
							s.BrowsePath, s.BrowseEntries = "", nil
						}
					}
					if webPicker && input.Submitted() {
						if destination := strings.TrimSpace(*draft); destination != "" {
							asyncBrowseDirectory(c, s, browser, destination)
						}
					}
					browse := ui.Button(c, browseText).Label(messages.LibraryManageBrowseGamePath()).Height(32).MinWidth(100).Shrink(0).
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
							ctx, request := s.beginWebBrowseRead()
							go func() {
								path, homeErr := manageHomeDirectory(ctx, home)
								var entries []uiapp.DirectoryEntry
								if homeErr == nil {
									entries, homeErr = manageListDirectory(ctx, browser, path)
								}
								homeErr = webBrowseResultError(ctx, homeErr)
								setBrowseResult(c, s, request, path, entries, homeErr, false)
								s.notifyAsyncCompletionForTesting("home-browse", homeErr)
							}()
						}
					}
				})
			}).FillWidth().MinWidth(0).Gap(4)

			browsing = webPicker && s.webBrowseOpen
			if browsing {
				manageLibraryDirectoryList(c, s, browser)
			} else if s.BrowseError != "" {
				ui.Text(c, s.BrowseError).TextColor(c.Theme().Danger)
			}
			path := s.GameRoot
			if webPicker && s.webPathDraft != nil {
				path = *s.webPathDraft
			}
			if browsing {
				path = s.browsePathDraft
			}
			root := defaultLibraryRootPreview(path)
			if root == "" {
				root = messages.LibraryManageRootPreviewEmpty()
			}
			manageLibraryPath(c, b, s, messages.LibraryManageDefaultRootLabel(), "", "", root)
		})
		ui.Field(c, messages.LibraryManageLibraryName(), func() {
			input := ui.TextInput(c, &s.Name).FillWidth().Height(32)
			uiapp.JourneyTraceElement("manage.library-name", input)
		}).FillWidth().Gap(4)
	})
	libraryModalFooter(c).Justify(ui.End).Children(func() {
		create := ui.PrimaryButton(c, messages.LibraryManageCreateLibrary()).Height(32).Disabled(browsing || s.activating || s.saving)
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

// Show the default. The server can choose a versioned root for an existing install.
func defaultLibraryRootPreview(gamePath string) string {
	gamePath = strings.TrimSpace(gamePath)
	if gamePath == "" {
		return ""
	}
	if (len(gamePath) >= 3 && gamePath[1:3] == `:\`) || strings.HasPrefix(gamePath, `\\`) {
		return strings.TrimRight(gamePath, `/\`) + `\.mod_keeper`
	}
	return path.Join(gamePath, ".mod_keeper")
}

func manageLibraryDirectoryList(c *ui.Context, s *ManageLibraryState, browser manageDirectoryBrowser) {
	messages := locales.In(c.Locale())
	theme := c.Theme()
	var parent func()
	if parentPath := filepath.Dir(s.BrowsePath); !s.BrowseLoading && s.BrowsePath != "" && parentPath != s.BrowsePath {
		parent = func() { asyncBrowseDirectory(c, s, browser, parentPath) }
	}
	webPickerList(c, locales.In(c.Locale()).PickerDirectoryListA11y(), parent, func() {
		if s.BrowseLoading {
			ui.Text(c, messages.PickerLoadingDirectory()).FillWidth().Padding(8, 12).TextColor(theme.TextMuted)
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
			key := uiapp.JourneyTraceContextKey(c, traceName, s.BrowsePath, s.browseLayoutKey())
			open := webPickerEntry(key, entry, messages.PickerOpenDirectory(entry.Name), false, nil)
			uiapp.JourneyTraceElementLayout(c, traceName, open, s.browseLayoutKey())
			if open.Clicked() {
				asyncBrowseDirectory(c, s, browser, filepath.Join(s.BrowsePath, entry.Name))
			}
		}
		if count == 0 {
			ui.Text(c, messages.PickerNoFolders()).FillWidth().Padding(8, 12).TextColor(theme.TextMuted)
		}
	}, func() {
		traceName := "manage.select-directory"
		destination := strings.TrimSpace(s.browsePathDraft)
		selectDirectory := ui.Button(uiapp.JourneyTraceContextKey(c, traceName, s.BrowsePath, s.browseLayoutKey()), messages.PickerSelectDirectory()).Height(32).
			Disabled(s.BrowseLoading || destination == "")
		uiapp.JourneyTraceElementLayout(c, traceName, selectDirectory, s.browseLayoutKey())
		if selectDirectory.Clicked() {
			startBrowseDirectory(c, s, browser, destination, true)
		}
	})
}

func (s *ManageLibraryState) closeWebBrowse() {
	s.cancelWebBrowseRead()
	s.webBrowseOpen, s.webPathDraft = false, nil
	s.BrowsePath, s.browsePathDraft, s.BrowseError = "", "", ""
	s.BrowseEntries = nil
	s.BrowseLoading = false
}

func asyncBrowseDirectory(c *ui.Context, s *ManageLibraryState, browser manageDirectoryBrowser, path string) {
	startBrowseDirectory(c, s, browser, path, false)
}

func startBrowseDirectory(c *ui.Context, s *ManageLibraryState, browser manageDirectoryBrowser, path string, confirm bool) {
	ctx, request := s.beginWebBrowseRead()
	s.BrowsePath, s.browsePathDraft = path, path
	go func() {
		entries, err := manageListDirectory(ctx, browser, path)
		err = webBrowseResultError(ctx, err)
		setBrowseResult(c, s, request, path, entries, err, confirm)
		operation := "browse"
		if confirm {
			operation = "select-directory"
		}
		s.notifyAsyncCompletionForTesting(operation, err)
	}()
}

func (s *ManageLibraryState) cancelWebBrowseRead() {
	s.browseRequest++
	if s.cancelWebRead != nil {
		s.cancelWebRead()
		s.cancelWebRead = nil
	}
}

func (s *ManageLibraryState) beginWebBrowseRead() (context.Context, uint64) {
	s.cancelWebBrowseRead()
	ctx, cancel := context.WithTimeout(context.Background(), webPickerReadTimeout)
	s.cancelWebRead = cancel
	s.webBrowseOpen, s.BrowseLoading, s.BrowseError = true, true, ""
	return ctx, s.browseRequest
}

func manageHomeDirectory(ctx context.Context, b interface{ HomeDirectory() (string, error) }) (string, error) {
	if reader, ok := b.(interface {
		HomeDirectoryContext(context.Context) (string, error)
	}); ok {
		return reader.HomeDirectoryContext(ctx)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return b.HomeDirectory()
}

func manageListDirectory(ctx context.Context, b manageDirectoryBrowser, path string) ([]uiapp.DirectoryEntry, error) {
	if reader, ok := b.(interface {
		ListDirectoryContext(context.Context, string) ([]uiapp.DirectoryEntry, error)
	}); ok {
		return reader.ListDirectoryContext(ctx, path)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return b.ListDirectory(path)
}

func webBrowseResultError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	return err
}

func setBrowseResult(c *ui.Context, s *ManageLibraryState, request uint64, path string, entries []uiapp.DirectoryEntry, err error, confirm bool) {
	messages := locales.In(c.Locale())
	s.mu.Lock()
	if request != s.browseRequest {
		s.mu.Unlock()
		return
	}
	s.cancelWebRead()
	s.cancelWebRead = nil
	if confirm && err == nil {
		s.GameRoot = path
		s.closeWebBrowse()
	} else {
		s.BrowsePath, s.browsePathDraft = path, path
		s.BrowseEntries = entries
		s.BrowseLoading = false
		if errors.Is(err, context.DeadlineExceeded) {
			s.BrowseError = messages.PickerReadTimeout()
		} else if err != nil {
			s.BrowseError = messages.PickerReadFailed(err.Error())
		} else {
			s.BrowseError = ""
		}
	}
	s.mu.Unlock()
	c.Invalidate()
}
