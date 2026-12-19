package screens

import (
	"errors"
	"path"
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

func manageLibraryCreate(b libraryManager, theme uiapp.Theme, s *ManageLibraryState) {
	messages := locales.In(ui.Current().Locale())
	draftPath := ui.NewSignal(s.GameRoot)
	manageLibraryBody().Style(style.Padding(libraryModalInset), style.Gap(16)).Children(func() {
		manageLibraryPaths(func() {
			ui.Field(messages.LibraryManageGamePath(), func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(theme.SpaceUnit*2)).Children(func() {
					input := ui.TextInput(draftPath)
					input.Label(messages.LibraryManageGamePath()).Style(style.Font("monospace"), style.FontSize(12), style.MinWidth(0), style.Height(32), style.Padding(0, 12), style.Grow(1)).OnChange(func() {
						s.mu.Lock()
						defer s.mu.Unlock()
						s.GameRoot = draftPath.Peek()
					})
					ui.Button(messages.LibraryManageBrowse()).Label(messages.LibraryManageBrowseGamePath()).
						Style(style.Height(32), style.MinWidth(100), style.NoShrink(true)).
						Disabled(s.SelectDirectory == nil || s.BrowseLoading).OnClick(func() {
						s.browseNativeDirectory(s.Refresh)
						s.Refresh()
					})
				})
			}).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(4))
			if s.BrowseError != "" {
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
			ui.TextInput(name).Style(style.Width(style.Fill), style.Height(32)).OnChange(func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.Name = name.Peek()
			})
		}).Style(style.Width(style.Fill), style.Gap(4))
	})
	libraryModalFooter().Style(style.Justify(style.End)).Children(func() {
		ui.PrimaryButton(messages.LibraryManageCreateLibrary()).Style(style.Height(32)).Disabled(s.activating || s.saving).OnClick(func() {
			s.mu.Lock()
			draft := &ManageLibraryState{GameRoot: s.GameRoot, Name: s.Name}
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
		})
	})
}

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
