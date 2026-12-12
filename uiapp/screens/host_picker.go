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

	s "github.com/egoist/mygo/style"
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
	changed       func()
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

func (p *HostPicker) Open(libraryID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Backend == nil || p.loading || p.submitting || libraryID == "" {
		return
	}
	p.libraryID, p.open = libraryID, true
	p.selected, p.entries = nil, nil
	p.directory, p.root, p.pathDraft = "", "", ""
	p.browse("")
}

func (p *HostPicker) browse(directory string) {
	p.cancelBrowse()
	request := p.browseRequest
	ctx, cancel := context.WithTimeout(context.Background(), webPickerReadTimeout)
	p.cancelRead = cancel
	p.loading, p.errorText = true, ""
	p.notify()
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
		p.notify()
		p.mu.Unlock()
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

// notify is called under mu; its callback posts a new snapshot on the window thread.
func (p *HostPicker) notify() {
	if p.changed != nil {
		p.changed()
	}
}

type hostPickerSnapshot struct {
	open, loading, submitting  bool
	directory, root, errorText string
	entries                    []uiapp.DirectoryEntry
	selected                   []string
}

func (p *HostPicker) snapshot() *hostPickerSnapshot {
	return &hostPickerSnapshot{
		open: p.open, loading: p.loading, submitting: p.submitting,
		directory: p.directory, root: p.root, errorText: p.errorText,
		entries: slices.Clone(p.entries), selected: slices.Clone(p.selected),
	}
}

func (p *HostPicker) View(theme uiapp.Theme) {
	c := ui.Current()
	p.mu.Lock()
	view := ui.NewSignal(p.snapshot())
	open := ui.NewSignal(p.open)
	draft := ui.NewSignal(p.pathDraft)
	p.changed = func() {
		c.Post(func() {
			p.mu.Lock()
			state, path := p.snapshot(), p.pathDraft
			p.mu.Unlock()
			view.Set(state)
			draft.Set(path)
			open.Set(state.open)
		})
	}
	p.mu.Unlock()
	ui.OnCleanup(func() {
		p.mu.Lock()
		p.changed = nil
		p.mu.Unlock()
	})
	ui.Watch(open.Get, func(shown, wasShown bool) {
		if shown || !wasShown {
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.open = false
		p.cancelBrowse()
	})
	submitting := func() bool { return view.Get().submitting }
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		uiapp.MKLibraryModalPanel(backdrop, panel, theme, locales.LibraryImportAddModDialog()).Children(func() {
			libraryModalHeader(locales.LibraryImportAddModDialog(), locales.LibraryImportPickerDescription())
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(libraryModalInset)).Children(func() {
					ui.Show(func() bool { return view.Get().errorText != "" }, func() {
						ui.Text(func() string { return view.Get().errorText }).Style(s.TextColor(s.Palette.Danger))
					})
					p.queueView(view)
					p.explorerView(view, draft)
				})
			})
			libraryModalFooter().Style(s.Justify(s.SpaceBetween)).Children(func() {
				count := func() int { return len(view.Get().selected) }
				ui.Text(func() string { return locales.LibraryImportQueuedCount(count()) }).
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.Button(locales.CommonActionCancel()).Style(s.Height(32)).Disabled(submitting).
						OnClick(func() { open.Set(false) })
					ui.PrimaryButton(func() string { return locales.LibraryImportAddCount(count()) }).
						Style(s.Height(32)).Disabled(func() bool { return submitting() || count() == 0 }).
						OnClick(p.submit)
				})
			})
			uiapp.MKLibraryModalClose(locales.LibraryImportCloseAddMod(), false).Disabled(submitting).
				OnClick(func() { open.Set(false) })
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

func (p *HostPicker) queueView(view *ui.Signal[*hostPickerSnapshot]) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(locales.LibraryImportSelected()).Style(s.FontSize(12), s.FontWeight(600))
			ui.Text(func() string { return locales.LibraryImportItemCount(len(view.Get().selected)) }).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		ui.Show(func() bool { return len(view.Get().selected) > 0 }, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(98), s.Radius(6), s.BorderWidth(1),
				s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Dynamic(func() {
					state := view.Get()
					for _, selected := range state.selected {
						ui.Row().Key(selected).Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 12),
							s.Align(s.Center), s.Gap(8), s.BorderColor(s.Palette.Border),
							s.BorderWidth(0, 0, 1, 0)).Children(func() {
							ui.Icon(libraryFolderIcon).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent), s.NoShrink(true))
							shown := hostPickerDisplayPath(state.root, selected)
							ui.Text(shown).Style(s.Font("monospace"), s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0)).Tooltip(shown)
							libraryControl(locales.LibraryImportRemoveSelection(selected), registryCloseIcon, false, false, false).
								Style(s.Width(24), s.Height(24)).OnClick(func() {
								p.mu.Lock()
								defer p.mu.Unlock()
								p.selected = removeHostSelection(p.selected, selected)
								p.notify()
							})
						})
					}
				})
			})
		})
	})
}

func (p *HostPicker) explorerView(view *ui.Signal[*hostPickerSnapshot], draft *ui.Signal[string]) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(locales.LibraryImportBrowseFiles()).Style(s.FontSize(12), s.FontWeight(600))
		webPickerPathInput(locales.PickerCurrentPath(), draft).OnSubmit(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.submitting {
				return
			}
			if directory, ok := hostPickerDirectory(p.root, p.directory, p.pathDraft); ok {
				p.browse(directory)
			} else {
				p.errorText = hostBrowseError(nil)
				p.notify()
			}
		}).Element.Style(s.Width(s.Fill)).
			Disabled(func() bool { state := view.Get(); return state.root == "" || state.submitting }).
			OnChange(func() {
				p.mu.Lock()
				defer p.mu.Unlock()
				p.pathDraft = draft.Peek()
				if p.loading || p.errorText != "" {
					p.cancelBrowse()
					p.errorText = ""
					p.notify()
				}
			})
		ui.Dynamic(func() {
			state := view.Get()
			var parent func()
			if !state.loading && state.directory != "" && state.directory != "." {
				parent = func() { p.openDirectory(path.Dir(state.directory)) }
			}
			webPickerList(locales.LibraryImportHostEntries(), parent, func() {
				switch {
				case state.loading:
					ui.Text(locales.PickerLoadingFiles()).Style(s.Padding(8, 12))
				case len(state.entries) == 0:
					ui.Text(locales.LibraryImportNoEntries()).Style(s.Padding(8, 12))
				default:
					for _, entry := range state.entries {
						p.entry(entry, state)
					}
				}
			}, nil)
		})
	})
}

func (p *HostPicker) openDirectory(directory string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open && !p.submitting {
		p.browse(directory)
	}
}

func (p *HostPicker) entry(entry uiapp.DirectoryEntry, state *hostPickerSnapshot) {
	selectedPath := path.Join(state.directory, entry.Name)
	selected := slices.Contains(state.selected, selectedPath)
	opener := webPickerEntry(entry, locales.PickerOpenFolder(entry.Name), selected, func() {
		action, caption := locales.LibraryImportAddEntry(entry.Name), locales.LibraryImportQueueAdd()
		if selected {
			action, caption = locales.LibraryImportAddedEntry(entry.Name), locales.LibraryImportQueueAdded()
		}
		add := ui.Button(caption).Key([2]string{"queue", selectedPath}).Label(action).
			Style(s.Height(24), s.Padding(3, 8), s.NoShrink(true)).
			Disabled(selected || state.submitting)
		if selected {
			add.Style(s.Background(s.Palette.Accent.Alpha(.12)), s.TextColor(s.Palette.Accent), s.BorderWidth(1),
				s.BorderColor(s.Palette.Accent.Alpha(.25)))
		}
		add.OnClick(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if !p.submitting && !slices.Contains(p.selected, selectedPath) {
				p.selected = append(p.selected, selectedPath)
				p.notify()
			}
		})
	})
	if entry.IsDir {
		opener.Key(selectedPath).OnClick(func() { p.openDirectory(selectedPath) })
	}
}

func removeHostSelection(selected []string, target string) []string {
	return slices.DeleteFunc(selected, func(value string) bool { return value == target })
}

func (p *HostPicker) submit() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.open || p.submitting || len(p.selected) == 0 {
		return
	}
	p.submitting = true
	p.notify()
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
		p.notify()
		p.mu.Unlock()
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
