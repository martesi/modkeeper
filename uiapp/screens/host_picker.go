package screens

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"log"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

// HostPicker browses paths within the server import volume and queues explicit selections.
type HostPicker struct {
	Backend uiapp.HostImportBackend
	State   *uiapp.SessionState

	mu            sync.Mutex
	open          bool
	loading       bool
	submitting    bool
	directory     string
	pathDraft     string
	browseRequest uint64
	cancelRead    context.CancelFunc
	root          string
	libraryID     string
	errorText     string
	entries       []uiapp.DirectoryEntry
	selected      []string
}

func (p *HostPicker) Open(libraryID string, invalidate func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Backend == nil || p.loading || p.submitting || libraryID == "" {
		return
	}
	p.libraryID, p.open = libraryID, true
	p.selected, p.entries = nil, nil
	p.directory, p.root, p.pathDraft = "", "", ""
	p.browse("", invalidate)
}

func (p *HostPicker) browse(directory string, invalidate func()) {
	p.cancelBrowse()
	request := p.browseRequest
	ctx, cancel := context.WithTimeout(context.Background(), webPickerReadTimeout)
	p.cancelRead = cancel
	p.loading, p.errorText = true, ""
	go func() {
		result, err := p.Backend.ListHostImportDirectory(ctx, directory)
		err = webBrowseResultError(ctx, err)
		p.mu.Lock()
		if !p.open || p.browseRequest != request {
			p.mu.Unlock()
			return
		}
		p.cancelRead = nil
		cancel()
		p.loading = false
		if err == nil && result.Available {
			p.directory = result.Path
			p.root = result.Root
			p.pathDraft = hostPickerDisplayPath(p.root, p.directory)
			p.entries = result.Entries
		} else {
			p.errorText = hostBrowseError(err)
		}
		p.mu.Unlock()
		invalidate()
	}()
}

func (p *HostPicker) cancelBrowse() {
	p.browseRequest++
	if p.cancelRead != nil {
		p.cancelRead()
		p.cancelRead = nil
	}
	p.loading = false
}

func (p *HostPicker) View(c *ui.Context, theme uiapp.Theme) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.open {
		return
	}
	ui.DialogBase(c, &p.open, func(backdrop, panel ui.Element) {
		uiapp.MKLibraryModalPanel(c, backdrop, panel, theme, locales.LibraryImportAddModDialog()).Children(func() {
			libraryModalHeader(c, locales.LibraryImportAddModDialog(), locales.LibraryImportPickerDescription())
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
				ui.Text(c, locales.LibraryImportQueuedCount(count)).
					FontSize(11).TextColor(c.Theme().TextMuted)
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, locales.CommonActionCancel()).Height(32).Disabled(p.submitting).Clicked() {
						p.open = false
					}
					action := locales.LibraryImportAddCount(count)
					if ui.PrimaryButton(c, action).Height(32).Disabled(p.submitting || count == 0).Clicked() {
						p.submit(c.Invalidate)
					}
				})
			})
			if uiapp.MKLibraryModalClose(c, locales.LibraryImportCloseAddMod(), p.submitting).Clicked() {
				p.open = false
			}
		})
	})
	if !p.open {
		p.cancelBrowse()
	}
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

// hostPickerDirectory translates the displayed host path without relying on the client's OS.
func hostPickerDirectory(root, current, draft string) (string, bool) {
	value := strings.TrimSpace(draft)
	if root == "" || value == "" {
		return "", false
	}
	windows := root != "/"
	if windows {
		root = strings.ReplaceAll(root, `\`, "/")
		value = strings.ReplaceAll(value, `\`, "/")
	}
	absolute := strings.HasPrefix(value, "/") || (windows && strings.Contains(value, ":"))
	if absolute {
		if len(value) < len(root) || (!windows && !strings.HasPrefix(value, root)) ||
			(windows && !strings.EqualFold(value[:len(root)], root)) {
			return "", false
		}
		value = value[len(root):]
		if value == "" {
			return ".", true
		}
	}
	value = strings.TrimSuffix(value, "/")
	if !fs.ValidPath(value) || strings.Contains(value, `\`) || (windows && strings.Contains(value, ":")) {
		return "", false
	}
	if !absolute {
		value = path.Join(current, value)
	}
	return value, true
}

func (p *HostPicker) queueView(c *ui.Context) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, locales.LibraryImportSelected()).FontSize(12).FontWeight(600)
			ui.Text(c, locales.LibraryImportItemCount(len(p.selected))).FontSize(11).TextColor(theme.TextMuted)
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
					if libraryControl(c, locales.LibraryImportRemoveSelection(selected), registryCloseIcon, false, false, false).Size(24, 24).Clicked() {
						p.selected = removeHostSelection(p.selected, selected)
					}
				})
			}
		})
	})
}

func (p *HostPicker) explorerView(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, locales.LibraryImportBrowseFiles()).FontSize(12).FontWeight(600)
		currentPath := webPickerPathInput(c, locales.PickerCurrentPath(), &p.pathDraft).FillWidth().Disabled(p.root == "" || p.submitting)
		if currentPath.Changed() {
			p.cancelBrowse()
			p.errorText = ""
		}
		if currentPath.Submitted() && !p.submitting {
			if directory, ok := hostPickerDirectory(p.root, p.directory, p.pathDraft); ok {
				p.browse(directory, c.Invalidate)
			} else {
				p.errorText = hostBrowseError(nil)
			}
		}
		var parent func()
		if !p.loading && p.directory != "" && p.directory != "." {
			parent = func() { p.browse(path.Dir(p.directory), c.Invalidate) }
		}
		webPickerList(c, locales.LibraryImportHostEntries(), parent, func() {
			switch {
			case p.loading:
				ui.Text(c, locales.PickerLoadingFiles()).Padding(8, 12)
			case len(p.entries) == 0:
				ui.Text(c, locales.LibraryImportNoEntries()).Padding(8, 12)
			default:
				for _, entry := range p.entries {
					p.entry(c, entry)
				}
			}
		}, nil)
	})
}

func (p *HostPicker) entry(c *ui.Context, entry uiapp.DirectoryEntry) {
	selectedPath := path.Join(p.directory, entry.Name)
	selected := slices.Contains(p.selected, selectedPath)
	c = c.Key(selectedPath)
	theme := c.Theme()
	opener := webPickerEntry(c, entry, locales.PickerOpenFolder(entry.Name), selected, func() {
		action, caption := locales.LibraryImportAddEntry(entry.Name), locales.LibraryImportQueueAdd()
		if selected {
			action, caption = locales.LibraryImportAddedEntry(entry.Name), locales.LibraryImportQueueAdded()
		}
		add := ui.Button(c, caption).Label(action).Height(24).Padding(3, 8).Shrink(0).Disabled(selected)
		if selected {
			add.Background(theme.Accent.Alpha(.12)).TextColor(theme.Accent).Border(1, theme.Accent.Alpha(.25))
		}
		if add.Clicked() {
			p.selected = append(p.selected, selectedPath)
		}
	})
	if entry.IsDir && opener.Clicked() {
		p.browse(selectedPath, c.Invalidate)
	}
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
			p.cancelBrowse()
			p.selected = nil
		} else {
			logHostPickerFailure("start import", err)
			p.errorText = locales.LibraryImportHostFailed()
		}
		p.mu.Unlock()
		invalidate()
	}()
}

func hostBrowseError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return locales.PickerReadTimeout()
	}
	var coded *models.Error
	if !errors.As(err, &coded) || coded.Code != models.IOError {
		// The host reports unexpected filesystem causes before returning its safe I/O error.
		logHostPickerFailure("list import folder", err)
	}
	return locales.LibraryImportOpenHostFailed()
}

// Report types and known codes only. Error strings can include a path, URL, or server body.
func logHostPickerFailure(operation string, err error) {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrInvalid) {
		return
	}
	var httpFailure interface{ HTTPStatus() int }
	if errors.As(err, &httpFailure) {
		log.Printf("modkeeper: %s failed (HTTP %d)", operation, httpFailure.HTTPStatus())
		return
	}
	var coded *models.Error
	if errors.As(err, &coded) {
		switch coded.Code {
		case models.ParseError, models.FileOrDirectoryNotFound, models.LibraryBusy, models.NoActiveLibrary, models.InvalidLibrary:
			return
		case models.IOError, models.Unexpected, models.AsyncRuntimeError:
			log.Printf("modkeeper: %s failed (%s)", operation, coded.Code)
			return
		}
	}
	for cause := errors.Unwrap(err); cause != nil; cause = errors.Unwrap(err) {
		err = cause
	}
	log.Printf("modkeeper: %s failed (%T)", operation, err)
}
