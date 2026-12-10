package screens

import (
	"crypto/rand"
	"fmt"
	"path"
	"slices"
	"strings"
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
		uiapp.MKLibraryModalPanel(c, backdrop, panel, theme, "Add Mod").Children(func() {
			libraryModalHeader(c, "Add Mod", "Select mod folders or archive files to add to your library.")
			ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(16).Padding(libraryModalInset).Children(func() {
					if p.errorText != "" {
						ui.Text(c, p.errorText).TextColor(c.Theme().Danger)
					}
					p.queueView(c)
					p.explorerView(c)
				})
			})
			libraryModalFooter(c).Justify(ui.SpaceBetween).Children(func() {
				count := len(p.selected)
				ui.Text(c, fmt.Sprintf("%s selected to add", hostItemCount(count))).
					FontSize(11).TextColor(c.Theme().TextMuted)
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, "Cancel").Height(32).Disabled(p.submitting).Clicked() {
						p.open = false
					}
					action := fmt.Sprintf("Add %d mods", count)
					if count == 1 {
						action = "Add 1 mod"
					}
					if ui.PrimaryButton(c, action).Height(32).Disabled(p.submitting || count == 0).Clicked() {
						p.submit(c.Invalidate)
					}
				})
			})
			if uiapp.MKLibraryModalClose(c, "Close Add Mod", p.submitting).Clicked() {
				p.open = false
			}
		})
	})
}

func hostPickerDisplayPath(root, relative string) string {
	if relative == "." || relative == "" {
		return root
	}
	if strings.HasSuffix(root, `\`) {
		return root + strings.ReplaceAll(relative, "/", `\`)
	}
	return path.Join(root, relative)
}

func hostItemCount(n int) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", n)
}

func (p *HostPicker) queueView(c *ui.Context) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "Selected to add").FontSize(12).FontWeight(600)
			ui.Text(c, hostItemCount(len(p.selected))).FontSize(11).TextColor(theme.TextMuted)
		})
		if len(p.selected) == 0 {
			return
		}
		ui.Scroll(c).FillWidth().MaxHeight(98).Radius(6).Border(1, theme.Border).Children(func() {
			for _, selected := range p.selected {
				ui.Row(c.Key(selected)).FillWidth().Height(32).Padding(0, 12).AlignItems(ui.Center).Gap(8).
					BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
					ui.Icon(c, libraryFolderIcon).Size(14, 14).TextColor(theme.Accent).Shrink(0)
					shown := hostPickerDisplayPath(p.root, selected)
					ui.Text(c, shown).Font("monospace").FontSize(12).SingleLine().Ellipsis("…").Tooltip(shown).Grow(1).MinWidth(0)
					if libraryControl(c, "Remove "+selected, registryCloseIcon, false, false, false).Size(24, 24).Clicked() {
						p.selected = removeHostSelection(p.selected, selected)
					}
				})
			}
		})
	})
}

func (p *HostPicker) explorerView(c *ui.Context) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, "Browse files and folders").FontSize(12).FontWeight(600)
		here := hostPickerDisplayPath(p.root, p.directory)
		ui.Row(c).FillWidth().Height(32).AlignItems(ui.Center).Padding(0, 12).Radius(6).
			Border(1, theme.Border).Background(theme.Surface).Children(func() {
			ui.Text(c, here).Font("monospace").FontSize(12).SingleLine().Ellipsis("…").Tooltip(here).Grow(1).MinWidth(0)
		})
		ui.Column(c).FillWidth().Radius(6).Border(1, theme.Border).Background(theme.Surface).Children(func() {
			parent := ui.ButtonBase(c).Label("Parent folder").Tooltip("Parent folder").FillWidth().
				Height(32).Padding(0, 12).Disabled(p.loading || p.directory == ".").
				BorderWidth(0, 0, 1, 0).BorderColor(theme.Border)
			if parent.Hovered() {
				parent.Background(theme.SurfaceHover)
			}
			parent.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, hostParentIcon).Size(14, 14).TextColor(theme.TextMuted).Shrink(0)
					ui.Text(c, "..").FontSize(12).TextColor(theme.TextMuted).Grow(1)
					ui.Text(c, "Parent folder").FontSize(11).TextColor(theme.TextMuted)
				})
			})
			if parent.Clicked() {
				p.browse(path.Dir(p.directory), c.Invalidate)
			}
			ui.Scroll(c).FillWidth().MaxHeight(180).Label("Host import entries").Children(func() {
				switch {
				case p.loading:
					ui.Text(c, "Loading files…").Padding(8, 12)
				case len(p.entries) == 0:
					ui.Text(c, "No mod folders or archives").Padding(8, 12)
				default:
					for _, entry := range p.entries {
						p.entry(c, entry)
					}
				}
			})
		})
	})
}

var hostParentIcon = libraryIcon(`<path d="M12 20V4m-6 6 6-6 6 6"/>`)

func (p *HostPicker) entry(c *ui.Context, entry uiapp.DirectoryEntry) {
	selectedPath := path.Join(p.directory, entry.Name)
	selected := slices.Contains(p.selected, selectedPath)
	c = c.Key(selectedPath)
	theme := c.Theme()
	row := ui.Row(c).FillWidth().Height(36).Gap(8).AlignItems(ui.Center).Padding(0, 12).
		BorderWidth(0, 0, 1, 0).BorderColor(theme.Border)
	if selected {
		row.Background(theme.Accent.Alpha(.045))
	}
	row.Children(func() {
		icon, name := libraryTypeIcon, entry.Name
		if entry.IsDir {
			icon, name = libraryFolderIcon, entry.Name+"/"
		}
		ui.Icon(c, icon).Size(14, 14).TextColor(theme.TextMuted).Shrink(0)
		if entry.IsDir {
			opener := ui.ButtonBase(c).Label("Open folder " + entry.Name).Tooltip(entry.Name).
				Height(30).Grow(1).MinWidth(0).Justify(ui.Start)
			opener.Children(func() {
				ui.Text(c, name).FontSize(12).SingleLine().Ellipsis("…").MinWidth(0)
			})
			if opener.Clicked() {
				p.browse(selectedPath, c.Invalidate)
			}
		} else {
			ui.Text(c, name).FontSize(12).SingleLine().Ellipsis("…").Tooltip(name).Grow(1).MinWidth(0)
		}
		action, caption := "Add", "+ Add"
		if selected {
			action, caption = "Added", "✓ Added"
		}
		add := ui.Button(c, caption).Label(action+" "+entry.Name).Height(24).Padding(3, 8).Shrink(0).Disabled(selected)
		if selected {
			add.Background(theme.Accent.Alpha(.12)).TextColor(theme.Accent).Border(1, theme.Accent.Alpha(.25))
		}
		if add.Clicked() {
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
