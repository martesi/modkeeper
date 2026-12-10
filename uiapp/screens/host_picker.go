package screens

import (
	"crypto/rand"
	"fmt"
	"path"
	"slices"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

// HostPicker shows only paths returned within the server's configured import root.
type HostPicker struct {
	Backend uiapp.HostImportBackend
	State   *uiapp.SessionState

	mu         sync.Mutex
	open       bool
	loading    bool
	submitting bool
	directory  string
	root       string
	libraryID  string
	errorText  string
	entries    []uiapp.DirectoryEntry
	selected   []string
}

func (p *HostPicker) Open(libraryID string, invalidate func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Backend == nil || p.loading || p.submitting || libraryID == "" {
		return
	}
	p.libraryID, p.open = libraryID, true
	p.selected, p.entries = nil, nil
	p.directory, p.root = "", ""
	p.browse("", invalidate)
}

func (p *HostPicker) browse(directory string, invalidate func()) {
	p.loading, p.errorText = true, ""
	go func() {
		result, err := p.Backend.ListHostImportDirectory(directory)
		p.mu.Lock()
		p.loading = false
		if err == nil && result.Available {
			p.directory = result.Path
			p.root = result.Root
			p.entries = result.Entries
		} else {
			p.errorText = "Cannot open the host import folder"
		}
		p.mu.Unlock()
		invalidate()
	}()
}

func (p *HostPicker) View(c *ui.Context, theme uiapp.Theme) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.open {
		return
	}
	ui.DialogBase(c, &p.open, func(backdrop, panel ui.Element) {
		backdrop.FillWidth().FillHeight().Background(ui.RGBA(0, 0, 0, 0.4))
		width, height := c.Size()
		surface := asColor(theme.Surface)
		surface.A = 255
		panel.Width(min(670, width-32)).MaxHeight(height*.84).Padding(18).Gap(14).
			Radius(theme.Radius).Background(surface).Border(1, asColor(theme.Border)).
			Label("Add Mod").Children(func() {
			uiapp.MKSectionHeader(c, theme, "Add Mod", "Select mod folders or archives on the host")
			if p.errorText != "" {
				ui.Text(c, p.errorText).TextColor(asColor(theme.Danger))
			}
			if len(p.selected) != 0 {
				ui.Text(c, fmt.Sprintf("Selected to add · %d", len(p.selected))).Bold()
				ui.Scroll(c).MaxHeight(108).FillWidth().Children(func() {
					for _, selected := range p.selected {
						ui.Row(c.Key(selected)).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
							ui.Text(c, selected).SingleLine().Tooltip(selected).Grow(1).MinWidth(0)
							if ui.Button(c, "Remove").Label("Remove " + selected).Clicked() {
								p.selected = removeHostSelection(p.selected, selected)
							}
						})
					}
				})
			}
			ui.Text(c, "Browse files and folders").Bold()
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				here := p.root
				if p.directory != "." && p.directory != "" {
					here = path.Join(p.root, p.directory)
				}
				ui.Text(c, here).SingleLine().Grow(1)
				if ui.Button(c, "Parent folder").Disabled(p.loading || p.directory == ".").Clicked() {
					p.browse(path.Dir(p.directory), c.Invalidate)
				}
			})
			ui.Scroll(c).FillWidth().MaxHeight(260).Label("Host import entries").Children(func() {
				switch {
				case p.loading:
					ui.Text(c, "Loading files…")
				case len(p.entries) == 0:
					ui.Text(c, "No mod folders or archives")
				default:
					for _, entry := range p.entries {
						p.entry(c, entry)
					}
				}
			})
			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "Cancel").Disabled(p.submitting).Clicked() {
					p.open = false
				}
				action := fmt.Sprintf("Add %d mods", len(p.selected))
				if len(p.selected) == 1 {
					action = "Add 1 mod"
				}
				if ui.PrimaryButton(c, action).Disabled(p.submitting || len(p.selected) == 0).Clicked() {
					p.submit(c.Invalidate)
				}
			})
		})
	})
}

func (p *HostPicker) entry(c *ui.Context, entry uiapp.DirectoryEntry) {
	selectedPath := path.Join(p.directory, entry.Name)
	selected := slices.Contains(p.selected, selectedPath)
	c = c.Key(selectedPath)
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).
		Padding(5, 8).Children(func() {
		icon := libraryTypeIcon
		if entry.IsDir {
			icon = libraryFolderIcon
		}
		ui.Icon(c, icon).Size(16, 16)
		if entry.IsDir {
			if ui.Button(c, entry.Name).Label("Open folder " + entry.Name).Grow(1).Clicked() {
				p.browse(selectedPath, c.Invalidate)
			}
		} else {
			ui.Text(c, entry.Name).SingleLine().Grow(1).MinWidth(0)
		}
		action := "Add"
		if selected {
			action = "Added"
		}
		if ui.Button(c, action).Label(action + " " + entry.Name).Disabled(selected).Clicked() {
			p.selected = append(p.selected, selectedPath)
		}
	})
}

func removeHostSelection(selected []string, target string) []string {
	return slices.DeleteFunc(selected, func(value string) bool { return value == target })
}

func (p *HostPicker) submit(invalidate func()) {
	p.submitting = true
	input := models.InstallModArchivesInput{
		TaskID: "import-" + rand.Text(), LibraryID: p.libraryID, ArchivePaths: slices.Clone(p.selected),
	}
	go func() {
		err := InstallPathsWithAdmission(p.State, p.Backend.InstallHostModPaths, input)
		p.mu.Lock()
		p.submitting = false
		if err == nil {
			p.open = false
			p.selected = nil
		} else {
			p.errorText = "Import failed. Check Tasks before retrying."
		}
		p.mu.Unlock()
		invalidate()
	}()
}
