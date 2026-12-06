package uiapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

// RootScreens are supplied by each entrypoint so the portable uiapp package
// does not import its screens subpackage (which itself uses uiapp contracts).
type RootScreens struct {
	Library            func(*ui.Context, Theme)
	ImportArchives     func()
	Registry           func(*ui.Context, Theme)
	Settings           func(*ui.Context, Theme)
	ManageLibrary      func(*ui.Context, Theme)
	OnManageOpen       func()
	TaskCenter         func(*ui.Context)
	SetSearchQuery     func(string)
	LocateMod          func(string)
	RegisterTask       func(string, string, models.TaskOperation)
	SetSettingsChanged func(func(config.AppSettings))
	HandleFileDrop     func([]string) error
	SyncSessionState   func(*SessionState)
}

type RootScreensFactory func(Backend, *EventBus, func()) RootScreens

// ArchiveUploader is implemented by browser-capable backends. Screen adapters
// receive the root wrapper, so it forwards this capability to the backend.
type ArchiveUploader interface {
	UploadArchive(context.Context, string, io.Reader) (string, error)
}

func (b *rootScreenBackend) UploadArchive(ctx context.Context, filename string, archive io.Reader) (string, error) {
	uploader, ok := b.Backend.(ArchiveUploader)
	if !ok {
		return "", errors.New("archive upload is not available in this entrypoint")
	}
	return uploader.UploadArchive(ctx, filename, archive)
}

// LibraryIdle reports only session-authoritative task state. Unknown outcomes
// remain busy until a recovery or terminal event resolves them.
func (b *rootScreenBackend) LibraryIdle(libraryID string) bool {
	for _, attempt := range b.state.TaskAttempts() {
		if attempt.LibraryID == libraryID && !attempt.Completed {
			return false
		}
	}
	return true
}

var rootScreensFactory RootScreensFactory

type fileDropHandler struct {
	handle func([]string) error
	report func(error)
}

var fileDropHandlers sync.Map // map[*SessionState]fileDropHandler

// DispatchDroppedArchives routes a desktop file drop through the active root
// screen adapter. It validates every path before allowing any command to run.
func DispatchDroppedArchives(state *SessionState, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	for _, path := range paths {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".zip", ".7z", ".rar":
		default:
			err := fmt.Errorf("unsupported archive file %q (supported: .zip, .7z, .rar)", filepath.Base(path))
			if handler, ok := fileDropHandlers.Load(state); ok {
				handler.(fileDropHandler).report(err)
			}
			return err
		}
	}
	handler, ok := fileDropHandlers.Load(state)
	if !ok {
		return errors.New("archive drop is not available while the library is starting")
	}
	entry := handler.(fileDropHandler)
	err := entry.handle(paths)
	entry.report(err)
	return err
}

// RegisterRootScreens installs the screens adapter before a window is created.
func RegisterRootScreens(factory RootScreensFactory) { rootScreensFactory = factory }

// rootModel owns values that must survive MyGo frames.
type rootModel struct {
	mu                  sync.RWMutex
	backend             Backend
	bus                 *EventBus
	destination         MKDestination
	theme               Theme
	settings            config.AppSettings
	state               *SessionState
	ready               bool
	loadError           string
	configWarning       string
	invalidate          func()
	systemDark          bool
	screens             RootScreens
	screenBackend       *rootScreenBackend
	showTasks           bool
	navigationCollapsed bool
	showManage          bool
	manageRoot          string
	manageGame          string
	manageError         string
	searchQuery         string
	palette             *Palette
	dropError           string
}

// NewRootView creates the persistent root view shared by desktop and web.
func NewRootView(b Backend, bus *EventBus) func(*ui.Context) {
	return newRootView(b, bus, func(c *ui.Context) bool { return c.Theme().Dark })
}

// NewRootViewWithSystemPreference creates the same root with an explicit
// platform appearance value. Entry points should use NewRootView.
func NewRootViewWithSystemPreference(b Backend, bus *EventBus, systemDark bool) func(*ui.Context) {
	return newRootView(b, bus, func(*ui.Context) bool { return systemDark })
}

func newRootView(b Backend, bus *EventBus, systemDark func(*ui.Context) bool) func(*ui.Context) {
	model := &rootModel{backend: b, bus: bus, destination: MKLibrary, theme: Light(), palette: NewPalette()}
	if bus != nil {
		model.state = bus.SessionState()
		bus.Observe(func(Event) {
			model.mu.RLock()
			invalidate := model.invalidate
			model.mu.RUnlock()
			if invalidate != nil {
				invalidate()
			}
		})
	} else {
		model.state = NewSessionState()
	}
	// Backend initialization runs off the UI goroutine. MyGo's WASM HTTP
	// transport needs the frame loop to keep running while fetch completes.
	go model.initialize(rootScreensFactory)
	return func(c *ui.Context) {
		model.mu.Lock()
		model.invalidate = c.Invalidate
		ready, loadError := model.ready, model.loadError
		model.mu.Unlock()
		if !ready {
			ui.Text(c, "Connecting…")
			return
		}
		if loadError != "" {
			ui.Text(c, "Could not connect: "+loadError)
			return
		}
		dark := false
		if systemDark != nil {
			dark = systemDark(c)
		}
		model.mu.Lock()
		model.systemDark = dark
		model.theme = MKResolveTheme(string(model.settings.Theme), dark, model.settings.AccentColor)
		model.mu.Unlock()
		model.view(c)
	}
}

func (m *rootModel) initialize(factory RootScreensFactory) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	type settingsResult struct {
		settings config.AppSettings
		err      error
	}
	settingsCh := make(chan settingsResult, 1)
	go func() { settings, err := m.backend.GetSettings(); settingsCh <- settingsResult{settings, err} }()
	var settings config.AppSettings
	var settingsErr error
	select {
	case result := <-settingsCh:
		settings, settingsErr = result.settings, result.err
	case <-ctx.Done():
		m.finishInitialization(settings, fmt.Errorf("browser startup timed out: %w", ctx.Err()))
		return
	}
	var workspaceErr error
	if startup, ok := m.backend.(interface{ WaitForStartupCheckpoint() error }); ok {
		// The browser poller owns the initial checkpoint generation. Waiting here
		// avoids racing a second BeginRecovery against its in-flight response.
		finished := make(chan error, 1)
		go func() { finished <- startup.WaitForStartupCheckpoint() }()
		select {
		case workspaceErr = <-finished:
		case <-ctx.Done():
			workspaceErr = fmt.Errorf("browser startup timed out: %w", ctx.Err())
		}
	} else {
		generation := m.state.BeginRecovery()
		checkpoint, err := m.backend.GetCheckpoint()
		workspaceErr = err
		if workspaceErr == nil {
			if checkpoint == nil || checkpoint.Epoch == "" || checkpoint.VersionedWorkspace.ServerEpoch != checkpoint.Epoch || checkpoint.VersionedWorkspace.WorkspaceRevision == 0 {
				workspaceErr = fmt.Errorf("backend returned an invalid library checkpoint")
			} else {
				result := m.state.ApplyWorkspaceSnapshot(generation, checkpoint.VersionedWorkspace)
				if result != SnapshotApplied && result != SnapshotDuplicate && m.state.Workspace() == nil {
					workspaceErr = fmt.Errorf("library checkpoint was not current: %s", result)
				}
			}
		}
	}
	if workspaceErr == nil {
		// This command delivers the startup warning through the server's
		// per-browser-session one-shot channel. The checkpoint endpoint does not.
		workspaceResult := make(chan struct {
			workspace *models.LibraryWorkspace
			err       error
		}, 1)
		go func() {
			workspace, err := m.backend.GetLibraryWorkspace()
			workspaceResult <- struct {
				workspace *models.LibraryWorkspace
				err       error
			}{workspace, err}
		}()
		var workspace *models.LibraryWorkspace
		var err error
		select {
		case result := <-workspaceResult:
			workspace, err = result.workspace, result.err
		case <-ctx.Done():
			workspaceErr = fmt.Errorf("browser startup timed out: %w", ctx.Err())
		}
		if workspaceErr != nil {
			m.finishInitialization(settings, workspaceErr)
			return
		}
		if err != nil {
			log.Printf("modkeeper: load startup warning: %v", err)
		} else if workspace != nil && workspace.ConfigWarning != nil {
			m.configWarning = *workspace.ConfigWarning
		}
	}
	if settingsErr == nil {
		appearanceDone := make(chan struct{}, 1)
		go func() {
			if settings.Theme == config.ThemeSystem {
				_ = m.backend.ApplyWindowEffect(nil)
			} else {
				dark := settings.Theme == config.ThemeDark
				_ = m.backend.ApplyWindowEffect(&dark)
			}
			appearanceDone <- struct{}{}
		}()
		select {
		case <-appearanceDone:
		case <-ctx.Done():
			m.finishInitialization(settings, fmt.Errorf("browser startup timed out: %w", ctx.Err()))
			return
		}
	}
	if settingsErr != nil {
		m.finishInitialization(settings, settingsErr)
		return
	}
	if workspaceErr != nil {
		m.finishInitialization(settings, workspaceErr)
		return
	}
	if factory != nil {
		cached := &rootScreenBackend{Backend: m.backend, settings: settings, state: m.state, bus: m.bus}
		m.mu.Lock()
		m.screenBackend = cached
		m.mu.Unlock()
		m.screens = factory(cached, m.bus, m.openManageLibrary)
		if m.screens.HandleFileDrop != nil && m.state != nil {
			fileDropHandlers.Store(m.state, fileDropHandler{
				handle: m.screens.HandleFileDrop,
				report: func(err error) {
					m.mu.Lock()
					m.dropError = ""
					if err != nil {
						m.dropError = "Archive drop rejected: " + err.Error()
					}
					invalidate := m.invalidate
					m.mu.Unlock()
					if invalidate != nil {
						invalidate()
					}
				},
			})
		}
		if m.screens.SetSettingsChanged != nil {
			m.screens.SetSettingsChanged(func(settings config.AppSettings) {
				m.mu.Lock()
				m.settings = settings
				if m.screenBackend != nil {
					m.screenBackend.updateSettings(settings)
				}
				invalidate := m.invalidate
				m.mu.Unlock()
				if invalidate != nil {
					invalidate()
				}
			})
		}
	}
	m.finishInitialization(settings, nil)
}

func (m *rootModel) finishInitialization(settings config.AppSettings, err error) {
	m.mu.Lock()
	m.settings = settings
	if err != nil {
		m.loadError = err.Error()
	}
	m.ready = true
	invalidate := m.invalidate
	m.mu.Unlock()
	if invalidate != nil {
		invalidate()
	}
}

func (m *rootModel) view(c *ui.Context) {
	m.mu.RLock()
	screens := m.screens
	dropError := m.dropError
	m.mu.RUnlock()
	if screens.SyncSessionState != nil {
		screens.SyncSessionState(m.state)
	}
	applyMyGoTheme(c, m.theme)
	if !c.FocusTakesText() {
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			m.openPaletteForSearch()
		} else if c.Shortcut(ui.Cmd, ui.KeyK) {
			m.openPalette()
		}
	}
	registryRendered := false
	content := func(c *ui.Context) {
		if dropError != "" {
			ui.Text(c, dropError).TextColor(color(m.theme.Danger))
		}
		if m.configWarning != "" {
			ui.Text(c, "Warning: "+m.configWarning).TextColor(color(m.theme.Warning))
		}
		switch m.destination {
		case MKLibrary:
			if screens.Library != nil {
				screens.Library(c, m.theme)
			}
		case MKRegistry:
			if screens.Registry != nil {
				registryRendered = true
				screens.Registry(c, m.theme)
			}
		case MKSettings:
			if screens.Settings != nil {
				screens.Settings(c, m.theme)
			} else {
				MKEmptyState(c, m.theme, "Settings unavailable", "Settings could not be loaded.")
			}
		}
	}
	var taskAnchor ui.Element
	searchPlaceholder := "Search mods…"
	if m.destination == MKRegistry {
		searchPlaceholder = "Search Forge mods & addons…"
	} else if m.destination == MKSettings {
		searchPlaceholder = "Search unavailable here"
	}
	MKShellView(c, MKShellOptions{
		Theme: m.theme, Selected: m.destination,
		NavigationCollapsed: &m.navigationCollapsed,
		SearchPlaceholder:   searchPlaceholder,
		ContentTopAligned:   m.destination == MKSettings,
		ContentFullWidth:    m.destination == MKLibrary || m.destination == MKRegistry || m.destination == MKSettings,
		OnNavigate:          func(destination MKDestination) { m.destination = destination },
		OnOpenTaskCenter:    func() { m.showTasks = true },
		OnTaskCenterAnchor:  func(anchor ui.Element) { taskAnchor = anchor },
		SearchValue:         &m.searchQuery,
		OnSearch: func(_ string) {
			m.openPalette()
		},
		Content: content,
	})
	if !registryRendered {
		JourneyTraceClear("registry.detail-close")
	}
	if m.showTasks {
		m.taskPopover(c, taskAnchor, screens.TaskCenter)
	}
	if m.showManage {
		m.manageDialog(c)
	}
	JourneyTrace("root", map[string]any{
		"destination": string(m.destination),
		"manageOpen":  m.showManage,
		"tasksOpen":   m.showTasks,
	})
	m.palette.contextual = m.destination == MKLibrary || m.destination == MKRegistry
	m.palette.registry = m.destination == MKRegistry
	m.palette.SetItems(m.paletteItems())
	if m.destination == MKRegistry {
		m.palette.SetSearchContext("Registry query", "Search Forge mods & addons…")
	} else if m.destination == MKLibrary {
		m.palette.SetSearchContext("Library mods", "Search mods…")
	} else {
		m.palette.SetSearchContext("Search destinations", "Search mods and commands…")
	}
	m.palette.OnQueryChange = func(query string) {
		m.searchQuery = query
		if screens.SetSearchQuery != nil {
			screens.SetSearchQuery(query)
		}
	}
	m.palette.OnLocate = func(id string) {
		if screens.LocateMod != nil {
			screens.LocateMod(id)
		}
	}
	m.palette.View(c, m.theme)
	m.searchQuery = m.palette.Query()
}

func (m *rootModel) taskPopover(c *ui.Context, anchor ui.Element, content func(*ui.Context)) {
	const panelWidth = 397
	theme := m.theme
	padding := theme.SpaceUnit * 3
	gap := theme.SpaceUnit * 2
	width, height := c.Size()
	anchorBounds := anchor.Bounds()
	availableWidth := width - (anchorBounds.X + anchorBounds.W) - gap
	ui.PopoverBase(c, anchor, &m.showTasks, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomRight, ui.AnchorBottomLeft).
			Margin(0, 0, 0, 4).Width(min(panelWidth, max(1, availableWidth+8))).
			MaxHeight(min(600, max(1, height-2*gap))).Padding(padding, padding, padding*2).
			Gap(padding).Radius(theme.Radius).Background(color(theme.Surface).Alpha(1)).
			Border(1, color(theme.Border)).Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, 0.12)).
			Label("task-center.popover")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "Tasks").FontSize(theme.FontBody + 1).FontWeight(600).Label("task-center.title")
			close := ui.ButtonBase(c).Label("Close task center").Tooltip("Close task center").
				Size(24, 24).Center().Radius(theme.SpaceUnit)
			JourneyTraceElement("tasks.close", close)
			if close.Hovered() {
				close.Background(color(theme.SurfaceHover))
			}
			close.Children(func() { ui.Text(c, "×").FontSize(18).TextColor(color(theme.MutedForeground)) })
			if close.Shortcut(0, ui.KeyEscape) || close.Clicked() {
				m.showTasks = false
			}
		})
		if content != nil {
			ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label("task-center.scroll").
				Children(func() { content(c) })
		}
	})
}

func (m *rootModel) openPalette() {
	m.palette.SetQuery(m.searchQuery)
	m.palette.Open()
}

func (m *rootModel) openPaletteForSearch() {
	m.palette.OpenForSearch(m.searchQuery)
}

func (m *rootModel) paletteItems() []PaletteItem {
	var items []PaletteItem
	if workspace := m.state.Workspace(); workspace != nil && workspace.ActiveLibraryID != nil && m.destination == MKLibrary {
		for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
			modName := mod.Name
			items = append(items, PaletteItem{ID: "mod:" + mod.ID, Label: modName, Hint: "Locate", Group: "Mods", OnPick: func() {
				m.destination = MKLibrary
				if paletteTraceEnabled {
					paletteTrace("locate", map[string]any{"id": mod.ID, "available": m.screens.LocateMod != nil})
				}
				if m.screens.LocateMod != nil {
					m.screens.LocateMod(mod.ID)
				}
			}})
		}
	}
	items = append(items,
		PaletteItem{ID: "library", Label: "Library", Group: "Navigation", OnPick: func() { m.destination = MKLibrary }},
		PaletteItem{ID: "registry", Label: "Registry", Group: "Navigation", OnPick: func() { m.destination = MKRegistry }},
		PaletteItem{ID: "settings", Label: "Settings", Group: "Navigation", OnPick: func() { m.destination = MKSettings }},
		PaletteItem{ID: "tasks", Label: "Task Center", Group: "Navigation", OnPick: func() { m.showTasks = true }},
	)
	if workspace := m.state.Workspace(); workspace != nil && workspace.ActiveLibraryID != nil {
		items = append(items,
			PaletteItem{ID: "manage-library", Label: "Manage Library", Group: "Actions", OnPick: m.openManageLibrary},
			PaletteItem{ID: "sync", Label: "Sync", Group: "Actions", OnPick: m.sync},
		)
	}
	if m.screens.ImportArchives != nil {
		items = append(items, PaletteItem{ID: "import-archives", Label: "Import archives", Group: "Actions", OnPick: m.importArchives})
	}
	return items
}

func applyMyGoTheme(c *ui.Context, theme Theme) {
	c.SetTheme(MKMyGoTheme(theme))
}

func (m *rootModel) importArchives() {
	if m.screens.ImportArchives != nil {
		m.screens.ImportArchives()
		return
	}
	log.Printf("modkeeper: archive selection is not available in this entrypoint")
}

func (m *rootModel) sync() {
	go func() {
		workspace := m.state.Workspace()
		if workspace == nil || workspace.ActiveLibraryID == nil {
			return
		}
		id := make([]byte, 12)
		if _, err := rand.Read(id); err != nil {
			log.Printf("modkeeper: create sync task ID: %v", err)
			return
		}
		taskID := "sync-" + hex.EncodeToString(id)
		if m.screens.RegisterTask != nil {
			m.screens.RegisterTask(taskID, *workspace.ActiveLibraryID, models.TaskOperationSync)
		}
		if _, err := m.commandBackend().SyncMods(models.SyncModsInput{LibraryID: *workspace.ActiveLibraryID, TaskID: taskID}); err != nil {
			log.Printf("modkeeper: sync library: %v", err)
		}
	}()
}

func (m *rootModel) refreshAsync() {
	go func() {
		generation := m.state.BeginRecovery()
		checkpoint, err := m.backend.GetCheckpoint()
		if err != nil || !validSessionCheckpoint(checkpoint) {
			m.state.ResolveRecovery(generation)
			if err == nil {
				err = fmt.Errorf("backend returned an invalid library checkpoint")
			}
			log.Printf("modkeeper: refresh library workspace: %v", err)
			return
		}
		result := m.state.ApplyWorkspaceSnapshot(generation, checkpoint.VersionedWorkspace)
		if result != SnapshotApplied && result != SnapshotDuplicate {
			m.state.ResolveRecovery(generation)
			log.Printf("modkeeper: refresh library workspace was not accepted: %s", result)
			return
		}
		m.mu.Lock()
		invalidate := m.invalidate
		m.mu.Unlock()
		if invalidate != nil {
			invalidate()
		}
	}()
}

func (m *rootModel) openManageLibrary() {
	if !m.showManage && m.screens.OnManageOpen != nil {
		m.screens.OnManageOpen()
	}
	m.showManage = true
}

func (m *rootModel) manageDialog(c *ui.Context) {
	width, height := c.Size()
	panelWidth := min(1080, max(0, width-48))
	ui.DialogBase(c, &m.showManage, func(backdrop, panel ui.Element) {
		backdrop.FillWidth().FillHeight().Background(ui.RGBA(0, 0, 0, 0.4))
		surface := color(m.theme.Surface)
		surface.A = 0xff
		panel.Width(panelWidth).MaxHeight(height*.88).MinHeight(134).Radius(m.theme.Radius).Background(surface).Border(1, color(m.theme.Border)).Label("manage-library.dialog").Children(func() {
			m.mu.RLock()
			manageError := m.manageError
			m.mu.RUnlock()
			if manageError != "" {
				ui.Text(c, manageError).TextColor(color(m.theme.Danger))
			}
			if m.screens.ManageLibrary != nil {
				scroll := ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label("manage-library.scroll")
				scroll.Children(func() { m.screens.ManageLibrary(c, m.theme) })
			}
			close := ui.ButtonBase(c).Label("Close manage library").Tooltip("Close").Absolute().Right(16).Top(14).Size(16, 16).Center().Children(func() { ui.Text(c, "×") })
			JourneyTraceElement("manage.close", close)
			if close.Clicked() {
				m.showManage = false
			}
		})
	})
}

func (m *rootModel) commandBackend() Backend {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.screenBackend != nil {
		return m.screenBackend
	}
	return m.backend
}
