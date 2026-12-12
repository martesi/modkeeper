package screens

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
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

func manageLibraryCreate(b libraryManager, theme uiapp.Theme, s *ManageLibraryState) {
	c := ui.Current()
	messages := locales.In(c.Locale())
	browser, canBrowse := b.(manageDirectoryBrowser)
	webPicker := canBrowse && s.SelectDirectory == nil
	browsing := webPicker && s.webBrowseOpen
	if webPicker && s.webPathDraft == nil {
		path := s.GameRoot
		s.webPathDraft = &path
	}
	draft := &s.GameRoot
	if webPicker {
		draft = s.webPathDraft
	}
	if browsing {
		draft = &s.browsePathDraft
	}
	draftPath := ui.NewSignal(*draft)
	manageLibraryBody().Style(style.Padding(libraryModalInset), style.Gap(16)).Children(func() {
		manageLibraryPaths(func() {
			ui.Field(messages.LibraryManageGamePath(), func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(theme.SpaceUnit*2)).Children(func() {
					browseText := messages.LibraryManageBrowse()
					if browsing {
						browseText = messages.LibraryManageBrowseExpanded()
					}
					input := webPickerPathInput(messages.LibraryManageGamePath(), draftPath)
					if selection := s.browseSelection; selection != nil {
						input.SetTextSelection(selection[0], selection[1]).AutoFocus()
						s.browseSelection = nil
					}
					input.OnSubmit(func() {
						if destination := strings.TrimSpace(draftPath.Peek()); webPicker && destination != "" {
							asyncBrowseDirectory(s, browser, destination)
						}
					})
					control := input.Element.Style(style.Grow(1)).OnChange(func() {
						s.mu.Lock()
						*draft = draftPath.Peek()
						repaint := browsing && (s.BrowseLoading || s.BrowseError != "")
						if repaint && input.Focused() {
							start, end := input.TextSelection()
							s.browseSelection = &[2]int{start, end}
						}
						if browsing {
							s.BrowseError = ""
							if s.BrowseLoading {
								s.cancelWebBrowseRead()
								s.BrowseLoading = false
								s.BrowsePath, s.BrowseEntries = "", nil
							}
						}
						s.mu.Unlock()
						if repaint {
							s.Refresh()
						}
					})
					uiapp.JourneyTraceElement("manage.game-path", control)
					browse := ui.Button(browseText).Label(messages.LibraryManageBrowseGamePath()).Style(style.Height(32), style.MinWidth(100), style.NoShrink(true)).
						Disabled(s.SelectDirectory != nil && s.BrowseLoading)
					uiapp.JourneyTraceElement("manage.browse", browse)
					browse.OnClick(func() {
						switch {
						case s.SelectDirectory != nil:
							s.browseNativeDirectory(s.Refresh)
							s.Refresh()
						case browsing:
							s.mu.Lock()
							s.closeWebBrowse()
							s.mu.Unlock()
							s.Refresh()
						case webPicker:
							if entered := strings.TrimSpace(draftPath.Peek()); entered != "" {
								asyncBrowseDirectory(s, browser, entered)
							} else if home, ok := b.(interface{ HomeDirectory() (string, error) }); ok {
								s.mu.Lock()
								ctx, request := s.beginWebBrowseRead()
								s.mu.Unlock()
								s.Refresh()
								go func() {
									path, homeErr := manageHomeDirectory(ctx, home)
									var entries []uiapp.DirectoryEntry
									if homeErr == nil {
										entries, homeErr = manageListDirectory(ctx, browser, path)
									}
									homeErr = webBrowseResultError(ctx, homeErr)
									setBrowseResult(s, messages, request, path, entries, homeErr, false)
									s.notifyAsyncCompletionForTesting("home-browse", homeErr)
								}()
							}
						}
					})
				})
			}).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(4))

			browsing = webPicker && s.webBrowseOpen
			if browsing {
				manageLibraryDirectoryList(s, browser, draftPath)
			} else if s.BrowseError != "" {
				ui.Text(s.BrowseError).Style(style.TextColor(style.Palette.Danger))
			}
			ui.DynamicOn(draftPath.Get, func(path string) {
				root := defaultLibraryRootPreview(path)
				if root == "" {
					root = messages.LibraryManageRootPreviewEmpty()
				}
				manageLibraryPath(b, s, messages.LibraryManageDefaultRootLabel(), "", "", root)
			})
		})
		ui.Field(messages.LibraryManageLibraryName(), func() {
			name := ui.NewSignal(s.Name)
			input := ui.TextInput(name).Style(style.Width(style.Fill), style.Height(32)).OnChange(func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.Name = name.Peek()
			})
			uiapp.JourneyTraceElement("manage.library-name", input)
		}).Style(style.Width(style.Fill), style.Gap(4))
	})
	libraryModalFooter().Style(style.Justify(style.End)).Children(func() {
		create := ui.PrimaryButton(messages.LibraryManageCreateLibrary()).Style(style.Height(32)).Disabled(browsing || s.activating || s.saving)
		uiapp.JourneyTraceElement("manage.create", create)
		create.OnClick(func() {
			s.mu.Lock()
			path := s.GameRoot
			if webPicker && s.webPathDraft != nil {
				path = strings.TrimSpace(*s.webPathDraft)
			}
			draft := &ManageLibraryState{GameRoot: path, Name: s.Name}
			s.mu.Unlock()
			asyncManageLibraryAction(s, "create", func() error {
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
		})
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

func manageLibraryDirectoryList(s *ManageLibraryState, browser manageDirectoryBrowser, draftPath *ui.Signal[string]) {
	c := ui.Current()
	messages := locales.In(c.Locale())

	var parent func()
	if parentPath := filepath.Dir(s.BrowsePath); !s.BrowseLoading && s.BrowsePath != "" && parentPath != s.BrowsePath {
		parent = func() { asyncBrowseDirectory(s, browser, parentPath) }
	}
	webPickerList(locales.In(c.Locale()).PickerDirectoryListA11y(), parent, func() {
		if s.BrowseLoading {
			ui.Text(messages.PickerLoadingDirectory()).Style(style.Width(style.Fill), style.Padding(8, 12), style.TextColor(style.Palette.TextMuted))
			return
		}
		if s.BrowseError != "" {
			ui.Text(s.BrowseError).Style(style.Width(style.Fill), style.Padding(8, 12), style.TextColor(style.Palette.Danger))
			return
		}
		count := 0
		for _, entry := range s.BrowseEntries {
			if !entry.IsDir {
				continue
			}
			count++
			traceName := "manage.directory." + entry.Name
			key := uiapp.JourneyTraceKey(traceName, s.BrowsePath, s.browseLayoutKey())
			open := webPickerEntry(entry, messages.PickerOpenDirectory(entry.Name), false, nil).Key(key)
			uiapp.JourneyTraceElementLayout(traceName, open, s.browseLayoutKey())
			open.OnClick(func() {
				asyncBrowseDirectory(s, browser, filepath.Join(s.BrowsePath, entry.Name))
			})
		}
		if count == 0 {
			ui.Text(messages.PickerNoFolders()).Style(style.Width(style.Fill), style.Padding(8, 12), style.TextColor(style.Palette.TextMuted))
		}
	}, func() {
		traceName := "manage.select-directory"
		loading := s.BrowseLoading
		selectDirectory := ui.Button(messages.PickerSelectDirectory()).Key(uiapp.JourneyTraceKey(traceName, s.BrowsePath, s.browseLayoutKey())).Style(style.Height(32)).
			Disabled(func() bool { return loading || strings.TrimSpace(draftPath.Get()) == "" })
		uiapp.JourneyTraceElementLayout(traceName, selectDirectory, s.browseLayoutKey())
		selectDirectory.OnClick(func() {
			startBrowseDirectory(s, browser, strings.TrimSpace(draftPath.Peek()), true)
		})
	})
}

func (s *ManageLibraryState) closeWebBrowse() {
	s.cancelWebBrowseRead()
	s.webBrowseOpen, s.webPathDraft = false, nil
	s.BrowsePath, s.browsePathDraft, s.BrowseError = "", "", ""
	s.browseSelection = nil
	s.BrowseEntries = nil
	s.BrowseLoading = false
}

func asyncBrowseDirectory(s *ManageLibraryState, browser manageDirectoryBrowser, path string) {
	startBrowseDirectory(s, browser, path, false)
}

func startBrowseDirectory(s *ManageLibraryState, browser manageDirectoryBrowser, path string, confirm bool) {
	messages := locales.In(ui.Current().Locale())
	s.mu.Lock()
	ctx, request := s.beginWebBrowseRead()
	s.BrowsePath, s.browsePathDraft = path, path
	s.mu.Unlock()
	s.Refresh()
	go func() {
		entries, err := manageListDirectory(ctx, browser, path)
		err = webBrowseResultError(ctx, err)
		setBrowseResult(s, messages, request, path, entries, err, confirm)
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

func setBrowseResult(s *ManageLibraryState, messages locales.Messages, request uint64, path string, entries []uiapp.DirectoryEntry, err error, confirm bool) {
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
	s.Refresh()
}
